package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/letsssgooo/supportsessions/internal/repository/postgres"
	"github.com/letsssgooo/supportsessions/internal/service"
	httptransport "github.com/letsssgooo/supportsessions/internal/transport/http"
	"github.com/letsssgooo/supportsessions/migrations"
)

func Run(ctx context.Context) error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	demo, err := strconv.ParseBool(envOr("DEMO_MODE", "false"))
	if err != nil {
		return errors.New("DEMO_MODE must be true or false")
	}
	secureCookies, err := strconv.ParseBool(envOr("SECURE_COOKIES", "false"))
	if err != nil {
		return errors.New("SECURE_COOKIES must be true or false")
	}
	webDir := envOr("WEB_DIR", "web/dist")
	index := filepath.Join(webDir, "index.html")
	if info, err := os.Stat(index); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("frontend build is missing at %s: run npm --prefix web run build", index)
	}

	poolConfig, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return errors.New("invalid DATABASE_URL")
	}
	startup, cancelStartup := context.WithTimeout(ctx, 20*time.Second)
	defer cancelStartup()
	pool, err := pgxpool.NewWithConfig(startup, poolConfig)
	if err != nil {
		return fmt.Errorf("create database pool: %w", err)
	}
	defer pool.Close()
	if err := pool.Ping(startup); err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	if err := migrations.Apply(startup, pool, demo); err != nil {
		return fmt.Errorf("prepare database: %w", err)
	}
	cancelStartup()

	repo := postgres.New(pool)
	api := httptransport.New(
		service.NewTickets(repo, time.Now), service.NewSessions(repo), service.NewSupport(repo, time.Now),
		demo, secureCookies,
	)
	frontend := http.NewServeMux()
	servePage := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, index)
	}
	frontend.HandleFunc("GET /{$}", servePage)
	frontend.HandleFunc("GET /tickets/{ticketNumber}", servePage)
	frontend.Handle("GET /", http.FileServerFS(os.DirFS(webDir)))
	mux := http.NewServeMux()
	mux.Handle("/api/", api)
	mux.Handle("/", frontend)

	server := &http.Server{
		Addr:              envOr("HTTP_ADDR", "127.0.0.1:8080"),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       time.Minute,
	}
	return serve(ctx, server)
}

func serve(ctx context.Context, server *http.Server) error {
	stopped := make(chan error, 1)
	go func() {
		log.Printf("Support Sessions: http://%s", server.Addr)
		stopped <- server.ListenAndServe()
	}()
	select {
	case err := <-stopped:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		return nil
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
