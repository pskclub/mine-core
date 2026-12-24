package core

import (
	"fmt"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type loggedPerson struct {
	ID        uint
	CitizenID string
}

func (loggedPerson) TableName() string { return "people" }

// A slow query is logged by default, with whatever it was looking for written
// into it. A service holding ID numbers needs the statement without them, on
// that connection and not on the one next to it.
func TestHideSQLValues_isPerConnection(t *testing.T) {
	const citizenID = "1103700000000"
	open := func() (*gorm.DB, captureLogger) {
		rec, _ := newCapture()
		db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
			Logger: NewGormLogger(rec, gormlogger.Info, 0),
		})
		require.NoError(t, err)
		require.NoError(t, db.AutoMigrate(&loggedPerson{}))
		return db, rec
	}
	hiding, hidden := open()
	require.NoError(t, hideSQLValues(hiding))
	showing, shown := open()

	// each of these reaches the log by a road of its own; Scan's goes around
	// the connection's logger, and Debug replaces it
	for name, run := range map[string]func(db *gorm.DB) error{
		"create": func(db *gorm.DB) error { return db.Create(&loggedPerson{CitizenID: citizenID}).Error },
		"find": func(db *gorm.DB) error {
			return db.Where("citizen_id = ?", citizenID).Find(&[]loggedPerson{}).Error
		},
		"debug": func(db *gorm.DB) error {
			return db.Debug().Where("citizen_id = ?", citizenID).Find(&[]loggedPerson{}).Error
		},
		"scan": func(db *gorm.DB) error {
			return db.Model(&loggedPerson{}).Where("citizen_id = ?", citizenID).Scan(&[]loggedPerson{}).Error
		},
		"raw scan in a transaction": func(db *gorm.DB) error {
			return db.Transaction(func(tx *gorm.DB) error {
				var got string
				return tx.Raw("SELECT ? AS citizen_id", citizenID).Scan(&got).Error
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			*hidden.lines, *shown.lines = nil, nil
			require.NoError(t, run(hiding))
			require.NoError(t, run(showing))

			require.NotEmpty(t, hidden.sql(), "the statement itself is still logged")
			assert.NotContains(t, fmt.Sprint(hidden.sql()), citizenID)
			assert.Contains(t, fmt.Sprint(hidden.sql()), "citizen_id")
			assert.Contains(t, fmt.Sprint(shown.sql()), citizenID, "the default is unchanged")
		})
	}
}

func TestDBLogHideValues_isReadFromTheEnvironment(t *testing.T) {
	assert.False(t, mustEnv(t, map[string]string{"ENV": "test"}).Config().DBLogHideValues)
	assert.True(t, mustEnv(t, map[string]string{"ENV": "test", "DB_LOG_HIDE_VALUES": "true"}).Config().DBLogHideValues)
}
