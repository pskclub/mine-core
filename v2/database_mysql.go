package core

import (
	"errors"

	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// openMySQL is mysql.Open with a dialector that does not throw the driver's
// error away when it translates it. The postgres driver keeps both, so without
// this only MySQL cannot say which unique key refused a row.
func openMySQL(dsn string) gorm.Dialector {
	d, ok := mysql.Open(dsn).(*mysql.Dialector)
	if !ok {
		return mysql.Open(dsn)
	}
	return mysqlDialector{d}
}

type mysqlDialector struct{ *mysql.Dialector }

func (d mysqlDialector) Translate(err error) error {
	translated := d.Dialector.Translate(err)
	var driver *mysqldriver.MySQLError
	if !errors.As(err, &driver) || errors.As(translated, &driver) {
		return translated
	}
	return &translatedError{sentinel: translated, driver: err}
}

// translatedError is GORM's sentinel to errors.Is and the driver's error to
// errors.As. It prints and unwraps as the sentinel alone: MySQL's own message
// quotes the duplicate value, which may be somebody's email, and the chain is
// what the log and Sentry walk.
type translatedError struct{ sentinel, driver error }

func (e *translatedError) Error() string      { return e.sentinel.Error() }
func (e *translatedError) Unwrap() error      { return e.sentinel }
func (e *translatedError) As(target any) bool { return errors.As(e.driver, target) }
