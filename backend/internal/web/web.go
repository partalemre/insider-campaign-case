// Package web holds the HTTP routes of the app.
package web

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"
)

// readyTimeout is the longest /readyz waits for the database. Without it a
// frozen database would keep the request waiting instead of answering
// "not ready".
const readyTimeout = 10 * time.Second

// Database is the one thing the health checks need from the database.
type Database interface {
	Ping(ctx context.Context) error
}

// Handler returns the routes of the app. The built frontend is served from
// the folder pageDir.
func Handler(db Database, pageDir string) http.Handler {
	mux := http.NewServeMux()

	// Alive: answers as long as the program runs. It never asks the database.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeStatus(w, http.StatusOK, "alive")
	})

	// Ready: 200 only when the database answered a ping in time.
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()
		if err := db.Ping(ctx); err != nil {
			log.Printf("readyz: database unreachable: %v", err)
			writeStatus(w, http.StatusServiceUnavailable, "database unreachable")
			return
		}
		writeStatus(w, http.StatusOK, "ready")
	})

	// Everything else is a file of the built frontend.
	mux.Handle("GET /", http.FileServer(http.Dir(pageDir)))

	return mux
}

func writeStatus(w http.ResponseWriter, code int, status string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	fmt.Fprintf(w, "{\"status\":%q}\n", status)
}
