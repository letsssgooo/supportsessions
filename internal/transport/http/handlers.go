package httptransport

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/letsssgooo/supportsessions/internal/service"
)

const sessionCookie = "supportsession"

type handler struct {
	tickets       *service.Tickets
	sessions      *service.Sessions
	support       *service.Support
	secureCookies bool
}

func New(tickets *service.Tickets, sessions *service.Sessions, support *service.Support, demoMode, secureCookies bool) http.Handler {
	h := handler{tickets: tickets, sessions: sessions, support: support, secureCookies: secureCookies}
	mux := http.NewServeMux()
	if demoMode {
		mux.HandleFunc("POST /api/demo/session", h.login)
	}
	me := h.withUser(h.me)
	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Demo-Mode", strconv.FormatBool(demoMode))
		me(w, r)
	})
	mux.HandleFunc("POST /api/tickets", h.withUser(h.createTicket))
	mux.HandleFunc("GET /api/tickets", h.withUser(h.listTickets))
	mux.HandleFunc("GET /api/tickets/{ticketNumber}", h.withUser(h.ticketDetails))
	mux.HandleFunc("DELETE /api/tickets/{ticketNumber}", h.withUser(h.deleteTicket))
	mux.HandleFunc("GET /api/engineer/tickets", h.withUser(h.engineerTickets))
	mux.HandleFunc("GET /api/engineer/tickets/{ticketNumber}", h.withUser(h.engineerTicket))
	mux.HandleFunc("POST /api/engineer/tickets/{ticketNumber}/take", h.withUser(h.takeTicket))
	mux.HandleFunc("POST /api/tickets/{ticketNumber}/session/confirm", h.withUser(h.confirmSession))
	mux.HandleFunc("GET /api/tickets/{ticketNumber}/session/check", h.withUser(h.checkSession))
	mux.HandleFunc("POST /api/tickets/{ticketNumber}/sessions/{sessionId}/cancel", h.withUser(h.cancelSession))
	mux.HandleFunc("POST /api/tickets/{ticketNumber}/sessions/{sessionId}/complete", h.withUser(h.completeSession))

	originProtection := http.NewCrossOriginProtection()
	originProtection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "Запрос должен быть отправлен из портала")
	}))
	router := originProtection.Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		router.ServeHTTP(w, r)
	})
}

func (h handler) withUser(next func(http.ResponseWriter, *http.Request, service.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := h.sessions.Resolve(r.Context(), sessionToken(r))
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		next(w, r, user)
	}
}

func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (h handler) login(w http.ResponseWriter, r *http.Request) {
	var input *loginRequest
	if !decodeRequest(w, r, &input) {
		return
	}
	if input == nil || input.ProfileID == "" {
		writeError(w, http.StatusBadRequest, "Выберите учебный профиль")
		return
	}
	user, token, err := h.sessions.Login(r.Context(), input.ProfileID, sessionToken(r))
	if errors.Is(err, service.ErrNotFound) {
		writeError(w, http.StatusBadRequest, "Учебный профиль не найден")
		return
	}
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", HttpOnly: true,
		Secure: h.secureCookies || r.TLS != nil, SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, userDTO(user))
}

func (h handler) me(w http.ResponseWriter, _ *http.Request, user service.User) {
	writeJSON(w, http.StatusOK, userDTO(user))
}

func (h handler) createTicket(w http.ResponseWriter, r *http.Request, user service.User) {
	if user.Role != service.RoleEmployee {
		writeServiceError(w, r, service.ErrForbidden)
		return
	}
	var input *ticketRequest
	if !decodeRequest(w, r, &input) {
		return
	}
	if input == nil {
		writeError(w, http.StatusBadRequest, "Ожидается объект JSON")
		return
	}
	ticket, err := h.tickets.Create(r.Context(), user, service.CreateTicketInput{
		Subject: input.Subject, Description: input.Description,
		ProposedStart: input.ProposedStart, ProposedEnd: input.ProposedEnd,
	})
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/tickets/"+ticket.Number())
	writeJSON(w, http.StatusCreated, detailDTO(ticket))
}

func (h handler) listTickets(w http.ResponseWriter, r *http.Request, user service.User) {
	tickets, err := h.tickets.List(r.Context(), user)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, summaryListDTO(tickets))
}

func (h handler) ticketDetails(w http.ResponseWriter, r *http.Request, user service.User) {
	if ticket, ok := h.employeeTicket(w, r, user); ok {
		writeJSON(w, http.StatusOK, detailDTO(ticket))
	}
}

func (h handler) deleteTicket(w http.ResponseWriter, r *http.Request, user service.User) {
	if err := h.tickets.Delete(r.Context(), user, r.PathValue("ticketNumber")); err != nil {
		if errors.Is(err, service.ErrForbidden) || errors.Is(err, service.ErrNotFound) {
			writeError(w, http.StatusForbidden, "Заявка недоступна")
			return
		}
		writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) employeeTicket(w http.ResponseWriter, r *http.Request, user service.User) (service.SupportTicket, bool) {
	ticket, err := h.tickets.Detail(r.Context(), user, r.PathValue("ticketNumber"))
	var detail service.SupportTicket
	if err == nil {
		detail, err = h.support.EmployeeDetail(r.Context(), user, ticket)
	}
	if errors.Is(err, service.ErrForbidden) || errors.Is(err, service.ErrNotFound) {
		writeError(w, http.StatusForbidden, "Заявка недоступна")
		return service.SupportTicket{}, false
	}
	if err != nil {
		writeServiceError(w, r, err)
		return service.SupportTicket{}, false
	}
	return detail, true
}
