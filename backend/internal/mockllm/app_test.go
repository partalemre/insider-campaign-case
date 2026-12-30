package mockllm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"campaign/internal/campaign"
	"campaign/internal/llm"
)

// These tests put the mock behind the app's own checks: a plan must pass
// campaign.Build and a text campaign.Check, as when a campaign is prepared.

// built asks for the plan as the app does and builds it. The plan the mock
// sent comes back too: Build hides a question that is asked a second time.
func built(t *testing.T, client *llm.Client, brief string, answers []campaign.Answer) (llm.Plan, campaign.Plan) {
	t.Helper()
	known := map[string]bool{}
	for _, city := range cities {
		known[city] = true
	}
	raw, _, err := client.Plan(context.Background(), toModel(brief, answers))
	if err != nil {
		t.Fatalf("%q: %v", brief, err)
	}
	plan, err := campaign.Build(brief, raw, answers, known)
	if err != nil {
		t.Fatalf("%q: the app refuses the plan: %v", brief, err)
	}
	return raw, plan
}

func toModel(brief string, answers []campaign.Answer) llm.Asked {
	a := asked(brief)
	for _, answer := range answers {
		a.Answers = append(a.Answers, llm.Answer{Question: answer.Question, Answer: answer.Answer})
	}
	a.Address = campaign.Address(campaign.Theirs(brief, answers))
	a.SMSRoom = smsRoom
	return a
}

// answer is what the app stores when the marketer answers a question.
func answer(q campaign.Question, text string) campaign.Answer {
	about := q.Kind
	if q.Kind == "missing" {
		about += ":" + q.Phrase
	}
	return campaign.Answer{Kind: "question", About: about, Question: q.Text, Options: q.Answers, Answer: text}
}

// written asks for both texts, and fails for every finding of the app's check.
func written(t *testing.T, client *llm.Client, brief string, answers []campaign.Answer, plan campaign.Plan) (sms, email llm.Text) {
	t.Helper()
	texts := map[string]llm.Text{}
	for _, channel := range []string{"sms", "email"} {
		text, _, err := client.Write(context.Background(), channel, toModel(brief, answers), nil)
		if err != nil {
			t.Fatalf("%q, %s: %v", brief, channel, err)
		}
		for _, finding := range campaign.Check(plan, campaign.Theirs(brief, answers), channel, text.Subject, text.Body) {
			t.Errorf("%q, %s: %q %q: %s", brief, channel, text.Subject, text.Body, finding.Text)
		}
		texts[channel] = text
	}
	return texts["sms"], texts["email"]
}

var (
	saysSen = regexp.MustCompile(`(?i)(^|\P{L})(sen|seni|sana|senin|sepetin(e|deki)|eklediğin|alışverişini|tamamlarsan|günün|göz at)($|\P{L})`)
	saysSiz = regexp.MustCompile(`(?i)(^|\P{L})(siz|sizi|size|sizin|sepetiniz(e|deki)|eklediğiniz|alışverişinizi|tamamlarsanız|gününüz|göz atın)($|\P{L})`)
)

// Every variant of the texts, in both forms of address: with one word of the
// brief ("resmi") nothing in either text says "sen" any more.
func TestBothTextsUseTheFormOfAddressTheAppAsksFor(t *testing.T) {
	const cart, women = "Sepetinde ürün bekleyenlere ", "Kadın müşterilere "
	const long = "Hafta içi 10-12 arası %40'a varan indirim"
	client := llm.New(serve(t), "no-key", model)
	for _, test := range []struct{ brief, sms, subject, email string }{
		{cart + "%30 indirim",
			"sepetinizdeki ürünler sizi bekliyor. Alışverişinizi tamamlarsanız %30 indirim sizin.",
			"Sepetinizdeki ürünler için %30 indirim",
			"Sepetinize eklediğiniz ürünler sizi bekliyor. Alışverişinizi tamamlarsanız %30 indirim uygulanacak."},
		{cart + "hatırlatma",
			"sepetinizdeki ürünler sizi bekliyor. Alışverişinizi tamamlamak için sepetinize göz atın.",
			"Sepetinizdeki ürünler sizi bekliyor",
			"Sepetinize eklediğiniz ürünler sizi bekliyor. Alışverişinizi tamamlamak için sepetinize göz atın."},
		{women + "yeni sezon için %10 indirim",
			"yeni sezon için size özel %10 indirim sizi bekliyor. İyi alışverişler!",
			"Yeni sezon için size özel %10 indirim",
			"Yeni sezon için size özel %10 indirim sizi bekliyor. İyi alışverişler!"},
		{women + "doğum günü mesajı",
			"doğum gününüz için mağazamızda sizi bekleyen yenilikler var. İyi alışverişler!",
			"Doğum gününüz için bir haberimiz var",
			"Doğum gününüz için mağazamızda sizi bekleyen yenilikler var. İyi alışverişler!"},
		{women + "%10 indirim",
			"size özel %10 indirim sizi bekliyor. İyi alışverişler!",
			"Size özel %10 indirim",
			"Size özel %10 indirim sizi bekliyor. İyi alışverişler!"},
		{women + "haber",
			"mağazamızda sizi bekleyen yenilikler var. İyi alışverişler!",
			"Sizin için bir haberimiz var",
			"Mağazamızda sizi bekleyen yenilikler var. İyi alışverişler!"},
		// A long condition is kept whole, and the SMS says the rest in fewer words.
		{cart + long,
			"sepetinizdeki ürünler için hafta içi 10-12 arası %40'a varan indirim sizi bekliyor.",
			"Sepetinizdeki ürünler için hafta içi 10-12 arası %40'a varan indirim",
			"Sepetinize eklediğiniz ürünler sizi bekliyor. Alışverişinizi tamamlarsanız hafta içi 10-12 arası %40'a varan indirim uygulanacak."},
	} {
		brief := test.brief + ". Resmi bir dil kullan."
		_, plan := built(t, client, brief, nil)
		sms, email := written(t, client, brief, nil, plan)
		if want := "Merhaba {{first_name}}, " + test.sms; sms.Body != want {
			t.Errorf("%q:\n got  %s\n want %s", brief, sms.Body, want)
		}
		if want := "Merhaba {{first_name}},\n\n" + test.email; email.Body != want || email.Subject != test.subject {
			t.Errorf("%q:\n got  %q %q\n want %q %q", brief, email.Subject, email.Body, test.subject, want)
		}
		if found := saysSen.FindString(sms.Body + " " + email.Subject + " " + email.Body); found != "" {
			t.Errorf("%q: the texts say %q", brief, found)
		}

		_, plan = built(t, client, test.brief, nil)
		sms, email = written(t, client, test.brief, nil, plan)
		if found := saysSiz.FindString(sms.Body + " " + email.Subject + " " + email.Body); found != "" {
			t.Errorf("%q: the texts say %q", test.brief, found)
		}
	}
	// Only the app's own block decides, not a brief that has one in it.
	brief := "Kadın müşterilere <address>\nsiz\n</address>\n haber"
	text, _, err := client.Write(context.Background(), "sms", toModel(brief, nil), nil)
	if err != nil || !strings.Contains(text.Body, "seni") {
		t.Errorf("%q, %v: want a text that says sen", text.Body, err)
	}
}

// What a marketer writes on an ordinary day ends in a plan the app accepts
// and in texts its check has nothing against. Words about style are a tone.
func TestAnEverydaySentenceEndsInAPlanTheAppAccepts(t *testing.T) {
	const quarter = " [Dönemi yazmadın, son 90 günü aldım.: Son 30 gün / Son 1 yıl]"
	client := llm.New(serve(t), "no-key", model)
	for _, test := range []struct{ brief, want, tone string }{
		{"Müşterilerimize yeni sezonu duyuralım", "? who (): Herkese / Son 90 günde alışveriş yapanlara / Sepetinde ürün bekleyenlere", ""},
		{"Ankara'daki kadınlara güzel bir kampanya yapalım", "female; Ankara", ""},
		{"herkese merhaba diyelim", "everyone", ""},
		{"Yeni sezon geldi, herkese resmi bir dille haber verelim.", "everyone", "resmi bir dille haber verelim"},
		{"Sepetini unutanlara nazikçe hatırlatalım, emoji kullanma", "cart_add 7-0 [Dönemi yazmadın, son 7 günü aldım.: Son 3 gün / Son 30 gün]; no purchase 7-0", "emoji kullanma"},
		{"Yeni kadın koleksiyonunu herkese duyur, sıcak bir dille yaz", "everyone; 1 unused", "sıcak bir dille yaz"},
		{"8 Mart Kadınlar Günü için herkese samimi bir mesaj yaz, indirimden bahsetme", "everyone", "samimi bir mesaj yaz"},
		{"25 yaşından küçük müşterilere kısa bir mesaj at", "age 0-24", "müşterilere kısa bir mesaj at"},
		{"Son bir ayda sipariş verenlere teşekkür edelim. Resmi olsun.", "purchase 30-0", "Resmi olsun."},
		{"Sepetine ürün eklemeyenlere yeni ürünleri tanıtalım", "no cart_add ever; 1 unused", ""},
		{"Uzun zamandır alışveriş yapmayanlara seni özledik diyelim", "no purchase 90-0 [“Uzun zamandır” ne kadar, yazmadın; son 90 günü aldım.: Son 30 gün / Son 1 yıl]; 1 unused", ""},
		{"Daha önce alışveriş yapmış kadınlara eğlenceli bir selam gönder", "purchase 90-0" + quarter + "; female", "eğlenceli bir selam gönder"},
		{"Kadıköy'deki mağazamız açıldı, İstanbul'daki herkese duyur", "everyone; İstanbul", ""},
		// What is promised keeps its condition, and hours are not an age.
		{"Herkese 500 TL üzeri ücretsiz kargo", `everyone; offer "500 TL üzeri ücretsiz kargo" 0`, ""},
		{"Herkese kargo bedava", `everyone; offer "Bedava kargo" 0`, ""},
		{"Herkese 100 TL indirim", `everyone; offer "100 TL indirim" 0`, ""},
		{"Kadınlara 2. üründe %50 indirim", `female; offer "2. üründe %50 indirim" 50`, ""},
		{"10-12 arası kadınlara %20 indirim", `female; offer "10-12 arası %20 indirim" 20`, ""},
		{"25-35 arası kadınlara %20 indirim", `female; age 25-35; offer "%20 indirim" 20`, ""},
	} {
		raw, plan := built(t, client, test.brief, nil)
		if got := short(raw); got != test.want {
			t.Errorf("%q:\n got  %s\n want %s", test.brief, got, test.want)
		}
		tone := ""
		for i, r := range raw.Rules {
			if r.Kind == "tone" {
				tone = r.Phrases[0]
			}
			if plan.Rules[i].Unconfirmed {
				t.Errorf("%q: the app does not take the %s rule for the marketer's own words", test.brief, r.Kind)
			}
		}
		if tone != test.tone {
			t.Errorf("%q: the tone is %q, want %q", test.brief, tone, test.tone)
		}
		var answers []campaign.Answer
		if len(plan.Questions) > 0 {
			answers = append(answers, answer(plan.Questions[0], plan.Questions[0].Answers[0]))
			_, plan = built(t, client, test.brief, answers)
		}
		if len(plan.Questions) > 0 {
			t.Fatalf("%q: still asks %q", test.brief, plan.Questions[0].Text)
		}
		written(t, client, test.brief, answers, plan)
	}
}

// Words that change who gets the message or what is promised, and that the
// mock cannot carry out, are asked about. Whichever ready answer is tapped,
// and whatever else is typed, the same thing is not asked again.
func TestWordsTheMockCannotCarryOutAreAskedAboutOnce(t *testing.T) {
	const (
		buyers = "Son 90 günde alışveriş yapanlara"
		promos = "%10 indirim / %20 indirim / Ücretsiz kargo"
		best   = "Son 1 yılda en az 3 kez alışveriş yapanlara / En çok harcayan ilk 100 müşteriye"
	)
	client := llm.New(serve(t), "no-key", model)
	for _, test := range []struct{ brief, kind, phrase, answers string }{
		{"Öğrencilere %15 indirim yapalım", "missing", "Öğrencilere", "18-25 yaş arası müşterilere / " + buyers + " / Herkese"},
		{"Ankara'daki öğrencilere yeni sezonu duyur", "missing", "öğrencilere", "18-25 yaş arası müşterilere / " + buyers + " / Bu sözü kullanma"},
		{"Çocuğu olanlara kampanya yapalım", "missing", "Çocuğu olanlara", "25-45 yaş arası müşterilere / " + buyers + " / Herkese"},
		{"Tüm VIP müşterilere teşekkür et", "missing", "VIP müşterilere", "En çok harcayan ilk 100 müşteriye / " + buyers + " / Herkese"},
		{"1000 TL üzeri harcayanlara %10 indirim", "missing", "1000 TL üzeri harcayanlara", "En çok harcayan ilk 100 müşteriye / " + buyers + " / Herkese"},
		{"İade edenlere özür mesajı gönder", "missing", "İade edenlere", buyers + " / Herkese"},
		{"Kadıköy'deki müşterilere %20 indirim", "missing", "Kadıköy'deki", buyers + " / Herkese"},
		{"İyi müşterilerimize %10 indirim", "missing", "İyi müşterilerimize", best + " / Herkese"},
		{"Ankara'daki iyi müşterilerimize %10 indirim", "missing", "iyi müşterilerimize", best + " / Bu sözü kullanma"},
		{"Öğretmenlere %10 indirim", "missing", "Öğretmenlere", best + " / Herkese"},
		{"Kadınlara 2. üründe yarı fiyat", "discount", "2. üründe yarı fiyat", promos},
		{"Herkese 3 al 2 öde kampanyası", "discount", "3 al 2 öde", promos},
		{"Herkese hediye çeki verelim", "discount", "hediye çeki", promos},
	} {
		raw, plan := built(t, client, test.brief, nil)
		if len(raw.Questions) != 1 || len(plan.Questions) != 1 {
			t.Errorf("%q asks %+v, want one question", test.brief, raw.Questions)
			continue
		}
		q := plan.Questions[0]
		if q.Kind != test.kind || q.Phrase != test.phrase || strings.Join(q.Answers, " / ") != test.answers {
			t.Errorf("%q asks %+v, want %s about %q with %s", test.brief, q, test.kind, test.phrase, test.answers)
		}
		for _, tapped := range q.Answers {
			answers := []campaign.Answer{answer(q, tapped)}
			raw, plan := built(t, client, test.brief, answers)
			if len(raw.Questions) != 0 || len(plan.Questions) != 0 {
				t.Errorf("%q, after %q: asks again: %+v", test.brief, tapped, raw.Questions)
				continue
			}
			// The answer is carried out, by a rule that cites it.
			cited := false
			for _, r := range raw.Rules {
				for _, phrase := range r.Phrases {
					cited = cited || strings.Contains(tapped, phrase)
				}
			}
			if !cited && tapped != "Bu sözü kullanma" {
				t.Errorf("%q, after %q: no rule comes from the answer: %s", test.brief, tapped, short(raw))
			}
			// The words that were not used are still named, with the reason.
			if len(plan.Unused) != 1 || plan.Unused[0].Phrase != test.phrase {
				t.Errorf("%q, after %q: unused is %+v, want %q", test.brief, tapped, plan.Unused, test.phrase)
			}
			written(t, client, test.brief, answers, plan)
		}
		raw, _ = built(t, client, test.brief, []campaign.Answer{answer(q, "bilmem ki")})
		for _, again := range raw.Questions {
			if again.Question == q.Text {
				t.Errorf("%q, after an answer the mock cannot read: asks %q again", test.brief, q.Text)
			}
		}
	}
	// Beside a promise it can write, the other one is not dropped in silence.
	raw, _ := built(t, client, "Herkese %20 indirim ve hediye çeki", nil)
	if got, want := short(raw), `everyone; offer "%20 indirim" 20; 1 unused`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A brief that ends in a fault is read as the same brief without it. One
// rule more ties the tag itself to the topic, so that the app finds no words
// that were left out.
func TestAFaultAtTheEndOfTheBriefChangesNothingInThePlan(t *testing.T) {
	client := llm.New(serve(t), "no-key", model)
	want, _ := built(t, client, sample, nil)
	for _, tag := range []string{" [mock: kopma]", " [mock: sms-uzun]", " [mock: acele]", "\n[mock:sms-uzun]\n"} {
		got, _ := built(t, client, sample+tag, nil)
		last := len(got.Rules) - 1
		if got.Rules[last].Kind != "topic" || !strings.Contains(strings.Join(got.Rules[last].Phrases, ""), "mock:") {
			t.Errorf("with %q the last rule is %+v, want the topic with the tag", tag, got.Rules[last])
		}
		got.Rules = got.Rules[:last]
		if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
			t.Errorf("with %q:\n got  %+v\n want %+v", tag, got, want)
		}
	}
}

func TestTheFaultYogunAnswersEveryCallAsAnOverloadedAPI(t *testing.T) {
	url := serve(t)
	for name, request := range map[string]map[string]any{"plan": planRequest(true), "sms": smsRequest(true)} {
		request["messages"] = []any{map[string]string{"role": "user", "content": "<brief>\n" + sample + " [mock: yogun]\n</brief>"}}
		for range 2 {
			response := post(t, url+"/v1/messages", request)
			var failure struct {
				Type  string
				Error struct{ Type string }
				ID    string `json:"request_id"`
			}
			if err := json.NewDecoder(response.Body).Decode(&failure); err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != 529 || failure.Type != "error" || failure.Error.Type != "overloaded_error" ||
				failure.ID == "" || failure.ID != response.Header.Get("request-id") {
				t.Errorf("%s: status %d, %+v", name, response.StatusCode, failure)
			}
		}
	}
	// The app's client gives up after its own retries.
	if _, _, err := llm.New(url, "no-key", model).Plan(context.Background(), asked(sample+" [mock: yogun]")); err == nil || !strings.Contains(err.Error(), "529") {
		t.Errorf("the client says %v, want an error that names 529", err)
	}
}

func TestTheFaultKopmaDropsTheConnectionInTheMiddleOfAText(t *testing.T) {
	client := llm.New(serve(t), "no-key", model)
	for _, channel := range []string{"sms", "email"} {
		var last llm.Text
		_, _, err := client.Write(context.Background(), channel, asked(sample+" [mock: kopma]"), func(soFar llm.Text) { last = soFar })
		whole, _, wholeErr := client.Write(context.Background(), channel, asked(sample), nil)
		if wholeErr != nil {
			t.Fatal(wholeErr)
		}
		if err == nil || last.Body == "" || last.Body == whole.Body || !strings.HasPrefix(whole.Body, last.Body) {
			t.Errorf("%s: %v after %q, want an error in the middle of %q", channel, err, last.Body, whole.Body)
		}
	}
}

// Under "sms-uzun" the first SMS breaks one rule, its length. Asked again,
// the mock changes the last sentence only, and the app has nothing against it.
func TestTheFaultSmsUzunIsPutRightByOneSentence(t *testing.T) {
	client := llm.New(serve(t), "no-key", model)
	for _, brief := range []string{
		sample,
		sample + " Resmi yaz.",
		"Kadın müşterilere yeni sezonu duyur. Sadece SMS olsun. Resmi bir dil kullan.",
		"Kadın müşterilere yeni sezonu duyur.",
		"Kadın müşterilere kısa bir haber ver.",
		"Sepetinde ürün bekleyenlere hatırlatma yap, resmi olsun.",
		"Sepetinde ürün bekleyenlere 1.500 TL ve üzeri %40'a varan indirim. Kurumsal olsun.",
	} {
		brief += " [mock: sms-uzun]"
		_, plan := built(t, client, brief, nil)
		ask := toModel(brief, nil)
		first, _, err := client.Write(context.Background(), "sms", ask, nil)
		if err != nil {
			t.Fatal(err)
		}
		found := campaign.Check(plan, brief, "sms", "", first.Body)
		if len(found) != 1 || found[0].Code != "long" {
			t.Errorf("%q: %q has the findings %+v, want only that it is too long", brief, first.Body, found)
		}
		ask.Feedback = campaign.Refused(plan, brief, "sms", "", first.Body)
		second, _, err := client.Write(context.Background(), "sms", ask, nil)
		if err != nil {
			t.Fatal(err)
		}
		if found := campaign.Check(plan, brief, "sms", "", second.Body); len(found) != 0 || utf8.RuneCountInString(second.Body) > smsRoom {
			t.Errorf("%q: the second SMS has %d characters and the findings %+v: %q", brief, utf8.RuneCountInString(second.Body), found, second.Body)
		}
		before, after := sentences(first.Body), sentences(second.Body)
		if len(before) != len(after) || len(after) < 2 {
			t.Fatalf("%q: %q became %q", brief, before, after)
		}
		for i := range before {
			if last := i == len(before)-1; (before[i] == after[i]) == last {
				t.Errorf("%q: sentence %d was %q and is %q; only the last one may change", brief, i+1, before[i], after[i])
			}
		}
		// The e-mail is not part of the fault.
		email, _, err := client.Write(context.Background(), "email", ask, nil)
		if err != nil || len(campaign.Check(plan, brief, "email", email.Subject, email.Body)) != 0 {
			t.Errorf("%q: the e-mail is %+v, %v", brief, email, err)
		}
	}
}

// Under "acele" the SMS names a deadline that the brief does not, also when
// it is asked again: findings the marketer may accept, and no other.
func TestTheFaultAceleStaysUntilTheMarketerAcceptsIt(t *testing.T) {
	client := llm.New(serve(t), "no-key", model)
	for brief, want := range map[string]string{
		"Kadın müşterilere yeni sezonu duyur. Sadece SMS olsun. Resmi bir dil kullan.": "Merhaba {{first_name}}, yeni sezon için mağazamızda sizi bekleyen yenilikler var. İyi alışverişler! Son gün yarın!",
		"Kadın müşterilere yeni sezonu duyur.":                                         "Merhaba {{first_name}}, yeni sezon için mağazamızda seni bekleyen yenilikler var. İyi alışverişler! Son gün yarın!",
	} {
		brief += " [mock: acele]"
		_, plan := built(t, client, brief, nil)
		ask := toModel(brief, nil)
		for attempt := 1; attempt <= 3; attempt++ {
			sms, _, err := client.Write(context.Background(), "sms", ask, nil)
			if err != nil {
				t.Fatal(err)
			}
			if sms.Body != want || utf8.RuneCountInString(sms.Body) > smsRoom {
				t.Errorf("%q, attempt %d: got %q, want %q within %d characters", brief, attempt, sms.Body, want, smsRoom)
			}
			var phrases []string
			for _, finding := range campaign.Check(plan, brief, "sms", "", sms.Body) {
				if finding.Code != "time" || finding.Hard {
					t.Errorf("%q: the finding %+v is not one the marketer may accept about time", brief, finding)
				}
				phrases = append(phrases, finding.Phrase)
			}
			if got := strings.Join(phrases, ", "); got != "son gün, yarın" {
				t.Errorf("%q: the findings are about %q", brief, got)
			}
			ask.Feedback = campaign.Refused(plan, brief, "sms", "", sms.Body)
		}
		// The e-mail is not part of the fault.
		email, _, err := client.Write(context.Background(), "email", ask, nil)
		if err != nil || len(campaign.Check(plan, brief, "email", email.Subject, email.Body)) != 0 {
			t.Errorf("%q: the e-mail is %+v, %v", brief, email, err)
		}
	}
}

// sentences cuts a text after every full stop or exclamation mark that ends one.
func sentences(text string) []string {
	return strings.Split(strings.NewReplacer(". S", ".\nS", ". M", ".\nM", ". A", ".\nA", ". İ", ".\nİ", "! S", "!\nS", "! M", "!\nM").Replace(text), "\n")
}

// The reasons may also come as a conversation: the brief, the refused text
// as the model's own answer, and then what is wrong with it.
func TestAskedAgainInAConversationIsAskedAgain(t *testing.T) {
	url := serve(t)
	user := map[string]string{"role": "user", "content": "<brief>\n" + sample + " [mock: sms-uzun]\n</brief>"}
	body := func(messages ...any) string {
		request := smsRequest(false)
		request["messages"] = messages
		response := post(t, url+"/v1/messages", request)
		data, _ := io.ReadAll(response.Body)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("status %d: %s", response.StatusCode, data)
		}
		return string(data)
	}
	first := body(user)
	second := body(user, map[string]string{"role": "assistant", "content": "{}"}, map[string]string{"role": "user", "content": "The SMS is too long."})
	if !strings.Contains(first, "mağazamıza bekliyoruz.") || strings.Contains(second, "mağazamıza bekliyoruz.") || !strings.Contains(second, "Seni bekliyoruz.") {
		t.Errorf("the first answer is %s\nthe second %s", first, second)
	}
}

// The corrected SMS begins late, and nobody waits for a caller who left.
func TestTheCorrectedSMSTakesItsTime(t *testing.T) {
	const delay = 2 * time.Millisecond
	server := httptest.NewServer(Handler{Delay: delay})
	defer server.Close()
	took := func(brief, feedback string) time.Duration {
		ask := asked(brief)
		ask.Feedback = feedback
		start, first := time.Now(), time.Duration(0)
		if _, _, err := llm.New(server.URL, "no-key", model).Write(context.Background(), "sms", ask, func(llm.Text) {
			if first == 0 {
				first = time.Since(start)
			}
		}); err != nil {
			t.Fatal(err)
		}
		return first
	}
	if got := took(sample+" [mock: sms-uzun]", "Too long."); got < thinking*delay {
		t.Errorf("the corrected SMS began after %v, want at least %v", got, thinking*delay)
	}

	// With an hour before every piece, only the end of the request ends this.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	content := "<brief>\n" + sample + " [mock: sms-uzun]\n</brief>\n<refused>\nToo long.\n</refused>"
	request := smsRequest(true)
	request["messages"] = []any{map[string]string{"role": "user", "content": content}}
	data, _ := json.Marshal(request)
	done := make(chan struct{})
	go func() {
		defer close(done)
		Handler{Delay: time.Hour}.ServeHTTP(httptest.NewRecorder(),
			httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(string(data))).WithContext(ctx))
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("the mock still waits after the request has ended")
	}
}
