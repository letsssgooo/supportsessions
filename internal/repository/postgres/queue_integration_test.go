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

func TestEngineerQueuePostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	pool := testPool(t, ctx)
	if err := migrations.Apply(ctx, pool, false); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO users (id, name, role, department) VALUES
    ('user_1', 'Анна', 'employee', 'Бухгалтерия'),
    ('eng_1', 'Алексей', 'engineer', 'ИТ-поддержка'),
    ('eng_2', 'Мария', 'engineer', 'ИТ-поддержка');

INSERT INTO tickets (id, owner_id, subject, description, proposed_start, proposed_end,
                     status, assigned_engineer_id, created_at)
SELECT fixture.id, 'user_1', 'Не печатает принтер', 'Принтер не выводит документ.',
       '2026-11-29 15:00:00+03'::timestamptz, '2026-11-29 15:30:00+03'::timestamptz,
       fixture.status, fixture.engineer,
       '2026-11-29 14:00:00+03'::timestamptz + fixture.minute * interval '1 minute'
FROM (VALUES
    (102, 1, 'NEW', NULL),
    (104, 2, 'NEW', NULL),
    (106, 1, 'NEW', NULL),
    (107, 3, 'CLOSED', NULL),
    (108, 2, 'IN_PROGRESS', 'eng_1'),
    (109, 3, 'IN_PROGRESS', NULL),
    (110, 1, 'IN_PROGRESS', 'eng_1'),
    (111, 1, 'CLOSED', 'eng_1'),
    (112, 3, 'IN_PROGRESS', 'eng_2')
) AS fixture(id, minute, status, engineer)`); err != nil {
		t.Fatal(err)
	}

	repo := postgres.New(pool)
	assertLists := func(engineerID string, wantQueue, wantAssigned []int64) {
		t.Helper()
		queue, assigned, err := repo.EngineerTickets(ctx, engineerID)
		if err != nil {
			t.Fatal(err)
		}
		if got := engineerQueueIDs(queue); !slices.Equal(got, wantQueue) {
			t.Errorf("%s queue = %v, want %v", engineerID, got, wantQueue)
		}
		if got := engineerQueueIDs(assigned); !slices.Equal(got, wantAssigned) {
			t.Errorf("%s assigned = %v, want %v", engineerID, got, wantAssigned)
		}
	}
	assertLists("eng_1", []int64{104, 106, 102}, []int64{108, 111, 110})
	assertLists("eng_2", []int64{104, 106, 102}, []int64{112})

	if err := repo.TakeTicket(ctx, 104, "eng_1"); err != nil {
		t.Fatal(err)
	}
	assertLists("eng_1", []int64{106, 102}, []int64{108, 104, 111, 110})
	assertLists("eng_2", []int64{106, 102}, []int64{112})

	card, err := repo.TicketByEngineer(ctx, "eng_1", 104)
	if err != nil || card.Status != service.TicketInProgress || card.OwnerName != "Анна" ||
		card.AssignedEngineerID == nil || *card.AssignedEngineerID != "eng_1" ||
		card.AssignedEngineerName == nil || *card.AssignedEngineerName != "Алексей" {
		t.Fatalf("unexpected assigned card: %+v, %v", card, err)
	}
	if _, err := repo.TicketByEngineer(ctx, "eng_2", 104); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("another engineer read assigned ticket: %v", err)
	}
	for _, id := range []int64{104, 107, 109} {
		if err := repo.TakeTicket(ctx, id, "eng_2"); !errors.Is(err, service.ErrTicketUnavailable) {
			t.Errorf("take unavailable ticket %d: %v", id, err)
		}
	}
	if err := repo.TakeTicket(ctx, 999, "eng_2"); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("take missing ticket: %v", err)
	}
}

func engineerQueueIDs(tickets []service.Ticket) []int64 {
	ids := make([]int64, 0, len(tickets))
	for _, ticket := range tickets {
		ids = append(ids, ticket.ID)
	}
	return ids
}
