package campaign_test

import (
	"fmt"
	"strings"
	"testing"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/llm"
)

// restsOn writes the claims of a text as "words ← the marketer's words", an
// answer with its number, in the order they are read.
func restsOn(claims []campaign.Claim) string {
	var all []string
	for _, claim := range claims {
		var from []string
		for _, ground := range claim.From {
			if ground.Answer > 0 {
				from = append(from, fmt.Sprintf("%d:%s", ground.Answer, ground.Words))
			} else {
				from = append(from, ground.Words)
			}
		}
		all = append(all, claim.Words+" ← "+strings.Join(from, " + "))
	}
	return strings.Join(all, " | ")
}

func TestWhatATextSaysRestsOnTheMarketersWords(t *testing.T) {
	offer := func(text string, percent int) llm.Rule {
		return llm.Rule{Kind: "offer", Text: text, Percent: percent, Phrases: []string{text}}
	}
	for name, test := range map[string]struct {
		brief string
		rules []llm.Rule
		body  string
		want  string
	}{
		"the promise, as long as it is written": {"Herkese %30 indirim hatırlatması gönder.", []llm.Rule{offer("%30 indirim", 30)},
			"sepetin bekliyor. Alışverişini tamamlarsan %30 indirim senin.", "%30 indirim ← %30 indirim"},
		"written another way, in large letters": {"Herkese %30 indirim yap.", []llm.Rule{offer("%30 indirim", 30)},
			"İNDİRİM ZAMANI: Yüzde otuz İNDİRİM senin.", "Yüzde otuz İNDİRİM ← %30 indirim"},
		"the time of the promise": {"Herkese bu hafta sonu için %15 indirim.", []llm.Rule{offer("bu hafta sonu için %15 indirim", 15)},
			"hafta sonuna özel %15 indirim seni bekliyor.", "hafta sonuna özel %15 indirim ← bu hafta sonu için %15 indirim"},
		"the promise and its time are one": {"Herkese hafta sonuna özel %20 indirim.", []llm.Rule{offer("hafta sonuna özel %20 indirim", 20)},
			"hafta sonuna özel %20 indirim seni bekliyor.", "hafta sonuna özel %20 indirim ← hafta sonuna özel %20 indirim"},
		"the promise without its time": {"Herkese hafta sonuna özel %20 indirim.", []llm.Rule{offer("hafta sonuna özel %20 indirim", 20)},
			"%20 indirim seni bekliyor.", ""},
		"a condition": {"Herkese %40'a varan indirim.", []llm.Rule{offer("%40'a varan indirim", 40)},
			"%40'a varan indirim başladı.", "%40'a varan indirim ← %40'a varan indirim"},
		"a condition away from the percentage": {"Herkese hafta içi %10 indirim.", []llm.Rule{offer("hafta içi %10 indirim", 10)},
			"%10 indirim seni bekliyor, hem de hafta içi!", "%10 indirim ← hafta içi %10 indirim | hafta içi ← hafta içi %10 indirim"},
		"an amount": {"Herkese 500 TL üzeri alışverişlerde %10 indirim.", []llm.Rule{offer("500 TL üzeri alışverişlerde %10 indirim", 10)},
			"500 TL üzeri alışverişlerde %10 indirim senin.", "500 TL üzeri alışverişlerde %10 indirim ← 500 TL üzeri alışverişlerde %10 indirim"},
		"a promise that is no discount": {"Herkese kargo bedava de.", []llm.Rule{offer("kargo bedava", 0)},
			"ücretsiz kargo seni bekliyor.", "ücretsiz kargo ← kargo bedava"},
		"a date that is about the campaign": {"Herkese yeni sezonu duyur. 31 Aralık'a kadar sürüyor.", nil,
			"yeni sezon 31 Aralık'a kadar mağazamızda.", "31 Aralık ← 31 Aralık'a"},
		// What the check finds has no source: nothing is made up for it.
		"a word nobody wrote": {"Herkese %20 indirim.", []llm.Rule{offer("%20 indirim", 20)},
			"bugüne özel %20 indirim.", "%20 indirim ← %20 indirim"},
		"a promise without its condition": {"Herkese %40'a varan indirim.", []llm.Rule{offer("%40'a varan indirim", 40)}, "%40 indirim başladı.", ""},
		"another percentage":              {"Herkese %20 indirim.", []llm.Rule{offer("%20 indirim", 20)}, "%50 indirim.", ""},
		"nothing to rest on":              {"Herkese yeni sezonu duyur.", nil, "yeni sezon mağazamızda.", ""},
	} {
		plan := planned(t, test.brief, test.rules...)
		answers := []campaign.Answer{{Kind: "accept", Answer: "Herkese gönder"}}
		// No claim has words in it that a finding is about.
		for _, claim := range campaign.Claims(plan, test.brief, answers, db.SMS, "", hello+test.body) {
			for _, found := range campaign.Check(plan, campaign.Theirs(test.brief, answers), db.SMS, "", hello+test.body) {
				if found.Phrase != "" && strings.Contains(strings.ToLower(claim.Words), found.Phrase) {
					t.Errorf("%s: %q is a claim, and the check says %q", name, claim.Words, found.Text)
				}
			}
		}
		if got := restsOn(campaign.Claims(plan, test.brief, answers, db.SMS, "", hello+test.body)); got != test.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, test.want)
		}
	}
}

// The brief may say when and how much in two places, and in one word what the
// text says in two: the claim is one, and lights both places.
func TestAPromiseInTwoPlacesOfTheBriefLightsBoth(t *testing.T) {
	// The brief's words, and the ways to write them in a text that the check takes.
	for when, texts := range map[string][]string{
		"Haftasonuna özel":  {"hafta sonuna özel %20 indirim", "haftasonuna özel %20 indirim"},
		"Hafta sonuna özel": {"hafta sonuna özel %20 indirim"},
	} {
		brief := when + " herkese %20 indirim."
		plan, err := campaign.Build(brief, llm.Plan{Rules: []llm.Rule{{Kind: "everyone", Phrases: []string{"herkese"}},
			{Kind: "offer", Text: when + " %20 indirim", Percent: 20, Phrases: []string{when, "%20 indirim"}}}}, nil, cities)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range texts {
			if found := campaign.Check(plan, brief, db.SMS, "", hello+text+" seni bekliyor."); len(found) > 0 {
				t.Fatalf("%q does not pass the check: %+v", text, found)
			}
			if got, want := restsOn(campaign.Claims(plan, brief, nil, db.SMS, "", hello+text+" seni bekliyor.")), text+" ← "+when+" + %20 indirim"; got != want {
				t.Errorf("%q: got %s, want %s", brief, got, want)
			}
		}
	}
}

// A number rests on the same number of the brief, with or without the word
// beside it: how much of it Check looks at is for Check to say.
func TestANumberRestsOnTheSameNumber(t *testing.T) {
	const brief = "Herkese 12 ilde 7 mağazamızda yeni sezonu duyur."
	claims := campaign.Claims(planned(t, brief), brief, nil, db.SMS, "", hello+"yeni sezon 7 mağazamızda.")
	if len(claims) != 1 || !strings.HasPrefix(claims[0].Words, "7") || len(claims[0].From) != 1 || !strings.HasPrefix(claims[0].From[0].Words, "7") {
		t.Errorf("got %s", restsOn(claims))
	}
}

// An answer is the marketer's word as the brief is.
func TestAClaimMayRestOnAnAnswer(t *testing.T) {
	const brief = "Herkese güzel bir indirim yapalım."
	answers := []campaign.Answer{{Kind: "accept", Answer: "Herkese gönder"}, {Kind: "question", About: "discount", Question: "İndirim ne kadar olsun?", Answer: "%15"}}
	plan, err := campaign.Build(brief, llm.Plan{Rules: []llm.Rule{{Kind: "everyone", Phrases: []string{"Herkese"}},
		{Kind: "offer", Text: "%15 indirim", Percent: 15, Phrases: []string{"%15"}}}}, answers, cities)
	if err != nil {
		t.Fatal(err)
	}
	if got := restsOn(campaign.Claims(plan, brief, answers, db.SMS, "", hello+"%15 indirim senin.")); got != "%15 indirim ← 2:%15" {
		t.Errorf("got %s", got)
	}
}

// "Kasım ayında alışveriş yapanlara" chose the people. It is no evidence for
// a date of the campaign, so nothing lights for it.
func TestWhatChoseThePeopleIsNoSource(t *testing.T) {
	const brief = "Kasım ayında alışveriş yapanlara yeni sezonu duyur."
	plan, err := campaign.Build(brief, llm.Plan{Rules: []llm.Rule{{Kind: "event", Event: db.Purchase, Period: llm.Period{FromDaysAgo: 60, ToDaysAgo: 31}, Phrases: []string{"Kasım ayında alışveriş yapanlara"}}}}, nil, cities)
	if err != nil {
		t.Fatal(err)
	}
	if got := restsOn(campaign.Claims(plan, brief, nil, db.SMS, "", hello+"Kasım ayındaki yenilikler burada.")); got != "" {
		t.Errorf("got %s", got)
	}
}

// The place of a claim is counted from the end of the text, so it is the
// same words for whoever the text is shown.
func TestTheWordsStandWhereTheClaimSays(t *testing.T) {
	const brief = "Herkese hafta sonuna özel %20 indirim."
	plan := planned(t, brief, llm.Rule{Kind: "offer", Text: "hafta sonuna özel %20 indirim", Percent: 20, Phrases: []string{"hafta sonuna özel %20 indirim"}})
	answers := []campaign.Answer{{Kind: "accept", Answer: "Herkese gönder"}}
	subject, body := "Hafta sonuna özel %20 indirim", hello+"İşte hafta sonuna özel %20 indirim! Görüşürüz."
	claims := campaign.Claims(plan, brief, answers, db.Email, subject, body)
	if len(claims) != 2 || claims[0].In != "subject" || claims[1].In != "body" {
		t.Fatalf("claims %+v", claims)
	}
	for _, name := range []string{"Ece", "Muhammed Abdurrahman", ""} {
		letters := []rune(campaign.Fit(db.Email, body, name))
		end := len(letters) - claims[1].After
		if got := string(letters[end-len([]rune(claims[1].Words)) : end]); got != claims[1].Words {
			t.Errorf("for %q the claim is at %q, want %q", name, got, claims[1].Words)
		}
	}
	for _, claim := range claims {
		for _, ground := range claim.From {
			if got := string([]rune(brief)[ground.Before : ground.Before+len([]rune(ground.Words))]); got != ground.Words {
				t.Errorf("the ground is at %q, want %q", got, ground.Words)
			}
		}
	}
}

// The view asks this at every change; it must not be felt.
func BenchmarkClaims(b *testing.B) {
	brief := "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara bu hafta sonu için %30 indirim hatırlatması gönder. " + strings.Repeat("Samimi ama kısa olsun, uzatma. ", 28)
	plan := campaign.Plan{Parts: []campaign.Part{{Text: brief, Rules: []int{1}}}, Rules: []campaign.Rule{{Kind: campaign.KindOffer, Percent: 30, Text: "bu hafta sonu için %30 indirim"}}}
	for b.Loop() {
		campaign.Claims(plan, brief, nil, db.Email, "Hafta sonuna özel %30 indirim", hello+strings.Repeat("Hafta sonuna özel %30 indirim seni bekliyor. ", 10))
	}
}
