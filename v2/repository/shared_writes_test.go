package repository_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
)

// Setting has two unique keys, so a test can tell which one refused a row. Its
// "key" column is a reserved word on MySQL: an expression that forgets to quote
// fails there.
type Setting struct {
	ID        string  `gorm:"primaryKey;size:36"`
	Scope     string  `gorm:"size:50;uniqueIndex:uq_settings_scope_key"`
	Key       string  `gorm:"size:50;uniqueIndex:uq_settings_scope_key"`
	Slug      *string `gorm:"size:50;uniqueIndex:uq_settings_slug"`
	Value     string  `gorm:"size:50"`
	Note      *string `gorm:"size:50"`
	Hits      int     `gorm:"check:ck_settings_hits,hits >= 0"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (Setting) TableName() string { return "settings" }

type Remark struct {
	ID        string `gorm:"primaryKey;size:36"`
	SettingID string `gorm:"size:36"`
	Setting   *Setting
}

func (Remark) TableName() string { return "remarks" }

// Sequenced has a key the database makes up. On postgres that turns the insert
// into INSERT ... RETURNING, where GORM counts rows another way.
type Sequenced struct {
	ID   uint   `gorm:"primaryKey"`
	Code string `gorm:"size:50;uniqueIndex:uq_sequenced_code"`
}

func (Sequenced) TableName() string { return "sequenced" }

var sharedModels = []any{&Setting{}, &Remark{}, &Sequenced{}}

// The suite runs on whatever coretest opens: sqlite, or postgres when
// TEST_DATABASE_URL is set. shared_writes_mysql_integration_test.go runs the
// same tests on MySQL.
func TestSharedWrites(t *testing.T) {
	runSharedWrites(t, func(t *testing.T) core.IContext {
		return coretest.NewContext(t, coretest.WithAutoMigrate(sharedModels...))
	})
}

func runSharedWrites(t *testing.T, open func(*testing.T) core.IContext) {
	for name, test := range map[string]func(*testing.T, core.IContext){
		"upsert replaces only what it names":         upsertReplacesOnlyWhatItNames,
		"upsert keeps what the new row does not say": upsertKeepsWhatTheNewRowDoesNotSay,
		"upsert computes from both rows":             upsertComputesFromBothRows,
		"upsert in batches":                          upsertInBatches,
		"upsert mistakes are errors":                 upsertMistakes,
		"upsert joins a transaction":                 upsertJoinsATransaction,
		"create if not exists":                       createIfNotExists,
		"create if not exists with a database key":   createIfNotExistsWithDatabaseKey,
		"affected counts a compare-and-swap":         affectedCompareAndSwap,
		"affected covers every write":                affectedCoversEveryWrite,
		"update columns leaves updated_at":           updateColumnsLeavesUpdatedAt,
		"violations name the constraint":             violationsNameTheConstraint,
	} {
		t.Run(name, func(t *testing.T) { test(t, open(t)) })
	}
}

func dialect(ctx core.IContext) string { return ctx.DB().Dialector.Name() }

func ptr[T any](v T) *T { return &v }

var longAgo = time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)

func seedSetting(t *testing.T, ctx core.IContext) Setting {
	t.Helper()
	s := Setting{ID: "first", Scope: "app", Key: "theme", Value: "light", Note: ptr("keep me"), Hits: 3,
		CreatedAt: longAgo, UpdatedAt: longAgo}
	require.Nil(t, repository.New[Setting](ctx).Create(&s))
	return s
}

func theSetting(t *testing.T, ctx core.IContext) Setting {
	t.Helper()
	s, err := repository.New[Setting](ctx).FindOne(map[string]any{"scope": "app", "key": "theme"})
	require.Nil(t, err)
	return *s
}

func upsertReplacesOnlyWhatItNames(t *testing.T, ctx core.IContext) {
	settings := repository.New[Setting](ctx)
	rule := repository.OnConflict("scope", "key").Update("value")

	require.Nil(t, settings.Upsert(&Setting{ID: "a", Scope: "app", Key: "lang", Value: "th"}, rule))
	n, err := settings.Count()
	require.Nil(t, err)
	assert.EqualValues(t, 1, n, "with nothing in the way an upsert is an insert")

	seedSetting(t, ctx)
	require.Nil(t, settings.Upsert(&Setting{ID: "second", Scope: "app", Key: "theme", Value: "dark", Hits: 99}, rule))

	got := theSetting(t, ctx)
	assert.Equal(t, "dark", got.Value)
	assert.Equal(t, "first", got.ID, "the row keeps its identity; other tables point at it")
	assert.Equal(t, 3, got.Hits, "a column nobody named is not touched")
	assert.True(t, got.CreatedAt.Equal(longAgo), "it was created once")
	assert.True(t, got.UpdatedAt.After(longAgo), "updated_at moves without being named, as it does for Updates")
}

func upsertKeepsWhatTheNewRowDoesNotSay(t *testing.T, ctx core.IContext) {
	seedSetting(t, ctx)
	settings := repository.New[Setting](ctx)
	rule := repository.OnConflict("scope", "key").Update("value").KeepIfNull("note")

	require.Nil(t, settings.Upsert(&Setting{ID: "x", Scope: "app", Key: "theme", Value: "dark"}, rule))
	require.NotNil(t, theSetting(t, ctx).Note, "a source that stopped sending the field must not blank it")
	assert.Equal(t, "keep me", *theSetting(t, ctx).Note)

	require.Nil(t, settings.Upsert(&Setting{ID: "x", Scope: "app", Key: "theme", Note: ptr("new")}, rule))
	assert.Equal(t, "new", *theSetting(t, ctx).Note, "a value that did come replaces the old one")
}

func upsertComputesFromBothRows(t *testing.T, ctx core.IContext) {
	seedSetting(t, ctx)
	rule := repository.OnConflict("scope", "key").
		Set("hits", gorm.Expr("? + ?", repository.Stored("hits"), repository.Incoming("hits"))).
		Set("note", gorm.Expr("CASE WHEN ? > ? THEN ? ELSE ? END",
			repository.Incoming("value"), "m", repository.Incoming("note"), repository.Stored("note"))).
		Set("slug", nil).
		Set("value", "fixed")

	require.Nil(t, repository.New[Setting](ctx).Upsert(
		&Setting{ID: "x", Scope: "app", Key: "theme", Value: "z", Note: ptr("z wins"), Hits: 4, Slug: ptr("s")}, rule))

	got := theSetting(t, ctx)
	assert.Equal(t, 7, got.Hits, "adding in the statement loses no concurrent hit")
	assert.Equal(t, "z wins", *got.Note)
	assert.Nil(t, got.Slug)
	assert.Equal(t, "fixed", got.Value)
}

func upsertInBatches(t *testing.T, ctx core.IContext) {
	seedSetting(t, ctx)
	settings := repository.New[Setting](ctx)
	rule := repository.OnConflict("scope", "key").Update("value")

	rows := []Setting{
		{ID: "1", Scope: "app", Key: "theme", Value: "dark"},
		{ID: "2", Scope: "app", Key: "lang", Value: "th"},
		{ID: "3", Scope: "app", Key: "zone", Value: "bkk"},
	}
	require.Nil(t, settings.UpsertInBatches(rows, 2, rule))
	n, err := settings.Count()
	require.Nil(t, err)
	assert.EqualValues(t, 3, n, "two new rows, one updated")
	assert.Equal(t, "dark", theSetting(t, ctx).Value)

	require.Nil(t, settings.UpsertInBatches(rows, 0, rule), "a zero size is one statement, not an endless loop")
	require.Nil(t, settings.UpsertInBatches(nil, 2, rule), "nothing to write is not a failure")

	bad := []Setting{
		{ID: "4", Scope: "app", Key: "new", Value: "x"},
		{ID: "5", Scope: "app", Key: "bad", Value: "x", Hits: -1},
	}
	require.NotNil(t, settings.UpsertInBatches(bad, 1, rule))
	exists, err := settings.Where("id = ?", "4").Exists()
	require.Nil(t, err)
	assert.False(t, exists, "a batch that fails takes the earlier ones back")
}

func upsertMistakes(t *testing.T, ctx core.IContext) {
	seedSetting(t, ctx)
	settings := repository.New[Setting](ctx)
	row := Setting{ID: "x", Scope: "app", Key: "theme", Value: "dark"}

	assert.NotNil(t, settings.Upsert(&row, repository.OnConflict("scope", "key")),
		"updating nothing would report success and write nothing")
	assert.NotNil(t, settings.Upsert(&row, repository.OnConflict().Update("value")),
		"MySQL would take this and postgres would not")
	assert.Equal(t, "light", theSetting(t, ctx).Value)
}

func upsertJoinsATransaction(t *testing.T, ctx core.IContext) {
	seedSetting(t, ctx)
	err := core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		require.Nil(t, repository.New[Setting](ctx).Upsert(
			&Setting{ID: "x", Scope: "app", Key: "theme", Value: "dark"},
			repository.OnConflict("scope", "key").Update("value")))
		return errBusiness
	})
	require.NotNil(t, err)
	assert.Equal(t, "light", theSetting(t, ctx).Value, "rolled back with everything else")
}

func createIfNotExists(t *testing.T, ctx core.IContext) {
	settings := repository.New[Setting](ctx)

	created, err := settings.CreateIfNotExists(&Setting{ID: "a", Scope: "app", Key: "theme", Value: "light"})
	require.Nil(t, err)
	assert.True(t, created)

	created, err = settings.CreateIfNotExists(&Setting{ID: "b", Scope: "app", Key: "theme", Value: "dark"})
	require.Nil(t, err, "the row being there is the answer, not a failure")
	assert.False(t, created)
	assert.Equal(t, "light", theSetting(t, ctx).Value, "the row that was there is left alone")

	n, err := settings.CreateIfNotExistsInBatches([]Setting{
		{ID: "c", Scope: "app", Key: "theme"}, {ID: "d", Scope: "app", Key: "lang"}, {ID: "e", Scope: "app", Key: "zone"},
	}, 2)
	require.Nil(t, err)
	assert.EqualValues(t, 2, n, "only the rows that were missing are counted, over every batch")

	n, err = settings.CreateIfNotExistsInBatches(nil, 2)
	require.Nil(t, err)
	assert.Zero(t, n)

	// forgiven on one index only
	require.Nil(t, settings.Create(&Setting{ID: "f", Scope: "app", Key: "slugged", Slug: ptr("taken")}))
	created, err = settings.CreateIfNotExists(&Setting{ID: "g", Scope: "app", Key: "other", Slug: ptr("taken")}, "scope", "key")
	assert.False(t, created)
	if dialect(ctx) == core.DriverMySQL {
		assert.Nil(t, err, "MySQL has no conflict target, so it forgives this one too")
	} else {
		assert.True(t, repository.IsUniqueViolation(err), "a collision nobody asked to forgive is still reported")
	}
}

func createIfNotExistsWithDatabaseKey(t *testing.T, ctx core.IContext) {
	if dialect(ctx) == core.DriverMySQL {
		var version string
		require.NoError(t, ctx.DB().Raw("SELECT VERSION()").Scan(&version).Error)
		if strings.Contains(version, "MariaDB") {
			t.Skip("MariaDB returns the row that was already there; CreateIfNotExists says so")
		}
	}
	rows := repository.New[Sequenced](ctx)

	first := Sequenced{Code: "a"}
	created, err := rows.CreateIfNotExists(&first)
	require.Nil(t, err)
	assert.True(t, created)
	assert.NotZero(t, first.ID, "the key the database made comes back")

	created, err = rows.CreateIfNotExists(&Sequenced{Code: "a"})
	require.Nil(t, err)
	assert.False(t, created)

	n, err := rows.CreateIfNotExistsInBatches([]Sequenced{{Code: "a"}, {Code: "b"}, {Code: "c"}}, 10)
	require.Nil(t, err)
	assert.EqualValues(t, 2, n)
}

func affectedCompareAndSwap(t *testing.T, ctx core.IContext) {
	seedSetting(t, ctx)
	swap := func() int64 {
		n, err := repository.New[Setting](ctx).Where("id = ? AND value = ?", "first", "light").
			Affected().Updates(map[string]any{"value": "dark"})
		require.Nil(t, err)
		return n
	}
	assert.EqualValues(t, 1, swap(), "the first caller moves it")
	assert.EqualValues(t, 0, swap(), "the second finds it moved, and can tell")
}

func affectedCoversEveryWrite(t *testing.T, ctx core.IContext) {
	settings := repository.New[Setting](ctx)
	for _, id := range []string{"a", "b", "c", "d"} {
		require.Nil(t, settings.Create(&Setting{ID: id, Scope: "s", Key: id}))
	}
	all := settings.Where("scope = ?", "s")

	check := func(what string, want int64, n int64, err core.IError) {
		t.Helper()
		require.Nil(t, err, what)
		assert.Equal(t, want, n, what)
	}
	n, err := all.Affected().Update("value", "1")
	check("Update", 4, n, err)
	n, err = all.Affected().UpdateColumn("value", "2")
	check("UpdateColumn", 4, n, err)
	n, err = all.Affected().UpdateColumns(map[string]any{"value": "3"})
	check("UpdateColumns", 4, n, err)
	n, err = settings.Affected().Exec("UPDATE settings SET value = '4' WHERE id IN ?", []string{"a", "b"})
	check("Exec", 2, n, err)
	n, err = settings.Where("id = ?", "a").Affected().Delete()
	check("Delete", 1, n, err)
	n, err = settings.Affected().Delete("id = ?", "b")
	check("Delete with its own condition", 1, n, err)
	n, err = settings.Where("id = ?", "nobody").Affected().HardDelete()
	check("HardDelete", 0, n, err)

	n, err = settings.Where("id = ?", "c").Affected().Update("hits", -1)
	assert.NotNil(t, err)
	assert.Zero(t, n)
}

func updateColumnsLeavesUpdatedAt(t *testing.T, ctx core.IContext) {
	seedSetting(t, ctx)
	one := repository.New[Setting](ctx).Where("id = ?", "first")

	require.Nil(t, one.UpdateColumn("hits", 4))
	require.Nil(t, one.UpdateColumns(map[string]any{"value": "dark"}))
	got := theSetting(t, ctx)
	assert.Equal(t, 4, got.Hits)
	assert.Equal(t, "dark", got.Value)
	assert.True(t, got.UpdatedAt.Equal(longAgo), "a counter is not an edit of the record")
}

func violationsNameTheConstraint(t *testing.T, ctx core.IContext) {
	settings := repository.New[Setting](ctx)
	require.Nil(t, settings.Create(&Setting{ID: "a", Scope: "app", Key: "theme", Slug: ptr("for key 'x.y'")}))
	// sqlite's GORM driver keeps only that a key was refused, not which
	named := func(name string) string {
		if dialect(ctx) == "sqlite" {
			return ""
		}
		return name
	}

	err := settings.Create(&Setting{ID: "b", Scope: "app", Key: "theme"})
	require.NotNil(t, err)
	assert.Equal(t, errmsgs.DuplicateKey.GetCode(), err.GetCode(), "the answer a client gets has not changed")
	name, ok := repository.UniqueViolation(err)
	assert.True(t, ok)
	assert.Equal(t, named("uq_settings_scope_key"), name)

	err = settings.Create(&Setting{ID: "c", Scope: "app", Key: "other", Slug: ptr("for key 'x.y'")})
	name, ok = repository.UniqueViolation(err)
	assert.True(t, ok)
	assert.Equal(t, named("uq_settings_slug"), name, "the value may look like the message around it")

	raw := ctx.DB().Create(&Setting{ID: "d", Scope: "app", Key: "theme"}).Error
	name, ok = repository.UniqueViolation(raw)
	assert.True(t, ok, "a service that writes through *gorm.DB asks the same question")
	assert.Equal(t, named("uq_settings_scope_key"), name)
	assert.ErrorIs(t, raw, gorm.ErrDuplicatedKey, "existing checks keep working")

	err = settings.Create(&Setting{ID: "e", Scope: "app", Key: "neg", Hits: -1})
	require.NotNil(t, err)
	name, ok = repository.CheckViolation(err)
	assert.True(t, ok)
	assert.Equal(t, "ck_settings_hits", name)
	assert.False(t, repository.IsUniqueViolation(err), "one kind is not another")

	if dialect(ctx) == "sqlite" {
		return // foreign keys are off there
	}
	err = repository.New[Remark](ctx).Create(&Remark{ID: "r", SettingID: "nobody"})
	name, ok = repository.ForeignKeyViolation(err)
	assert.True(t, ok)
	assert.Equal(t, "fk_remarks_setting", name, "the child without a parent")

	require.Nil(t, repository.New[Remark](ctx).Create(&Remark{ID: "r", SettingID: "a"}))
	name, ok = repository.ForeignKeyViolation(settings.Where("id = ?", "a").HardDelete())
	assert.True(t, ok)
	assert.Equal(t, "fk_remarks_setting", name, "the parent with a child")
}
