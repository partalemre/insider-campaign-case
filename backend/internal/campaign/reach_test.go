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
	"campaign/internal/db/dbtest"
	"campaign/internal/llm"
)

// neighbours is eight people made up for the rules about a shared address.
// All said yes to both channels unless it says otherwise.
//
//	1, 2  the same phone, both in İstanbul: one SMS, to 1
//	3, 4  the same e-mail address, 4 refused e-mail: nothing goes to it
//	5, 6  the same phone, 6 lives in Ankara and refused SMS: nothing to 5 either
//	7     nobody shares anything with them
//	8     in İstanbul, said yes to nothing
func neighbours(t *testing.T) *pgxpool.Pool {
	t.Helper()
	yes := map[string]string{db.SMS: "granted", db.Email: "granted"}
	person := func(id int64, city, phone, email string, consents map[string]string) db.Person {
		return db.Person{ID: id, FirstName: "Kişi", City: city, BirthDate: time.Date(1990, 5, 17, 0, 0, 0, 0, time.UTC), Gender: "female",
			Phone: phone, Email: email, Consents: consents}
	}
	pool := dbtest.New(t)
	if err := db.SeedPeople(context.Background(), pool, noon, []db.Person{
		person(1, "İstanbul", "+905550000001", "bir@example.com", yes),
		person(2, "İstanbul", "+905550000001", "iki@example.com", yes),
		person(3, "İstanbul", "+905550000003", "ortak@example.com", yes),
		person(4, "İstanbul", "+905550000004", "ortak@example.com", map[string]string{db.SMS: "granted", db.Email: "refused"}),
		person(5, "İstanbul", "+905550000005", "bes@example.com", yes),
		person(6, "Ankara", "+905550000005", "alti@example.com", map[string]string{db.SMS: "refused", db.Email: "granted"}),
		person(7, "İstanbul", "+905550000007", "yedi@example.com", yes),
		person(8, "İstanbul", "+905550000008", "sekiz@example.com", map[string]string{}),
	}); err != nil {
		t.Fatal(err)
	}
	return pool
}

// planFor stores a campaign with this plan, as if the model had given it,
// and returns its view.
func planFor(t *testing.T, pool *pgxpool.Pool, brief string, rules ...llm.Rule) (int64, campaign.View) {
	t.Helper()
	id, err := campaign.Create(context.Background(), pool, brief)
	if err != nil {
		t.Fatal(err)
	}
	return id, prepared(t, pool, fakeWriter{plan: llm.Plan{Rules: rules}}, id)
}

var inIstanbul = llm.Rule{Kind: "city", Cities: []string{"İstanbul"}, Phrases: []string{"İstanbul'dakilere"}}

// One address gets one message, and none when somebody at it said no: also
// when that somebody is not in the audience. The count, the people behind
// the dots, the texts of one person and the queue all say the same.
func TestASharedAddressGetsOneMessageAndNoneAfterARefusal(t *testing.T) {
	ctx := context.Background()
	pool := neighbours(t)
	id, view := planFor(t, pool, "İstanbul'dakilere haber ver.", inIstanbul)
	want := campaign.Audience{Total: 8, Steps: []campaign.Step{{Rule: 1, Left: 7}}, Matching: 7,
		// 1 and 7 get both; 2 and 5 the e-mail only; 3 and 4 the SMS only; 8 nothing.
		Groups: campaign.Groups{Both: 2, SMSOnly: 2, EmailOnly: 2, Neither: 1}, SMS: 4, Email: 4,
		Shared: campaign.Channels{SMS: 2, Email: 1}}
	if view.Audience == nil || !reflect.DeepEqual(*view.Audience, want) {
		t.Fatalf("the audience is %+v, want %+v", view.Audience, want)
	}
	verdicts, err := campaign.Verdicts(ctx, pool, id, noon, campaign.MaxDots)
	if err != nil {
		t.Fatal(err)
	}
	why := map[int64][2]string{}
	for _, v := range verdicts {
		why[v.ID] = [2]string{v.WhySMS, v.WhyEmail}
	}
	if !reflect.DeepEqual(why, map[int64][2]string{
		1: {"", ""}, 2: {"shared", ""}, 3: {"", "shared_refused"}, 4: {"", "refused"},
		5: {"shared_refused", ""}, 6: {"refused", ""}, 7: {"", ""}, 8: {"no_consent", "no_consent"},
	}) {
		t.Errorf("why nobody gets a message, person by person: %v", why)
	}
	// The same reasons beside the texts of one person.
	for person, reasons := range why {
		texts, err := campaign.TextsFor(ctx, pool, id, person, noon)
		if err != nil || texts.SMS.Blocked != reasons[0] || texts.Email.Blocked != reasons[1] {
			t.Errorf("person %d: blocked %q and %q (%v), want %q", person, texts.SMS.Blocked, texts.Email.Blocked, err, reasons)
		}
	}

	view = written(t, pool, fakeWriter{plan: llm.Plan{Rules: []llm.Rule{inIstanbul}}}, id)
	if err := campaign.Approve(ctx, pool, id, campaign.Approval{Version: view.Version, SMS: 4, Email: 4}, noon); err != nil {
		t.Fatal(err)
	}
	// No address twice, and none of the closed ones.
	rows, _ := pool.Query(ctx, "SELECT channel || ' ' || address FROM messages ORDER BY 1")
	var queued []string
	for rows.Next() {
		var to string
		rows.Scan(&to)
		queued = append(queued, to)
	}
	if !reflect.DeepEqual(queued, []string{
		"email bes@example.com", "email bir@example.com", "email iki@example.com", "email yedi@example.com",
		"sms +905550000001", "sms +905550000003", "sms +905550000004", "sms +905550000007",
	}) {
		t.Errorf("the queue holds %q", queued)
	}
	if n := messages(t, pool, "channel = 'sms' AND customer_id = 2"); n != 0 {
		t.Errorf("the second holder of the phone got a message of their own")
	}
}

// "Sadece SMS": the other channel is not prepared at all. No text is
// written for it, nobody is counted on it and nothing is queued on it. A
// channel the model chose by itself is not a rule.
func TestACampaignOnOneChannelPreparesOnlyThatChannel(t *testing.T) {
	ctx := context.Background()
	pool := neighbours(t)
	only := llm.Rule{Kind: "channel", Channel: db.SMS, Phrases: []string{"Sadece SMS olsun"}}
	id, view := planFor(t, pool, "İstanbul'dakilere haber ver. Sadece SMS olsun.", inIstanbul, only)
	var row campaign.RuleView
	for _, rule := range view.Rules {
		if rule.Scope == "channel" {
			row = rule
		}
	}
	if row.Reading != "Yalnız SMS gönderilecek, e-posta hazırlanmayacak" || view.Audience.SMS != 4 || view.Audience.Email != 0 ||
		view.Audience.Groups != (campaign.Groups{SMSOnly: 4, Neither: 3}) || view.Audience.Shared.Email != 0 {
		t.Fatalf("the rule reads %q and the audience is %+v", row.Reading, view.Audience)
	}
	asked := &atomic.Int32{}
	view = written(t, pool, fakeWriter{plan: llm.Plan{Rules: []llm.Rule{inIstanbul, only}}, written: asked}, id)
	if len(view.Texts) != 1 || view.Texts[0].Channel != db.SMS || asked.Load() != 1 {
		t.Fatalf("%d texts were asked of the model and the view has %+v", asked.Load(), view.Texts)
	}
	texts, err := campaign.TextsFor(ctx, pool, id, 7, noon)
	if err != nil || texts.SMS.Blocked != "" || texts.Email.Blocked != "off" {
		t.Errorf("person 7: %+v (%v)", texts, err)
	}
	if err := campaign.Approve(ctx, pool, id, campaign.Approval{Version: view.Version, SMS: 4}, noon); err != nil {
		t.Fatal(err)
	}
	if sms, email := messages(t, pool, "channel = 'sms'"), messages(t, pool, "channel = 'email'"); sms != 4 || email != 0 {
		t.Errorf("%d SMS and %d e-mails were queued, want 4 and none", sms, email)
	}

	// A channel rule that cites no word of the marketer, or words that do
	// not name the channel, is dropped.
	for _, cited := range [][]string{nil, {"haber ver"}} {
		_, own := planFor(t, pool, "İstanbul'dakilere haber ver.", inIstanbul, llm.Rule{Kind: "channel", Channel: db.Email, Phrases: cited})
		if own.Audience.SMS != 4 || own.Audience.Email != 4 {
			t.Errorf("a channel the model chose by itself (citing %q) changed the audience: %+v", cited, own.Audience)
		}
	}
}

// The rules match somebody, and nobody of them can be sent a message: no
// text is written, and the reason is in the numbers the screen has.
func TestNothingIsWrittenWhenNobodyCanBeSentAMessage(t *testing.T) {
	ctx := context.Background()
	pool := neighbours(t)
	// Person 6 is the only one in Ankara and refused the SMS: on a campaign
	// for Ankara that sends SMS only there is nobody to send to.
	ankara := llm.Rule{Kind: "city", Cities: []string{"Ankara"}, Phrases: []string{"Ankara'dakilere"}}
	only := llm.Rule{Kind: "channel", Channel: db.SMS, Phrases: []string{"Sadece SMS olsun"}}
	id, view := planFor(t, pool, "Ankara'dakilere haber ver. Sadece SMS olsun.", ankara, only)
	if view.Status != campaign.Chosen || view.Audience.Matching != 1 || view.Audience.SMS+view.Audience.Email != 0 {
		t.Fatalf("status %q, audience %+v", view.Status, view.Audience)
	}
	if err := campaign.StartWriting(ctx, pool, id, noon); !errors.Is(err, campaign.ErrUnreachable) {
		t.Fatalf("asking for the texts: %v, want ErrUnreachable", err)
	}
	if view, _ = campaign.Load(ctx, pool, id, noon); view.Status != campaign.Chosen || len(view.Texts) != 0 {
		t.Errorf("status %q with %d texts", view.Status, len(view.Texts))
	}
}

// A record dated after today (a clock that was wrong, an order entered
// ahead) is nothing the customer has done: it counts in no period, and the
// person is not shown as having bought. In the demo such an order was
// counted.
func TestAnEventDatedAfterTodayCountsNowhere(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	bought := func(period llm.Period, negated bool) []campaign.Rule {
		plan, err := campaign.Build("alışveriş yapanlara", llm.Plan{Rules: []llm.Rule{
			{Kind: "event", Event: db.Purchase, Period: period, Negated: negated, Phrases: []string{"alışveriş"}}}}, nil, cities)
		if err != nil {
			t.Fatal(err)
		}
		return plan.Rules
	}
	spent := []campaign.Rule{{Kind: campaign.KindSpend, Period: &campaign.Period{AllTime: true}, MinTotal: 1}}
	top := []campaign.Rule{{Kind: campaign.KindTop, By: "spend", People: 1, Period: &campaign.Period{AllTime: true}}}
	rules := map[string][]campaign.Rule{
		"the last 30 days": bought(last(30), false), "ever": bought(llm.Period{AllTime: true}, false), "never": bought(llm.Period{AllTime: true}, true),
		"spent anything": spent, "spent most": top,
	}
	count := func() map[string]int {
		counts := map[string]int{}
		for name, rule := range rules {
			audience, err := campaign.Count(ctx, pool, rule, noon)
			if err != nil {
				t.Fatal(err)
			}
			counts[name] = audience.Matching
		}
		return counts
	}
	people := func() campaign.People {
		all, err := campaign.ListPeople(ctx, pool, noon, campaign.MaxDots)
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	before, beforePeople := count(), people()
	// Every customer gets an order of a million TL, dated tomorrow and next week.
	if _, err := pool.Exec(ctx, `INSERT INTO customer_events (customer_id, kind, occurred_at, category, amount)
		SELECT c.id, 'purchase', $1::timestamptz + d * interval '1 day', 'elbise', 1000000 FROM customers c, (VALUES (1), (7)) AS days(d)`,
		db.DayStart(noon, 0).Add(12*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if after := count(); !reflect.DeepEqual(after, before) {
		t.Errorf("with orders dated after today the rules match %v, before them %v", after, before)
	}
	if after := people(); !reflect.DeepEqual(after, beforePeople) {
		t.Errorf("the people behind the dots changed with orders dated after today")
	}
}
