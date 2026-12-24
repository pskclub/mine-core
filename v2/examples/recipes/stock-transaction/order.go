// Package stocktransaction places an order: the stock, the order and its items
// change together or not at all.
package stocktransaction

import (
	"maps"
	"net/http"
	"slices"
	"time"

	"gorm.io/gorm"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
	"github.com/pskclub/mine-core/v2/utils"
	"github.com/pskclub/mine-core/v2/valid"
)

var ErrOutOfStock = core.New(http.StatusConflict, "OUT_OF_STOCK", "there is not enough stock for this order")

type Product struct {
	ID          string `gorm:"column:id;primaryKey"`
	Name        string `gorm:"column:name"`
	PriceSatang int64  `gorm:"column:price_satang"`
	// the check is the last line of defence against code that forgets the WHERE
	Stock int64 `gorm:"column:stock;check:products_stock_not_negative,stock >= 0"`
}

type Order struct {
	ID          string      `json:"id" gorm:"column:id;primaryKey"`
	Email       string      `json:"email" gorm:"column:email"`
	TotalSatang int64       `json:"total_satang" gorm:"column:total_satang"`
	CreatedAt   *time.Time  `json:"created_at" gorm:"column:created_at"`
	Items       []OrderItem `json:"items" gorm:"foreignKey:OrderID"`
}

type OrderItem struct {
	ID          string `json:"id" gorm:"column:id;primaryKey"`
	OrderID     string `json:"-" gorm:"column:order_id;index"`
	ProductID   string `json:"product_id" gorm:"column:product_id"`
	Quantity    int64  `json:"quantity" gorm:"column:quantity"`
	PriceSatang int64  `json:"price_satang" gorm:"column:price_satang"` // as sold, not as listed today
}

func (Product) TableName() string   { return "products" }
func (Order) TableName() string     { return "orders" }
func (OrderItem) TableName() string { return "order_items" }

type PlaceRequest struct {
	Email *string    `json:"email"`
	Items []LineItem `json:"items"`
}

type LineItem struct {
	ProductID *string `json:"product_id"`
	Quantity  *int64  `json:"quantity"`
}

func (r *PlaceRequest) Valid(ctx core.IContext) core.IError {
	v := valid.New(ctx)
	v.Str("email", r.Email).Trim().Lower().Required().Email()
	v.Arr("items", r.Items).Required().Min(1).Max(50)
	v.Each("items", len(r.Items), func(iv *valid.Validator, i int) {
		iv.Str("product_id", r.Items[i].ProductID).Required()
		iv.Int("quantity", r.Items[i].Quantity).Required().Between(1, 100)
	})
	return v.Error()
}

// #region place

// Place takes the stock of every line and writes the order. quantities is keyed
// by product, so one product on two lines is taken once with the sum.
func Place(ctx core.IContext, email string, quantities map[string]int64) (*Order, core.IError) {
	order := &Order{ID: utils.NewUUID(), Email: email}

	err := core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		// always in the same order: two carts holding the same products the
		// other way round would otherwise wait for each other and deadlock
		for _, id := range slices.Sorted(maps.Keys(quantities)) {
			price, err := takeStock(ctx, id, quantities[id])
			if err != nil {
				return err
			}
			order.TotalSatang += price * quantities[id]
			order.Items = append(order.Items, OrderItem{
				ID: utils.NewUUID(), ProductID: id, Quantity: quantities[id], PriceSatang: price,
			})
		}
		if err := repository.New[Order](ctx).Create(order); err != nil { // inserts Items too
			return ctx.NewError(err, err)
		}

		// runs once the commit is through, so nobody is mailed about an order
		// that was rolled back
		core.AfterDBCommit(ctx, func(ctx core.IContext) { sendReceipt(ctx, order) })
		return nil
	})
	if err != nil {
		return nil, err
	}
	return order, nil
}

// #endregion place

// #region take-stock

// takeStock checks and takes in one statement. The database locks the row, so
// of two buyers the second one sees what the first left behind.
func takeStock(ctx core.IContext, productID string, quantity int64) (priceSatang int64, _ core.IError) {
	taken, err := repository.New[Product](ctx).
		Where("id = ? AND stock >= ?", productID, quantity).
		Affected().Update("stock", gorm.Expr("stock - ?", quantity))
	if err != nil {
		return 0, ctx.NewError(err, err)
	}
	if taken == 0 { // not enough left, or no such product
		return 0, ErrOutOfStock.WithFields(map[string]any{"items": map[string]any{
			"code": "OUT_OF_STOCK", "message": "not enough stock", "data": map[string]any{"product_id": productID},
		}})
	}

	product, err := repository.New[Product](ctx).FindOne("id = ?", productID)
	if err != nil {
		return 0, ctx.NewError(err, err)
	}
	return product.PriceSatang, nil
}

// #endregion take-stock

// #region receipt

// sendReceipt has nobody to return an error to: the order is already sold, so a
// mail server that is down is logged and the buyer still gets a 201.
func sendReceipt(ctx core.IContext, order *Order) {
	err := core.Mailer(ctx).Send(core.EmailMessage{
		To:      []string{order.Email},
		Subject: "We received your order " + order.ID,
		Text:    "Thank you. We will tell you when it ships.",
	})
	if err != nil {
		ctx.Log().Error("order receipt not sent", "order_id", order.ID, "err", err)
	}
}

// #endregion receipt

func Handler(c core.IHTTPContext) error {
	req := &PlaceRequest{}
	if err := c.BindWithValidate(req); err != nil {
		return err
	}
	quantities := map[string]int64{}
	for _, line := range req.Items {
		quantities[*line.ProductID] += *line.Quantity
	}
	order, err := Place(c, *req.Email, quantities)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, order)
}
