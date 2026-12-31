package campaign_test

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/llm"
)

// Two jobs for one campaign: the hold of the first ran out while it waited
// for the model, a second one took the campaign over, and then the first one
// gets its answer after all. It no longer owns the campaign, so whatever it
// got, it changes nothing: not what the second job is writing, not what it
// wrote, not what the marketer did with it since.

// relay is a model whose answer depends on which call it is: the first call
// is the first job's, those after it belong to the jobs that came later.
type relay struct {
	plan         func(ctx context.Context, call int) (llm.Plan, error)
	write        func(ctx context.Context, call int, onText func(llm.Text)) (llm.Text, error)
	plans, texts atomic.Int32
}

func (r *relay) Plan(ctx context.Context, _ llm.Asked) (llm.Plan, string, error) {
	plan, err := r.plan(ctx, int(r.plans.Add(1)))
	return plan, "relay", err
}

func (r *relay) Write(ctx context.Context, channel string, _ llm.Asked, onText func(llm.Text)) (llm.Text, string, error) {
	text, err := r.write(ctx, int(r.texts.Add(1)), onText)
	if channel == db.Email {
		text.Subject = "Sepetin seni bekliyor"
	}
	return text, "relay", err
}

// wait returns when gate is closed, or when the job is told to stop.
func wait(ctx context.Context, gate <-chan struct{}) error {
	select {
	case <-gate:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// loop runs the preparing loop until the test ends.
func loop(t *testing.T, pool *pgxpool.Pool, writer campaign.Writer) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { campaign.PrepareLoop(ctx, pool, writer, clock); close(done) }()
	t.Cleanup(func() { stop(); <-done })
}

// eventually waits until something is so.
func eventually(t *testing.T, what string, so func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !so(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("after 10 seconds still not: %s", what)
		}
	}
}

func loaded(t *testing.T, pool *pgxpool.Pool, id int64) campaign.View {
	t.Helper()
	view, err := campaign.Load(context.Background(), pool, id, noon)
	if err != nil {
		t.Fatal(err)
	}
	return view
}

// unchanged looks at the campaign for a moment after the late job got its
// answer: what the marketer has on the screen stays as it was.
func unchanged(t *testing.T, pool *pgxpool.Pool, before campaign.View) {
	t.Helper()
	for end := time.Now().Add(400 * time.Millisecond); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		now := loaded(t, pool, before.ID)
		if now.Status != before.Status || now.Version != before.Version || now.Error != before.Error ||
			!reflect.DeepEqual(now.Texts, before.Texts) || !reflect.DeepEqual(now.Rules, before.Rules) || !reflect.DeepEqual(now.Answers, before.Answers) {
			t.Fatalf("the late job changed the campaign\nfrom status %q, version %d, error %q, %d rules, answers %+v, texts %+v\n  to status %q, version %d, error %q, %d rules, answers %+v, texts %+v",
				before.Status, before.Version, before.Error, len(before.Rules), before.Answers, before.Texts,
				now.Status, now.Version, now.Error, len(now.Rules), now.Answers, now.Texts)
		}
	}
}

// runOut makes the hold on the campaign run out, as when it was not renewed.
func runOut(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	exec(t, pool, "UPDATE campaigns SET locked_until = now() - interval '1 second' WHERE id = $1", id)
}

var errLate = llm.Failure{Kind: llm.Timeout, Err: errors.New("the late job's request timed out")}

func TestAJobThatLostTheCampaignLeavesItsTextsAlone(t *testing.T) {
	const theirs = "Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor."
	const own = "Merhaba {{first_name}}, sepetin duruyor."
	late := map[string]func(ctx context.Context, onText func(llm.Text)) (llm.Text, error){
		"fails": func(context.Context, func(llm.Text)) (llm.Text, error) { return llm.Text{}, errLate },
		"succeeds": func(context.Context, func(llm.Text)) (llm.Text, error) {
			return llm.Text{Body: "Merhaba {{first_name}}, bu eski işin metni."}, nil
		},
		"gets another piece": func(ctx context.Context, onText func(llm.Text)) (llm.Text, error) {
			onText(llm.Text{Body: "Merhaba {{first_name}}, bu eski"})
			<-ctx.Done()
			return llm.Text{}, ctx.Err()
		},
	}
	for what, answer := range late {
		for _, when := range []string{"while the other job writes", "after the other job is done", "after the marketer changed a text"} {
			t.Run(what+" "+when, func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				pool := witnessed(t)
				id := newCampaign(t, pool)
				prepared(t, pool, fakeWriter{plan: samplePlan()}, id)
				if err := campaign.StartWriting(ctx, pool, id, noon); err != nil {
					t.Fatal(err)
				}
				first, second := make(chan struct{}), make(chan struct{})
				model := &relay{write: func(ctx context.Context, call int, onText func(llm.Text)) (llm.Text, error) {
					if call == 1 {
						if err := wait(ctx, first); err != nil {
							return llm.Text{}, err
						}
						return answer(ctx, onText)
					}
					if call == 2 {
						onText(llm.Text{Body: "Merhaba {{first_name}}, sepetindeki"})
						if err := wait(ctx, second); err != nil {
							return llm.Text{}, err
						}
					}
					return llm.Text{Body: theirs}, nil
				}}
				loop(t, pool, model)
				eventually(t, "the first job asks for the SMS", func() bool { return model.texts.Load() == 1 })
				runOut(t, pool, id)
				eventually(t, "the second job has half of the SMS", func() bool {
					view := loaded(t, pool, id)
					return len(view.Texts) == 2 && view.Texts[0].Body != ""
				})
				sms := theirs
				if when != "while the other job writes" {
					close(second)
					eventually(t, "the texts are ready", func() bool { return loaded(t, pool, id).Status == campaign.Ready })
				}
				if when == "after the marketer changed a text" {
					sms = own
					if err := campaign.ChangeText(ctx, pool, id, db.SMS, campaign.Edit{Version: loaded(t, pool, id).Version, Body: own}); err != nil {
						t.Fatal(err)
					}
				}
				before := loaded(t, pool, id)
				close(first)
				unchanged(t, pool, before)
				if when == "while the other job writes" {
					close(second)
					eventually(t, "the texts are ready", func() bool { return loaded(t, pool, id).Status == campaign.Ready })
				}
				view := loaded(t, pool, id)
				if view.Error != "" || len(view.Texts) != 2 || view.Texts[0].Body != sms || view.Texts[1].Body != theirs {
					t.Errorf("at the end: error %q, texts %+v", view.Error, view.Texts)
				}
				if n := number(t, pool, "SELECT count(*) FROM recipients r JOIN campaigns c ON c.id = r.campaign_id AND c.listed_version = c.version WHERE c.id = $1", id); n != 10 {
					t.Errorf("%d rows on the list of this version, want 10", n)
				}
			})
		}
	}
}

func TestAJobThatLostTheCampaignLeavesItsPlanAlone(t *testing.T) {
	proposal := samplePlan()
	proposal.Rules[0].Assumed, proposal.Rules[0].Alternatives = "Dönemi 30 gün aldım.", []string{"Son 7 gün", "Son 90 gün"}
	const (
		planning = "while the other job plans"
		stored   = "after the other plan is stored"
		writing  = "while the texts of the other plan are written"
		answered = "after the marketer chose something else"
	)
	for _, what := range []string{"fails", "succeeds"} {
		for _, when := range []string{planning, stored, writing, answered} {
			t.Run(what+" "+when, func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				pool := witnessed(t)
				id := newCampaign(t, pool)
				first, others := make(chan struct{}), make(chan struct{})
				model := &relay{
					plan: func(ctx context.Context, call int) (llm.Plan, error) {
						if call == 1 {
							if err := wait(ctx, first); err != nil {
								return llm.Plan{}, err
							}
							if what == "fails" {
								return llm.Plan{}, errLate
							}
							return samplePlan(), nil // without the assumption
						}
						if call == 3 || when == planning {
							if err := wait(ctx, others); err != nil {
								return llm.Plan{}, err
							}
						}
						return proposal, nil
					},
					write: func(ctx context.Context, _ int, _ func(llm.Text)) (llm.Text, error) {
						return llm.Text{Body: "Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor."}, wait(ctx, others)
					},
				}
				loop(t, pool, model)
				eventually(t, "the first job asks for the plan", func() bool { return model.plans.Load() == 1 })
				runOut(t, pool, id)
				eventually(t, "the second job asks for the plan", func() bool { return model.plans.Load() == 2 })
				if when != planning {
					eventually(t, "the plan is stored", func() bool { return loaded(t, pool, id).Status == campaign.Chosen })
				}
				end, answers := campaign.Chosen, 0
				switch when {
				case writing:
					end = campaign.Ready
					if err := campaign.StartWriting(ctx, pool, id, noon); err != nil {
						t.Fatal(err)
					}
					eventually(t, "a text is asked for", func() bool { return model.texts.Load() == 1 })
				case answered:
					answers = 1
					if err := campaign.Say(ctx, pool, id, campaign.Said{Version: loaded(t, pool, id).Version, Rule: 1, Text: "Son 7 gün"}); err != nil {
						t.Fatal(err)
					}
					eventually(t, "the plan is asked for again", func() bool { return model.plans.Load() == 3 })
				}
				before := loaded(t, pool, id)
				close(first)
				unchanged(t, pool, before)
				close(others)
				eventually(t, "the campaign is "+end, func() bool { return loaded(t, pool, id).Status == end })
				if view := loaded(t, pool, id); view.Error != "" || len(view.Answers) != answers || len(view.Rules) == 0 || view.Rules[0].Assumed == "" {
					t.Errorf("at the end: error %q, answers %+v, rules %+v", view.Error, view.Answers, view.Rules)
				}
			})
		}
	}
}

// A job finds out by itself, at its next renewal, that the campaign is
// another's: it stops waiting for the model, and the other one goes on.
func TestAJobThatLostTheCampaignStopsAtItsNextRenewal(t *testing.T) {
	t.Parallel()
	pool := witnessed(t)
	id := newCampaign(t, pool)
	stopped, other := make(chan struct{}), make(chan struct{})
	model := &relay{plan: func(ctx context.Context, call int) (llm.Plan, error) {
		if call == 1 {
			<-ctx.Done()
			close(stopped)
			return llm.Plan{}, ctx.Err()
		}
		return samplePlan(), wait(ctx, other)
	}}
	loop(t, pool, model)
	eventually(t, "the first job asks for the plan", func() bool { return model.plans.Load() == 1 })
	runOut(t, pool, id)
	eventually(t, "the second job asks for the plan", func() bool { return model.plans.Load() == 2 })
	select {
	case <-stopped:
	case <-time.After(9 * time.Second):
		t.Error("the first job still waits for the model")
	}
	close(other)
	eventually(t, "the plan is stored", func() bool { return loaded(t, pool, id).Status == campaign.Chosen })
	if calls := model.plans.Load(); calls != 2 {
		t.Errorf("the plan was asked for %d times, want 2", calls)
	}
}

// A hold that cannot be renewed ends the work before somebody else may have
// the campaign; one renewal that fails does not.
func TestAHoldThatCannotBeRenewedEndsTheWork(t *testing.T) {
	const hold, every = 400 * time.Millisecond, 50 * time.Millisecond
	kept := func(renew func(ctx context.Context, call int) error) (time.Duration, int) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*hold)
		defer cancel()
		start, calls := time.Now(), 0
		campaign.Keep(ctx, hold, every, func(ctx context.Context) error { calls++; return renew(ctx, calls) })
		return time.Since(start), calls
	}
	broken := errors.New("no connection")
	if took, calls := kept(func(context.Context, int) error { return broken }); took >= 2*hold || calls < 2 {
		t.Errorf("no renewal succeeds: the work ended after %v and %d renewals, want the end of the hold and more than one try", took, calls)
	}
	if took, _ := kept(func(ctx context.Context, _ int) error { <-ctx.Done(); return ctx.Err() }); took >= 2*hold {
		t.Errorf("a renewal that never answers: the work ended after %v, want the end of the hold", took)
	}
	if _, calls := kept(func(context.Context, int) error { return campaign.ErrLost }); calls != 1 {
		t.Errorf("the hold is another's: %d renewals, want the work to end at the first", calls)
	}
	if took, _ := kept(func(_ context.Context, call int) error {
		if call%2 == 1 {
			return broken
		}
		return nil
	}); took < 3*hold {
		t.Errorf("every other renewal fails: the work ended after %v, want it to go on", took)
	}
}

// A loop that is told to stop while the database still has its take does not
// walk away from it: the statement would take the campaign all the same, and
// nobody would hold it. (On CI a campaign created right after such a stop
// stayed "understanding" for more than ten seconds, with nothing in the log.)
// The loop waits for its statement and gives back what it took.
func TestALoopThatIsStoppedFinishesTheTakeItSentAndGivesTheCampaignBack(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	id := newCampaign(t, pool)
	// The take waits behind a lock on the table, as it would on a slow server.
	held, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Rollback(ctx)
	if _, err := held.Exec(ctx, "LOCK TABLE campaigns IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	running, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan struct{})
	go func() { campaign.PrepareLoop(running, pool, fakeWriter{plan: samplePlan()}, clock); close(done) }()
	for waiting, deadline := 0, time.Now().Add(10*time.Second); waiting == 0; time.Sleep(10 * time.Millisecond) {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks l JOIN pg_class c ON c.oid = l.relation
			WHERE c.relname = 'campaigns' AND NOT l.granted`).Scan(&waiting); err != nil || time.Now().After(deadline) {
			t.Fatalf("the take never waited for the table: %v", err)
		}
	}
	stop()
	select {
	case <-done:
		t.Fatal("the loop left while the database still had its take")
	case <-time.After(300 * time.Millisecond):
	}
	if err := held.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the loop did not end after its take was through")
	}
	var status string
	var free bool
	if err := pool.QueryRow(ctx, "SELECT status, locked_until IS NULL FROM campaigns WHERE id = $1", id).Scan(&status, &free); err != nil {
		t.Fatal(err)
	}
	if status != campaign.Understanding || !free {
		t.Errorf("after the stop the campaign is %q, free %v; want it waiting for the next loop, held by nobody", status, free)
	}
	// The next loop has it at once.
	if view := prepared(t, pool, fakeWriter{plan: samplePlan()}, id); view.Status != campaign.Chosen {
		t.Errorf("the next loop: status %q (%s)", view.Status, view.Error)
	}
}
