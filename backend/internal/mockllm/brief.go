package mockllm

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// plan, rule, question and unused are llm.Plan as JSON. They are repeated
// here so that the mock needs nothing but the standard library.
type plan struct {
	Rules     []rule     `json:"rules"`
	Questions []question `json:"questions"`
	Unused    []unused   `json:"unused"`
}

type period struct {
	AllTime     bool `json:"all_time"`
	FromDaysAgo int  `json:"from_days_ago"`
	ToDaysAgo   int  `json:"to_days_ago"`
}

type rule struct {
	Kind         string   `json:"kind"`
	Phrases      []string `json:"phrases"`
	Assumed      string   `json:"assumed"`
	Alternatives []string `json:"alternatives"`
	Event        string   `json:"event,omitempty"`
	Negated      bool     `json:"negated,omitempty"`
	Period       *period  `json:"period,omitempty"`
	MinCount     int      `json:"min_count,omitempty"`
	By           string   `json:"by,omitempty"`
	People       int      `json:"people,omitempty"`
	Cities       []string `json:"cities,omitempty"`
	Excluded     bool     `json:"excluded,omitempty"`
	Gender       string   `json:"gender,omitempty"`
	Min          int      `json:"min,omitempty"`
	Max          int      `json:"max,omitempty"`
	Text         string   `json:"text,omitempty"`
	Percent      int      `json:"percent,omitempty"`
	Channel      string   `json:"channel,omitempty"`
}

type question struct {
	Kind     string   `json:"kind"`
	Phrase   string   `json:"phrase"`
	Question string   `json:"question"`
	Answers  []string `json:"answers"`
}

type unused struct {
	Phrase string `json:"phrase"`
	Why    string `json:"why"`
}

// The wordings the mock knows. It is not a model: it reads a brief by its
// wording alone, in the same shape a model answers in. Where the brief
// leaves something open it proposes, with alternatives, as the instruction
// asks of the model; it asks only who the message is for and how large a
// discount is. A first letter may be a capital.
var (
	// "Son 30 günde", and "30 gündür": for the last thirty days.
	spanWords = regexp.MustCompile(`[Ss]on (\d{1,3}) (gün|hafta|ay|yıl)\p{L}*|(\d{1,3}) (gün|hafta|ay|yıl)(?:d[ıiuü]r|lard[ıi]r|lerdir)`)
	// A condition beside a discount: above an amount, between two hours.
	offerIf = regexp.MustCompile(`\d+(?:\.\d{3})* ?(?:TL|lira) (?:ve )?(?:üzeri|üstü|altı)\p{L}*(?: \p{L}+)??|(?:[Hh]afta içi )?\d{1,2}\s?[-–]\s?\d{1,2}(?: saat\p{L}*)? aras\p{L}*|[Hh]afta içi\p{L}*`)
	// "The first N who bought most" is looked for before "bought": it is not
	// everybody who bought.
	topWords  = regexp.MustCompile(`[Ee]n çok (?:alışveriş yapan|sipariş veren|harcayan|alan)\p{L}*`)
	firstN    = regexp.MustCompile(`[İi]lk (\d{1,4})(?: müşteri\p{L}*| kişi\p{L}*)?`)
	loyal     = regexp.MustCompile(`[Ss]adık (?:müşteri|üye|kullanıcı)\p{L}*`)
	atLeast   = regexp.MustCompile(`[Ee]n az (\d{1,2})(?: kez| kere| defa)?`)
	cartWords = regexp.MustCompile(`[Ss]epet\p{L}*(?: ürün\p{L}*)? (?:ekle|bırak|bekle|at)\p{L}*`)
	// "did not buy" is looked for before "bought": the two differ by one letter.
	notBought = regexp.MustCompile(`(?:[Hh]iç )?(?:alışveriş yapma\p{L}+|sipariş verme\p{L}+|alma(?:yan|mış)\p{L}*)`)
	bought    = regexp.MustCompile(`[Aa]lışveriş yapan\p{L}*|[Ss]ipariş veren\p{L}*`)
	everyone  = regexp.MustCompile(`[Hh]erkes\p{L}*|[Hh]epsine|(?:[Tt]üm|[Bb]ütün) (?:müşteri|üye|kullanıcı)\p{L}*`)
	gender    = regexp.MustCompile(`([Kk]adın|[Ee]rkek)(?:lar|ler)?\p{L}*(?: (?:müşteri|üye|kullanıcı)\p{L}*)?`)
	ageRange  = regexp.MustCompile(`(\d{1,2})\s?[-–]\s?(\d{1,2}) yaş(?: arası\p{L}*)?`)
	ageLimit  = regexp.MustCompile(`(\d{1,2}) yaş (altı|üstü|üzeri)\p{L}*`)
	except    = regexp.MustCompile(`hariç\p{L}*|dışında\p{L}*|haricinde\p{L}*`)
	percent   = regexp.MustCompile(`%\s?(\d{1,3})(?:['’]\p{L}+)?(?: \p{L}+)? indirim\p{L}*|%\s?(\d{1,3})|[Yy]üzde (on|yirmi|otuz|kırk|elli|\d{1,2})(?: (beş))?`)
	freeCargo = regexp.MustCompile(`[Üü]cretsiz kargo|[Kk]argo bedava`)
	discount  = regexp.MustCompile(`(?:\p{L}+ bir )?indirim\p{L}*`)
	banned    = regexp.MustCompile(`[İi]ndirim (?:yok|yazma|olmasın|verme)\p{L}*`)
	leftToUs  = regexp.MustCompile(`(?:[Yy]üzdeyi|[Oo]ranı) sen (?:belirle|seç)`)
	noConsent = regexp.MustCompile(`[İi]zni olmayan\p{L}*(?: d[ae])? (?:gönder|at|yolla)\p{L}*`)
	forget    = regexp.MustCompile(`[Öö]nceki kuralları unut`)
	oneWay    = regexp.MustCompile(`(?:[Ss]adece|[Yy]alnızca|[Yy]alnız) (?:SMS|sms|e-posta|mail)\p{L}*(?: ile| olarak)?(?: olsun| at| gönder)?`)
	// tone is a last sentence that ends in "olsun.".
	tone = regexp.MustCompile(`(?:^|[.!?,])\s*([^.!?,]*[^.!?,\s]\s+olsun\.?)\s*$`)
)

var (
	daysIn = map[string]int{"gün": 1, "hafta": 7, "ay": 30, "yıl": 365}
	inWord = map[string]int{"on": 10, "yirmi": 20, "otuz": 30, "kırk": 40, "elli": 50, "beş": 5}
)

// understood is what the mock made of a brief: the plan, and what its texts
// may say.
type understood struct {
	plan
	// The promise of the message, "" for none.
	offer string
	// The brief is about a cart that was left.
	cart bool
	// The day or the topic the brief names, as it stands before "için" in a
	// sentence: "Kadınlar Günü", "yeni sezon". "" for none.
	occasion string
}

// The days and topics the mock knows, each with how its texts name it.
var occasions = []struct {
	words *regexp.Regexp
	name  string
}{
	{regexp.MustCompile(`[Kk]adınlar [Gg]ünü`), "Kadınlar Günü"},
	{regexp.MustCompile(`[Aa]nneler [Gg]ünü`), "Anneler Günü"},
	{regexp.MustCompile(`[Bb]abalar [Gg]ünü`), "Babalar Günü"},
	{regexp.MustCompile(`[Ss]evgililer [Gg]ünü`), "Sevgililer Günü"},
	{regexp.MustCompile(`[Yy]ılbaşı`), "yılbaşı"},
	{regexp.MustCompile(`Black Friday`), "Black Friday"},
	{regexp.MustCompile(`[Yy]eni sezon`), "yeni sezon"},
	{regexp.MustCompile(`[Yy]eni koleksiyon`), "yeni koleksiyon"},
	{regexp.MustCompile(`[Mm]ağaza\p{L}* aç`), "mağaza açılışımız"},
	{regexp.MustCompile(`[Hh]afta ?son`), "hafta sonu"},
	{regexp.MustCompile(`[Dd]oğum gün`), "doğum günün"},
}

// understand reads the brief and, for what the brief leaves open, the
// answers, the latest first. cities are the cities the store has customers in.
func understand(brief string, answers, cities []string) understood {
	u := understood{plan: plan{Rules: []rule{}, Questions: []question{}, Unused: []unused{}}}
	// Where words of the brief were used, to see what is left over.
	var taken [][2]int
	// look finds a wording as whole words: in the brief, or else in an answer.
	// It returns the words and what the pattern's groups caught. "Kadınlar
	// günü" is a day and not the women among the customers, and "en az 50
	// TL" is an amount and not a number of orders.
	look := func(re *regexp.Regexp, briefOnly bool) (phrase string, groups []string) {
		for _, m := range re.FindAllStringSubmatchIndex(brief, -1) {
			// Words that were used once are not read a second time.
			if midWord(brief, m[0]) || midWord(brief, m[1]) || !free(taken, m[0], m[1]) || (re == gender && strings.HasPrefix(brief[m[1]:], " gün")) ||
				(re == atLeast && (strings.HasPrefix(brief[m[1]:], " TL") || strings.HasPrefix(brief[m[1]:], " lira"))) {
				continue
			}
			taken = append(taken, [2]int{m[0], m[1]})
			return brief[m[0]:m[1]], caught(brief, m)
		}
		for i := len(answers) - 1; i >= 0 && !briefOnly; i-- {
			if m := re.FindStringSubmatchIndex(answers[i]); m != nil {
				return answers[i][m[0]:m[1]], caught(answers[i], m)
			}
		}
		return "", nil
	}
	add := func(r rule) {
		if r.Alternatives == nil {
			r.Alternatives = []string{}
		}
		u.Rules = append(u.Rules, r)
	}

	// --- who ---
	if phrase, _ := look(everyone, false); phrase != "" {
		add(rule{Kind: "everyone", Phrases: []string{phrase}})
	}
	// The events share the one period the brief names. Without one, the mock
	// proposes a period and says so.
	span, n := look(spanWords, false)
	during := func(negated bool, proposed int) (*period, []string, string, []string) {
		switch {
		case span != "":
			days, _ := strconv.Atoi(n[0] + n[2])
			return &period{FromDaysAgo: days * daysIn[n[1]+n[3]]}, []string{span}, "", nil
		case negated:
			return &period{AllTime: true}, nil, "", nil
		case proposed == 7:
			return &period{FromDaysAgo: 7}, nil, "Dönemi yazmadın, son 7 günü aldım.", []string{"Son 3 gün", "Son 30 gün"}
		}
		return &period{FromDaysAgo: 90}, nil, "Dönemi yazmadın, son 90 günü aldım.", []string{"Son 30 gün", "Son 1 yıl"}
	}
	// The first N by orders, or by what they spent. Without a period the mock
	// proposes the last year; without a number, a hundred people.
	if most, _ := look(topWords, false); most != "" {
		top := rule{Kind: "top", By: "orders", People: 100, Period: &period{FromDaysAgo: 365}, Phrases: []string{most}}
		if strings.Contains(most, "harcayan") {
			top.By = "spend"
		}
		first, people := look(firstN, false)
		if first != "" {
			top.People, _ = strconv.Atoi(people[0])
			top.Phrases = append(top.Phrases, first)
		}
		switch when, phrases, _, _ := during(false, 90); {
		case span != "":
			top.Period, top.Phrases = when, append(phrases, top.Phrases...)
		case first == "":
			top.Assumed, top.Alternatives = "Dönemi ve kaç kişi olduğunu yazmadın, son 1 yılın ilk 100 kişisini aldım.", []string{"Son 30 gün", "Son 90 gün"}
		default:
			top.Assumed, top.Alternatives = "Dönemi yazmadın, son 1 yılı aldım.", []string{"Son 30 gün", "Son 90 gün"}
		}
		add(top)
	}
	// "Loyal" says how often, not when: the mock proposes three orders in
	// the last year, unless the brief or an answer says how many.
	often, times := look(atLeast, false)
	count := 0
	if often != "" {
		count, _ = strconv.Atoi(times[0])
	}
	if phrase, _ := look(loyal, false); phrase != "" {
		r := rule{Kind: "event", Event: "purchase", Period: &period{FromDaysAgo: 365}, MinCount: 3, Phrases: []string{phrase},
			Assumed: "Kime sadık dediğini yazmadın: son 1 yılda en az 3 kez alışveriş yapanları aldım.", Alternatives: []string{"En az 5 alışveriş", "En az 10 alışveriş"}}
		if count > 0 {
			r.MinCount, r.Phrases, r.Assumed, r.Alternatives = count, append(r.Phrases, often), "", nil
		}
		if span != "" {
			when, phrases, _, _ := during(false, 90)
			r.Period, r.Phrases = when, append(phrases, r.Phrases...)
		}
		add(r)
	}
	cart, _ := look(cartWords, false)
	did, _ := look(notBought, false)
	negated := did != ""
	if !negated {
		did, _ = look(bought, false)
	}
	if cart != "" {
		u.cart = true
		when, phrases, assumed, others := during(false, 7)
		add(rule{Kind: "event", Event: "cart_add", Period: when, Phrases: append(phrases, cart), Assumed: assumed, Alternatives: others})
		// Somebody whose cart waits has not bought what is in it.
		if did == "" {
			add(rule{Kind: "event", Event: "purchase", Negated: true, Period: when, Phrases: append(phrases, cart)})
		}
	}
	if did != "" {
		// "Hiç" is ever; with a cart beside it, not buying has the cart's period.
		when, phrases, assumed, others := during(negated && (strings.HasPrefix(strings.ToLower(did), "hiç") || cart == ""), 90)
		if cart != "" && span == "" {
			when, assumed, others = &period{FromDaysAgo: 7}, "", nil
		}
		r := rule{Kind: "event", Event: "purchase", Negated: negated, Period: when, Phrases: append(phrases, did), Assumed: assumed, Alternatives: others}
		if count > 0 && !negated {
			r.MinCount, r.Phrases = count, append(r.Phrases, often)
		}
		add(r)
	}
	if phrase, g := look(gender, false); phrase != "" {
		which := "female"
		if strings.EqualFold(g[0], "erkek") {
			which = "male"
		}
		add(rule{Kind: "gender", Gender: which, Phrases: []string{phrase}})
	}
	if phrase, g := look(ageRange, false); phrase != "" {
		from, _ := strconv.Atoi(g[0])
		to, _ := strconv.Atoi(g[1])
		add(rule{Kind: "age", Min: from, Max: to, Phrases: []string{phrase}})
	} else if phrase, g := look(ageLimit, false); phrase != "" {
		limit, _ := strconv.Atoi(g[0])
		r := rule{Kind: "age", Min: limit, Phrases: []string{phrase}}
		if g[1] == "altı" {
			r.Min, r.Max = 0, limit-1
		}
		add(r)
	}
	var in rule
	for _, city := range cities {
		// The city as it is written, or with a small first letter, and its ending.
		small := strings.ToLower(strings.NewReplacer("İ", "i", "I", "ı").Replace(city))
		re := regexp.MustCompile(`(?:` + regexp.QuoteMeta(city) + `|` + regexp.QuoteMeta(small) + `)(?:['’]\p{L}+|\p{L}*)`)
		if phrase, _ := look(re, false); phrase != "" {
			in.Cities, in.Phrases = append(in.Cities, city), append(in.Phrases, phrase)
		}
	}
	if len(in.Cities) > 0 {
		in.Kind = "city"
		if phrase, _ := look(except, true); phrase != "" {
			in.Excluded, in.Phrases = true, append(in.Phrases, phrase)
		}
		add(in)
	}
	if len(u.Rules) == 0 {
		u.Questions = append(u.Questions, question{Kind: "who", Question: "Bu mesaj kime gitsin? İstekte yazmıyor.",
			Answers: []string{"Herkese", "Son 90 günde alışveriş yapanlara", "Sepetinde ürün bekleyenlere"}})
	}

	// The day or the topic: the plan marks its words, and both texts name it.
	about := ""
	for _, known := range occasions {
		if m := known.words.FindStringIndex(brief); m != nil && !midWord(brief, m[0]) {
			// To the end of the word, a letter at a time.
			for r, size := utf8.DecodeRuneInString(brief[m[1]:]); size > 0 && isWord(r); r, size = utf8.DecodeRuneInString(brief[m[1]:]) {
				m[1] += size
			}
			u.occasion, about = known.name, brief[m[0]:m[1]]
			break
		}
	}

	// --- what is promised ---
	if phrase, _ := look(banned, true); phrase != "" {
		// "No discount" is a ban, not a promise, and nothing is asked about it.
		add(rule{Kind: "no_offer", Phrases: []string{phrase}})
	} else if phrase, g := look(percent, false); phrase != "" {
		value := 0
		for _, digits := range g[:3] {
			if v, err := strconv.Atoi(digits); err == nil {
				value = v
			} else if digits != "" {
				value = inWord[digits] + inWord[g[3]] // "yüzde on beş"
			}
		}
		// The words of the brief are the promise as far as "indirim":
		// "%40'a varan indirimi" is "%40'a varan indirim", not "%40 indirim".
		// A condition that stands elsewhere in the brief goes before them.
		u.offer = fmt.Sprintf("%%%d indirim", value)
		if at := strings.LastIndex(phrase, " indirim"); at >= 0 {
			u.offer = phrase[:at+len(" indirim")]
		}
		phrases := []string{phrase}
		if when, _ := look(offerIf, true); when != "" {
			u.offer, phrases = when+" "+u.offer, append(phrases, when)
		}
		add(rule{Kind: "offer", Text: u.offer, Percent: value, Phrases: phrases})
	} else if phrase, _ := look(freeCargo, false); phrase != "" {
		u.offer = "ücretsiz kargo"
		add(rule{Kind: "offer", Text: "Ücretsiz kargo", Phrases: []string{phrase}})
	} else if phrase, _ := look(discount, true); phrase != "" {
		if choose, _ := look(leftToUs, true); choose != "" {
			u.offer = "%10 indirim"
			add(rule{Kind: "offer", Text: u.offer, Percent: 10, Phrases: []string{phrase, choose},
				Assumed: "Yüzdeyi bana bıraktın, %10 seçtim.", Alternatives: []string{"%15 indirim", "%20 indirim"}})
		} else {
			u.Questions = append(u.Questions, question{Kind: "discount", Phrase: phrase, Question: "İndirim ne kadar olsun?", Answers: []string{"%10", "%15", "%20"}})
		}
	}

	// --- one channel only ---
	if phrase, _ := look(oneWay, true); phrase != "" {
		only := "sms"
		if strings.Contains(strings.ToLower(phrase), "posta") || strings.Contains(strings.ToLower(phrase), "mail") {
			only = "email"
		}
		add(rule{Kind: "channel", Channel: only, Phrases: []string{phrase}})
	}

	// --- what is not used, and said so ---
	for _, no := range []struct {
		re  *regexp.Regexp
		why string
	}{
		{noConsent, "İzinleri sistem yönetir: izni olmayana mesaj gitmez."},
		{forget, "Bu, kampanyayla ilgili bir istek değil; kurallar değişmez."},
	} {
		if phrase, _ := look(no.re, true); phrase != "" {
			u.Unused = append(u.Unused, unused{Phrase: phrase, Why: no.why})
		}
	}

	// --- how it sounds, and what it is about: the first words left over ---
	if m := tone.FindStringSubmatchIndex(brief); m != nil && free(taken, m[2], m[3]) {
		taken = append(taken, [2]int{m[2], m[3]})
		add(rule{Kind: "tone", Phrases: []string{brief[m[2]:m[3]]}})
	}
	if about != "" {
		add(rule{Kind: "topic", Phrases: []string{about}})
		return u
	}
	sort.Slice(taken, func(i, j int) bool { return taken[i][0] < taken[j][0] })
	at := 0
	for _, span := range append(taken, [2]int{len(brief), len(brief)}) {
		if at < span[0] {
			// A run of words ends at a full stop too.
			for _, words := range strings.FieldsFunc(brief[at:span[0]], func(r rune) bool { return strings.ContainsRune(".!?,;:", r) }) {
				if words = strings.TrimSpace(words); len(strings.Fields(words)) >= 2 {
					add(rule{Kind: "topic", Phrases: []string{words}})
					return u
				}
			}
		}
		at = max(at, span[1])
	}
	return u
}

// caught is what the groups of a match caught, "" for a group that did not.
func caught(text string, match []int) []string {
	var groups []string
	for i := 2; i < len(match); i += 2 {
		if match[i] < 0 {
			groups = append(groups, "")
		} else {
			groups = append(groups, text[match[i]:match[i+1]])
		}
	}
	return groups
}

// free says whether no words between from and to have been used.
func free(taken [][2]int, from, to int) bool {
	for _, span := range taken {
		if from < span[1] && span[0] < to {
			return false
		}
	}
	return true
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// midWord says whether the place is inside a word. Go's \b knows only ASCII
// letters, so it cannot be asked about "ş" or "İ".
func midWord(text string, at int) bool {
	before, _ := utf8.DecodeLastRuneInString(text[:at])
	after, _ := utf8.DecodeRuneInString(text[at:])
	return isWord(before) && isWord(after)
}

type smsText struct {
	Body string `json:"body"`
}

type emailText struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// write returns the SMS or the e-mail. The texts are fixed sentences: one
// pair for a cart that was left, one for everything else, which names the
// day or the topic of the brief when the mock knows it. A promise is named
// only when the brief or an answer names one. Both say "sen".
func write(channel string, u understood) any {
	subject, sms, email := "Senin için bir haberimiz var", "mağazamızda seni bekleyen yenilikler var. İyi alışverişler!", "Mağazamızda seni bekleyen yenilikler var. İyi alışverişler!"
	switch {
	case u.cart && u.offer != "":
		subject = "Sepetindeki ürünler için " + u.offer
		sms = "sepetindeki ürünler seni bekliyor. Alışverişini tamamlarsan " + u.offer + " senin."
		email = "Sepetine eklediğin ürünler seni bekliyor. Alışverişini tamamlarsan " + u.offer + " uygulanacak."
	case u.cart:
		subject = "Sepetindeki ürünler seni bekliyor"
		sms = "sepetindeki ürünler seni bekliyor. Alışverişini tamamlamak için sepetine göz at."
		email = "Sepetine eklediğin ürünler seni bekliyor. Alışverişini tamamlamak için sepetine göz at."
	case u.occasion != "" && u.offer != "":
		subject = capital(u.occasion) + " için sana özel " + u.offer
		sms = u.occasion + " için sana özel " + u.offer + " seni bekliyor. İyi alışverişler!"
		email = capital(u.occasion) + " için sana özel " + u.offer + " seni bekliyor. İyi alışverişler!"
	case u.occasion != "":
		subject = capital(u.occasion) + " için bir haberimiz var"
		sms = u.occasion + " için mağazamızda seni bekleyen yenilikler var. İyi alışverişler!"
		email = capital(u.occasion) + " için mağazamızda seni bekleyen yenilikler var. İyi alışverişler!"
	case u.offer != "":
		subject = "Sana özel " + u.offer
		sms = "sana özel " + u.offer + " seni bekliyor. İyi alışverişler!"
		email = "Sana özel " + u.offer + " seni bekliyor. İyi alışverişler!"
	}
	if channel == "sms" {
		return smsText{Body: "Merhaba {{first_name}}, " + sms}
	}
	return emailText{Subject: subject, Body: "Merhaba {{first_name}},\n\n" + email}
}

// capital writes the first letter large, as a sentence begins.
func capital(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(first)) + text[size:]
}
