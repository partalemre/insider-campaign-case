package campaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/db/dbtest"
	"campaign/internal/llm"
	"campaign/internal/mockllm"
)

// Every kind of rule chooses, among the 5,000 people of the seed, exactly
// the people a plain look at the seed chooses, and the number it shows
// beside a person is the number a plain count gives.
func TestEveryKindOfRuleChoosesWhomAPlainLookChooses(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	seed := db.People()
	if err := db.SeedPeople(ctx, pool, noon, seed); err != nil {
		t.Fatal(err)
	}
	// How often a person did something between two days ago; -1 is no limit.
	times := func(p db.Person, kind string, from, to int) (n int) {
		for _, e := range p.Events {
			if e.Kind == kind && (from < 0 || (to <= e.DaysAgo && e.DaysAgo <= from)) {
				n++
			}
		}
		return n
	}
	age := func(p db.Person) int {
		years := noon.Year() - p.BirthDate.Year()
		if p.BirthDate.Month() > noon.Month() || (p.BirthDate.Month() == noon.Month() && p.BirthDate.Day() > noon.Day()) {
			years--
		}
		return years
	}
	born := func(p db.Person, days ...string) bool {
		for _, day := range days {
			if p.BirthDate.Format("0102") == day {
				return true
			}
		}
		return false
	}
	event := func(kind string, period campaign.Period, least, most int, negated bool) campaign.Rule {
		return campaign.Rule{Kind: "event", Event: kind, Period: &period, MinCount: least, MaxCount: most, Negated: negated}
	}
	ever, none := campaign.Period{AllTime: true}, func(db.Person) int { return 0 }
	// What a person's events add up to, for the events that count: how many
	// there are, or the TL of them.
	sum := func(p db.Person, counts func(db.Event) bool, amounts bool) (n int) {
		for _, e := range p.Events {
			if counts(e) && amounts {
				n += e.Amount
			} else if counts(e) {
				n++
			}
		}
		return n
	}
	order := func(from int) func(db.Event) bool {
		return func(e db.Event) bool { return e.Kind == db.Purchase && (from < 0 || e.DaysAgo <= from) }
	}
	shoesOrBags := func(e db.Event) bool { return order(365)(e) && (e.Category == "ayakkabı" || e.Category == "çanta") }
	atADiscount := func(e db.Event) bool { return order(-1)(e) && e.Discounted }
	atFullPrice := func(e db.Event) bool { return order(730)(e) && !e.Discounted }
	dressInCart := func(e db.Event) bool { return e.Kind == db.CartAdd && e.DaysAgo <= 90 && e.Category == "elbise" }

	for name, test := range map[string]struct {
		rule  campaign.Rule
		fits  func(db.Person) bool
		value func(db.Person) int
	}{
		"everyone": {campaign.Rule{Kind: "everyone"}, func(db.Person) bool { return true }, none},
		"a cart in the last 30 days": {event(db.CartAdd, campaign.Period{FromDaysAgo: 30}, 0, 0, false),
			func(p db.Person) bool { return times(p, db.CartAdd, 30, 0) >= 1 }, func(p db.Person) int { return times(p, db.CartAdd, 30, 0) }},
		"never ordered": {event(db.Purchase, ever, 0, 0, true),
			func(p db.Person) bool { return times(p, db.Purchase, -1, 0) == 0 }, func(p db.Person) int { return times(p, db.Purchase, -1, 0) }},
		"ordered at least twice, ever": {event(db.Purchase, ever, 2, 0, false),
			func(p db.Person) bool { return times(p, db.Purchase, -1, 0) >= 2 }, func(p db.Person) int { return times(p, db.Purchase, -1, 0) }},
		"ordered exactly once, ever": {event(db.Purchase, ever, 1, 1, false),
			func(p db.Person) bool { return times(p, db.Purchase, -1, 0) == 1 }, func(p db.Person) int { return times(p, db.Purchase, -1, 0) }},
		"ordered last month but not this one": {event(db.Purchase, campaign.Period{FromDaysAgo: 60, ToDaysAgo: 31}, 1, 0, false),
			func(p db.Person) bool { return times(p, db.Purchase, 60, 31) >= 1 }, func(p db.Person) int { return times(p, db.Purchase, 60, 31) }},
		"a cart yesterday": {event(db.CartAdd, campaign.Period{FromDaysAgo: 1, ToDaysAgo: 1}, 0, 0, false),
			func(p db.Person) bool { return times(p, db.CartAdd, 1, 1) >= 1 }, func(p db.Person) int { return times(p, db.CartAdd, 1, 1) }},
		"one to two carts in the last 90 days": {event(db.CartAdd, campaign.Period{FromDaysAgo: 90}, 1, 2, false),
			func(p db.Person) bool { n := times(p, db.CartAdd, 90, 0); return n >= 1 && n <= 2 }, func(p db.Person) int { return times(p, db.CartAdd, 90, 0) }},
		"fewer than two orders in the last 90 days": {event(db.Purchase, campaign.Period{FromDaysAgo: 90}, 2, 0, true),
			func(p db.Person) bool { return times(p, db.Purchase, 90, 0) < 2 }, func(p db.Person) int { return times(p, db.Purchase, 90, 0) }},
		"two cities": {campaign.Rule{Kind: "city", Cities: []string{"İzmir", "Ankara"}},
			func(p db.Person) bool { return p.City == "İzmir" || p.City == "Ankara" }, none},
		"everywhere but one city": {campaign.Rule{Kind: "city", Cities: []string{"İstanbul"}, Excluded: true},
			func(p db.Person) bool { return p.City != "İstanbul" }, none},
		"no city that has customers": {campaign.Rule{Kind: "city"}, func(db.Person) bool { return false }, none},
		"women":                      {campaign.Rule{Kind: "gender", Gender: "female"}, func(p db.Person) bool { return p.Gender == "female" }, none},
		"men":                        {campaign.Rule{Kind: "gender", Gender: "male"}, func(p db.Person) bool { return p.Gender == "male" }, none},
		"under 25":                   {campaign.Rule{Kind: "age", MaxAge: 24}, func(p db.Person) bool { return age(p) <= 24 }, none},
		"30 to 45":                   {campaign.Rule{Kind: "age", MinAge: 30, MaxAge: 45}, func(p db.Person) bool { return age(p) >= 30 && age(p) <= 45 }, none},
		"65 and older":               {campaign.Rule{Kind: "age", MinAge: 65}, func(p db.Person) bool { return age(p) >= 65 }, none},
		"born today":                 {campaign.Rule{Kind: "birthday", When: "today"}, func(p db.Person) bool { return born(p, "1230") }, none},
		// The week of Wednesday 30 December runs into January.
		"born this week": {campaign.Rule{Kind: "birthday", When: "this_week"},
			func(p db.Person) bool { return born(p, "1228", "1229", "1230", "1231", "0101", "0102", "0103") }, none},
		"born this month": {campaign.Rule{Kind: "birthday", When: "this_month"}, func(p db.Person) bool { return p.BirthDate.Month() == 12 }, none},
		// What the history of the second seed made possible.
		"shoes or bags in the last year": {campaign.Rule{Kind: "event", Event: db.Purchase, Period: &campaign.Period{FromDaysAgo: 365}, Categories: []string{"ayakkabı", "çanta"}},
			func(p db.Person) bool { return sum(p, shoesOrBags, false) >= 1 }, func(p db.Person) int { return sum(p, shoesOrBags, false) }},
		"bought at a discount, ever": {campaign.Rule{Kind: "event", Event: db.Purchase, Period: &ever, Price: "discounted_only"},
			func(p db.Person) bool { return sum(p, atADiscount, false) >= 1 }, func(p db.Person) int { return sum(p, atADiscount, false) }},
		"at full price at least twice in two years": {campaign.Rule{Kind: "event", Event: db.Purchase, Period: &campaign.Period{FromDaysAgo: 730}, Price: "full_price_only", MinCount: 2},
			func(p db.Person) bool { return sum(p, atFullPrice, false) >= 2 }, func(p db.Person) int { return sum(p, atFullPrice, false) }},
		"a dress in the cart in the last 90 days": {campaign.Rule{Kind: "event", Event: db.CartAdd, Period: &campaign.Period{FromDaysAgo: 90}, Categories: []string{"elbise"}},
			func(p db.Person) bool { return sum(p, dressInCart, false) >= 1 }, func(p db.Person) int { return sum(p, dressInCart, false) }},
		"spent 2,000 TL or more in the last year": {campaign.Rule{Kind: "spend", Period: &campaign.Period{FromDaysAgo: 365}, MinTotal: 2000},
			func(p db.Person) bool { return sum(p, order(365), true) >= 2000 }, func(p db.Person) int { return sum(p, order(365), true) }},
		"spent something, up to 500 TL, ever": {campaign.Rule{Kind: "spend", Period: &ever, MaxTotal: 500},
			func(p db.Person) bool { n := sum(p, order(-1), true); return n >= 1 && n <= 500 }, func(p db.Person) int { return sum(p, order(-1), true) }},
		"joined in the last 30 days": {campaign.Rule{Kind: "joined", Period: &campaign.Period{FromDaysAgo: 30}}, func(p db.Person) bool { return p.JoinedDaysAgo <= 30 }, none},
		"joined a year ago, in that month": {campaign.Rule{Kind: "joined", Period: &campaign.Period{FromDaysAgo: 365, ToDaysAgo: 335}},
			func(p db.Person) bool { return p.JoinedDaysAgo >= 335 && p.JoinedDaysAgo <= 365 }, none},
	} {
		var id int64
		plan := campaign.Plan{Parts: []campaign.Part{}, Rules: []campaign.Rule{test.rule}, Questions: []campaign.Question{}}
		if err := pool.QueryRow(ctx, "INSERT INTO campaigns (brief, status, plan) VALUES ($1, 'chosen', $2) RETURNING id", name, plan).Scan(&id); err != nil {
			t.Fatal(err)
		}
		verdicts, err := campaign.Verdicts(ctx, pool, id, noon, campaign.MaxDots)
		if err != nil || len(verdicts) != len(seed) {
			t.Fatalf("%s: %d verdicts, %v", name, len(verdicts), err)
		}
		chosen := 0
		for i, v := range verdicts {
			fits, value := test.fits(seed[i]), test.value(seed[i])
			if fits {
				chosen++
			}
			if (len(v.Failed) == 0) != fits || len(v.Values) != 1 || v.Values[0] != value {
				t.Fatalf("%s: person %d: the query says fits=%v with the number %v, a plain look says fits=%v with %d",
					name, v.ID, len(v.Failed) == 0, v.Values, fits, value)
			}
		}
		// The count the screen shows is the same people, counted by the same conditions.
		audience, err := campaign.Count(ctx, pool, plan.Rules, noon)
		if err != nil || audience.Matching != chosen || audience.Total != len(seed) {
			t.Errorf("%s: the count is %d of %d (%v), a plain look says %d", name, audience.Matching, audience.Total, err, chosen)
		}
		if chosen == 0 && name != "no city that has customers" {
			t.Errorf("%s: the seed has nobody for this rule, so the test shows nothing", name)
		}
	}

	// The first N: ranked among the people who fit the other rules and have
	// a score above 0, the highest score first, the lower number first of two
	// with the same score. The rule is asked last wherever it stands.
	women := func(p db.Person) bool { return p.Gender == "female" }
	anyone := func(db.Person) bool { return true }
	for name, test := range map[string]struct {
		rule  campaign.Rule
		among func(db.Person) bool
		score func(db.Person) int
		first int // 0: the percentage of the rule, rounded up
	}{
		"the 100 with the most orders in a year":      {campaign.Rule{Kind: "top", By: "orders", People: 100, Period: &campaign.Period{FromDaysAgo: 365}}, anyone, func(p db.Person) int { return sum(p, order(365), false) }, 100},
		"the 100 who spent most in the last 30 days":  {campaign.Rule{Kind: "top", By: "spend", People: 100, Period: &campaign.Period{FromDaysAgo: 30}}, anyone, func(p db.Person) int { return sum(p, order(30), true) }, 100},
		"the 10 per cent who spent most, ever":        {campaign.Rule{Kind: "top", By: "spend", TopPercent: 10, Period: &ever}, anyone, func(p db.Person) int { return sum(p, order(-1), true) }, 0},
		"the 50 women with the most orders in a year": {campaign.Rule{Kind: "top", By: "orders", People: 50, Period: &campaign.Period{FromDaysAgo: 365}}, women, func(p db.Person) int { return sum(p, order(365), false) }, 50},
		"more people than there are with an order":    {campaign.Rule{Kind: "top", By: "orders", People: 4999, Period: &campaign.Period{FromDaysAgo: 1}}, anyone, func(p db.Person) int { return sum(p, order(1), false) }, 4999},
	} {
		var ranked []db.Person
		for _, p := range seed {
			if test.among(p) && test.score(p) > 0 {
				ranked = append(ranked, p)
			}
		}
		sort.SliceStable(ranked, func(i, j int) bool { return test.score(ranked[i]) > test.score(ranked[j]) })
		first := test.first
		if first == 0 {
			first = (len(ranked)*test.rule.TopPercent + 99) / 100
		}
		in := map[int64]bool{}
		for _, p := range ranked[:min(first, len(ranked))] {
			in[p.ID] = true
		}
		// The ranking rule stands first in the plan; it is still asked last.
		plan := campaign.Plan{Parts: []campaign.Part{}, Rules: []campaign.Rule{test.rule, {Kind: "gender", Gender: "female"}}, Questions: []campaign.Question{}}
		if name != "the 50 women with the most orders in a year" {
			plan.Rules = plan.Rules[:1]
		}
		var id int64
		if err := pool.QueryRow(ctx, "INSERT INTO campaigns (brief, status, plan) VALUES ($1, 'chosen', $2) RETURNING id", name, plan).Scan(&id); err != nil {
			t.Fatal(err)
		}
		verdicts, err := campaign.Verdicts(ctx, pool, id, noon, campaign.MaxDots)
		if err != nil || len(verdicts) != len(seed) {
			t.Fatalf("%s: %d verdicts, %v", name, len(verdicts), err)
		}
		for i, v := range verdicts {
			if (len(v.Failed) == 0) != in[v.ID] || v.Values[0] != test.score(seed[i]) {
				t.Fatalf("%s: person %d: the query says chosen=%v (fails %v) with the score %d, a plain look says chosen=%v with %d",
					name, v.ID, len(v.Failed) == 0, v.Failed, v.Values[0], in[v.ID], test.score(seed[i]))
			}
		}
		audience, err := campaign.Count(ctx, pool, plan.Rules, noon)
		if err != nil || audience.Matching != len(in) || audience.Steps[len(audience.Steps)-1].Left != len(in) || len(in) == 0 {
			t.Errorf("%s: the count is %+v (%v), a plain look says %d", name, audience, err, len(in))
		}
	}
}

// The eleven briefs the owner wrote against the app when all eleven stopped
// at a question (testdata/owner-briefs.txt). With the mock LLM, through the
// app's own client and the whole preparation, each ends in a proposal at
// once or after one round of ready answers, and no answer brings a new question.
func TestTheOwnersBriefsEndInAProposalOrOneRoundOfReadyAnswers(t *testing.T) {
	file, err := os.ReadFile("testdata/owner-briefs.txt")
	if err != nil {
		t.Fatal(err)
	}
	briefs := strings.Split(strings.TrimSpace(string(file)), "\n")
	if len(briefs) != 11 {
		t.Fatalf("%d briefs, want the owner's 11", len(briefs))
	}
	mock := httptest.NewServer(mockllm.Handler{})
	defer mock.Close()
	writer := llm.New(mock.URL, "no-key", "mock-llm")
	// The whole seed, so that every brief has somebody to write to.
	pool := dbtest.New(t)
	ctx := context.Background()
	if err := db.Seed(ctx, pool, noon); err != nil {
		t.Fatal(err)
	}
	proposed, asked := 0, 0
	for _, brief := range briefs {
		var id int64
		if err := pool.QueryRow(ctx, "INSERT INTO campaigns (brief) VALUES ($1) RETURNING id", brief).Scan(&id); err != nil {
			t.Fatal(err)
		}
		view := prepared(t, pool, writer, id)
		first := map[string]bool{}
		for _, q := range view.Questions {
			first[q.Text] = true
			if len(q.Answers) < 2 {
				t.Errorf("%q asks %q with the ready answers %q, want at least two", brief, q.Text, q.Answers)
			}
		}
		if len(first) == 0 {
			proposed++
		} else {
			asked++
		}
		// One round: each question of the first plan is answered once, with its first ready answer.
		for round := len(first); round > 0; round-- {
			if len(view.Questions) == 0 {
				break
			}
			if q := view.Questions[0]; !first[q.Text] {
				t.Fatalf("%q: after an answer a new question came: %q", brief, q.Text)
			}
			if err := campaign.Say(ctx, pool, id, campaign.Said{Version: view.Version, Question: 1, Text: view.Questions[0].Answers[0]}); err != nil {
				t.Fatalf("%q: %v", brief, err)
			}
			view = prepared(t, pool, writer, id)
		}
		who := 0
		for _, r := range view.Rules {
			if r.Scope == "audience" {
				who++
			}
		}
		if view.Status != campaign.Chosen || len(view.Questions) != 0 || who == 0 || view.Audience == nil {
			t.Errorf("%q ends as %q (%s) with the questions %+v and %d rules about who; want a proposal with no question", brief, view.Status, view.Error, view.Questions, who)
			continue
		}
		// And its texts are not held up for nothing: what the mock writes
		// for a brief that is right passes every rule of the check.
		for n := 0; n < len(view.Rules); n++ {
			if view.Rules[n].Unconfirmed {
				if err := campaign.Say(ctx, pool, id, campaign.Said{Version: view.Version, Rule: n + 1}); err != nil {
					t.Fatalf("%q: %v", brief, err)
				}
				view = prepared(t, pool, writer, id)
			}
		}
		if err := campaign.StartWriting(ctx, pool, id, noon); err != nil {
			t.Errorf("%q: the texts cannot be asked for: %v", brief, err)
			continue
		}
		view = prepared(t, pool, writer, id)
		for _, text := range view.Texts {
			if view.Status != campaign.Ready || len(text.Findings) != 0 {
				t.Errorf("%q, %s: status %q, %q is held up by %+v", brief, text.Channel, view.Status, text.Body, text.Findings)
			}
		}

	}
	t.Logf("of the %d briefs %d were a proposal at once and %d after one round of ready answers", len(briefs), proposed, asked)
}

// The model is told the categories that the seed has: the two lists are one.
func TestTheCategoriesOfTheModelAreThoseOfTheData(t *testing.T) {
	var data []string
	for _, category := range db.Categories {
		data = append(data, category.Name)
	}
	if !reflect.DeepEqual(data, llm.Categories) {
		t.Errorf("the data has %q, the model is told %q", data, llm.Categories)
	}
}

// A plan stored before periods, lists of cities and ready answers still loads.
func TestAPlanStoredBeforeTheNewRulesStillLoads(t *testing.T) {
	var plan campaign.Plan
	old := `{"parts":[],"questions":["Kime?"],"rules":[{"kind":"event","event":"purchase","negated":true,"days":30},{"kind":"city","city":"İstanbul"}]}`
	if err := json.Unmarshal([]byte(old), &plan); err != nil {
		t.Fatal(err)
	}
	if got := []string{plan.Rules[0].Reading(), plan.Rules[1].Reading(), plan.Questions[0].Text}; !reflect.DeepEqual(got,
		[]string{"Son 30 günde hiç sipariş vermedi", "Şehri İstanbul", "Kime?"}) {
		t.Errorf("the old plan reads %q", got)
	}
}

func TestTheReadingOfARuleIsWrittenByCode(t *testing.T) {
	period := func(from, to int) *campaign.Period { return &campaign.Period{FromDaysAgo: from, ToDaysAgo: to} }
	for want, rule := range map[string]campaign.Rule{
		"Bütün müşteriler": {Kind: "everyone"},
		"Son 1 yılda ayakkabı ya da çanta kategorisinden en az bir sipariş verdi": {Kind: "event", Event: db.Purchase, Period: period(365, 0), Categories: []string{"ayakkabı", "çanta"}},
		"Bugüne kadar hiç indirimli sipariş vermedi":                              {Kind: "event", Event: db.Purchase, Period: &campaign.Period{AllTime: true}, Negated: true, Price: "discounted_only"},
		"Son 2 yılda en az 2 indirimsiz sipariş verdi":                            {Kind: "event", Event: db.Purchase, Period: period(730, 0), MinCount: 2, Price: "full_price_only"},
		"Son 7 günde elbise kategorisinden sepetine en az bir ürün ekledi":        {Kind: "event", Event: db.CartAdd, Period: period(7, 0), Categories: []string{"elbise"}},
		"Son 1 yılda en az 2.000 TL harcadı":                                      {Kind: "spend", Period: period(365, 0), MinTotal: 2000},
		"Bugüne kadar en çok 500 TL harcadı":                                      {Kind: "spend", Period: &campaign.Period{AllTime: true}, MaxTotal: 500},
		"Son 90 günde 1.000–12.500 TL harcadı":                                    {Kind: "spend", Period: period(90, 0), MinTotal: 1000, MaxTotal: 12500},
		"Son 1 yılda en çok sipariş veren 100 kişi":                               {Kind: "top", By: "orders", People: 100, Period: period(365, 0)},
		"Son 30 günde en çok harcayan %10":                                        {Kind: "top", By: "spend", TopPercent: 10, Period: period(30, 0)},
		"Son 30 günde üye oldu":                                                   {Kind: "joined", Period: period(30, 0)},
		"Son 30 günde sepetine en az bir ürün ekledi":                             {Kind: "event", Event: db.CartAdd, Period: period(30, 0)},
		"Son 7 günde sepetine hiç ürün eklemedi":                                  {Kind: "event", Event: db.CartAdd, Period: period(7, 0), Negated: true},
		"Bugüne kadar hiç sipariş vermedi":                                        {Kind: "event", Event: db.Purchase, Period: &campaign.Period{AllTime: true}, Negated: true},
		"Bugüne kadar tam 1 sipariş verdi":                                        {Kind: "event", Event: db.Purchase, Period: &campaign.Period{AllTime: true}, MinCount: 1, MaxCount: 1},
		"Son 90 günde en az 3 sipariş verdi":                                      {Kind: "event", Event: db.Purchase, Period: period(90, 0), MinCount: 3},
		"Son 90 günde 2–4 sipariş verdi":                                          {Kind: "event", Event: db.Purchase, Period: period(90, 0), MinCount: 2, MaxCount: 4},
		"Son 90 günde 2 siparişten az verdi":                                      {Kind: "event", Event: db.Purchase, Period: period(90, 0), MinCount: 2, Negated: true},
		"31 ile 60 gün önce arasında en az bir sipariş verdi":                     {Kind: "event", Event: db.Purchase, Period: period(60, 31)},
		"Son 30 günde, bugün hariç, en az bir sipariş verdi":                      {Kind: "event", Event: db.Purchase, Period: period(30, 1)},
		"Son 30 günde, bugün hariç, hiç sipariş vermedi":                          {Kind: "event", Event: db.Purchase, Period: period(30, 1), Negated: true},
		"Mesajda indirim geçmeyecek":                                              {Kind: "no_offer"},
		"Dün sepetine en az 2 kez ürün ekledi":                                    {Kind: "event", Event: db.CartAdd, Period: period(1, 1), MinCount: 2},
		"Bugün en az bir sipariş verdi":                                           {Kind: "event", Event: db.Purchase, Period: period(0, 0)},
		"Şehri İzmir ya da Ankara":                                                {Kind: "city", Cities: []string{"İzmir", "Ankara"}},
		"Şehri İstanbul değil":                                                    {Kind: "city", Cities: []string{"İstanbul"}, Excluded: true},
		"Müşterimiz olan bir şehir değil":                                         {Kind: "city"},
		"Kadın":                                                                   {Kind: "gender", Gender: "female"},
		"Erkek":                                                                   {Kind: "gender", Gender: "male"},
		"30–45 yaşında":                                                           {Kind: "age", MinAge: 30, MaxAge: 45},
		"24 yaşında ya da daha küçük":                                             {Kind: "age", MaxAge: 24},
		"65 yaşında ya da daha büyük":                                             {Kind: "age", MinAge: 65},
		"Doğum günü bu hafta":                                                     {Kind: "birthday", When: "this_week"},
		"Mesajda verilecek söz: %20 indirim":                                      {Kind: "offer", Text: "%20 indirim", Percent: 20},
	} {
		if got := rule.Reading(); got != want {
			t.Errorf("%+v reads %q, want %q", rule, got, want)
		}
	}
}

// What the instruction only asks of the model, the backend enforces: who
// gets "everyone" and what is promised must be the marketer's own word.
func TestWhatTheModelAddedByItselfIsMarked(t *testing.T) {
	const brief = "Müşterilerin yarısına kampanya yapalım. İndirim tüm ürünlerde geçerli, yüzde on beş. Kargo bedava. Samimi olsun."
	unconfirmed := func(rule llm.Rule, answers ...string) bool {
		t.Helper()
		var said []campaign.Answer
		for _, answer := range answers {
			said = append(said, campaign.Answer{Kind: "accept", Answer: answer})
		}
		// A number alone names a discount only as the answer to "how much".
		if len(answers) == 1 && answers[0] == "20" {
			said[0] = campaign.Answer{Kind: "question", About: "discount", Answer: "20"}
		}
		plan, err := campaign.Build(brief, llm.Plan{Rules: []llm.Rule{rule}}, said, cities)
		if err != nil || len(plan.Rules) != 1 {
			t.Fatalf("%+v: %v, rules %+v", rule, err, plan.Rules)
		}
		return plan.Rules[0].Unconfirmed
	}
	everyone := func(phrases ...string) llm.Rule { return llm.Rule{Kind: "everyone", Phrases: phrases} }
	offer := func(percent int, text string, phrases ...string) llm.Rule {
		return llm.Rule{Kind: "offer", Percent: percent, Text: text, Phrases: phrases}
	}
	assumed := offer(0, "Ücretsiz kargo", "Kargo bedava")
	assumed.Assumed = "Kargoyu ben ekledim."
	widened := offer(0, "Tüm siparişlerde kargo bedava", "Kargo bedava")
	widened.Assumed = "Hangi siparişlerde olduğunu yazmadın, hepsinde dedim."
	for name, test := range map[string]struct {
		got, want bool
	}{
		"everyone, from words that say half":       {unconfirmed(everyone("Müşterilerin yarısına")), true},
		"everyone, from 'all products'":            {unconfirmed(everyone("İndirim tüm ürünlerde geçerli")), true},
		"everyone, as a pure assumption":           {unconfirmed(everyone()), true},
		"everyone, after the marketer accepted it": {unconfirmed(everyone("Müşterilerin yarısına"), "Herkese gönder"), false},
		"everyone, cited from an answer":           {unconfirmed(everyone("Tüm müşterilerimize"), "Tüm müşterilerimize"), false},
		"15 per cent, from words that name it":     {unconfirmed(offer(15, "%15 indirim", "yüzde on beş")), false},
		"10 per cent, from words that say 15":      {unconfirmed(offer(10, "%10 indirim", "yüzde on beş")), true},
		"20 per cent, from words with no number":   {unconfirmed(offer(20, "%20 indirim", "İndirim tüm ürünlerde geçerli")), true},
		// "Son 30 gün" is a period: its 30 is not a discount of 30 per cent.
		"30 per cent, after choosing a period of 30":  {unconfirmed(offer(30, "%30 indirim", "İndirim tüm ürünlerde geçerli"), "Son 30 gün"), true},
		"20 per cent, as the bare answer to how much": {unconfirmed(offer(20, "%20 indirim", "İndirim tüm ürünlerde geçerli"), "20"), false},
		"30 per cent, after saying it with the sign":  {unconfirmed(offer(30, "%30 indirim", "İndirim tüm ürünlerde geçerli"), "%30 olsun"), false},
		// The text of a promise cannot name a number its words do not.
		"a number hidden in the text of a promise":   {unconfirmed(offer(0, "%20 indirim", "İndirim tüm ürünlerde geçerli")), true},
		"a free delivery above an amount nobody set": {unconfirmed(offer(0, "500 TL üzeri ücretsiz kargo", "Kargo bedava")), true},
		"20 per cent, after the marketer chose it":   {unconfirmed(offer(20, "%20 indirim", "İndirim tüm ürünlerde geçerli"), "%20 indirim"), false},
		// A promise with no number is the marketer's when their words name it.
		// An assumption the model adds beside them does not take it away, and
		// words that only stand near it do not make it theirs.
		"a promise in the marketer's words":           {unconfirmed(offer(0, "Kargo bedava", "Kargo bedava")), false},
		"their promise, with an assumption beside it": {unconfirmed(widened), false},
		"a promise the model pinned on other words":   {unconfirmed(offer(0, "Ücretsiz kargo", "kampanya yapalım")), true},
		"their promise, with a second one beside it":  {unconfirmed(offer(0, "Kargo bedava ve hediye çeki", "Kargo bedava")), true},
		"their promise in other words needs one tap":  {unconfirmed(offer(0, "Ücretsiz kargo", "Kargo bedava")), true},
		"a promise with no number, as an assumption":  {unconfirmed(assumed), true},
		"that promise, after it was accepted":         {unconfirmed(assumed, "Ücretsiz kargo"), false},
	} {
		if test.got != test.want {
			t.Errorf("%s: unconfirmed is %v, want %v", name, test.got, test.want)
		}
	}

	// An assumption is kept only for who and for what is promised; at most
	// three alternatives and two questions are kept; a question that was
	// answered is not asked again; unused words are marked in the brief.
	many := []string{"A", "B", " ", "C", "D"}
	plan, err := campaign.Build(brief, llm.Plan{
		Rules: []llm.Rule{
			{Kind: "event", Event: "purchase", Period: last(90), Assumed: "Dönemi yazmadın, son 90 günü aldım.", Alternatives: many},
			{Kind: "tone", Phrases: []string{"Samimi olsun"}, Assumed: "Samimi bir dil seçtim.", Alternatives: many},
			{Kind: "topic", Assumed: "Konuyu ben seçtim."},
		},
		Questions: []llm.Question{
			{Kind: "who", Question: "Kime?", Answers: many}, {Kind: "discount", Phrase: "İndirim", Question: "Ne kadar?", Answers: many},
			{Kind: "missing", Phrase: "yarısına", Question: "Hangi yarısı?"}, {Kind: "missing", Phrase: "Kargo", Question: "Dördüncü soru?"},
		},
		Unused: []llm.Unused{{Phrase: "Kargo bedava", Why: "Kargo için kural yok."}, {Phrase: "istekte olmayan söz", Why: "Neden."}},
	}, []campaign.Answer{{Kind: "question", About: "who", Answer: "Son 90 günde alışveriş yapanlara"}}, cities)
	if err != nil {
		t.Fatal(err)
	}
	want := campaign.Plan{
		Rules: []campaign.Rule{
			{Kind: "event", Event: "purchase", Period: &campaign.Period{FromDaysAgo: 90}, Assumed: "Dönemi yazmadın, son 90 günü aldım.", Alternatives: []string{"A", "B", "C"}},
			{Kind: "tone"},
		},
		Questions: []campaign.Question{
			{Kind: "discount", Phrase: "İndirim", Text: "Ne kadar?", Answers: []string{"A", "B", "C"}},
			{Kind: "missing", Phrase: "yarısına", Text: "Hangi yarısı?", Answers: []string{}},
		},
		// A promise the model says it left out waits for the marketer.
		Unused: []campaign.Unused{{Phrase: "Kargo bedava", Why: "Kargo için kural yok.", Unconfirmed: true}, {Phrase: "", Why: "Neden."},
			// What the plan lost is found also while something is asked.
			{Phrase: "yüzde on beş", Why: "Bu söz için bir kural kurmadım; kime, hangi kanaldan ya da hangi sözle gideceğini değiştiriyor olabilir.", Unconfirmed: true}},
	}
	plan.Parts = nil
	marked := ""
	full, _ := campaign.Build(brief, llm.Plan{Unused: []llm.Unused{{Phrase: "Kargo bedava", Why: "x"}}, Rules: []llm.Rule{{Kind: "everyone", Phrases: []string{"Müşterilerin"}}}}, nil, cities)
	for _, part := range full.Parts {
		if part.Unused == 1 {
			marked += part.Text
		}
	}
	if !reflect.DeepEqual(plan, want) || marked != "Kargo bedava" {
		t.Errorf("got  %+v\nwant %+v\nthe words marked as unused: %q", plan, want, marked)
	}
}

// promised is the offer with the weekend of the brief, which is a condition
// of the promise (weekend_test.go): a plan without it is refused.
func promised(brief string, offer llm.Rule) llm.Rule {
	if strings.HasPrefix(brief, "Haftasonuna") {
		offer.Text, offer.Phrases = "Haftasonuna özel "+offer.Text, append(offer.Phrases, "Haftasonuna özel")
	}
	return offer
}

// proposer is a model that asks who and how much, and uses what it is
// answered. It also keeps asking who, as a model may: the backend drops it.
func proposer(asked llm.Asked) llm.Plan {
	plan := llm.Plan{Questions: []llm.Question{{Kind: "who", Question: "Kime gitsin?", Answers: []string{"Herkese", "Sepetinde ürün bekleyenlere"}}}}
	discount := llm.Question{Kind: "discount", Phrase: "indirim", Question: "İndirim ne kadar olsun?", Answers: []string{"%10", "%20"}}
	for _, answer := range asked.Answers {
		switch said := answer.Answer; {
		case said == "Herkese":
			plan.Rules = append(plan.Rules, llm.Rule{Kind: "everyone", Phrases: []string{said}})
		case said == "Sepetinde ürün bekleyenlere":
			plan.Rules = append(plan.Rules, llm.Rule{Kind: "event", Event: "cart_add", Period: last(7), Phrases: []string{said}})
		case strings.Contains(said, "%20"):
			discount = llm.Question{}
			plan.Rules = append(plan.Rules, promised(asked.Brief, llm.Rule{Kind: "offer", Text: "%20 indirim", Percent: 20, Phrases: []string{said}}))
		case strings.Contains(said, "on beş"):
			discount = llm.Question{}
			plan.Rules = append(plan.Rules, promised(asked.Brief, llm.Rule{Kind: "offer", Text: "%15 indirim", Percent: 15, Phrases: []string{said}}))
		}
	}
	if discount.Kind != "" {
		plan.Questions = append(plan.Questions, discount)
	}
	if strings.HasPrefix(asked.Brief, "Haftasonuna") {
		plan.Rules = append(plan.Rules, llm.Rule{Kind: "topic", Phrases: []string{"Haftasonuna"}})
	}
	return plan
}

// An answer is given on the same campaign: the brief stays, the plan is made
// again from the brief and the answers, what was answered is not asked
// again, and an answer can be changed or taken back.
func TestAnAnswerMakesThePlanAgainAndIsNotAskedTwice(t *testing.T) {
	pool := witnessed(t)
	ctx := context.Background()
	writer := fakeWriter{plans: proposer}
	var id int64
	const brief = "Haftasonuna özel indirim yapalım."
	if err := pool.QueryRow(ctx, "INSERT INTO campaigns (brief) VALUES ($1) RETURNING id", brief).Scan(&id); err != nil {
		t.Fatal(err)
	}
	questions := func(view campaign.View) (texts []string) {
		for _, q := range view.Questions {
			texts = append(texts, q.Text)
		}
		return texts
	}
	say := func(said campaign.Said) campaign.View {
		t.Helper()
		if err := campaign.Say(ctx, pool, id, said); err != nil {
			t.Fatalf("%+v: %v", said, err)
		}
		return prepared(t, pool, writer, id)
	}

	view := prepared(t, pool, writer, id)
	if view.Status != campaign.Asking || !reflect.DeepEqual(questions(view), []string{"Kime gitsin?", "İndirim ne kadar olsun?"}) || view.Audience != nil {
		t.Fatalf("at first: %q, questions %q", view.Status, questions(view))
	}
	// A tap on a ready answer. The question about who is settled; the model
	// asks it again and the backend does not pass it on.
	view = say(campaign.Said{Version: view.Version, Question: 1, Text: "Herkese"})
	if view.Status != campaign.Asking || !reflect.DeepEqual(questions(view), []string{"İndirim ne kadar olsun?"}) || view.Brief != brief ||
		len(view.Rules) != 2 || view.Rules[0].Reading != "Bütün müşteriler" || view.Rules[0].Answer != "Herkese" || view.Rules[0].Unconfirmed {
		t.Fatalf("after the first answer: %q, questions %q, rules %+v", view.Status, questions(view), view.Rules)
	}
	// An answer typed in the marketer's own words, on more than one line.
	view = say(campaign.Said{Version: view.Version, Question: 1, Text: "  yüzde on beş\n olsun "})
	want := []campaign.Answer{
		{Kind: "question", About: "who", Question: "Kime gitsin?", Options: []string{"Herkese", "Sepetinde ürün bekleyenlere"}, Answer: "Herkese"},
		{Kind: "question", About: "discount", Question: "İndirim ne kadar olsun?", Options: []string{"%10", "%20"}, Answer: "yüzde on beş olsun"},
	}
	if view.Status != campaign.Chosen || len(view.Questions) != 0 || !reflect.DeepEqual(view.Answers, want) ||
		view.Audience == nil || view.Audience.Matching != 10 || view.Rules[1].Reading != "Mesajda verilecek söz: Haftasonuna özel %15 indirim" || view.Rules[1].Unconfirmed {
		t.Fatalf("after both answers: %q, questions %q, answers %+v, rules %+v", view.Status, questions(view), view.Answers, view.Rules)
	}
	// What a promise is called on the screen and for the writer of the texts
	// is the model's text only when it names the percentage and no number
	// the marketer did not write: "up to 40 per cent" stays, and is less
	// than "40 per cent"; a text with another number is written by code.
	// The words must be the marketer's own too: what the model puts beside
	// them ("tüm ürünlerde") is not kept.
	for text, want := range map[string]string{
		"%40 indirim":                     "%40 indirim",
		"Tüm ürünlerde %40 indirim":       "%40 indirim",
		"%50 indirim":                     "%40 indirim",
		"3 al 2 öde ve %40 indirim":       "%40 indirim",
		"Büyük indirim":                   "%40 indirim",
		"%40 indirim, 500 TL üzeri kargo": "%40 indirim",
	} {
		plan, err := campaign.Build("Herkese %40 indirim.", llm.Plan{Rules: []llm.Rule{{Kind: "offer", Percent: 40, Text: text, Phrases: []string{"%40 indirim"}}}}, nil, cities)
		if err != nil || plan.Rules[0].Text != want || plan.Rules[0].Unconfirmed {
			t.Errorf("a promise of 40 per cent called %q is shown as %+v (%v), want %q", text, plan.Rules, err, want)
		}
	}
	// A condition that stands beside the promise in the brief is a part of
	// it. A plan whose promise lost it goes back to the model: the owner's
	// own trial ended in a flat "%40 indirim" that nothing stopped.
	for _, test := range []struct {
		brief, text string
		phrases     []string
		want        string
	}{
		{"Herkese %40'a varan indirim.", "%40'a varan indirim", []string{"%40'a varan indirim"}, "%40'a varan indirim"},
		{"Herkese %40'a varan indirim.", "%40 indirim", []string{"%40'a varan indirim"}, ""},
		{"Herkese %40'a varan indirim.", "Tüm ürünlerde %40 indirim", []string{"%40'a varan indirim"}, ""},
		{"Herkese 500 TL üzeri alışverişlerde %10 indirim.", "500 TL üzeri alışverişlerde %10 indirim", []string{"500 TL üzeri alışverişlerde %10 indirim"}, "500 TL üzeri alışverişlerde %10 indirim"},
		{"Herkese 500 TL üzeri alışverişlerde %10 indirim.", "%10 indirim", []string{"%10 indirim"}, ""},
		{"Herkese hafta içi 10-12 arası %10 indirim.", "hafta içi 10-12 arası %10 indirim", []string{"hafta içi 10-12 arası %10 indirim"}, "hafta içi 10-12 arası %10 indirim"},
		{"Herkese hafta içi 10-12 arası %10 indirim.", "%10 indirim", []string{"%10 indirim"}, ""},
	} {
		plan, err := campaign.Build(test.brief, llm.Plan{Rules: []llm.Rule{{Kind: "everyone", Phrases: []string{"Herkese"}}, {Kind: "offer", Percent: 10 + 30*strings.Count(test.brief, "%40"), Text: test.text, Phrases: test.phrases}}}, nil, cities)
		var mismatch campaign.Mismatch
		switch {
		case test.want == "" && !errors.As(err, &mismatch):
			t.Errorf("%q with the promise %q: %v, %+v; want it refused for the lost condition", test.brief, test.text, err, plan.Rules)
		case test.want != "" && (err != nil || plan.Rules[1].Text != test.want):
			t.Errorf("%q with the promise %q: %v, %+v", test.brief, test.text, err, plan.Rules)
		}
	}
	// The words that choose people are not a condition of the promise.
	if _, err := campaign.Build("Son 1 yılda 500 TL üzeri harcayanlara %10 indirim.", llm.Plan{Rules: []llm.Rule{
		{Kind: "spend", MinTotal: 500, Period: llm.Period{FromDaysAgo: 365}, Phrases: []string{"Son 1 yılda", "500 TL üzeri harcayanlara"}},
		{Kind: "offer", Percent: 10, Text: "%10 indirim", Phrases: []string{"%10 indirim"}}}}, nil, cities); err != nil {
		t.Errorf("an amount that chooses people was taken for a condition of the promise: %v", err)
	}
	// A model that says 15 and writes "%50" cannot get the 50 on the screen or into a text.
	if plan, err := campaign.Build("yüzde on beş", llm.Plan{Rules: []llm.Rule{{Kind: "everyone"}, {Kind: "offer", Percent: 15, Text: "%50 indirim", Phrases: []string{"yüzde on beş"}}}}, nil, cities); err != nil || plan.Rules[1].Text != "%15 indirim" {
		t.Errorf("a promise of 15 per cent with another text: %+v, %v", plan.Rules, err)
	}
	// An answer is changed later, and another taken back: its question returns.
	view = say(campaign.Said{Version: view.Version, Answer: 1, Text: "Sepetinde ürün bekleyenlere"})
	if view.Status != campaign.Chosen || view.Audience.Matching != 8 || view.Answers[0].Answer != "Sepetinde ürün bekleyenlere" {
		t.Fatalf("after the change: %q, audience %+v, answers %+v", view.Status, view.Audience, view.Answers)
	}
	view = say(campaign.Said{Version: view.Version, Answer: 2})
	if view.Status != campaign.Asking || !reflect.DeepEqual(questions(view), []string{"İndirim ne kadar olsun?"}) || len(view.Answers) != 1 {
		t.Fatalf("after taking an answer back: %q, questions %q, answers %+v", view.Status, questions(view), view.Answers)
	}

	// What is said about nothing on the campaign, or about an older version
	// of it, changes nothing.
	for name, test := range map[string]struct {
		said campaign.Said
		want error
	}{
		"an older version":         {campaign.Said{Version: view.Version - 1, Question: 1, Text: "%20"}, campaign.ErrChanged},
		"a question there is not":  {campaign.Said{Version: view.Version, Question: 2, Text: "%20"}, campaign.ErrNoSuch},
		"an empty answer":          {campaign.Said{Version: view.Version, Question: 1, Text: "  "}, campaign.ErrNoSuch},
		"an answer far too long":   {campaign.Said{Version: view.Version, Question: 1, Text: strings.Repeat("ş", campaign.MaxAnswerLength+1)}, campaign.ErrNoSuch},
		"a rule with no proposal":  {campaign.Said{Version: view.Version, Rule: 1}, campaign.ErrNoSuch},
		"a choice that is not one": {campaign.Said{Version: view.Version, Rule: 1, Text: "Son 5 yıl"}, campaign.ErrNoSuch},
		"nothing at all":           {campaign.Said{Version: view.Version}, campaign.ErrNoSuch},
	} {
		if err := campaign.Say(ctx, pool, id, test.said); !errors.Is(err, test.want) {
			t.Errorf("%s: %v, want %v", name, err, test.want)
		}
	}
	if err := campaign.Say(ctx, pool, 999, campaign.Said{Version: 1, Question: 1, Text: "x"}); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("a campaign there is not: %v", err)
	}

	// The same tap arriving eight times at once is one answer.
	var taps sync.WaitGroup
	results := make([]error, 8)
	for i := range results {
		taps.Go(func() {
			results[i] = campaign.Say(ctx, pool, id, campaign.Said{Version: view.Version, Question: 1, Text: "%20"})
		})
	}
	taps.Wait()
	taken := 0
	for _, err := range results {
		if err == nil {
			taken++
		} else if !errors.Is(err, campaign.ErrChanged) {
			t.Errorf("a tap that came second: %v, want ErrChanged", err)
		}
	}
	view = prepared(t, pool, writer, id)
	if taken != 1 || len(view.Answers) != 2 || view.Status != campaign.Chosen {
		t.Fatalf("%d of 8 taps were taken; answers %+v, status %q", taken, view.Answers, view.Status)
	}

	// The answers reach the texts' writer too, with the promise. What can be
	// changed after the texts is in approve_test.go.
	var got llm.Asked
	writer.plans, writer.sees = proposer, func(asked llm.Asked) { got = asked }
	if err := campaign.StartWriting(ctx, pool, id, noon); err != nil {
		t.Fatal(err)
	}
	if view = prepared(t, pool, writer, id); view.Status != campaign.Ready || got.Offer != "Haftasonuna özel %20 indirim" || len(got.Answers) != 2 || got.Answers[1].Answer != "%20" {
		t.Errorf("the writer of the texts saw %+v; status %q", got, view.Status)
	}
}

// "Everyone" and a discount that the model proposed by itself do not get
// past the audience step until the marketer has accepted them, whatever the
// screen does: the backend refuses to write the texts.
func TestAProposalOfTheModelDoesNotPassUntilItIsAccepted(t *testing.T) {
	pool := witnessed(t)
	ctx := context.Background()
	const brief = "Müşterilerin yarısına indirim gönderelim. Yüzdeyi sen belirle."
	// A model that says "everyone" for words that do not say it, chooses a
	// percentage by itself, and changes neither when it is answered.
	writer := fakeWriter{plans: func(asked llm.Asked) llm.Plan {
		offer := llm.Rule{Kind: "offer", Text: "%15 indirim", Percent: 15, Phrases: []string{"Yüzdeyi sen belirle"},
			Assumed: "Yüzdeyi bana bıraktın, %15 seçtim.", Alternatives: []string{"%10 indirim", "%20 indirim"}}
		for _, answer := range asked.Answers {
			if answer.Answer == "%20 indirim" {
				offer.Text, offer.Percent = "%20 indirim", 20
			}
		}
		return llm.Plan{Rules: []llm.Rule{{Kind: "everyone", Phrases: []string{"Müşterilerin yarısına"}}, offer}}
	}}
	var id int64
	if err := pool.QueryRow(ctx, "INSERT INTO campaigns (brief) VALUES ($1) RETURNING id", brief).Scan(&id); err != nil {
		t.Fatal(err)
	}
	refused := func(view campaign.View, when string) {
		t.Helper()
		var texts int
		err := campaign.StartWriting(ctx, pool, id, noon)
		pool.QueryRow(ctx, "SELECT count(*) FROM texts").Scan(&texts)
		if !errors.Is(err, campaign.ErrUnconfirmed) || texts != 0 {
			t.Fatalf("%s: asking for the texts gave %v and %d texts, want ErrUnconfirmed and none; rules %+v", when, err, texts, view.Rules)
		}
	}
	view := prepared(t, pool, writer, id)
	if view.Status != campaign.Chosen || !view.Rules[0].Unconfirmed || !view.Rules[1].Unconfirmed || view.Audience.Matching != 10 {
		t.Fatalf("at first: %q, rules %+v", view.Status, view.Rules)
	}
	refused(view, "with nothing accepted")

	// "Everyone" is accepted; the discount is still the model's own.
	if err := campaign.Say(ctx, pool, id, campaign.Said{Version: view.Version, Rule: 1}); err != nil {
		t.Fatal(err)
	}
	view = prepared(t, pool, writer, id)
	if view.Rules[0].Unconfirmed || !view.Rules[1].Unconfirmed {
		t.Fatalf("after accepting everyone: rules %+v", view.Rules)
	}
	refused(view, "with only everyone accepted")

	// Another percentage is chosen with one tap: that is the marketer's word.
	if err := campaign.Say(ctx, pool, id, campaign.Said{Version: view.Version, Rule: 2, Text: "%20 indirim"}); err != nil {
		t.Fatal(err)
	}
	view = prepared(t, pool, writer, id)
	if view.Rules[0].Unconfirmed || view.Rules[1].Unconfirmed || view.Rules[1].Reading != "Mesajda verilecek söz: %20 indirim" {
		t.Fatalf("after choosing 20: rules %+v", view.Rules)
	}
	if err := campaign.StartWriting(ctx, pool, id, noon); err != nil {
		t.Errorf("with both accepted: %v", err)
	}
}
