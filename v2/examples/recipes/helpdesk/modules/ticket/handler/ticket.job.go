package handler

import (
	"time"

	core "github.com/pskclub/mine-core/v2"
)

const idleDays = 14

// Bangkok is a fixed offset because Thailand has no daylight saving, and because
// time.LoadLocation fails in an image that ships without tzdata.
var Bangkok = time.FixedZone("Asia/Bangkok", 7*60*60)

// #region job
// CloseIdle counts whole days in Bangkok, so a run at 02:00 and a replay at noon
// close the same tickets.
func (h *TicketHandler) CloseIdle(c core.ICronjobContext) error {
	y, m, d := time.Now().In(Bangkok).Date()
	cutoff := time.Date(y, m, d-idleDays, 0, 0, 0, 0, Bangkok)

	closed, err := h.tickets(c).CloseIdle(cutoff)
	if err != nil {
		return err
	}
	// logged at zero too: a job that only speaks when it found something looks
	// exactly like a job that died
	c.Log().Info("idle tickets closed", "closed", closed, "idle_since", cutoff)
	c.SetResult(map[string]int64{"closed": closed})
	return nil
}

// #endregion job
