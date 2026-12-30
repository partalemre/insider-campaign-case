// Command provider is the mock SMS and e-mail provider: a program of its own
// that records every message it accepts in its own file.
package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"campaign/internal/provider"
)

func main() {
	path := os.Getenv("LEDGER_FILE")
	if path == "" {
		path = "/data/ledger.jsonl"
	}
	ledger, err := provider.Open(path)
	if err != nil {
		log.Fatalf("ledger: %v", err)
	}

	server := &http.Server{
		Addr:              ":8080",
		Handler:           provider.Handler(ledger),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("listening on %s, ledger in %s", server.Addr, path)
	log.Fatal(server.ListenAndServe())
}
