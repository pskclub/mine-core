package uniqueviolation

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"

	core "github.com/pskclub/mine-core/v2"
)

func newServer(t *testing.T) *coretest.Server {
	t.Helper()
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Account{}))
	srv.POST("/accounts", Handler)
	return srv
}

func TestCreate_validationReportsEveryTakenField(t *testing.T) {
	srv := newServer(t)
	srv.Post("/accounts", `{"email":"ann@example.com","username":"ann"}`).RequireStatus(http.StatusCreated)

	res := srv.Post("/accounts", `{"email":"ANN@example.com","username":"ann"}`).RequireStatus(http.StatusBadRequest)
	assert.Equal(t, map[string]string{"email": "UNIQUE", "username": "UNIQUE"}, res.FieldCodes())
}

// #region race

// Another request takes the value after Valid has looked and before the insert.
func TestCreate_aLostRaceAnswersTheSameFieldError(t *testing.T) {
	for field, winner := range map[string]Account{
		"email":    {ID: "w", Email: "ann@example.com", Username: "somebody"},
		"username": {ID: "w", Email: "somebody@example.com", Username: "ann"},
	} {
		t.Run(field, func(t *testing.T) {
			srv := newServer(t)
			db := srv.Context().DB()
			raced := false
			require.NoError(t, db.Callback().Create().Before("gorm:begin_transaction").
				Register("test:the_other_request", func(tx *gorm.DB) {
					if !raced {
						raced = true
						require.NoError(t, db.Create(&winner).Error)
					}
				}))

			res := srv.Post("/accounts", `{"email":"ann@example.com","username":"ann"}`).
				RequireStatus(http.StatusBadRequest)

			assert.Equal(t, "INVALID_PARAMS", res.Error().Code)
			assert.Equal(t, map[string]string{field: "UNIQUE"}, res.FieldCodes())
		})
	}
}

// #endregion race

// What the repository hands back on postgres and mysql, without needing either.
func TestTakenField_readsTheIndexNameTheDatabaseGives(t *testing.T) {
	for driver, refuse := range map[string]func(index string) error{
		"postgres": func(index string) error {
			return &pgconn.PgError{Code: "23505", ConstraintName: index}
		},
		"mysql": func(index string) error {
			return &mysql.MySQLError{Number: 1062, Message: "Duplicate entry 'x' for key 'accounts." + index + "'"}
		},
	} {
		t.Run(driver, func(t *testing.T) {
			refused := func(index string) error {
				return core.WrapAs(fmt.Errorf("%w: %w", gorm.ErrDuplicatedKey, refuse(index)), errmsgs.DuplicateKey, "repository")
			}
			ctx := coretest.NewContext(t)

			assert.Equal(t, "email", takenField(ctx, refused("accounts_email_key"), &Account{}))
			assert.Equal(t, "username", takenField(ctx, refused("accounts_username_key"), &Account{}))
			assert.Empty(t, takenField(ctx, refused("accounts_pkey"), &Account{}))
		})
	}
}

func TestCreate_aDuplicateNobodyMappedStaysA409(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Account{}))
	require.Nil(t, repository.New[Account](ctx).Create(&Account{ID: "1", Email: "a@example.com", Username: "aaa"}))

	err := Create(ctx, &Account{ID: "1", Email: "b@example.com", Username: "bbb"})
	coretest.RequireIs(t, err, errmsgs.DuplicateKey)
	coretest.RequireStatus(t, err, http.StatusConflict)
}
