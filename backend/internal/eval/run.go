package eval

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
)

// Result is one run of one case: every raw answer of the model, what the
// marketer was shown and said, and what came out wrong.
type Result struct {
	Case  string `json:"case"`
	Run   int    `json:"run"`
	On    string `json:"on"` // the day it was measured
	Model string `json:"model"`
	Brief string `json:"brief"`

	Calls []Call `json:"calls"`
	Said  []Said `json:"said"`

	// Where the campaign stood at the end: "sending" when it was approved.
	Status string `json:"status"`
	// Why it went no further, if it did not.
	Stopped string              `json:"stopped"`
	Rules   []campaign.RuleView `json:"rules"`
	Unused  []campaign.Unused   `json:"unused"`
	Texts   []Text              `json:"texts"`
	// By channel; empty when the audience never became known.
	People map[string]Diff `json:"people"`

	Questions int `json:"questions"`
	// Questions that came up only after an answer, or came back after it.
	AskedAgain int `json:"asked_again"`
	// Answers of the model that code sent back to it with the reason.
	PlansRefused int     `json:"plans_refused"`
	TextsRefused int     `json:"texts_refused"`
	Seconds      float64 `json:"seconds"`

	Failures []Failure `json:"failures"`

	got    map[string]set // recipients by channel; nil when not known
	queued map[string]set // the queue after the approval; nil without one
}

// Said is one thing the scripted marketer said.
type Said struct {
	Kind     string `json:"kind"` // the kind of the question, "accept", or goOn
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

// goOn is the marketer going on without words that code found unused; the
// words are the question.
const goOn = "unused"

type Text struct {
	Channel  string             `json:"channel"`
	Subject  string             `json:"subject"`
	Body     string             `json:"body"`
	Findings []campaign.Finding `json:"findings"`
}

// Job is one run of one case.
type Job struct {
	Case Case
	Run  int
}

const (
	mostAnswers = 4
	// The longest a single step may take; three calls of two minutes fit.
	stepLimit = 7 * time.Minute
)

// RunAll takes every job through the real flow, with the writer in recorder
// as the model, and calls done with each result. Jobs run side by side, but
// the runs of one case one after another. pool must be a database of its
// own, with the customers loaded and nobody else working on it.
func RunAll(ctx context.Context, pool *pgxpool.Pool, recorder *Recorder, jobs []Job, parallel int, now time.Time, done func(Case, Result)) error {
	known, err := readPeople(ctx, pool)
	if err != nil {
		return err
	}
	loop, stop := context.WithCancel(ctx)
	defer stop()
	go campaign.PrepareLoop(loop, pool, recorder, func() time.Time { return now })

	rounds := map[int][]Job{}
	last := 0
	for _, job := range jobs {
		rounds[job.Run] = append(rounds[job.Run], job)
		last = max(last, job.Run)
	}
	var mu sync.Mutex
	var failed error
	for round := 1; round <= last; round++ {
		var wait sync.WaitGroup
		slots := make(chan struct{}, max(1, parallel))
		for _, job := range rounds[round] {
			wait.Add(1)
			go func() {
				defer wait.Done()
				slots <- struct{}{}
				defer func() { <-slots }()
				result, err := runOne(ctx, pool, recorder, job, now)
				if err == nil {
					err = judge(ctx, pool, known, job.Case, &result, now)
				}
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					failed = errors.Join(failed, fmt.Errorf("%s, run %d: %w", job.Case.ID, job.Run, err))
					return
				}
				done(job.Case, result)
			}()
		}
		wait.Wait()
	}
	return failed
}

// runOne plays the marketer: writes the brief, answers what is asked from
// the case's script, asks for the texts and approves them. An error is a
// fault of the measurement; whatever the app or the model does is a result.
func runOne(ctx context.Context, pool *pgxpool.Pool, recorder *Recorder, job Job, now time.Time) (Result, error) {
	c := job.Case
	r := Result{Case: c.ID, Run: job.Run, On: db.DayStart(now, 0).Format(time.DateOnly), Brief: c.Brief,
		Said: []Said{}, Texts: []Text{}, People: map[string]Diff{}, Failures: []Failure{}}
	began := time.Now()
	id, err := campaign.Create(ctx, pool, c.Brief)
	if err != nil {
		return r, err
	}
	view, err := play(ctx, pool, id, c, &r, now)
	if err != nil {
		return r, err
	}
	r.Seconds = time.Since(began).Seconds()
	r.Calls = recorder.Take(c.Brief)
	for _, call := range r.Calls {
		if call.Model != "" {
			r.Model = call.Model
		}
		switch {
		case call.Asked.Feedback == "":
		case call.What == planCall:
			r.PlansRefused++
		default:
			r.TextsRefused++
		}
	}
	r.Status, r.Rules, r.Unused = view.Status, view.Rules, view.Unused
	for _, t := range view.Texts {
		if t.Status != "ready" {
			continue // the model gave no text; that the campaign stopped is said by itself
		}
		r.Texts = append(r.Texts, Text{Channel: t.Channel, Subject: t.Subject, Body: t.Body, Findings: t.Findings})
	}

	if view.Audience == nil {
		return r, nil
	}
	// Who would get it, person by person, as the app itself decides it.
	verdicts, err := campaign.Verdicts(ctx, pool, id, now, db.PeopleCount)
	if err != nil {
		return r, err
	}
	r.got = map[string]set{db.SMS: {}, db.Email: {}}
	for _, v := range verdicts {
		if len(v.Failed) > 0 {
			continue
		}
		if v.WhySMS == "" {
			r.got[db.SMS][v.ID] = true
		}
		if v.WhyEmail == "" {
			r.got[db.Email][v.ID] = true
		}
	}
	if view.Status != campaign.Sending {
		return r, nil
	}
	// And who is in the queue. No worker looks at this database.
	r.queued = map[string]set{db.SMS: {}, db.Email: {}}
	rows, err := pool.Query(ctx, "SELECT customer_id, channel FROM messages WHERE campaign_id = $1", id)
	if err != nil {
		return r, err
	}
	var person int64
	var channel string
	_, err = pgx.ForEachRow(rows, []any{&person, &channel}, func() error {
		r.queued[channel][person] = true
		return nil
	})
	return r, err
}

// play goes from the brief to the approval, or to where the campaign stops.
func play(ctx context.Context, pool *pgxpool.Pool, id int64, c Case, r *Result, now time.Time) (campaign.View, error) {
	seen := map[string]bool{} // kinds of questions shown before the last answer
	for lap := 0; ; lap++ {
		if err := settle(ctx, pool, id); err != nil {
			return campaign.View{}, err
		}
		view, err := campaign.Load(ctx, pool, id, now)
		if err != nil {
			return view, err
		}
		stop := func(why string) (campaign.View, error) {
			r.Stopped = why
			return view, nil
		}
		// What did not work is said on the screen while the campaign waits
		// (the texts could not be written, an answer could not be carried
		// out). A marketer would read it and stop; so does the measurement,
		// or it would ask, and pay, again and again.
		if view.Error != "" && view.Status != campaign.Failed {
			return stop("hazırlanamadı: " + view.Error)
		}
		if lap > 12 {
			return stop("on iki turdan sonra hâlâ bitmedi")
		}
		said := campaign.Said{Version: view.Version}
		switch view.Status {
		case campaign.Asking:
			for _, q := range view.Questions {
				answered := slices.ContainsFunc(r.Said, func(s Said) bool { return s.Kind == q.Kind })
				if answered || (len(r.Said) > 0 && !seen[q.Kind]) {
					r.AskedAgain++
				}
				if answered || !seen[q.Kind] {
					r.Questions++
				}
			}
			for _, q := range view.Questions {
				seen[q.Kind] = true
			}
			if len(r.Said) == mostAnswers {
				return stop("cevaplardan sonra hâlâ soruyor")
			}
			q := view.Questions[0]
			said.Question, said.Text = 1, c.Answers[q.Kind]
			r.Said = append(r.Said, Said{Kind: q.Kind, Question: q.Text, Answer: said.Text})
		case campaign.Chosen:
			at := slices.IndexFunc(view.Rules, func(rule campaign.RuleView) bool { return rule.Unconfirmed })
			lost := slices.IndexFunc(view.Unused, func(u campaign.Unused) bool { return u.Unconfirmed })
			if at < 0 && lost >= 0 {
				// The marketer goes on without words the case expects to be
				// unused, and without words that say nothing about whom they mean.
				phrase := view.Unused[lost].Phrase
				if len(r.Said) == mostAnswers || (!expected(c, phrase) && about(phrase, c.Answers["who"])) {
					return stop("kullanılmayan söz onay bekliyor: " + phrase)
				}
				said.Unused = lost + 1
				r.Said = append(r.Said, Said{Kind: goOn, Question: phrase, Answer: campaign.WithoutThem})
				break
			}
			if at < 0 {
				if err := campaign.StartWriting(ctx, pool, id, now); err != nil {
					return stop("mesajlara geçilemedi: " + err.Error())
				}
				continue
			}
			// The marketer accepts only what they asked for.
			rule := view.Rules[at]
			if len(r.Said) == mostAnswers || !wanted(c, rule) {
				return stop("istenmeyen bir öneri kabul bekliyor: " + rule.Reading)
			}
			said.Rule = at + 1
			r.Said = append(r.Said, Said{Kind: "accept", Question: rule.Reading, Answer: rule.Reading})
		case campaign.Ready:
			// What is approved is the frozen list. Every brief is measured on
			// its own: when another brief of this run was sent the same text
			// (the mock writes few, and the briefs run side by side), this
			// one is sent all the same.
			seen := campaign.Approval{Version: view.Version, SMS: view.List.SMS, Email: view.List.Email, Repeat: campaign.RepeatSend}
			if err := campaign.Approve(ctx, pool, id, seen, now); err != nil {
				return stop("onaylanamadı: " + err.Error())
			}
			return campaign.Load(ctx, pool, id, now)
		case campaign.Failed:
			return stop("hazırlanamadı: " + view.Error)
		default:
			return stop("beklenmeyen durum: " + view.Status)
		}
		if err := campaign.Say(ctx, pool, id, said); err != nil {
			return view, fmt.Errorf("say: %w", err)
		}
	}
}

// wanted says whether the marketer of a case would accept a proposal: every
// customer when the brief says so, a promise when it is the one expected.
func wanted(c Case, rule campaign.RuleView) bool {
	if rule.Scope == "audience" {
		return slices.Contains(c.Who, "true")
	}
	reading := lower(rule.Reading)
	found := percentsIn(reading)
	if c.Percent > 0 {
		return len(found) == 1 && found[0] == c.Percent
	}
	return len(found) == 0 && !strings.Contains(reading, "indirim") &&
		len(c.Mention) > 0 && slices.ContainsFunc(c.Mention, func(m string) bool { return matches(m, reading) })
}

// settle waits while the app is reading the brief or writing the texts.
func settle(ctx context.Context, pool *pgxpool.Pool, id int64) error {
	ctx, stop := context.WithTimeout(ctx, stepLimit)
	defer stop()
	for {
		var status string
		if err := pool.QueryRow(ctx, "SELECT status FROM campaigns WHERE id = $1", id).Scan(&status); err != nil {
			return err
		}
		if status != campaign.Understanding && status != campaign.Writing {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("still %s: %w", status, ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}
