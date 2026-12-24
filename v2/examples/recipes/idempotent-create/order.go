// Package idempotentcreate accepts a retried POST without creating the order
// twice. A unique index decides who was first; nothing is checked beforehand.
package idempotentcreate

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

var ErrKeyReused = core.New(http.StatusUnprocessableEntity, "IDEMPOTENCY_KEY_REUSED",
	"this Idempotency-Key was already used for a different request")

// #region model
type Order struct {
	ID      string `json:"id" gorm:"column:id;primaryKey"`
	BuyerID string `json:"-" gorm:"column:buyer_id;uniqueIndex:orders_buyer_key,priority:1"`
	// unique per buyer, not globally: a key two buyers happen to share must
	// never answer one of them with the other's order
	IdempotencyKey string      `json:"-" gorm:"column:idempotency_key;uniqueIndex:orders_buyer_key,priority:2"`
	RequestHash    string      `json:"-" gorm:"column:request_hash"`
	CreatedAt      time.Time   `json:"created_at" gorm:"column:created_at"`
	Items          []OrderItem `json:"items" gorm:"foreignKey:OrderID"`
}

func (Order) TableName() string { return "orders" }

type OrderItem struct {
	ID      string `json:"id" gorm:"column:id;primaryKey"`
	OrderID string `json:"-" gorm:"column:order_id;index"`
	SKU     string `json:"sku" gorm:"column:sku"`
	Qty     int64  `json:"qty" gorm:"column:qty;check:qty > 0"`
}

func (OrderItem) TableName() string { return "order_items" }

// #endregion model

// #region request
type PlaceRequest struct {
	Key   *string     `header:"Idempotency-Key" json:"-"`
	Items []PlaceItem `json:"items"`
}

type PlaceItem struct {
	SKU *string `json:"sku"`
	Qty *int64  `json:"qty"`
}

func (r *PlaceRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("Idempotency-Key", r.Key).Required().Max(100)
	v.Arr("items", r.Items).Required().Max(50)
	v.Each("items", len(r.Items), func(v *valid.Validator, i int) {
		v.Str("sku", r.Items[i].SKU).Required().Max(40)
		v.Int("qty", r.Items[i].Qty).Required().Between(1, 100)
	})
	return v.Error()
}

// hash identifies what was asked for. It is taken from the bound struct, so a
// retry that only formats its JSON differently is still the same request.
func (r *PlaceRequest) hash() string {
	raw, _ := json.Marshal(r) // strings and integers only: this cannot fail
	return utils.SHA256(string(raw))
}

// #endregion request

// #region place
// Place creates the order, or returns the one this key already created.
func Place(ctx core.IContext, buyerID string, req *PlaceRequest) (order *Order, replayed bool, _ core.IError) {
	order = &Order{
		ID: utils.NewUUID(), BuyerID: buyerID, CreatedAt: time.Now().UTC(),
		IdempotencyKey: *req.Key, RequestHash: req.hash(),
	}
	err := core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		orders := repository.New[Order](ctx)
		// Insert first and let the index answer. On postgres a second request
		// with the same key waits here until the first one commits or rolls back.
		created, err := orders.CreateIfNotExists(order, "buyer_id", "idempotency_key")
		if err != nil {
			return ctx.NewError(err, err)
		}
		if !created {
			first, err := orders.Preload("Items").
				FindOne("buyer_id = ? AND idempotency_key = ?", buyerID, order.IdempotencyKey)
			if err != nil {
				return ctx.NewError(err, err)
			}
			if first.RequestHash != order.RequestHash {
				return ctx.NewError(nil, ErrKeyReused)
			}
			order, replayed = first, true
			return nil
		}

		// from here on the order is new: everything it causes belongs below, in
		// this same transaction, so a failure frees the key for the next try
		items := make([]OrderItem, 0, len(req.Items))
		for _, it := range req.Items {
			items = append(items, OrderItem{ID: utils.NewUUID(), OrderID: order.ID, SKU: *it.SKU, Qty: *it.Qty})
		}
		if err := repository.New[OrderItem](ctx).CreateInBatches(&items, 100); err != nil {
			return ctx.NewError(err, err)
		}
		order.Items = items
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return order, replayed, nil
}

// #endregion place

// #region handler
func place(c core.IHTTPContext) error {
	req := &PlaceRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	order, replayed, err := Place(c, c.GetUser().ID, req)
	if err != nil {
		return err
	}
	if replayed {
		c.Response().Header().Set("Idempotency-Replayed", "true")
	}
	// 201 both times: a client that lost the first answer needs that answer
	return c.JSON(http.StatusCreated, order)
}

// #endregion handler

// Routes needs an auth middleware that sets the user: the key is unique per buyer.
func Routes(e *core.Server, auth echo.MiddlewareFunc) {
	e.POST("/orders", place, auth)
}
