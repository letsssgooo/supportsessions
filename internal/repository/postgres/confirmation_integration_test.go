package postgres_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/letsssgooo/supportsessions/internal/repository/postgres"
	"github.com/letsssgooo/supportsessions/internal/service"
	"github.com/letsssgooo/supportsessions/migrations"
)

func TestSupportSessionConfirmationPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	pool := testPool(t, ctx)
	if err := migrations.Apply(ctx, pool, true); err != nil {
		t.Fatal(err)
	}
	repo := postgres.New(pool)
	start := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)
	author := service.User{ID: "eng_1", Role: service.RoleEngineer}
	ticket, err := repo.CreateTicket(ctx, service.NewTicket{
		OwnerID: "user_1", Subject: "Не печатает принтер",
		Description:   "После отправки документа печать не начинается.",
		ProposedStart: start, ProposedEnd: end, CreatedAt: start.Add(-time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	assignment := service.NewSupport(repo, func() time.Time { return start.Add(-time.Minute) })
	if err := assignment.Take(ctx, author, ticket.Number()); err != nil {
		t.Fatal(err)
	}
	assigned, err := repo.TicketByEngineer(ctx, author.ID, ticket.ID)
	if err != nil {
		t.Fatal(err)
	}
	if session, err := repo.SupportSession(ctx, ticket.ID); err != nil || session != nil {
		t.Fatalf("unconfirmed ticket has a session: got %+v, %v", session, err)
	}

	const parallelCount = 6
	type result struct {
		session service.SupportSession
		err     error
	}
	results := make(chan result, parallelCount)
	ready := make(chan struct{})
	for i := range parallelCount {
		confirmedAt := start.Add(time.Duration(i+1) * time.Minute)
		go func() {
			<-ready
			support := service.NewSupport(repo, func() time.Time { return confirmedAt })
			session, err := support.Confirm(ctx, author, ticket.Number())
			results <- result{session, err}
		}()
	}
	close(ready)
	var original service.SupportSession
	for range parallelCount {
		res := <-results
		if res.err != nil {
			t.Errorf("confirm concurrently: %v", res.err)
			continue
		}
		if original.ID == 0 {
			original = res.session
		}
		if res.session != original {
			t.Errorf("concurrent confirmation changed the result: got %+v, want %+v", res.session, original)
		}
	}
	if t.Failed() {
		return
	}
	offset := original.ConfirmedAt.Sub(start)
	if original.ID != ticket.ID || original.TicketID != ticket.ID ||
		!original.Start.Equal(start) || !original.End.Equal(end) ||
		original.ConfirmedByEngineerID != author.ID || original.CancelledAt != nil || original.CancelledByEngineerID != nil ||
		offset < time.Minute || offset > parallelCount*time.Minute || offset%time.Minute != 0 {
		t.Fatalf("confirmation did not preserve the agreed bounds, assignee, and a server timestamp: %+v", original)
	}

	late := service.NewSupport(repo, func() time.Time { return end.Add(time.Minute) })
	retry, err := late.Confirm(ctx, author, ticket.Number())
	if err != nil || retry != original {
		t.Fatalf("retry after the agreed window: got %+v, %v, want %+v", retry, err, original)
	}
	saved, err := repo.SupportSession(ctx, ticket.ID)
	if err != nil || saved == nil || *saved != original {
		t.Fatalf("persisted confirmation: got %+v, %v, want %+v", saved, err, original)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM support_sessions WHERE ticket_id = $1`, ticket.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected exactly one confirmed session for ticket %s, got %d", ticket.Number(), count)
	}
	updated, err := repo.TicketByEngineer(ctx, author.ID, ticket.ID)
	if err != nil || !reflect.DeepEqual(updated, assigned) {
		t.Fatalf("confirmation changed the ticket: got %+v, %v, want %+v", updated, err, assigned)
	}
}
