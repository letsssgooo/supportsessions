package postgres_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/letsssgooo/supportsessions/internal/repository/postgres"
	"github.com/letsssgooo/supportsessions/internal/service"
	"github.com/letsssgooo/supportsessions/migrations"
)

func TestRequeueCancelledTicketsMigration(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	pool := testPool(t, ctx)
	if _, err := pool.Exec(ctx, `CREATE TABLE schema_migrations (name text PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"001_initial.sql", "002_support_sessions.sql", "003_support_session_cancellation.sql", "004_ticket_deletion.sql",
	} {
		script, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(script)); err != nil {
			t.Fatalf("apply legacy migration %s: %v", name, err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, name); err != nil {
			t.Fatal(err)
		}
	}

	const fixtures = `
INSERT INTO users (id, name, role, department) VALUES
    ('user_1', 'Анна', 'employee', 'Бухгалтерия'),
    ('eng_1', 'Алексей', 'engineer', 'ИТ-поддержка'),
    ('eng_2', 'Мария', 'engineer', 'ИТ-поддержка');
INSERT INTO tickets (id, owner_id, subject, description, proposed_start, proposed_end,
                     status, assigned_engineer_id, deleted_at)
SELECT id, 'user_1', 'Настройка принтера', 'Нужна помощь в настройке печати',
       '2026-11-29 12:00:00+00', '2026-11-29 12:30:00+00', status, engineer, deleted_at
FROM (VALUES
    (201, 'IN_PROGRESS', 'eng_1', NULL::timestamptz),
    (202, 'CLOSED',      'eng_1', NULL),
    (203, 'IN_PROGRESS', 'eng_1', '2026-11-29 12:10:00+00'),
    (204, 'IN_PROGRESS', 'eng_1', NULL),
    (205, 'IN_PROGRESS', 'eng_2', NULL)
) AS tickets(id, status, engineer, deleted_at);
INSERT INTO support_sessions (ticket_id, starts_at, ends_at, confirmed_at, confirmed_by_engineer_id,
                              cancelled_at, cancelled_by_engineer_id)
SELECT id, proposed_start, proposed_end, '2026-11-29 12:01:00+00', 'eng_1',
       CASE WHEN id <> 204 THEN '2026-11-29 12:05:00+00'::timestamptz END,
       CASE WHEN id <> 204 THEN 'eng_1' END
FROM tickets;`
	if _, err := pool.Exec(ctx, fixtures); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, pool, false); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		id       int64
		status   service.TicketStatus
		engineer string
	}{
		{201, service.TicketNew, ""},
		{202, service.TicketClosed, "eng_1"},
		{203, service.TicketInProgress, "eng_1"},
		{204, service.TicketInProgress, "eng_1"},
		{205, service.TicketInProgress, "eng_2"},
	} {
		var status service.TicketStatus
		var engineer string
		if err := pool.QueryRow(ctx, `SELECT status, COALESCE(assigned_engineer_id, '') FROM tickets WHERE id = $1`, tc.id).
			Scan(&status, &engineer); err != nil || status != tc.status || engineer != tc.engineer {
			t.Fatalf("migrated ticket %d: got %s, %q, %v; want %s, %q", tc.id, status, engineer, err, tc.status, tc.engineer)
		}
	}

	repo := postgres.New(pool)
	legacy, err := repo.SupportSession(ctx, 201)
	if err != nil || legacy == nil || legacy.ID != 201 || legacy.CancelledAt == nil ||
		legacy.ConfirmedByEngineerID != "eng_1" || legacy.CancelledByEngineerID == nil || *legacy.CancelledByEngineerID != "eng_1" {
		t.Fatalf("legacy cancellation was not preserved: got %+v, %v", legacy, err)
	}
	engineer := service.User{ID: "eng_2", Role: service.RoleEngineer}
	support := service.NewSupport(repo, func() time.Time { return time.Date(2026, 11, 29, 12, 20, 0, 0, time.UTC) })
	if err := support.Take(ctx, engineer, "HD-201"); err != nil {
		t.Fatalf("take migrated ticket from the queue: %v", err)
	}
	created, err := support.Confirm(ctx, engineer, "HD-201")
	if err != nil || created.ID <= 205 || created.TicketID != 201 || created.CancelledAt != nil {
		t.Fatalf("new confirmation after migration used an invalid session ID: got %+v, %v", created, err)
	}
}
