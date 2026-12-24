// Package models is the shared kernel: tables as types, no behaviour, no import
// from the rest of the service.
package models

import (
	"time"

	"github.com/pskclub/mine-core/v2/utils"
)

// All is every table of the service, for the boot-time migration and the tests.
func All() []any {
	return []any{&Account{}, &Ticket{}, &Reply{}, &Attachment{}}
}

type BaseModel struct {
	ID        string    `json:"id" gorm:"primaryKey;size:36"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func NewBaseModel() BaseModel { return BaseModel{ID: utils.NewUUID()} }

type Account struct {
	BaseModel
	Email    string `json:"email" gorm:"size:255;uniqueIndex;not null"`
	FullName string `json:"full_name" gorm:"size:120;not null"`
	Role     string `json:"role" gorm:"size:20;not null"`
	Password string `json:"-" gorm:"size:100;not null"`
}

func (Account) TableName() string { return "accounts" }

type Ticket struct {
	BaseModel
	AccountID string `json:"account_id" gorm:"size:36;not null;index"`
	Subject   string `json:"subject" gorm:"size:150;not null"`
	Body      string `json:"body" gorm:"type:text;not null"`
	Status    string `json:"status" gorm:"size:20;not null;index:idx_tickets_status_activity,priority:1"`
	// LastActivityAt moves with every reply and status change; the nightly job
	// closes by it, and UpdatedAt would also move for reasons nobody can see.
	LastActivityAt time.Time  `json:"last_activity_at" gorm:"not null;index:idx_tickets_status_activity,priority:2"`
	ClosedAt       *time.Time `json:"closed_at"`

	Replies []Reply `json:"replies,omitempty" gorm:"foreignKey:TicketID"`
}

func (Ticket) TableName() string { return "tickets" }

type Reply struct {
	BaseModel
	TicketID  string `json:"ticket_id" gorm:"size:36;not null;index"`
	AccountID string `json:"account_id" gorm:"size:36;not null"`
	FromStaff bool   `json:"from_staff" gorm:"not null"`
	Body      string `json:"body" gorm:"type:text;not null"`
}

func (Reply) TableName() string { return "replies" }

type Attachment struct {
	BaseModel
	TicketID    string `json:"ticket_id" gorm:"size:36;not null;index"`
	AccountID   string `json:"account_id" gorm:"size:36;not null"`
	Name        string `json:"name" gorm:"size:255;not null"`
	ContentType string `json:"content_type" gorm:"size:100;not null"`
	Size        int64  `json:"size" gorm:"not null"`
	Key         string `json:"-" gorm:"size:255;not null"`
}

func (Attachment) TableName() string { return "attachments" }
