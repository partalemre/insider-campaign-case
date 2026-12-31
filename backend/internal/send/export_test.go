package send

import (
	"context"
	"time"
)

// For the tests that stop a worker in the middle of its way, as a crash or
// a freeze would: they take the steps of a worker one at a time.

// Held is a message a worker took.
type Held = message

// ID is the message's id, which is its idempotency key.
func (m Held) ID() string { return m.id }

// Take takes up to n messages of a channel, as the worker's loop does.
func (w *Worker) Take(ctx context.Context, channel string, n int) ([]Held, error) {
	w.start()
	return w.take(ctx, channel, false, false, n)
}

// Gate asks the gate for one message and tells whether its request may go out.
func (w *Worker) Gate(ctx context.Context, m Held) (bool, error) {
	pass, err := w.gate(ctx, m)
	return pass.granted, err
}

// BackoffAfter is the wait after the n-th try.
func (w *Worker) BackoffAfter(n int) time.Duration { return w.backoff(n) }
