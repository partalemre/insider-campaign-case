package campaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/db/dbtest"
	"campaign/internal/llm"
)

const sampleBrief = "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

// samplePlan is what a model should return for the sample brief.
func samplePlan() llm.Plan {
	return llm.Plan{Rules: []llm.Rule{
		{Kind: "event", Event: "cart_add", Days: 30, Phrases: []string{"Son 30 günde", "sepetine ürün ekleyip"}},
		{Kind: "event", Event: "purchase", Negated: true, Days: 30, Phrases: []string{"Son 30 günde", "alışveriş yapmayan"}},
		{Kind: "city", City: "İstanbul", Phrases: []string{"İstanbul'daki kullanıcılara"}},
		{Kind: "topic", Phrases: []string{"%30 indirim hatırlatması"}},
		{Kind: "tone", Phrases: []string{"Samimi ama kısa olsun."}},
	}}
}

var cities = map[string]bool{"İstanbul": true, "Ankara": true}

// noon is a fixed "now" for tests: the day the test data is installed.
var noon = time.Date(2026, 12, 30, 12, 0, 0, 0, db.Istanbul)

func TestThePlanIsTheBriefInPiecesTiedToTheirRules(t *testing.T) {
	plan, err := campaign.Build(sampleBrief, samplePlan(), cities)
	if err != nil {
		t.Fatal(err)
	}
	var joined strings.Builder
	tied := map[string][]int{}
	for _, part := range plan.Parts {
		joined.WriteString(part.Text)
		if len(part.Rules) > 0 {
			tied[part.Text] = part.Rules
		}
	}
	if joined.String() != sampleBrief {
		t.Errorf("the pieces joined are %q, want the brief itself", joined.String())
	}
	// "Son 30 günde" belongs to the cart rule and to the purchase rule.
	if got, _ := json.Marshal(tied); string(got) != `{"%30 indirim hatırlatması":[4],"Samimi ama kısa olsun.":[5],"Son 30 günde":[1,2],"alışveriş yapmayan":[2],"sepetine ürün ekleyip":[1],"İstanbul'daki kullanıcılara":[3]}` {
		t.Errorf("pieces tied to rules: %s", got)
	}
	if len(plan.Questions) != 0 {
		t.Errorf("questions: %v, want none", plan.Questions)
	}
}

func TestAPlanThatDoesNotFitTheBriefIsRefusedOrAsked(t *testing.T) {
	change := func(edit func(*llm.Plan)) llm.Plan {
		plan := samplePlan()
		edit(&plan)
		return plan
	}
	for name, raw := range map[string]llm.Plan{
		"a phrase that is not in the brief": change(func(p *llm.Plan) { p.Rules[0].Phrases = []string{"Son 30 günde", "sepetine urun ekleyip"} }),
		"an unknown kind":                   change(func(p *llm.Plan) { p.Rules[0].Kind = "sql" }),
		"an unknown event":                  change(func(p *llm.Plan) { p.Rules[0].Event = "DROP TABLE customers" }),
		"no days":                           change(func(p *llm.Plan) { p.Rules[0].Days = 0 }),
		"a rule with no phrase":             change(func(p *llm.Plan) { p.Rules[2].Phrases = nil }),
		"a question about words not in it":  change(func(p *llm.Plan) { p.Questions = []llm.Question{{Phrase: "VIP", Question: "Kim?"}} }),
	} {
		if _, err := campaign.Build(sampleBrief, raw, cities); err == nil {
			t.Errorf("%s: the plan was accepted", name)
		}
	}

	// A city that is not in the data is not guessed at: it is asked.
	plan, err := campaign.Build(sampleBrief, samplePlan(), map[string]bool{"Ankara": true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Questions) != 1 || len(plan.Rules) != 4 {
		t.Errorf("unknown city: %d questions and %d rules, want 1 question and the 4 other rules", len(plan.Questions), len(plan.Rules))
	}

	// With no rule that says who, the message would go to everyone: asked.
	onlyMessage := llm.Plan{Rules: samplePlan().Rules[3:]}
	plan, err = campaign.Build(sampleBrief, onlyMessage, cities)
	if err != nil || len(plan.Questions) != 1 {
		t.Errorf("no audience rule: questions %v, err %v, want one question", plan.Questions, err)
	}
}

// "ve" also stands inside "alışveriş". The question is about the word that
// stands alone, not about those two letters of an earlier phrase.
func TestAPhraseIsPlacedWhereItIsFree(t *testing.T) {
	brief := "Son 30 günde alışveriş yapmayan ve İstanbul'daki kullanıcılara haber ver."
	plan, err := campaign.Build(brief, llm.Plan{
		Rules: []llm.Rule{
			{Kind: "event", Event: "purchase", Negated: true, Days: 30, Phrases: []string{"Son 30 günde", "alışveriş yapmayan"}},
			{Kind: "city", City: "İstanbul", Phrases: []string{"İstanbul'daki kullanıcılara"}},
		},
		Questions: []llm.Question{{Phrase: "ve", Question: "Ve ne?"}},
	}, cities)
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	var joined strings.Builder
	for _, part := range plan.Parts {
		joined.WriteString(part.Text)
		if part.Question > 0 {
			asked = append(asked, part.Text)
		}
	}
	if joined.String() != brief || len(asked) != 1 || asked[0] != "ve" || !strings.Contains(joined.String(), "yapmayan ve İstanbul") {
		t.Errorf("asked parts %q, joined %q", asked, joined.String())
	}
}

// A model may tie the same words to two rules through two phrases that share
// them. Both phrases are in the brief, so the plan is good: the shared words
// become a piece of their own that belongs to both rules.
func TestPhrasesThatShareWordsAreBothPlaced(t *testing.T) {
	brief := "Son 1 ayda hiç alışveriş yapmayan ve daha önce de sadece 1 kere alışveriş yapmış olanlara özel bir indirim bir şey yapalım ki gelsinler."
	plan, err := campaign.Build(brief, llm.Plan{Rules: []llm.Rule{
		{Kind: "event", Event: "purchase", Negated: true, Days: 30, Phrases: []string{"Son 1 ayda", "hiç alışveriş yapmayan"}},
		{Kind: "topic", Phrases: []string{"özel bir indirim"}},
		{Kind: "tone", Phrases: []string{"indirim bir şey", "yapalım ki gelsinler"}},
	}}, cities)
	if err != nil {
		t.Fatal(err)
	}
	var joined, tied strings.Builder
	for _, part := range plan.Parts {
		joined.WriteString(part.Text)
		if len(part.Rules) > 0 {
			fmt.Fprintf(&tied, "%q%v ", part.Text, part.Rules)
		}
	}
	if joined.String() != brief {
		t.Errorf("the pieces joined are %q, want the brief itself", joined.String())
	}
	if want := `"Son 1 ayda"[1] "hiç alışveriş yapmayan"[1] "özel bir "[2] "indirim"[2 3] " bir şey"[3] "yapalım ki gelsinler"[3] `; tied.String() != want {
		t.Errorf("pieces tied to rules:\n got %s\nwant %s", tied.String(), want)
	}
}

// witnessed is a database with only the ten hand-written people.
func witnessed(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	if err := db.SeedPeople(context.Background(), pool, noon, db.People()[:10]); err != nil {
		t.Fatal(err)
	}
	return pool
}

func audienceRules(t *testing.T) []campaign.Rule {
	t.Helper()
	plan, err := campaign.Build(sampleBrief, samplePlan(), cities)
	if err != nil {
		t.Fatal(err)
	}
	return plan.Rules
}

func TestWhoTheSampleBriefReaches(t *testing.T) {
	pool := witnessed(t)
	// 1 to 7 match (7 added to the cart exactly 30 days ago). 8 did it 31
	// days ago, 9 bought afterwards, 10 lives in Ankara.
	// SMS: 2 refused and 3 has no consent record. E-mail: only 3 is out.
	want := campaign.Audience{Matching: 7, SMS: 5, Email: 6}
	for name, now := range map[string]time.Time{
		"at noon":            noon,
		"five past midnight": time.Date(2026, 12, 30, 0, 5, 0, 0, db.Istanbul),
		"five to midnight":   time.Date(2026, 12, 30, 23, 55, 0, 0, db.Istanbul),
	} {
		got, err := campaign.Count(context.Background(), pool, audienceRules(t), now)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}

// The numbers the query gives for the whole seed are the numbers a plain
// loop over the same people gives.
func TestTheQueryAgreesWithAPlainCountOverTheWholeSeed(t *testing.T) {
	pool := dbtest.New(t)
	if err := db.Seed(context.Background(), pool, noon); err != nil {
		t.Fatal(err)
	}
	var want campaign.Audience
	for _, p := range db.People() {
		cart, bought := false, false
		for _, e := range p.Events {
			cart = cart || (e.Kind == db.CartAdd && e.DaysAgo <= 30)
			bought = bought || (e.Kind == db.Purchase && e.DaysAgo <= 30)
		}
		if !cart || bought || p.City != "İstanbul" {
			continue
		}
		want.Matching++
		if p.Phone != "" && p.Consents[db.SMS] == "granted" {
			want.SMS++
		}
		if p.Email != "" && p.Consents[db.Email] == "granted" {
			want.Email++
		}
	}
	got, err := campaign.Count(context.Background(), pool, audienceRules(t), noon)
	if err != nil {
		t.Fatal(err)
	}
	if got != want || want.SMS == 0 {
		t.Errorf("the query says %+v, the plain count says %+v", got, want)
	}
	t.Logf("the sample brief on the whole seed: %+v", got)
}

// fakeWriter answers like a model, without one.
type fakeWriter struct {
	plan    llm.Plan
	planErr error
	// pause is called in the middle of a text, when part of it has arrived.
	pause func()
}

func (f fakeWriter) Plan(ctx context.Context, brief string) (llm.Plan, string, error) {
	return f.plan, "fake-model", f.planErr
}

func (f fakeWriter) Write(ctx context.Context, channel, brief string, onText func(llm.Text)) (llm.Text, string, error) {
	text := llm.Text{Body: "Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor."}
	if channel == db.Email {
		text.Subject = "Sepetin seni bekliyor"
	}
	onText(llm.Text{Subject: text.Subject, Body: "Merhaba"})
	if f.pause != nil {
		f.pause()
	}
	return text, "fake-model", nil
}

// prepared runs the preparing loop until the campaign reaches a state that
// waits for a person, and returns its view.
func prepared(t *testing.T, pool *pgxpool.Pool, writer campaign.Writer, id int64) campaign.View {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { campaign.PrepareLoop(ctx, pool, writer); close(done) }()
	defer func() { stop(); <-done }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		view, err := campaign.Load(context.Background(), pool, id, noon)
		if err != nil {
			t.Fatal(err)
		}
		if view.Status != campaign.Understanding && view.Status != campaign.Writing {
			return view
		}
		if time.Now().After(deadline) {
			t.Fatalf("the campaign is still %q after 10 seconds", view.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func newCampaign(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	id, err := campaign.Create(context.Background(), pool, sampleBrief)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestACampaignIsPreparedUpToTheApproval(t *testing.T) {
	pool := witnessed(t)
	view := prepared(t, pool, fakeWriter{plan: samplePlan()}, newCampaign(t, pool))
	if view.Status != campaign.Ready || view.WrittenBy != "fake-model" {
		t.Fatalf("status %q written by %q (%s), want ready by fake-model", view.Status, view.WrittenBy, view.Error)
	}
	if view.Audience == nil || *view.Audience != (campaign.Audience{Matching: 7, SMS: 5, Email: 6}) {
		t.Errorf("audience %+v", view.Audience)
	}
	if len(view.Texts) != 2 || view.Texts[0].Channel != db.SMS || view.Texts[0].Status != "ready" ||
		view.Texts[1].Subject != "Sepetin seni bekliyor" || view.Texts[1].WrittenBy != "fake-model" {
		t.Errorf("texts %+v", view.Texts)
	}
	if len(view.Rules) != 5 || view.Rules[1] != (campaign.RuleView{Scope: "audience", Reading: "Son 30 günde hiç sipariş vermedi"}) {
		t.Errorf("rules %+v", view.Rules)
	}
}

func TestWhatIsNotUnderstoodIsAskedAndNothingIsWritten(t *testing.T) {
	pool := witnessed(t)
	plan := samplePlan()
	plan.Rules = plan.Rules[3:]
	plan.Questions = []llm.Question{{Phrase: "İstanbul'daki kullanıcılara", Question: "Hangi kullanıcılar?"}}
	view := prepared(t, pool, fakeWriter{plan: plan}, newCampaign(t, pool))
	if view.Status != campaign.Asking || len(view.Texts) != 0 || view.Audience != nil || view.Questions[0] != "Hangi kullanıcılar?" {
		t.Errorf("status %q, %d texts, audience %v, questions %v; want asking with no text and no audience", view.Status, len(view.Texts), view.Audience, view.Questions)
	}
}

func TestAnAnswerThatCannotBeTrustedFailsTheCampaign(t *testing.T) {
	pool := witnessed(t)
	plan := samplePlan()
	plan.Rules[0].Phrases = []string{"bu söz istekte yok"}
	for name, writer := range map[string]fakeWriter{
		"a plan that does not fit the brief": {plan: plan},
		"a model that does not answer":       {planErr: errors.New("connection refused")},
	} {
		view := prepared(t, pool, writer, newCampaign(t, pool))
		if view.Status != campaign.Failed || view.Error == "" || len(view.Texts) != 0 {
			t.Errorf("%s: status %q, error %q, %d texts; want failed with a reason and no text", name, view.Status, view.Error, len(view.Texts))
		}
	}
}

// The server stopped in the middle of a text. Its hold on the campaign has
// run out; the campaign must not stay "writing".
func TestACampaignLeftInTheMiddleOfWritingIsFinished(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	id := newCampaign(t, pool)

	// A first server gets as far as half of the SMS and then never returns.
	stuck, release := make(chan struct{}), make(chan struct{})
	firstCtx, stopFirst := context.WithCancel(ctx)
	go campaign.PrepareLoop(firstCtx, pool, fakeWriter{plan: samplePlan(), pause: func() {
		select {
		case stuck <- struct{}{}:
		default:
		}
		<-release
	}})
	<-stuck
	stopFirst()
	defer close(release)
	var status, body string
	pool.QueryRow(ctx, "SELECT c.status, t.body FROM campaigns c JOIN texts t ON t.campaign_id = c.id WHERE c.id = $1 AND t.channel = 'sms'", id).Scan(&status, &body)
	if status != campaign.Writing || body != "Merhaba" {
		t.Fatalf("before the restart: status %q, SMS so far %q; want writing with the first piece stored", status, body)
	}
	// Time passes: the hold of the stopped server runs out.
	if _, err := pool.Exec(ctx, "UPDATE campaigns SET locked_until = now() - interval '1 second' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}

	view := prepared(t, pool, fakeWriter{plan: samplePlan()}, id)
	if view.Status != campaign.Ready || view.Texts[0].Status != "ready" || view.Texts[1].Status != "ready" {
		t.Errorf("after the restart: status %q, texts %+v", view.Status, view.Texts)
	}
}

// ready is a campaign that waits for approval, over the ten witnesses.
func ready(t *testing.T) (*pgxpool.Pool, int64) {
	t.Helper()
	pool := witnessed(t)
	id := newCampaign(t, pool)
	if view := prepared(t, pool, fakeWriter{plan: samplePlan()}, id); view.Status != campaign.Ready {
		t.Fatalf("status %q: %s", view.Status, view.Error)
	}
	return pool, id
}

func messages(t *testing.T, pool *pgxpool.Pool, where string) (count int) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM messages m WHERE "+where).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

var seen = campaign.Approval{Version: 1, SMS: 5, Email: 6}

func TestApprovingWritesOneMessageForEveryoneWhoMayGetOne(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	if err := campaign.Approve(ctx, pool, id, seen, noon); err != nil {
		t.Fatal(err)
	}
	view, _ := campaign.Load(ctx, pool, id, noon)
	if view.Status != campaign.Sending || view.Sending == nil ||
		view.Sending.SMS != (campaign.Counts{Queued: 5, Total: 5}) || view.Sending.Email != (campaign.Counts{Queued: 6, Total: 6}) {
		t.Fatalf("status %q, sending %+v", view.Status, view.Sending)
	}
	// Nobody without a granted consent on that channel got a message.
	if n := messages(t, pool, `NOT EXISTS (SELECT 1 FROM consents k WHERE k.customer_id = m.customer_id AND k.channel = m.channel AND k.status = 'granted')`); n != 0 {
		t.Errorf("%d messages to people who did not consent", n)
	}
	// 2 refused SMS, 3 has no record at all.
	if n := messages(t, pool, "(m.customer_id = 2 AND m.channel = 'sms') OR m.customer_id = 3"); n != 0 {
		t.Errorf("%d messages to the two witnesses without consent", n)
	}
	// Each message keeps what was approved: the text, the name, the address.
	var name *string
	var address, body string
	pool.QueryRow(ctx, `SELECT m.first_name, m.address, t.body FROM messages m JOIN texts t ON t.id = m.text_id
		WHERE m.customer_id = 4 AND m.channel = 'sms'`).Scan(&name, &address, &body)
	if name != nil || address != "+905550000004" || !strings.HasPrefix(body, "Merhaba {{first_name}}") {
		t.Errorf("the nameless witness: name %v, address %q, text %q", name, address, body)
	}
}

func TestApprovingWritesNothingWhenWhatWasSeenIsNoLongerTrue(t *testing.T) {
	ctx := context.Background()
	for name, stale := range map[string]campaign.Approval{
		"another version":      {Version: 2, SMS: 5, Email: 6},
		"another SMS count":    {Version: 1, SMS: 4, Email: 6},
		"another e-mail count": {Version: 1, SMS: 5, Email: 7},
	} {
		pool, id := ready(t)
		if err := campaign.Approve(ctx, pool, id, stale, noon); !errors.Is(err, campaign.ErrChanged) {
			t.Errorf("%s: err %v, want ErrChanged", name, err)
		}
		view, _ := campaign.Load(ctx, pool, id, noon)
		if n := messages(t, pool, "true"); n != 0 || view.Status != campaign.Ready {
			t.Errorf("%s: %d messages written and status %q; want none and still ready", name, n, view.Status)
		}
	}

	// Somebody withdrew consent between the look and the click.
	pool, id := ready(t)
	if _, err := pool.Exec(ctx, "UPDATE consents SET status = 'refused' WHERE customer_id = 1 AND channel = 'sms'"); err != nil {
		t.Fatal(err)
	}
	if err := campaign.Approve(ctx, pool, id, seen, noon); !errors.Is(err, campaign.ErrChanged) || messages(t, pool, "true") != 0 {
		t.Errorf("a consent withdrawn before the click: err %v, %d messages; want ErrChanged and none", err, messages(t, pool, "true"))
	}
}

// Without this a campaign for nobody was approved and became "done" at once.
func TestACampaignThatReachesNobodyIsNotApproved(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	// The rules still match the same people, but none of them may be messaged.
	if _, err := pool.Exec(ctx, "UPDATE consents SET status = 'refused'"); err != nil {
		t.Fatal(err)
	}
	view, _ := campaign.Load(ctx, pool, id, noon)
	if view.Audience == nil || view.Audience.Matching == 0 || view.Audience.SMS != 0 || view.Audience.Email != 0 {
		t.Fatalf("audience %+v, want people who match and nobody to message", view.Audience)
	}
	for name, seen := range map[string]campaign.Approval{
		"the zeros on the screen": {Version: 1},
		"the numbers from before": seen,
	} {
		if err := campaign.Approve(ctx, pool, id, seen, noon); !errors.Is(err, campaign.ErrNobody) {
			t.Errorf("%s: err %v, want ErrNobody", name, err)
		}
	}
	view, _ = campaign.Load(ctx, pool, id, noon)
	if n := messages(t, pool, "true"); n != 0 || view.Status != campaign.Ready {
		t.Errorf("%d messages written and status %q; want none and still ready", n, view.Status)
	}
}

func TestTheSameApprovalManyTimesWritesTheMessagesOnce(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	var wait sync.WaitGroup
	errs := make(chan error, 20)
	for range 20 {
		wait.Add(1)
		go func() { defer wait.Done(); errs <- campaign.Approve(ctx, pool, id, seen, noon) }()
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("an approval failed: %v", err)
		}
	}
	if n := messages(t, pool, "true"); n != 11 {
		t.Errorf("%d messages after 20 approvals at once, want 11", n)
	}
	// The database itself refuses a second message to the same person.
	_, err := pool.Exec(ctx, `INSERT INTO messages (campaign_id, campaign_version, customer_id, channel, text_id, address)
		SELECT campaign_id, campaign_version, customer_id, channel, text_id, address FROM messages LIMIT 1`)
	if err == nil || !strings.Contains(err.Error(), "messages_campaign_id_customer_id_channel_key") {
		t.Errorf("a second message for the same person and channel: %v, want the unique constraint to refuse it", err)
	}
}
