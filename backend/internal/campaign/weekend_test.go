package campaign_test

import (
	"errors"
	"regexp"
	"testing"

	"campaign/internal/campaign"
	"campaign/internal/llm"
)

var toAll = regexp.MustCompile(`[Hh]erkese`)

// The weekend is a condition of the promise as the weekdays are. A promise
// that lost it would let "hafta içi %10 indirim" pass as what was asked for:
// the check holds a text to the promise of the plan.
func TestAPromiseForTheWeekendKeepsTheWeekend(t *testing.T) {
	for _, test := range []struct {
		brief, text string
		phrases     []string
		want        string
	}{
		{"Herkese hafta sonuna özel %10 indirim.", "hafta sonuna özel %10 indirim", []string{"hafta sonuna özel %10 indirim"}, "hafta sonuna özel %10 indirim"},
		{"Herkese hafta sonuna özel %10 indirim.", "%10 indirim", []string{"%10 indirim"}, ""},
		// Written in one word, and apart from the promise.
		{"Haftasonuna özel herkese %10 indirim.", "Haftasonuna özel %10 indirim", []string{"Haftasonuna özel", "%10 indirim"}, "Haftasonuna özel %10 indirim"},
		{"Haftasonuna özel herkese %10 indirim.", "%10 indirim", []string{"%10 indirim"}, ""},
	} {
		plan, err := campaign.Build(test.brief, llm.Plan{Rules: []llm.Rule{
			{Kind: "everyone", Phrases: []string{toAll.FindString(test.brief)}},
			{Kind: "offer", Percent: 10, Text: test.text, Phrases: test.phrases}}}, nil, cities)
		var mismatch campaign.Mismatch
		switch {
		case test.want == "" && !errors.As(err, &mismatch):
			t.Errorf("%q with the promise %q: %v; want it refused for the lost weekend", test.brief, test.text, err)
		case test.want != "" && (err != nil || plan.Rules[1].Text != test.want):
			t.Errorf("%q with the promise %q: %v, %+v", test.brief, test.text, err, plan.Rules)
		}
	}
	// A weekend that chooses the people, or that is only when the marketer
	// writes, is no condition of a promise.
	for brief, rules := range map[string][]llm.Rule{
		"Hafta sonu herkese yeni sezonu duyur.": {{Kind: "everyone", Phrases: []string{"herkese"}}, {Kind: "topic", Phrases: []string{"yeni sezonu duyur"}}},
	} {
		if _, err := campaign.Build(brief, llm.Plan{Rules: rules}, nil, cities); err != nil {
			t.Errorf("%q: %v", brief, err)
		}
	}
}
