package service

import (
	"errors"
	"strconv"
	"time"
)

var (
	ErrNotFound            = errors.New("not found")
	ErrUnauthorized        = errors.New("session required")
	ErrForbidden           = errors.New("access denied")
	ErrInvalidTicketNumber = errors.New("invalid ticket number")
)

type Role string

const (
	RoleEmployee Role = "employee"
	RoleEngineer Role = "engineer"
)

type User struct {
	ID         string
	Name       string
	Role       Role
	Department string
}

type TicketStatus string

const (
	TicketNew        TicketStatus = "NEW"
	TicketInProgress TicketStatus = "IN_PROGRESS"
	TicketClosed     TicketStatus = "CLOSED"
)

type Ticket struct {
	ID                   int64
	OwnerID              string
	OwnerName            string
	Subject              string
	Description          string
	ProposedStart        time.Time
	ProposedEnd          time.Time
	Status               TicketStatus
	AssignedEngineerID   *string
	AssignedEngineerName *string
	CreatedAt            time.Time
}

func (t Ticket) Number() string {
	return "HD-" + strconv.FormatInt(t.ID, 10)
}

type NewTicket struct {
	OwnerID       string
	Subject       string
	Description   string
	ProposedStart time.Time
	ProposedEnd   time.Time
	CreatedAt     time.Time
}
