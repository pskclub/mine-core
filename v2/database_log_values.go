package core

import (
	"context"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// hiddenValuesKey marks the statement of a connection that logs no values.
type hiddenValuesKey struct{}

// Scan does not log through the connection's logger. It runs the query under a
// recorder of gorm's own and hands our Trace the finished text, values already
// written in, so gormLogger.ParamsFilter is never asked. What the recorder asks
// is this hook, which is one for the whole process: it is set once, here, and
// acts only on statements marked by hideSQLValues, so a connection that shows
// its values keeps showing them. A filter somebody else installed still runs.
func init() {
	next := gormlogger.RecorderParamsFilter
	gormlogger.RecorderParamsFilter = func(ctx context.Context, sql string, params ...any) (string, []any) {
		if ctx != nil && ctx.Value(hiddenValuesKey{}) != nil {
			return sql, nil
		}
		if next == nil {
			return sql, params
		}
		return next(ctx, sql, params...)
	}
}

// hideSQLValues makes db log its statements with placeholders. Only bound
// values can be left out: one concatenated into the SQL is part of the
// statement.
func hideSQLValues(db *gorm.DB) error {
	if g, ok := db.Logger.(*gormLogger); ok {
		cp := *g
		cp.hideValues = true
		db.Logger = &cp
	}
	// Scan goes through the row callbacks, whatever the query looks like
	return db.Callback().Row().Before("gorm:row").Register("core:hide_values", func(tx *gorm.DB) {
		tx.Statement.Context = context.WithValue(tx.Statement.Context, hiddenValuesKey{}, true)
	})
}
