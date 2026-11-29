package httptransport

import (
	"strconv"
	"time"

	"github.com/letsssgooo/supportsessions/internal/service"
)

type loginRequest struct {
	ProfileID string `json:"profileId"`
}

type userResponse struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Role       service.Role `json:"role"`
	Department string       `json:"department"`
}

func userDTO(user service.User) userResponse {
	return userResponse{ID: user.ID, Name: user.Name, Role: user.Role, Department: user.Department}
}

type ticketRequest struct {
	Subject       string `json:"subject"`
	Description   string `json:"description"`
	ProposedStart string `json:"proposedStart"`
	ProposedEnd   string `json:"proposedEnd"`
}

type ticketSummary struct {
	TicketNumber         string               `json:"ticketNumber"`
	Subject              string               `json:"subject"`
	ProposedStart        time.Time            `json:"proposedStart"`
	ProposedEnd          time.Time            `json:"proposedEnd"`
	Status               service.TicketStatus `json:"status"`
	AssignedEngineerName *string              `json:"assignedEngineerName"`
	CreatedAt            time.Time            `json:"createdAt"`
}

func summaryDTO(ticket service.Ticket) ticketSummary {
	return ticketSummary{
		TicketNumber:         ticket.Number(),
		Subject:              ticket.Subject,
		ProposedStart:        ticket.ProposedStart.UTC(),
		ProposedEnd:          ticket.ProposedEnd.UTC(),
		Status:               ticket.Status,
		AssignedEngineerName: ticket.AssignedEngineerName,
		CreatedAt:            ticket.CreatedAt.UTC(),
	}
}

type ticketDetail struct {
	ticketSummary
	Description       string                 `json:"description"`
	OwnerName         string                 `json:"ownerName"`
	Session           *supportSession        `json:"session"`
	SessionResult     *sessionResultResponse `json:"sessionResult"`
	CanConfirm        bool                   `json:"canConfirm"`
	CanCancel         bool                   `json:"canCancel"`
	CanComplete       bool                   `json:"canComplete"`
	ActionExpiresInMs int64                  `json:"actionExpiresInMs,omitempty"`
}

func detailDTO(ticket service.SupportTicket) ticketDetail {
	detail := ticketDetail{
		ticketSummary: summaryDTO(ticket.Ticket), Description: ticket.Description, OwnerName: ticket.OwnerName,
		CanConfirm: ticket.CanConfirm, CanCancel: ticket.CanCancel, CanComplete: ticket.CanComplete,
		ActionExpiresInMs: ceilMilliseconds(ticket.ActionExpiresIn),
	}
	if ticket.Session != nil {
		session := sessionDTO(*ticket.Session)
		detail.Session = &session
	}
	if ticket.Result != nil {
		result := resultDTO(*ticket.Result)
		detail.SessionResult = &result
	}
	return detail
}

func summaryListDTO(tickets []service.Ticket) []ticketSummary {
	result := make([]ticketSummary, 0, len(tickets))
	for _, ticket := range tickets {
		result = append(result, summaryDTO(ticket))
	}
	return result
}

type engineerTicketsResponse struct {
	Queue    []ticketSummary `json:"queue"`
	Assigned []ticketSummary `json:"assigned"`
}

type supportSession struct {
	ID                    string     `json:"id"`
	StartsAt              time.Time  `json:"startsAt"`
	EndsAt                time.Time  `json:"endsAt"`
	ConfirmedAt           time.Time  `json:"confirmedAt"`
	ConfirmedByEngineerID string     `json:"confirmedByEngineerId"`
	CancelledAt           *time.Time `json:"cancelledAt"`
	CancelledByEngineerID *string    `json:"cancelledByEngineerId"`
}

func sessionDTO(session service.SupportSession) supportSession {
	return supportSession{
		ID:                    strconv.FormatInt(session.ID, 10),
		StartsAt:              session.Start.UTC(),
		EndsAt:                session.End.UTC(),
		ConfirmedAt:           session.ConfirmedAt.UTC(),
		ConfirmedByEngineerID: session.ConfirmedByEngineerID,
		CancelledAt:           session.CancelledAt,
		CancelledByEngineerID: session.CancelledByEngineerID,
	}
}

type sessionResultResponse struct {
	Status      service.SessionStatus `json:"status"`
	Message     string                `json:"message"`
	ExpiresInMs int64                 `json:"expiresInMs,omitempty"`
}

type sessionCheckResponse struct {
	sessionResultResponse
	TicketStatus         service.TicketStatus `json:"ticketStatus"`
	AssignedEngineerName *string              `json:"assignedEngineerName"`
	Session              *supportSession      `json:"session"`
}

func resultDTO(result service.SessionResult) sessionResultResponse {
	return sessionResultResponse{Status: result.Status, Message: result.Message, ExpiresInMs: ceilMilliseconds(result.ExpiresIn)}
}

func ceilMilliseconds(duration time.Duration) int64 {
	milliseconds := duration.Milliseconds()
	if duration%time.Millisecond > 0 {
		milliseconds++
	}
	return milliseconds
}

type cancelSessionResponse struct {
	Status                service.SessionStatus `json:"status"`
	CancelledAt           *time.Time            `json:"cancelledAt"`
	CancelledByEngineerID *string               `json:"cancelledByEngineerId"`
}
