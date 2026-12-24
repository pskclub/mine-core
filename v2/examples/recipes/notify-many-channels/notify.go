// Package notifymanychannels tells a customer, and the shop's own room, that an
// order has shipped: email, push, LINE and Slack, none of them able to stop the
// others.
package notifymanychannels

import (
	"errors"
	"fmt"
	"time"

	core "github.com/pskclub/mine-core/v2"
	"github.com/pskclub/mine-core/v2/repository"
)

// #region models

type Order struct {
	ID     string `gorm:"primaryKey"`
	UserID string
	Status string
}

func (Order) TableName() string { return "orders" }

// Contact is where a user can be reached and what they agreed to.
type Contact struct {
	UserID                          string `gorm:"primaryKey"`
	Email, LineID                   string
	WantsMail, WantsPush, WantsLine bool
}

func (Contact) TableName() string { return "contacts" }

type DeviceToken struct {
	Token  string `gorm:"primaryKey"`
	UserID string `gorm:"index"`
}

func (DeviceToken) TableName() string { return "device_tokens" }

// Delivery remembers that one channel has carried one event, so a retry sends
// only what is still missing.
type Delivery struct {
	Event   string `gorm:"primaryKey"`
	Channel string `gorm:"primaryKey"`
	SentAt  time.Time
}

func (Delivery) TableName() string { return "deliveries" }

// #endregion models

// #region trigger

// ShippedParams holds ids only: job parameters are stored, in clear, for weeks.
type ShippedParams struct {
	OrderID string `json:"order_id"`
}

// Ship queues the notification with the change it is about. With the SQL job
// store both commit together; if the update rolls back, nobody is notified.
func Ship(ctx core.IContext, jobs *core.JobRunner, orderID string) core.IError {
	return core.DBTransaction(ctx, func(ctx core.IContext) core.IError {
		if err := repository.New[Order](ctx).Where("id = ?", orderID).Update("status", "shipped"); err != nil {
			return ctx.NewError(err, err)
		}
		_, err := jobs.Trigger(ctx, "order.notify-shipped", ShippedParams{OrderID: orderID},
			core.TriggerOptions{Trigger: core.TriggerEvent, IdemKey: orderID})
		return err
	})
}

// #endregion trigger

// #region job

func NotifyDef() core.JobDef {
	return core.JobDef{
		Name:        "order.notify-shipped",
		MaxAttempts: 5,
		Backoff:     core.ExponentialBackoff(30*time.Second, time.Hour),
	}
}

func NotifyShipped(c core.ICronjobContext, p ShippedParams) error {
	order, err := repository.New[Order](c).FindOne("id = ?", p.OrderID)
	if err != nil {
		return err
	}
	to, err := repository.New[Contact](c).FindOne("user_id = ?", order.UserID)
	if err != nil {
		return err
	}

	var failed []error
	for _, ch := range []struct {
		name   string
		wanted bool
		send   func(core.IContext, *Order, *Contact) core.IError
	}{
		{"mail", to.WantsMail && to.Email != "", mail},
		{"push", to.WantsPush, push},
		{"line", to.WantsLine && to.LineID != "", line},
		{"shop-room", true, shopRoom},
	} {
		if !ch.wanted {
			continue
		}
		event := "order.shipped:" + order.ID
		sent, err := repository.New[Delivery](c).Where("event = ? AND channel = ?", event, ch.name).Exists()
		if err != nil {
			return err
		}
		if sent {
			continue
		}
		// Collected, not returned: the next channel has nothing to do with this one.
		if err := ch.send(c, order, to); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", ch.name, err))
			continue
		}
		if err := repository.New[Delivery](c).Create(&Delivery{Event: event, Channel: ch.name, SentAt: time.Now()}); err != nil {
			failed = append(failed, fmt.Errorf("%s: sent but not recorded: %w", ch.name, err))
		}
	}
	return errors.Join(failed...) // nil when nothing failed; otherwise the run retries
}

// #endregion job

// #region channels

func mail(ctx core.IContext, o *Order, to *Contact) core.IError {
	return core.Mailer(ctx).SendTemplate(core.EmailMessage{
		To:      []string{to.Email},
		Subject: "คำสั่งซื้อ " + o.ID + " จัดส่งแล้ว",
	}, "shipped", o)
}

func push(ctx core.IContext, o *Order, to *Contact) core.IError {
	var tokens []string
	if err := repository.New[DeviceToken](ctx).Where("user_id = ?", to.UserID).Pluck("token", &tokens); err != nil {
		return err
	}
	if len(tokens) == 0 {
		return nil
	}
	res, err := core.Pusher(ctx).SendMulticast(tokens, core.PushMessage{
		Title: "จัดส่งแล้ว", Body: "คำสั่งซื้อ " + o.ID + " กำลังเดินทาง",
		Data: map[string]string{"order_id": o.ID}, // the app opens this order on tap
	})
	if err != nil {
		return err
	}
	// Tokens of removed apps never work again, and every later send would pay for them.
	if dead := res.UnregisteredTokens(); len(dead) > 0 {
		return repository.New[DeviceToken](ctx).HardDelete("token IN ?", dead)
	}
	return nil
}

func line(ctx core.IContext, o *Order, to *Contact) core.IError {
	_, err := core.Chats(ctx, "line").Send(core.ChatMessage{To: to.LineID, Text: "คำสั่งซื้อ " + o.ID + " จัดส่งแล้ว"})
	return err
}

func shopRoom(ctx core.IContext, o *Order, _ *Contact) core.IError {
	_, err := core.Chat(ctx).Send(core.ChatMessage{Title: "Order " + o.ID + " shipped", Level: core.ChatSuccess})
	return err
}

// Templates would be files behind go:embed in a service (core.NewMailTemplates).
func Templates() (*core.MailTemplates, core.IError) {
	set := core.NewMailTemplateSet()
	err := set.Add("shipped", `<p>คำสั่งซื้อ <b>{{.ID}}</b> จัดส่งแล้ว</p>`, `คำสั่งซื้อ {{.ID}} จัดส่งแล้ว`)
	return set, err
}

// #endregion channels
