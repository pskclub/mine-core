package jobstore

import (
	core "github.com/pskclub/mine-core/v2"
	"gorm.io/gorm"
)

// Migrate creates (or updates) the two job tables, including the indexes the
// runner relies on: (job_name, status) for listings, (status, scheduled_at) for
// the queue poll, and (run_id, seq) for log paging.
//
// The columns created as text (params, result, error, message, attrs) keep
// whatever type they already have: a table whose params is jsonb stays jsonb.
//
// core never runs this for you — most services own their migrations. Call it at
// boot in small services; elsewhere run it once against a scratch database and
// take the resulting DDL into your own migration tool.
func Migrate(db *gorm.DB, opts ...Option) core.IError {
	cfg := newConfig(opts...)
	if err := migrateTable(db, cfg.runsTable, &core.JobRun{}); err != nil {
		return core.Wrap(err, "jobstore: migrate runs table")
	}
	if err := migrateTable(db, cfg.logsTable, &core.JobLog{}); err != nil {
		return core.Wrap(err, "jobstore: migrate logs table")
	}
	return nil
}

// migrateTable is AutoMigrate, except that it never alters an existing text
// column.
//
// AutoMigrate would turn a service's jsonb back into text at every boot,
// rewriting the table under an exclusive lock while the other replicas poll it,
// and would shrink a longtext on mysql. Runs are read the same from any of them,
// so there is nothing to gain. AutoMigrate has no hook to skip a column, and
// wrapping the dialector to add one drops the optional interfaces GORM looks for
// on a migrator, so the loop is spelled out.
func migrateTable(db *gorm.DB, table string, model any) error {
	db = db.Table(table)
	m := db.Migrator()
	if !m.HasTable(model) {
		return m.AutoMigrate(model)
	}

	stmt := &gorm.Statement{DB: db}
	if err := stmt.ParseWithSpecialTableName(model, table); err != nil {
		return err
	}
	columns, err := m.ColumnTypes(model)
	if err != nil {
		return err
	}
	existing := make(map[string]gorm.ColumnType, len(columns))
	for _, c := range columns {
		existing[c.Name()] = c
	}

	for _, name := range stmt.Schema.DBNames {
		field := stmt.Schema.FieldsByDBName[name]
		column, found := existing[name]
		switch {
		case !found:
			err = m.AddColumn(model, name)
		case field.DataType == "text": // the tag's type:text; sized strings are "string"
		default:
			err = m.MigrateColumn(model, field, column)
		}
		if err != nil {
			return err
		}
	}
	for _, idx := range stmt.Schema.ParseIndexes() {
		if m.HasIndex(model, idx.Name) {
			continue
		}
		if err := m.CreateIndex(model, idx.Name); err != nil {
			return err
		}
	}
	return nil
}
