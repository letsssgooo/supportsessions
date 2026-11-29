package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/letsssgooo/supportsessions/internal/repository/postgres"
	"github.com/letsssgooo/supportsessions/internal/service"
	"github.com/letsssgooo/supportsessions/migrations"
)

func TestSupportSessionCancellationPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	pool := testPool(t, ctx)
	if err := migrations.Apply(ctx, pool, true); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, name, role, department)
VALUES ('eng_2', 'Мария', 'engineer', 'ИТ-поддержка')`); err != nil {
		t.Fatal(err)
	}
	repo := postgres.New(pool)
	start := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)
	ticket, err := repo.CreateTicket(ctx, service.NewTicket{
		OwnerID: "user_1", Subject: "Не печатает принтер",
		Description:   "После отправки документа печать не начинается.",
		ProposedStart: start, ProposedEnd: end, CreatedAt: start.Add(-time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	confirmedAt := start.Add(-time.Minute)
	support := service.NewSupport(repo, func() time.Time { return confirmedAt })
	engineer := claimTicket(t, ctx, support, ticket)
	queue, assigned, err := repo.EngineerTickets(ctx, engineer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(queue, func(item service.Ticket) bool { return item.ID == ticket.ID }) ||
		!slices.ContainsFunc(assigned, func(item service.Ticket) bool { return item.ID == ticket.ID }) {
		t.Fatalf("ticket %s did not move to %s's assigned list", ticket.Number(), engineer.ID)
	}

	confirmed, err := support.Confirm(ctx, engineer, ticket.Number())
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.ID < 1 || confirmed.TicketID != ticket.ID || !confirmed.Start.Equal(start) || !confirmed.End.Equal(end) ||
		!confirmed.ConfirmedAt.Equal(confirmedAt) || confirmed.ConfirmedByEngineerID != engineer.ID ||
		confirmed.CancelledAt != nil || confirmed.CancelledByEngineerID != nil {
		t.Fatalf("unexpected original confirmation: %+v", confirmed)
	}
	owner := service.User{ID: "user_1", Role: service.RoleEmployee}
	assignedTicket, err := repo.TicketByOwner(ctx, owner.ID, ticket.ID)
	if err != nil {
		t.Fatal(err)
	}
	during := service.NewSupport(repo, func() time.Time { return start.Add(10 * time.Minute) })
	openCard, err := during.EmployeeDetail(ctx, owner, assignedTicket)
	if err != nil || openCard.Result == nil || openCard.Result.Status != service.SessionConfirmed {
		t.Fatalf("employee check during confirmed interval: got %+v, %v", openCard, err)
	}
	_, err = pool.Exec(ctx, `UPDATE support_sessions SET cancelled_at = $2 WHERE ticket_id = $1`, ticket.ID, start)
	var pgError *pgconn.PgError
	if !errors.As(err, &pgError) || pgError.ConstraintName != "support_sessions_cancellation_complete" {
		t.Fatalf("partial cancellation should violate the database constraint: %v", err)
	}

	const parallelCount = 6
	type cancelResult struct {
		session service.SupportSession
		err     error
	}
	results := make(chan cancelResult, parallelCount)
	ready := make(chan struct{})
	for i := range parallelCount {
		go func() {
			<-ready
			at := start.Add(time.Duration(i+1) * time.Minute)
			support := service.NewSupport(repo, func() time.Time { return at })
			session, err := support.Cancel(ctx, engineer, ticket.Number(), confirmed.ID)
			results <- cancelResult{session, err}
		}()
	}
	close(ready)
	var firstCancellation time.Time
	for range parallelCount {
		result := <-results
		if result.err != nil {
			t.Errorf("cancel concurrently: %v", result.err)
			continue
		}
		if result.session.CancelledAt == nil || result.session.CancelledByEngineerID == nil ||
			*result.session.CancelledByEngineerID != engineer.ID {
			t.Errorf("wrong cancellation: %+v", result.session)
			continue
		}
		if firstCancellation.IsZero() {
			firstCancellation = *result.session.CancelledAt
		}
		if !result.session.CancelledAt.Equal(firstCancellation) {
			t.Errorf("cancellation timestamp changed: got %v, want %v", result.session.CancelledAt, firstCancellation)
		}
	}
	if t.Failed() {
		return
	}
	if distance := firstCancellation.Sub(start); distance < time.Minute || distance > parallelCount*time.Minute || distance%time.Minute != 0 {
		t.Fatalf("expected one of the supplied timestamps, got %v", firstCancellation)
	}

	lateSupport := service.NewSupport(repo, func() time.Time { return end.Add(time.Minute) })
	repeated, err := lateSupport.Cancel(ctx, engineer, ticket.Number(), confirmed.ID)
	if err != nil || repeated.CancelledAt == nil || !repeated.CancelledAt.Equal(firstCancellation) {
		t.Fatalf("retry after deadline: got %+v, %v, want %v", repeated, err, firstCancellation)
	}
	if _, err := support.Confirm(ctx, engineer, ticket.Number()); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("confirm before reassigning the ticket: got %v, want %v", err, service.ErrForbidden)
	}
	saved, err := repo.SupportSession(ctx, ticket.ID)
	if err != nil || saved == nil {
		t.Fatalf("read canceled session: got %+v, %v", saved, err)
	}
	if saved.ID != confirmed.ID || saved.TicketID != ticket.ID || !saved.Start.Equal(confirmed.Start) ||
		!saved.End.Equal(confirmed.End) || !saved.ConfirmedAt.Equal(confirmed.ConfirmedAt) ||
		saved.ConfirmedByEngineerID != confirmed.ConfirmedByEngineerID || saved.CancelledAt == nil ||
		!saved.CancelledAt.Equal(firstCancellation) || saved.CancelledByEngineerID == nil || *saved.CancelledByEngineerID != engineer.ID {
		t.Fatalf("persisted session changed unexpectedly: %+v", saved)
	}
	updated, err := repo.TicketByOwner(ctx, "user_1", ticket.ID)
	if err != nil || updated.Status != service.TicketNew || updated.AssignedEngineerID != nil {
		t.Fatalf("cancel must return the ticket to the queue without an assignee: got %+v, %v", updated, err)
	}
	queue, assigned, err = repo.EngineerTickets(ctx, engineer.ID)
	if err != nil || !slices.ContainsFunc(queue, func(item service.Ticket) bool { return item.ID == ticket.ID }) ||
		slices.ContainsFunc(assigned, func(item service.Ticket) bool { return item.ID == ticket.ID }) {
		t.Fatalf("ticket %s was not moved back into the queue: %+v, %+v, %v", ticket.Number(), queue, assigned, err)
	}
	for _, clock := range []*service.Support{during, lateSupport} {
		card, err := clock.EmployeeDetail(ctx, owner, updated)
		if err != nil || card.Result == nil || card.Result.Status != service.SessionCancelled {
			t.Fatalf("cancellation must take priority during and after the interval: got %+v, %v", card, err)
		}
	}

	nextEngineer := service.User{ID: "eng_1", Role: service.RoleEngineer}
	if nextEngineer.ID == engineer.ID {
		nextEngineer.ID = "eng_2"
	}
	if err := during.Take(ctx, nextEngineer, ticket.Number()); err != nil {
		t.Fatalf("take requeued ticket: %v", err)
	}
	nextConfirmation, err := during.Confirm(ctx, nextEngineer, ticket.Number())
	if err != nil || nextConfirmation.ID == confirmed.ID || nextConfirmation.ConfirmedByEngineerID != nextEngineer.ID ||
		nextConfirmation.CancelledAt != nil {
		t.Fatalf("confirm new session after reassignment: got %+v, %v", nextConfirmation, err)
	}
	if _, err := lateSupport.Cancel(ctx, engineer, ticket.Number(), confirmed.ID); err != nil {
		t.Fatalf("retry old cancellation after reassignment: %v", err)
	}
	updated, err = repo.TicketByOwner(ctx, owner.ID, ticket.ID)
	if err != nil || updated.Status != service.TicketInProgress || updated.AssignedEngineerID == nil ||
		*updated.AssignedEngineerID != nextEngineer.ID {
		t.Fatalf("an old cancellation changed the new assignment: got %+v, %v", updated, err)
	}
	card, err := during.EmployeeDetail(ctx, owner, updated)
	if err != nil || card.Result == nil || card.Result.Status != service.SessionConfirmed ||
		card.Session == nil || card.Session.ID != nextConfirmation.ID {
		t.Fatalf("employee check after another confirmation: got %+v, %v", card, err)
	}
	var total, active int
	if err := pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE cancelled_at IS NULL)
FROM support_sessions WHERE ticket_id = $1`, ticket.ID).Scan(&total, &active); err != nil || total != 2 || active != 1 {
		t.Fatalf("expected one cancelled and one active session, got %d total and %d active, %v", total, active, err)
	}
}

func claimTicket(t *testing.T, ctx context.Context, support *service.Support, ticket service.Ticket) service.User {
	t.Helper()
	type claimResult struct {
		engineer service.User
		err      error
	}
	results := make(chan claimResult, 2)
	ready := make(chan struct{})
	for _, id := range []string{"eng_1", "eng_2"} {
		go func() {
			<-ready
			engineer := service.User{ID: id, Role: service.RoleEngineer}
			results <- claimResult{engineer, support.Take(ctx, engineer, ticket.Number())}
		}()
	}
	close(ready)
	first, second := <-results, <-results
	if first.err != nil {
		first, second = second, first
	}
	if first.err != nil || !errors.Is(second.err, service.ErrTicketUnavailable) {
		t.Fatalf("parallel claims: got %v and %v, want one success and one conflict", first.err, second.err)
	}
	return first.engineer
}
