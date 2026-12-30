// Package campaign is the life of one campaign: the plan made from the
// brief, the audience, the approval and the view the screen gets.
package campaign

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"campaign/internal/db"
	"campaign/internal/llm"
)

// Plan is what the system proposes for a brief. Only a plan that passed
// Build is stored.
type Plan struct {
	// The brief cut into pieces, in order. Joined, the texts are the brief.
	Parts []Part `json:"parts"`
	Rules []Rule `json:"rules"`
	// What must be answered before the texts can be asked for.
	Questions []Question `json:"questions"`
	// Words of the brief that no rule uses, and why.
	Unused []Unused `json:"unused"`
}

// Part is a piece of the brief and what it is tied to.
type Part struct {
	Text string `json:"text"`
	// Numbers of the rules that came from this piece, counted from 1. One
	// piece can belong to two rules. Empty for words nothing came from.
	Rules []int `json:"rules"`
	// Number of the question asked about this piece, counted from 1; 0 for none.
	Question int `json:"question"`
	// Number of the "unused" note about this piece, counted from 1; 0 for none.
	Unused int `json:"unused"`
}

// Question is asked of the marketer, with ready answers to tap.
type Question struct {
	// "who", "discount" or "missing": the three cases something is asked in.
	Kind    string   `json:"kind"`
	Phrase  string   `json:"phrase"`
	Text    string   `json:"text"`
	Answers []string `json:"answers"`
}

// UnmarshalJSON also reads a question of a plan stored before questions had
// answers: it was only its text.
func (q *Question) UnmarshalJSON(data []byte) error {
	if json.Unmarshal(data, &q.Text) == nil {
		q.Kind, q.Answers = "missing", []string{}
		return nil
	}
	type plain Question
	return json.Unmarshal(data, (*plain)(q))
}

type Unused struct {
	Phrase string `json:"phrase"`
	Why    string `json:"why"`
	// Code found these words itself: no rule, no question and no note of the
	// model covers them. They may narrow the audience, so the texts are not
	// written until the marketer has said "go on without them".
	Unconfirmed bool `json:"unconfirmed"`
}

// Answer is one thing the marketer said after the brief. Answering a
// question, choosing another alternative than the proposed one and accepting
// a proposal are all answers: the list changes and the plan is made again.
type Answer struct {
	// "question", "choice" (an alternative to an assumption) or "accept".
	Kind string `json:"kind"`
	// For a question: which one, so that it is not asked again.
	About string `json:"about"`
	// The question, or the assumption, in the words the marketer saw.
	Question string `json:"question"`
	// The ready answers that stood beside it.
	Options []string `json:"options"`
	Answer  string   `json:"answer"`
}

// Rule is one line of the plan. The kinds are a closed list; the backend
// builds the query from them, and no text of the model is ever run as SQL.
type Rule struct {
	Kind string `json:"kind"`

	Event    string  `json:"event,omitempty"`
	Negated  bool    `json:"negated,omitempty"`
	Period   *Period `json:"period,omitempty"`
	MinCount int     `json:"min_count,omitempty"`
	MaxCount int     `json:"max_count,omitempty"`
	// An event counts only in these categories (none is any), and only when
	// bought at a discount ("discounted_only") or not ("full_price_only").
	Categories []string `json:"categories,omitempty"`
	Price      string   `json:"price,omitempty"`
	// Spend: the total in the period, in TL; 0 is no limit.
	MinTotal int `json:"min_total,omitempty"`
	MaxTotal int `json:"max_total,omitempty"`
	// Top: the first People, or the first TopPercent per cent, by "orders"
	// or "spend" in the period, among those who fit every other rule.
	By         string `json:"by,omitempty"`
	People     int    `json:"people,omitempty"`
	TopPercent int    `json:"top_percent,omitempty"`

	Cities   []string `json:"cities,omitempty"`
	Excluded bool     `json:"excluded,omitempty"`
	Gender   string   `json:"gender,omitempty"`
	MinAge   int      `json:"min_age,omitempty"`
	MaxAge   int      `json:"max_age,omitempty"`
	When     string   `json:"when,omitempty"`

	// An offer: what is promised, in the model's words, and its discount.
	Text    string `json:"text,omitempty"`
	Percent int    `json:"percent,omitempty"`
	// The one channel the message goes on: "sms" or "email".
	Channel string `json:"channel,omitempty"`

	// What the model chose because the brief did not say, and what may be
	// chosen instead.
	Assumed      string   `json:"assumed,omitempty"`
	Alternatives []string `json:"alternatives,omitempty"`
	// The answer of the marketer this rule came from, when no word of the
	// brief says it.
	Answer string `json:"answer,omitempty"`
	// "Everyone" or a promise that neither the brief nor an answer says: the
	// model's own idea. The texts are not written until it is accepted.
	Unconfirmed bool `json:"unconfirmed,omitempty"`
}

// Period is a stretch of days counted back from today.
type Period = llm.Period

// UnmarshalJSON also reads a rule stored before periods and lists of cities:
// "the last N days" and one city.
func (r *Rule) UnmarshalJSON(data []byte) error {
	type plain Rule
	old := struct {
		*plain
		Days int    `json:"days"`
		City string `json:"city"`
	}{plain: (*plain)(r)}
	if err := json.Unmarshal(data, &old); err != nil {
		return err
	}
	if old.Days > 0 {
		r.Period = &Period{FromDaysAgo: old.Days}
	}
	if old.City != "" {
		r.Cities = []string{old.City}
	}
	return nil
}

const (
	KindEveryone = "everyone"
	KindEvent    = "event" // did, or did not do, something in a period
	KindCity     = "city"
	KindGender   = "gender"
	KindAge      = "age"
	KindBirthday = "birthday"
	KindSpend    = "spend"  // spent a total in a period
	KindTop      = "top"    // the first N, by orders or by what they spent
	KindJoined   = "joined" // became a member in a period
	KindOffer    = "offer"  // what the message promises
	// The brief forbids a discount in the message. It is not a promise.
	KindNoOffer = "no_offer"
	// The message goes on one channel only ("sadece SMS").
	KindChannel = "channel"
	KindTopic   = "topic" // what the message is about
	KindTone    = "tone"  // how it should sound
)

// Audience says whether the rule decides who gets the message. The other
// rules shape the message.
func (r Rule) Audience() bool {
	switch r.Kind {
	case KindEveryone, KindEvent, KindCity, KindGender, KindAge, KindBirthday, KindSpend, KindTop, KindJoined:
		return true
	}
	return false
}

// About names what the rule looks at in a customer's record; "" for a rule
// that shapes the text.
func (r Rule) About() string {
	switch {
	case r.Kind == KindEvent && r.Event == db.CartAdd:
		return "cart"
	case r.Kind == KindEvent:
		return "order"
	case r.Kind == KindTop:
		return "top_" + r.By
	case r.Audience():
		return r.Kind
	}
	return ""
}

// Span is the period of an event rule in words, as a sentence begins with
// it: "Son 30 günde". "" for a rule with no period.
func (r Rule) Span() string {
	p := r.Period
	switch {
	case p == nil:
		return ""
	case p.AllTime:
		return "Bugüne kadar"
	case p.ToDaysAgo == 0 && p.FromDaysAgo == 0:
		return "Bugün"
	case p.ToDaysAgo == 0 && p.FromDaysAgo%365 == 0:
		return fmt.Sprintf("Son %d yılda", p.FromDaysAgo/365)
	case p.ToDaysAgo == 0:
		return fmt.Sprintf("Son %d günde", p.FromDaysAgo)
	case p.ToDaysAgo == 1 && p.FromDaysAgo == 1:
		return "Dün"
	case p.ToDaysAgo == p.FromDaysAgo:
		return fmt.Sprintf("%d gün önce", p.FromDaysAgo)
	case p.ToDaysAgo == 1:
		return fmt.Sprintf("Son %d günde, bugün hariç,", p.FromDaysAgo)
	}
	return fmt.Sprintf("%d ile %d gün önce arasında", p.ToDaysAgo, p.FromDaysAgo)
}

// Counted is what a rule counts, as a sentence about one person begins with
// it: the period, and for an event also its categories and whether only
// orders at a discount, or at full price, count. "" for a rule that counts
// nothing.
func (r Rule) Counted() string {
	counted := r.Span()
	if len(r.Categories) > 0 {
		counted += " " + strings.Join(r.Categories, " ya da ") + " kategorisinden"
	}
	switch r.Price {
	case "discounted_only":
		counted += " indirimli olarak"
	case "full_price_only":
		counted += " indirimsiz olarak"
	}
	return counted
}

// least is how many times an event rule asks for at least.
func (r Rule) least() int { return max(1, r.MinCount) }

// Reading is the rule in the marketer's language. Code writes it from the
// rule itself, so the screen shows what will really be asked of the data and
// not the model's description of it.
func (r Rule) Reading() string {
	switch r.Kind {
	case KindEveryone:
		return "Bütün müşteriler"
	case KindEvent:
		span, least, most, cart := r.Span(), r.least(), r.MaxCount, r.Event == db.CartAdd
		// What is counted: every event, or only some categories and prices.
		order := map[string]string{"discounted_only": "indirimli sipariş", "full_price_only": "indirimsiz sipariş"}[r.Price]
		if order == "" {
			order = "sipariş"
		}
		if len(r.Categories) > 0 {
			span += " " + strings.Join(r.Categories, " ya da ") + " kategorisinden"
		}
		switch {
		case r.Negated && least == 1 && cart:
			return span + " sepetine hiç ürün eklemedi"
		case r.Negated && least == 1:
			return span + " hiç " + order + " vermedi"
		case r.Negated && cart:
			return fmt.Sprintf("%s sepetine %d kezden az ürün ekledi", span, least)
		case r.Negated:
			return fmt.Sprintf("%s %d %sten az verdi", span, least, order)
		}
		n := "en az bir"
		switch {
		case most == 0 && least > 1:
			n = fmt.Sprintf("en az %d", least)
		case most == least:
			n = fmt.Sprintf("tam %d", least)
		case most > 0:
			n = fmt.Sprintf("%d–%d", least, most)
		}
		switch {
		case cart && n == "en az bir":
			return span + " sepetine en az bir ürün ekledi"
		case cart:
			return fmt.Sprintf("%s sepetine %s kez ürün ekledi", span, n)
		}
		return fmt.Sprintf("%s %s %s verdi", span, n, order)
	case KindSpend:
		switch {
		case r.MinTotal > 0 && r.MaxTotal > 0:
			return fmt.Sprintf("%s %s–%s TL harcadı", r.Span(), Thousands(r.MinTotal), Thousands(r.MaxTotal))
		case r.MaxTotal > 0:
			return fmt.Sprintf("%s en çok %s TL harcadı", r.Span(), Thousands(r.MaxTotal))
		}
		return fmt.Sprintf("%s en az %s TL harcadı", r.Span(), Thousands(max(1, r.MinTotal)))
	case KindTop:
		by := "en çok sipariş veren"
		if r.By == "spend" {
			by = "en çok harcayan"
		}
		if r.People > 0 {
			return fmt.Sprintf("%s %s %s kişi", r.Span(), by, Thousands(r.People))
		}
		return fmt.Sprintf("%s %s %%%d", r.Span(), by, r.TopPercent)
	case KindJoined:
		return r.Span() + " üye oldu"
	case KindCity:
		not := ""
		if r.Excluded {
			not = " değil"
		}
		if len(r.Cities) == 0 {
			return "Müşterimiz olan bir şehir değil"
		}
		return "Şehri " + strings.Join(r.Cities, " ya da ") + not
	case KindGender:
		if r.Gender == "female" {
			return "Kadın"
		}
		return "Erkek"
	case KindAge:
		switch {
		case r.MinAge > 0 && r.MaxAge > 0:
			return fmt.Sprintf("%d–%d yaşında", r.MinAge, r.MaxAge)
		case r.MinAge > 0:
			return fmt.Sprintf("%d yaşında ya da daha büyük", r.MinAge)
		}
		return fmt.Sprintf("%d yaşında ya da daha küçük", r.MaxAge)
	case KindBirthday:
		return "Doğum günü " + map[string]string{"today": "bugün", "this_week": "bu hafta", "this_month": "bu ay"}[r.When]
	case KindOffer:
		return "Mesajda verilecek söz: " + r.Text
	case KindNoOffer:
		return "Mesajda indirim geçmeyecek"
	case KindChannel:
		if r.Channel == db.SMS {
			return "Yalnız SMS gönderilecek, e-posta hazırlanmayacak"
		}
		return "Yalnız e-posta gönderilecek, SMS hazırlanmayacak"
	case KindTopic:
		return "Mesajın konusu. Başka indirim, süre ya da söz eklenmez."
	default:
		return "Mesajın tonu ve uzunluğu"
	}
}

// Build checks what the model returned against the brief and the answers and
// turns it into a Plan. Every phrase must be in the brief or in an answer
// word for word; where it is in the brief, the backend finds itself. Two
// phrases may share words. An error means the answer cannot be trusted at
// all. What the instruction only asks of the model is enforced here:
//
//   - an assumption is kept only on a rule that says who or what is promised;
//   - at most three alternatives, at most two questions, and no question
//     that an answer has already settled;
//   - "everyone" and a promise must be said by the brief or by an answer:
//     otherwise the rule is marked unconfirmed, and StartWriting refuses;
//   - a city that is not in the data is not counted, and that is said.
//
// cities are the cities that exist in the data.
func Build(brief string, raw llm.Plan, answers []Answer, cities map[string]bool) (Plan, error) {
	plan := Plan{Rules: []Rule{}, Questions: []Question{}, Unused: []Unused{}}
	type span struct {
		start, end int
		rules      []int
		question   int
		unused     int
	}
	spans := map[string]*span{}
	// find places a phrase in the brief. It returns nil for a phrase that is
	// in an answer and not in the brief, and an error for one that is in neither.
	find := func(phrase string) (*span, error) {
		if s, ok := spans[phrase]; ok {
			return s, nil
		}
		// The same letters may also stand inside a phrase that is already
		// placed ("ve" inside "alışveriş"), so a free place is taken when
		// there is one. When there is none the phrase shares words with
		// another ("özel bir indirim" and "indirim bir şey"): it is in the
		// brief all the same, and it is placed where it first stands.
		var first *span
		for from := 0; phrase != ""; {
			at := strings.Index(brief[from:], phrase)
			if at < 0 {
				break
			}
			found := &span{start: from + at, end: from + at + len(phrase)}
			if first == nil {
				first = found
			}
			free := true
			for _, other := range spans {
				free = free && (found.end <= other.start || other.end <= found.start)
			}
			if free {
				first = found
				break
			}
			from = found.start + 1
		}
		if first == nil {
			for _, answer := range answers {
				if phrase != "" && strings.Contains(answer.Answer, phrase) {
					return nil, nil
				}
			}
			return nil, fmt.Errorf("the phrase %q is neither in the brief nor in an answer", phrase)
		}
		spans[phrase] = first
		return first, nil
	}
	// What the marketer said after the brief, as evidence for the gate. A
	// bare number is a percentage only as the answer to "how much".
	answered := ""
	saidPercent := func(n int) bool {
		for _, answer := range answers {
			if saysPercent(answer.Answer, n, answer.About == "discount") {
				return true
			}
		}
		return false
	}
	for _, answer := range answers {
		answered += answer.Answer + "\n"
	}

	var top *Rule
	var topSpans []*span
	oneChannel := ""
	for _, r := range raw.Rules {
		rule := Rule{Kind: r.Kind}
		switch r.Kind {
		case KindEveryone:
		case KindEvent:
			if r.Event != db.CartAdd && r.Event != db.Purchase {
				return Plan{}, fmt.Errorf("unknown event %q", r.Event)
			}
			p, err := periodOf(r.Period)
			if err != nil || r.MinCount < 0 || r.MaxCount < 0 || (r.MaxCount > 0 && r.MaxCount < r.MinCount) {
				return Plan{}, fmt.Errorf("an event rule out of range: %+v", r)
			}
			rule.Event, rule.Negated, rule.Period, rule.MinCount, rule.MaxCount = r.Event, r.Negated, &p, r.MinCount, r.MaxCount
			for _, category := range r.Categories {
				if !slices.Contains(llm.Categories, category) {
					return Plan{}, fmt.Errorf("unknown category %q", category)
				}
				rule.Categories = append(rule.Categories, category)
			}
			switch r.Price {
			case "discounted_only", "full_price_only":
				rule.Price = r.Price
			case "", "any":
			default:
				return Plan{}, fmt.Errorf("unknown price %q", r.Price)
			}
		case KindSpend, KindTop, KindJoined:
			p, err := periodOf(r.Period)
			if err != nil {
				return Plan{}, err
			}
			rule.Period = &p
			switch {
			case r.Kind == KindSpend:
				if r.MinTotal < 0 || r.MaxTotal < 0 || (r.MaxTotal > 0 && r.MaxTotal < r.MinTotal) {
					return Plan{}, fmt.Errorf("a spend rule out of range: %d to %d", r.MinTotal, r.MaxTotal)
				}
				rule.MinTotal, rule.MaxTotal = r.MinTotal, r.MaxTotal
			case r.Kind == KindTop:
				if (r.By != "orders" && r.By != "spend") || r.People < 0 || r.Percent < 0 || r.Percent > 100 || (r.People == 0) == (r.Percent == 0) {
					return Plan{}, fmt.Errorf("a top rule out of range: %+v", r)
				}
				rule.By, rule.People, rule.TopPercent = r.By, r.People, r.Percent
			}
		case KindCity:
			var missing []string
			for _, city := range r.Cities {
				if cities[city] {
					rule.Cities = append(rule.Cities, city)
				} else if city != "" {
					missing = append(missing, city)
				}
			}
			rule.Excluded = r.Excluded
			if len(missing) > 0 {
				phrase := ""
				if len(r.Phrases) > 0 {
					phrase = r.Phrases[0]
				}
				plan.Unused = append(plan.Unused, Unused{Phrase: phrase,
					Why: "Kayıtlarda " + strings.Join(missing, ", ") + " şehrinde müşteri yok; sayılmadı."})
			}
		case KindGender:
			if r.Gender != "female" && r.Gender != "male" {
				return Plan{}, fmt.Errorf("unknown gender %q", r.Gender)
			}
			rule.Gender = r.Gender
		case KindAge:
			if r.Min < 0 || r.Max < 0 || r.Min+r.Max == 0 || r.Min > 120 || r.Max > 120 || (r.Max > 0 && r.Max < r.Min) {
				return Plan{}, fmt.Errorf("an age rule out of range: %d to %d", r.Min, r.Max)
			}
			rule.MinAge, rule.MaxAge = r.Min, r.Max
		case KindBirthday:
			if r.When != "today" && r.When != "this_week" && r.When != "this_month" {
				return Plan{}, fmt.Errorf("unknown birthday %q", r.When)
			}
			rule.When = r.When
		case KindNoOffer:
		case KindOffer:
			// "No discount" is a ban, whatever kind the model gave it.
			if r.Percent == 0 && bansDiscount(r.Text) {
				rule.Kind = KindNoOffer
				break
			}
			rule.Text, rule.Percent = strings.TrimSpace(r.Text), r.Percent
			if rule.Text == "" || r.Percent < 0 || r.Percent > 100 {
				return Plan{}, fmt.Errorf("an offer out of range: %q, %d", r.Text, r.Percent)
			}
			// The gate below looks at the percentage, and the screen, the
			// writer of the texts and the check get the text, so the two must
			// say the same thing, and the text must be the marketer's own.
			// The model's text is kept when it names that percentage and
			// every word of it is in the words the rule cites or in an answer
			// ("%40'a varan indirim" is less than "%40 indirim"); otherwise
			// code writes it. A condition that is lost so is found below.
			if rule.Percent > 0 {
				theirs := words(strings.Join(r.Phrases, " ") + " " + answered)
				kept := saysPercent(rule.Text, rule.Percent, false)
				for _, word := range words(rule.Text) {
					kept = kept && (strings.HasPrefix(word, "indirim") || saidBy(theirs, []string{word}))
				}
				if !kept {
					rule.Text = fmt.Sprintf("%%%d indirim", rule.Percent)
				}
			}
		case KindChannel:
			// One channel, and only when the marketer's own words chose it.
			if r.Channel != db.SMS && r.Channel != db.Email {
				return Plan{}, fmt.Errorf("unknown channel %q", r.Channel)
			}
			// The words it cites must name the channel: "kısa olsun" is no
			// choice of SMS.
			names := map[string][]string{db.SMS: {"sms", "kısa mesaj"}, db.Email: {"posta", "mail"}}[r.Channel]
			cited := lower(strings.Join(r.Phrases, " "))
			if oneChannel != "" || !slices.ContainsFunc(names, func(name string) bool { return strings.Contains(cited, name) }) {
				continue
			}
			rule.Channel, oneChannel = r.Channel, r.Channel
		case KindTopic, KindTone:
		default:
			return Plan{}, fmt.Errorf("unknown rule kind %q", r.Kind)
		}
		if err := saysTheOpposite(rule, r.Phrases); err != nil {
			return Plan{}, err
		}

		var placed []*span
		said := ""
		for _, phrase := range r.Phrases {
			s, err := find(phrase)
			if err != nil {
				return Plan{}, err
			}
			said += phrase + "\n"
			if s != nil {
				placed = append(placed, s)
			} else if rule.Answer == "" {
				rule.Answer = phrase
			}
		}
		// "Ankara dışındaki herkese": a city rule whose words, or the word
		// after them in the brief, say "except" leaves those cities out.
		if rule.Kind == KindCity && !rule.Excluded {
			outside := leftOut.MatchString(plain(said))
			for _, s := range placed {
				outside = outside || leftOutNext.MatchString(plain(brief[s.end:]))
			}
			if outside {
				return Plan{}, Mismatch{
					Why:      "İstek “" + strings.TrimSpace(strings.ReplaceAll(said, "\n", " ")) + "” için “hariç” diyor, ama kural o şehirleri seçiyordu: tersi.",
					ForModel: fmt.Sprintf("The brief leaves the cities of %q out (hariç, dışında), and the rule selects them. Set excluded to true.", strings.TrimSpace(said)),
				}
			}
		}
		shapes := r.Kind == KindTopic || r.Kind == KindTone
		if shapes && len(placed) == 0 {
			continue // marks no word of the brief, and decides nothing
		}
		if len(placed) > 0 {
			rule.Answer = ""
		}
		if !shapes {
			rule.Assumed = strings.TrimSpace(r.Assumed)
			if rule.Assumed == "" && len(r.Phrases) == 0 {
				rule.Assumed = "İstekte yazmıyordu, bunu ben ekledim."
			}
			for _, alternative := range r.Alternatives {
				if alternative = strings.TrimSpace(alternative); alternative != "" && rule.Assumed != "" && len(rule.Alternatives) < 3 {
					rule.Alternatives = append(rule.Alternatives, alternative)
				}
			}
		}
		// The gate: what goes to everyone, and what is promised, must be the
		// marketer's own word, in the rule's phrases or in an answer.
		switch rule.Kind {
		case KindEveryone:
			rule.Unconfirmed = !saysEveryone(said) && !saysEveryone(answered)
		case KindOffer:
			if rule.Percent > 0 {
				rule.Unconfirmed = !saysPercent(said, rule.Percent, false) && !saidPercent(rule.Percent)
			} else if !strings.Contains(answered, rule.Text+"\n") {
				// A promise without a percentage is the marketer's when words of
				// theirs name it: a phrase of the rule stands in the promise, or
				// the promise in the phrase ("ücretsiz kargo" in "Tüm
				// siparişlerde ücretsiz kargo"), and it names no number that
				// their words do not name. That the model pointed at some words
				// of the brief ("güzel bir sürpriz") does not make a promise theirs.
				theirs := words(said + answered)
				rule.Unconfirmed = !named(r.Phrases, rule.Text)
				added := false
				for _, word := range words(rule.Text) {
					if _, err := strconv.Atoi(word); err == nil && !slices.Contains(theirs, word) {
						rule.Unconfirmed = true
					}
					added = added || !slices.Contains(theirs, word)
				}
				// A second promise beside theirs ("ücretsiz kargo ve hediye
				// çeki") is not theirs.
				for _, more := range promised.FindAllString(lower(rule.Text), -1) {
					if !saidBy(theirs, words(more)) {
						rule.Unconfirmed = true
					}
				}
				// What the model put beside their words ("on every order") is
				// shown as an assumption, also when the model gave none.
				if !rule.Unconfirmed && added && rule.Assumed == "" {
					rule.Assumed = "İstekte “" + strings.TrimSpace(strings.Join(r.Phrases, " … ")) + "” yazıyordu, bunu ben böyle yazdım."
				}
			}
		}
		// One rule may rank people, and it is asked last: the first hundred
		// are the first hundred of those who fit everything else.
		if r.Kind == KindTop {
			if top != nil {
				plan.Unused = append(plan.Unused, Unused{Phrase: strings.Join(r.Phrases[:min(1, len(r.Phrases))], ""), Why: "Yalnız bir “en çok” sıralaması kullanılabilir; ilki alındı."})
				continue
			}
			top, topSpans = &rule, placed
			continue
		}
		plan.Rules = append(plan.Rules, rule)
		for _, s := range placed {
			s.rules = append(s.rules, len(plan.Rules))
		}
	}
	if top != nil {
		plan.Rules = append(plan.Rules, *top)
		for _, s := range topSpans {
			s.rules = append(s.rules, len(plan.Rules))
		}
	}

	settled := map[string]bool{}
	for _, answer := range answers {
		if answer.Kind == "question" {
			settled[answer.About] = true
		}
	}
	ask := func(q Question) {
		if q.Text == "" || settled[q.about()] || len(plan.Questions) == 2 {
			return
		}
		plan.Questions = append(plan.Questions, q)
		if s, err := find(q.Phrase); err == nil && s != nil {
			s.question = len(plan.Questions)
		}
	}
	for _, q := range raw.Questions {
		if q.Kind != "who" && q.Kind != "discount" && q.Kind != "missing" {
			return Plan{}, fmt.Errorf("unknown question kind %q", q.Kind)
		}
		question := Question{Kind: q.Kind, Phrase: q.Phrase, Text: strings.TrimSpace(q.Question), Answers: []string{}}
		for _, answer := range q.Answers {
			if answer = strings.TrimSpace(answer); answer != "" && len(question.Answers) < 3 {
				question.Answers = append(question.Answers, answer)
			}
		}
		ask(question)
	}
	// Without a rule that says who, the message would go to everyone.
	hasAudience := false
	for _, r := range plan.Rules {
		hasAudience = hasAudience || r.Audience()
	}
	if !hasAudience && len(plan.Questions) == 0 {
		delete(settled, "who")
		ask(WhoQuestion)
	}

	for _, u := range raw.Unused {
		if why := strings.TrimSpace(u.Why); why != "" && len(plan.Unused) < 6 {
			// A reason speaks of the plan. What the message will say is not
			// known before it is written, so nothing is promised about it.
			if aboutText.MatchString(lower(why)) {
				why = "Bu söz kimin seçileceğini değiştirmedi."
			}
			plan.Unused = append(plan.Unused, Unused{Phrase: u.Phrase, Why: why})
		}
	}
	for i, u := range plan.Unused {
		if s, err := find(u.Phrase); err == nil && s != nil {
			s.unused = i + 1
		} else {
			plan.Unused[i].Phrase = "" // not words of the brief: only the reason is shown
		}
	}

	// What a wrong answer could leave out without anyone noticing: a city of
	// the brief, or one of two conditions. A plan that claims the words for
	// another rule is refused; words that no phrase covers are found below
	// (leftover).
	// Without an audience rule the plan claims nobody: who is asked instead.
	mentioned := words(brief)
	if !hasAudience {
		mentioned = nil
	}
	for city := range cities {
		used, name := false, words(city)
		for _, r := range raw.Rules {
			used = used || (r.Kind == KindCity && slices.Contains(r.Cities, city))
			if !(Rule{Kind: r.Kind}).Audience() {
				used = used || holds(words(strings.Join(r.Phrases, " ")), name)
			}
		}
		for _, u := range raw.Unused {
			used = used || holds(words(u.Phrase), name)
		}
		for _, q := range raw.Questions {
			used = used || holds(words(q.Phrase), name)
		}
		if holds(mentioned, name) && !used {
			return Plan{}, Mismatch{
				Why:      "İstekte " + city + " geçiyor, ama hiçbir kural onu kullanmıyor.",
				ForModel: fmt.Sprintf("The brief names the city %q and no rule uses it. Add a city rule for it, or list its words under unused with the reason.", city),
			}
		}
	}
	for _, needs := range []struct {
		words *regexp.Regexp
		has   func(Rule) bool
		what  string
	}{
		{bought, func(r Rule) bool {
			return (r.Kind == KindEvent && r.Event == db.Purchase) || r.Kind == KindSpend || r.Kind == KindTop
		}, "a purchase"},
		{carted, func(r Rule) bool { return r.Kind == KindEvent && r.Event == db.CartAdd }, "the cart"},
	} {
		if !hasAudience || slices.ContainsFunc(plan.Rules, needs.has) {
			continue
		}
		for _, at := range needs.words.FindAllStringIndex(brief, -1) {
			claimed, onPurpose := false, false
			for _, s := range spans {
				if s.end <= at[0] || at[1] <= s.start {
					continue
				}
				claimed = true
				onPurpose = onPurpose || s.question > 0 || s.unused > 0
				for _, n := range s.rules {
					onPurpose = onPurpose || !plan.Rules[n-1].Audience()
				}
			}
			if said := brief[at[0]:at[1]]; claimed && !onPurpose {
				return Plan{}, Mismatch{
					Why:      "İstekte “" + said + "” geçiyor, ama bunu sayan bir kural yok.",
					ForModel: fmt.Sprintf("The brief says %q and the plan has no rule about %s, although a rule claims those words. Add the rule that is missing.", said, needs.what),
				}
			}
			break
		}
	}

	// claimed is the rules whose phrases cover a part of the brief, and
	// whether a question or a note about unused words covers it.
	claimed := func(from, to int) (rules []Rule, any bool) {
		for _, s := range spans {
			if s.end <= from || to <= s.start {
				continue
			}
			any = true
			if s.question > 0 || s.unused > 0 {
				// The plan asks about these words or says it does not use
				// them: they are no part of a rule to hold it to.
				return nil, true
			}
			for _, n := range s.rules {
				rules = append(rules, plan.Rules[n-1])
			}
		}
		return rules, any
	}
	// A condition that stands beside the promise in the brief ("%40'a
	// varan", "500 TL üzeri", "10-12 arası") is a part of the promise. A plan
	// whose promise lost it would let "%40 indirim" pass as what was asked.
	for _, at := range besideOffer.FindAllStringIndex(brief, -1) {
		rules, cited := claimed(at[0], at[1])
		if slices.ContainsFunc(rules, Rule.Audience) || (cited && len(rules) == 0) {
			continue // the words choose people ("500 TL üzeri harcayanlara"), or are asked about
		}
		said := brief[at[0]:at[1]]
		for _, r := range plan.Rules {
			if r.Kind != KindOffer {
				continue
			}
			for _, word := range words(said) {
				if utf8.RuneCountInString(word) > 1 && !saidBy(words(r.Text), []string{word}) {
					return Plan{}, Mismatch{
						Why:      "İstekte sözün yanında “" + said + "” yazıyor, ama plandaki söz (“" + r.Text + "”) bu koşulu taşımıyordu.",
						ForModel: fmt.Sprintf("The brief puts the condition %q beside the promise, and the offer's text (%q) lost it. Write the offer's text in the brief's own words with that condition, and copy those words into the offer's phrases.", said, r.Text),
					}
				}
			}
		}
	}
	// A period the brief names ("30 gündür") is the period of the rule that
	// cites it: "who has not ordered for 30 days" is not "who never ordered".
	for _, at := range lasting.FindAllStringSubmatchIndex(brief, -1) {
		if next, _ := utf8.DecodeRuneInString(brief[at[1]:]); unicode.IsLetter(next) {
			continue // "2 ayakkabı" is no two months
		}
		n, _ := strconv.Atoi(brief[at[2]:at[3]])
		unit, said := plain(brief[at[4]:at[5]]), brief[at[0]:at[1]]
		rules, cited := claimed(at[0], at[1])
		// Words that no rule cites are still the period of a rule that
		// counts those days.
		if !cited {
			rules = plan.Rules
		}
		counted, fits, by := false, false, 0
		for i, r := range rules {
			if r.Period == nil || !r.Audience() {
				continue
			}
			counted = true
			for _, days := range []int{r.Period.FromDaysAgo, r.Period.ToDaysAgo} {
				low, high := n, n
				switch unit {
				case "hafta":
					low, high = 7*n, 7*n
				case "ay":
					low, high = 28*n, 31*n
				case "yil":
					low, high = 365*n, 366*n
				}
				if !r.Period.AllTime && days >= low-1 && days <= high+1 {
					fits, by = true, i+1
				}
			}
		}
		// "3 gün sürecek" is how long the campaign lasts; "son 30 günde" and
		// "30 gündür" say who.
		choosing := at[6] >= 0 && strings.HasSuffix(brief[at[6]:at[7]], "r") || strings.HasSuffix(lower(brief[:at[0]]), "son ")
		switch {
		case cited && counted && !fits:
			return Plan{}, Mismatch{
				Why:      "İstekte “" + said + "” yazıyor, ama o sözü kullanan kural başka bir dönemi sayıyordu.",
				ForModel: fmt.Sprintf("The brief says %q, and the rule that cites those words counts another period. Give that rule the period the words name, in days ago, and all_time false.", said),
			}
		case !cited && fits && choosing:
			// The rule counts these days and did not cite them.
			if s, err := find(said); err == nil && s != nil {
				s.rules = append(s.rules, by)
			}
		}
	}

	// The brief is cut wherever a phrase begins or ends. A piece belongs to
	// every rule whose phrase covers it, so words that two phrases share are
	// a piece of their own with both numbers.
	pieces := func() (parts []Part) {
		cuts := []int{0, len(brief)}
		for _, s := range spans {
			cuts = append(cuts, s.start, s.end)
		}
		sort.Ints(cuts)
		for i := 1; i < len(cuts); i++ {
			from, to := cuts[i-1], cuts[i]
			if from == to {
				continue
			}
			part := Part{Text: brief[from:to], Rules: []int{}}
			for _, s := range spans {
				if s.start > from || to > s.end {
					continue
				}
				part.Rules = append(part.Rules, s.rules...)
				// Of two questions about the same words the earlier one is shown.
				if s.question > 0 && (part.Question == 0 || s.question < part.Question) {
					part.Question = s.question
				}
				if s.unused > 0 && (part.Unused == 0 || s.unused < part.Unused) {
					part.Unused = s.unused
				}
			}
			sort.Ints(part.Rules)
			part.Rules = slices.Compact(part.Rules)
			parts = append(parts, part)
		}
		return parts
	}
	plan.Parts = pieces()
	// Words with a meaning that nothing in the plan accounts for wait for the
	// marketer's word: they may change who gets the message, on which channel
	// or with what promise.
	for _, at := range leftover(plan.Parts, plan.Rules) {
		note := Unused{Phrase: brief[at[0]:at[1]], Why: "Bu söz için bir kural kurmadım; kime, hangi kanaldan ya da hangi sözle gideceğini değiştiriyor olabilir.", Unconfirmed: true}
		if goOnWithout(note.Phrase, answers) {
			note.Why, note.Unconfirmed = "Bu söz için bir kural yok; cevabınla devam ediliyor.", false
		}
		plan.Unused = append(plan.Unused, note)
		// The key is no phrase: the same words may stand twice in the brief.
		spans[fmt.Sprintf("\x00%d", at[0])] = &span{start: at[0], end: at[1], unused: len(plan.Unused)}
	}
	plan.Parts = pieces()
	return plan, nil
}

// goOnWithout says whether the marketer has settled these words: they said to
// go on without them, or answered the question that was asked about them. A
// plan made again may cut the brief elsewhere, so the words are compared and
// not the phrase.
func goOnWithout(phrase string, answers []Answer) bool {
	return slices.ContainsFunc(answers, func(a Answer) bool {
		settled, asked := strings.CutPrefix(a.About, "missing:")
		if a.Kind == "accept" && a.About == AboutUnused {
			settled, asked = a.Question, true
		}
		return asked && saidBy(words(settled), words(phrase))
	})
}

// Only is the one channel the plan sends on; "" when it sends on both.
func (p Plan) Only() string {
	for _, r := range p.Rules {
		if r.Kind == KindChannel {
			return r.Channel
		}
	}
	return ""
}

// Open says whether the audience is still open: a question waits that is
// about who gets the message. How large a discount is, is about the message
// only, and the people can be shown while it is asked.
func (p Plan) Open() bool {
	for _, q := range p.Questions {
		if q.Kind != "discount" {
			return true
		}
	}
	return false
}

// periodOf checks a period of the model: "ever" has no days, and the earlier
// day comes first whichever way round it was given.
func periodOf(p Period) (Period, error) {
	if p.AllTime {
		return Period{AllTime: true}, nil
	}
	if p.FromDaysAgo < p.ToDaysAgo {
		p.FromDaysAgo, p.ToDaysAgo = p.ToDaysAgo, p.FromDaysAgo
	}
	if p.ToDaysAgo < 0 || p.FromDaysAgo > 3650 {
		return Period{}, fmt.Errorf("a period out of range: %+v", p)
	}
	return p, nil
}

// Thousands writes a number the Turkish way: 12.500.
func Thousands(n int) string {
	digits := strconv.Itoa(n)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "." + digits[i:]
	}
	return digits
}

// WhoQuestion is asked by code when a plan says nothing about who.
var WhoQuestion = Question{Kind: "who", Text: "Bu mesaj kime gitsin? İstekte yazmıyor.",
	Answers: []string{"Herkese", "Son 90 günde alışveriş yapanlara", "Sepetinde ürün bekleyenlere"}}

// about names a question for the list of what has been answered: its kind,
// and for something the store does not know also the words it is about.
func (q Question) about() string {
	if q.Kind == "missing" {
		return q.Kind + ":" + q.Phrase
	}
	return q.Kind
}

// words cuts a text into lower-case words. İ and I are lowered as Turkish
// lowers them.
func words(text string) []string {
	text = strings.ToLower(strings.NewReplacer("İ", "i", "I", "ı").Replace(text))
	return strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// saysEveryone says whether the words name all customers: "herkese", "tüm
// müşterilere", "bütün üyeler", "hepsine". "Tüm ürünlerde" does not.
func saysEveryone(text string) bool {
	all := words(plain(text))
	for i, word := range all {
		switch {
		case strings.HasPrefix(word, "herkes"), strings.HasPrefix(word, "hepsi"):
			return true
		case (word == "tum" || word == "butun") && i+1 < len(all):
			for _, whom := range []string{"musteri", "uye", "kullanici", "liste"} {
				if strings.HasPrefix(all[i+1], whom) {
					return true
				}
			}
		}
	}
	return false
}

var (
	ones = map[string]int{"bir": 1, "iki": 2, "üç": 3, "dört": 4, "beş": 5, "altı": 6, "yedi": 7, "sekiz": 8, "dokuz": 9}
	tens = map[string]int{"on": 10, "yirmi": 20, "otuz": 30, "kırk": 40, "elli": 50, "altmış": 60, "yetmiş": 70, "seksen": 80, "doksan": 90}
	// The same, to look up a word that went through plain.
	plainOnes, plainTens = plainKeys(ones), plainKeys(tens)
)

func plainKeys(numbers map[string]int) map[string]int {
	keys := map[string]int{}
	for word, n := range numbers {
		keys[plain(word)] = n
	}
	return keys
}

// Mismatch is a plan that does not say what the brief says. Why is the
// sentence the marketer reads; ForModel goes back to the model, once.
type Mismatch struct{ Why, ForModel string }

func (m Mismatch) Error() string { return m.ForModel }

var (
	// A condition beside a promise: up to a percentage, above or below an
	// amount, between two hours, on weekdays.
	besideOffer = regexp.MustCompile(`(?i)%\s?\d{1,3}\s?['’]?\p{L}{0,2} (varan|kadar)|\d+(\.\d{3})* ?(tl|lira\p{L}*|₺) (ve )?([üu]zeri|[üu]st[üu]|[üu]zerinde|[üu]st[üu]nde|alt[ıi]|alt[ıi]nda)\p{L}*|\d{1,2}\s?[-–]\s?\d{1,2}( saat\p{L}*)? aras\p{L}*|hafta i[çc]i\p{L}*`)
	// A number of days, weeks, months or years: "30 gündür", "son 3 ayda".
	lasting = regexp.MustCompile(`(?i)(\d{1,4}) ?(g[üu]n|hafta|ay|y[ıi]l)(d[ıiuü]r|d[ae]n?|l[ıiuü]k|[ıiuü])?`)
	// A reason that says what the message will or will not say.
	aboutText = regexp.MustCompile(`(mesaj|metin|metn)\p{L}*.*(yaz|geç|kullan|ekle|belirt)|(yaz|geç|kullan|ekle|belirt)\p{L}*.*(mesaj|metin|metn)`)
	// Words of a brief that speak of buying, and of the cart.
	bought = regexp.MustCompile(`(?i)al[ıi][şs]veri[şs]\p{L}*|sat[ıi]n\s+al\p{L}*|sipari[şs]\p{L}*`)
	carted = regexp.MustCompile(`(?i)sepet\p{L}*`)
	// "did not buy", "did not add to the cart": the verb, negated.
	notBought = folded(`(alışveriş|sipariş|satın|ürün|bir şey)\p{L}* (\p{L}+ )?(yap|al|ver|et)\p{L}*m[ae](y[ae]n|m[ıi]ş|d[ıi])\p{L}*|^(al|satın al)m[ae](y[ae]n|m[ıi]ş)\p{L}*`)
	// "Except": in the words of a city rule, or right after them in the brief.
	leftOut     = folded(`hariç|dışında|haricinde`)
	leftOutNext = folded(`^[^\p{L}]*(hariç|dışında|haricinde)`)
	notCarted   = folded(`sepet\p{L}* (\p{L}+ )?(ekle|at|koy)\p{L}*m[ae](y[ae]n|m[ıi]ş|d[ıi])\p{L}*`)
)

// saysTheOpposite refuses a rule that selects those who did something when
// its own words say "who did not": the buyers instead of the non-buyers.
func saysTheOpposite(rule Rule, phrases []string) error {
	if rule.Kind != KindEvent || rule.Negated || rule.MaxCount > 0 {
		return nil
	}
	not, what := notBought, "alışveriş yapmayanları"
	if rule.Event == db.CartAdd {
		not, what = notCarted, "sepete eklemeyenleri"
	}
	for _, phrase := range phrases {
		if said := not.FindString(strings.Join(words(plain(phrase)), " ")); said != "" {
			return Mismatch{
				Why:      "İstek “" + phrase + "” diyor, ama kural " + strings.TrimSuffix(what, "mayanları") + " seçiyordu: tersi.",
				ForModel: fmt.Sprintf("The phrase %q says who did NOT do it, and the rule selects those who did. Set negated to true.", phrase),
			}
		}
	}
	return nil
}

// holds says whether the words have the name in them, one word after the
// other. A word may carry one of the endings a place takes ("Ankaralı",
// "Ankarada"); "aydınlık" is not the city of Aydın.
func holds(all, name []string) bool {
	endings := []string{"lı", "li", "lu", "lü", "lılar", "liler", "lular", "lüler", "da", "de", "ta", "te", "daki", "deki", "taki", "teki",
		"dan", "den", "tan", "ten", "a", "e", "ya", "ye", "ı", "i", "u", "ü", "yı", "yi", "yu", "yü", "ın", "in", "un", "ün", "nın", "nin", "nun", "nün"}
	for at := 0; len(name) > 0 && at+len(name) <= len(all); at++ {
		fits := true
		for i, word := range name {
			rest, has := strings.CutPrefix(plain(all[at+i]), plain(word))
			fits = fits && has && (rest == "" || slices.Contains(endings, rest))
		}
		if fits {
			return true
		}
	}
	return false
}

// bansDiscount says whether the words forbid a discount in the message:
// "İndirim yok", "indirim yazma", "indirimsiz".
func bansDiscount(text string) bool {
	all := words(plain(text))
	for i, word := range all {
		if word == "indirimsiz" {
			return true
		}
		if strings.HasPrefix(word, "indirim") && i+1 < len(all) {
			// The whole word: "indirim yapma" forbids, "indirim yapmak
			// istiyoruz" asks for one.
			if slices.Contains([]string{"yok", "yazma", "yazmayin", "yazmayalim", "olmasin", "gecmesin", "verme", "vermeyin", "vermeyelim",
				"yapma", "yapmayin", "yapmayalim", "olmayacak", "istemiyorum", "istemiyoruz"}, all[i+1]) {
				return true
			}
		}
	}
	return false
}

// named says whether one of the phrases names the promise: its words stand
// in the text one after the other, or the text's in the phrase. A word may
// carry an ending ("kargoyla" is "kargo").
func named(phrases []string, text string) bool {
	same := func(a, b string) bool {
		return a == b || (len(a) >= 4 && strings.HasPrefix(b, a)) || (len(b) >= 4 && strings.HasPrefix(a, b))
	}
	within := func(short, long []string) bool {
		for at := 0; len(short) > 0 && at+len(short) <= len(long); at++ {
			fits := true
			for i, word := range short {
				fits = fits && same(word, long[at+i])
			}
			if fits {
				return true
			}
		}
		return false
	}
	promise := words(text)
	for _, phrase := range phrases {
		if theirs := words(phrase); within(theirs, promise) || within(promise, theirs) {
			return true
		}
	}
	return false
}

var percentSign = regexp.MustCompile(`%\s?(\d{1,3})`)

// saysPercent says whether the words name the percentage: with the sign
// ("%15"), or after "yüzde" in digits or in words ("yüzde on beş"). A number
// alone ("15") counts only when bare is set: "Son 30 gün" names no discount.
func saysPercent(text string, n int, bare bool) bool {
	for _, match := range percentSign.FindAllStringSubmatch(text, -1) {
		if match[1] == strconv.Itoa(n) {
			return true
		}
	}
	all := words(plain(text))
	for i, word := range all {
		if bare && word == strconv.Itoa(n) {
			return true
		}
		if word != "yuzde" || i+1 == len(all) {
			continue
		}
		said := plainOnes[all[i+1]]
		if ten, ok := plainTens[all[i+1]]; ok {
			said = ten
			if i+2 < len(all) {
				said += plainOnes[all[i+2]]
			}
		}
		if said == n || all[i+1] == strconv.Itoa(n) {
			return true
		}
	}
	return false
}
