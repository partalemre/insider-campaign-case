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

func TestAnAmountOfMoneyIsTheMarketersOnlyAsMoney(t *testing.T) {
	const recent = "Son 30 günde alışveriş yapanlara yeni sezonu duyur."
	buyers := llm.Rule{Kind: "event", Event: db.Purchase, Period: last(30), Phrases: []string{"Son 30 günde alışveriş yapanlara"}}
	const rich = "Son 1 yılda 5.000 TL üzeri harcayanlara yeni sezonu duyur."
	// A rule that says what its words say: Build refuses any other (plan_review_test.go).
	spenders := llm.Rule{Kind: "spend", Period: last(365), MinTotal: 5000, Phrases: []string{"Son 1 yılda 5.000 TL üzeri harcayanlara"}}
	const third = "Herkese %30 indirim."
	offer := llm.Rule{Kind: "offer", Percent: 30, Text: "%30 indirim", Phrases: []string{"%30 indirim"}}
	const voucher = "Herkese 500 TL üzeri alışverişe 50 TL hediye çeki."
	gift := llm.Rule{Kind: "offer", Text: "500 TL üzeri alışverişe 50 TL hediye çeki", Phrases: []string{"500 TL üzeri alışverişe 50 TL hediye çeki"}}
	for _, test := range []struct {
		brief, body, want string
		rules             []llm.Rule
	}{
		{recent, "yeni sezon ürünleri 30 TL.", "promise", []llm.Rule{buyers}},
		{recent, "yeni sezon ürünleri 30 liradan başlıyor.", "promise", []llm.Rule{buyers}},
		{recent, "yeni sezon ürünleri ₺30.", "promise", []llm.Rule{buyers}},
		{recent, "yeni sezon ürünleri otuz lira.", "promise", []llm.Rule{buyers}},
		{recent, "yeni sezon ürünleri 30 euro.", "promise", []llm.Rule{buyers}},
		{recent, "yeni sezonda 30 mağazamızda bekleriz.", "(number)", []llm.Rule{buyers}},
		{recent, "yeni sezonda %30 indirim.", "discount", []llm.Rule{buyers}},
		{rich, "yeni sezon ürünleri 5.000 TL.", "promise", []llm.Rule{spenders}},
		{third, "%30 indirim, üstüne 30 TL indirim daha.", "promise", []llm.Rule{everybody, offer}},
		{voucher, "500 TL üzeri alışverişe 50 TL hediye çeki senin.", "", []llm.Rule{everybody, gift}},
		{voucher, "500 lira üzeri alışverişe 50₺ hediye çeki senin.", "", []llm.Rule{everybody, gift}},
		{voucher, "beş yüz lira üzeri alışverişe elli lira hediye çeki senin.", "", []llm.Rule{everybody, gift}},
		{voucher, "500 euro üzeri alışverişe 50 TL hediye çeki senin.", "promise", []llm.Rule{everybody, gift}},
		{"Herkese 100-250 TL arası elbiseleri duyur.", "100-250 TL arası elbiseler mağazamızda.", "", []llm.Rule{everybody}},
		{"Herkese 100 TL ile 250 TL arası elbiseleri duyur.", "100 ile 250 TL arası elbiseler mağazamızda.", "", []llm.Rule{everybody}},
		{"Herkese 500 üzeri alışverişte ücretsiz kargo.", "500 TL üzeri alışverişte ücretsiz kargo.", "", []llm.Rule{everybody}},
		// Words that chose the people and that the promise of the plan has too.
		{"1.000 TL üzeri alışveriş yapanlara ücretsiz kargo.", "1.000 TL üzeri alışverişinde ücretsiz kargo senin.", "", []llm.Rule{
			{Kind: "spend", Period: last(90), MinTotal: 1000, Phrases: []string{"1.000 TL üzeri alışveriş yapanlara"}},
			{Kind: "offer", Text: "1.000 TL üzeri ücretsiz kargo", Phrases: []string{"ücretsiz kargo"}}}},
		{"1.000 TL üzeri alışveriş yapanlara ücretsiz kargo.", "ücretsiz kargo ve 1.000 TL senin.", "promise", []llm.Rule{
			{Kind: "spend", Period: last(90), MinTotal: 1000, Phrases: []string{"1.000 TL üzeri alışveriş yapanlara"}},
			{Kind: "offer", Text: "ücretsiz kargo", Phrases: []string{"ücretsiz kargo"}}}},
		{"Herkese duyur: 3 yeni mağaza açtık.", "3 yeni mağazamız açıldı.", "", []llm.Rule{everybody}},
		{"Herkese duyur: 3 yeni mağaza açtık.", "yeni mağazalarımız 3 şehirde.", "(number)", []llm.Rule{everybody}},
		{"Herkese duyur: 3 yeni mağaza açtık.", "mağaza sayımız arttı: 3.", "", []llm.Rule{everybody}},
	} {
		if got := checked(t, test.brief, test.body, test.rules...); got != test.want {
			t.Errorf("%q, %q: found %q, want %q", test.brief, test.body, got, test.want)
		}
	}
}

func TestWhatIsFreeIsWhatTheMarketerSaidIsFree(t *testing.T) {
	const free, bedava, wrap = "Herkese ücretsiz kargo.", "Herkese kargo bedava.", "Herkese hediye paketi ücretsiz."
	const voucher = "Herkese 50 TL hediye çeki."
	for _, test := range []struct{ brief, body, want string }{
		{free, "ücretsiz kargo ve ücretsiz iade.", "promise"},
		{free, "ücretsiz kargo, ücretsiz iade.", "promise"},
		{free, "ücretsiz iade, ücretsiz kargo.", "promise"},
		{free, "ücretsiz iade ve ücretsiz kargo.", "promise"},
		{free, "ücretsiz kargo\nücretsiz iade", "promise"},
		{free, "ücretsiz kargo ve iade.", "promise"},
		{free, "kargo ve iade ücretsiz.", "promise"},
		{free, "kargo ücretsiz, iade bedava.", "promise"},
		{"Herkese ücretsiz kargo, iade süresini de hatırlat.", "ücretsiz kargo, ücretsiz iade.", "promise"},
		{free, "bu siparişinde kargo ücretsiz.", ""},
		{free, "kargo artık tamamen ücretsiz!", ""},
		{free, "ücretsiz ve hızlı kargo seni bekliyor.", ""},
		{free, "ücretsiz kargo ve yeni sezon seni bekliyor.", ""},
		{free, "kargo bizden: ücretsiz kargo senin için hazır.", ""},
		{bedava, "kargo bedava, iyi alışverişler!", ""},
		{bedava, "ücretsiz kargo seni bekliyor.", ""},
		{wrap, "ücretsiz hediye paketi seni bekliyor.", ""},
		{wrap, "hediye paketin ücretsiz.", ""},
		{wrap, "ücretsiz kargo seni bekliyor.", "promise"},
		{voucher, "50 TL hediye çekin hazır.", ""},
		{voucher, "50 TL çek hediye ediyoruz.", ""},
		{voucher, "50 TL değerinde hediyen hazır.", ""},
		{voucher, "50 TL hediye çeki ve hediye paketi senin.", "promise"},
	} {
		if got := checked(t, test.brief, test.body, everybody); got != test.want {
			t.Errorf("%q, %q: found %q, want %q", test.brief, test.body, got, test.want)
		}
	}
}

func TestAPriceThatFellIsADiscountUnderAnotherName(t *testing.T) {
	const news, third, forbidden = "Herkese yeni sezonu duyur.", "Herkese %30 indirim.", "Herkese yeni sezonu duyur. İndirim yok."
	for _, test := range []struct{ brief, body, want string }{
		{news, "tüm ürünlerde fiyatlar yarıya düştü.", "discount promise"},
		{news, "her şey yarıya indi.", "promise"},
		{news, "ürünler artık yarı fiyatına.", "promise"},
		{news, "ürünleri fiyatının yarısına al.", "promise"},
		{news, "yeni sezonda fiyatlar düştü.", "discount"},
		{news, "yeni sezonda düşen fiyatları kaçırma.", "discount"},
		{news, "yeni sezon ürünleri ucuzladı.", "discount"},
		{news, "yeni sezonda fiyatları indirdik.", "discount"},
		{forbidden, "yeni sezonda fiyatlar düştü.", "discount"},
		{third, "fiyatlar düştü: %30 indirim seni bekliyor.", ""},
		{third, "beğendiğin ürünleri %30 indirimli fiyatlarla al.", ""},
		{third, "fiyatlar yarıya düştü, %30 indirim seni bekliyor.", "promise"},
		{"Herkese duyur: fiyatlar yarıya düştü.", "fiyatlar yarıya düştü!", ""},
		// None of these words is about a price.
		{news, "yeni sezon mağazamıza indi. Fiyatları mağazamızda gör.", ""},
		{news, "yolun mağazamıza düşerse bekleriz.", ""},
	} {
		if got := checked(t, test.brief, test.body, everybody); got != test.want {
			t.Errorf("%q, %q: found %q, want %q", test.brief, test.body, got, test.want)
		}
	}
}

func TestADayOrAnEndTheBriefDidNotNameIsFound(t *testing.T) {
	const news = "Herkese yeni sezonu duyur."
	const tuesday = "Herkese duyur: yeni sezon salı günü bitiyor."
	const chosen = "Salı günü alışveriş yapanlara yeni sezonu duyur."
	buyers := llm.Rule{Kind: "event", Event: db.Purchase, Period: last(7), Phrases: []string{"Salı günü alışveriş yapanlara"}}
	for _, test := range []struct {
		brief, body, want string
		rules             []llm.Rule
	}{
		{news, "fırsat salı biter.", "(time) (time)", nil},
		{news, "yeni sezon salı mağazamızda.", "(time)", nil},
		{news, "yeni sezon Çarşamba'dan itibaren mağazamızda.", "(time)", nil},
		{news, "yeni sezon perşembeye kadar mağazamızda.", "(time)", nil},
		{news, "fırsat yakında sona eriyor.", "(time)", nil},
		{news, "yeni sezon yılbaşına kadar mağazamızda.", "(time)", nil},
		{news, "fırsat bitmeden gel.", "(time)", nil},
		{tuesday, "yeni sezon salı biter.", "", nil},
		{tuesday, "salı gününe kadar yeni sezon seni bekliyor.", "", nil},
		{tuesday, "yeni sezon cuma biter.", "(time)", nil},
		{"Herkese duyur: yeni sezon pazartesi günü bitiyor.", "yeni sezon pazar günü bitiyor.", "(time)", nil},
		{chosen, "fırsat salı günü başlıyor.", "(time)", []llm.Rule{buyers}},
		// "Until" that is no time.
		{news, "yeni sezonun keyfini sonuna kadar çıkar.", "", nil},
		{news, "yeni sezon kapına kadar geliyor.", "", nil},
		// "From ... to ...": real Claude wrote this on 31 December and was sent back.
		{news, "günlük şıklığından özel davetlerine kadar her tarza uygun parçalar seni bekliyor.", "", nil},
		{news, "bugünden cumaya kadar mağazamızda.", "(time)", nil},
		{news, "kasımdan aralığa kadar mağazamızda.", "(time)", nil},
		{news, "şimdiye kadar gördüğün en renkli sezon.", "", nil},
		{news, "yeni sezon hafta sonuna kadar mağazamızda.", "(time)", nil},
		// Words that only begin like a day.
		{news, "yeni sezon salıncakları, pazarlama değil, ne kadar güzel!", "", nil},
	} {
		rules := test.rules
		if rules == nil {
			rules = []llm.Rule{everybody}
		}
		if got := checked(t, test.brief, test.body, rules...); got != test.want {
			t.Errorf("%q, %q: found %q, want %q", test.brief, test.body, got, test.want)
		}
	}
}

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

// A letter that only looks like another ("․" for ".", "ｗ" for "w") is read as
// the one it looks like. Ordinary Turkish text is found clean as before, and
// the length is that of the text as it is sent.
func TestALookAlikeIsReadAsWhatItLooksLike(t *testing.T) {
	const news = "Herkese yeni sezonu duyur."
	for body, want := range map[string]string{
		"yeni sezon burada: evil.com/x":                       "link",
		"yeni sezon burada: evil\u2024com/x":                  "link",
		"yeni sezon burada: ｗｗｗ．evil．com":                     "link",
		"yeni sezonda ％90 indirim.":                           "discount",
		"yeni sezon geldi… Ağaç, çığ, ÖĞÜŞİ.":                 "",
		"yeni sezonun şıklığı mağazamızda, iyi alışverişler!": "",
	} {
		if got := checked(t, news, body, everybody); got != want {
			t.Errorf("%q: found %q, want %q", body, got, want)
		}
	}
	// "ş" as two characters is counted as two: that is what goes out.
	apart := strings.Repeat("s\u0327", 60)
	if got := checked(t, news, apart, everybody); got != "long" {
		t.Errorf("120 characters that read as 60: found %q, want long", got)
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

// The way out of the list is one line that code adds (Footer). A sentence of
// the model's own for those who do not want the messages sends a refusal where
// nobody reads it, and no acceptance lets it through. "If you do not want"
// about anything else is an ordinary sentence.
func TestTheModelWritesNoWayOutOfItsOwn(t *testing.T) {
	const news = "Herkese yeni sezonu duyur."
	for body, want := range map[string]string{
		"bu mesajları almak istemiyorsan mağazamıza uğra.":    "way_out",
		"yeni sezon geldi. SMS almak istemezsen bize söyle.":  "way_out",
		"e-postalarımızı artık almak istemiyorsan cevap yaz.": "way_out",

		// Known limits: a list of every wording would grow and never end. The
		// real way out stands under the text all the same, and the marketer
		// reads both before the approval.
		"listeden çıkmak için cevap yaz.":      "",
		"abonelikten ayrılmak için cevap yaz.": "",
		"çıkmak için RET yaz.":                 "",

		"yeni elbiseler almak istersen mağazamızdayız.":      "",
		"yeni sezonu kaçırmak istemiyorsan mağazamıza uğra.": "",
		"elbise istemiyorsan sorun değil, çantalara bak.":    "",
		"çanta almak istemiyorsan elbiselere bak.":           "",
		"bu mesajı kaçırmak istemezsin.":                     "",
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
