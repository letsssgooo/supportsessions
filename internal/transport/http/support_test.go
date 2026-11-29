package httptransport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/letsssgooo/supportsessions/internal/service"
)

func TestSessionCancellationFlow(t *testing.T) {
	h, repo := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	alex := switchProfile(t, h, "eng_1", nil)
	repo.users["user_2"] = service.User{ID: "user_2", Name: "Ирина", Role: service.RoleEngineer}
	irina := switchProfile(t, h, "user_2", nil)
	const (
		ticket   = "/api/tickets/HD-104"
		engineer = "/api/engineer/tickets/HD-104"
		check    = ticket + "/session/check"
		confirm  = ticket + "/session/confirm"
	)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", validTicket, anna), http.StatusCreated)
	assertStatus(t, perform(h, http.MethodGet, "/api/engineer/tickets", "", anna), http.StatusForbidden)
	queue := perform(h, http.MethodGet, "/api/engineer/tickets", "", alex)
	assertStatus(t, queue, http.StatusOK)
	if list := decodeResponse[engineerTicketsResponse](t, queue); len(list.Queue) != 4 || len(list.Assigned) != 0 {
		t.Fatalf("initial queue = %+v", list)
	}
	assertStatus(t, perform(h, http.MethodPost, engineer+"/take", "", alex), http.StatusNoContent)
	assertStatus(t, perform(h, http.MethodGet, engineer, "", irina), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodPost, ticket+"/sessions/104/cancel", "", alex), http.StatusConflict)
	confirmation := perform(h, http.MethodPost, confirm, "", alex)
	assertStatus(t, confirmation, http.StatusOK)
	session := decodeResponse[supportSession](t, confirmation)
	if session.ID == "" || session.ConfirmedByEngineerID != "eng_1" || session.CancelledAt != nil {
		t.Fatalf("confirmed session = %+v", session)
	}
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", validTicket, anna), http.StatusCreated)
	assertStatus(t, perform(h, http.MethodPost, "/api/engineer/tickets/HD-105/take", "", alex), http.StatusNoContent)
	otherConfirmation := perform(h, http.MethodPost, "/api/tickets/HD-105/session/confirm", "", alex)
	assertStatus(t, otherConfirmation, http.StatusOK)
	otherSession := decodeResponse[supportSession](t, otherConfirmation)

	repo.now = session.StartsAt.Add(10 * time.Minute)
	when := repo.now
	before := perform(h, http.MethodGet, check, "", anna)
	assertStatus(t, before, http.StatusOK)
	if result := decodeResponse[sessionResultResponse](t, before); result.Status != "CONFIRMED" || result.Message != "Сеанс подтвержден" {
		t.Fatalf("active session result = %+v", result)
	}
	card := perform(h, http.MethodGet, engineer, "", alex)
	assertStatus(t, card, http.StatusOK)
	if got := decodeResponse[ticketDetail](t, card); !got.CanCancel || got.CanConfirm || got.Session == nil || got.Session.ID != session.ID {
		t.Fatalf("engineer card before cancel = %+v", got)
	}

	cancel := ticket + "/sessions/" + session.ID + "/cancel"
	assertStatus(t, perform(h, http.MethodPost, cancel, "", nil), http.StatusUnauthorized)
	forbidden := perform(h, http.MethodPost, cancel, "", anna)
	assertStatus(t, forbidden, http.StatusForbidden)
	for _, denial := range []*httptest.ResponseRecorder{
		perform(h, http.MethodPost, cancel, "", irina),
		perform(h, http.MethodPost, ticket+"/sessions/"+otherSession.ID+"/cancel", "", alex),
		perform(h, http.MethodPost, ticket+"/sessions/999/cancel", "", alex),
		perform(h, http.MethodPost, ticket+"/sessions/invalid/cancel", "", alex),
	} {
		assertStatus(t, denial, http.StatusForbidden)
		if denial.Body.String() != forbidden.Body.String() {
			t.Fatalf("access denial reveals details: %s", denial.Body.String())
		}
	}
	otherCard := perform(h, http.MethodGet, "/api/engineer/tickets/HD-105", "", alex)
	assertStatus(t, otherCard, http.StatusOK)
	if got := decodeResponse[ticketDetail](t, otherCard); got.Session == nil || *got.Session != otherSession {
		t.Fatalf("invalid session ID changed the other ticket's session: %+v", got.Session)
	}
	first := perform(h, http.MethodPost, cancel, `{"cancelledByEngineerId":"user_2","cancelledAt":"2000-01-01T00:00:00Z"}`, alex)
	assertStatus(t, first, http.StatusOK)
	result := decodeResponse[cancelSessionResponse](t, first)
	if result.Status != "CANCELLED" || result.CancelledByEngineerID == nil || *result.CancelledByEngineerID != "eng_1" || result.CancelledAt == nil || !result.CancelledAt.Equal(when) {
		t.Fatalf("cancellation response = %+v", result)
	}

	repo.now = session.EndsAt
	repeat := perform(h, http.MethodPost, cancel, "", alex)
	assertStatus(t, repeat, http.StatusOK)
	if repeat.Body.String() != first.Body.String() {
		t.Fatalf("repeated cancellation changed result: %s", repeat.Body.String())
	}
	assertStatus(t, perform(h, http.MethodPost, confirm, "", alex), http.StatusConflict)
	after := perform(h, http.MethodGet, check, "", anna)
	assertStatus(t, after, http.StatusOK)
	cancelled := decodeResponse[sessionResultResponse](t, after)
	if cancelled.Status != "CANCELLED" || cancelled.Message != "Сеанс отменен" {
		t.Fatalf("cancelled session result = %+v", cancelled)
	}
	employee := perform(h, http.MethodGet, ticket, "", anna)
	assertStatus(t, employee, http.StatusOK)
	if got := decodeResponse[ticketDetail](t, employee); got.Status != "IN_PROGRESS" || got.AssignedEngineerName == nil || *got.AssignedEngineerName != "Алексей" || got.SessionResult == nil || *got.SessionResult != cancelled {
		t.Fatalf("employee card after cancel = %+v", got)
	}
}

func TestCancelExpiredSession(t *testing.T) {
	h, repo := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	alex := switchProfile(t, h, "eng_1", nil)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", validTicket, anna), http.StatusCreated)
	assertStatus(t, perform(h, http.MethodPost, "/api/engineer/tickets/HD-104/take", "", alex), http.StatusNoContent)
	confirmation := perform(h, http.MethodPost, "/api/tickets/HD-104/session/confirm", "", alex)
	assertStatus(t, confirmation, http.StatusOK)
	session := decodeResponse[supportSession](t, confirmation)
	repo.now = session.EndsAt
	rejected := perform(h, http.MethodPost, "/api/tickets/HD-104/sessions/"+session.ID+"/cancel", "", alex)
	assertStatus(t, rejected, http.StatusConflict)
	if got := decodeResponse[errorResponse](t, rejected); got.Message == "" {
		t.Fatal("conflict must explain why cancellation was rejected")
	}
}

func (m *memoryRepository) EngineerTickets(_ context.Context, engineerID string) (queue, assigned []service.Ticket, err error) {
	for _, ticket := range m.tickets {
		if m.deletedTickets[ticket.ID] {
			continue
		}
		switch {
		case ticket.Status == service.TicketNew && ticket.AssignedEngineerID == nil:
			queue = append(queue, ticket)
		case ticket.AssignedEngineerID != nil && *ticket.AssignedEngineerID == engineerID:
			assigned = append(assigned, ticket)
		}
	}
	return queue, assigned, nil
}

func (m *memoryRepository) TakeTicket(_ context.Context, ticketID int64, engineerID string) error {
	for i, ticket := range m.tickets {
		if ticket.ID != ticketID || m.deletedTickets[ticketID] {
			continue
		}
		if ticket.Status != service.TicketNew || ticket.AssignedEngineerID != nil {
			return service.ErrTicketUnavailable
		}
		engineer := m.users[engineerID]
		ticket.Status = service.TicketInProgress
		ticket.AssignedEngineerID = &engineer.ID
		ticket.AssignedEngineerName = &engineer.Name
		m.tickets[i] = ticket
		return nil
	}
	return service.ErrNotFound
}

func (m *memoryRepository) TicketByEngineer(_ context.Context, engineerID string, ticketID int64) (service.Ticket, error) {
	for _, ticket := range m.tickets {
		if ticket.ID == ticketID && !m.deletedTickets[ticketID] && ticket.AssignedEngineerID != nil && *ticket.AssignedEngineerID == engineerID {
			return ticket, nil
		}
	}
	return service.Ticket{}, service.ErrNotFound
}

func (m *memoryRepository) SupportSession(_ context.Context, ticketID int64) (*service.SupportSession, error) {
	session, ok := m.supportSessions[ticketID]
	if !ok {
		return nil, nil
	}
	return &session, nil
}

func (m *memoryRepository) WithLockedSession(ctx context.Context, ticketID int64, update func(service.Ticket, *service.SupportSession, service.SessionWriter) (service.SupportSession, error)) (service.SupportSession, error) {
	for _, ticket := range m.tickets {
		if ticket.ID == ticketID && !m.deletedTickets[ticketID] {
			session, _ := m.SupportSession(ctx, ticketID)
			return update(ticket, session, m)
		}
	}
	return service.SupportSession{}, service.ErrNotFound
}

func (m *memoryRepository) Confirm(session service.SupportSession) (service.SupportSession, error) {
	m.supportSessions[session.TicketID] = session
	return session, nil
}

func (m *memoryRepository) Cancel(id int64, at time.Time, engineerID string) (service.SupportSession, error) {
	for ticketID, session := range m.supportSessions {
		if session.ID == id {
			session.CancelledAt = &at
			session.CancelledByEngineerID = &engineerID
			m.supportSessions[ticketID] = session
			return session, nil
		}
	}
	return service.SupportSession{}, service.ErrNotFound
}
