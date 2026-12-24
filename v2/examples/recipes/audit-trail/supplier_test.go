package audittrail

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/coretest"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
)

func createSupplier(t *testing.T, ctx core.IContext) string {
	t.Helper()
	s := &Supplier{ID: utils.NewUUID(), Name: "Baan Paper", CreditLimitSatang: 100_000, BankAccount: "1112223334"}
	require.Nil(t, repository.New[Supplier](ctx).Create(s))
	return s.ID
}

// #region http
func TestUpdate_recordsActorAndChangedFieldsOnly(t *testing.T) {
	srv := coretest.NewServer(t, coretest.WithAutoMigrate(&Supplier{}, &AuditLog{}))
	auth := core.NewAuth(func(_ context.Context, token string) (*core.ContextUser, error) {
		return &core.ContextUser{ID: token}, nil
	})
	srv.PATCH("/suppliers/:id", Update, auth.Middleware())
	id := createSupplier(t, srv.Context())

	// the name is sent but is the same as before
	srv.Patch("/suppliers/"+id, `{"name":"Baan Paper","credit_limit_satang":50000,"bank_account":"9998887776"}`,
		map[string]string{"Authorization": "Bearer malee"}).RequireStatus(http.StatusNoContent)

	log, err := repository.New[AuditLog](srv.Context()).FindOne("entity_id = ?", id)
	require.Nil(t, err)
	assert.Equal(t, "malee", log.ActorID)
	assert.Equal(t, map[string]Change{
		"credit_limit_satang": {Before: 100_000.0, After: 50_000.0},
		"bank_account":        {Before: "***", After: "***"},
	}, log.Changes)
}

// #endregion http

// #region rollback
func TestUpdate_withoutAuditRowThereIsNoChange(t *testing.T) {
	ctx := coretest.NewContext(t, coretest.WithAutoMigrate(&Supplier{}, &AuditLog{}))
	id := createSupplier(t, ctx)

	// nobody is signed in, so the audit row cannot be written
	err := UpdateSupplier(ctx, id, UpdateSupplierRequest{Name: utils.ToPointer("Other")})
	coretest.RequireCode(t, err, "AUDIT_ACTOR_MISSING")

	got, err := repository.New[Supplier](ctx).FindOne("id = ?", id)
	require.Nil(t, err)
	assert.Equal(t, "Baan Paper", got.Name)
}

// #endregion rollback

// #region job
func TestJob_isItsOwnActor(t *testing.T) {
	j := coretest.NewJob(t, coretest.WithAutoMigrate(&Supplier{}, &AuditLog{}))
	j.Register("suppliers.freeze-credit", FreezeCredit)
	createSupplier(t, j.Context())

	run := j.Run("suppliers.freeze-credit", nil)
	require.Equal(t, core.RunSucceeded, run.Status)
	j.Run("suppliers.freeze-credit", nil) // nothing left to change, so nothing is recorded

	logs, err := repository.New[AuditLog](j.Context()).FindAll()
	require.Nil(t, err)
	require.Len(t, logs, 1)
	assert.Equal(t, "job:suppliers.freeze-credit", logs[0].ActorID)
	assert.Equal(t, run.ID, logs[0].RunID)
}

// #endregion job
