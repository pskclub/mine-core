package core

import (
	"errors"
	"testing"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMySQLDialector_keepsTheDriversError(t *testing.T) {
	dial := openMySQL("u:p@tcp(127.0.0.1:3306)/db")
	assert.Equal(t, DriverMySQL, dial.Name())
	translator, ok := dial.(gorm.ErrorTranslator)
	require.True(t, ok, "without it GORM leaves every error untranslated")
	_, ok = dial.(gorm.SavePointerDialectorInterface)
	assert.True(t, ok, "wrapping must not cost the dialector its savepoints")

	refused := &mysqldriver.MySQLError{Number: 1062, Message: "Duplicate entry 'ann@example.com' for key 'users.users_email_key'"}
	err := translator.Translate(refused)
	assert.ErrorIs(t, err, gorm.ErrDuplicatedKey)
	var driver *mysqldriver.MySQLError
	require.ErrorAs(t, err, &driver)
	assert.Equal(t, refused, driver)

	// what a log line and a Sentry event are made of
	for e := err; e != nil; e = errors.Unwrap(e) {
		assert.NotContains(t, e.Error(), "ann@example.com", "the message quotes the value that collided")
	}
	assert.Equal(t, gorm.ErrDuplicatedKey, RootCause(err))

	deadlock := &mysqldriver.MySQLError{Number: 1213, Message: "Deadlock found"}
	assert.Equal(t, error(deadlock), translator.Translate(deadlock), "what GORM has no word for stays as it is")
	other := errors.New("bad connection")
	assert.Equal(t, other, translator.Translate(other))
}
