package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/letsssgooo/supportsessions/internal/repository/postgres"
	"github.com/letsssgooo/supportsessions/internal/service"
	"github.com/letsssgooo/supportsessions/migrations"
)

func TestSupportSessionCompletionPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	pool := testPool(t, ctx)
	if err := migrations.Apply(ctx, pool, true); err != nil {
		t.Fatal(err)
	}
	repo := postgres.New(pool)
	start := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)
	engineer := service.User{ID: "eng_1", Role: service.RoleEngineer}
	owner := service.User{ID: "user_1", Role: service.RoleEmployee}
	during := service.NewSupport(repo, func() time.Time { return start.Add(time.Minute) })
	newConfirmedTicket := func(t *testing.T) (service.Ticket, service.SupportSession) {
		t.Helper()
		ticket, err := repo.CreateTicket(ctx, service.NewTicket{
			OwnerID: owner.ID, Subject: "Не печатает принтер",
			Description:   "После отправки документа печать не начинается.",
			ProposedStart: start, ProposedEnd: end, CreatedAt: start.Add(-time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := during.Take(ctx, engineer, ticket.Number()); err != nil {
			t.Fatal(err)
		}
		confirmed, err := during.Confirm(ctx, engineer, ticket.Number())
		if err != nil {
			t.Fatal(err)
		}
		return ticket, confirmed
	}

	t.Run("after the agreed interval", func(t *testing.T) {
		ticket, confirmed := newConfirmedTicket(t)
		late := service.NewSupport(repo, func() time.Time { return end.Add(time.Minute) })
		if err := late.Complete(ctx, engineer, ticket.Number(), confirmed.ID); err != nil {
			t.Fatalf("complete after the agreed interval: %v", err)
		}
		if err := late.Complete(ctx, engineer, ticket.Number(), confirmed.ID); err != nil {
			t.Fatalf("retry completion: %v", err)
		}
		updated, err := repo.TicketByOwner(ctx, owner.ID, ticket.ID)
		if err != nil || updated.Status != service.TicketClosed || updated.AssignedEngineerID == nil ||
			*updated.AssignedEngineerID != engineer.ID {
			t.Fatalf("expected closed ticket with the same engineer, got %+v, %v", updated, err)
		}
		card, err := late.EmployeeDetail(ctx, owner, updated)
		if err != nil || card.Result == nil || card.Result.Status != service.SessionClosed ||
			card.Session == nil || *card.Session != confirmed {
			t.Fatalf("expected closed card with the original confirmation, got %+v, %v", card, err)
		}
		queue, assigned, err := repo.EngineerTickets(ctx, engineer.ID)
		if err != nil || slices.ContainsFunc(queue, func(item service.Ticket) bool { return item.ID == ticket.ID }) ||
			!slices.ContainsFunc(assigned, func(item service.Ticket) bool {
				return item.ID == ticket.ID && item.Status == service.TicketClosed
			}) {
			t.Fatalf("expected ticket only in the assigned list with closed status, got %+v, %+v, %v", queue, assigned, err)
		}
	})

	t.Run("concurrent cancellation", func(t *testing.T) {
		ticket, confirmed := newConfirmedTicket(t)
		ready := make(chan struct{})
		completed, cancelled := make(chan error, 1), make(chan error, 1)
		go func() {
			<-ready
			completed <- during.Complete(ctx, engineer, ticket.Number(), confirmed.ID)
		}()
		go func() {
			<-ready
			_, err := during.Cancel(ctx, engineer, ticket.Number(), confirmed.ID)
			cancelled <- err
		}()
		close(ready)
		completeErr, cancelErr := <-completed, <-cancelled
		if (completeErr == nil) == (cancelErr == nil) {
			t.Fatalf("expected one successful transition, got completion %v and cancellation %v", completeErr, cancelErr)
		}
		updated, err := repo.TicketByOwner(ctx, owner.ID, ticket.ID)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := repo.SupportSession(ctx, ticket.ID)
		if err != nil || saved == nil {
			t.Fatalf("session missing after concurrent transitions: %+v, %v", saved, err)
		}
		if completeErr == nil {
			if !errors.Is(cancelErr, service.ErrTicketClosed) || updated.Status != service.TicketClosed ||
				updated.AssignedEngineerID == nil || *updated.AssignedEngineerID != engineer.ID || *saved != confirmed {
				t.Fatalf("completion won but persisted state was inconsistent: ticket %+v, session %+v, cancellation %v", updated, saved, cancelErr)
			}
		} else if !errors.Is(completeErr, service.ErrForbidden) || updated.Status != service.TicketNew ||
			updated.AssignedEngineerID != nil || saved.ID != confirmed.ID || saved.CancelledAt == nil ||
			saved.CancelledByEngineerID == nil || *saved.CancelledByEngineerID != engineer.ID {
			t.Fatalf("cancellation won but persisted state was inconsistent: ticket %+v, session %+v, completion %v", updated, saved, completeErr)
		}
	})
}
