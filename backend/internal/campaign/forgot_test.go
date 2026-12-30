package campaign_test

import (
	"errors"
	"strings"
	"testing"

	"campaign/internal/campaign"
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
	// the screen strikes them through and says that no rule was made.
	bare := with(func(rules []llm.Rule) []llm.Rule { return append(rules[:1:1], rules[2:]...) })
	plan, err := campaign.Build(sampleBrief, bare, nil, cities)
	if err != nil || len(plan.Unused) != 1 || plan.Unused[0].Phrase != "alışveriş" {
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
func TestARefusedPlanGoesBackToTheModelOnce(t *testing.T) {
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
		if len(told) != 2 || told[0] != "" || !strings.Contains(told[1], "negated") {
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
