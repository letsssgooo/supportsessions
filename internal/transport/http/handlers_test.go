package httptransport

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/letsssgooo/supportsessions/internal/service"
)

const validTicket = `{"subject":"Принтер не печатает","description":"Нужно проверить подключение принтера","proposedStart":"2026-11-29T15:00:00+03:00","proposedEnd":"2026-11-29T15:30:00+03:00","ownerId":"user_2","status":"CLOSED","assignedEngineerId":"eng_1"}`

func TestEmployeeTicketFlow(t *testing.T) {
	h, repo := newTestHandler(true, false)
	me := perform(h, http.MethodGet, "/api/me", "", nil)
	assertStatus(t, me, http.StatusUnauthorized)
	if mode := me.Header().Get("X-Demo-Mode"); mode != "true" {
		t.Fatalf("unauthenticated demo mode = %q, want true", mode)
	}
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", validTicket, nil), http.StatusUnauthorized)

	anna := switchProfile(t, h, "user_1", nil)
	me = perform(h, http.MethodGet, "/api/me", "", anna)
	assertStatus(t, me, http.StatusOK)
	if mode := me.Header().Get("X-Demo-Mode"); mode != "true" {
		t.Fatalf("authenticated demo mode = %q, want true", mode)
	}
	if me.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("response with current profile must not be cached")
	}
	if user := decodeResponse[userResponse](t, me); user.ID != "user_1" || user.Role != "employee" {
		t.Fatalf("current profile = %+v", user)
	}
	assertTicketNumbers(t, h, anna, "HD-102", "HD-101")

	foreign := perform(h, http.MethodGet, "/api/tickets/HD-103", "", anna)
	missing := perform(h, http.MethodGet, "/api/tickets/HD-999", "", anna)
	assertStatus(t, foreign, http.StatusForbidden)
	assertStatus(t, missing, http.StatusForbidden)
	if foreign.Body.String() != missing.Body.String() || decodeResponse[errorResponse](t, foreign).Message != "Заявка недоступна" {
		t.Fatal("a foreign ticket must not be distinguishable from a missing ticket")
	}

	created := perform(h, http.MethodPost, "/api/tickets", validTicket, anna)
	assertStatus(t, created, http.StatusCreated)
	if created.Header().Get("Location") != "/api/tickets/HD-104" {
		t.Fatalf("location = %q", created.Header().Get("Location"))
	}
	ticket := decodeResponse[ticketDetail](t, created)
	if ticket.TicketNumber != "HD-104" || ticket.Status != "NEW" || ticket.AssignedEngineerName != nil || ticket.Description != "Нужно проверить подключение принтера" {
		t.Fatalf("created ticket = %+v", ticket)
	}
	if ticket.SessionResult == nil || ticket.SessionResult.Status != service.SessionNoEngineer {
		t.Fatalf("created ticket session result = %+v, want NO_ENGINEER", ticket.SessionResult)
	}
	if got := ticket.ProposedStart.Format(time.RFC3339); got != "2026-11-29T12:00:00Z" {
		t.Fatalf("UTC start time = %q", got)
	}
	if owner := repo.tickets[len(repo.tickets)-1].OwnerID; owner != "user_1" {
		t.Fatalf("stored ticket owner = %q", owner)
	}
	assertTicketNumbers(t, h, anna, "HD-104", "HD-102", "HD-101")
	card := perform(h, http.MethodGet, "/api/tickets/HD-104", "", anna)
	assertStatus(t, card, http.StatusOK)
	if readBack := decodeResponse[ticketDetail](t, card); readBack.TicketNumber != ticket.TicketNumber || readBack.Description != ticket.Description {
		t.Fatalf("opened ticket = %+v", readBack)
	}

	dmitry := switchProfile(t, h, "user_2", anna)
	assertStatus(t, perform(h, http.MethodGet, "/api/me", "", anna), http.StatusUnauthorized)
	assertTicketNumbers(t, h, dmitry, "HD-103")
	assertStatus(t, perform(h, http.MethodGet, "/api/tickets/HD-104", "", dmitry), http.StatusForbidden)

	engineer := switchProfile(t, h, "eng_1", dmitry)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", validTicket, engineer), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", "{", engineer), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", "", engineer), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodGet, "/api/tickets", "", engineer), http.StatusForbidden)
	assertStatus(t, perform(h, http.MethodGet, "/api/tickets/HD-104", "", engineer), http.StatusForbidden)
}

func TestRejectsInvalidAndCrossOriginRequests(t *testing.T) {
	h, repo := newTestHandler(true, false)
	anna := switchProfile(t, h, "user_1", nil)
	result := perform(h, http.MethodPost, "/api/tickets", `{"subject":"a"}`, anna)
	assertStatus(t, result, http.StatusBadRequest)
	fields := decodeResponse[errorResponse](t, result).Fields
	if fields["subject"] == "" || fields["description"] == "" || fields["proposedStart"] == "" || fields["proposedEnd"] == "" {
		t.Fatalf("expected errors for each invalid field, got %v", fields)
	}
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", validTicket+` {}`, anna), http.StatusBadRequest)
	assertStatus(t, perform(h, http.MethodPost, "/api/tickets", `null`, anna), http.StatusBadRequest)
	assertStatus(t, perform(h, http.MethodGet, "/api/tickets/bad-number", "", anna), http.StatusBadRequest)
	result = perform(h, http.MethodPost, "/api/tickets", `{"subject":"Принтер не печатает","description":"Нужно проверить подключение принтера","proposedStart":"9999-12-31T23:30:00-05:00","proposedEnd":"9999-12-31T23:45:00-05:00"}`, anna)
	assertStatus(t, result, http.StatusBadRequest)
	fields = decodeResponse[errorResponse](t, result).Fields
	if fields["proposedStart"] == "" || fields["proposedEnd"] == "" {
		t.Fatalf("expected errors for both dates outside the UTC response range, got %v", fields)
	}

	r := httptest.NewRequest(http.MethodPost, "/api/tickets", strings.NewReader(validTicket))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://another.example")
	r.AddCookie(anna)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	assertStatus(t, w, http.StatusForbidden)
	if len(repo.tickets) != 3 {
		t.Fatalf("invalid or foreign-origin request created a ticket: %d tickets", len(repo.tickets))
	}
}

func TestDemoLoginIsDisabledOutsideDemo(t *testing.T) {
	h, _ := newTestHandler(false, false)
	me := perform(h, http.MethodGet, "/api/me", "", nil)
	assertStatus(t, me, http.StatusUnauthorized)
	if mode := me.Header().Get("X-Demo-Mode"); mode != "false" {
		t.Fatalf("non-demo mode = %q, want false", mode)
	}
	result := perform(h, http.MethodPost, "/api/demo/session", `{"profileId":"user_1"}`, nil)
	assertStatus(t, result, http.StatusNotFound)
	if len(result.Result().Cookies()) != 0 {
		t.Fatal("disabled demo login issued a cookie")
	}
}

func TestSecureCookieWhenHTTPSIsTerminatedAtProxy(t *testing.T) {
	h, _ := newTestHandler(true, true)
	if cookie := switchProfile(t, h, "user_1", nil); !cookie.Secure {
		t.Fatal("HTTPS deployment must issue a secure session cookie")
	}
}

func switchProfile(t *testing.T, h http.Handler, profileID string, previous *http.Cookie) *http.Cookie {
	t.Helper()
	input, err := json.Marshal(loginRequest{ProfileID: profileID})
	if err != nil {
		t.Fatal(err)
	}
	result := perform(h, http.MethodPost, "/api/demo/session", string(input), previous)
	assertStatus(t, result, http.StatusOK)
	if user := decodeResponse[userResponse](t, result); user.ID != profileID {
		t.Fatalf("selected profile = %+v, want %q", user, profileID)
	}
	cookies := result.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Name != sessionCookie || cookies[0].Value == "" {
		t.Fatalf("expected an opaque HttpOnly session cookie, got %v", cookies)
	}
	if previous != nil && previous.Value == cookies[0].Value {
		t.Fatal("profile switch reused the old token")
	}
	return cookies[0]
}

func assertTicketNumbers(t *testing.T, h http.Handler, cookie *http.Cookie, expected ...string) {
	t.Helper()
	result := perform(h, http.MethodGet, "/api/tickets", "", cookie)
	assertStatus(t, result, http.StatusOK)
	list := decodeResponse[[]ticketSummary](t, result)
	if len(list) != len(expected) {
		t.Fatalf("ticket list = %v, want %v", list, expected)
	}
	for index, number := range expected {
		if list[index].TicketNumber != number {
			t.Fatalf("ticket %d = %q, want %q", index, list[index].TicketNumber, number)
		}
	}
}

func perform(h http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func assertStatus(t *testing.T, result *httptest.ResponseRecorder, expected int) {
	t.Helper()
	if result.Code != expected {
		t.Fatalf("status = %d, want %d. Response %s", result.Code, expected, result.Body.String())
	}
}

func decodeResponse[T any](t *testing.T, response *httptest.ResponseRecorder) T {
	t.Helper()
	var body T
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response %q: %v", response.Body.String(), err)
	}
	return body
}

type memoryRepository struct {
	users           map[string]service.User
	tickets         []service.Ticket
	deletedTickets  map[int64]bool
	supportSessions map[int64]service.SupportSession
	nextSessionID   int64
	now             time.Time
}

func newTestHandler(demoMode, secureCookies bool) (http.Handler, *memoryRepository) {
	now := time.Date(2026, time.November, 29, 11, 0, 0, 0, time.UTC)
	repo := &memoryRepository{
		now:             now,
		deletedTickets:  make(map[int64]bool),
		supportSessions: make(map[int64]service.SupportSession),
		users: map[string]service.User{
			"user_1": {ID: "user_1", Name: "Анна", Role: "employee", Department: "Бухгалтерия"},
			"user_2": {ID: "user_2", Name: "Дмитрий", Role: "employee", Department: "Маркетинг"},
			"eng_1":  {ID: "eng_1", Name: "Алексей", Role: "engineer", Department: "ИТ-поддержка"},
		},
		tickets: []service.Ticket{
			{ID: 101, OwnerID: "user_1", Subject: "Почта", Status: "NEW", CreatedAt: now.Add(-3 * time.Hour)},
			{ID: 102, OwnerID: "user_1", Subject: "Принтер", Status: "NEW", CreatedAt: now.Add(-2 * time.Hour)},
			{ID: 103, OwnerID: "user_2", Subject: "Доступ", Status: "NEW", CreatedAt: now.Add(-time.Hour)},
		},
	}
	clock := func() time.Time { return repo.now }
	return New(service.NewTickets(repo, clock), service.NewSessions(repo), service.NewSupport(repo, clock), demoMode, secureCookies), repo
}

func (m *memoryRepository) UserByID(_ context.Context, id string) (service.User, error) {
	user, ok := m.users[id]
	if !ok {
		return service.User{}, service.ErrNotFound
	}
	return user, nil
}

func (m *memoryRepository) CreateTicket(_ context.Context, newTicket service.NewTicket) (service.Ticket, error) {
	ticket := service.Ticket{
		ID: int64(101 + len(m.tickets)), OwnerID: newTicket.OwnerID,
		OwnerName: m.users[newTicket.OwnerID].Name,
		Subject:   newTicket.Subject, Description: newTicket.Description,
		ProposedStart: newTicket.ProposedStart, ProposedEnd: newTicket.ProposedEnd,
		Status: "NEW", CreatedAt: newTicket.CreatedAt,
	}
	m.tickets = append(m.tickets, ticket)
	return ticket, nil
}

func (m *memoryRepository) ListTickets(_ context.Context, ownerID string) ([]service.Ticket, error) {
	var result []service.Ticket
	for index := len(m.tickets) - 1; index >= 0; index-- {
		if ticket := m.tickets[index]; ticket.OwnerID == ownerID && !m.deletedTickets[ticket.ID] {
			result = append(result, ticket)
		}
	}
	return result, nil
}

func (m *memoryRepository) TicketByOwner(_ context.Context, ownerID string, id int64) (service.Ticket, error) {
	for _, ticket := range m.tickets {
		if ticket.OwnerID == ownerID && ticket.ID == id && !m.deletedTickets[id] {
			return ticket, nil
		}
	}
	return service.Ticket{}, service.ErrNotFound
}

func (m *memoryRepository) DeleteTicket(_ context.Context, ownerID string, id int64) error {
	for _, ticket := range m.tickets {
		if ticket.OwnerID == ownerID && ticket.ID == id {
			m.deletedTickets[id] = true
			return nil
		}
	}
	return service.ErrNotFound
}
