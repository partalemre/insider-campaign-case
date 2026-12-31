package campaign_test

import (
	"errors"
	"strings"
	"testing"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/llm"
)

// In the demo these passed without a word: the buyers were chosen instead
// of the non-buyers, the city was left out, one of the two conditions was
// left out. Each is a plan that fits its own words and not the brief. Code
// refuses it, with a sentence for the marketer and one for the model.
func TestAPlanThatTurnsTheBriefAroundOrForgetsHalfOfItIsRefused(t *testing.T) {
	with := func(change func(rules []llm.Rule) []llm.Rule) llm.Plan {
		return llm.Plan{Rules: change(samplePlan().Rules)}
	}
	for name, test := range map[string]struct {
		plan llm.Plan
		why  string // "" when the plan is right
	}{
		"the plan of the case": {samplePlan(), ""},
		"those who bought, where the brief says who did not": {with(func(rules []llm.Rule) []llm.Rule {
			rules[1].Negated = false
			return rules
		}), "tersi"},
		"the city is left out": {with(func(rules []llm.Rule) []llm.Rule {
			return append(rules[:2:2], rules[3:]...)
		}), "İstanbul"},
		"the city is left out, and its words are given to the cart rule": {with(func(rules []llm.Rule) []llm.Rule {
			rules[0].Phrases = append(rules[0].Phrases, "İstanbul'daki kullanıcılara")
			return append(rules[:2:2], rules[3:]...)
		}), "İstanbul"},
		"\"did not buy\" is left out, and its words are given to the cart rule": {with(func(rules []llm.Rule) []llm.Rule {
			rules[0].Phrases = []string{"Son 30 günde sepetine ürün ekleyip alışveriş yapmayan"}
			return append(rules[:1:1], rules[2:]...)
		}), "alışveriş"},
		"the cart is left out, and its words are given to the other rule": {with(func(rules []llm.Rule) []llm.Rule {
			rules[1].Phrases = []string{"Son 30 günde sepetine ürün ekleyip alışveriş yapmayan"}
			return rules[1:]
		}), "sepetine"},
	} {
		_, err := campaign.Build(sampleBrief, test.plan, nil, cities)
		var mismatch campaign.Mismatch
		switch {
		case test.why == "" && err != nil:
			t.Errorf("%s: refused: %v", name, err)
		case test.why != "" && (!errors.As(err, &mismatch) || !strings.Contains(mismatch.Why, test.why) || mismatch.ForModel == ""):
			t.Errorf("%s: %v (%q), want it refused with a sentence about %q", name, err, mismatch.Why, test.why)
		}
	}

	// A plan that says so is not refused: the city under "unused" with a
	// reason, or as the topic of the message.
	said := with(func(rules []llm.Rule) []llm.Rule { return append(rules[:2:2], rules[3:]...) })
	said.Unused = []llm.Unused{{Phrase: "İstanbul'daki kullanıcılara", Why: "Şehre göre seçemiyorum."}}
	if plan, err := campaign.Build(sampleBrief, said, nil, cities); err != nil || len(plan.Unused) != 1 {
		t.Errorf("the city under unused: %v, %+v", err, plan.Unused)
	}
	// Words about buying that no phrase covers at all are not lost either:
	// the screen strikes them through, and the marketer has to go on without them.
	bare := with(func(rules []llm.Rule) []llm.Rule { return append(rules[:1:1], rules[2:]...) })
	plan, err := campaign.Build(sampleBrief, bare, nil, cities)
	if err != nil || len(plan.Unused) != 1 || plan.Unused[0].Phrase != "alışveriş yapmayan" || !plan.Unused[0].Unconfirmed {
		t.Errorf("\"did not buy\" covered by nothing: %v, unused %+v", err, plan.Unused)
	}
	// A city is a word of its own, with the endings a place takes: a brief
	// about bright colours does not name the city of Aydın.
	aydin := map[string]bool{"Aydın": true, "İstanbul": true}
	everyone := llm.Plan{Rules: []llm.Rule{{Kind: "everyone", Phrases: []string{"Herkese"}}}}
	if _, err := campaign.Build("Herkese aydınlık renkleri duyur.", everyone, nil, aydin); err != nil {
		t.Errorf("\"aydınlık\" was read as the city: %v", err)
	}
	for _, brief := range []string{"Herkese Aydın mağazamızı duyur.", "Herkese Aydınlı müşterilerimizi anlat.", "Herkese Aydın'daki mağazayı duyur."} {
		if _, err := campaign.Build(brief, everyone, nil, aydin); err == nil {
			t.Errorf("%q names a city that no rule uses, and passed", brief)
		}
	}
	// "Except Ankara" read as "in Ankara": the opposite again.
	except := func(excluded bool, phrase string) llm.Plan {
		return llm.Plan{Rules: []llm.Rule{{Kind: "city", Cities: []string{"Ankara"}, Excluded: excluded, Phrases: []string{phrase}}}}
	}
	for brief, phrase := range map[string]string{
		"Ankara dışındaki herkese haber ver.": "Ankara", "Ankara hariç herkese haber ver.": "Ankara hariç", "Herkese haber ver, Ankara'dakiler hariç.": "Ankara'dakiler",
	} {
		var mismatch campaign.Mismatch
		if _, err := campaign.Build(brief, except(false, phrase), nil, cities); !errors.As(err, &mismatch) || !strings.Contains(mismatch.Why, "tersi") {
			t.Errorf("%q with the city selected: %v", brief, err)
		}
		if _, err := campaign.Build(brief, except(true, phrase), nil, cities); err != nil {
			t.Errorf("%q with the city left out: %v", brief, err)
		}
	}
	// A plan with no audience at all claims nothing: who is asked.
	if plan, err := campaign.Build(sampleBrief, llm.Plan{Rules: samplePlan().Rules[3:]}, nil, cities); err != nil || len(plan.Questions) != 1 {
		t.Errorf("a plan with no audience: %v, questions %+v", err, plan.Questions)
	}
}

// A plan that is refused goes back to the model once, with the reason. A
// model that corrects itself gives a campaign; one that does not, a
// campaign that says what was wrong, in the marketer's language.
// A model that corrects itself is asked twice; one that repeats itself is
// asked campaign.Attempts times, and then the marketer is told.
func TestARefusedPlanGoesBackToTheModelAtMostTwice(t *testing.T) {
	pool := witnessed(t)
	wrong := samplePlan()
	wrong.Rules = append([]llm.Rule{}, wrong.Rules...)
	wrong.Rules[1].Negated = false
	for name, corrects := range map[string]bool{"a model that corrects itself": true, "a model that repeats itself": false} {
		var told []string
		id := newCampaign(t, pool)
		view := prepared(t, pool, fakeWriter{plans: func(asked llm.Asked) llm.Plan {
			told = append(told, asked.Feedback)
			if corrects && asked.Feedback != "" {
				return samplePlan()
			}
			return wrong
		}}, id)
		if want := map[bool]int{true: 2, false: campaign.Attempts}[corrects]; len(told) != want || told[0] != "" || !strings.Contains(told[len(told)-1], "negated") {
			t.Errorf("%s: the model was told %q", name, told)
		}
		switch {
		case corrects && (view.Status != campaign.Chosen || view.Audience.Matching != 7):
			t.Errorf("%s: status %q (%s), audience %+v", name, view.Status, view.Error, view.Audience)
		case !corrects && (view.Status != campaign.Failed || !strings.Contains(view.Error, "tersi") || view.Audience != nil):
			t.Errorf("%s: status %q, error %q", name, view.Status, view.Error)
		}
	}
}

// The period the brief names is the period of the rule that cites it, a
// period no rule counts is said to be unused, and a reason never says what
// the message will contain: it is not written yet.
func TestAPeriodOfTheBriefIsCountedOrSaidToBeUnused(t *testing.T) {
	const brief = "30 gündür sipariş vermeyen kadınlara %40'a varan indirimi sadece SMS ile duyur."
	rest := []llm.Rule{
		{Kind: "gender", Gender: "female", Phrases: []string{"kadınlara"}},
		{Kind: "offer", Percent: 40, Text: "%40'a varan indirim", Phrases: []string{"%40'a varan indirimi"}},
		{Kind: "channel", Channel: db.SMS, Phrases: []string{"sadece SMS ile"}},
	}
	never := llm.Rule{Kind: "event", Event: db.Purchase, Negated: true, Period: llm.Period{AllTime: true}}
	month := llm.Rule{Kind: "event", Event: db.Purchase, Negated: true, Period: llm.Period{FromDaysAgo: 30}}

	// Read as "never ordered", with the period's words cited: refused.
	never.Phrases = []string{"30 gündür sipariş vermeyen"}
	var mismatch campaign.Mismatch
	if _, err := campaign.Build(brief, llm.Plan{Rules: append([]llm.Rule{never}, rest...)}, nil, cities); !errors.As(err, &mismatch) || !strings.Contains(mismatch.Why, "30 gündür") {
		t.Errorf("\"30 gündür\" read as never: %v", err)
	}
	// The same with the period's words left out: the screen says so.
	never.Phrases = []string{"sipariş vermeyen"}
	plan, err := campaign.Build(brief, llm.Plan{Rules: append([]llm.Rule{never}, rest...)}, nil, cities)
	if err != nil || len(plan.Unused) != 1 || plan.Unused[0].Phrase != "30 gündür" {
		t.Errorf("\"30 gündür\" that no rule counts: %v, unused %+v", err, plan.Unused)
	}
	// Read right, cited or not: nothing to say.
	for _, phrases := range [][]string{{"30 gündür sipariş vermeyen"}, {"sipariş vermeyen"}} {
		month.Phrases = phrases
		plan, err := campaign.Build(brief, llm.Plan{Rules: append([]llm.Rule{month}, rest...)}, nil, cities)
		if err != nil || len(plan.Unused) != 0 || plan.Rules[2].Text != "%40'a varan indirim" {
			t.Errorf("the period read right, citing %q: %v, unused %+v, rules %+v", phrases, err, plan.Unused, plan.Rules)
		}
	}

	// The owner's trial: "mesaja bugün yazmadım", and the SMS said "Bugün".
	// Nor is a reason shown that says the time of a sending cannot be
	// chosen: since decision 60 it can (the model's instruction is older).
	plan, err = campaign.Build("Bugün kadınlar günü. Kadınlara %10 indirim.", llm.Plan{
		Rules: []llm.Rule{{Kind: "gender", Gender: "female", Phrases: []string{"Kadınlara"}}, {Kind: "offer", Percent: 10, Text: "%10 indirim", Phrases: []string{"%10 indirim"}}},
		Unused: []llm.Unused{
			{Phrase: "Bugün", Why: "Mesaja “bugün” yazmadım; indirim bir güne bağlı değil."},
			{Phrase: "kadınlar günü", Why: "Gönderim zamanı seçilemez; onaylayınca hemen gider."},
		},
	}, nil, cities)
	if err != nil || len(plan.Unused) != 2 || strings.Contains(plan.Unused[0].Why, "yazmadım") || strings.Contains(plan.Unused[1].Why, "Gönderim zamanı") {
		t.Errorf("a reason that speaks of the text, and one of the time of sending: %v, %+v", err, plan.Unused)
	}
}
