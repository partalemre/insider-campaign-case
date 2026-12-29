// Command server is the app: one program that answers HTTP requests.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/web"
)

func main() {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL is empty")
	}
	// The pool does not connect here, so the program starts even while the
	// database is down. The first query makes the connection.
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		log.Fatalf("database settings: %v", err)
	}
	defer pool.Close()

	// An empty folder name would serve the program's own working folder.
	pageDir := os.Getenv("PAGE_DIR")
	if pageDir == "" {
		log.Fatal("PAGE_DIR is empty")
	}

	server := &http.Server{
		Addr:              ":8080",
		Handler:           web.Handler(pool, pageDir),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}
