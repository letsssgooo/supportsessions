package service

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type TicketRepository interface {
	CreateTicket(ctx context.Context, ticket NewTicket) (Ticket, error)
	ListTickets(ctx context.Context, ownerID string) ([]Ticket, error)
	TicketByOwner(ctx context.Context, ownerID string, id int64) (Ticket, error)
	DeleteTicket(ctx context.Context, ownerID string, id int64) error
}

type Tickets struct {
	repo TicketRepository
	now  func() time.Time
}

func NewTickets(repo TicketRepository, now func() time.Time) *Tickets {
	return &Tickets{repo: repo, now: now}
}

type CreateTicketInput struct {
	Subject       string
	Description   string
	ProposedStart string
	ProposedEnd   string
}

type FieldErrors map[string]string

func (FieldErrors) Error() string { return "invalid ticket input" }

// time.Parse also accepts single-digit hours, comma fractions and offsets outside RFC 3339.
var ticketDateTimeFormat = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]([01]\d|2[0-3]):[0-5]\d)$`)

func (s *Tickets) Create(ctx context.Context, user User, input CreateTicketInput) (SupportTicket, error) {
	if err := requireEmployee(user); err != nil {
		return SupportTicket{}, err
	}
	now := s.now().UTC()
	newTicket, err := validateTicketInput(input, now)
	if err != nil {
		return SupportTicket{}, err
	}
	newTicket.OwnerID = user.ID
	ticket, err := s.repo.CreateTicket(ctx, newTicket)
	if err != nil {
		return SupportTicket{}, err
	}
	result := sessionResult(ticket, nil, now)
	return SupportTicket{Ticket: ticket, Result: &result}, nil
}

func (s *Tickets) List(ctx context.Context, user User) ([]Ticket, error) {
	if err := requireEmployee(user); err != nil {
		return nil, err
	}
	return s.repo.ListTickets(ctx, user.ID)
}

func (s *Tickets) Detail(ctx context.Context, user User, number string) (Ticket, error) {
	if err := requireEmployee(user); err != nil {
		return Ticket{}, err
	}
	id, err := parseTicketNumber(number)
	if err != nil {
		return Ticket{}, err
	}
	ticket, err := s.repo.TicketByOwner(ctx, user.ID, id)
	if errors.Is(err, ErrNotFound) {
		return Ticket{}, ErrForbidden
	}
	return ticket, err
}

func (s *Tickets) Delete(ctx context.Context, user User, number string) error {
	if err := requireEmployee(user); err != nil {
		return err
	}
	id, err := parseTicketNumber(number)
	if err != nil {
		return err
	}
	return hideMissingTicket(s.repo.DeleteTicket(ctx, user.ID, id))
}

func parseTicketNumber(number string) (int64, error) {
	suffix, ok := strings.CutPrefix(number, "HD-")
	id, err := strconv.ParseInt(suffix, 10, 64)
	if !ok || err != nil || id < 1 || strconv.FormatInt(id, 10) != suffix {
		return 0, ErrInvalidTicketNumber
	}
	return id, nil
}

func requireEmployee(user User) error {
	if user.ID == "" {
		return ErrUnauthorized
	}
	if user.Role != RoleEmployee {
		return ErrForbidden
	}
	return nil
}

func validateTicketInput(input CreateTicketInput, now time.Time) (NewTicket, error) {
	subject := strings.TrimSpace(input.Subject)
	description := strings.TrimSpace(input.Description)
	fields := FieldErrors{}
	if n := utf8.RuneCountInString(subject); n < 5 || n > 120 || strings.ContainsRune(subject, 0) {
		fields["subject"] = "Введите тему от 5 до 120 символов."
	}
	if n := utf8.RuneCountInString(description); n < 10 || n > 1000 || strings.ContainsRune(description, 0) {
		fields["description"] = "Введите описание от 10 до 1000 символов."
	}
	start, startValid := parseTicketDateTime(input.ProposedStart)
	end, endValid := parseTicketDateTime(input.ProposedEnd)
	if !startValid {
		fields["proposedStart"] = "Укажите дату и время начала."
	} else if year := start.Year(); year < 0 || year > 9999 {
		fields["proposedStart"] = "Дата начала вне допустимого диапазона."
	} else if start.Before(now) {
		fields["proposedStart"] = "Начало сеанса не может быть в прошлом."
	}
	if !endValid {
		fields["proposedEnd"] = "Укажите дату и время окончания."
	} else if year := end.Year(); year < 0 || year > 9999 {
		fields["proposedEnd"] = "Дата окончания вне допустимого диапазона."
	} else if startValid && end.Sub(start) < 15*time.Minute {
		fields["proposedEnd"] = "Интервал должен длиться не меньше 15 минут."
	}
	if len(fields) != 0 {
		return NewTicket{}, fields
	}
	return NewTicket{
		Subject: subject, Description: description,
		ProposedStart: start, ProposedEnd: end, CreatedAt: now,
	}, nil
}

func parseTicketDateTime(value string) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339, value)
	return parsed.UTC(), err == nil && ticketDateTimeFormat.MatchString(value)
}
