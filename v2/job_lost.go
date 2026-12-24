package core

import (
	"context"
	"net/http"
	"time"
)

const (
	// DefaultLostRunGrace is how long past its own limits a run must have been
	// silent before it is taken for lost.
	DefaultLostRunGrace = 5 * time.Minute
	// lostRunInterval is how often a runner looks. A lost run has already waited
	// out its timeout, so finding it a minute sooner is worth nothing.
	lostRunInterval = time.Minute
	// lostRunBatch bounds one look; the oldest come first, the rest next time.
	lostRunBatch = 100
)

// ILostRunStore is implemented by a store that can close a run whose worker
// died. It is separate from IJobStore so a store written outside this module
// keeps compiling: without it lost runs stay running, as they always did.
type ILostRunStore interface {
	// CloseLostRun writes run's Status, FinishedAt, DurationMS and Error, but
	// only while the stored run is still running the same attempt and has not
	// been updated since idleSince. It reports whether it did: a worker that
	// turned out to be alive, or another replica looking at the same moment,
	// makes it false, not an error.
	CloseLostRun(ctx context.Context, run *JobRun, idleSince time.Time) (bool, IError)
}

// WithLostRunGrace sets how long a run may stay silent past its Timeout and
// StopGrace before it is closed as failed (default DefaultLostRunGrace). A
// negative value turns the check off, for a service that closes lost runs
// itself.
func WithLostRunGrace(d time.Duration) JobRunnerOption {
	return func(r *JobRunner) {
		if d != 0 {
			r.lostRunGrace = d
		}
	}
}

// watchLostRuns closes lost runs until the runner stops: once at start, which
// is right after the crash that lost them, then on an interval for the ones a
// different pod loses.
func (r *JobRunner) watchLostRuns() {
	defer r.wg.Done()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-r.stopCh
		cancel()
	}()

	ticker := time.NewTicker(lostRunInterval)
	defer ticker.Stop()
	for {
		r.closeLostRuns(ctx)
		select {
		case <-r.stopCh:
			return
		case <-ticker.C:
		}
	}
}

// closeLostRuns finishes the runs whose worker died without writing a status.
//
// They are failed, not put back on the queue: nobody knows how far the handler
// got, and running half a settlement again is worse than reporting it. The next
// tick, or an operator's Replay, runs the job again.
func (r *JobRunner) closeLostRuns(ctx context.Context) {
	store, ok := r.store.(ILostRunStore)
	if !ok || r.lostRunGrace < 0 {
		return
	}
	page, err := r.store.List(ctx, JobRunFilter{
		Statuses: []RunStatus{RunRunning},
		Page:     &PageOptions{Limit: lostRunBatch, OrderBy: []string{"updated_at asc"}},
	})
	if err != nil {
		if ctx.Err() == nil {
			// uncaptured: a database that is down is already being reported by
			// everything else that uses it, and this line repeats every minute
			uncaptured(r.app.Log()).Warn("job runner: cannot look for lost runs", "err", err)
		}
		return
	}

	now := time.Now()
	for i := range page.Items {
		run := &page.Items[i]
		if !r.isLost(run, now) {
			continue
		}
		verdict, failure := lostVerdict(run, now)
		closed, cerr := store.CloseLostRun(ctx, verdict, now.Add(-r.lostRunGrace))
		if cerr != nil {
			if ctx.Err() == nil {
				r.app.Log().Error("job runner: cannot close lost run", "run_id", run.ID, "err", cerr)
			}
			continue
		}
		if !closed {
			continue
		}
		fields := []any{"job", run.JobName, "run_id", run.ID, "attempt", run.Attempt, "worker_id", run.WorkerID}
		if verdict.Status == RunCanceled {
			r.app.Log().Info("job run canceled: its worker is gone", fields...)
			continue
		}
		r.app.Log().Error("job run closed as failed: its worker is gone", append(fields, "err", failure)...)
	}
}

// isLost reports whether nobody can still be executing run.
//
// The runner cancels a handler at its Timeout and abandons it StopGrace later,
// so a run past both has no live worker, however slow the job is. The job's
// limits have to be known for that, which is why a job registered only in some
// other deployment is left to that deployment. Should two versions disagree on
// a Timeout during a rollout, the worker's own final write still wins.
func (r *JobRunner) isLost(run *JobRun, now time.Time) bool {
	job, ok := r.reg.get(run.JobName)
	if !ok {
		return false
	}
	r.mu.Lock()
	_, here := r.inflight[run.ID]
	r.mu.Unlock()
	if here {
		return false
	}
	started := run.UpdatedAt
	if run.StartedAt != nil {
		started = *run.StartedAt
	}
	limit := job.def.timeout() + job.def.stopGrace() + r.lostRunGrace
	return now.Sub(started) > limit && now.Sub(run.UpdatedAt) > r.lostRunGrace
}

// lostVerdict is the final state of a lost run. Its duration ends at the last
// sign of life: counting up to now would report hours nobody worked.
func lostVerdict(run *JobRun, now time.Time) (*JobRun, *Error) {
	out := run.clone()
	out.FinishedAt = &now
	if run.StartedAt != nil && run.UpdatedAt.After(*run.StartedAt) {
		out.DurationMS = run.UpdatedAt.Sub(*run.StartedAt).Milliseconds()
	}
	const message = "the worker running this job stopped without recording a result"
	failure := New(http.StatusInternalServerError, "JOB_WORKER_LOST", message)
	out.Status = RunFailed
	if run.CancelRequestedAt != nil {
		out.Status = RunCanceled
	}
	out.Error = &RunError{Code: failure.Code, Status: failure.Status, Message: message}
	return out, failure
}
