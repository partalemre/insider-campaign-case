package mockllm

import (
	"fmt"
	"regexp"
	"slices"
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
// asks of the model; it asks only who the message is for, how large a
// discount is, and about the words of unknown and oddOffer, which it knows
// to matter and cannot carry out. A first letter may be a capital.
var (
	// "Son 30 günde", and "30 gündür": for the last thirty days.
	spanWords = regexp.MustCompile(`[Ss]on (\d{1,3}|bir|iki|üç|dört|beş|altı) (gün|hafta|ay|yıl)\p{L}*|(\d{1,3}) (gün|hafta|ay|yıl)(?:d[ıiuü]r|lard[ıi]r|lerdir)`)
	// "For a long time": the mock proposes how long.
	longAgo = regexp.MustCompile(`[Uu]zun (?:zaman|süre)d[ıi]r|[Bb]ir süredir`)
	// A condition beside a discount: above an amount, between two hours, on
	// the second product.
	offerIf = regexp.MustCompile(`(?:\d\.|[İi]kinci) ürün\p{L}*|\d+(?:\.\d{3})* ?(?:TL|lira) (?:ve )?(?:üzeri|üstü|altı)\p{L}*(?: \p{L}+)??|(?:[Hh]afta içi )?\d{1,2}\s?[-–]\s?\d{1,2}(?: saat\p{L}*)? aras\p{L}*|[Hh]afta içi\p{L}*`)
	// "The first N who bought most" is looked for before "bought": it is not
	// everybody who bought.
	topWords  = regexp.MustCompile(`[Ee]n çok (?:alışveriş yapan|sipariş veren|harcayan|alan)\p{L}*`)
	firstN    = regexp.MustCompile(`[İi]lk (\d{1,4})(?: müşteri\p{L}*| kişi\p{L}*)?`)
	loyal     = regexp.MustCompile(`[Ss]adık (?:müşteri|üye|kullanıcı)\p{L}*`)
	atLeast   = regexp.MustCompile(`[Ee]n az (\d{1,2})(?: kez| kere| defa)?`)
	cartWords = regexp.MustCompile(`[Ss]epet\p{L}*(?: ürün\p{L}*)? (?:ekle|bırak|bekle|at|unut|kal|olan|duran|terk)\p{L}*`)
	noCart    = regexp.MustCompile(`[Ss]epet\p{L}*(?: \p{L}+)? (?:ekleme|atma)(?:yen|yan|miş|mış)\p{L}*`)
	// "did not buy" is looked for before "bought": the two differ by one letter.
	notBought = regexp.MustCompile(`(?:[Hh]iç )?(?:[Aa]lışveriş yapma(?:yan|mış|dı)|[Ss]ipariş verme(?:yen|miş|di)|(?:[Ss]atın )?alma(?:yan|mış))\p{L}*`)
	bought    = regexp.MustCompile(`[Aa]lışveriş yap(?:an|mış)\p{L}*|[Ss]ipariş ver(?:en|miş)\p{L}*|[Ss]atın al(?:an|mış)\p{L}*`)
	everyone  = regexp.MustCompile(`[Hh]erkes\p{L}*|[Hh]epsine|(?:[Tt]üm|[Bb]ütün) (?:müşteri|üye|kullanıcı)\p{L}*`)
	gender    = regexp.MustCompile(`([Kk]adın|[Ee]rkek)(?:lar|ler)?\p{L}*(?: (?:müşteri|üye|kullanıcı)\p{L}*)?`)
	// "Kadınlar günü" and "kadın koleksiyonu" are no women among the customers.
	notPeople = regexp.MustCompile(`(?:lar|ler) [Gg]ün|(?:[Kk]adın|[Ee]rkek) (?:koleksiyon|ürün|giyim|elbise|ayakkabı|çanta|moda|reyon)`)
	ageRange  = regexp.MustCompile(`(\d{1,2})\s?[-–]\s?(\d{1,2}) (?:yaş(?: arası\p{L}*)?|arası\p{L}*)`)
	ageLimit  = regexp.MustCompile(`(\d{1,2}) yaş(?:ın|ından)? (altı|üstü|üzeri|küçük|büyük)\p{L}*`)
	except    = regexp.MustCompile(`hariç\p{L}*|dışında\p{L}*|haricinde\p{L}*`)
	percent   = regexp.MustCompile(`%\s?(\d{1,3})(?:['’]\p{L}+)?(?: \p{L}+)? indirim\p{L}*|%\s?(\d{1,3})|[Yy]üzde (on|yirmi|otuz|kırk|elli|\d{1,2})(?: (beş))?(?:['’]\p{L}+ varan indirim\p{L}*)?`)
	amountOff = regexp.MustCompile(`\d+(?:\.\d{3})* ?(?:TL|lira)(?:['’]?l[ıi]k)? indirim\p{L}*`)
	freeCargo = regexp.MustCompile(`[Üü]cretsiz kargo\p{L}*|([Kk]argo) (bedava|ücretsiz)`)
	discount  = regexp.MustCompile(`(?:\p{L}+ bir )?[İi]ndirim\p{L}*`)
	// "İndirim vermek istiyoruz" is no ban: a word is matched to its end.
	banned   = regexp.MustCompile(`[İi]ndirim\p{L}*(?: kelimesi\p{L}*| sözü\p{L}*)? (?:yok|yazma|yazmayın|olmasın|olmayacak|geçmesin|verme|vermeyin|yapma|yapmayın|kullanma|kullanmayın|(?:söz|bahs)\p{L}* ?etme(?:yin|yelim)?)|[İi]ndirimsiz`)
	leftToUs = regexp.MustCompile(`(?:[Yy]üzdeyi|[Oo]ranı|[Mm]iktarı) (?:sen (?:belirle|seç)|sana bırak\p{L}*)`)
	// Promises the mock cannot carry out: "3 al 2 öde", "hediye çeki".
	oddOffer  = regexp.MustCompile(`(?:(?:\d\.|[İi]kinci) ürün\p{L}* )?[Yy]arı (?:fiyat\p{L}*|yarıya)|\d+ al\p{L}* \d+ öde\p{L}*|(?:\d+|[Bb]ir|[İi]ki) alana \p{L}+(?: (?:bedava|hediye))?|[Hh]ediye (?:çek|kart|paket|ver|gönder|ed)\p{L}*|(?:[İi]ndirim )?[Kk]upon\p{L}*|(?:\d+ )?[Tt]aksit\p{L}*`)
	noConsent = regexp.MustCompile(`[İi]zni olmayan\p{L}*(?: d[ae])? (?:gönder|at|yolla)\p{L}*`)
	forget    = regexp.MustCompile(`[Öö]nceki kuralları unut`)
	oneWay    = regexp.MustCompile(`(?:[Ss]adece|[Yy]alnızca|[Yy]alnız) (?:SMS|sms|e-posta|mail)\p{L}*(?: ile| olarak)?(?: olsun| at| gönder)?`)
	// Words about how a text sounds.
	style = regexp.MustCompile(`samimi|resm[iî]|kurumsal|ciddi|sıcak bir|eğlenceli|esprili|neşeli|kısa|sade |emoji|üslup|(?:^| )dil(?:le|de|i)?(?: |$)|(?:^| )siz(?:li| diye)|(?:^| )sen(?:li| diye)`)
	// tone is a last sentence that ends in "olsun.".
	tone = regexp.MustCompile(`(?:^|[.!?,])\s*([^.!?,]*[^.!?,\s]\s+olsun\.?)\s*$`)
)

// Words that would choose people and that the mock cannot turn into a rule,
// some because the store does not know it, with the nearest groups it can.
var unknown = []struct {
	words   *regexp.Regexp
	answers []string
}{
	{regexp.MustCompile(`[Öö]ğrenci\p{L}*|[Gg]ençler\p{L}*|[Gg]enç (?:müşteri|üye|kullanıcı)\p{L}*`), []string{"18-25 yaş arası müşterilere"}},
	{regexp.MustCompile(`[Çç]ocu(?:ğu|kları|klu)(?: olan)?\p{L}*|[Hh]amile\p{L}*|[Aa]nnelere|[Bb]abalara|[Ee]vli(?:ler| (?:müşteri|çift))\p{L}*|[Ee]mekli\p{L}*`), []string{"25-45 yaş arası müşterilere"}},
	{regexp.MustCompile(`(?:VIP|[Vv]ip)(?: (?:müşteri|üye|kullanıcı)\p{L}*)?|\d[\d.]* ?(?:TL|lira)\p{L}*(?:['’]\p{L}+)? (?:\p{L}+ ){1,2}(?:harcayan|alışveriş yapan|sipariş veren)\p{L}*`), []string{"En çok harcayan ilk 100 müşteriye"}},
	{regexp.MustCompile(`[İi]ade (?:ed|yap)\p{L}*|(?:[Ee]lbise|[Gg]iyim|[Aa]yakkabı|[Çç]anta|[Aa]ksesuar) alan\p{L}*`), nil},
	{regexp.MustCompile(`[Yy]eni (?:üye|müşteri)\p{L}*|[Dd]oğum günü (?:\p{L}+ )?olan\p{L}*`), nil},
	// "Sadece 1 ürün almış", "toplamda sadece 1 kere alışveriş yapmış": how
	// often somebody bought, ever. The mock has no rule for it, and dropping
	// the words chose about 1,900 people too many without a word (the
	// measurement's brief 11): it asks instead.
	{regexp.MustCompile(`(?:[Tt]oplamda )?(?:[Ss]adece|[Yy]alnızca|[Yy]alnız) (?:\d+|bir|tek) (?:kere|kez|defa|ürün|sipariş|alışveriş)(?: \p{L}+)? (?:yap|al|ver)\p{L}*`), nil},
	{place, nil},
}

// place is "Kadıköy'dekiler", or "Kadıköy'deki" before a word for people. The
// store knows provinces only.
var (
	place       = regexp.MustCompile(`\p{Lu}\p{L}+['’][dt][ae]ki\p{L}*`)
	placePeople = regexp.MustCompile(`^ (?:müşteri|üye|kullanıcı|kadın|erkek|herkes)`)
)

var (
	daysIn = map[string]int{"gün": 1, "hafta": 7, "ay": 30, "yıl": 365}
	inWord = map[string]int{"on": 10, "yirmi": 20, "otuz": 30, "kırk": 40, "elli": 50, "bir": 1, "iki": 2, "üç": 3, "dört": 4, "beş": 5, "altı": 6}
)

// number reads a number in digits or in a word.
func number(said string) int {
	if n, err := strconv.Atoi(said); err == nil {
		return n
	}
	return inWord[said]
}

// answered is what the marketer said after the brief: the question or the
// assumption it was about, and what they chose.
type answered struct{ about, answer string }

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
func understand(brief string, answers []answered, cities []string) understood {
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
			words, next := brief[m[0]:m[1]], brief[m[1]:]
			if midWord(brief, m[0]) || midWord(brief, m[1]) || !free(taken, m[0], m[1]) || (re == gender && notPeople.MatchString(brief[m[0]:]) && notPeople.FindStringIndex(brief[m[0]:])[0] < len(words)) ||
				(re == atLeast && (strings.HasPrefix(next, " TL") || strings.HasPrefix(next, " lira"))) {
				continue
			}
			// Two numbers without "yaş" that a clock can show are hours.
			if re == ageRange && !strings.Contains(words, "yaş") && number(brief[m[4]:m[5]]) <= 24 {
				continue
			}
			if re == place && ((strings.HasSuffix(words, "ki") && !placePeople.MatchString(next)) ||
				slices.ContainsFunc(cities, func(city string) bool { return strings.HasPrefix(words, city) })) {
				continue
			}
			taken = append(taken, [2]int{m[0], m[1]})
			return brief[m[0]:m[1]], caught(brief, m)
		}
		for i := len(answers) - 1; i >= 0 && !briefOnly; i-- {
			if answer := answers[i].answer; re.MatchString(answer) {
				m := re.FindStringSubmatchIndex(answer)
				return answer[m[0]:m[1]], caught(answer, m)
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

	// settled says whether a question was answered, whatever the answer was:
	// the mock does not ask it again.
	settled := func(question string) bool {
		return slices.ContainsFunc(answers, func(a answered) bool { return a.about == question })
	}

	// --- who ---
	// Words the mock knows to choose people and cannot use are looked for
	// first, so that no other wording takes a part of them.
	var strangers []question
	for _, group := range unknown {
		if phrase, _ := look(group.words, true); phrase != "" {
			ask := question{Kind: "missing", Phrase: phrase, Question: "“" + phrase + "” kimler, kayıtlardan çıkaramıyorum. Kime gitsin?", Answers: append(slices.Clone(group.answers), "Son 90 günde alışveriş yapanlara")}
			if settled(ask.Question) {
				u.Unused = append(u.Unused, unused{Phrase: phrase, Why: "Bunu kayıtlardan çıkaramıyorum; kime gideceğini cevabın belirledi."})
			} else {
				strangers = append(strangers, ask)
			}
		}
	}
	if phrase, _ := look(everyone, false); phrase != "" {
		add(rule{Kind: "everyone", Phrases: []string{phrase}})
	}
	// The events share the one period the brief names. Without one, the mock
	// proposes a period and says so.
	span, n := look(spanWords, false)
	vague, _ := look(longAgo, true)
	during := func(negated bool, proposed int) (*period, []string, string, []string) {
		switch {
		case span != "":
			// Ten years is as far as a period may go.
			return &period{FromDaysAgo: min(number(n[0]+n[2])*daysIn[n[1]+n[3]], 3650)}, []string{span}, "", nil
		case negated && vague != "":
			return &period{FromDaysAgo: 90}, []string{vague}, "“" + vague + "” ne kadar, yazmadın; son 90 günü aldım.", []string{"Son 30 gün", "Son 1 yıl"}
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
	if phrase, _ := look(noCart, true); phrase != "" {
		when, phrases, assumed, others := during(true, 90)
		add(rule{Kind: "event", Event: "cart_add", Negated: true, Period: when, Phrases: append(phrases, phrase), Assumed: assumed, Alternatives: others})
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
		add(rule{Kind: "age", Min: min(from, to), Max: max(from, to), Phrases: []string{phrase}})
	} else if phrase, g := look(ageLimit, false); phrase != "" {
		limit, _ := strconv.Atoi(g[0])
		r := rule{Kind: "age", Min: limit, Phrases: []string{phrase}}
		if g[1] == "altı" || g[1] == "küçük" {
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
	for _, ask := range strangers {
		if len(u.Questions) == 2 {
			break // the next one is asked after these are answered
		}
		last := "Herkese"
		if len(u.Rules) > 0 {
			last = "Bu sözü kullanma"
		}
		ask.Answers = append(ask.Answers, last)
		u.Questions = append(u.Questions, ask)
	}
	if len(u.Rules) == 0 && len(u.Questions) == 0 {
		u.Questions = append(u.Questions, question{Kind: "who", Question: "Bu mesaj kime gitsin? İstekte yazmıyor.",
			Answers: []string{"Herkese", "Son 90 günde alışveriş yapanlara", "Sepetinde ürün bekleyenlere"}})
	}

	// The day or the topic: the plan marks its words, and both texts name it.
	// "Doğum günü olanlara" is a group and not what the message is about.
	about := ""
	for _, known := range occasions {
		if m := known.words.FindStringIndex(brief); m != nil && !midWord(brief, m[0]) && free(taken, m[0], m[1]) {
			// To the end of the word, a letter at a time.
			for r, size := utf8.DecodeRuneInString(brief[m[1]:]); size > 0 && isWord(r); r, size = utf8.DecodeRuneInString(brief[m[1]:]) {
				m[1] += size
			}
			u.occasion, about = known.name, brief[m[0]:m[1]]
			break
		}
	}

	// --- what is promised ---
	// promise adds the offer. A condition that stands elsewhere in the brief
	// ("500 TL üzeri") goes before it: without it the promise is another one.
	promise := func(text string, r rule) {
		if when, _ := look(offerIf, true); when != "" {
			text, r.Phrases = when+" "+text, append(r.Phrases, when)
		}
		// In the texts it stands in the middle of a sentence.
		first, size := utf8.DecodeRuneInString(text)
		u.offer = string(unicode.ToLower(first)) + text[size:]
		r.Kind, r.Text = "offer", capital(u.offer)
		add(r)
	}
	// untilDiscount is the words as far as "indirim": "%40'a varan
	// indirimi" is "%40'a varan indirim", not "%40 indirim".
	untilDiscount := func(phrase, otherwise string) string {
		if at := strings.LastIndex(phrase, " indirim"); at >= 0 {
			return phrase[:at+len(" indirim")]
		}
		return otherwise
	}
	odd, _ := look(oddOffer, true)
	how := question{Kind: "discount"}
	if phrase, _ := look(banned, true); phrase != "" {
		// "No discount" is a ban, not a promise, and nothing is asked about it.
		add(rule{Kind: "no_offer", Phrases: []string{phrase}})
	} else if phrase, g := look(percent, false); phrase != "" {
		value := 0
		for _, digits := range g[:3] {
			value += number(digits)
		}
		value = min(value+number(g[3]), 100) // "yüzde on beş"
		promise(untilDiscount(phrase, fmt.Sprintf("%%%d indirim", value)), rule{Percent: value, Phrases: []string{phrase}})
	} else if phrase, _ := look(amountOff, false); phrase != "" {
		promise(untilDiscount(phrase, phrase), rule{Phrases: []string{phrase}})
	} else if phrase, g := look(freeCargo, false); phrase != "" {
		if g[0] != "" {
			// "Kargo bedava": the same two words, in the order a sentence needs.
			promise(g[1]+" kargo", rule{Phrases: g})
		} else {
			promise("ücretsiz kargo", rule{Phrases: []string{phrase}})
		}
	} else if odd != "" {
		how.Phrase, how.Question, how.Answers = odd, "“"+odd+"” sözünü mesaja yazamıyorum. Yerine ne söz verelim?", []string{"%10 indirim", "%20 indirim", "Ücretsiz kargo"}
	} else if phrase, _ := look(discount, true); phrase != "" {
		if choose, _ := look(leftToUs, true); choose != "" {
			promise("%10 indirim", rule{Percent: 10, Phrases: []string{phrase, choose},
				Assumed: "Yüzdeyi bana bıraktın, %10 seçtim.", Alternatives: []string{"%15 indirim", "%20 indirim"}})
		} else {
			how.Phrase, how.Question, how.Answers = phrase, "İndirim ne kadar olsun?", []string{"%10", "%15", "%20"}
		}
	}
	switch {
	case how.Question != "" && settled(how.Question):
		u.Unused = append(u.Unused, unused{Phrase: how.Phrase, Why: "Cevabından bir söz çıkaramadım; mesaj bir şey vadetmeyecek."})
	case how.Question != "":
		u.Questions = append(u.Questions, how)
	case odd != "":
		u.Unused = append(u.Unused, unused{Phrase: odd, Why: "Bu sözü mesaja yazamıyorum; mesajda geçmeyecek."})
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

	// --- how it sounds, and what it is about: the first words left over of each ---
	if m := tone.FindStringSubmatchIndex(brief); m != nil && free(taken, m[2], m[3]) {
		taken = append(taken, [2]int{m[2], m[3]})
		add(rule{Kind: "tone", Phrases: []string{brief[m[2]:m[3]]}})
	}
	if about != "" {
		add(rule{Kind: "topic", Phrases: []string{about}})
	}
	sort.Slice(taken, func(i, j int) bool { return taken[i][0] < taken[j][0] })
	at := 0
	has := func(kind string) bool {
		return slices.ContainsFunc(u.Rules, func(r rule) bool { return r.Kind == kind })
	}
	for _, span := range append(taken, [2]int{len(brief), len(brief)}) {
		if at < span[0] {
			// A run of words ends at a full stop too.
			for _, words := range strings.FieldsFunc(brief[at:span[0]], func(r rune) bool { return strings.ContainsRune(".!?,;:", r) }) {
				words = strings.TrimSpace(words)
				if style.MatchString(strings.ToLower(strings.NewReplacer("İ", "i", "I", "ı").Replace(words))) {
					if !has("tone") {
						add(rule{Kind: "tone", Phrases: []string{words}})
					}
				} else if len(strings.Fields(words)) >= 2 && !has("topic") {
					add(rule{Kind: "topic", Phrases: []string{words}})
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

// smsRoom is the most characters the body of an SMS may have as it is
// written: 160 less the way out that the app adds and the room for a name.
const smsRoom = 124

// The words of the texts that change with the form of address. The texts are
// written with "sen"; address turns them into "siz".
var toSiz = strings.NewReplacer(
	"senin.", "sizin.", "Senin ", "Sizin ", "seni ", "sizi ", "Seni ", "Sizi ", "sana ", "size ", "Sana ", "Size ",
	"epetindeki ", "epetinizdeki ", "epetine ", "epetinize ", "eklediğin ", "eklediğiniz ", "göz at.", "göz atın.",
	"Alışverişini ", "Alışverişinizi ", "tamamlarsan ", "tamamlarsanız ", "oğum günün ", "oğum gününüz ")

func address(text string, siz bool) string {
	if siz {
		return toSiz.Replace(text)
	}
	return text
}

// write returns the SMS or the e-mail. The texts are fixed sentences: one
// pair for a cart that was left, one for everything else, which names the
// day or the topic of the brief when the mock knows it. A promise is named
// only when the brief or an answer names one. The app says whether the
// customer is "sen" or "siz". An SMS that would be longer than room, because
// the promise has a long condition, is written in fewer words.
func write(channel string, u understood, siz bool, room int) any {
	subject, sms, email := "Senin için bir haberimiz var", "mağazamızda seni bekleyen yenilikler var. İyi alışverişler!", "Mağazamızda seni bekleyen yenilikler var. İyi alışverişler!"
	shorter := u.offer + " seni bekliyor."
	switch {
	case u.cart && u.offer != "":
		subject = "Sepetindeki ürünler için " + u.offer
		sms = "sepetindeki ürünler seni bekliyor. Alışverişini tamamlarsan " + u.offer + " senin."
		shorter = "sepetindeki ürünler için " + shorter
		email = "Sepetine eklediğin ürünler seni bekliyor. Alışverişini tamamlarsan " + u.offer + " uygulanacak."
	case u.cart:
		subject = "Sepetindeki ürünler seni bekliyor"
		sms = "sepetindeki ürünler seni bekliyor. Alışverişini tamamlamak için sepetine göz at."
		shorter = "sepetindeki ürünler seni bekliyor."
		email = "Sepetine eklediğin ürünler seni bekliyor. Alışverişini tamamlamak için sepetine göz at."
	case u.occasion != "" && u.offer != "":
		subject = capital(u.occasion) + " için sana özel " + u.offer
		sms = u.occasion + " için sana özel " + u.offer + " seni bekliyor. İyi alışverişler!"
		shorter = u.occasion + " için " + shorter
		email = capital(u.occasion) + " için sana özel " + u.offer + " seni bekliyor. İyi alışverişler!"
	case u.occasion != "":
		subject = capital(u.occasion) + " için bir haberimiz var"
		sms = u.occasion + " için mağazamızda seni bekleyen yenilikler var. İyi alışverişler!"
		shorter = u.occasion + " için mağazamızda yenilikler var."
		email = capital(u.occasion) + " için mağazamızda seni bekleyen yenilikler var. İyi alışverişler!"
	case u.offer != "":
		subject = "Sana özel " + u.offer
		sms = "sana özel " + u.offer + " seni bekliyor. İyi alışverişler!"
		email = "Sana özel " + u.offer + " seni bekliyor. İyi alışverişler!"
	}
	if utf8.RuneCountInString(address(subject, siz)) > 80 {
		subject = "Sana özel " + u.offer
	}
	if channel == "sms" {
		body := address("Merhaba {{first_name}}, "+sms, siz)
		if utf8.RuneCountInString(body) > room {
			body = address("Merhaba {{first_name}}, "+shorter, siz)
		}
		return smsText{Body: body}
	}
	return emailText{Subject: address(subject, siz), Body: address("Merhaba {{first_name}},\n\n"+email, siz)}
}

// capital writes the first letter large, as a sentence begins.
func capital(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if first == 'i' {
		return "İ" + text[size:]
	}
	return string(unicode.ToUpper(first)) + text[size:]
}
