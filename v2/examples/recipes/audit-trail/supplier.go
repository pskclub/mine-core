// Package audittrail records who changed what, in the same transaction as the
// change itself.
package audittrail

import (
	"net/http"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/errmsgs"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
	"gorm.io/gorm/clause"
)

var (
	ErrSupplierNotFound = core.New(http.StatusNotFound, "SUPPLIER_NOT_FOUND", "supplier is not found")
	ErrActorMissing     = core.New(http.StatusInternalServerError, "AUDIT_ACTOR_MISSING", "a change was attempted without an actor")
)

// #region model
type AuditLog struct {
	ID        string            `json:"id" gorm:"column:id;type:uuid;primaryKey"`
	ActorID   string            `json:"actor_id" gorm:"column:actor_id"`
	RunID     string            `json:"run_id,omitempty" gorm:"column:run_id"` // set when a job did it
	Action    string            `json:"action" gorm:"column:action"`
	EntityID  string            `json:"entity_id" gorm:"column:entity_id;index:audit_logs_entity,priority:1"`
	Changes   map[string]Change `json:"changes" gorm:"column:changes;serializer:json;type:text"`
	CreatedAt time.Time         `json:"created_at" gorm:"column:created_at;index:audit_logs_entity,priority:2"`
}

func (AuditLog) TableName() string { return "audit_logs" }

type Change struct {
	Before any `json:"before"`
	After  any `json:"after"`
}

// secret still compares by value, so a change is noticed, but is stored as "***".
type secret string

func (secret) MarshalJSON() ([]byte, error) { return []byte(`"***"`), nil }

type Supplier struct {
	ID                string `json:"id" gorm:"column:id;type:uuid;primaryKey"`
	Name              string `json:"name" gorm:"column:name"`
	CreditLimitSatang int64  `json:"credit_limit_satang" gorm:"column:credit_limit_satang"`
	BankAccount       string `json:"-" gorm:"column:bank_account"`
}

func (Supplier) TableName() string { return "suppliers" }

// auditFields lists what is audited by hand: a new column has to be added here
// on purpose, so a sensitive one cannot slip into the log unmasked.
func (s Supplier) auditFields() map[string]any {
	return map[string]any{
		"name":                s.Name,
		"credit_limit_satang": s.CreditLimitSatang,
		"bank_account":        secret(s.BankAccount),
	}
}

// #endregion model

// #region record
func diff(before, after map[string]any) map[string]Change {
	changes := map[string]Change{}
	for field, old := range before {
		if after[field] != old {
			changes[field] = Change{Before: old, After: after[field]}
		}
	}
	return changes
}

// record writes through ctx, so inside DBTransaction it commits or rolls back
// with the change it describes.
func record(ctx core.IContext, action, entityID string, changes map[string]Change) core.IError {
	actor := ctx.GetUser()
	if actor == nil || actor.ID == "" {
		return ErrActorMissing // no row saying "unknown did it": the change does not happen
	}
	return repository.New[AuditLog](ctx).Create(&AuditLog{
		ID: utils.NewUUID(), ActorID: actor.ID, RunID: actor.Data["run_id"],
		Action: action, EntityID: entityID, Changes: changes, CreatedAt: time.Now().UTC(),
	})
}

// #endregion record

// #region update
type UpdateSupplierRequest struct {
	Name              *string `json:"name"`
	CreditLimitSatang *int64  `json:"credit_limit_satang"`
	BankAccount       *string `json:"bank_account"`
}

func (r *UpdateSupplierRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("name", r.Name).Length(1, 200)
	v.Int("credit_limit_satang", r.CreditLimitSatang).Min(0)
	v.Str("bank_account", r.BankAccount).Numeric().Length(10, 15)
	return v.Error()
}

func UpdateSupplier(ctx core.IContext, id string, input UpdateSupplierRequest) core.IError {
	return core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		// locked, so "before" is still true when the change is written
		before, err := repository.New[Supplier](ctx).
			Clauses(clause.Locking{Strength: "UPDATE"}).FindOne("id = ?", id)
		if err != nil {
			if errmsgs.IsNotFoundError(err) {
				return ErrSupplierNotFound
			}
			return err
		}
		after := *before
		after.Name = utils.ToNonPointerOr(input.Name, before.Name)
		after.CreditLimitSatang = utils.ToNonPointerOr(input.CreditLimitSatang, before.CreditLimitSatang)
		after.BankAccount = utils.ToNonPointerOr(input.BankAccount, before.BankAccount)

		changes := diff(before.auditFields(), after.auditFields())
		if len(changes) == 0 {
			return nil
		}
		if err := repository.New[Supplier](ctx).Save(&after); err != nil {
			return err
		}
		return record(ctx, "supplier.update", id, changes)
	})
}

// #endregion update

// #region entry
// Update is mounted behind auth.Middleware(), which has already put the signed-in
// person in c.GetUser().
func Update(c core.IHTTPContext) error {
	input := &UpdateSupplierRequest{}
	if err := c.BindWithValidate(input); err != nil {
		return err
	}
	if err := UpdateSupplier(c, c.Param("id"), *input); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

// FreezeCredit is a job, so it says who it is itself. It uses SetUser because the
// ctx inside DBTransaction is a plain IContext: asking it for RunID() there fails.
func FreezeCredit(c core.ICronjobContext) error {
	c.SetUser(&core.ContextUser{ID: "job:" + c.JobName(), Data: map[string]string{"run_id": c.RunID()}})

	var ids []string
	if err := repository.New[Supplier](c).Where("credit_limit_satang > 0").Pluck("id", &ids); err != nil {
		return err
	}
	for _, id := range ids {
		if c.IsStopping() {
			return c.Err()
		}
		if err := UpdateSupplier(c, id, UpdateSupplierRequest{CreditLimitSatang: utils.ToPointer(int64(0))}); err != nil {
			return err
		}
	}
	c.Log().Info("supplier credit frozen", "count", len(ids))
	return nil
}

// #endregion entry
