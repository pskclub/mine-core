// Package consts holds the values more than one layer has to agree on. It
// imports nothing from this service.
package consts

// Roles of an account, carried in the token and read back as ContextUser.Segment.
const (
	RoleCustomer = "customer"
	RoleStaff    = "staff"
)

// Roles of a process, chosen with APP_ROLE.
const (
	ProcessAPI    = "api"
	ProcessWorker = "worker"
	ProcessAll    = "all"
)

// States of a ticket. Open waits for staff, pending waits for the customer.
const (
	TicketOpen     = "open"
	TicketPending  = "pending"
	TicketResolved = "resolved"
	TicketClosed   = "closed"
)
