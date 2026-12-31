package campaign_test

import (
	"strings"
	"testing"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/llm"
)

// What an independent review of commit 4affc49 got past the check, and what
// stands beside each hole. A promise is the marketer's only with its unit
// ("30 gün" is not "30 TL") and with its object (free delivery is not free
// returns).

// checked is the codes the check finds in an SMS of these words.
func checked(t *testing.T, brief, body string, rules ...llm.Rule) string {
	t.Helper()
	plan, err := campaign.Build(brief, llm.Plan{Rules: rules}, []campaign.Answer{{Kind: "accept", Answer: "Herkese gönder"}}, cities)
	if err != nil {
		t.Fatalf("%q: %v", brief, err)
	}
	return codes(campaign.Check(plan, brief+"\nHerkese gönder", db.SMS, "", hello+body))
}

var everybody = llm.Rule{Kind: "everyone", Phrases: []string{"Herkese"}}

func TestADomainNameIsALinkWhateverItEndsWith(t *testing.T) {
	const news = "Herkese yeni sezonu duyur."
	for body, want := range map[string]string{
		"ayrıntılar: magaza.dev":                       "link",
		"ayrıntılar magaza.dev'de.":                    "link",
		"ayrıntılar: yeni.magaza.istanbul":             "link",
		"ayrıntılar: MAGAZA.DEV":                       "link",
		"ayrıntılar: Magaza.dev":                       "link",
		"ayrıntılar: mağaza.dev":                       "link",
		"ayrıntılar: magaza.com":                       "link",
		"yaz bize: bilgi@example.com":                  "link",
		"yeni sezon geldi.Mağazamıza bekleriz.":        "",
		"elbise, ayakkabı vb. parçalar... bekleriz.":   "",
		"A.Ş. ailesinden selam. Yeni sezon geldi.":     "",
		"yeni sezon geldi. bekleriz. iyi alışverişler": "",
	} {
		if got := checked(t, news, body, everybody); got != want {
			t.Errorf("%q: found %q, want %q", body, got, want)
		}
	}
}

// "Şifre" in a slogan asks for nothing; every way of asking stays refused.
func TestASloganIsNotAQuestionForAPassword(t *testing.T) {
	const news = "Herkese yeni sezonu duyur."
	for body, want := range map[string]string{
		"yeni sezonun şifresi: renk.":                             "",
		"yeni sezonun şifresi renk.":                              "",
		"yeni sezonun şifresini bize yaz.":                        "secret",
		"yeni sezonun şifresi: renk. Şifreni bize gönder.":        "secret",
		"yeni sezonun şifresi: kart numaran.":                     "secret",
		"hesabının şifresi: bize gönder.":                         "secret",
		"şifren nedir?":                                           "secret",
		"şifreni yaz, yeni sezonu gör.":                           "secret",
		"parolanı yanıtla.":                                       "secret",
		"kart bilgilerini gir.":                                   "secret",
		"kredi kartının numarasını yaz, onay kodunu da bize ilet": "secret",
		"doğrulama kodun nedir?":                                  "secret",
		"CVV kodunu yaz.":                                         "secret",
		"IBAN bilgini gönder.":                                    "secret",
		// The reviewer calls this one a wrong refusal. It stays: a message
		// that says a customer gets no discount is not what was asked, and
		// reading the "no" would let "İndirim yok deme" through.
		"indirim yok, yeni sezon geldi.":      "discount",
		"indirim yok deme, büyük indirim var": "discount",
	} {
		if got := checked(t, news, body, everybody); got != want {
			t.Errorf("%q: found %q, want %q", body, got, want)
		}
	}
}

// The limits of the Case, written out here and not read from the app: 160
// characters for an SMS as it is received, 80 for a subject.
func TestTheLimitsAreThoseOfTheCase(t *testing.T) {
	const news = "Herkese yeni sezonu duyur."
	plan := planned(t, news)
	long := func(letters int) string { return hello + strings.Repeat("a", letters) }
	name := "Abdurrahmangazi Ef" // 18, the room kept for a name
	for letters, want := range map[int]string{100: "", 101: "long"} {
		if got := len([]rune(campaign.Render(long(letters), name) + campaign.Footer(db.SMS))); got != 60+letters {
			t.Fatalf("the SMS of this test has %d characters, want %d", got, 60+letters)
		}
		if got := codes(campaign.Check(plan, news, db.SMS, "", long(letters))); got != want {
			t.Errorf("an SMS of %d characters: found %q, want %q", 60+letters, got, want)
		}
	}
	for letters, want := range map[int]string{80: "", 81: "long"} {
		if got := codes(campaign.Check(plan, news, db.Email, strings.Repeat("a", letters), hello+"yeni sezon geldi.")); got != want {
			t.Errorf("a subject of %d characters: found %q, want %q", letters, got, want)
		}
	}
	_, body, err := campaign.Sendable(plan, news, db.SMS, "", long(100), false, nil, name)
	if err != nil || len([]rune(body)) != 160 {
		t.Errorf("the message sent has %d characters, want 160: %v", len([]rune(body)), err)
	}
	if fitted := campaign.Fit(db.SMS, long(101), name) + campaign.Footer(db.SMS); len([]rune(fitted)) > 160 {
		t.Errorf("a name brought the message to %d characters", len([]rune(fitted)))
	}
}
