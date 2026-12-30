package eval

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"campaign/internal/campaign"
	"campaign/internal/llm"
)

// Call is one question to the model and its raw answer, before any check.
type Call struct {
	What string `json:"what"` // "plan", "sms" or "email"
	// What the model was given, without the names of the cities.
	Asked   llm.Asked `json:"asked"`
	Plan    *llm.Plan `json:"plan,omitempty"`
	Text    *llm.Text `json:"text,omitempty"`
	Model   string    `json:"model"`
	Error   string    `json:"error,omitempty"`
	Seconds float64   `json:"seconds"`
}

const planCall = "plan"

// Recorder is a Writer that keeps every answer of the Writer in it. Answers
// are kept by brief, so two campaigns with the same brief must not be
// prepared at the same time.
type Recorder struct {
	Writer campaign.Writer

	mu    sync.Mutex
	calls map[string][]Call
}

func (r *Recorder) keep(what string, asked llm.Asked, model string, err error, began time.Time, fill func(*Call)) {
	call := Call{What: what, Asked: asked, Model: model, Seconds: time.Since(began).Seconds()}
	call.Asked.Cities = nil
	if err != nil {
		call.Error = err.Error()
	} else {
		fill(&call)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.calls == nil {
		r.calls = map[string][]Call{}
	}
	r.calls[asked.Brief] = append(r.calls[asked.Brief], call)
}

func (r *Recorder) Plan(ctx context.Context, asked llm.Asked) (llm.Plan, string, error) {
	began := time.Now()
	plan, model, err := r.Writer.Plan(ctx, asked)
	r.keep(planCall, asked, model, err, began, func(c *Call) { c.Plan = &plan })
	return plan, model, err
}

func (r *Recorder) Write(ctx context.Context, channel string, asked llm.Asked, onText func(llm.Text)) (llm.Text, string, error) {
	began := time.Now()
	text, model, err := r.Writer.Write(ctx, channel, asked, onText)
	r.keep(channel, asked, model, err, began, func(c *Call) { c.Text = &text })
	return text, model, err
}

// Take returns the calls made for a brief and forgets them.
func (r *Recorder) Take(brief string) []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	calls := r.calls[brief]
	delete(r.calls, brief)
	return calls
}

// Replay is a Writer that gives recorded answers again, in their order. It
// asks no model.
type Replay struct {
	mu   sync.Mutex
	left map[string][]Call
}

// Give adds the recorded calls of one brief.
func (r *Replay) Give(brief string, calls []Call) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.left == nil {
		r.left = map[string][]Call{}
	}
	r.left[brief] = slices.Clone(calls)
}

// Left is how many recorded answers of a brief were not asked for.
func (r *Replay) Left(brief string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.left[brief])
}

// errNoMore means that today's code asked more often than when the answers
// were recorded, so the recording cannot say how it would have gone on.
var errNoMore = errors.New("the recording has no further answer")

func (r *Replay) next(brief, what string) (Call, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := slices.IndexFunc(r.left[brief], func(c Call) bool { return c.What == what })
	if at < 0 {
		return Call{}, errNoMore
	}
	call := r.left[brief][at]
	r.left[brief] = slices.Delete(r.left[brief], at, at+1)
	if call.Error != "" {
		return Call{}, errors.New(call.Error)
	}
	return call, nil
}

func (r *Replay) Plan(_ context.Context, asked llm.Asked) (llm.Plan, string, error) {
	call, err := r.next(asked.Brief, planCall)
	if err != nil {
		return llm.Plan{}, "", err
	}
	return *call.Plan, call.Model, nil
}

func (r *Replay) Write(_ context.Context, channel string, asked llm.Asked, _ func(llm.Text)) (llm.Text, string, error) {
	call, err := r.next(asked.Brief, channel)
	if err != nil {
		return llm.Text{}, "", err
	}
	return *call.Text, call.Model, nil
}
