package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/letsssgooo/supportsessions/internal/service"
)

func (r *Repository) EngineerTickets(ctx context.Context, engineerID string) ([]service.Ticket, []service.Ticket, error) {
	const query = `SELECT ` + ticketColumns + `
FROM tickets AS t` + ticketUserJoins + `
WHERE t.deleted_at IS NULL
  AND ((t.status = 'NEW' AND t.assigned_engineer_id IS NULL) OR t.assigned_engineer_id = $1)
ORDER BY t.created_at DESC, t.id DESC`
	rows, err := r.pool.Query(ctx, query, engineerID)
	if err != nil {
		return nil, nil, fmt.Errorf("list engineer tickets: %w", err)
	}
	defer rows.Close()

	queue := make([]service.Ticket, 0)
	assigned := make([]service.Ticket, 0)
	for rows.Next() {
		ticket, err := scanTicket(rows)
		if err != nil {
			return nil, nil, fmt.Errorf("read engineer ticket in list: %w", err)
		}
		if ticket.AssignedEngineerID == nil {
			queue = append(queue, ticket)
		} else {
			assigned = append(assigned, ticket)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate engineer tickets: %w", err)
	}
	return queue, assigned, nil
}

func (r *Repository) TakeTicket(ctx context.Context, ticketID int64, engineerID string) error {
	const query = `WITH taken AS (
    UPDATE tickets
    SET status = 'IN_PROGRESS', assigned_engineer_id = $2
    WHERE id = $1 AND status = 'NEW' AND assigned_engineer_id IS NULL AND deleted_at IS NULL
    RETURNING id
)
SELECT EXISTS(SELECT 1 FROM taken), EXISTS(SELECT 1 FROM tickets WHERE id = $1 AND deleted_at IS NULL)`
	var taken, exists bool
	if err := r.pool.QueryRow(ctx, query, ticketID, engineerID).Scan(&taken, &exists); err != nil {
		return fmt.Errorf("take ticket: %w", err)
	}
	if taken {
		return nil
	}
	if !exists {
		return service.ErrNotFound
	}
	return service.ErrTicketUnavailable
}

func (r *Repository) TicketByEngineer(ctx context.Context, engineerID string, ticketID int64) (service.Ticket, error) {
	const query = `SELECT ` + ticketColumns + `
FROM tickets AS t` + ticketUserJoins + `
WHERE t.assigned_engineer_id = $1 AND t.id = $2 AND t.deleted_at IS NULL`
	ticket, err := scanTicket(r.pool.QueryRow(ctx, query, engineerID, ticketID))
	if errors.Is(err, pgx.ErrNoRows) {
		return service.Ticket{}, service.ErrNotFound
	}
	if err != nil {
		return service.Ticket{}, fmt.Errorf("read assigned ticket: %w", err)
	}
	return ticket, nil
}

const sessionColumns = `id, ticket_id, starts_at, ends_at, confirmed_at, confirmed_by_engineer_id,
       cancelled_at, cancelled_by_engineer_id`

const sessionByTicket = `SELECT ` + sessionColumns + ` FROM support_sessions WHERE ticket_id = $1`
const latestSessionByTicket = sessionByTicket + ` ORDER BY id DESC LIMIT 1`

func (r *Repository) SupportSession(ctx context.Context, ticketID int64) (*service.SupportSession, error) {
	return scanSupportSession(r.pool.QueryRow(ctx, latestSessionByTicket, ticketID))
}

func (r *Repository) WithLockedSession(ctx context.Context, ticketID, sessionID int64, update func(service.Ticket, *service.SupportSession, service.SessionWriter) (service.SupportSession, error)) (service.SupportSession, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return service.SupportSession{}, fmt.Errorf("begin session transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	const lockTicket = `SELECT ` + ticketColumns + `
FROM tickets AS t` + ticketUserJoins + `
WHERE t.id = $1 AND t.deleted_at IS NULL FOR UPDATE OF t`
	ticket, err := scanTicket(tx.QueryRow(ctx, lockTicket, ticketID))
	if errors.Is(err, pgx.ErrNoRows) {
		return service.SupportSession{}, service.ErrNotFound
	}
	if err != nil {
		return service.SupportSession{}, fmt.Errorf("lock ticket: %w", err)
	}

	// The ticket lock serializes writers even before the confirmed session exists.
	var row pgx.Row
	if sessionID == 0 {
		row = tx.QueryRow(ctx, latestSessionByTicket+` FOR UPDATE`, ticketID)
	} else {
		row = tx.QueryRow(ctx, sessionByTicket+` AND id = $2 FOR UPDATE`, ticketID, sessionID)
	}
	session, err := scanSupportSession(row)
	if err != nil {
		return service.SupportSession{}, err
	}
	result, err := update(ticket, session, sessionWriter{ctx: ctx, tx: tx, ticketID: ticketID})
	if err != nil {
		return service.SupportSession{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return service.SupportSession{}, fmt.Errorf("commit session transaction: %w", err)
	}
	return result, nil
}

type sessionWriter struct {
	ctx      context.Context
	tx       pgx.Tx
	ticketID int64
}

func (w sessionWriter) Confirm(session service.SupportSession) (service.SupportSession, error) {
	const query = `INSERT INTO support_sessions
    (ticket_id, starts_at, ends_at, confirmed_at, confirmed_by_engineer_id)
VALUES ($1, $2, $3, $4, $5)
RETURNING ` + sessionColumns
	return scanSession(w.tx.QueryRow(w.ctx, query, w.ticketID, session.Start, session.End,
		session.ConfirmedAt, session.ConfirmedByEngineerID))
}

func (w sessionWriter) Cancel(id int64, at time.Time, engineerID string) (service.SupportSession, error) {
	const query = `UPDATE support_sessions
SET cancelled_at = $3, cancelled_by_engineer_id = $4
WHERE ticket_id = $1 AND id = $2 AND cancelled_at IS NULL
RETURNING ` + sessionColumns
	session, err := scanSession(w.tx.QueryRow(w.ctx, query, w.ticketID, id, at, engineerID))
	if err != nil {
		return service.SupportSession{}, err
	}

	const requeue = `UPDATE tickets
SET status = 'NEW', assigned_engineer_id = NULL
WHERE id = $1 AND assigned_engineer_id = $2 AND status <> 'CLOSED' AND deleted_at IS NULL`
	result, err := w.tx.Exec(w.ctx, requeue, w.ticketID, engineerID)
	if err != nil {
		return service.SupportSession{}, fmt.Errorf("requeue cancelled ticket: %w", err)
	}
	if result.RowsAffected() != 1 {
		return service.SupportSession{}, service.ErrForbidden
	}
	return session, nil
}

func (w sessionWriter) Complete(engineerID string) error {
	const query = `UPDATE tickets
SET status = 'CLOSED'
WHERE id = $1 AND assigned_engineer_id = $2 AND status = 'IN_PROGRESS' AND deleted_at IS NULL`
	result, err := w.tx.Exec(w.ctx, query, w.ticketID, engineerID)
	if err != nil {
		return fmt.Errorf("close completed ticket: %w", err)
	}
	if result.RowsAffected() != 1 {
		return service.ErrForbidden
	}
	return nil
}

func scanSupportSession(row pgx.Row) (*service.SupportSession, error) {
	session, err := scanSession(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func scanSession(row pgx.Row) (service.SupportSession, error) {
	var session service.SupportSession
	if err := row.Scan(&session.ID, &session.TicketID, &session.Start, &session.End,
		&session.ConfirmedAt, &session.ConfirmedByEngineerID, &session.CancelledAt,
		&session.CancelledByEngineerID); err != nil {
		return service.SupportSession{}, fmt.Errorf("read support session: %w", err)
	}
	session.Start = session.Start.UTC()
	session.End = session.End.UTC()
	session.ConfirmedAt = session.ConfirmedAt.UTC()
	if session.CancelledAt != nil {
		at := session.CancelledAt.UTC()
		session.CancelledAt = &at
	}
	return session, nil
}
