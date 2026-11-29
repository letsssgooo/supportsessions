package httptransport

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTicketDeletionAccess(t *testing.T) {
	h, _ := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	dmitry := switchProfile(t, h, "user_2", nil)
	alexey := switchProfile(t, h, "eng_1", nil)
	const ticket = "/api/tickets/HD-101"
	assertStatus(t, perform(h, http.MethodDelete, ticket, "", nil), http.StatusUnauthorized)
	assertStatus(t, perform(h, http.MethodDelete, "/api/tickets/HD-0101", "", anna), http.StatusBadRequest)
	for _, tc := range []struct {
		name   string
		path   string
		cookie *http.Cookie
	}{
		{"another employee", ticket, dmitry},
		{"engineer", ticket, alexey},
		{"missing ticket", "/api/tickets/HD-999", anna},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := perform(h, http.MethodDelete, tc.path, `{"ownerId":"user_1"}`, tc.cookie)
			assertStatus(t, result, http.StatusForbidden)
			if message := decodeResponse[errorResponse](t, result).Message; message != "Заявка недоступна" {
				t.Fatalf("denial message = %q", message)
			}
		})
	}

	foreignOrigin := httptest.NewRequest(http.MethodDelete, ticket, nil)
	foreignOrigin.Header.Set("Origin", "https://another.example")
	foreignOrigin.AddCookie(anna)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, foreignOrigin)
	assertStatus(t, w, http.StatusForbidden)
	assertTicketNumbers(t, h, anna, "HD-102", "HD-101")
}

func TestEmployeeDeletesOwnTicket(t *testing.T) {
	h, _ := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	alexey := switchProfile(t, h, "eng_1", nil)
	const (
		ticket   = "/api/tickets/HD-104"
		engineer = "/api/engineer/tickets/HD-104"
	)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", validTicket, anna), http.StatusCreated)
	assertStatus(t, perform(h, http.MethodPost, engineer+"/take", "", alexey), http.StatusNoContent)
	confirmation := perform(h, http.MethodPost, ticket+"/session/confirm", "", alexey)
	assertStatus(t, confirmation, http.StatusOK)
	session := decodeResponse[supportSession](t, confirmation)

	deleted := perform(h, http.MethodDelete, ticket, "", anna)
	assertStatus(t, deleted, http.StatusNoContent)
	if deleted.Body.Len() != 0 {
		t.Fatalf("deletion response = %q, want empty body", deleted.Body.String())
	}
	assertStatus(t, perform(h, http.MethodDelete, ticket, "", anna), http.StatusNoContent)
	assertTicketNumbers(t, h, anna, "HD-102", "HD-101")
	assertStatus(t, perform(h, http.MethodGet, ticket, "", anna), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodGet, ticket+"/session/check", "", anna), http.StatusForbidden)

	queue := perform(h, http.MethodGet, "/api/engineer/tickets", "", alexey)
	assertStatus(t, queue, http.StatusOK)
	if list := decodeResponse[engineerTicketsResponse](t, queue); len(list.Assigned) != 0 || len(list.Queue) != 3 {
		t.Fatalf("engineer tickets after deletion = %+v", list)
	}
	assertStatus(t, perform(h, http.MethodGet, engineer, "", alexey), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodPost, engineer+"/take", "", alexey), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodPost, ticket+"/session/confirm", "", alexey), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodPost, ticket+"/sessions/"+session.ID+"/cancel", "", alexey), http.StatusForbidden)
}
