package campaign_test

import (
	"strings"
	"testing"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/llm"
)

// A customer's name is a field of the store's records, and whatever stands
// in it would go into a message as it is: a link, a phone number, HTML, a
// character nobody sees. A name is letters, with spaces, an apostrophe, a
// hyphen, or a full stop that ends a word ("A. Kadir"). Anything else is no
// name: that recipient gets the text without one. (Found by the sending
// session's adversarial agent, reproduced on main.)
func TestANameThatIsNotANameGetsTheTextWithoutOne(t *testing.T) {
	const body = "Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor."
	const nameless = "Merhaba, sepetindeki ürünler seni bekliyor."
	plan, err := campaign.Build("Herkese sepetini hatırlat.", llm.Plan{Rules: []llm.Rule{{Kind: "everyone", Phrases: []string{"Herkese"}}}}, nil, cities)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"Ece":          "Merhaba Ece, sepetindeki",
		"Ayşe Nur":     "Merhaba Ayşe Nur, sepetindeki",
		"D'Arcy":       "Merhaba D'Arcy, sepetindeki",
		"D’Arcy":       "Merhaba D’Arcy, sepetindeki",
		"Jean-Luc":     "Merhaba Jean-Luc, sepetindeki",
		"A. Kadir":     "Merhaba A. Kadir, sepetindeki",
		"Çağrı Işıl":   "Merhaba Çağrı Işıl, sepetindeki",
		"İbrahim Öğüt": "Merhaba İbrahim Öğüt, sepetindeki",

		"https://evil.example/kart": nameless,
		"evil.example":              nameless,
		"ali.com":                   nameless,
		"0850 123 45 67 ara":        nameless,
		"<b>Ali</b>":                nameless,
		"Ali\u200bVeli":             nameless, // a zero-width space
		"Ali\u202eilA":              nameless, // a right-to-left override
		"Ali, şifreni gönder":       nameless,
		"Ali: kartını gir":          nameless,
		"Ali @evil":                 nameless,
		"Ali7":                      nameless,
		"{{first_name}}":            nameless,
		".":                         nameless,
		"-":                         nameless,
		"":                          nameless,
		// A line break is not sent either: in a body the words of a name are
		// set apart by one space, and a subject takes no such name.
		"Ali\nVeli Can": "Merhaba Ali Veli Can, sepetindeki",
	} {
		if strings.ContainsAny(name, "\n") {
			if got := campaign.Render("Sepetin seni bekliyor, {{first_name}}", name); got != "Sepetin seni bekliyor" {
				t.Errorf("%q: the subject is %q", name, got)
			}
			if got := campaign.Fit(db.SMS, body, name); !strings.HasPrefix(got, want) {
				t.Errorf("%q: the body is %q, want it to begin %q", name, got, want)
			}
			continue
		}
		for _, channel := range []string{db.SMS, db.Email} {
			if got := campaign.Fit(channel, body, name); !strings.HasPrefix(got, want) {
				t.Errorf("%s, %q: the body is %q, want it to begin %q", channel, name, got, want)
			}
		}
		// What the recipient gets, as the worker asks for it right before it sends.
		_, sent, err := campaign.Sendable(plan, "Herkese sepetini hatırlat.", db.SMS, "", body, true, nil, name)
		if err != nil || !strings.HasPrefix(sent, want) {
			t.Errorf("%q: the recipient gets %q (%v), want it to begin %q", name, sent, err, want)
		}
		// A subject on the screen, which is rendered with a name too.
		if got := campaign.Render("Sepetin seni bekliyor, {{first_name}}", name); (want == nameless) != (got == "Sepetin seni bekliyor") {
			t.Errorf("%q: the subject is %q", name, got)
		}
	}
}
