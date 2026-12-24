package repository

import (
	core "github.com/pskclub/mine-core/v2"
	"gorm.io/gorm"
)

// Affected is the write side of a repository that also answers how many rows a
// write touched. Get one from Repo.Affected.
type Affected[M core.IModel] struct {
	repo *Repo[M]
}

// Affected goes before the last call of a chain when the number of rows is the
// answer — a compare-and-swap, a purge that reports its work:
//
//	n, err := orders.Where("id = ? AND status = ?", id, "pending").
//	    Affected().Updates(map[string]any{"status": "cancelled"})
//	if err == nil && n == 0 {
//	    // no such order, or somebody moved it first
//	}
//
// MySQL counts the rows whose values changed, not the ones that matched: an
// update writing what is already there answers 0, where postgres answers 1. A
// swap that changes the column it tests is safe on both. Otherwise add
// clientFoundRows=true to the DSN, after reading what CreateIfNotExists says of
// it.
func (r *Repo[M]) Affected() Affected[M] { return Affected[M]{repo: r} }

// Update sets one column.
func (a Affected[M]) Update(column string, value any) (int64, core.IError) {
	return counted(a.repo.session().Update(column, value))
}

// Updates applies the non-zero fields of a struct, or a map.
func (a Affected[M]) Updates(values any) (int64, core.IError) {
	return counted(a.repo.session().Updates(values))
}

// UpdateColumn is Update without hooks and without touching updated_at.
func (a Affected[M]) UpdateColumn(column string, value any) (int64, core.IError) {
	return counted(a.repo.session().UpdateColumn(column, value))
}

// UpdateColumns is Updates without hooks and without touching updated_at.
func (a Affected[M]) UpdateColumns(values any) (int64, core.IError) {
	return counted(a.repo.session().UpdateColumns(values))
}

// Delete soft-deletes when the model can, as Repo.Delete does.
func (a Affected[M]) Delete(conds ...any) (int64, core.IError) {
	return counted(a.repo.session().Delete(new(M), conds...))
}

// HardDelete permanently deletes matching records.
func (a Affected[M]) HardDelete(conds ...any) (int64, core.IError) {
	return counted(a.repo.session().Unscoped().Delete(new(M), conds...))
}

// Exec runs a raw statement.
func (a Affected[M]) Exec(sql string, values ...any) (int64, core.IError) {
	return counted(a.repo.session().Exec(sql, values...))
}

func counted(res *gorm.DB) (int64, core.IError) {
	if res.Error != nil {
		return 0, mapErr(res.Error)
	}
	return res.RowsAffected, nil
}
