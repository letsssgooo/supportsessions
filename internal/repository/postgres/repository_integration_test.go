package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/letsssgooo/supportsessions/internal/repository/postgres"
	"github.com/letsssgooo/supportsessions/internal/service"
	"github.com/letsssgooo/supportsessions/migrations"
)

func TestTicketRepositoryPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	pool := testPool(t, ctx)
	repo := postgres.New(pool)

	if err := migrations.Apply(ctx, pool, false); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UserByID(ctx, "user_1"); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("demo profile outside demo mode: got %v, want not found", err)
	}
	if err := migrations.Apply(ctx, pool, true); err != nil {
		t.Fatal(err)
	}
	engineer, err := repo.UserByID(ctx, "eng_1")
	if err != nil || engineer.Role != "engineer" || engineer.Name != "Алексей" {
		t.Fatalf("read engineer: got %+v, %v", engineer, err)
	}
	assertTicketIDs(t, ctx, repo, "user_1", []int64{102, 101})
	assertTicketIDs(t, ctx, repo, "user_2", []int64{103})
	assertTicketIDs(t, ctx, repo, "eng_1", []int64{})
	for _, id := range []int64{103, 999} {
		if _, err := repo.TicketByOwner(ctx, "user_1", id); !errors.Is(err, service.ErrNotFound) {
			t.Fatalf("read foreign or absent ticket %d: got %v, want not found", id, err)
		}
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	input := service.NewTicket{
		OwnerID:       "user_1",
		Subject:       "Не печатает принтер",
		Description:   "После отправки документа печать не начинается.",
		ProposedStart: now.Add(time.Hour),
		ProposedEnd:   now.Add(75 * time.Minute),
		CreatedAt:     now,
	}
	first, err := repo.CreateTicket(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != 104 || first.Status != "NEW" || first.AssignedEngineerID != nil || first.AssignedEngineerName != nil {
		t.Fatalf("unexpected first ticket: %+v", first)
	}
	if first.OwnerName != "Анна" || !first.ProposedStart.Equal(input.ProposedStart) || !first.ProposedEnd.Equal(input.ProposedEnd) {
		t.Fatalf("ticket did not preserve owner or proposed time: %+v", first)
	}
	if _, err := pool.Exec(ctx, `UPDATE tickets SET status = 'IN_PROGRESS', assigned_engineer_id = 'eng_1' WHERE id = 101`); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, pool, true); err != nil {
		t.Fatal(err)
	}
	assertTicketIDs(t, ctx, repo, "user_1", []int64{104, 102, 101})
	updated, err := repo.TicketByOwner(ctx, "user_1", 101)
	if err != nil || updated.Status != "IN_PROGRESS" || updated.AssignedEngineerName == nil || *updated.AssignedEngineerName != "Алексей" {
		t.Fatalf("demo reload did not preserve assignment: got %+v, %v", updated, err)
	}
	second, err := repo.CreateTicket(ctx, input)
	if err != nil || second.ID != 105 {
		t.Fatalf("next ticket after demo reload: got %+v, %v", second, err)
	}

	const parallelCount = 6
	type result struct {
		id  int64
		err error
	}
	results := make(chan result, parallelCount)
	start := make(chan struct{})
	for range parallelCount {
		go func() {
			<-start
			ticket, err := repo.CreateTicket(ctx, input)
			results <- result{id: ticket.ID, err: err}
		}()
	}
	close(start)
	ids := make([]int64, 0, parallelCount+4)
	seen := map[int64]bool{101: true, 102: true, 103: true, 104: true, 105: true}
	for range parallelCount {
		res := <-results
		if res.err != nil {
			t.Errorf("create ticket concurrently: %v", res.err)
			continue
		}
		if seen[res.id] {
			t.Errorf("duplicate ticket ID %d", res.id)
		}
		seen[res.id] = true
		ids = append(ids, res.id)
	}
	if t.Failed() {
		return
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	ids = append(ids, 105, 104, 102, 101)
	assertTicketIDs(t, ctx, repo, "user_1", ids)

	input.ProposedEnd = input.ProposedStart.Add(14 * time.Minute)
	if _, err := repo.CreateTicket(ctx, input); err == nil {
		t.Fatal("PostgreSQL accepted an interval shorter than 15 minutes")
	}
}

func assertTicketIDs(t *testing.T, ctx context.Context, repo *postgres.Repository, ownerID string, want []int64) {
	t.Helper()
	tickets, err := repo.ListTickets(ctx, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	if tickets == nil {
		t.Fatal("list must return a non-nil slice")
	}
	ids := make([]int64, 0, len(tickets))
	for _, ticket := range tickets {
		ids = append(ids, ticket.ID)
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("tickets of %s: got %v, want %v", ownerID, ids, want)
	}
}

func testPool(t *testing.T, ctx context.Context) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run the PostgreSQL integration test")
	}
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("supportsessions_test_%d_%d", os.Getpid(), time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanupCtx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("drop integration-test schema: %v", err)
		}
	})
	isolated := config.Copy()
	isolated.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, isolated)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
