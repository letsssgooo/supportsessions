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

func TestDeleteOwnedTicketPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	pool := testPool(t, ctx)
	if err := migrations.Apply(ctx, pool, true); err != nil {
		t.Fatal(err)
	}
	repo := postgres.New(pool)
	ownerID := "user_1"
	engineer := service.User{ID: "eng_1", Role: service.RoleEngineer}
	support := service.NewSupport(repo, time.Now)

	if err := repo.DeleteTicket(ctx, "user_2", 102); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("delete another employee's ticket: %v", err)
	}
	if err := repo.DeleteTicket(ctx, ownerID, 999); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("delete missing ticket: %v", err)
	}
	assertTicketIDs(t, ctx, repo, ownerID, []int64{102, 101})

	if err := support.Take(ctx, engineer, "HD-101"); err != nil {
		t.Fatal(err)
	}
	confirmed, err := support.Confirm(ctx, engineer, "HD-101")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{101, 102} {
		if err := repo.DeleteTicket(ctx, ownerID, id); err != nil {
			t.Fatalf("delete owned ticket %d: %v", id, err)
		}
		if _, err := repo.TicketByOwner(ctx, ownerID, id); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("read deleted ticket %d as owner: %v", id, err)
		}
		if err := repo.TakeTicket(ctx, id, engineer.ID); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("take deleted ticket %d: %v", id, err)
		}
	}
	if err := migrations.Apply(ctx, pool, true); err != nil {
		t.Fatal(err)
	}
	assertTicketIDs(t, ctx, repo, ownerID, []int64{})
	assertTicketIDs(t, ctx, repo, "user_2", []int64{103})
	queue, assigned, err := repo.EngineerTickets(ctx, engineer.ID)
	if err != nil || !slices.Equal(engineerQueueIDs(queue), []int64{103}) || len(assigned) != 0 {
		t.Fatalf("queue after deletion: got %v and %v, %v", engineerQueueIDs(queue), engineerQueueIDs(assigned), err)
	}
	if _, err := repo.TicketByEngineer(ctx, engineer.ID, 101); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("read deleted ticket as its assigned engineer: %v", err)
	}
	if _, err := support.Confirm(ctx, engineer, "HD-101"); !errors.Is(err, service.ErrForbidden) {
		t.Errorf("confirm deleted ticket: %v", err)
	}
	if _, err := support.Cancel(ctx, engineer, "HD-101", confirmed.ID); !errors.Is(err, service.ErrForbidden) {
		t.Errorf("cancel deleted ticket's session: %v", err)
	}
	retained, err := repo.SupportSession(ctx, 101)
	if err != nil || retained == nil || *retained != confirmed {
		t.Errorf("original session after deletion: got %+v, %v, want %+v", retained, err, confirmed)
	}

	const readDeletionTime = `SELECT deleted_at FROM tickets WHERE id = 102`
	var original, retried time.Time
	if err := pool.QueryRow(ctx, readDeletionTime).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteTicket(ctx, ownerID, 102); err != nil {
		t.Fatalf("repeat deletion: %v", err)
	}
	if err := pool.QueryRow(ctx, readDeletionTime).Scan(&retried); err != nil || !retried.Equal(original) {
		t.Fatalf("deletion time after retry: got %v, %v, want %v", retried, err, original)
	}
}
