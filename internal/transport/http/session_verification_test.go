package httptransport

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/letsssgooo/supportsessions/internal/service"
)

func TestEmployeeSessionVerification(t *testing.T) {
	h, repo := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	alexey := switchProfile(t, h, "eng_1", nil)
	const ticket = "/api/tickets/HD-104"
	const check = ticket + "/session/check"
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", validTicket, anna), http.StatusCreated)

	assertResult := func(t *testing.T, status service.SessionStatus, message string, expiresIn time.Duration) {
		t.Helper()
		card := perform(h, http.MethodGet, ticket, "", anna)
		assertStatus(t, card, http.StatusOK)
		checkResponse := perform(h, http.MethodGet, check, "", anna)
		assertStatus(t, checkResponse, http.StatusOK)
		got := decodeResponse[sessionCheckResponse](t, checkResponse)
		want := sessionResultResponse{Status: status, Message: message, ExpiresInMs: expiresIn.Milliseconds()}
		if got.sessionResultResponse != want {
			t.Errorf("verification result = %+v, want %+v", got, want)
		}
		detail := decodeResponse[ticketDetail](t, card)
		if detail.SessionResult == nil || *detail.SessionResult != got.sessionResultResponse {
			t.Errorf("card result = %+v, explicit check = %+v", detail.SessionResult, got.sessionResultResponse)
		}
		if got.TicketStatus != detail.Status || !reflect.DeepEqual(got.AssignedEngineerName, detail.AssignedEngineerName) || !reflect.DeepEqual(got.Session, detail.Session) {
			t.Errorf("explicit check returned different ticket facts: check = %+v, card = %+v", got, detail)
		}
	}

	t.Run("unassigned", func(t *testing.T) {
		assertResult(t, "NO_ENGINEER", "Инженер еще не назначен", 0)
	})
	assertStatus(t, perform(h, http.MethodPost, "/api/engineer/tickets/HD-104/take", "", alexey), http.StatusNoContent)
	t.Run("unconfirmed", func(t *testing.T) {
		assertResult(t, "UNCONFIRMED", "Сеанс еще не подтвержден", 0)
	})

	confirmation := perform(h, http.MethodPost, ticket+"/session/confirm", "", alexey)
	assertStatus(t, confirmation, http.StatusOK)
	session := decodeResponse[supportSession](t, confirmation)
	for _, tc := range []struct {
		name      string
		now       time.Time
		status    service.SessionStatus
		message   string
		expiresIn time.Duration
	}{
		{"before start", session.StartsAt.Add(-time.Second), "UPCOMING", "Согласованное время еще не наступило", 30*time.Minute + time.Second},
		{"at start", session.StartsAt, "CONFIRMED", "Сеанс подтвержден", 30 * time.Minute},
		{"inside the window", session.StartsAt.Add(10 * time.Minute), "CONFIRMED", "Сеанс подтвержден", 20 * time.Minute},
		{"just before end", session.EndsAt.Add(-time.Nanosecond), "CONFIRMED", "Сеанс подтвержден", time.Millisecond},
		{"at end", session.EndsAt, "EXPIRED", "Согласованное время закончилось", 0},
		{"after end", session.EndsAt.Add(time.Minute), "EXPIRED", "Согласованное время закончилось", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo.now = tc.now
			assertResult(t, tc.status, tc.message, tc.expiresIn)
		})
	}

	t.Run("confirmed by another engineer", func(t *testing.T) {
		repo.now = session.StartsAt.Add(10 * time.Minute)
		original, err := repo.SupportSession(t.Context(), 104)
		if err != nil || original == nil {
			t.Fatalf("load confirmed session: %+v, %v", original, err)
		}
		mismatched := *original
		mismatched.ConfirmedByEngineerID = "eng_2"
		repo.supportSessions[original.ID] = mismatched
		defer func() { repo.supportSessions[original.ID] = *original }()
		assertResult(t, "UNCONFIRMED", "Сеанс еще не подтвержден", 0)
	})
	t.Run("closed", func(t *testing.T) {
		for i, item := range repo.tickets {
			if item.ID == 104 {
				repo.tickets[i].Status = service.TicketClosed
				defer func() { repo.tickets[i].Status = item.Status }()
				break
			}
		}
		assertResult(t, "CLOSED", "Заявка закрыта", 0)
	})

	repo.now = session.EndsAt.Add(-time.Second)
	assertStatus(t, perform(h, http.MethodPost, ticket+"/sessions/"+session.ID+"/cancel", "", alexey), http.StatusOK)
	t.Run("cancelled during the window", func(t *testing.T) {
		assertResult(t, "CANCELLED", "Сеанс отменен", 0)
	})
	repo.now = session.EndsAt.Add(time.Second)
	t.Run("cancelled after end", func(t *testing.T) {
		assertResult(t, "CANCELLED", "Сеанс отменен", 0)
	})
}

func TestEmployeeSessionVerificationAccess(t *testing.T) {
	h, _ := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	dmitry := switchProfile(t, h, "user_2", nil)
	alexey := switchProfile(t, h, "eng_1", nil)
	const ticket = "/api/tickets/HD-101/session/check"
	assertStatus(t, perform(h, http.MethodGet, ticket, "", nil), http.StatusUnauthorized)
	assertStatus(t, perform(h, http.MethodGet, "/api/tickets/HD-0101/session/check", "", anna), http.StatusBadRequest)

	denied := perform(h, http.MethodGet, ticket, "", dmitry)
	assertStatus(t, denied, http.StatusForbidden)
	if got := decodeResponse[errorResponse](t, denied).Message; got != "Заявка недоступна" {
		t.Fatalf("access denial message = %q", got)
	}
	for _, tc := range []struct {
		name   string
		path   string
		cookie *http.Cookie
	}{
		{"Anna checks a missing ticket", "/api/tickets/HD-999/session/check", anna},
		{"engineer checks an employee ticket", ticket, alexey},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := perform(h, http.MethodGet, tc.path, "", tc.cookie)
			assertStatus(t, response, http.StatusForbidden)
			if got := response.Body.String(); got != denied.Body.String() {
				t.Errorf("verification access denial = %q, want %q", got, denied.Body.String())
			}
		})
	}
}
