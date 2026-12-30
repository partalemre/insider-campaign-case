// Command server is the app: it answers HTTP requests, prepares the database
// when it starts, and prepares campaigns (the plan and the texts).
package main

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"os"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/llm"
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

	app := web.App{DB: pool, PageDir: pageDir, Writer: os.Getenv("ANTHROPIC_MODEL"), Now: time.Now}
	if address := os.Getenv("PROVIDER_URL"); address != "" {
		if app.Provider, err = url.Parse(address); err != nil {
			log.Fatalf("PROVIDER_URL: %v", err)
		}
	}

	// The server listens at once and prepares the database beside it: it
	// must answer /healthz and /readyz also when there is no database.
	var prepared atomic.Bool
	app.Prepared = prepared.Load
	go func() {
		for {
			err := db.Migrate(context.Background(), pool)
			if err == nil {
				err = db.Seed(context.Background(), pool, time.Now())
			}
			if err == nil {
				break
			}
			log.Printf("preparing the database: %v", err)
			time.Sleep(time.Second)
		}
		prepared.Store(true)
		log.Print("the database is ready")
		// The key may be empty: a model that needs none is at the address.
		key := os.Getenv("ANTHROPIC_API_KEY")
		if key == "" {
			key = "no-key"
		}
		campaign.PrepareLoop(context.Background(), pool, llm.New(os.Getenv("ANTHROPIC_BASE_URL"), key, app.Writer), app.Now)
	}()

	server := &http.Server{
		Addr:              ":8080",
		Handler:           web.Handler(app),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}
