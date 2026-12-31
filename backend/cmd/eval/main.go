// Command eval measures the 20 example briefs of internal/eval against the
// model at ANTHROPIC_BASE_URL and writes a file per run and a summary. It
// works in a database of its own, which it makes and removes.
//
// Everything comes from the environment: DATABASE_URL, ANTHROPIC_BASE_URL,
// ANTHROPIC_API_KEY, ANTHROPIC_MODEL, and
//
//	EVAL_MODE      "mock" or "claude": the folder of the results
//	EVAL_OUT       the folder that holds that folder
//	EVAL_CASES     which files of examples: "cases" when not set, or some of
//	               "cases,large,held-out" (eval.Files)
//	EVAL_ONLY      only the cases that begin with one of these, "01,07"
//	EVAL_MAX       at most this many cases
//	EVAL_RUNS      how often each case runs, 1 when not set
//	EVAL_PARALLEL  how many run side by side, 4 when not set
//	EVAL_BUDGET_USD  about how much this run may cost, 3 when not set;
//	               when it is spent no more requests are sent
//	LLM_EFFORT_PLAN, LLM_EFFORT_TEXT  how hard the model thinks, as in the app
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
	"campaign/internal/eval"
	"campaign/internal/llm"
)

func main() {
	log.SetFlags(0)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx)
	stop()
	if err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) (err error) {
	setting := func(name string) string {
		value := os.Getenv(name)
		if value == "" {
			err = errors.Join(err, fmt.Errorf("%s is empty", name))
		}
		return value
	}
	number := func(name string, otherwise int) int {
		value := os.Getenv(name)
		if value == "" {
			return otherwise
		}
		n, wrong := strconv.Atoi(value)
		if wrong != nil || n < 1 {
			err = errors.Join(err, fmt.Errorf("%s is not a number above 0", name))
		}
		return n
	}
	// The address is asked for on purpose: without one the SDK would go to
	// the real API, which costs money.
	address, model := setting("ANTHROPIC_BASE_URL"), setting("ANTHROPIC_MODEL")
	database, mode, out := setting("DATABASE_URL"), setting("EVAL_MODE"), setting("EVAL_OUT")
	runs, parallel, most := number("EVAL_RUNS", 1), number("EVAL_PARALLEL", 4), number("EVAL_MAX", 1000)
	if mode != "mock" && mode != "claude" {
		err = errors.Join(err, errors.New(`EVAL_MODE is "mock" or "claude"`))
	}
	key := os.Getenv("ANTHROPIC_API_KEY")
	if key == "" {
		if mode == "claude" {
			err = errors.Join(err, errors.New("ANTHROPIC_API_KEY is empty"))
		}
		key = "no-key"
	}
	from := strings.FieldsFunc(os.Getenv("EVAL_CASES"), func(r rune) bool { return r == ',' || r == ' ' })
	if len(from) == 0 {
		from = []string{"cases"}
	}
	cases, wrong := eval.CasesOf(from...)
	if err = errors.Join(err, wrong); err != nil {
		return err
	}
	if only := strings.FieldsFunc(os.Getenv("EVAL_ONLY"), func(r rune) bool { return r == ',' || r == ' ' }); len(only) > 0 {
		cases = slices.DeleteFunc(cases, func(c eval.Case) bool {
			return !slices.ContainsFunc(only, func(start string) bool { return strings.HasPrefix(c.ID, start) })
		})
	}
	cases = cases[:min(most, len(cases))]
	if len(cases) == 0 {
		return errors.New("EVAL_ONLY names no case")
	}
	var jobs []eval.Job
	for n := range runs {
		for _, c := range cases {
			jobs = append(jobs, eval.Job{Case: c, Run: n + 1})
		}
	}

	pool, remove, err := ownDatabase(ctx, database)
	if err != nil {
		return err
	}
	defer remove()
	now := time.Now()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	if err := db.Seed(ctx, pool, now); err != nil {
		return err
	}

	dir := filepath.Join(out, mode)
	// A result is written as soon as it is there: a run that is stopped
	// keeps what it has already paid for.
	var saving error
	// A measurement with real Claude costs money, and its database is new,
	// so the app's limit by day would start at nothing: this run has a
	// budget of its own, and says at the end what it used.
	budget := 3.0
	if value := os.Getenv("EVAL_BUDGET_USD"); value != "" {
		if budget, err = strconv.ParseFloat(value, 64); err != nil || budget <= 0 {
			return errors.New("EVAL_BUDGET_USD is not an amount above 0")
		}
	}
	client := llm.New(address, key, model)
	client.PlanEffort, client.TextEffort = os.Getenv("LLM_EFFORT_PLAN"), os.Getenv("LLM_EFFORT_TEXT")
	var counting sync.Mutex
	var used llm.Usage
	requests := 0
	client.Before = func(context.Context) error {
		counting.Lock()
		defer counting.Unlock()
		if used.USD >= budget {
			return fmt.Errorf("the budget of this measurement, $%.2f, is spent", budget)
		}
		return nil
	}
	client.After = func(_ context.Context, one llm.Usage) {
		counting.Lock()
		defer counting.Unlock()
		requests++
		used.Input, used.Output, used.USD = used.Input+one.Input, used.Output+one.Output, used.USD+one.USD
	}
	defer func() {
		// One line for every run of the program, kept beside the results.
		line := fmt.Sprintf("%s | %s | effort %s/%s | %d cases x %d | %d requests | %d tokens in, %d out | about $%.2f\n",
			time.Now().Format("2006-01-02 15:04"), model, orDefault(client.PlanEffort, "medium"), orDefault(client.TextEffort, "low"),
			len(cases), runs, requests, used.Input, used.Output, used.USD)
		fmt.Print(line)
		if file, wrong := os.OpenFile(filepath.Join(dir, "usage.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); wrong == nil {
			file.WriteString(line)
			file.Close()
		}
	}()
	recorder := &eval.Recorder{Writer: client}
	measured := eval.RunAll(ctx, pool, recorder, jobs, parallel, now, func(c eval.Case, r eval.Result) {
		saving = errors.Join(saving, eval.Save(dir, r))
		log.Printf("%s.%d: %d wrong, %d questions, %.1f s", c.ID, r.Run, len(r.Failures), r.Questions, r.Seconds)
	})
	// The summary is made of every file of the folder, so that measuring one
	// case again does not lose the others.
	results, err := eval.Saved(dir)
	if err == nil && len(results) > 0 {
		summary := eval.Summary(mode, results)
		err = os.WriteFile(filepath.Join(dir, "summary.md"), []byte(summary), 0o644)
		fmt.Print(summary)
	}
	return errors.Join(measured, saving, err)
}

func orDefault(value, otherwise string) string {
	if value == "" {
		return otherwise
	}
	return value
}

// ownDatabase makes an empty database beside the given one. The app's own
// must not be used: its server would prepare the campaigns with its model,
// and its worker would send what is approved here.
func ownDatabase(ctx context.Context, address string) (*pgxpool.Pool, func(), error) {
	at, err := url.Parse(address)
	if err != nil {
		return nil, nil, errors.New("DATABASE_URL is not an address")
	}
	admin, err := pgx.Connect(ctx, address)
	if err != nil {
		return nil, nil, err
	}
	defer admin.Close(ctx)
	random := make([]byte, 6)
	rand.Read(random)
	name := "eval_" + hex.EncodeToString(random)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		return nil, nil, err
	}
	at.Path = "/" + name
	pool, err := pgxpool.New(ctx, at.String())
	if err != nil {
		return nil, nil, err
	}
	return pool, func() {
		pool.Close()
		ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		admin, err := pgx.Connect(ctx, address)
		if err == nil {
			_, err = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
			admin.Close(ctx)
		}
		if err != nil {
			log.Printf("the database %s was not removed: %v", name, err)
		}
	}, nil
}
