package campaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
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
		{Kind: "event", Event: "cart_add", Period: last(30), Phrases: []string{"Son 30 günde", "sepetine ürün ekleyip"}},
		{Kind: "event", Event: "purchase", Negated: true, Period: last(30), Phrases: []string{"Son 30 günde", "alışveriş yapmayan"}},
		{Kind: "city", Cities: []string{"İstanbul"}, Phrases: []string{"İstanbul'daki kullanıcılara"}},
		{Kind: "offer", Percent: 30, Text: "%30 indirim", Phrases: []string{"%30 indirim hatırlatması"}},
		{Kind: "tone", Phrases: []string{"Samimi ama kısa olsun."}},
	}}
}

var cities = map[string]bool{"İstanbul": true, "Ankara": true}

// last is the period "the last N days".
func last(days int) llm.Period { return llm.Period{FromDaysAgo: days} }

// noon is a fixed "now" for tests: the day the test data is installed.
var noon = time.Date(2026, 12, 30, 12, 0, 0, 0, db.Istanbul)

func clock() time.Time { return noon }

func TestThePlanIsTheBriefInPiecesTiedToTheirRules(t *testing.T) {
	plan, err := campaign.Build(sampleBrief, samplePlan(), nil, cities)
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
		"a period before the records":       change(func(p *llm.Plan) { p.Rules[0].Period = last(100000) }),
		"fewer times than none":             change(func(p *llm.Plan) { p.Rules[0].MinCount = -1 }),
		"an unknown gender": change(func(p *llm.Plan) {
			p.Rules[2] = llm.Rule{Kind: "gender", Gender: "x' OR 1=1", Phrases: p.Rules[2].Phrases}
		}),
		"an age with no limit at all": change(func(p *llm.Plan) { p.Rules[2] = llm.Rule{Kind: "age", Phrases: p.Rules[2].Phrases} }),
		"an unknown birthday":         change(func(p *llm.Plan) { p.Rules[2] = llm.Rule{Kind: "birthday", When: "soon", Phrases: p.Rules[2].Phrases} }),
		"a promise of nothing":        change(func(p *llm.Plan) { p.Rules[3] = llm.Rule{Kind: "offer", Phrases: p.Rules[3].Phrases} }),
		"an unknown kind of question": change(func(p *llm.Plan) { p.Questions = []llm.Question{{Kind: "why", Question: "Neden?"}} }),
	} {
		if _, err := campaign.Build(sampleBrief, raw, nil, cities); err == nil {
			t.Errorf("%s: the plan was accepted", name)
		}
	}

	// A city nobody lives in is not counted, and the screen is told so: the
	// rule then matches nobody, which the audience step shows.
	plan, err := campaign.Build(sampleBrief, samplePlan(), nil, map[string]bool{"Ankara": true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Questions) != 0 || len(plan.Rules) != 5 || len(plan.Rules[2].Cities) != 0 || len(plan.Unused) != 1 ||
		plan.Unused[0].Why != "Kayıtlarda İstanbul şehrinde müşteri yok; sayılmadı." {
		t.Errorf("unknown city: %d questions, rules %+v, unused %+v; want the city rule with no city and one note", len(plan.Questions), plan.Rules, plan.Unused)
	}

	// With no rule that says who, the backend asks, with ready answers.
	onlyMessage := llm.Plan{Rules: samplePlan().Rules[3:]}
	plan, err = campaign.Build(sampleBrief, onlyMessage, nil, cities)
	if err != nil || len(plan.Questions) != 1 || !reflect.DeepEqual(plan.Questions[0], campaign.WhoQuestion) {
		t.Errorf("no audience rule: questions %v, err %v, want the question who it is for", plan.Questions, err)
	}
}

func TestAPhraseIsPlacedWhereItIsFree(t *testing.T) {
	brief := "Son 30 günde alışveriş yapmayan ve İstanbul'daki kullanıcılara haber ver."
	plan, err := campaign.Build(brief, llm.Plan{
		Rules: []llm.Rule{
			{Kind: "event", Event: "purchase", Negated: true, Period: last(30), Phrases: []string{"Son 30 günde", "alışveriş yapmayan"}},
			{Kind: "city", Cities: []string{"İstanbul"}, Phrases: []string{"İstanbul'daki kullanıcılara"}},
		},
		Questions: []llm.Question{{Kind: "missing", Phrase: "ve", Question: "Ve ne?"}},
	}, nil, cities)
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
		{Kind: "event", Event: "purchase", Negated: true, Period: last(30), Phrases: []string{"Son 1 ayda", "hiç alışveriş yapmayan"}},
		{Kind: "topic", Phrases: []string{"özel bir indirim"}},
		{Kind: "tone", Phrases: []string{"indirim bir şey", "yapalım ki gelsinler"}},
	}}, nil, cities)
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
// reachedPlainly says, by a plain look at the people, why each of them gets
// no message of a campaign on a channel ("" when they get one): the rule
// that from asks in SQL, written a second time without it. fits is who the
// rules match; only is the one channel of the campaign, "" for both.
func reachedPlainly(people []db.Person, fits map[int64]bool, only string) map[string]map[int64]string {
	why := map[string]map[int64]string{db.SMS: {}, db.Email: {}}
	for _, channel := range []string{db.SMS, db.Email} {
		address := func(p db.Person) string {
			if channel == db.SMS {
				return p.Phone
			}
			return p.Email
		}
		refused, taken := map[string]int64{}, map[string]bool{}
		for _, p := range people {
			if p.Consents[channel] == "refused" && address(p) != "" {
				refused[address(p)] = p.ID
			}
		}
		for _, p := range people { // in the order of their numbers
			switch at := address(p); {
			case only != "" && only != channel:
				why[channel][p.ID] = "off"
			case p.Consents[channel] == "refused":
				why[channel][p.ID] = "refused"
			case p.Consents[channel] != "granted":
				why[channel][p.ID] = "no_consent"
			case at == "":
				why[channel][p.ID] = "no_address"
			case refused[at] != 0:
				why[channel][p.ID] = "shared_refused"
			case fits[p.ID] && taken[at]:
				why[channel][p.ID] = "shared"
			case fits[p.ID]:
				taken[at] = true
			}
		}
	}
	return why
}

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
	plan, err := campaign.Build(sampleBrief, samplePlan(), nil, cities)
	if err != nil {
		t.Fatal(err)
	}
	return plan.Rules
}

// witnessAudience is what the sample brief gives over the ten witnesses.
var witnessAudience = campaign.Audience{
	Total: 10, Steps: []campaign.Step{{Rule: 1, Left: 9}, {Rule: 2, Left: 8}, {Rule: 3, Left: 7}},
	// One of the seven shares a phone with a witness who refused the SMS:
	// nothing goes to that number.
	Matching: 7, Groups: campaign.Groups{Both: 4, EmailOnly: 2, Neither: 1}, SMS: 4, Email: 6, Shared: campaign.Channels{SMS: 1},
}

func TestWhoTheSampleBriefReaches(t *testing.T) {
	pool := witnessed(t)
	// 1 to 7 match (7 added to the cart exactly 30 days ago). 8 did it 31
	// days ago, 9 bought afterwards, 10 lives in Ankara.
	// SMS: 2 refused and 3 has no consent record. E-mail: only 3 is out.
	// The funnel: 9 of the 10 are left after the cart rule, 8 after the
	// purchase rule, 7 after the city. Of the 7, five may get both, 2 only
	// the e-mail and 3 nothing.
	want := witnessAudience
	for name, now := range map[string]time.Time{
		"at noon":            noon,
		"five past midnight": time.Date(2026, 12, 30, 0, 5, 0, 0, db.Istanbul),
		"five to midnight":   time.Date(2026, 12, 30, 23, 55, 0, 0, db.Istanbul),
	} {
		got, err := campaign.Count(context.Background(), pool, audienceRules(t), now)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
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
	want := campaign.Audience{Steps: []campaign.Step{{Rule: 1}, {Rule: 2}, {Rule: 3}}}
	fits := map[int64]bool{}
	for _, p := range db.People() {
		cart, bought := false, false
		for _, e := range p.Events {
			cart = cart || (e.Kind == db.CartAdd && e.DaysAgo <= 30)
			bought = bought || (e.Kind == db.Purchase && e.DaysAgo <= 30)
		}
		fits[p.ID] = cart && !bought && p.City == "İstanbul"
	}
	reached := reachedPlainly(db.People(), fits, "")
	for _, p := range db.People() {
		cart, bought := false, false
		for _, e := range p.Events {
			cart = cart || (e.Kind == db.CartAdd && e.DaysAgo <= 30)
			bought = bought || (e.Kind == db.Purchase && e.DaysAgo <= 30)
		}
		want.Total++
		// A person is left after a rule when they fit it and every rule before it.
		for i, fits := range []bool{cart, cart && !bought, cart && !bought && p.City == "İstanbul"} {
			if fits {
				want.Steps[i].Left++
			}
		}
		if !cart || bought || p.City != "İstanbul" {
			continue
		}
		want.Matching++
		sms, email := reached[db.SMS][p.ID] == "", reached[db.Email][p.ID] == ""
		if strings.HasPrefix(reached[db.SMS][p.ID], "shared") {
			want.Shared.SMS++
		}
		if strings.HasPrefix(reached[db.Email][p.ID], "shared") {
			want.Shared.Email++
		}
		switch {
		case sms && email:
			want.Groups.Both++
		case sms:
			want.Groups.SMSOnly++
		case email:
			want.Groups.EmailOnly++
		default:
			want.Groups.Neither++
		}
		if sms {
			want.SMS++
		}
		if email {
			want.Email++
		}
	}
	got, err := campaign.Count(context.Background(), pool, audienceRules(t), noon)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) || want.SMS == 0 {
		t.Errorf("the query says %+v, the plain count says %+v", got, want)
	}
	// The four groups are everyone who matches, and nobody twice.
	if g := got.Groups; g.Both+g.SMSOnly+g.EmailOnly+g.Neither != got.Matching ||
		g.Both+g.SMSOnly != got.SMS || g.Both+g.EmailOnly != got.Email || got.Steps[2].Left != got.Matching {
		t.Errorf("the groups %+v do not add up to %+v", g, got)
	}
	t.Logf("the sample brief on the whole seed: %+v", got)
}

// The dots the screen draws are people, and the numbers beside them come
// from another query. Counted one by one, the people give the same numbers.
func TestThePeopleBehindTheDotsAddUpToTheNumbers(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	if err := db.Seed(ctx, pool, noon); err != nil {
		t.Fatal(err)
	}
	id := newCampaign(t, pool)
	if view := written(t, pool, fakeWriter{plan: samplePlan()}, id); view.Status != campaign.Ready {
		t.Fatalf("status %q: %s", view.Status, view.Error)
	}
	want, err := campaign.Count(ctx, pool, audienceRules(t), noon)
	if err != nil {
		t.Fatal(err)
	}
	people, err := campaign.ListPeople(ctx, pool, noon, campaign.MaxDots)
	if err != nil {
		t.Fatal(err)
	}
	verdicts, err := campaign.Verdicts(ctx, pool, id, noon, campaign.MaxDots)
	if err != nil {
		t.Fatal(err)
	}
	if people.Total != db.PeopleCount || people.PerDot != 1 || len(people.People) != db.PeopleCount || len(verdicts) != db.PeopleCount {
		t.Fatalf("%d people in %d dots of %d each, %d verdicts", people.Total, len(people.People), people.PerDot, len(verdicts))
	}
	got := campaign.Audience{Total: len(verdicts), Steps: []campaign.Step{{Rule: 1}, {Rule: 2}, {Rule: 3}}}
	seed := db.People()
	for i, v := range verdicts {
		p := people.People[i]
		if p.ID != v.ID {
			t.Fatalf("dot %d is person %d, its verdict is about person %d", i, p.ID, v.ID)
		}
		for n := range got.Steps {
			if first := firstFailed(v); first == 0 || first > got.Steps[n].Rule {
				got.Steps[n].Left++
			}
		}
		// Every rule the person does not fit is named, not only the first:
		// the same rules a plain look at the seed's person gives.
		seeded, cart, bought := seed[i], false, false
		for _, e := range seeded.Events {
			cart = cart || (e.Kind == db.CartAdd && e.DaysAgo <= 30)
			bought = bought || (e.Kind == db.Purchase && e.DaysAgo <= 30)
		}
		fails := []int{}
		for n, fits := range []bool{cart, !bought, seeded.City == "İstanbul"} {
			if !fits {
				fails = append(fails, n+1)
			}
		}
		if !reflect.DeepEqual(v.Failed, fails) {
			t.Fatalf("person %d: the rules they do not fit are %v, a plain look says %v", v.ID, v.Failed, fails)
		}
		if len(v.Failed) != 0 {
			continue
		}
		got.Matching++
		// What the campaign sends them is said beside the person, with the reason.
		sms, email := v.WhySMS == "", v.WhyEmail == ""
		if strings.HasPrefix(v.WhySMS, "shared") {
			got.Shared.SMS++
		}
		if strings.HasPrefix(v.WhyEmail, "shared") {
			got.Shared.Email++
		}
		switch {
		case sms && email:
			got.Groups.Both++
		case sms:
			got.Groups.SMSOnly++
		case email:
			got.Groups.EmailOnly++
		default:
			got.Groups.Neither++
		}
	}
	got.SMS, got.Email = got.Groups.Both+got.Groups.SMSOnly, got.Groups.Both+got.Groups.EmailOnly
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the people one by one give %+v, the numbers on the screen are %+v", got, want)
	}

	// After the approval each dot knows the state of its own messages, and
	// they are the messages of the queue.
	if err := campaign.Approve(ctx, pool, id, campaign.Approval{Version: 1, SMS: want.SMS, Email: want.Email}, noon); err != nil {
		t.Fatal(err)
	}
	pool.Exec(ctx, "UPDATE messages SET status = 'sent' WHERE campaign_id = $1 AND customer_id = 1 AND channel = 'sms'", id)
	verdicts, _ = campaign.Verdicts(ctx, pool, id, noon, campaign.MaxDots)
	queued := map[string]int{}
	// Beside every person stands why no message goes to them, and it is
	// what a plain look at the seed says; a message was queued for exactly
	// those with no reason.
	fits := map[int64]bool{}
	for _, v := range verdicts {
		fits[v.ID] = len(v.Failed) == 0
	}
	plainly := reachedPlainly(db.People(), fits, "")
	for i, v := range verdicts {
		if v.WhySMS != plainly[db.SMS][v.ID] || v.WhyEmail != plainly[db.Email][v.ID] {
			t.Fatalf("person %d: no message because %q and %q, a plain look says %q and %q", v.ID, v.WhySMS, v.WhyEmail, plainly[db.SMS][v.ID], plainly[db.Email][v.ID])
		}
		for channel, state := range map[string][2]string{db.SMS: {v.SMS, v.WhySMS}, db.Email: {v.Email, v.WhyEmail}} {
			if state[0] != "" {
				queued[channel]++
			}
			if (state[0] != "") != (fits[v.ID] && state[1] == "") {
				t.Fatalf("person %d, %s: a message %q, and the reason for none is %q", v.ID, channel, state[0], state[1])
			}
		}
		verdicts[i].WhySMS, verdicts[i].WhyEmail = "", ""
	}
	// Witness 1 got the SMS, 2 refused SMS, 3 has no consent record, 8 is not in the audience.
	// Person 11 has a cart but bought since, and lives in Ankara: two rules.
	// Beside each rule stands the number it counts: one cart, no order.
	none, cart := []int{}, []int{1, 0, 0}
	if queued[db.SMS] != want.SMS || queued[db.Email] != want.Email || !reflect.DeepEqual(verdicts[:3], []campaign.Verdict{
		{ID: 1, Failed: none, Values: cart, SMS: "sent", Email: "queued"}, {ID: 2, Failed: none, Values: cart, Email: "queued"}, {ID: 3, Failed: none, Values: cart},
	}) || !reflect.DeepEqual(verdicts[7], campaign.Verdict{ID: 8, Failed: []int{1}, Values: []int{0, 0, 0}}) ||
		!reflect.DeepEqual(verdicts[10], campaign.Verdict{ID: 11, Failed: []int{2, 3}, Values: []int{1, 1, 0}}) {
		t.Errorf("messages by dot %v, want %d and %d; the first verdicts %+v", queued, want.SMS, want.Email, verdicts[:11])
	}
	// The list of campaigns says how many messages went out.
	if list, _ := campaign.List(ctx, pool); len(list) != 1 || list[0].Sent != 1 {
		t.Errorf("the list %+v, want one campaign with 1 message sent", list)
	}
}

// What the screen may know about a person, and what it may not: no phone
// number and no e-mail address leaves the server.
func TestAPersonIsShownWithoutPhoneOrAddress(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	people, err := campaign.ListPeople(ctx, pool, noon, campaign.MaxDots)
	if err != nil {
		t.Fatal(err)
	}
	// Born on 17 May 1990, so 36 on 30 December 2026.
	ece := campaign.Person{ID: 1, FirstName: "Ece", City: "İstanbul", Age: 36, Gender: "female", CartDays: 3, Orders: 0, OrderDays: -1, SMS: true, Email: true, Birthday: "05-17", JoinedDays: 400}
	deniz := campaign.Person{ID: 9, FirstName: "Deniz", City: "İstanbul", Age: 36, Gender: "unspecified", CartDays: 3, Orders: 1, OrderDays: 2, SMS: true, Email: true, Birthday: "05-17", JoinedDays: 400,
		SpentYear: db.People()[8].Events[1].Amount}
	if people.People[0] != ece || people.People[8] != deniz || people.People[3].FirstName != "" ||
		people.People[1].SMS || !people.People[1].Email || people.People[2].SMS || people.People[2].Email {
		t.Errorf("the witnesses: %+v", people.People)
	}
	sent, _ := json.Marshal(people)
	for _, private := range []string{"+90", "@", "example.com", "phone", "address"} {
		if strings.Contains(string(sent), private) {
			t.Errorf("what goes to the browser contains %q: %s", private, sent)
		}
	}
	id := newCampaign(t, pool)
	prepared(t, pool, fakeWriter{plan: samplePlan()}, id)
	verdicts, err := campaign.Verdicts(ctx, pool, id, noon, campaign.MaxDots)
	sent, _ = json.Marshal(verdicts)
	if err != nil || strings.Contains(string(sent), "+90") || strings.Contains(string(sent), "@") {
		t.Errorf("the verdicts: %v %s", err, sent)
	}
	// 8 put the last product in the cart 31 days ago, 9 bought, 10 lives in Ankara.
	if len(verdicts) != 10 || firstFailed(verdicts[7]) != 1 || firstFailed(verdicts[8]) != 2 || firstFailed(verdicts[9]) != 3 || len(verdicts[6].Failed) != 0 {
		t.Errorf("the verdicts: %+v", verdicts)
	}
}

// With more customers than dots one dot stands for several people, and both
// lists are about the same dots.
func TestMoreCustomersThanDotsShareADot(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	people, err := campaign.ListPeople(ctx, pool, noon, 4)
	if err != nil {
		t.Fatal(err)
	}
	verdicts, err := campaign.Verdicts(ctx, pool, id, noon, 4)
	if err != nil {
		t.Fatal(err)
	}
	// Ten people in at most four dots: three to a dot.
	if people.Total != 10 || people.PerDot != 3 || len(people.People) != 4 || len(verdicts) != 4 {
		t.Fatalf("%d people, %d to a dot, %d dots, %d verdicts", people.Total, people.PerDot, len(people.People), len(verdicts))
	}
	for i, want := range []int64{1, 4, 7, 10} {
		if people.People[i].ID != want || verdicts[i].ID != want {
			t.Errorf("dot %d is person %d, with the verdict of %d; want %d", i, people.People[i].ID, verdicts[i].ID, want)
		}
	}
	// While a question is open nobody knows the audience: there is no verdict.
	asking := newCampaign(t, pool)
	pool.Exec(ctx, `UPDATE campaigns SET status = 'asking', plan = '{"parts":[],"rules":[],"questions":["Kime?"]}' WHERE id = $1`, asking)
	if none, err := campaign.Verdicts(ctx, pool, asking, noon, 4); err != nil || len(none) != 0 {
		t.Errorf("verdicts with an open question: %v %v", none, err)
	}
	if _, err := campaign.Verdicts(ctx, pool, 999, noon, 4); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("verdicts of a campaign that does not exist: %v", err)
	}
}

// fakeWriter answers like a model, without one.
type fakeWriter struct {
	plan    llm.Plan
	planErr error
	// plans, when set, answers instead of plan: a model whose answer depends
	// on what the marketer has said.
	plans func(llm.Asked) llm.Plan
	// sees, when set, is shown what the writer of a text is given.
	sees func(llm.Asked)
	// pause is called in the middle of a text, when part of it has arrived.
	pause func()
	// written counts the texts that were asked of the model, when it is set.
	written *atomic.Int32
	// texts, when set, writes the text instead of the fixed sentences.
	texts func(channel string, asked llm.Asked, onText func(llm.Text)) llm.Text
}

func (f fakeWriter) Plan(ctx context.Context, asked llm.Asked) (llm.Plan, string, error) {
	if f.plans != nil {
		return f.plans(asked), "fake-model", nil
	}
	return f.plan, "fake-model", f.planErr
}

func (f fakeWriter) Write(ctx context.Context, channel string, asked llm.Asked, onText func(llm.Text)) (llm.Text, string, error) {
	if f.written != nil {
		f.written.Add(1)
	}
	if f.sees != nil {
		f.sees(asked)
	}
	if f.texts != nil {
		return f.texts(channel, asked, onText), "fake-model", nil
	}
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
	go func() { campaign.PrepareLoop(ctx, pool, writer, clock); close(done) }()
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

// written asks for the texts of a campaign whose audience is known, as the
// marketer does with "Mesajlara geç", and waits until they are written.
func written(t *testing.T, pool *pgxpool.Pool, writer campaign.Writer, id int64) campaign.View {
	t.Helper()
	if view := prepared(t, pool, writer, id); view.Status != campaign.Chosen {
		t.Fatalf("before the texts are asked for: status %q (%s), want chosen", view.Status, view.Error)
	}
	if err := campaign.StartWriting(context.Background(), pool, id, noon); err != nil {
		t.Fatal(err)
	}
	return prepared(t, pool, writer, id)
}

// firstFailed is the number of the first rule a person does not fit; 0 for none.
func firstFailed(v campaign.Verdict) int {
	if len(v.Failed) == 0 {
		return 0
	}
	return v.Failed[0]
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
	view := written(t, pool, fakeWriter{plan: samplePlan()}, newCampaign(t, pool))
	if view.Status != campaign.Ready || view.WrittenBy != "fake-model" {
		t.Fatalf("status %q written by %q (%s), want ready by fake-model", view.Status, view.WrittenBy, view.Error)
	}
	if view.Audience == nil || !reflect.DeepEqual(*view.Audience, witnessAudience) {
		t.Errorf("audience %+v", view.Audience)
	}
	// The text as the worker will fill it in, for someone with a name and someone without.
	if sms := view.Texts[0]; sms.BodyNamed != "Merhaba Ece, sepetindeki ürünler seni bekliyor." ||
		sms.BodyNameless != "Merhaba, sepetindeki ürünler seni bekliyor." {
		t.Errorf("the SMS filled in: %q and %q", sms.BodyNamed, sms.BodyNameless)
	}
	if len(view.Texts) != 2 || view.Texts[0].Channel != db.SMS || view.Texts[0].Status != "ready" ||
		view.Texts[1].Subject != "Sepetin seni bekliyor" || view.Texts[1].WrittenBy != "fake-model" {
		t.Errorf("texts %+v", view.Texts)
	}
	// Each rule says what it looks at in a customer's record.
	if len(view.Rules) != 5 || !reflect.DeepEqual(view.Rules[1], campaign.RuleView{Scope: "audience", Reading: "Son 30 günde hiç sipariş vermedi", About: "order", Span: "Son 30 günde", Alternatives: []string{}}) ||
		view.Rules[0].About != "cart" || view.Rules[2].About != "city" || view.Rules[3].About != "" {
		t.Errorf("rules %+v", view.Rules)
	}
}

// The audience is shown first. The texts are written when the marketer goes
// on, and once: however many times, and from however many tabs, they ask.
func TestTheTextsAreWrittenOnlyWhenAskedForAndOnlyOnce(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	var asked atomic.Int32
	writer := fakeWriter{plan: samplePlan(), written: &asked}
	id := newCampaign(t, pool)

	view := prepared(t, pool, writer, id)
	if view.Status != campaign.Chosen || view.Audience == nil || view.Audience.Matching != 7 || len(view.Texts) != 0 {
		t.Fatalf("status %q, audience %+v, %d texts; want chosen with the audience and no text", view.Status, view.Audience, len(view.Texts))
	}
	// Nobody asked yet: the loop runs on, and nothing is written.
	stay, stop := context.WithTimeout(ctx, 500*time.Millisecond)
	campaign.PrepareLoop(stay, pool, writer, clock)
	stop()
	if view, _ := campaign.Load(ctx, pool, id, noon); view.Status != campaign.Chosen || len(view.Texts) != 0 || asked.Load() != 0 {
		t.Fatalf("left alone: status %q, %d texts, the model was asked %d times; want chosen, none, 0", view.Status, len(view.Texts), asked.Load())
	}

	// Eight clicks at the same moment.
	var wait sync.WaitGroup
	for range 8 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if err := campaign.StartWriting(ctx, pool, id, noon); err != nil {
				t.Errorf("asking for the texts: %v", err)
			}
		}()
	}
	wait.Wait()
	view = prepared(t, pool, writer, id)
	if view.Status != campaign.Ready || len(view.Texts) != 2 || asked.Load() != 2 {
		t.Fatalf("after eight clicks: status %q, %d texts, the model was asked %d times; want ready, 2 and 2", view.Status, len(view.Texts), asked.Load())
	}
	// Coming back later and going on again writes nothing anew.
	if err := campaign.StartWriting(ctx, pool, id, noon); err != nil {
		t.Fatal(err)
	}
	again := prepared(t, pool, writer, id)
	if again.Status != campaign.Ready || !reflect.DeepEqual(again.Texts, view.Texts) || asked.Load() != 2 {
		t.Errorf("after asking again: status %q, texts %+v, the model was asked %d times", again.Status, again.Texts, asked.Load())
	}
}

// No text is written for an audience that is not known, or for nobody.
func TestNoTextIsWrittenWithoutAnAudience(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	texts := func(id int64) (status string, count int) {
		pool.QueryRow(ctx, "SELECT status, (SELECT count(*) FROM texts WHERE campaign_id = c.id) FROM campaigns c WHERE id = $1", id).Scan(&status, &count)
		return status, count
	}
	unread := newCampaign(t, pool)
	asking := newCampaign(t, pool)
	pool.Exec(ctx, `UPDATE campaigns SET status = 'asking', plan = '{"parts":[],"rules":[],"questions":["Kime?"]}' WHERE id = $1`, asking)
	empty := newCampaign(t, pool)
	pool.Exec(ctx, `UPDATE campaigns SET status = 'chosen', plan = '{"parts":[],"questions":[],"rules":[{"kind":"city","city":"Hakkari"}]}' WHERE id = $1`, empty)
	for name, c := range map[string]struct {
		id   int64
		want error
	}{
		"a brief that is still being read": {unread, campaign.ErrNoAudience},
		"an open question":                 {asking, campaign.ErrNoAudience},
		"a city where nobody lives":        {empty, campaign.ErrNobody},
		"a campaign that does not exist":   {999, campaign.ErrNotFound},
	} {
		before, _ := texts(c.id)
		if err := campaign.StartWriting(ctx, pool, c.id, noon); !errors.Is(err, c.want) {
			t.Errorf("%s: err %v, want %v", name, err, c.want)
		}
		if status, count := texts(c.id); status != before || count != 0 {
			t.Errorf("%s: status %q and %d texts afterwards; want %q and none", name, status, count, before)
		}
	}
}

// The texts as one person gets them: the name by the function the worker
// sends with, and why a channel is closed to them.
func TestTheTextsOfOnePerson(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	// Witness 5 said yes to SMS but has no phone on record any more.
	if _, err := pool.Exec(ctx, "UPDATE customers SET phone = NULL WHERE id = 5"); err != nil {
		t.Fatal(err)
	}
	const named, nameless = "Merhaba Ece, sepetindeki ürünler seni bekliyor.", "Merhaba, sepetindeki ürünler seni bekliyor."
	for person, want := range map[int64]campaign.PersonTexts{
		1: {ID: 1, SMS: campaign.ChannelText{Body: named}, Email: campaign.ChannelText{Subject: "Sepetin seni bekliyor", Body: named}},
		// Refused the SMS.
		2: {ID: 2, SMS: campaign.ChannelText{Blocked: "refused", Body: "Merhaba Mert, sepetindeki ürünler seni bekliyor."},
			Email: campaign.ChannelText{Subject: "Sepetin seni bekliyor", Body: "Merhaba Mert, sepetindeki ürünler seni bekliyor."}},
		// No name on record.
		4: {ID: 4, SMS: campaign.ChannelText{Body: nameless}, Email: campaign.ChannelText{Subject: "Sepetin seni bekliyor", Body: nameless}},
	} {
		if got, err := campaign.TextsFor(ctx, pool, id, person, noon); err != nil || got != want {
			t.Errorf("person %d: %+v (%v), want %+v", person, got, err, want)
		}
	}
	// No consent record at all, and a consent without an address.
	if got, _ := campaign.TextsFor(ctx, pool, id, 3, noon); got.SMS.Blocked != "no_consent" || got.Email.Blocked != "no_consent" {
		t.Errorf("no consent record: %+v", got)
	}
	if got, _ := campaign.TextsFor(ctx, pool, id, 5, noon); got.SMS.Blocked != "no_address" || got.Email.Blocked != "" {
		t.Errorf("a consent without a phone: %+v", got)
	}

	// A channel is open here exactly when the dots and the queue say it is,
	// and no phone number or address is in the answer.
	people, err := campaign.ListPeople(ctx, pool, noon, campaign.MaxDots)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range people.People {
		got, err := campaign.TextsFor(ctx, pool, id, p.ID, noon)
		sent, _ := json.Marshal(got)
		if err != nil || (got.SMS.Blocked == "") != p.SMS || (got.Email.Blocked == "") != p.Email {
			t.Errorf("person %d: %+v (%v), but the dots say SMS %v, e-mail %v", p.ID, got, err, p.SMS, p.Email)
		}
		if strings.Contains(string(sent), "+90") || strings.Contains(string(sent), "@") {
			t.Errorf("person %d: an address goes to the browser: %s", p.ID, sent)
		}
	}
	for name, ids := range map[string][2]int64{"no such person": {id, 999}, "no such campaign": {999, 1}} {
		if _, err := campaign.TextsFor(ctx, pool, ids[0], ids[1], noon); !errors.Is(err, campaign.ErrNotFound) {
			t.Errorf("%s: err %v, want ErrNotFound", name, err)
		}
	}
}

func TestWhatIsNotUnderstoodIsAskedAndNothingIsWritten(t *testing.T) {
	pool := witnessed(t)
	plan := samplePlan()
	plan.Rules = plan.Rules[3:]
	plan.Questions = []llm.Question{{Kind: "who", Phrase: "İstanbul'daki kullanıcılara", Question: "Hangi kullanıcılar?", Answers: []string{"Herkese", "", "İstanbul'dakilere", "A", "B"}}}
	view := prepared(t, pool, fakeWriter{plan: plan}, newCampaign(t, pool))
	if view.Status != campaign.Asking || len(view.Texts) != 0 || view.Audience != nil ||
		!reflect.DeepEqual(view.Questions, []campaign.Question{{Kind: "who", Phrase: "İstanbul'daki kullanıcılara", Text: "Hangi kullanıcılar?", Answers: []string{"Herkese", "İstanbul'dakilere", "A"}}}) {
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

	// The audience is read and the marketer goes on to the messages.
	prepared(t, pool, fakeWriter{plan: samplePlan()}, id)
	if err := campaign.StartWriting(ctx, pool, id, noon); err != nil {
		t.Fatal(err)
	}
	// A first server gets as far as half of the SMS and then never returns.
	stuck, release := make(chan struct{}), make(chan struct{})
	firstCtx, stopFirst := context.WithCancel(ctx)
	go campaign.PrepareLoop(firstCtx, pool, fakeWriter{plan: samplePlan(), pause: func() {
		select {
		case stuck <- struct{}{}:
		default:
		}
		<-release
	}}, clock)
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
	if view := written(t, pool, fakeWriter{plan: samplePlan()}, id); view.Status != campaign.Ready {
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

var seen = campaign.Approval{Version: 1, SMS: 4, Email: 6}

func TestApprovingWritesOneMessageForEveryoneWhoMayGetOne(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	if err := campaign.Approve(ctx, pool, id, seen, noon); err != nil {
		t.Fatal(err)
	}
	view, _ := campaign.Load(ctx, pool, id, noon)
	if view.Status != campaign.Sending || view.Sending == nil ||
		view.Sending.SMS != (campaign.Counts{Queued: 4, Total: 4}) || view.Sending.Email != (campaign.Counts{Queued: 6, Total: 6}) {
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
		"another version":      {Version: 2, SMS: 4, Email: 6},
		"another SMS count":    {Version: 1, SMS: 5, Email: 6},
		"another e-mail count": {Version: 1, SMS: 4, Email: 7},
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
	if n := messages(t, pool, "true"); n != 10 {
		t.Errorf("%d messages after 20 approvals at once, want 10", n)
	}
	// The database itself refuses a second message to the same person.
	_, err := pool.Exec(ctx, `INSERT INTO messages (campaign_id, campaign_version, customer_id, channel, text_id, address)
		SELECT campaign_id, campaign_version, customer_id, channel, text_id, address FROM messages LIMIT 1`)
	if err == nil || !strings.Contains(err.Error(), "messages_campaign_id_customer_id_channel_key") {
		t.Errorf("a second message for the same person and channel: %v, want the unique constraint to refuse it", err)
	}
}
