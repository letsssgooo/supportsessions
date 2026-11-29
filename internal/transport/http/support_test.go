package httptransport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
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
	assertStatus(t, perform(h, http.MethodPost, ticket+"/sessions/104/cancel", "", alex), http.StatusForbidden)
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
	assertStatus(t, perform(h, http.MethodGet, engineer, "", alex), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodPost, confirm, "", alex), http.StatusForbidden)
	requeued := perform(h, http.MethodGet, "/api/engineer/tickets", "", alex)
	assertStatus(t, requeued, http.StatusOK)
	list := decodeResponse[engineerTicketsResponse](t, requeued)
	isRequeued := func(ticket ticketSummary) bool { return ticket.TicketNumber == "HD-104" }
	if !slices.ContainsFunc(list.Queue, isRequeued) || slices.ContainsFunc(list.Assigned, isRequeued) {
		t.Fatalf("canceled ticket did not move to the new queue: %+v", list)
	}

	repo.now = session.EndsAt
	repeat := perform(h, http.MethodPost, cancel, "", alex)
	assertStatus(t, repeat, http.StatusOK)
	if repeat.Body.String() != first.Body.String() {
		t.Fatalf("repeated cancellation changed result: %s", repeat.Body.String())
	}
	after := perform(h, http.MethodGet, check, "", anna)
	assertStatus(t, after, http.StatusOK)
	cancelled := decodeResponse[sessionCheckResponse](t, after)
	if cancelled.Status != service.SessionCancelled || cancelled.Message != "Сеанс отменен" ||
		cancelled.TicketStatus != service.TicketNew || cancelled.AssignedEngineerName != nil {
		t.Fatalf("cancelled session result = %+v", cancelled)
	}
	employee := perform(h, http.MethodGet, ticket, "", anna)
	assertStatus(t, employee, http.StatusOK)
	if got := decodeResponse[ticketDetail](t, employee); got.Status != service.TicketNew || got.AssignedEngineerName != nil ||
		got.SessionResult == nil || *got.SessionResult != cancelled.sessionResultResponse ||
		got.Session == nil || got.Session.ID != session.ID || !got.Session.ConfirmedAt.Equal(session.ConfirmedAt) ||
		got.Session.CancelledAt == nil || !got.Session.CancelledAt.Equal(when) {
		t.Fatalf("employee card after cancel = %+v", got)
	}
}

func TestCancelledSessionDoesNotAffectNextAssignment(t *testing.T) {
	const irinaProfileID = "user_2"
	h, repo := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	alex := switchProfile(t, h, "eng_1", nil)
	repo.users[irinaProfileID] = service.User{ID: irinaProfileID, Name: "Ирина", Role: service.RoleEngineer}
	irina := switchProfile(t, h, irinaProfileID, nil)
	const (
		ticket   = "/api/tickets/HD-104"
		engineer = "/api/engineer/tickets/HD-104"
		confirm  = ticket + "/session/confirm"
	)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", validTicket, anna), http.StatusCreated)
	assertStatus(t, perform(h, http.MethodPost, engineer+"/take", "", alex), http.StatusNoContent)
	firstConfirmation := perform(h, http.MethodPost, confirm, "", alex)
	assertStatus(t, firstConfirmation, http.StatusOK)
	firstSession := decodeResponse[supportSession](t, firstConfirmation)
	oldCancel := ticket + "/sessions/" + firstSession.ID + "/cancel"
	firstCancel := perform(h, http.MethodPost, oldCancel, "", alex)
	assertStatus(t, firstCancel, http.StatusOK)

	assertStatus(t, perform(h, http.MethodPost, engineer+"/take", "", irina), http.StatusNoContent)
	assertStatus(t, perform(h, http.MethodPost, oldCancel, "", irina), http.StatusForbidden)
	oldRetry := perform(h, http.MethodPost, oldCancel, "", alex)
	assertStatus(t, oldRetry, http.StatusOK)
	if oldRetry.Body.String() != firstCancel.Body.String() {
		t.Fatalf("retry after reassignment changed the old cancellation: %s", oldRetry.Body.String())
	}
	assigned := perform(h, http.MethodGet, engineer, "", irina)
	assertStatus(t, assigned, http.StatusOK)
	if got := decodeResponse[ticketDetail](t, assigned); got.Status != service.TicketInProgress || !got.CanConfirm || got.CanCancel {
		t.Fatalf("new assignment cannot confirm a fresh session: %+v", got)
	}

	repo.now = firstSession.StartsAt
	newConfirmation := perform(h, http.MethodPost, confirm, "", irina)
	assertStatus(t, newConfirmation, http.StatusOK)
	newSession := decodeResponse[supportSession](t, newConfirmation)
	if newSession.ID == "" || newSession.ID == firstSession.ID || newSession.ConfirmedByEngineerID != irinaProfileID ||
		newSession.CancelledAt != nil || !newSession.StartsAt.Equal(firstSession.StartsAt) || !newSession.EndsAt.Equal(firstSession.EndsAt) {
		t.Fatalf("second confirmation did not create a fresh session: %+v", newSession)
	}
	oldRetry = perform(h, http.MethodPost, oldCancel, "", alex)
	assertStatus(t, oldRetry, http.StatusOK)
	if oldRetry.Body.String() != firstCancel.Body.String() {
		t.Fatalf("retry after confirmation changed the old cancellation: %s", oldRetry.Body.String())
	}
	verified := perform(h, http.MethodGet, ticket+"/session/check", "", anna)
	assertStatus(t, verified, http.StatusOK)
	if got := decodeResponse[sessionCheckResponse](t, verified); got.Status != service.SessionConfirmed ||
		got.TicketStatus != service.TicketInProgress || got.Session == nil || *got.Session != newSession {
		t.Fatalf("retry on old session affected new confirmation: %+v", got)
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
	card := perform(h, http.MethodGet, "/api/engineer/tickets/HD-104", "", alex)
	assertStatus(t, card, http.StatusOK)
	if got := decodeResponse[ticketDetail](t, card); got.Status != service.TicketInProgress || got.Session == nil || got.Session.CancelledAt != nil {
		t.Fatalf("expired cancellation changed the ticket or session: %+v", got)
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
	var latest service.SupportSession
	for _, session := range m.supportSessions {
		if session.TicketID == ticketID && session.ID > latest.ID {
			latest = session
		}
	}
	if latest.ID == 0 {
		return nil, nil
	}
	return &latest, nil
}

func (m *memoryRepository) WithLockedSession(ctx context.Context, ticketID, sessionID int64, update func(service.Ticket, *service.SupportSession, service.SessionWriter) (service.SupportSession, error)) (service.SupportSession, error) {
	for _, ticket := range m.tickets {
		if ticket.ID == ticketID && !m.deletedTickets[ticketID] {
			var session *service.SupportSession
			if sessionID == 0 {
				session, _ = m.SupportSession(ctx, ticketID)
			} else if found, ok := m.supportSessions[sessionID]; ok && found.TicketID == ticketID {
				session = &found
			}
			return update(ticket, session, memorySessionWriter{memoryRepository: m, ticketID: ticketID})
		}
	}
	return service.SupportSession{}, service.ErrNotFound
}

type memorySessionWriter struct {
	*memoryRepository
	ticketID int64
}

func (w memorySessionWriter) Complete(engineerID string) error {
	for i, ticket := range w.tickets {
		if ticket.ID == w.ticketID && !w.deletedTickets[ticket.ID] && ticket.Status == service.TicketInProgress &&
			ticket.AssignedEngineerID != nil && *ticket.AssignedEngineerID == engineerID {
			w.tickets[i].Status = service.TicketClosed
			return nil
		}
	}
	return service.ErrForbidden
}

func (m *memoryRepository) Confirm(session service.SupportSession) (service.SupportSession, error) {
	m.nextSessionID++
	session.ID = m.nextSessionID
	m.supportSessions[session.ID] = session
	return session, nil
}

func (m *memoryRepository) Cancel(id int64, at time.Time, engineerID string) (service.SupportSession, error) {
	session, ok := m.supportSessions[id]
	if !ok || session.CancelledAt != nil {
		return service.SupportSession{}, service.ErrNotFound
	}
	for i, ticket := range m.tickets {
		if ticket.ID == session.TicketID && !m.deletedTickets[ticket.ID] {
			session.CancelledAt = &at
			session.CancelledByEngineerID = &engineerID
			m.supportSessions[id] = session
			m.tickets[i].Status = service.TicketNew
			m.tickets[i].AssignedEngineerID = nil
			m.tickets[i].AssignedEngineerName = nil
			return session, nil
		}
	}
	return service.SupportSession{}, service.ErrNotFound
}
