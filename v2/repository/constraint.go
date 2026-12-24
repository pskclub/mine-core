package repository

import (
	"errors"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	core "github.com/pskclub/mine-core/v2"
	"gorm.io/gorm"
)

// UniqueViolation reports whether err is the database refusing a duplicate, and
// which unique index refused it, for a write that can collide on more than one:
//
//	err := users.Create(&u)
//	switch name, _ := repository.UniqueViolation(err); name {
//	case "users_email_key":
//	    return emsgs.EmailTaken
//	case "users_username_key":
//	    return emsgs.UsernameTaken
//	}
//
// It reads errors from a repository and from a bare *gorm.DB alike. The name is
// the database's own: on postgres the index or constraint, on MySQL the key
// without its table ("PRIMARY" for the primary key).
//
// The name is empty when the driver did not give one: always on sqlite, and on a
// MySQL connection not opened by core.NewDatabase. ok still holds.
func UniqueViolation(err error) (constraint string, ok bool) {
	return violationOf(err, uniqueViolation)
}

// IsUniqueViolation is UniqueViolation when which index does not matter.
func IsUniqueViolation(err error) bool {
	_, ok := UniqueViolation(err)
	return ok
}

// ForeignKeyViolation reports whether err is a foreign key refusing the write,
// and which one. See UniqueViolation for when the name is empty.
func ForeignKeyViolation(err error) (constraint string, ok bool) {
	return violationOf(err, foreignKeyViolation)
}

// CheckViolation reports whether err is a CHECK refusing the row, and which one.
// On postgres that includes a trigger raising check_violation with a CONSTRAINT.
func CheckViolation(err error) (constraint string, ok bool) {
	return violationOf(err, checkViolation)
}

// ExclusionViolation reports whether err is a postgres EXCLUDE constraint
// refusing the row, and which one. The repository answers it with a 500, as it
// has no sentinel in GORM: a service that expects one maps it here.
func ExclusionViolation(err error) (constraint string, ok bool) {
	return violationOf(err, exclusionViolation)
}

type violation uint8

const (
	noViolation violation = iota
	uniqueViolation
	foreignKeyViolation
	checkViolation
	exclusionViolation
)

func violationOf(err error, want violation) (string, bool) {
	kind, name := classify(err)
	if kind != want {
		return "", false
	}
	return name, true
}

// classify asks the driver's error first, since only that has the name, and
// GORM's sentinels second.
func classify(err error) (violation, string) {
	if err == nil {
		return noViolation, ""
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pgViolations[pg.Code], pg.ConstraintName
	}
	var my *mysql.MySQLError
	if errors.As(err, &my) {
		kind := mysqlViolations[my.Number]
		return kind, mysqlConstraint(kind, my.Message)
	}
	switch {
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return uniqueViolation, ""
	case errors.Is(err, gorm.ErrForeignKeyViolated):
		return foreignKeyViolation, ""
	case errors.Is(err, gorm.ErrCheckConstraintViolated):
		return checkViolation, ""
	}
	return sqliteCheck(err)
}

var pgViolations = map[string]violation{
	"23505": uniqueViolation,
	"23503": foreignKeyViolation,
	"23514": checkViolation,
	"23P01": exclusionViolation,
}

var mysqlViolations = map[uint16]violation{
	1062: uniqueViolation,
	1216: foreignKeyViolation, // the two older numbers name no constraint
	1217: foreignKeyViolation,
	1451: foreignKeyViolation,
	1452: foreignKeyViolation,
	3819: checkViolation,
	4025: checkViolation, // MariaDB
}

// mysqlConstraint takes the name out of the message, the only place MySQL puts
// it. A server set to another language still leaves the quotes in place, but one
// that words it differently gives "", never a wrong name.
//
//	Duplicate entry 'a@b.c' for key 'users.users_email_key'
//	... foreign key constraint fails (`db`.`orders`, CONSTRAINT `orders_user_fk` FOREIGN KEY ...
//	Check constraint 'orders_total_check' is violated.
//	CONSTRAINT `orders_total_check` failed for `db`.`orders`
func mysqlConstraint(kind violation, msg string) string {
	switch kind {
	case uniqueViolation:
		// from the end: the entry itself may hold the same words
		_, key, ok := cutLast(msg, " for key '")
		if !ok {
			return ""
		}
		key = strings.TrimSuffix(key, "'")
		if _, name, qualified := strings.Cut(key, "."); qualified {
			return name // 8.0.19 put the table in front
		}
		return key
	case foreignKeyViolation, checkViolation:
		if name := between(msg, "CONSTRAINT `", "`"); name != "" {
			return name
		}
		return between(msg, "Check constraint '", "'")
	}
	return ""
}

// sqliteCheck covers the default database of coretest, whose GORM driver
// translates every violation but this one.
func sqliteCheck(err error) (violation, string) {
	_, name, ok := strings.Cut(core.RootCause(err).Error(), "CHECK constraint failed: ")
	if !ok {
		return noViolation, ""
	}
	name, _, _ = strings.Cut(name, " (")
	return checkViolation, name
}

func cutLast(s, sep string) (before, after string, found bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

func between(s, open, end string) string {
	_, rest, ok := strings.Cut(s, open)
	if !ok {
		return ""
	}
	name, _, ok := strings.Cut(rest, end)
	if !ok {
		return ""
	}
	return name
}
