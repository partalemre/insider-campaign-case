// Command worker sends the queued messages to the provider.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
	"campaign/internal/send"
)

func main() {
	databaseURL, provider := os.Getenv("DATABASE_URL"), os.Getenv("PROVIDER_URL")
	if databaseURL == "" || provider == "" {
		log.Fatal("DATABASE_URL or PROVIDER_URL is empty")
	}
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		log.Fatalf("database settings: %v", err)
	}
	// Each channel has its loop and its lanes, and each of them asks the
	// database right before a request: none should wait for a connection.
	config.MaxConns = 12
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		log.Fatalf("database settings: %v", err)
	}
	defer pool.Close()

	// `docker compose stop` sends SIGTERM. From then on nothing new is taken;
	// what is on its way is finished and written down, and then the program
	// ends. A request takes five seconds at most, Compose waits ten.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	// The health check of the container asks here.
	var working atomic.Bool
	answer := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" && !working.Load() {
			http.Error(w, `{"status":"starting"}`, http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"status":"ready"}` + "\n"))
	}
	server := &http.Server{Addr: ":8080", Handler: http.HandlerFunc(answer), ReadHeaderTimeout: 5 * time.Second}
	go func() { log.Fatal(server.ListenAndServe()) }()

	// The server applies the migrations. The worker waits until they are there.
	for ctx.Err() == nil {
		ready, err := db.Ready(ctx, pool)
		if ready {
			break
		} else if err != nil && ctx.Err() == nil {
			log.Printf("waiting for the database: %v", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	if ctx.Err() == nil {
		working.Store(true)
		log.Print("the worker is taking messages")
		send.New(pool, provider).Run(ctx)
	}
	log.Print("the worker was asked to stop: what was on its way is finished")
}
