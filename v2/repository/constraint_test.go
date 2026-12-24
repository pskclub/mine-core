package repository

import (
	"errors"
	"fmt"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"

	"github.com/pskclub/mine-core/v2/errmsgs"
)

// MySQL puts the name in the message and has changed the wording over the years,
// and CI has no MySQL: these are the messages as the servers write them.
func TestClassify_mysqlMessages(t *testing.T) {
	for _, tc := range []struct {
		number uint16
		msg    string
		kind   violation
		name   string
	}{
		{1062, "Duplicate entry 'a@b.c' for key 'users.users_email_key'", uniqueViolation, "users_email_key"},
		{1062, "Duplicate entry 'a@b.c' for key 'users_email_key'", uniqueViolation, "users_email_key"}, // before 8.0.19, and MariaDB
		{1062, "Duplicate entry '1' for key 'users.PRIMARY'", uniqueViolation, "PRIMARY"},
		{1062, "Duplicate entry 'x' for key 'fake.key'' for key 'users.real'", uniqueViolation, "real"},
		{1452, "Cannot add or update a child row: a foreign key constraint fails (`db`.`orders`, CONSTRAINT `orders_user_fk` FOREIGN KEY (`user_id`) REFERENCES `users` (`id`))", foreignKeyViolation, "orders_user_fk"},
		{1451, "Cannot delete or update a parent row: a foreign key constraint fails (`db`.`orders`, CONSTRAINT `orders_user_fk` FOREIGN KEY (`user_id`) REFERENCES `users` (`id`))", foreignKeyViolation, "orders_user_fk"},
		{1217, "Cannot delete or update a parent row: a foreign key constraint fails", foreignKeyViolation, ""},
		{3819, "Check constraint 'orders_total_check' is violated.", checkViolation, "orders_total_check"},
		{4025, "CONSTRAINT `orders_total_check` failed for `db`.`orders`", checkViolation, "orders_total_check"},
		{1062, "a wording nobody has seen", uniqueViolation, ""},
		{1213, "Deadlock found when trying to get lock", noViolation, ""},
	} {
		kind, name := classify(&mysql.MySQLError{Number: tc.number, Message: tc.msg})
		assert.Equal(t, tc.kind, kind, tc.msg)
		assert.Equal(t, tc.name, name, tc.msg)
	}
}

func TestClassify_postgres(t *testing.T) {
	overlap := &pgconn.PgError{Code: "23P01", ConstraintName: "ex_bookings_no_overlap"}
	name, ok := ExclusionViolation(mapErr(overlap))
	assert.True(t, ok)
	assert.Equal(t, "ex_bookings_no_overlap", name)

	_, ok = UniqueViolation(mapErr(overlap))
	assert.False(t, ok)
	_, ok = UniqueViolation(&pgconn.PgError{Code: "40001", ConstraintName: "x"})
	assert.False(t, ok, "a serialization failure is not a violation, whatever else it carries")
}

func TestClassify_notADatabaseError(t *testing.T) {
	for _, err := range []error{nil, errors.New("duplicate key"), errmsgs.NotFound, gorm.ErrRecordNotFound} {
		kind, _ := classify(err)
		assert.Equal(t, noViolation, kind, "%v", err)
	}
	assert.True(t, IsUniqueViolation(fmt.Errorf("saving: %w", gorm.ErrDuplicatedKey)))
}
