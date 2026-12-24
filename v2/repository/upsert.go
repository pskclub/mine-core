package repository

import (
	"errors"
	"slices"

	core "github.com/pskclub/mine-core/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

// Conflict says what an upsert does with a row that is already there. Build one
// with OnConflict; each method returns a copy, so a base rule can be shared.
type Conflict struct {
	columns []string
	set     clause.Set
}

// OnConflict names the columns of the unique index (or primary key) that decide
// whether a row is already there.
//
// Postgres and sqlite look at that index alone: a row refused by another one is
// still an error. MySQL has no way to name an index and updates on a collision
// with any of them, so a table with two unique keys needs care there.
func OnConflict(columns ...string) Conflict {
	return Conflict{columns: slices.Clone(columns)}
}

// Update overwrites these columns with the values of the new row.
func (c Conflict) Update(columns ...string) Conflict {
	for _, col := range columns {
		c = c.Set(col, Incoming(col))
	}
	return c
}

// KeepIfNull overwrites these columns too, unless the new value is NULL: a feed
// that stops sending a field does not blank what an earlier read stored.
func (c Conflict) KeepIfNull(columns ...string) Conflict {
	for _, col := range columns {
		c = c.Set(col, gorm.Expr("COALESCE(?, ?)", Incoming(col), Stored(col)))
	}
	return c
}

// Set gives one column a value, or an expression over the two rows:
//
//	Set("hits", gorm.Expr("? + ?", repository.Stored("hits"), repository.Incoming("hits")))
//
// Naming a column again replaces what was said before; the database would refuse
// a statement assigning it twice.
//
// MySQL assigns left to right, and Stored of a column already assigned reads its
// new value. Put the expressions that read a column before the one that sets it.
func (c Conflict) Set(column string, value any) Conflict {
	next := slices.DeleteFunc(slices.Clone(c.set), func(a clause.Assignment) bool {
		return a.Column.Name == column
	})
	c.set = append(next, clause.Assignment{Column: clause.Column{Name: column}, Value: value})
	return c
}

func (c Conflict) has(column string) bool {
	return slices.ContainsFunc(c.set, func(a clause.Assignment) bool { return a.Column.Name == column })
}

// Incoming is the value the new row brought for column, for use in Set. Writing
// "excluded.name" by hand works on postgres and sqlite and fails on MySQL.
func Incoming(column string) clause.Expression { return incoming(column) }

type incoming string

func (c incoming) Build(b clause.Builder) {
	if stmt, ok := b.(*gorm.Statement); ok && stmt.Dialector.Name() == core.DriverMySQL {
		_, _ = b.WriteString("VALUES(")
		b.WriteQuoted(clause.Column{Name: string(c)})
		_ = b.WriteByte(')')
		return
	}
	b.WriteQuoted(clause.Column{Table: "excluded", Name: string(c)})
}

// Stored is the value already in the table for column, for use in Set. It is
// qualified with the table's name, without which postgres calls it ambiguous.
func Stored(column string) clause.Expression { return stored(column) }

type stored string

func (c stored) Build(b clause.Builder) {
	b.WriteQuoted(clause.Column{Table: clause.CurrentTable, Name: string(c)})
}

// Upsert inserts m, or updates the row it collides with, in one statement: two
// callers racing for the same key both succeed, which FindOneOrCreate cannot say.
//
//	err := settings.Upsert(&row, repository.OnConflict("key").Update("value"))
//
// The model's updated_at moves along without being named, as it does for
// Updates.
//
// After an update m is what was sent, not what is stored: an id generated in Go
// or a created_at is not the row's. Read the row again when they matter.
func (r *Repo[M]) Upsert(m *M, on Conflict) core.IError {
	db, err := r.onConflict(on)
	if err != nil {
		return err
	}
	return mapErr(db.Create(m).Error)
}

// UpsertInBatches is Upsert for many rows, batchSize to a statement, all or
// nothing. No rows is not an error, and a batchSize below 1 sends one statement.
//
// Two rows with the same key in one batch are refused by postgres and resolved
// to the last one by MySQL: drop the duplicates first.
func (r *Repo[M]) UpsertInBatches(rows []M, batchSize int, on Conflict) core.IError {
	db, err := r.onConflict(on)
	if err != nil || len(rows) == 0 {
		return err
	}
	return mapErr(db.CreateInBatches(&rows, batchOf(rows, batchSize)).Error)
}

// CreateIfNotExists inserts m unless a unique index already holds its key, and
// reports whether it did. The row that is there is left alone.
//
// Name columns to forgive a collision on that index only, and still hear about
// one on any other. MySQL cannot tell them apart and forgives all.
//
// The answer is not reliable with clientFoundRows=true in a MySQL DSN, nor on
// MariaDB 10.5 and later when the database makes the key (AUTO_INCREMENT): both
// count the row that was already there, and created is always true.
func (r *Repo[M]) CreateIfNotExists(m *M, columns ...string) (created bool, err core.IError) {
	res := r.session().Clauses(doNothing(columns)).Create(m)
	return res.Error == nil && res.RowsAffected > 0, mapErr(res.Error)
}

// CreateIfNotExistsInBatches is CreateIfNotExists for many rows, and returns how
// many were inserted. No rows is not an error.
func (r *Repo[M]) CreateIfNotExistsInBatches(rows []M, batchSize int, columns ...string) (int64, core.IError) {
	if len(rows) == 0 {
		return 0, nil
	}
	res := r.session().Clauses(doNothing(columns)).CreateInBatches(&rows, batchOf(rows, batchSize))
	if res.Error != nil {
		return 0, mapErr(res.Error)
	}
	return res.RowsAffected, nil
}

var (
	errConflictColumns = errors.New("repository: OnConflict needs the columns of a unique index")
	errConflictUpdate  = errors.New("repository: an upsert that updates nothing; use CreateIfNotExists")
)

// onConflict checks the rule before the database sees it. MySQL would accept
// both mistakes, so a service tested there would first fail on postgres, and
// GORM turns "update nothing" into a no-op that looks like a write.
func (r *Repo[M]) onConflict(on Conflict) (*gorm.DB, core.IError) {
	if len(on.columns) == 0 {
		return nil, mapErr(errConflictColumns)
	}
	if len(on.set) == 0 {
		return nil, mapErr(errConflictUpdate)
	}
	db := r.session()
	col, err := updatedAtColumn(db, new(M))
	if err != nil {
		return nil, mapErr(err)
	}
	if col != "" && !on.has(col) {
		on = on.Update(col)
	}
	return db.Clauses(clause.OnConflict{Columns: columnsOf(on.columns), DoUpdates: on.set}), nil
}

// updatedAtColumn is the column GORM keeps the update time in, "" when the model
// has none.
func updatedAtColumn(db *gorm.DB, model any) (string, error) {
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(model); err != nil {
		return "", err
	}
	i := slices.IndexFunc(stmt.Schema.Fields, func(f *schema.Field) bool {
		return f.AutoUpdateTime > 0 && f.DBName != ""
	})
	if i < 0 {
		return "", nil
	}
	return stmt.Schema.Fields[i].DBName, nil
}

func doNothing(columns []string) clause.OnConflict {
	return clause.OnConflict{Columns: columnsOf(columns), DoNothing: true}
}

func columnsOf(names []string) []clause.Column {
	out := make([]clause.Column, 0, len(names))
	for _, name := range names {
		out = append(out, clause.Column{Name: name})
	}
	return out
}

// batchOf keeps a zero size from looping forever inside GORM.
func batchOf[M any](rows []M, size int) int {
	if size < 1 {
		return len(rows)
	}
	return size
}
