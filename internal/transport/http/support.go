package httptransport

import (
	"net/http"
	"strconv"

	"github.com/letsssgooo/supportsessions/internal/service"
)

func (h handler) engineerTickets(w http.ResponseWriter, r *http.Request, user service.User) {
	queue, assigned, err := h.support.EngineerTickets(r.Context(), user)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, engineerTicketsResponse{
		Queue: summaryListDTO(queue), Assigned: summaryListDTO(assigned),
	})
}

func (h handler) engineerTicket(w http.ResponseWriter, r *http.Request, user service.User) {
	ticket, err := h.support.EngineerDetail(r.Context(), user, r.PathValue("ticketNumber"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, detailDTO(ticket))
}

func (h handler) takeTicket(w http.ResponseWriter, r *http.Request, user service.User) {
	if err := h.support.Take(r.Context(), user, r.PathValue("ticketNumber")); err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) confirmSession(w http.ResponseWriter, r *http.Request, user service.User) {
	session, err := h.support.Confirm(r.Context(), user, r.PathValue("ticketNumber"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sessionDTO(session))
}

func (h handler) checkSession(w http.ResponseWriter, r *http.Request, user service.User) {
	if ticket, ok := h.employeeTicket(w, r, user); ok {
		card := detailDTO(ticket)
		writeJSON(w, http.StatusOK, sessionCheckResponse{
			sessionResultResponse: *card.SessionResult,
			TicketStatus:          card.Status,
			AssignedEngineerName:  card.AssignedEngineerName,
			Session:               card.Session,
		})
	}
}

func (h handler) cancelSession(w http.ResponseWriter, r *http.Request, user service.User) {
	id, err := parseSessionID(r.PathValue("sessionId"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	session, err := h.support.Cancel(r.Context(), user, r.PathValue("ticketNumber"), id)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, cancelSessionResponse{
		Status: service.SessionCancelled, CancelledAt: session.CancelledAt, CancelledByEngineerID: session.CancelledByEngineerID,
	})
}

func (h handler) completeSession(w http.ResponseWriter, r *http.Request, user service.User) {
	id, err := parseSessionID(r.PathValue("sessionId"))
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if err := h.support.Complete(r.Context(), user, r.PathValue("ticketNumber"), id); err != nil {
		writeServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseSessionID(value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id < 1 || strconv.FormatInt(id, 10) != value {
		return 0, service.ErrForbidden
	}
	return id, nil
}
