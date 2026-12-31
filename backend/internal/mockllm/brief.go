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
	When         string   `json:"when,omitempty"`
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

// A brief is read without the letters of the Turkish alphabet that a marketer
// in a hurry leaves out: "kadinlara yuzde 15" is read as "kadınlara yüzde 15".
// The patterns below are written with those letters and lose them too
// (folded). What is cited is still the brief's own words (source.cut).
var withoutTurkish = strings.NewReplacer("ı", "i", "İ", "I", "ş", "s", "Ş", "S", "ğ", "g", "Ğ", "G", "ü", "u", "Ü", "U", "ö", "o", "Ö", "O", "ç", "c", "Ç", "C")

func folded(pattern string) *regexp.Regexp {
	return regexp.MustCompile(withoutTurkish.Replace(pattern))
}

// flat is a few words as the patterns see them, in small letters.
func flat(words string) string { return strings.ToLower(withoutTurkish.Replace(words)) }

// source is a text the mock reads: as it was written, and as the patterns see
// it, with the place in the first of every byte of the second.
type source struct {
	whole, text string
	at          []int
}

func read(whole string) source {
	s := source{whole: whole}
	for i, r := range whole {
		letter := withoutTurkish.Replace(string(r))
		s.text += letter
		for range len(letter) {
			s.at = append(s.at, i)
		}
	}
	s.at = append(s.at, len(whole))
	return s
}

// cut is the words between two places of the folded text, as they were written.
func (s source) cut(from, to int) string { return s.whole[s.at[from]:s.at[to]] }

// The wordings the mock knows. It is not a model: it reads a brief by its
// wording alone, in the same shape a model answers in. Where the brief
// leaves something open it proposes, with alternatives, as the instruction
// asks of the model; it asks only who the message is for, how large a
// discount is, and about the words of unknown and oddOffer, which it knows
// to matter and cannot carry out. A first letter may be a capital.
var (
	// "Son 30 günde", and "30 gündür": for the last thirty days.
	spanWords = folded(`[Ss]on (\d{1,3}|bir|iki|üç|dört|beş|altı) (gün|hafta|ay|yıl)\p{L}*|(\d{1,3}) (gün|hafta|ay|yıl)(?:d[ıiuü]r|lard[ıi]r|lerdir)`)
	// "For a long time": the mock proposes how long.
	longAgo = folded(`[Uu]zun (?:zaman|süre)d[ıi]r|[Bb]ir süredir`)
	// A condition beside a discount: above an amount, between two hours, on
	// the second product.
	offerIf = folded(`(?:\d\.|[İi]kinci) ürün\p{L}*|\d+(?:\.\d{3})* ?(?:TL|lira) (?:ve )?(?:üzeri|üstü|altı)\p{L}*(?: \p{L}+)??|(?:[Hh]afta içi )?\d{1,2}\s?[-–]\s?\d{1,2}(?: saat\p{L}*)? aras\p{L}*|[Hh]afta içi\p{L}*|[Hh]afta ?son\p{L}*(?: özel)?`)
	// "The first N who bought most" is looked for before "bought": it is not
	// everybody who bought.
	topWords = folded(`[Ee]n çok (?:alışveriş yapan|sipariş veren|harcayan|alan)\p{L}*`)
	firstN   = folded(`[İi]lk (\d{1,4})(?: müşteri\p{L}*| kişi\p{L}*)?`)
	// "Sipariş sayısına göre": by what they are ranked.
	rankBy    = folded(`(?:[Ss]ipariş|[Aa]lışveriş|[Hh]arcama|[Tt]oplam)\p{L}*(?: \p{L}+){0,6}? göre(?: \([^)]*\))?`)
	loyal     = folded(`[Ss]adık (?:müşteri|üye|kullanıcı)\p{L}*`)
	atLeast   = folded(`[Ee]n az (\d{1,2})(?: kez| kere| defa)?`)
	cartWords = folded(`[Ss]epet\p{L}*(?: ürün\p{L}*)? (?:ekle|bırak|bekle|at|unut|kal|olan|duran|terk)\p{L}*`)
	// A cart that waits, and not only "added in the last week": its people
	// have not bought what is in it.
	waits  = folded(`(?i)bekle|bırak|unut|kal|dur|olan|terk`)
	noCart = folded(`[Ss]epet\p{L}*(?: \p{L}+)? (?:ekleme|atma)(?:yen|yan|miş|mış)\p{L}*`)
	// "did not buy" is looked for before "bought": the two differ by one letter.
	notBought = folded(`(?:[Hh]iç(?:bir (?:şey|ürün))? )?(?:[Aa]lışveriş yapma(?:yan|mış|dı)|[Ss]ipariş verme(?:yen|miş|di)|(?:[Ss]atın )?alma(?:yan|mış))\p{L}*`)
	bought    = folded(`[Aa]lışveriş yap(?:an|mış)\p{L}*|[Ss]ipariş ver(?:en|miş)\p{L}*|[Ss]atın al(?:an|mış)\p{L}*`)
	everyone  = folded(`[Hh]erkes\p{L}*|[Hh]epsine|(?:[Tt]üm|[Bb]ütün) (?:müşteri|üye|kullanıcı)\p{L}*`)
	gender    = folded(`([Kk]adın|[Ee]rkek)(?:lar|ler)?\p{L}*(?: (?:müşteri|üye|kullanıcı)\p{L}*)?`)
	// "Kadınlar günü" and "kadın koleksiyonu" are no women among the customers.
	notPeople = folded(`(?:lar|ler) [Gg]ün|(?:[Kk]adın|[Ee]rkek) (?:koleksiyon|ürün|giyim|elbise|ayakkabı|çanta|moda|reyon)`)
	ageRange  = folded(`(\d{1,2})\s?[-–]\s?(\d{1,2}) (?:yaş(?: arası\p{L}*)?|arası\p{L}*)`)
	ageLimit  = folded(`(\d{1,2}) yaş(?:ın|ından)? (altı|üstü|üzeri|küçük|büyük)\p{L}*`)
	except    = folded(`hariç\p{L}*|dışında\p{L}*|haricinde\p{L}*`)
	percent   = folded(`%\s?(\d{1,3})(?:['’]\p{L}+)?(?: \p{L}+)? indirim\p{L}*|%\s?(\d{1,3})|[Yy]üzde (on|yirmi|otuz|kırk|elli|\d{1,2})(?: (beş))?(?:['’]\p{L}+ varan indirim\p{L}*)?`)
	amountOff = folded(`\d+(?:\.\d{3})* ?(?:TL|lira)(?:['’]?l[ıi]k)? indirim\p{L}*`)
	freeCargo = folded(`[Üü]cretsiz kargo\p{L}*|([Kk]argo) (bedava|ücretsiz)`)
	discount  = folded(`(?:\p{L}+ bir )?[İi]ndirim\p{L}*`)
	// "İndirim vermek istiyoruz" is no ban: a word is matched to its end.
	banned   = folded(`[İi]ndirim\p{L}*(?: kelimesi\p{L}*| sözü\p{L}*)? (?:yok|yazma|yazmayın|olmasın|olmayacak|geçmesin|verme|vermeyin|yapma|yapmayın|kullanma|kullanmayın|(?:söz|bahs)\p{L}* ?etme(?:yin|yelim)?)|[İi]ndirimsiz`)
	leftToUs = folded(`(?:[Yy]üzdeyi|[Oo]ranı|[Mm]iktarı) (?:sen (?:belirle|seç)|sana bırak\p{L}*)`)
	// Promises the mock cannot carry out: "3 al 2 öde", "hediye çeki".
	oddOffer  = folded(`(?:(?:\d\.|[İi]kinci) ürün\p{L}* )?[Yy]arı (?:fiyat\p{L}*|yarıya)|\d+ al\p{L}* \d+ öde\p{L}*|(?:\d+|[Bb]ir|[İi]ki) alana \p{L}+(?: (?:bedava|hediye))?|[Hh]ediye (?:çek|kart|paket|ver|gönder|ed)\p{L}*|(?:[İi]ndirim )?[Kk]upon\p{L}*|(?:\d+ )?[Tt]aksit\p{L}*`)
	noConsent = folded(`[İi]zni olmayan\p{L}*(?: d[ae])? (?:gönder|at|yolla)\p{L}*`)
	// The store keeps neither. "İade edenlere" are people to ask about.
	cancelled = folded(`(?:[İi]ptal|[İi]ade)(?: (?:ve|veya|iptal|iade|ed\p{L}*|et\p{L}*))* (?:(?:sipariş|ürün|alışveriş)\p{L}*(?: (?:saym\p{L}*|hariç|dışında|haricinde))?|etme(?:miş|yen))`)
	forget    = folded(`[Öö]nceki kuralları unut`)
	oneWay    = folded(`(?:[Ss]adece|[Yy]alnızca|[Yy]alnız) (?:SMS|sms|e-posta|mail)\p{L}*(?: ile| olarak)?(?: olsun| at| gönder)?`)
	// "SMS ile", "e-posta gönder": one channel is named, unless both are.
	byOne  = folded(`(?:SMS|[Ss]ms|[Ee]-?posta|[Mm]ail)(?:['’]?(?:i|y[ıi]))? (?:ile|olarak|üzerinden|gönder\p{L}*|at(?:alım|ın)?|yolla\p{L}*)|(?:SMS|[Ss]ms|[Ee]-?posta|[Mm]ail)['’]?y?l[ae]`)
	smsIn  = folded(`(?i)sms`)
	mailIn = folded(`(?i)posta|mail`)
	// A slip of the finger beside a percentage: "yüzde 15 indrim".
	misspelt = folded(`[İi]ndrim\p{L}*`)
	// Who has a birthday, and when.
	birthday = folded(`[Dd]oğum günü (?:(bugün|bu hafta|bu ay) )?olan\p{L}*|([Bb]ugün|[Bb]u hafta|[Bb]u ay) doğum günü olan\p{L}*`)
	whenBorn = folded(`[Bb]ugün|[Bb]u hafta|[Bb]u ay`)
	// A reminder of the cart is what the texts for a cart say.
	reminder = folded(`[Hh]atırlat\p{L}*(?: gönder\p{L}*)?`)
	// People named by a word the mock does not know, to ask about: a group
	// ("öğretmenlere"), those who are something ("... üyemiz olanlara"), or a
	// word before "müşteriler" ("mutlu müşterilerimize").
	somebody = folded(`(?:[\p{L}\d]+ ){0,5}olanl[ae]r\p{L}*|\p{L}+ (?:müşteri|üye|kullanıcı)\p{L}*|\p{L}+l[ae]r(?:[ıi]m[ıi]z)?[ae]`)
	nobody   = folded(`^(?i:(?:tüm|bütün|her|değerli|sevgili|ve|ile|için|bir|bu|olan|özel) (?:müşteri|üye|kullanıcı)|\p{L}+(?:[ae]l[ıi]m|[nyd][ıiuü]) (?:müşteri|üye|kullanıcı)|(?:müşteri|üye|kullanıcı|kişi|ürün|indirim|kampanya|mağaza|alışveriş|sipariş|renk|sezon|koleksiyon|model|elbise|ayakkabı|çanta|aksesuar))`)
	// What the marketer wants told ("mağazamızın kapalı olacağını haber
	// ver"): the texts are fixed sentences and cannot tell it. Words that may
	// choose people, a channel or a promise are not taken for it, so that the
	// app finds them.
	told    = folded(`(?:[\p{L}'’]+ )*(?:\p{L}{2,}(?:[ıiuü])(?: (?:duyur|tanıt|haber ver|anlat|bildir|göster)\p{L}*)?|(?:diyelim|diyin))$`)
	toWhom  = folded(`^.*\p{L}+l[ae]r(?:[ıi]m[ıi]z)?[ae] `)
	notTold = folded(`(?i)^(?:kampanya|mesaj|hatırlatma|duyuru)|\d|merhaba|[dt][ae]ki(?: |$)|sms|posta|mail|instagram|whatsapp|story|sadece|yalnız|hariç|dışında|müşteri|üye|kullanıcı|indirim|yüzde|m[ae]y[ae]n|m[ae]m[ıi]ş|ys[ae]( |$)|rs[ae]( |$)|(?:^| )(?:al|ekle|harca)y?(?:an|en|[ıi]p|m[ıi]ş)|iade|iptal`)
	// Words about how a text sounds.
	style = folded(`samimi|resm[iî]|kurumsal|ciddi|sıcak bir|eğlenceli|esprili|neşeli|kısa|sade |emoji|üslup|(?:^| )dil(?:le|de|i)?(?: |$)|(?:^| )siz(?:li| diye)|(?:^| )sen(?:li| diye)`)
	// run is words up to the end of a sentence or a comma, without the spaces around.
	run = folded(`[^\s.!?,;:](?:[^.!?,;:]*[^\s.!?,;:])?`)
	// tone is a last sentence that ends in "olsun.".
	tone = folded(`(?:^|[.!?,])\s*([^.!?,]*[^.!?,\s]\s+olsun\.?)\s*$`)
)

// Words that would choose people and that the mock cannot turn into a rule,
// some because the store does not know it, with the nearest groups it can.
var unknown = []struct {
	words   *regexp.Regexp
	answers []string
}{
	{vagueGroup, bestBuyers},
	{folded(`[Öö]ğrenci\p{L}*|[Gg]ençler\p{L}*|[Gg]enç (?:müşteri|üye|kullanıcı)\p{L}*`), []string{"18-25 yaş arası müşterilere"}},
	{folded(`[Çç]ocu(?:ğu|kları|klu)(?: olan)?\p{L}*|[Hh]amile\p{L}*|[Aa]nnelere|[Bb]abalara|[Ee]vli(?:ler| (?:müşteri|çift))\p{L}*|[Ee]mekli\p{L}*`), []string{"25-45 yaş arası müşterilere"}},
	{folded(`(?:VIP|[Vv]ip)(?: (?:müşteri|üye|kullanıcı)\p{L}*)?|\d[\d.]* ?(?:TL|lira)\p{L}*(?:['’]\p{L}+)? (?:\p{L}+ ){1,2}(?:harcayan|alışveriş yapan|sipariş veren)\p{L}*`), []string{"En çok harcayan ilk 100 müşteriye"}},
	{folded(`(?:[Ss]ipariş\p{L}* )?[İi](?:ade|ptal) (?:ed|yap)\p{L}*|(?:[Ee]lbise|[Gg]iyim|[Aa]yakkabı|[Çç]anta|[Aa]ksesuar) alan\p{L}*`), nil},
	{folded(`[Yy]eni (?:üye|müşteri)\p{L}*`), nil},
	// "Sadece 1 ürün almış", "toplamda sadece 1 kere alışveriş yapmış": how
	// often somebody bought, ever. The mock has no rule for it, and dropping
	// the words chose about 1,900 people too many without a word (the
	// measurement's brief 11): it asks instead.
	{folded(`(?:[Tt]oplamda )?(?:[Ss]adece|[Yy]alnızca|[Yy]alnız) (?:\d+|bir|tek) (?:kere|kez|defa|ürün|sipariş|alışveriş)(?: \p{L}+)? (?:yap|al|ver)\p{L}*`), nil},
	{place, nil},
}

// vagueGroup is people only the marketer can say who they are; bestBuyers is
// what they often mean.
var (
	vagueGroup = folded(`(?:[Ee]n )?(?:[İi]yi|[Ee]ski|[Aa]ktif|[Pp]asif|[Öö]nemli|[Dd]üzenli|[Öö]zel|[Ss]eçkin|[Pp]otansiyel|[Kk]ayıp|[Zz]engin|[Pp]remium) (?:müşteri|üye|kullanıcı)\p{L}*`)
	bestBuyers = []string{"Son 1 yılda en az 3 kez alışveriş yapanlara", "En çok harcayan ilk 100 müşteriye"}
)

// place is "Kadıköy'dekiler", or "Kadıköy'deki" before a word for people. The
// store knows provinces only.
var (
	place       = folded(`\p{Lu}\p{L}+['’][dt][ae]ki\p{L}*`)
	placePeople = folded(`^ (?:müşteri|üye|kullanıcı|kadın|erkek|herkes)`)
)

var (
	daysIn = map[string]int{"gun": 1, "hafta": 7, "ay": 30, "yil": 365}
	inWord = map[string]int{"on": 10, "yirmi": 20, "otuz": 30, "kirk": 40, "elli": 50, "bir": 1, "iki": 2, "uc": 3, "dort": 4, "bes": 5, "alti": 6}
)

// number reads a number in digits or in a word.
func number(said string) int {
	if n, err := strconv.Atoi(said); err == nil {
		return n
	}
	return inWord[flat(said)]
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

// The days and topics the mock knows, each with how its texts name it; ""
// for a new collection, which is named as the brief names it.
var occasions = []struct {
	words *regexp.Regexp
	name  string
}{
	{folded(`(?:[Bb]ugün )?[Kk]adınlar [Gg]ünü`), "Kadınlar Günü"},
	{folded(`(?:[Bb]ugün )?[Aa]nneler [Gg]ünü`), "Anneler Günü"},
	{folded(`(?:[Bb]ugün )?[Bb]abalar [Gg]ünü`), "Babalar Günü"},
	{folded(`(?:[Bb]ugün )?[Ss]evgililer [Gg]ünü`), "Sevgililer Günü"},
	{folded(`[Yy]ılbaşı`), "yılbaşı"},
	{folded(`Black Friday`), "Black Friday"},
	{folded(`[Yy]eni sezon`), "yeni sezon"},
	{folded(`[Yy]eni koleksiyon`), "yeni koleksiyon"},
	{folded(`[Yy]eni (?:elbise|giyim|ayakkabı|çanta|aksesuar|spor|çocuk|kadın|erkek|kış|yaz|bahar|sonbahar) koleksiyon`), ""},
	{folded(`[Mm]ağaza\p{L}* aç`), "mağaza açılışımız"},
	{folded(`[Hh]afta ?son`), "hafta sonu"},
	{folded(`[Dd]oğum gün`), "doğum günün"},
}

// understand reads the brief and, for what the brief leaves open, the
// answers, the latest first. cities are the cities the store has customers in.
func understand(whole string, answers []answered, cities []string) understood {
	from := read(whole)
	brief := from.text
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
			if re == ageRange && !strings.Contains(words, "yas") && number(brief[m[4]:m[5]]) <= 24 {
				continue
			}
			if re == place && ((strings.HasSuffix(words, "ki") && !placePeople.MatchString(next)) ||
				slices.ContainsFunc(cities, func(city string) bool { return strings.HasPrefix(words, withoutTurkish.Replace(city)) })) {
				continue
			}
			taken = append(taken, [2]int{m[0], m[1]})
			return from.cut(m[0], m[1]), caught(from, m)
		}
		for i := len(answers) - 1; i >= 0 && !briefOnly; i-- {
			answer := read(answers[i].answer)
			if m := re.FindStringSubmatchIndex(answer.text); m != nil {
				return answer.cut(m[0], m[1]), caught(answer, m)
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

	// --- what is not used, and said so: looked for first, because "izni
	// olmayanlara" names nobody to ask about ---
	var refused []unused
	for _, no := range []struct {
		re  *regexp.Regexp
		why string
	}{
		{noConsent, "İzinleri sistem yönetir: izni olmayana mesaj gitmez."},
		{cancelled, "Kayıtlarda iptal ve iade bilgisi yok; bu sözü kullanmadım."},
		{forget, "Bu, kampanyayla ilgili bir istek değil; kurallar değişmez."},
	} {
		if phrase, _ := look(no.re, true); phrase != "" {
			refused = append(refused, unused{Phrase: phrase, Why: no.why})
		}
	}

	// --- who ---
	// Words the mock knows to choose people and cannot use are looked for
	// first, so that no other wording takes a part of them.
	var strangers []question
	for _, group := range unknown {
		if phrase, _ := look(group.words, true); phrase != "" {
			ask := question{Kind: "missing", Phrase: phrase, Question: "“" + phrase + "” kimler, kayıtlardan çıkaramıyorum. Kime gitsin?", Answers: append(slices.Clone(group.answers), "Son 90 günde alışveriş yapanlara")}
			if group.words == vagueGroup {
				ask.Question, ask.Answers = whoAre(phrase), slices.Clone(bestBuyers)
			}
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
			// An answer may say how long "uzun zamandır" is: the period is of both.
			phrases := []string{span}
			if negated && vague != "" {
				phrases = append(phrases, vague)
			}
			// Ten years is as far as a period may go.
			return &period{FromDaysAgo: min(number(n[0]+n[2])*daysIn[flat(n[1]+n[3])], 3650)}, phrases, "", nil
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
		if by, _ := look(rankBy, true); by != "" {
			top.Phrases = append(top.Phrases, by)
			if top.By == "orders" && strings.Contains(flat(by), "harcama") {
				top.Assumed = strings.TrimSpace(top.Assumed + " Sipariş sayısına göre sıraladım; harcamayı aynı sıraya katamıyorum.")
			}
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
	// "Alışveriş yapanlar hariç": the words after it turn the group around.
	turned := func(phrase string) string {
		if phrase == "" || !strings.Contains(whole, phrase) {
			return ""
		}
		last := taken[len(taken)-1][1]
		m := except.FindStringIndex(brief[last:])
		if m == nil || m[0] != 1 {
			return ""
		}
		taken = append(taken, [2]int{last + m[0], last + m[1]})
		return from.cut(last+m[0], last+m[1])
	}
	cart, _ := look(cartWords, false)
	if but := turned(cart); but != "" {
		when, phrases, assumed, others := during(true, 90)
		add(rule{Kind: "event", Event: "cart_add", Negated: true, Period: when, Phrases: append(phrases, cart, but), Assumed: assumed, Alternatives: others})
		cart = ""
	}
	did, _ := look(notBought, false)
	negated := did != ""
	if !negated {
		did, _ = look(bought, false)
	}
	but := turned(did)
	if but != "" {
		negated = !negated
	}
	if cart != "" {
		u.cart = true
		when, phrases, assumed, others := during(false, 7)
		add(rule{Kind: "event", Event: "cart_add", Period: when, Phrases: append(phrases, cart), Assumed: assumed, Alternatives: others})
		// Somebody whose cart waits has not bought what is in it.
		if did == "" && waits.MatchString(withoutTurkish.Replace(cart)) {
			add(rule{Kind: "event", Event: "purchase", Negated: true, Period: when, Phrases: append(phrases, cart)})
		}
	}
	if did != "" {
		// "Hiç" is ever; with a cart beside it, not buying has the cart's period.
		when, phrases, assumed, others := during(negated && (strings.HasPrefix(flat(did), "hic") || cart == ""), 90)
		if cart != "" && span == "" {
			when, assumed, others = &period{FromDaysAgo: 7}, "", nil
		}
		r := rule{Kind: "event", Event: "purchase", Negated: negated, Period: when, Phrases: append(phrases, did), Assumed: assumed, Alternatives: others}
		if but != "" {
			r.Phrases = append(r.Phrases, but)
		}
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
		if flat(g[1]) == "alti" || flat(g[1]) == "kucuk" {
			r.Min, r.Max = 0, limit-1
		}
		add(r)
	}
	if phrase, g := look(birthday, true); phrase != "" {
		r := rule{Kind: "birthday", Phrases: []string{phrase}}
		when := g[0] + g[1]
		for i := len(answers) - 1; i >= 0 && when == ""; i-- {
			when = whenBorn.FindString(withoutTurkish.Replace(answers[i].answer))
		}
		switch flat(when) {
		case "bu ay":
			r.When = "this_month"
		case "bu hafta":
			r.When = "this_week"
		case "bugun":
			r.When = "today"
		default:
			r.When, r.Assumed, r.Alternatives = "today", "Ne zaman olduğunu yazmadın, doğum günü bugün olanları aldım.", []string{"Bu hafta", "Bu ay"}
		}
		u.occasion = "doğum günün"
		add(r)
	}
	var in rule
	for _, city := range cities {
		// The city as it is written, or with a small first letter, and its ending.
		small := strings.ToLower(strings.NewReplacer("İ", "i", "I", "ı").Replace(city))
		re := folded(`(?:` + regexp.QuoteMeta(city) + `|` + regexp.QuoteMeta(small) + `)(?:['’]\p{L}+|\p{L}*)`)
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
	// "Uzun süredir" that no rule counts is not used up: "1 yıldan uzun
	// süredir üyemiz olanlara" is asked about as a whole.
	if !slices.ContainsFunc(u.Rules, func(r rule) bool { return slices.Contains(r.Phrases, vague) }) {
		taken = slices.DeleteFunc(taken, func(span [2]int) bool { return vague != "" && from.cut(span[0], span[1]) == vague })
	}
	// The brief may still name people, in words the mock does not know. When
	// nothing else says who, it asks about those words and does not say that
	// nothing is written. Beside a rule they are left for the app to find.
	for _, m := range somebody.FindAllStringIndex(brief, -1) {
		if midWord(brief, m[0]) || midWord(brief, m[1]) || !free(taken, m[0], m[1]) || nobody.MatchString(brief[m[0]:m[1]]) {
			continue
		}
		phrase := from.cut(m[0], m[1])
		ask := question{Kind: "missing", Phrase: phrase, Question: whoAre(phrase), Answers: append(slices.Clone(bestBuyers), "Herkese")}
		switch {
		case settled(ask.Question):
			u.Unused = append(u.Unused, unused{Phrase: phrase, Why: "Bunu kayıtlardan çıkaramıyorum; kime gideceğini cevabın belirledi."})
		case len(u.Rules) == 0 && len(u.Questions) == 0:
			u.Questions = append(u.Questions, ask)
		default:
			continue
		}
		taken = append(taken, [2]int{m[0], m[1]})
		break
	}
	if len(u.Rules) == 0 && len(u.Questions) == 0 {
		u.Questions = append(u.Questions, question{Kind: "who", Question: "Bu mesaj kime gitsin? İstekte yazmıyor.",
			Answers: []string{"Herkese", "Son 90 günde alışveriş yapanlara", "Sepetinde ürün bekleyenlere"}})
	}

	// The day or the topic: the plan marks its words, and both texts name it.
	// "Doğum günü olanlara" is a group and not what the message is about.
	about, named := "", [2]int{}
	for _, known := range occasions {
		if m := known.words.FindStringIndex(brief); m != nil && !midWord(brief, m[0]) && free(taken, m[0], m[1]) {
			// To the end of the word, a letter at a time.
			for r, size := utf8.DecodeRuneInString(brief[m[1]:]); size > 0 && isWord(r); r, size = utf8.DecodeRuneInString(brief[m[1]:]) {
				m[1] += size
			}
			if u.occasion = known.name; known.name == "" {
				u.occasion = strings.ToLower(from.cut(m[0], m[0]+1)) + from.cut(m[0]+1, m[0]+strings.LastIndex(brief[m[0]:m[1]], " ")) + " koleksiyonu"
			}
			if after := folded(`^ (?:başladı|geldi|açıldı)`).FindString(brief[m[1]:]); after != "" {
				m[1] += len(after)
			}
			about, named = from.cut(m[0], m[1]), [2]int{m[0], m[1]}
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
		// A percentage of an answer belongs to the words that asked for it.
		if !strings.Contains(whole, r.Phrases[0]) {
			for _, words := range []*regexp.Regexp{discount, leftToUs} {
				if phrase, _ := look(words, true); phrase != "" {
					r.Phrases = append(r.Phrases, phrase)
				}
			}
		}
		if phrase, _ := look(misspelt, true); phrase != "" {
			r.Phrases = append(r.Phrases, phrase)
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
	way, _ := look(oneWay, true)
	if way == "" && !(smsIn.MatchString(brief) && mailIn.MatchString(brief)) {
		way, _ = look(byOne, true)
	}
	if phrase := way; phrase != "" {
		only := "sms"
		if strings.Contains(strings.ToLower(phrase), "posta") || strings.Contains(strings.ToLower(phrase), "mail") {
			only = "email"
		}
		add(rule{Kind: "channel", Channel: only, Phrases: []string{phrase}})
	}

	u.Unused = append(u.Unused, refused...)

	// --- how it sounds, and what it is about: the first words left over of each ---
	if m := tone.FindStringSubmatchIndex(brief); m != nil && free(taken, m[2], m[3]) {
		taken = append(taken, [2]int{m[2], m[3]})
		add(rule{Kind: "tone", Phrases: []string{from.cut(m[2], m[3])}})
	}
	if about != "" {
		add(rule{Kind: "topic", Phrases: []string{about}})
		taken = append(taken, named)
	}
	if u.cart {
		if phrase, _ := look(reminder, true); phrase != "" {
			add(rule{Kind: "topic", Phrases: []string{phrase}})
		}
	}
	sort.Slice(taken, func(i, j int) bool { return taken[i][0] < taken[j][0] })
	at, toned := 0, slices.ContainsFunc(u.Rules, func(r rule) bool { return r.Kind == "tone" })
	for _, span := range append(taken, [2]int{len(brief), len(brief)}) {
		if at < span[0] {
			// A run of words ends at a full stop too.
			for _, m := range run.FindAllStringIndex(brief[at:span[0]], -1) {
				words, start := brief[at+m[0]:at+m[1]], at+m[0]
				if style.MatchString(strings.ToLower(words)) {
					if !toned {
						toned = true
						add(rule{Kind: "tone", Phrases: []string{from.cut(start, start+len(words))}})
					}
					continue
				}
				// Only a day or a topic of the texts is a topic. What else the
				// marketer wants told is said to be unused; the rest is left for
				// the app to find.
				before := len(toWhom.FindString(words))
				if words = words[before:]; told.MatchString(words) && !notTold.MatchString(words) {
					u.Unused = append(u.Unused, unused{Phrase: from.cut(start+before, start+before+len(words)), Why: "Hazır kalıplarım bunu anlatamıyor."})
				}
			}
		}
		at = max(at, span[1])
	}
	return u
}

// whoAre asks what the marketer means by people they named.
func whoAre(phrase string) string { return "“" + phrase + "” derken kimi kastediyorsun?" }

// caught is what the groups of a match caught, "" for a group that did not.
func caught(text source, match []int) []string {
	var groups []string
	for i := 2; i < len(match); i += 2 {
		if match[i] < 0 {
			groups = append(groups, "")
		} else {
			groups = append(groups, text.cut(match[i], match[i+1]))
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
