// Command server is the app: it answers HTTP requests, prepares the database
// when it starts, and prepares campaigns (the plan and the texts).
package main

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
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

	// Who writes. With a key it is Claude, at the SDK's own address, and the
	// model is ANTHROPIC_MODEL. Without a key, or when LLM_MOCK is set
	// although there is one, it is the mock LLM of this stack, which needs no
	// key and costs nothing. This is the only place that knows the
	// difference: the rest of the app talks to "the Messages API at an
	// address". The key is read here and nowhere else, and is never logged.
	key, address, model := os.Getenv("ANTHROPIC_API_KEY"), "", os.Getenv("ANTHROPIC_MODEL")
	if mock := os.Getenv("LLM_MOCK"); key == "" || (mock != "" && mock != "0" && mock != "false") {
		key, address, model = "no-key", os.Getenv("MOCK_LLM_URL"), "mock-llm"
	}
	if model == "" {
		model = "claude-opus-5-6"
	}
	// The most a day may cost, in dollars. Unreadable is the default, not "no limit".
	limit, err := strconv.ParseFloat(os.Getenv("DAILY_SPEND_LIMIT_USD"), 64)
	if err != nil || limit < 0 {
		limit = 2
	}
	if address == "" {
		log.Printf("the texts are written by %s at the Claude API; at most about $%.2f a day", model, limit)
	} else {
		log.Printf("the texts are written by %s at %s", model, address)
	}
	app := web.App{DB: pool, PageDir: pageDir, Writer: model, Now: time.Now}
	if address := os.Getenv("PROVIDER_URL"); address != "" {
		if app.Provider, err = url.Parse(address); err != nil {
			log.Fatalf("PROVIDER_URL: %v", err)
		}
	}

	writer := llm.New(address, key, model)
	writer.PlanEffort, writer.TextEffort = os.Getenv("LLM_EFFORT_PLAN"), os.Getenv("LLM_EFFORT_TEXT")
	spend := campaign.Spend{Pool: pool, LimitUSD: limit, Now: app.Now}
	writer.Before, writer.After = spend.Before, spend.After
	app.Reviser = writer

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
		// Campaigns approved for a later hour are started when it comes.
		go campaign.ScheduleLoop(context.Background(), pool, app.Now)
		campaign.PrepareLoop(context.Background(), pool, writer, app.Now)
	}()

	server := &http.Server{
		Addr:              ":8080",
		Handler:           web.Guard(web.Handler(app), os.Getenv("ALLOWED_HOSTS"), web.BuildOf(pageDir)),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}
