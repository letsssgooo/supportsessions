package service

import (
	"context"
	"errors"
	"time"
)

type ConflictError string

func (e ConflictError) Error() string { return string(e) }

const (
	ErrTicketUnavailable   ConflictError = "Заявка уже недоступна в общей очереди"
	ErrTicketClosed        ConflictError = "Заявка закрыта"
	ErrTicketNotInProgress ConflictError = "Заявка должна быть в работе"
	ErrSessionUnconfirmed  ConflictError = "Сеанс еще не подтвержден"
	ErrSessionExpired      ConflictError = "Согласованное время закончилось"
	ErrSessionCancelled    ConflictError = "Сеанс отменен"
)

type SupportSession struct {
	ID, TicketID            int64
	Start, End, ConfirmedAt time.Time
	ConfirmedByEngineerID   string
	CancelledAt             *time.Time
	CancelledByEngineerID   *string
}

type SessionStatus string

const (
	SessionNoEngineer  SessionStatus = "NO_ENGINEER"
	SessionUnconfirmed SessionStatus = "UNCONFIRMED"
	SessionUpcoming    SessionStatus = "UPCOMING"
	SessionConfirmed   SessionStatus = "CONFIRMED"
	SessionCancelled   SessionStatus = "CANCELLED"
	SessionExpired     SessionStatus = "EXPIRED"
	SessionClosed      SessionStatus = "CLOSED"
)

type SessionResult struct {
	Status    SessionStatus
	Message   string
	ExpiresIn time.Duration
}

type SupportTicket struct {
	Ticket
	Session         *SupportSession
	Result          *SessionResult
	CanConfirm      bool
	CanCancel       bool
	CanComplete     bool
	ActionExpiresIn time.Duration
}

// SessionWriter applies changes within the transaction that holds the ticket and session locks.
type SessionWriter interface {
	Confirm(session SupportSession) (SupportSession, error)
	Cancel(id int64, at time.Time, engineerID string) (SupportSession, error)
	Complete(engineerID string) error
}

type SupportRepository interface {
	EngineerTickets(ctx context.Context, engineerID string) (queue, assigned []Ticket, err error)
	TakeTicket(ctx context.Context, ticketID int64, engineerID string) error
	TicketByEngineer(ctx context.Context, engineerID string, ticketID int64) (Ticket, error)
	SupportSession(ctx context.Context, ticketID int64) (*SupportSession, error)
	WithLockedSession(ctx context.Context, ticketID, sessionID int64, update func(Ticket, *SupportSession, SessionWriter) (SupportSession, error)) (SupportSession, error)
}

type Support struct {
	repo SupportRepository
	now  func() time.Time
}

func NewSupport(repo SupportRepository, now func() time.Time) *Support {
	return &Support{repo: repo, now: now}
}

func (s *Support) EngineerTickets(ctx context.Context, user User) (queue, assigned []Ticket, err error) {
	if err := requireEngineer(user); err != nil {
		return nil, nil, err
	}
	return s.repo.EngineerTickets(ctx, user.ID)
}

func (s *Support) Take(ctx context.Context, user User, number string) error {
	id, err := engineerTicketID(user, number)
	if err != nil {
		return err
	}
	return hideMissingTicket(s.repo.TakeTicket(ctx, id, user.ID))
}

func (s *Support) EngineerDetail(ctx context.Context, user User, number string) (SupportTicket, error) {
	id, err := engineerTicketID(user, number)
	if err != nil {
		return SupportTicket{}, err
	}
	ticket, err := s.repo.TicketByEngineer(ctx, user.ID, id)
	if err != nil {
		return SupportTicket{}, hideMissingTicket(err)
	}
	session, err := s.repo.SupportSession(ctx, id)
	if err != nil {
		return SupportTicket{}, err
	}
	if session != nil && session.CancelledAt != nil {
		session = nil
	}
	if session != nil && session.ConfirmedByEngineerID != user.ID {
		return SupportTicket{}, ErrForbidden
	}
	now := s.now()
	open := ticket.Status != TicketClosed
	detail := SupportTicket{
		Ticket:      ticket,
		Session:     session,
		CanConfirm:  open && session == nil && now.Before(ticket.ProposedEnd),
		CanCancel:   open && session != nil && now.Before(session.End),
		CanComplete: ticket.Status == TicketInProgress && session != nil,
	}
	if detail.CanConfirm {
		detail.ActionExpiresIn = ticket.ProposedEnd.Sub(now)
	}
	if detail.CanCancel {
		detail.ActionExpiresIn = session.End.Sub(now)
	}
	return detail, nil
}

func (s *Support) EmployeeDetail(ctx context.Context, user User, ticket Ticket) (SupportTicket, error) {
	if err := requireEmployee(user); err != nil {
		return SupportTicket{}, err
	}
	if ticket.OwnerID != user.ID {
		return SupportTicket{}, ErrForbidden
	}
	session, err := s.repo.SupportSession(ctx, ticket.ID)
	if err != nil {
		return SupportTicket{}, err
	}
	result := sessionResult(ticket, session, s.now())
	return SupportTicket{Ticket: ticket, Session: session, Result: &result}, nil
}

func (s *Support) Confirm(ctx context.Context, user User, number string) (SupportSession, error) {
	id, err := engineerTicketID(user, number)
	if err != nil {
		return SupportSession{}, err
	}
	session, err := s.repo.WithLockedSession(ctx, id, 0, func(ticket Ticket, session *SupportSession, writer SessionWriter) (SupportSession, error) {
		if !assignedTo(ticket, user.ID) {
			return SupportSession{}, ErrForbidden
		}
		if ticket.Status == TicketClosed {
			return SupportSession{}, ErrTicketClosed
		}
		if session != nil && session.CancelledAt == nil {
			if session.ConfirmedByEngineerID != user.ID {
				return SupportSession{}, ErrForbidden
			}
			return *session, nil
		}
		now := s.now().UTC()
		if !now.Before(ticket.ProposedEnd) {
			return SupportSession{}, ErrSessionExpired
		}
		return writer.Confirm(SupportSession{
			TicketID: id, Start: ticket.ProposedStart, End: ticket.ProposedEnd,
			ConfirmedAt: now, ConfirmedByEngineerID: user.ID,
		})
	})
	return session, hideMissingTicket(err)
}

func (s *Support) Cancel(ctx context.Context, user User, number string, sessionID int64) (SupportSession, error) {
	id, err := engineerTicketID(user, number)
	if err != nil {
		return SupportSession{}, err
	}
	if sessionID < 1 {
		return SupportSession{}, ErrForbidden
	}
	session, err := s.repo.WithLockedSession(ctx, id, sessionID, func(ticket Ticket, session *SupportSession, writer SessionWriter) (SupportSession, error) {
		if session == nil {
			return SupportSession{}, ErrForbidden
		}
		if session.CancelledAt != nil {
			if session.CancelledByEngineerID != nil && *session.CancelledByEngineerID == user.ID {
				return *session, nil
			}
			return SupportSession{}, ErrForbidden
		}
		if !assignedTo(ticket, user.ID) {
			return SupportSession{}, ErrForbidden
		}
		if ticket.Status == TicketClosed {
			return SupportSession{}, ErrTicketClosed
		}
		now := s.now().UTC()
		if !now.Before(session.End) {
			return SupportSession{}, ErrSessionExpired
		}
		return writer.Cancel(session.ID, now, user.ID)
	})
	return session, hideMissingTicket(err)
}

func (s *Support) Complete(ctx context.Context, user User, number string, sessionID int64) error {
	id, err := engineerTicketID(user, number)
	if err != nil {
		return err
	}
	if sessionID < 1 {
		return ErrForbidden
	}
	_, err = s.repo.WithLockedSession(ctx, id, sessionID, func(ticket Ticket, session *SupportSession, writer SessionWriter) (SupportSession, error) {
		if session == nil || !assignedTo(ticket, user.ID) || session.ConfirmedByEngineerID != user.ID {
			return SupportSession{}, ErrForbidden
		}
		if session.CancelledAt != nil {
			return SupportSession{}, ErrSessionCancelled
		}
		if ticket.Status == TicketClosed {
			return *session, nil
		}
		if ticket.Status != TicketInProgress {
			return SupportSession{}, ErrTicketNotInProgress
		}
		return *session, writer.Complete(user.ID)
	})
	return hideMissingTicket(err)
}

func sessionResult(ticket Ticket, session *SupportSession, now time.Time) SessionResult {
	switch {
	case session != nil && session.CancelledAt != nil:
		return SessionResult{Status: SessionCancelled, Message: ErrSessionCancelled.Error()}
	case ticket.Status == TicketClosed:
		return SessionResult{Status: SessionClosed, Message: ErrTicketClosed.Error()}
	case ticket.AssignedEngineerID == nil:
		return SessionResult{Status: SessionNoEngineer, Message: "Инженер еще не назначен"}
	case session == nil || !assignedTo(ticket, session.ConfirmedByEngineerID):
		return SessionResult{Status: SessionUnconfirmed, Message: ErrSessionUnconfirmed.Error()}
	case now.Before(session.Start):
		return SessionResult{Status: SessionUpcoming, Message: "Согласованное время еще не наступило", ExpiresIn: session.End.Sub(now)}
	case !now.Before(session.End):
		return SessionResult{Status: SessionExpired, Message: ErrSessionExpired.Error()}
	default:
		return SessionResult{Status: SessionConfirmed, Message: "Сеанс подтвержден", ExpiresIn: session.End.Sub(now)}
	}
}

func engineerTicketID(user User, number string) (int64, error) {
	if err := requireEngineer(user); err != nil {
		return 0, err
	}
	return parseTicketNumber(number)
}

func requireEngineer(user User) error {
	if user.ID == "" {
		return ErrUnauthorized
	}
	if user.Role != RoleEngineer {
		return ErrForbidden
	}
	return nil
}

func assignedTo(ticket Ticket, engineerID string) bool {
	return ticket.AssignedEngineerID != nil && *ticket.AssignedEngineerID == engineerID
}

func hideMissingTicket(err error) error {
	if errors.Is(err, ErrNotFound) {
		return ErrForbidden
	}
	return err
}
