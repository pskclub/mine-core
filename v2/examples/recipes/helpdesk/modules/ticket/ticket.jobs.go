package ticket

import (
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/modules/ticket/handler"
)

// JobCloseIdle is the nightly run. It lives here and not in notify or a jobs/
// folder: when a ticket closes is this module's rule, on this module's table.
const JobCloseIdle = "ticket.close-idle"

// #region cron
func (m *Module) Cron(sc *core.Scheduler) core.IError {
	return sc.Add(core.JobDef{
		Name:          JobCloseIdle,
		Description:   "close tickets the customer has not answered for 14 days",
		Schedule:      core.CronIn(handler.Bangkok, "0 2 * * *"),
		Timeout:       5 * time.Minute,
		MaxConcurrent: 1,
		Concurrency:   core.ConcurrencySkip,
	}, handler.New(m.notify).CloseIdle)
}

// #endregion cron
