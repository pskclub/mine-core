// Package hidepersonaldata keeps ID numbers, phones and tokens out of logs,
// errors and Sentry, by making the masked form the one you get by accident.
package hidepersonaldata

import (
	"encoding/json"
	"log/slog"
	"strings"
)

// #region personal

// Personal is a string that shows its last four characters wherever it is
// printed: logs, error messages, JSON. The real value takes a Reveal, which is
// easy to search for in a review.
type Personal string

func (p Personal) Reveal() string { return string(p) }

func (p Personal) String() string {
	r := []rune(p)
	const shown = 4
	if len(r) <= shown*2 { // too short to show a part without giving it away
		return strings.Repeat("•", len(r))
	}
	return strings.Repeat("•", len(r)-shown) + string(r[len(r)-shown:])
}

// GoString covers %#v, which skips String.
func (p Personal) GoString() string { return p.String() }

// LogValue is what the logger asks for, on stdout and on the way to Sentry.
func (p Personal) LogValue() slog.Value { return slog.StringValue(p.String()) }

// MarshalJSON covers a whole struct handed to the logger or to c.JSON.
func (p Personal) MarshalJSON() ([]byte, error) { return json.Marshal(p.String()) }

// There is no Value method on purpose. The database stores the real string
// without one, while GORM would print what Value returns into the SQL log.

// #endregion personal
