// Command worker sends the queued messages to the provider.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"sync/atomic"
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
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		log.Fatalf("database settings: %v", err)
	}
	defer pool.Close()

	// The server applies the migrations. The worker waits until they are there.
	var working atomic.Bool
	go func() {
		for {
			if ready, err := db.Ready(context.Background(), pool); ready {
				break
			} else if err != nil {
				log.Printf("waiting for the database: %v", err)
			}
			time.Sleep(time.Second)
		}
		working.Store(true)
		log.Print("the worker is taking messages")
		send.New(pool, provider).Run(context.Background())
	}()

	// The health check of the container asks here.
	answer := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" && !working.Load() {
			http.Error(w, `{"status":"starting"}`, http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"status":"ready"}` + "\n"))
	}
	server := &http.Server{Addr: ":8080", Handler: http.HandlerFunc(answer), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
