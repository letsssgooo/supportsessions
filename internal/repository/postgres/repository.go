package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/letsssgooo/supportsessions/internal/service"
)

type Repository struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

func (r *Repository) UserByID(ctx context.Context, id string) (service.User, error) {
	const query = `SELECT id, name, role, department FROM users WHERE id = $1`
	var user service.User
	var role string
	err := r.pool.QueryRow(ctx, query, id).Scan(&user.ID, &user.Name, &role, &user.Department)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.User{}, service.ErrNotFound
	}
	if err != nil {
		return service.User{}, fmt.Errorf("read user: %w", err)
	}
	user.Role = service.Role(role)
	return user, nil
}

const ticketColumns = `t.id, t.owner_id, owner.name, t.subject, t.description,
       t.proposed_start, t.proposed_end, t.status, t.assigned_engineer_id,
       engineer.name, t.created_at`

const ticketUserJoins = `
JOIN users AS owner ON owner.id = t.owner_id
LEFT JOIN users AS engineer ON engineer.id = t.assigned_engineer_id`

func (r *Repository) CreateTicket(ctx context.Context, input service.NewTicket) (service.Ticket, error) {
	const query = `WITH inserted AS (
    INSERT INTO tickets (owner_id, subject, description, proposed_start, proposed_end, created_at)
    VALUES ($1, $2, $3, $4, $5, $6)
    RETURNING *
)
SELECT ` + ticketColumns + `
FROM inserted AS t` + ticketUserJoins
	row := r.pool.QueryRow(ctx, query, input.OwnerID, input.Subject, input.Description,
		input.ProposedStart, input.ProposedEnd, input.CreatedAt)
	ticket, err := scanTicket(row)
	if err != nil {
		return service.Ticket{}, fmt.Errorf("create ticket: %w", err)
	}
	return ticket, nil
}

func (r *Repository) ListTickets(ctx context.Context, ownerID string) ([]service.Ticket, error) {
	const query = `SELECT ` + ticketColumns + `
FROM tickets AS t` + ticketUserJoins + `
WHERE t.owner_id = $1 AND t.deleted_at IS NULL
ORDER BY t.created_at DESC, t.id DESC`
	rows, err := r.pool.Query(ctx, query, ownerID)
	if err != nil {
		return nil, fmt.Errorf("list tickets: %w", err)
	}
	defer rows.Close()

	tickets := make([]service.Ticket, 0)
	for rows.Next() {
		ticket, err := scanTicket(rows)
		if err != nil {
			return nil, fmt.Errorf("read ticket in list: %w", err)
		}
		tickets = append(tickets, ticket)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tickets: %w", err)
	}
	return tickets, nil
}

func (r *Repository) TicketByOwner(ctx context.Context, ownerID string, id int64) (service.Ticket, error) {
	const query = `SELECT ` + ticketColumns + `
FROM tickets AS t` + ticketUserJoins + `
WHERE t.owner_id = $1 AND t.id = $2 AND t.deleted_at IS NULL`
	ticket, err := scanTicket(r.pool.QueryRow(ctx, query, ownerID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return service.Ticket{}, service.ErrNotFound
	}
	if err != nil {
		return service.Ticket{}, fmt.Errorf("read owned ticket: %w", err)
	}
	return ticket, nil
}

func (r *Repository) DeleteTicket(ctx context.Context, ownerID string, id int64) error {
	const query = `UPDATE tickets
SET deleted_at = COALESCE(deleted_at, statement_timestamp())
WHERE owner_id = $1 AND id = $2`
	result, err := r.pool.Exec(ctx, query, ownerID, id)
	if err != nil {
		return fmt.Errorf("delete owned ticket: %w", err)
	}
	if result.RowsAffected() == 0 {
		return service.ErrNotFound
	}
	return nil
}

func scanTicket(row pgx.Row) (service.Ticket, error) {
	var ticket service.Ticket
	var status string
	err := row.Scan(&ticket.ID, &ticket.OwnerID, &ticket.OwnerName, &ticket.Subject,
		&ticket.Description, &ticket.ProposedStart, &ticket.ProposedEnd, &status,
		&ticket.AssignedEngineerID, &ticket.AssignedEngineerName, &ticket.CreatedAt)
	if err != nil {
		return service.Ticket{}, err
	}
	ticket.Status = service.TicketStatus(status)
	ticket.ProposedStart = ticket.ProposedStart.UTC()
	ticket.ProposedEnd = ticket.ProposedEnd.UTC()
	ticket.CreatedAt = ticket.CreatedAt.UTC()
	return ticket, nil
}
