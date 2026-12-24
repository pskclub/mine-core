package main

import (
	"context"
	"time"

	core "github.com/pskclub/mine-core/v2"
)

// --- Example 3: start everything, stop it in the right order -----------------
//
// Shutting a service down is not "close everything", it is a sequence — and
// getting it wrong is what turns a deploy into a burst of 500s and half-finished
// jobs. Runner owns that sequence:
//
//	1. drain HTTP             no new connections, in-flight requests get to answer
//	2. BeforeStop hooks       no more requests, everything else still running
//	3. stop the scheduler     a tick now would queue a run about to be cancelled
//	4. drain jobs + services  runs already in flight get to finish
//	5. app.Shutdown()         ★ the only place pools are closed
//	6. AfterStop hooks        the last thing before the process exits
//
// The order cannot be reversed: a pool closed while a request still holds it
// turns a clean shutdown into exactly the errors it was meant to avoid.

const (
	// drainTimeout bounds step 1, and then steps 2–4 together: it is counted
	// twice. drainTimeout*2 + closeTimeout MUST be lower than the
	// orchestrator's own grace period — Kubernetes'
	// terminationGracePeriodSeconds, which defaults to 30s — or the process is
	// killed mid-drain and none of the ordering above ever happens. 10s twice
	// plus 5s leaves room to spare; raise the grace period before raising these.
	drainTimeout = 10 * time.Second
	// closeTimeout bounds step 5 only. Closing pools is fast; this exists so a
	// broker that has already gone away cannot hold the process open forever.
	closeTimeout = 5 * time.Second
)

func run(app *core.App, r role) error {
	opts := []core.RunnerOption{
		core.WithDrainTimeout(drainTimeout),
		core.WithCloseTimeout(closeTimeout),

		// BeforeStop runs once HTTP has drained and before the scheduler, the
		// consumers and the jobs stop. The pools are still open, so this is the
		// place to flush what requests left behind. It is too late to leave a
		// load balancer or to close long-lived streams: for that, catch the
		// signal yourself and cancel RunContext's context afterwards.
		core.BeforeStop(func(ctx context.Context) error {
			app.Log().Info("requests drained, flushing buffers")
			return nil // a real one would write them out, respecting ctx
		}),

		// AfterStop runs once the pools are closed, so it must not touch any of
		// them. It is for flushing something the framework does not own.
		core.AfterStop(func() {
			app.Log().Info("goodbye")
		}),
	}

	if r == roleAPI || r == roleAll {
		opts = append(opts, core.RunHTTP(newAPI(app)))
	}

	if r == roleWorker || r == roleAll {
		sc, err := newWorker(app)
		if err != nil {
			return err
		}
		// both, and RunJobs gets the same JobRunner the scheduler feeds. Passing
		// only the scheduler would stop the ticking and then close the pools
		// underneath runs that were still executing; passing both is what makes
		// step 4 wait for them.
		opts = append(opts, core.RunScheduler(sc), core.RunJobs(sc.Runner()))
	}

	// Run starts everything, logs what the process was assembled from, and
	// blocks until SIGINT or SIGTERM. SIGTERM is the one that matters: docker
	// stop, Kubernetes and systemd all send it, and a process that ignores it is
	// killed outright with every in-flight request.
	//
	// RunContext(ctx) is the same thing bounded by a context of your own — for a
	// test, or a process that decides to stop itself.
	return core.NewRunner(app, opts...).Run()
}

// Anything else with a Start and a Stop — a gRPC server, a metrics exporter, a
// third-party consumer — joins the sequence with core.RunService(s):
//
//	opts = append(opts, core.RunService(grpcServer))
//
// Start must not block. MQ consumers and pub/sub subscribers are the exception
// that needs nothing here: the App remembers them as it hands them out and stops
// them inside step 5, before it closes the connections they are reading from.
