// Command provider is the mock SMS and e-mail provider: a program of its own
// that records every message it accepts in its own file.
package main

import (
	"log"
	"math/rand/v2"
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

	// Faults of its own accord are off unless they are asked for.
	var own *rand.Rand
	switch setting := os.Getenv("PROVIDER_FAULTS"); setting {
	case "", "off":
	case "on":
		own = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
		log.Print("PROVIDER_FAULTS is on: now and then a message meets a fault")
	default:
		log.Fatalf("PROVIDER_FAULTS is %q: it must be on or off", setting)
	}

	server := &http.Server{
		Addr:              ":8080",
		Handler:           provider.Handler(ledger, provider.NewFaults(own)),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("listening on %s, ledger in %s", server.Addr, path)
	log.Fatal(server.ListenAndServe())
}
