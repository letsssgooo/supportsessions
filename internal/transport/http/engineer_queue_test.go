package httptransport

import (
	"net/http"
	"slices"
	"testing"

	"github.com/letsssgooo/supportsessions/internal/service"
)

func TestEngineerQueueRequiresEngineerSession(t *testing.T) {
	h, _ := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	alex := switchProfile(t, h, "eng_1", nil)
	assertStatus(t, perform(h, http.MethodPost, "/api/engineer/tickets/HD-101/take", "", alex), http.StatusNoContent)

	for _, route := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/engineer/tickets"},
		{http.MethodGet, "/api/engineer/tickets/HD-101"},
		{http.MethodPost, "/api/engineer/tickets/HD-102/take"},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			assertStatus(t, perform(h, route.method, route.path, "", nil), http.StatusUnauthorized)
			assertStatus(t, perform(h, route.method, route.path, "", anna), http.StatusForbidden)
		})
	}
	assertStatus(t, perform(h, http.MethodPost, "/api/engineer/tickets/HD-102/take", "", alex), http.StatusNoContent)
}

func TestEngineerQueueAssignment(t *testing.T) {
	h, repo := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	alex := switchProfile(t, h, "eng_1", nil)
	repo.users["user_2"] = service.User{ID: "user_2", Name: "Ирина", Role: service.RoleEngineer}
	irina := switchProfile(t, h, "user_2", nil)
	const (
		queue = "/api/engineer/tickets"
		card  = queue + "/HD-104"
		take  = card + "/take"
	)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", validTicket, anna), http.StatusCreated)
	assertStatus(t, perform(h, http.MethodGet, card, "", alex), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodGet, queue+"/HD-0104", "", alex), http.StatusBadRequest)
	assertStatus(t, perform(h, http.MethodPost, queue+"/HD-999/take", "", alex), http.StatusForbidden)

	assignment := perform(h, http.MethodPost, take, `{"assignedEngineerId":"user_2","status":"CLOSED"}`, alex)
	assertStatus(t, assignment, http.StatusNoContent)
	if assignment.Body.Len() != 0 {
		t.Fatalf("assignment returned a body: %s", assignment.Body.String())
	}
	conflict := perform(h, http.MethodPost, take, "", irina)
	assertStatus(t, conflict, http.StatusConflict)
	if message := decodeResponse[errorResponse](t, conflict).Message; message != "Заявка уже недоступна в общей очереди" {
		t.Fatalf("conflict message = %q", message)
	}

	assignedCard := perform(h, http.MethodGet, card, "", alex)
	assertStatus(t, assignedCard, http.StatusOK)
	assigned := decodeResponse[ticketDetail](t, assignedCard)
	if assigned.OwnerName != "Анна" || assigned.Description != "Нужно проверить подключение принтера" ||
		assigned.Status != service.TicketInProgress || assigned.AssignedEngineerName == nil || *assigned.AssignedEngineerName != "Алексей" {
		t.Fatalf("assigned card = %+v", assigned)
	}
	assertStatus(t, perform(h, http.MethodGet, card, "", irina), http.StatusForbidden)
	ownerCard := perform(h, http.MethodGet, "/api/tickets/HD-104", "", anna)
	assertStatus(t, ownerCard, http.StatusOK)
	owner := decodeResponse[ticketDetail](t, ownerCard)
	if owner.Status != service.TicketInProgress || owner.AssignedEngineerName == nil || *owner.AssignedEngineerName != "Алексей" {
		t.Fatalf("owner card after assignment = %+v", owner)
	}

	for _, engineer := range []struct {
		name         string
		cookie       *http.Cookie
		wantAssigned int
	}{
		{"Алексей", alex, 1},
		{"Ирина", irina, 0},
	} {
		result := perform(h, http.MethodGet, queue, "", engineer.cookie)
		assertStatus(t, result, http.StatusOK)
		list := decodeResponse[engineerTicketsResponse](t, result)
		if list.Assigned == nil || len(list.Assigned) != engineer.wantAssigned ||
			(engineer.wantAssigned == 1 && list.Assigned[0].TicketNumber != "HD-104") {
			t.Fatalf("assigned tickets for %s = %+v", engineer.name, list.Assigned)
		}
		if len(list.Queue) != 3 || slices.ContainsFunc(list.Queue, func(ticket ticketSummary) bool {
			return ticket.TicketNumber == "HD-104"
		}) {
			t.Fatalf("queue for %s after assignment = %+v", engineer.name, list.Queue)
		}
	}
}
