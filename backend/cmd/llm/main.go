// Command llm is the mock model: a program of its own that answers the
// Messages API, so the app talks to it exactly as it talks to the real one.
package main

import (
	"log"
	"net/http"
	"time"

	"campaign/internal/mockllm"
)

func main() {
	server := &http.Server{
		Addr: ":8080",
		// The delay makes a text arrive piece by piece, as it does from a model.
		Handler:           mockllm.Handler{Delay: 60 * time.Millisecond},
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("mock LLM listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}
