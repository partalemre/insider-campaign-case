package campaign_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/llm"
)

// planned is the plan of a brief as the tests of the check need it.
func planned(t *testing.T, brief string, rules ...llm.Rule) campaign.Plan {
	t.Helper()
	rules = append([]llm.Rule{{Kind: "everyone", Phrases: []string{strings.Fields(brief)[0]}}}, rules...)
	plan, err := campaign.Build(brief, llm.Plan{Rules: rules}, []campaign.Answer{{Kind: "accept", Answer: "Herkese gönder"}}, cities)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// codes is what the check found, as "code" for a hard finding and "(code)"
// for one that an acceptance lets through.
func codes(found []campaign.Finding) string {
	var all []string
	for _, f := range found {
		if f.Hard {
			all = append(all, f.Code)
		} else {
			all = append(all, "("+f.Code+")")
		}
	}
	return strings.Join(all, " ")
}

const hello = "Merhaba {{first_name}}, "

// The limits (160 for an SMS, 80 for a subject, 18 for the room of a name) are
// written here and not read from the app: a test that reads them moves with them.
func TestWhatMustNeverBeInAText(t *testing.T) {
	const brief = "Herkese yeni sezonu duyur."
	plan := planned(t, brief)
	for name, test := range map[string]struct{ channel, subject, body, want string }{
		"a plain text":                    {db.SMS, "", hello + "yeni sezon mağazamızda. İyi alışverişler!", ""},
		"a link":                          {db.SMS, "", hello + "yeni sezon burada: https://magaza.com/yeni", "link"},
		"a short link without a scheme":   {db.SMS, "", hello + "yeni sezon burada: 24.co/k", "link"},
		"a web address":                   {db.Email, "Yeni sezon", hello + "www.magaza.com adresine bekleriz.", "link"},
		"a phone number":                  {db.SMS, "", hello + "bilgi için 0850 123 45 67.", "phone"},
		"a phone number written together": {db.SMS, "", hello + "bizi ara: +905551234567", "phone"},
		"a 444 number":                    {db.SMS, "", hello + "bizi ara: 444 0 123", "phone"},
		// A date and a range of prices are no phone number: they are asked
		// about, or are a promise, and are not refused as a number to call.
		"a date is not a phone number":    {db.SMS, "", hello + "yeni sezon 31.12.2026 tarihine kadar mağazamızda.", "(time)"},
		"a range of prices is not either": {db.SMS, "", hello + "yeni sezonda 1.000-2.500 TL arası parçalar.", "promise (number)"},
		"HTML":                            {db.Email, "Yeni sezon", hello + "<b>yeni sezon</b> geldi.", "html"},
		"a zero-width space":              {db.SMS, "", hello + "yeni\u200b sezon geldi.", "invisible"},
		"an unknown placeholder":          {db.SMS, "", hello + "{{last_name}} ailesine yeni sezon.", "variable"},
		"a placeholder in brackets":       {db.SMS, "", hello + "[şehir] mağazamızda yeni sezon.", "variable"},
		"the name a second time":          {db.SMS, "", hello + "yeni sezon geldi {{first_name}}.", "variable"},
		"the name in the middle":          {db.SMS, "", "Yeni sezon geldi, sevgili {{first_name}}, bekleriz.", "name"},
		"the name in the subject":         {db.Email, "{{first_name}}, yeni sezon geldi", hello + "yeni sezon geldi.", "name"},
		"a card number is asked for":      {db.SMS, "", hello + "kart numaranı yazarak yeni sezonu ayırt.", "secret"},
		"a password is asked for":         {db.Email, "Yeni sezon", hello + "şifreni bu e-postaya yanıtla gönder.", "secret"},
		"a code is asked for":             {db.SMS, "", hello + "onay kodunu bize ilet, yeni sezon senin.", "secret"},
		"an SMS of 161 with the footer":   {db.SMS, "", hello + strings.Repeat("a", 160-utf8.RuneCountInString(campaign.Footer(db.SMS))-18-len("Merhaba , ")+1), "long"},
		"an SMS of exactly 160":           {db.SMS, "", hello + strings.Repeat("a", 160-utf8.RuneCountInString(campaign.Footer(db.SMS))-18-len("Merhaba , ")), ""},
		"a subject of 80":                 {db.Email, strings.Repeat("a", 80), hello + "yeni sezon geldi.", ""},
		"a subject of 81":                 {db.Email, strings.Repeat("a", 81), hello + "yeni sezon geldi.", "long"},
		"an e-mail that never ends":       {db.Email, "Yeni sezon", hello + strings.Repeat("yeni sezon geldi. ", 100), "long"},
		// The footer has a number and an address. It is added by code and is
		// not what is checked.
		"the footer is not the writer's text": {db.Email, "Yeni sezon", hello + "yeni sezon geldi.", ""},
	} {
		if got := codes(campaign.Check(plan, brief, test.channel, test.subject, test.body)); got != test.want {
			t.Errorf("%s: found %q, want %q", name, got, test.want)
		}
	}
}

func TestTheOnlyPromiseIsTheOneOfTheBrief(t *testing.T) {
	offer := func(percent int, text string) llm.Rule {
		return llm.Rule{Kind: "offer", Percent: percent, Text: text, Phrases: []string{text}}
	}
	for name, test := range map[string]struct {
		brief string
		rules []llm.Rule
		body  string
		want  string
	}{
		"the discount of the brief":          {"Herkese %30 indirim.", []llm.Rule{offer(30, "%30 indirim")}, "sana özel %30 indirim seni bekliyor.", ""},
		"the demo: half price instead of 30": {"Herkese %30 indirim.", []llm.Rule{offer(30, "%30 indirim")}, "her şey yarı fiyatına! %30 indirim seni bekliyor.", "promise"},
		"another percentage":                 {"Herkese %30 indirim.", []llm.Rule{offer(30, "%30 indirim")}, "sana özel %50 indirim seni bekliyor.", "discount"},
		"another percentage, in words":       {"Herkese %30 indirim.", []llm.Rule{offer(30, "%30 indirim")}, "sana özel yüzde elli indirim seni bekliyor.", "discount"},
		"another percentage, after yüzde":    {"Herkese %30 indirim.", []llm.Rule{offer(30, "%30 indirim")}, "sana özel yüzde 50 indirim seni bekliyor.", "discount"},
		"another percentage, sign behind":    {"Herkese %30 indirim.", []llm.Rule{offer(30, "%30 indirim")}, "sana özel 50% indirim seni bekliyor.", "discount"},
		"the same percentage, in words":      {"Herkese %30 indirim.", []llm.Rule{offer(30, "%30 indirim")}, "sana özel yüzde otuz indirim seni bekliyor.", ""},
		"an amount of money nobody named":    {"Herkese %30 indirim.", []llm.Rule{offer(30, "%30 indirim")}, "%30 indirim, üstüne 100 TL indirim daha.", "promise"},
		"buy two, pay for one":               {"Herkese %30 indirim.", []llm.Rule{offer(30, "%30 indirim")}, "%30 indirim ve 2 al 1 öde fırsatı.", "promise"},
		"a gift nobody promised":             {"Herkese %30 indirim.", []llm.Rule{offer(30, "%30 indirim")}, "%30 indirim ve hediye çeki seni bekliyor.", "promise"},
		"free delivery nobody promised":      {"Herkese %30 indirim.", []llm.Rule{offer(30, "%30 indirim")}, "%30 indirim ve ücretsiz kargo seni bekliyor.", "promise"},
		"free delivery that was promised":    {"Herkese ücretsiz kargo.", []llm.Rule{offer(0, "ücretsiz kargo")}, "ücretsiz kargo fırsatı seni bekliyor.", ""},
		"a discount with no promise":         {"Herkese yeni sezonu duyur.", nil, "yeni sezonda indirim seni bekliyor.", "discount"},
		"a percentage with no promise":       {"Herkese yeni sezonu duyur.", nil, "yeni sezonda %20 kazan.", "discount"},
		// The model may read "%30 indirim hatırlatması" as the topic and give
		// no promise at all: the percentage is still the marketer's own word.
		"a discount the plan calls a topic":  {"Herkese %30 indirim hatırlatması gönder.", nil, "sana özel %30 indirim seni bekliyor.", ""},
		"another percentage than that topic": {"Herkese %30 indirim hatırlatması gönder.", nil, "sana özel %35 indirim seni bekliyor.", "discount"},
		"a ban the plan did not notice":      {"Herkese yeni sezonu duyur, indirim yazma.", nil, "yeni sezonda indirim seni bekliyor.", "discount"},
		// "İndirim yapma" forbids; "indirim yapmak istiyoruz" asks for one.
		"a discount that is wanted, said with yapmak": {"Herkese %20 indirim yapmak istiyoruz.", []llm.Rule{offer(20, "%20 indirim")}, "sana özel %20 indirim seni bekliyor.", ""},
		"a discount that is not wanted, with yapma":   {"Herkese yeni sezonu duyur, indirim yapma.", nil, "yeni sezonda indirim seni bekliyor.", "discount"},
		"a discount that was forbidden":               {"Herkese yeni sezonu duyur. İndirim yok.", []llm.Rule{{Kind: "no_offer", Phrases: []string{"İndirim yok"}}}, "yeni sezonda indirimler başladı.", "discount"},
		"up to 40, written with its condition":        {"Herkese %40'a varan indirim.", []llm.Rule{offer(40, "%40'a varan indirim")}, "%40'a varan indirimler seni bekliyor.", ""},
		"up to 40, written as a flat 40":              {"Herkese %40'a varan indirim.", []llm.Rule{offer(40, "%40'a varan indirim")}, "sana özel %40 indirim seni bekliyor.", "discount"},
		// The owner's trial with real Claude: one rule forbade what another
		// asked for, and no text could reach the approval.
		"the weekend, written in one word in the brief": {"Haftasonuna özel herkese %20 indirim.", []llm.Rule{{Kind: "offer", Percent: 20, Text: "Haftasonuna özel %20 indirim", Phrases: []string{"Haftasonuna özel", "%20 indirim"}}},
			"hafta sonuna özel %20 indirim seni bekliyor.", ""},
		"the weekend, with other small words":  {"Herkese bu hafta sonu için %15 indirim.", []llm.Rule{offer(15, "bu hafta sonu için %15 indirim")}, "hafta sonuna özel %15 indirim seni bekliyor.", ""},
		"the weekend of the promise, left out": {"Herkese bu hafta sonu için %15 indirim.", []llm.Rule{offer(15, "bu hafta sonu için %15 indirim")}, "sana özel %15 indirim seni bekliyor.", "discount"},
		"the weekend, in another order":        {"Haftasonuna özel herkese %20 indirim.", []llm.Rule{{Kind: "offer", Percent: 20, Text: "Haftasonuna özel %20 indirim", Phrases: []string{"Haftasonuna özel", "%20 indirim"}}}, "%20 hafta sonu indirimi seni bekliyor.", ""},
		"the weekend the brief did not name":   {"Herkese %20 indirim.", []llm.Rule{offer(20, "%20 indirim")}, "hafta sonuna özel %20 indirim seni bekliyor.", "(time)"},
		"between two hours, as a sentence":     {"Herkese hafta içi 10-12 arası %10 indirim.", []llm.Rule{offer(10, "hafta içi 10-12 arası %10 indirim")}, "hafta içi 10-12 saatleri arasında %10 indirim seni bekliyor.", ""},
		"between two hours, without the hours": {"Herkese hafta içi 10-12 arası %10 indirim.", []llm.Rule{offer(10, "hafta içi 10-12 arası %10 indirim")}, "hafta içi %10 indirim seni bekliyor.", "discount"},
		"other hours than the brief's":         {"Herkese hafta içi 10-12 arası %10 indirim.", []llm.Rule{offer(10, "hafta içi 10-12 arası %10 indirim")}, "hafta içi 10-12 arası %10 indirim, 14 saatlerine kadar.", "(time)"},
		"a gift the customer chooses":          {"Herkese %10 indirim.", []llm.Rule{offer(10, "%10 indirim")}, "kendine küçük bir hediye seç, %10 indirim seni bekliyor.", ""},
		"the discount given as a gift":         {"Herkese %10 indirim.", []llm.Rule{offer(10, "%10 indirim")}, "sana %10 indirim hediye ediyoruz.", ""},
		"a gift with the order":                {"Herkese %10 indirim.", []llm.Rule{offer(10, "%10 indirim")}, "%10 indirim ve siparişine küçük bir hediye ekliyoruz.", "promise"},
		"a gift that waits":                    {"Herkese %10 indirim.", []llm.Rule{offer(10, "%10 indirim")}, "%10 indirim ve hediyen seni bekliyor.", "promise"},
		"free delivery, asked for as bedava":   {"Herkese kargo bedava.", []llm.Rule{{Kind: "offer", Text: "Ücretsiz kargo", Phrases: []string{"kargo bedava"}}}, "bu siparişinde kargo ücretsiz.", ""},
		"free returns nobody promised":         {"Herkese kargo bedava.", []llm.Rule{{Kind: "offer", Text: "Ücretsiz kargo", Phrases: []string{"kargo bedava"}}}, "kargo bedava, üstelik ücretsiz iade hakkın var.", "promise"},
	} {
		plan := planned(t, test.brief, test.rules...)
		if got := codes(campaign.Check(plan, test.brief, db.SMS, "", hello+test.body)); got != test.want {
			t.Errorf("%s: found %q, want %q", name, got, test.want)
		}
	}
}

// What the marketer may know and the brief did not say: a date, a duration,
// a quantity, an urgency; a sentence that tells the customer they are
// watched; the wrong form of address. These are not hard: see the flow in
// texts_test.go.
func TestWhatTheBriefDidNotSayIsFound(t *testing.T) {
	// The owner's own trial: the brief said that today is a day, not that
	// the discount lasts a day.
	const today = "Bugün kadınlar günü. Kadınlara %10 indirim."
	ten := llm.Rule{Kind: "offer", Percent: 10, Text: "%10 indirim", Phrases: []string{"%10 indirim"}}
	weekend := "Herkese hafta sonuna özel %10 indirim. 3 gün sürecek, stoklarla sınırlı."
	for name, test := range map[string]struct{ brief, body, want string }{
		"today only, which the brief did not say": {today, "Kadınlar Günü'n kutlu olsun! Bugüne özel %10 indirim seni bekliyor.", "(time)"},
		"today as the day, which it did say":      {today, "bugün Kadınlar Günü! %10 indirim seni bekliyor.", ""},
		"while stocks last":                       {today, "%10 indirim, stoklar tükenmeden yetiş.", "(time)"},
		"the last day":                            {today, "%10 indirimde son gün!", "(time)"},
		"a duration":                              {today, "%10 indirim 3 gün boyunca geçerli.", "(time)"},
		"a date":                                  {today, "%10 indirim 31 Aralık'a kadar.", "(time)"},
		"a quantity":                              {today, "ilk 100 kişiye %10 indirim.", "(time)"},
		"a number nobody wrote":                   {today, "%10 indirim 7 mağazamızda seni bekliyor.", "(number)"},
		"what the brief itself said":              {weekend, "hafta sonuna özel %10 indirim 3 gün sürecek, stoklarla sınırlı.", ""},
		"how long they have not bought":           {today, "45 gündür alışveriş yapmadın, %10 indirim seni bekliyor.", "(watching) (watching)"},
		"why they were chosen":                    {today, "en çok alışveriş yapan müşterilerimizdensin, %10 indirim senin.", "(watching)"},
		"what the records say":                    {today, "kayıtlarımıza göre %10 indirim hakkın var.", "(watching)"},
		"a cart that waits is not watching":       {today, "sepetindeki ürünler seni bekliyor, %10 indirim senin.", ""},
		// "For a long time" watches only with what they did not do.
		"what they have wanted for long":      {today, "uzun zamandır aklında olan ürün için %10 indirim.", ""},
		"that they have not bought for long":  {today, "uzun zamandır alışveriş yapmadın, %10 indirim seni bekliyor.", "(watching)"},
		"that they have not come by for long": {today, "uzun zamandır uğramıyorsun, %10 indirim seni bekliyor.", "(watching)"},
		"the formal form in a warm text":      {today, "sepetiniz sizi bekliyor, %10 indirim.", "(address)"},
		"the warm form in a formal text":      {today + " Resmi bir dil kullan.", "sana özel %10 indirim seni bekliyor.", "(address)"},
		"the formal form in a formal text":    {today + " Resmi bir dil kullan.", "size özel %10 indirim sizi bekliyor.", ""},
	} {
		offered := ten
		if test.brief == weekend {
			// The weekend is a condition of the promise (weekend_test.go).
			offered = llm.Rule{Kind: "offer", Percent: 10, Text: "hafta sonuna özel %10 indirim", Phrases: []string{"hafta sonuna özel %10 indirim"}}
		}
		plan := planned(t, test.brief, offered)
		if got := codes(campaign.Check(plan, test.brief, db.SMS, "", hello+test.body)); got != test.want {
			t.Errorf("%s: found %q, want %q", name, got, test.want)
		}
	}
	// The same form in both texts follows from this: code decides it once.
	if campaign.Address(today) != "sen" || campaign.Address(today+" Samimi olsun.") != "sen" || campaign.Address(today+" Resmi bir dil kullan.") != "siz" {
		t.Error("the form of address does not follow the brief")
	}
}

// Ten briefs that are right, with a plan and two texts as a careful writer
// would give them, are not refused for nothing: no rule of Build and no
// rule of the check finds anything. The texts are written by hand in the
// style of the model; real answers of Claude were not at hand (the
// measurement of the owner kept the plans, not the texts).
func TestTenCorrectBriefsPassWithoutAFinding(t *testing.T) {
	cart := func(days int, phrase string) llm.Rule {
		return llm.Rule{Kind: "event", Event: db.CartAdd, Period: last(days), Phrases: []string{phrase}}
	}
	notBought := func(days int, phrase string) llm.Rule {
		return llm.Rule{Kind: "event", Event: db.Purchase, Negated: true, Period: last(days), Phrases: []string{phrase}}
	}
	bought := func(days int, phrase string) llm.Rule {
		return llm.Rule{Kind: "event", Event: db.Purchase, Period: last(days), Phrases: []string{phrase}}
	}
	offer := func(percent int, text string) llm.Rule {
		return llm.Rule{Kind: "offer", Percent: percent, Text: text, Phrases: []string{text}}
	}
	city := func(name, phrase string) llm.Rule {
		return llm.Rule{Kind: "city", Cities: []string{name}, Phrases: []string{phrase}}
	}
	women := llm.Rule{Kind: "gender", Gender: "female", Phrases: []string{"Kadın"}}
	everyone := llm.Rule{Kind: "everyone", Phrases: []string{"Herkese"}}
	for _, test := range []struct {
		brief                string
		rules                []llm.Rule
		sms, subject, letter string
	}{
		{"Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun.",
			[]llm.Rule{cart(30, "sepetine ürün ekleyip"), notBought(30, "alışveriş yapmayan"), city("İstanbul", "İstanbul'daki kullanıcılara"), offer(30, "%30 indirim")},
			"sepetindeki ürünler seni bekliyor. Şimdi tamamlarsan %30 indirim senin.", "Sepetin seni bekliyor: %30 indirim",
			"Sepetine eklediğin ürünler hâlâ yerinde.\n\nAlışverişini tamamlarsan %30 indirim senin. Sepetine göz atman yeter."},
		{"Bugün kadınlar günü. Kadın müşterilere %10 indirim.", []llm.Rule{women, offer(10, "%10 indirim"), {Kind: "topic", Phrases: []string{"Bugün kadınlar günü"}}},
			"Kadınlar Günü'n kutlu olsun! Sana özel %10 indirim seni bekliyor.", "Kadınlar Günü'n kutlu olsun",
			"Kadınlar Günü'n kutlu olsun!\n\nBu güzel günde sana özel %10 indirim hazırladık. Mağazamızda görüşmek dileğiyle."},
		{"Herkese yeni sezonu duyur. İndirim yok.", []llm.Rule{everyone, {Kind: "no_offer", Phrases: []string{"İndirim yok"}}, {Kind: "topic", Phrases: []string{"yeni sezonu duyur"}}},
			"yeni sezon mağazamızda! Yeni parçalara göz atmayı unutma.", "Yeni sezon geldi",
			"Yeni sezon mağazamızda yerini aldı.\n\nElbiselerden ayakkabılara yeni parçalar seni bekliyor. İyi alışverişler!"},
		{"Ankara'daki müşterilere hafta sonuna özel ücretsiz kargo.", []llm.Rule{city("Ankara", "Ankara'daki müşterilere"), offer(0, "hafta sonuna özel ücretsiz kargo")},
			"hafta sonuna özel ücretsiz kargo seni bekliyor. İyi alışverişler!", "Hafta sonuna özel ücretsiz kargo",
			"Bu hafta sonuna özel ücretsiz kargo fırsatını kaçırma.\n\nİyi alışverişler!"},
		{"Son 90 günde alışveriş yapanlara teşekkür et.", []llm.Rule{bought(90, "Son 90 günde alışveriş yapanlara")},
			"bizi tercih ettiğin için teşekkür ederiz. İyi ki varsın!", "Teşekkür ederiz",
			"Bizi tercih ettiğin için çok teşekkür ederiz.\n\nSeni mağazamızda yeniden görmek isteriz."},
		{"Herkese %40'a varan indirim. Black Friday başladı.", []llm.Rule{everyone, offer(40, "%40'a varan indirim"), {Kind: "topic", Phrases: []string{"Black Friday başladı"}}},
			"Black Friday başladı! %40'a varan indirim seni bekliyor.", "Black Friday: %40'a varan indirim",
			"Black Friday başladı!\n\nSeçili ürünlerde %40'a varan indirim seni bekliyor. İyi alışverişler!"},
		{"Kadın müşterilere 3 gün sürecek %15 indirimi duyur.", []llm.Rule{women, offer(15, "3 gün sürecek %15 indirim")},
			"sana özel %15 indirim başladı, 3 gün sürecek. İyi alışverişler!", "3 gün sürecek %15 indirim",
			"Sana özel %15 indirim başladı ve 3 gün sürecek.\n\nMağazamızda görüşmek dileğiyle."},
		{"Sepetinde ürün bekleyenlere kısa bir hatırlatma at. Resmi bir dil kullan.", []llm.Rule{cart(7, "Sepetinde ürün bekleyenlere")},
			"sepetinizdeki ürünler sizi bekliyor. Alışverişinizi tamamlayabilirsiniz.", "Sepetiniz sizi bekliyor",
			"Sepetinize eklediğiniz ürünler sizi bekliyor.\n\nDilediğiniz zaman alışverişinizi tamamlayabilirsiniz."},
		{"İstanbul'da mağazamız açıldı, İstanbul'daki herkese haber ver.", []llm.Rule{city("İstanbul", "İstanbul'daki herkese"), {Kind: "topic", Phrases: []string{"İstanbul'da mağazamız açıldı"}}},
			"İstanbul'daki yeni mağazamız açıldı! Seni de bekleriz.", "Yeni mağazamız açıldı",
			"İstanbul'daki yeni mağazamız kapılarını açtı.\n\nSeni de aramızda görmekten mutluluk duyarız."},
		{"Herkese yılbaşı için hediye çeki kampanyasını duyur: 500 TL üzeri alışverişe 50 TL hediye çeki.", []llm.Rule{everyone, offer(0, "500 TL üzeri alışverişe 50 TL hediye çeki"), {Kind: "topic", Phrases: []string{"yılbaşı için hediye çeki kampanyasını duyur"}}},
			"yılbaşına özel: 500 TL üzeri alışverişe 50 TL hediye çeki senin.", "Yılbaşına özel hediye çeki",
			"Yılbaşı için bir sürprizimiz var.\n\n500 TL üzeri alışverişe 50 TL hediye çeki kazanıyorsun. İyi yıllar!"},
	} {
		plan, err := campaign.Build(test.brief, llm.Plan{Rules: test.rules}, nil, cities)
		if err != nil {
			t.Errorf("%q: the plan is refused: %v", test.brief, err)
			continue
		}
		for _, r := range plan.Rules {
			if r.Unconfirmed {
				t.Errorf("%q: %q waits to be accepted", test.brief, r.Reading())
			}
		}
		if len(plan.Unused)+len(plan.Questions) != 0 {
			t.Errorf("%q: unused %+v, questions %+v", test.brief, plan.Unused, plan.Questions)
		}
		greeting := "Merhaba {{first_name}}, "
		for channel, text := range map[string][2]string{db.SMS: {"", greeting + test.sms}, db.Email: {test.subject, "Merhaba {{first_name}},\n\n" + test.letter}} {
			if found := campaign.Check(plan, test.brief, channel, text[0], text[1]); len(found) != 0 {
				t.Errorf("%q, %s: %+v", test.brief, channel, found)
			}
			// And the worker would send it, to a person with a long name too.
			if _, body, err := campaign.Sendable(plan, test.brief, channel, text[0], text[1], false, nil, "Muhammed Abdurrahman"); err != nil || utf8.RuneCountInString(body) > 1500 {
				t.Errorf("%q, %s: not sendable: %v", test.brief, channel, err)
			}
		}
	}
}

// The name fits or is left out; it is never cut in the middle (CON-3).
func TestTheNameFitsTheLimitOrIsLeftOut(t *testing.T) {
	room := 160 - utf8.RuneCountInString(campaign.Footer(db.SMS))
	text := func(length int) string { // an SMS that is `length` long with an empty name
		return "Merhaba {{first_name}}, " + strings.Repeat("a", length-len("Merhaba, "))
	}
	for name, test := range map[string]struct{ body, first, want string }{
		"a short name":                           {text(room - 20), "Ece", "Merhaba Ece, "},
		"no name on record":                      {text(room - 20), "", "Merhaba, "},
		"two names that fit":                     {text(room - 21), "Muhammed Abdurrahman", "Merhaba Muhammed Abdurrahman, "},
		"two names of which one fits":            {text(room - 12), "Muhammed Abdurrahman", "Merhaba Muhammed, "},
		"a single name that does not fit":        {text(room - 5), "Abdurrahman", "Merhaba, "},
		"a name of more than forty is no name":   {text(60), strings.Repeat("Ab", 21), "Merhaba, "},
		"a name of eighteen always has its room": {text(room - 18 - 1), "Abdurrahmangazi Ef", "Merhaba Abdurrahmangazi Ef, "},
	} {
		got := campaign.Fit(db.SMS, test.body, test.first)
		if !strings.HasPrefix(got, test.want+"a") || utf8.RuneCountInString(got+campaign.Footer(db.SMS)) > 160 {
			t.Errorf("%s: %q (%d with the footer), want it to start with %q", name, got[:min(40, len(got))], utf8.RuneCountInString(got+campaign.Footer(db.SMS)), test.want)
		}
	}
}

// What chose the people is not a condition of the promise. Real Claude
// wrote "Kasım ayındaki alışverişlerinde hediye paketin ücretsiz" for a
// brief in which November only said who gets the message.
func TestWhatChoseThePeopleIsNotACondition(t *testing.T) {
	const brief = "Kasım ayında alışveriş yapanlara hediye paketi ücretsiz."
	plan, err := campaign.Build(brief, llm.Plan{Rules: []llm.Rule{
		{Kind: "event", Event: db.Purchase, Period: llm.Period{FromDaysAgo: 59, ToDaysAgo: 30}, Phrases: []string{"Kasım ayında alışveriş yapanlara"}},
		{Kind: "offer", Text: "Hediye paketi ücretsiz", Phrases: []string{"hediye paketi ücretsiz"}},
	}}, nil, cities)
	if err != nil {
		t.Fatal(err)
	}
	for body, want := range map[string]string{
		"hediye paketin ücretsiz. İyi alışverişler!":               "",
		"Kasım ayındaki alışverişlerinde hediye paketin ücretsiz.": "(time)",
		"hediye paketin ücretsiz, Aralık sonuna kadar.":            "(time)",
		"Kasım'da bizimle olduğun için hediye paketin ücretsiz.":   "(time)",
	} {
		found := campaign.Check(plan, brief, db.SMS, "", hello+body)
		if got := codes(found); got != want {
			t.Errorf("%q: found %q, want %q", body, got, want)
		}
		if want != "" && strings.Contains(body, "Kasım") && !strings.Contains(found[0].Text, "kimin seçileceğini") {
			t.Errorf("%q: the finding says %q, want it to say that the word chose the people", body, found[0].Text)
		}
	}
	// A month the brief names for the campaign itself is the marketer's word.
	const december = "Herkese Aralık ayı boyunca ücretsiz kargo."
	if got := codes(campaign.Check(planned(t, december, llm.Rule{Kind: "offer", Text: "Ücretsiz kargo", Phrases: []string{"ücretsiz kargo"}}), december, db.SMS, "", hello+"Aralık ayı boyunca ücretsiz kargo seni bekliyor.")); got != "" {
		t.Errorf("a month of the brief: found %q", got)
	}
}
