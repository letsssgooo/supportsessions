package httptransport

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/letsssgooo/supportsessions/internal/service"
)

func TestSessionCompletionFlow(t *testing.T) {
	h, repo := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	alex := switchProfile(t, h, "eng_1", nil)
	repo.users["user_2"] = service.User{ID: "user_2", Name: "Ирина", Role: service.RoleEngineer}
	irina := switchProfile(t, h, "user_2", nil)
	const (
		ticket   = "/api/tickets/HD-104"
		engineer = "/api/engineer/tickets/HD-104"
		confirm  = ticket + "/session/confirm"
	)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", validTicket, anna), http.StatusCreated)
	assertStatus(t, perform(h, http.MethodPost, engineer+"/take", "", alex), http.StatusNoContent)
	assertStatus(t, perform(h, http.MethodPost, ticket+"/sessions/1/complete", "", alex), http.StatusForbidden)
	unconfirmed := perform(h, http.MethodGet, engineer, "", alex)
	assertStatus(t, unconfirmed, http.StatusOK)
	if card := decodeResponse[ticketDetail](t, unconfirmed); card.CanComplete {
		t.Fatal("an unconfirmed ticket can be completed")
	}

	confirmation := perform(h, http.MethodPost, confirm, "", alex)
	assertStatus(t, confirmation, http.StatusOK)
	session := decodeResponse[supportSession](t, confirmation)
	complete := ticket + "/sessions/" + session.ID + "/complete"
	assertStatus(t, perform(h, http.MethodPost, complete, "", nil), http.StatusUnauthorized)
	assertStatus(t, perform(h, http.MethodPost, complete, "", anna), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodPost, complete, "", irina), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodPost, ticket+"/sessions/0"+session.ID+"/complete", "", alex), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", validTicket, anna), http.StatusCreated)
	assertStatus(t, perform(h, http.MethodPost, "/api/engineer/tickets/HD-105/take", "", alex), http.StatusNoContent)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets/HD-105/sessions/"+session.ID+"/complete", "", alex), http.StatusForbidden)

	repo.now = session.EndsAt.Add(time.Minute)
	before := perform(h, http.MethodGet, engineer, "", alex)
	assertStatus(t, before, http.StatusOK)
	if card := decodeResponse[ticketDetail](t, before); card.Status != service.TicketInProgress || !card.CanComplete || card.CanCancel {
		t.Fatalf("engineer card after the agreed interval = %+v", card)
	}
	employeeBefore := perform(h, http.MethodGet, ticket, "", anna)
	assertStatus(t, employeeBefore, http.StatusOK)
	if card := decodeResponse[ticketDetail](t, employeeBefore); card.CanComplete {
		t.Fatal("employee card offers completion")
	}

	for range 2 {
		completed := perform(h, http.MethodPost, complete, "", alex)
		assertStatus(t, completed, http.StatusNoContent)
		if completed.Body.Len() != 0 {
			t.Fatalf("unexpected completion response body %q", completed.Body.String())
		}
	}
	assertStatus(t, perform(h, http.MethodPost, confirm, "", alex), http.StatusConflict)
	assertStatus(t, perform(h, http.MethodPost, ticket+"/sessions/"+session.ID+"/cancel", "", alex), http.StatusConflict)

	for _, access := range []struct {
		path   string
		cookie *http.Cookie
	}{{engineer, alex}, {ticket, anna}} {
		response := perform(h, http.MethodGet, access.path, "", access.cookie)
		assertStatus(t, response, http.StatusOK)
		card := decodeResponse[ticketDetail](t, response)
		if card.Status != service.TicketClosed || card.CanConfirm || card.CanCancel || card.CanComplete ||
			card.Session == nil || *card.Session != session || card.AssignedEngineerName == nil || *card.AssignedEngineerName != "Алексей" {
			t.Fatalf("closed card at %s = %+v", access.path, card)
		}
	}
	checked := perform(h, http.MethodGet, ticket+"/session/check", "", anna)
	assertStatus(t, checked, http.StatusOK)
	if result := decodeResponse[sessionCheckResponse](t, checked); result.Status != service.SessionClosed ||
		result.TicketStatus != service.TicketClosed || result.Message != "Заявка закрыта" {
		t.Fatalf("employee session check = %+v", result)
	}

	queue := perform(h, http.MethodGet, "/api/engineer/tickets", "", alex)
	assertStatus(t, queue, http.StatusOK)
	list := decodeResponse[engineerTicketsResponse](t, queue)
	if slices.ContainsFunc(list.Queue, func(item ticketSummary) bool { return item.TicketNumber == "HD-104" }) ||
		!slices.ContainsFunc(list.Assigned, func(item ticketSummary) bool {
			return item.TicketNumber == "HD-104" && item.Status == service.TicketClosed
		}) {
		t.Fatalf("engineer lists after completion = %+v", list)
	}
}
