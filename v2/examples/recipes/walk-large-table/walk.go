// Package walklargetable fills a new column for every row of a table that is far
// too big to load, in a job that can be stopped at any point and carry on later.
package walklargetable

import (
	"fmt"
	"time"
	"unicode/utf8"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
)

// JobName also names the checkpoint row, so each walk keeps its own place.
const JobName = "articles.fill-reading-minutes"

const (
	batchSize      = 500
	runesPerMinute = 1000 // Thai has no spaces between words, so count characters
)

type Article struct {
	ID             string    `json:"id" gorm:"column:id;type:uuid;primaryKey"`
	Body           string    `json:"body" gorm:"column:body"`
	ReadingMinutes int64     `json:"reading_minutes" gorm:"column:reading_minutes"`
	UpdatedAt      time.Time `json:"updated_at" gorm:"column:updated_at"`
}

func (Article) TableName() string { return "articles" }

// Checkpoint is how far a walk has got. The row exists only while a walk is
// unfinished.
type Checkpoint struct {
	Name      string    `gorm:"column:name;primaryKey;size:100"`
	LastID    string    `gorm:"column:last_id"`
	Done      int64     `gorm:"column:done"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (Checkpoint) TableName() string { return "walk_checkpoints" }

// #region job
func Register(reg *core.JobRegistry) core.IError {
	return reg.Register(core.JobDef{
		Name:    JobName,
		Timeout: time.Hour, // the default is 5 minutes
		// a timed-out or failed attempt is retried, and carries on from the checkpoint
		MaxAttempts: 5,
		// two walks at once would overwrite each other's checkpoint
		MaxConcurrent: 1,
		Concurrency:   core.ConcurrencySkip,
	}, func(c core.ICronjobContext) error {
		done, err := FillReadingMinutes(c, batchSize, c.Progress)
		if err != nil {
			return err
		}
		c.Log().Info("reading minutes filled", "articles", done)
		c.SetResult(map[string]any{"articles": done})
		return nil
	})
}

// #endregion job

// #region walk
func FillReadingMinutes(ctx core.IContext, size int, report func(percent int, message string)) (int64, core.IError) {
	total, err := repository.New[Article](ctx).Count()
	if err != nil {
		return 0, err
	}
	cp := Checkpoint{Name: JobName}
	if err := repository.New[Checkpoint](ctx).FindOneOrInit(&cp, "name = ?", JobName); err != nil {
		return 0, err
	}

	for {
		// a job's ctx ends on cancel, timeout and deploy: same signal as c.IsStopping()
		if err := ctx.Err(); err != nil {
			return cp.Done, core.Wrap(err, "fill reading minutes: stopped")
		}

		q := repository.New[Article](ctx).Select("id", "body").Order("id").Limit(size)
		if cp.LastID != "" { // postgres refuses to compare a uuid with ""
			q = q.Where("id > ?", cp.LastID)
		}
		batch, err := q.FindAll()
		if err != nil {
			return cp.Done, err
		}
		if len(batch) == 0 {
			break
		}

		next := Checkpoint{Name: cp.Name, LastID: batch[len(batch)-1].ID, Done: cp.Done + int64(len(batch))}
		if err := saveBatch(ctx, batch, next); err != nil {
			return cp.Done, err
		}
		cp = next
		report(int(min(cp.Done*100/max(total, 1), 100)), fmt.Sprintf("%d/%d", cp.Done, total))
	}

	// finished: the next run starts from the top
	return cp.Done, repository.New[Checkpoint](ctx).Delete("name = ?", cp.Name)
}

// #endregion walk

// #region batch
// saveBatch commits the rows and the checkpoint together: a crash in between can
// neither skip a batch nor count it twice.
func saveBatch(ctx core.IContext, batch []Article, next Checkpoint) core.IError {
	return core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		for _, a := range batch {
			minutes := int64(utf8.RuneCountInString(a.Body)/runesPerMinute + 1)
			err := repository.New[Article](ctx).
				Where("id = ?", a.ID).
				UpdateColumn("reading_minutes", minutes) // not Update: nobody edited the article, so updated_at stays
			if err != nil {
				return err
			}
		}
		return repository.New[Checkpoint](ctx).
			Upsert(&next, repository.OnConflict("name").Update("last_id", "done"))
	})
}

// #endregion batch
