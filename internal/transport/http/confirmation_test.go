package httptransport

import (
	"net/http"
	"testing"
	"time"

	"github.com/letsssgooo/supportsessions/internal/service"
)

func TestSessionConfirmationUsesServerData(t *testing.T) {
	h, repo := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	alex := switchProfile(t, h, "eng_1", nil)
	const (
		employeeCard = "/api/tickets/HD-104"
		engineerCard = "/api/engineer/tickets/HD-104"
		confirm      = employeeCard + "/session/confirm"
	)
	created := perform(h, http.MethodPost, "/api/tickets", validTicket, anna)
	assertStatus(t, created, http.StatusCreated)
	ticket := decodeResponse[ticketDetail](t, created)
	assertStatus(t, perform(h, http.MethodPost, engineerCard+"/take", "", alex), http.StatusNoContent)

	before := perform(h, http.MethodGet, engineerCard, "", alex)
	assertStatus(t, before, http.StatusOK)
	if got := decodeResponse[ticketDetail](t, before); got.Session != nil || !got.CanConfirm {
		t.Fatalf("unconfirmed engineer card = %+v", got)
	}

	repo.now = repo.now.In(time.FixedZone("test UTC+3", 3*60*60))
	const clientValues = `{"id":"999","confirmedByEngineerId":"user_2","startsAt":"2000-01-01T00:00:00Z","endsAt":"2000-01-01T01:00:00Z","confirmedAt":"2000-01-01T00:00:00Z"}`
	response := perform(h, http.MethodPost, confirm, clientValues, alex)
	assertStatus(t, response, http.StatusOK)
	confirmed := decodeResponse[supportSession](t, response)
	if confirmed.ID == "" || confirmed.ID == "999" {
		t.Fatalf("confirmed session did not receive a server-generated ID: %+v", confirmed)
	}
	want := supportSession{
		ID: confirmed.ID, StartsAt: ticket.ProposedStart, EndsAt: ticket.ProposedEnd,
		ConfirmedAt: repo.now.UTC(), ConfirmedByEngineerID: "eng_1",
	}
	if confirmed != want {
		t.Fatalf("confirmed session = %+v, want %+v", confirmed, want)
	}

	for _, card := range []struct {
		path   string
		cookie *http.Cookie
	}{
		{employeeCard, anna},
		{engineerCard, alex},
	} {
		response := perform(h, http.MethodGet, card.path, "", card.cookie)
		assertStatus(t, response, http.StatusOK)
		got := decodeResponse[ticketDetail](t, response)
		if got.Session == nil || *got.Session != want || got.CanConfirm || got.Status != service.TicketInProgress {
			t.Fatalf("card %s = %+v, want saved session and in-progress status", card.path, got)
		}
	}

	repo.now = want.EndsAt.Add(time.Minute)
	retry := perform(h, http.MethodPost, confirm, "", alex)
	assertStatus(t, retry, http.StatusOK)
	if got := decodeResponse[supportSession](t, retry); got != want {
		t.Fatalf("repeated confirmation = %+v, want original %+v", got, want)
	}
}

func TestSessionConfirmationRejectsUnauthorizedAndExpiredRequests(t *testing.T) {
	h, repo := newTestHandler(true, false)
	repo.users["user_2"] = service.User{ID: "user_2", Name: "Ирина", Role: service.RoleEngineer}
	anna := switchProfile(t, h, "user_1", nil)
	alex := switchProfile(t, h, "eng_1", nil)
	irina := switchProfile(t, h, "user_2", nil)
	const confirm = "/api/tickets/HD-104/session/confirm"
	created := perform(h, http.MethodPost, "/api/tickets", validTicket, anna)
	assertStatus(t, created, http.StatusCreated)
	assertStatus(t, perform(h, http.MethodPost, confirm, "", nil), http.StatusUnauthorized)
	assertStatus(t, perform(h, http.MethodPost, confirm, "", alex), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodPost, "/api/engineer/tickets/HD-104/take", "", alex), http.StatusNoContent)

	const deniedMessage = "Действие недоступно для этого профиля"
	for _, tc := range []struct {
		name    string
		path    string
		cookie  *http.Cookie
		status  int
		message string
	}{
		{"employee", confirm, anna, http.StatusForbidden, deniedMessage},
		{"other engineer", confirm, irina, http.StatusForbidden, deniedMessage},
		{"missing ticket", "/api/tickets/HD-999/session/confirm", alex, http.StatusForbidden, deniedMessage},
		{"malformed number", "/api/tickets/104/session/confirm", alex, http.StatusBadRequest, "Некорректный номер заявки"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := perform(h, http.MethodPost, tc.path, "", tc.cookie)
			assertStatus(t, response, tc.status)
			if got := decodeResponse[errorResponse](t, response); got.Message != tc.message {
				t.Fatalf("error = %q, want %q", got.Message, tc.message)
			}
		})
	}

	repo.now = decodeResponse[ticketDetail](t, created).ProposedEnd
	expired := perform(h, http.MethodPost, confirm, "", alex)
	assertStatus(t, expired, http.StatusConflict)
	if got := decodeResponse[errorResponse](t, expired); got.Message != "Согласованное время закончилось" {
		t.Fatalf("unexpected expiry reason: %q", got.Message)
	}
	if len(repo.supportSessions) != 0 {
		t.Fatalf("rejected requests saved sessions: %+v", repo.supportSessions)
	}
}

func TestEngineerCardActionDeadline(t *testing.T) {
	h, repo := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	alex := switchProfile(t, h, "eng_1", nil)
	const card = "/api/engineer/tickets/HD-104"
	created := perform(h, http.MethodPost, "/api/tickets", validTicket, anna)
	assertStatus(t, created, http.StatusCreated)
	end := decodeResponse[ticketDetail](t, created).ProposedEnd
	assertStatus(t, perform(h, http.MethodPost, card+"/take", "", alex), http.StatusNoContent)

	assertDeadline := func(t *testing.T, now time.Time, canConfirm, canCancel bool, expiresInMs int64) {
		t.Helper()
		repo.now = now
		response := perform(h, http.MethodGet, card, "", alex)
		assertStatus(t, response, http.StatusOK)
		got := decodeResponse[struct {
			CanConfirm        bool   `json:"canConfirm"`
			CanCancel         bool   `json:"canCancel"`
			ActionExpiresInMs *int64 `json:"actionExpiresInMs"`
		}](t, response)
		if got.CanConfirm != canConfirm || got.CanCancel != canCancel {
			t.Fatalf("canConfirm/canCancel = %t/%t, want %t/%t", got.CanConfirm, got.CanCancel, canConfirm, canCancel)
		}
		if got.ActionExpiresInMs == nil {
			if expiresInMs != 0 {
				t.Fatalf("actionExpiresInMs missing, want %d", expiresInMs)
			}
		} else if expiresInMs == 0 || *got.ActionExpiresInMs != expiresInMs {
			t.Fatalf("actionExpiresInMs = %d, want %d (omitted when 0)", *got.ActionExpiresInMs, expiresInMs)
		}
	}

	t.Run("confirmation deadline", func(t *testing.T) {
		assertDeadline(t, end.Add(-1250*time.Millisecond), true, false, 1250)
	})
	t.Run("confirmation expires at end", func(t *testing.T) {
		assertDeadline(t, end, false, false, 0)
	})
	repo.now = end.Add(-time.Minute)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets/HD-104/session/confirm", "", alex), http.StatusOK)
	t.Run("cancellation deadline rounds up", func(t *testing.T) {
		assertDeadline(t, end.Add(-time.Nanosecond), false, true, 1)
	})
	t.Run("cancellation expires at end", func(t *testing.T) {
		assertDeadline(t, end, false, false, 0)
	})
}
