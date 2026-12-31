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
	// These words may change who gets the message, the channel or the
	// promise: code found them itself (no rule, no question and no note of
	// the model covers them), or the model said it did not use them. The
	// texts are not written until the marketer has said "go on without them".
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
	// What each rule of the plan rests on.
	var topBasis basis
	var bases []basis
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
					// The number itself may be the model's proposal (the gate
					// below asks about it); the words around it may not.
					kept = kept && (strings.HasPrefix(word, "indirim") || word == strconv.Itoa(rule.Percent) || saidBy(theirs, []string{word}))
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

		var placed []*span
		var cites []cite
		var chosen []quantity // in the words of an answer that the rule cites
		said := ""
		for _, phrase := range r.Phrases {
			s, err := find(phrase)
			if err != nil {
				return Plan{}, err
			}
			said += phrase + "\n"
			if s != nil {
				placed = append(placed, s)
				cites = append(cites, cite{brief, s.start, s.end})
				continue
			}
			cites = append(cites, cite{phrase, 0, len(phrase)})
			chosen = append(chosen, quantitiesOf(phrase)...)
			if rule.Answer == "" {
				rule.Answer = phrase
			}
		}
		if err := saysTheOpposite(rule, cites, raw.Rules, brief+"\n"+answered); err != nil {
			return Plan{}, err
		}
		if err := saysMore(rule, said, answered, strings.TrimSpace(r.Assumed) != ""); err != nil {
			return Plan{}, err
		}
		rests := basis{said, chosen, strings.TrimSpace(r.Assumed) != ""}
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
			// "Ege'dekilere": which provinces those are is the model's word.
			if rule.Assumed == "" && slices.ContainsFunc(rule.Cities, func(city string) bool { return !namesCity(said+answered, city) }) {
				rule.Assumed = "“" + strings.Join(r.Phrases, " … ") + "” için bu şehirleri ben seçtim."
			}
			// "Whose cart waits" is read as "did not buy" by the model, not
			// by the marketer.
			if rule.Assumed == "" && !speaksOf(rule, cites) {
				rule.Assumed = "İstekte “" + strings.Join(r.Phrases, " … ") + "” yazıyordu, bu kuralı oradan ben çıkardım."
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
			if kind := groupIn(said, raw.Rules, cities); kind != "" {
				return Plan{}, Mismatch{
					Why:      "İstek “" + strings.TrimSpace(strings.ReplaceAll(said, "\n", " ")) + "” diyor, ama kural bütün müşterileri seçiyordu.",
					ForModel: fmt.Sprintf("The words %q name a group and not every customer. Use a rule of the kind %q for them instead of everyone.", strings.TrimSpace(said), kind),
				}
			}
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
			top, topSpans, topBasis = &rule, placed, rests
			continue
		}
		plan.Rules, bases = append(plan.Rules, rule), append(bases, rests)
		for _, s := range placed {
			s.rules = append(s.rules, len(plan.Rules))
		}
	}
	if top != nil {
		plan.Rules, bases = append(plan.Rules, *top), append(bases, topBasis)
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
			note := Unused{Phrase: u.Phrase, Why: why}
			// The model does not decide that its own omission is harmless:
			// code looks at the words, as it does at those it finds itself.
			if s, err := find(u.Phrase); err == nil && s != nil {
				note.Unconfirmed = mayMatter(brief, s.start, s.end, cities) && !goOnWithout(u.Phrase, answers)
			}
			some, only := momentIn(u.Phrase)
			switch {
			// The hour of the sending is not the plan's to use: the approval
			// asks when (when.go).
			case isTheHour(brief, u.Phrase):
				note.Why, note.Unconfirmed = theHourNote, false
			// Words that are only a day or an hour: the approval asks when
			// too (load), whatever the verb beside them. Whether they wait
			// here stays what the words themselves say.
			case only && !note.Unconfirmed:
				note.Why = theHourNote
			// What the model says about the time of a sending is not shown:
			// its instruction does not know that one can be chosen. Nor is
			// a reason that speaks of the text: what the message will say
			// is not known before it is written.
			case some, aboutWhen.MatchString(lower(why)), aboutText.MatchString(lower(why)):
				note.Why = "Bu söz kimin seçileceğini değiştirmedi."
				if note.Unconfirmed {
					note.Why = noRule
				}
			}
			plan.Unused = append(plan.Unused, note)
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
			used = used || namesCity(u.Phrase, city)
		}
		for _, q := range raw.Questions {
			used = used || namesCity(q.Phrase, city)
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

	// claimed is the numbers of the rules whose phrases cover a part of the
	// brief, and whether a question or a note about unused words covers it.
	claimed := func(from, to int) (numbers []int, any bool) {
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
			numbers = append(numbers, s.rules...)
		}
		return numbers, any
	}
	chooses := func(n int) bool { return plan.Rules[n-1].Audience() }
	// The topic may be a city ("İstanbul mağazamız") or the cart ("sepetinde
	// bekleyen ürünler"). But the people of a city, and what somebody did,
	// choose people: when a phrase has those words and no rule carries them,
	// they wait for the marketer, like the words that leftover finds.
	var lost [][2]int
	choosing := func(from, to int, carries func(llm.Rule) bool) {
		if by, _ := claimed(from, to); hasAudience && len(by) > 0 && !slices.ContainsFunc(raw.Rules, carries) {
			lost = append(lost, [2]int{from, to})
		}
	}
	for city := range cities {
		if from, to := peopleOf(brief, city, cities); to > 0 {
			choosing(from, to, func(r llm.Rule) bool { return r.Kind == KindCity && slices.Contains(r.Cities, city) })
		}
	}
	for _, what := range []string{theCart, anOrder} {
		if from, to := didIt(brief, what); to > 0 {
			choosing(from, to, func(r llm.Rule) bool { return subject(r.Kind, r.Event, false).what == what })
		}
	}
	slices.SortFunc(lost, func(a, b [2]int) int { return a[0] - b[0] })
	// A condition that stands beside the promise in the brief ("%40'a
	// varan", "500 TL üzeri", "10-12 arası") is a part of the promise. A plan
	// whose promise lost it would let "%40 indirim" pass as what was asked.
	for _, at := range besideOffer.FindAllStringIndex(brief, -1) {
		rules, cited := claimed(at[0], at[1])
		if slices.ContainsFunc(rules, chooses) || (cited && len(rules) == 0) {
			continue // the words choose people ("500 TL üzeri harcayanlara"), or are asked about
		}
		said := brief[at[0]:at[1]]
		for _, r := range plan.Rules {
			if r.Kind != KindOffer {
				continue
			}
			for _, word := range words(said) {
				// The weekend is the weekend however it is spelled and ended.
				if weekend.MatchString(said) && weekend.MatchString(r.Text) {
					break
				}
				if utf8.RuneCountInString(word) > 1 && !saidBy(words(r.Text), []string{word}) {
					return Plan{}, Mismatch{
						Why:      "İstekte sözün yanında “" + said + "” yazıyor, ama plandaki söz (“" + r.Text + "”) bu koşulu taşımıyordu.",
						ForModel: fmt.Sprintf("The brief puts the condition %q beside the promise, and the offer's text (%q) lost it. Write the offer's text in the brief's own words with that condition, and copy those words into the offer's phrases.", said, r.Text),
					}
				}
			}
		}
	}
	// A number the brief names (an age, how often, how much, how many days) is
	// the number of the rule that cites it: "18 ile 25 yaş" is not 60 to 80,
	// and "30 gündür sipariş vermeyen" is not "who never ordered". What the
	// marketer chose in an answer is their word too, and may replace it.
	disagree := func(q quantity, r Rule) error {
		return Mismatch{
			Why: "İstekte “" + q.said + "” yazıyor, ama o sözü kullanan kural başka bir şey diyordu: “" + r.Reading() + "”.",
			ForModel: fmt.Sprintf("The brief says %q, and the rule of the kind %q that cites those words does not say the same. Give a rule the numbers the words name "+
				"(the last N days are from_days_ago N, to_days_ago 0 and all_time false). If no rule can carry them, cite them in no rule and list them under unused.", q.said, r.Kind),
		}
	}
	inBrief, chosen := make([][]quantity, len(plan.Rules)), quantitiesOf(answered)
	for _, q := range quantitiesOf(brief) {
		says := func(r Rule) bool { return r.Audience() && r.says(q) }
		by, cited := claimed(q.from, q.to)
		for _, n := range by {
			inBrief[n-1] = append(inBrief[n-1], q)
		}
		switch {
		case !cited:
			// A rule that counts these days and did not cite them.
			if n := slices.IndexFunc(plan.Rules, says); n >= 0 && q.sort == days && (q.last || q.lasting) {
				if s, err := find(q.said); err == nil && s != nil {
					s.rules = append(s.rules, n+1)
				}
			}
		case len(by) == 0 || q.sort == bareNumber || slices.ContainsFunc(plan.Rules, says) || slices.ContainsFunc(by, func(n int) bool { return !chooses(n) }):
			// Asked about, said by a rule, or a part of the promise or the topic.
		default:
			carrier := slices.IndexFunc(by, func(n int) bool { return plan.Rules[n-1].carries(q.sort) })
			if carrier < 0 && slices.ContainsFunc(by, func(n int) bool { return plan.Rules[n-1].Assumed != "" }) {
				continue // the screen says what was made of the words
			}
			if !slices.ContainsFunc(by, func(n int) bool { return plan.Rules[n-1].saysOne(chosen, q.sort) }) {
				return Plan{}, disagree(q, plan.Rules[by[max(0, carrier)]-1])
			}
		}
	}
	for i, r := range plan.Rules {
		if !r.Audience() {
			continue
		}
		for _, sort := range []sortOf{bareNumber, years, days, often, money, headcount, percents} {
			if cited := r.about(append(inBrief[i], bases[i].chosen...), sort); len(cited) > 0 && !r.saysOne(cited, sort) && !r.saysOne(chosen, sort) {
				return Plan{}, disagree(cited[0], r)
			}
		}
	}

	// "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan" names one period
	// for both conditions (decision 51). A rule whose own words name none is
	// held to the periods that the words of the others name, first to those of
	// its own verb. Another period is the model's idea and must be said as an
	// assumption, and not even that where the verb has its period beside it.
	var periods []quantity
	for _, q := range quantitiesOf(brief) {
		by, _ := claimed(q.from, q.to)
		if q.sort == days && slices.ContainsFunc(by, func(n int) bool {
			// The promise has words of its own only when it is written with them.
			r := plan.Rules[n-1]
			return r.Audience() || (r.Kind == KindOffer && !strings.Contains(plain(r.Text), plain(q.said)))
		}) {
			periods = append(periods, q)
		}
	}
	for i, r := range plan.Rules {
		own := plain(bases[i].said)
		if !r.carries(days) || len(r.about(append(inBrief[i], bases[i].chosen...), days)) > 0 || r.saysOne(chosen, days) ||
			someTime.MatchString(own) || (r.Period.AllTime && allTime.MatchString(own)) {
			continue
		}
		named := r.about(periods, days)
		if len(named) == 0 || r.saysOne(named, days) || (bases[i].assumed && named[0].deed != subject(r.Kind, r.Event, r.Negated)) {
			continue
		}
		return Plan{}, Mismatch{
			Why: "İstekte “" + named[0].said + "” yazıyor, ama bir kural başka bir dönemi sayıyordu: “" + r.Reading() + "”.",
			ForModel: fmt.Sprintf("The brief names the period %q, and a rule of the kind %q has another one that its own words do not name. Conditions that share a sentence share its period: "+
				"use it and cite its words, or, if the brief leaves this rule's period open, say your choice in assumed.", named[0].said, r.Kind),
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
	found := leftover(plan.Parts, plan.Rules)
	for _, at := range lost {
		if !slices.ContainsFunc(found, func(other [2]int) bool { return other[0] <= at[0] && at[1] <= other[1] }) {
			found = append(found, at)
		}
	}
	for _, at := range found {
		note := Unused{Phrase: brief[at[0]:at[1]], Why: noRule, Unconfirmed: true}
		if goOnWithout(note.Phrase, answers) {
			note.Why, note.Unconfirmed = "Bu söz için bir kural yok; cevabınla devam ediliyor.", false
		}
		if isTheHour(brief, note.Phrase) {
			note.Why, note.Unconfirmed = theHourNote, false
		}
		plan.Unused = append(plan.Unused, note)
		// The key is no phrase: the same words may stand twice in the brief.
		spans[fmt.Sprintf("\x00%d", at[0])] = &span{start: at[0], end: at[1], unused: len(plan.Unused)}
	}
	plan.Parts = pieces()
	return plan, nil
}

// noRule is what the marketer reads about words that may matter.
const noRule = "Bu söz için bir kural kurmadım; kime, hangi kanaldan ya da hangi sözle gideceğini değiştiriyor olabilir."

// goOnWithout says whether the marketer has settled these words: they said to
// go on without them, or answered the question that was asked about them. A
// plan made again may cut the brief elsewhere, so the words are compared and
// not the phrase.
func goOnWithout(phrase string, answers []Answer) bool {
	return slices.ContainsFunc(answers, func(a Answer) bool {
		settled, asked := strings.CutPrefix(a.About, "missing:")
		// A question about a promise names it: "“hediye çeki” ... yerine ne
		// söz verelim?". One about how much names no word of the brief.
		if (a.Kind == "accept" && a.About == AboutUnused) || (a.Kind == "question" && a.About == "discount") {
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

// groupIn is the kind of rule that words cited for "everyone" ask for instead,
// because they name a gender, a city or an age and no rule of the plan carries
// it: "Kadın müşterilerin hepsine" is every woman. "" when they name none.
// "Kadınlar günü" and "kadın koleksiyonu" name nobody.
func groupIn(said string, rules []llm.Rule, cities map[string]bool) string {
	missing := func(kind string) bool {
		return !slices.ContainsFunc(rules, func(r llm.Rule) bool { return r.Kind == kind })
	}
	women, men, city := false, false, false
	all := tokensOf(said)
	for i, t := range all {
		thing := i+1 < len(all) && (strings.HasPrefix(all[i+1].word, "gun") || goods.MatchString(all[i+1].word))
		women = women || (strings.HasPrefix(t.word, "kadin") && !thing)
		men = men || (strings.HasPrefix(t.word, "erkek") && !thing)
		for name := range cities {
			rest, ok := strings.CutPrefix(t.word, plain(name))
			city = city || (ok && ofCity.MatchString(rest+t.suffix))
		}
	}
	switch {
	case women != men && missing(KindGender):
		return KindGender
	case city && missing(KindCity):
		return KindCity
	case missing(KindAge) && slices.ContainsFunc(quantitiesOf(said), func(q quantity) bool { return q.sort == years }):
		return KindAge
	}
	return ""
}

// ofCity is what a city carries when it names its people: "İstanbul'daki",
// "İstanbulluların".
var ofCity = folded(`^(?:[dt][ae]ki|l[ıu])(?:l[ae]r\p{L}*)?$`)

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
	besideOffer = regexp.MustCompile(`(?i)%\s?\d{1,3}\s?['’]?\p{L}{0,2} (varan|kadar)|\d+(\.\d{3})* ?(tl|lira\p{L}*|₺) (ve )?([üu]zeri|[üu]st[üu]|[üu]zerinde|[üu]st[üu]nde|alt[ıi]|alt[ıi]nda)\p{L}*|\d{1,2}\s?[-–]\s?\d{1,2}( saat\p{L}*)? aras\p{L}*|hafta i[çc]i\p{L}*|hafta ?son\p{L}*`)
	// The weekend, in one word or in two: "haftasonuna" is "hafta sonuna".
	weekend = regexp.MustCompile(`(?i)hafta ?son`)
	// A reason that says what the message will or will not say.
	aboutText = regexp.MustCompile(`(mesaj|metin|metn)\p{L}*.*(yaz|geç|kullan|ekle|belirt)|(yaz|geç|kullan|ekle|belirt)\p{L}*.*(mesaj|metin|metn)`)
	// Words of a brief that speak of buying, and of the cart.
	bought = regexp.MustCompile(`(?i)al[ıi][şs]veri[şs]\p{L}*|sat[ıi]n\s+al\p{L}*|sipari[şs]\p{L}*`)
	carted = regexp.MustCompile(`(?i)sepet\p{L}*`)
	// "Except": in the words of a city rule, or right after them in the brief.
	leftOut     = folded(`hariç|dışında|haricinde`)
	leftOutNext = folded(`^[^\p{L}]*(hariç|dışında|haricinde)`)
)

// basis is what a rule rests on: the words it cites, the quantities in those
// of them that are an answer, and whether the model called it an assumption.
type basis struct {
	said    string
	chosen  []quantity
	assumed bool
}

var (
	// Words that name a period without a number, and "ever".
	someTime = folded(`(?:^|\P{L})(?:geçen|geçtiğimiz|bugün(?:$|\P{L}|kü)|dün(?:$|\P{L}|kü)|bu (?:hafta|ay|yıl|sene)|(?:uzun|bir) (?:zaman|süre))`)
	allTime  = folded(`(?:^|\P{L})(?:hiç|toplam|bugüne|şimdiye|daha önce|önceden|eskiden)`)
	// Parts of the country, for which the model knows the provinces.
	region  = folded(`(?:^|\P{L})(?:ege|marmara|akdeniz|karadeniz|(?:iç|doğu|güneydoğu) anadolu|anadolu|trakya)|bölge`)
	priced  = folded(`indirim|fiyat|kampanya|outlet`)
	clothes = folded(`^giyim` + ending + `$`)
)

// saysMore refuses a rule that says more than its words: a city, a category,
// a price or a number of times that neither they nor an answer name. Each may
// be a wrong person: "alışveriş yapmayan" read as "fewer than two orders", or
// as "no dress", writes to somebody who bought. A category that the words
// name and the rule lost is the same mistake. What the model says it assumed
// is on the screen and passes.
func saysMore(rule Rule, said, answered string, assumed bool) error {
	if assumed {
		return nil
	}
	theirs, short := said+"\n"+answered, strings.TrimSpace(strings.ReplaceAll(said, "\n", " "))
	more := func(what, forModel string) error {
		return Mismatch{
			Why:      "İstek “" + short + "” diyor, ama kural " + what + ": “" + rule.Reading() + "”.",
			ForModel: fmt.Sprintf("The words %q do not say what the rule says. %s If the brief leaves it open and you chose it, say so in assumed.", short, forModel),
		}
	}
	for _, city := range rule.Cities {
		if !namesCity(theirs, city) && !region.MatchString(plain(said)) {
			return more("orada yazmayan bir şehri sayıyordu", fmt.Sprintf("They do not name the city %q: remove it, or copy the words that name it into phrases.", city))
		}
	}
	if rule.Kind != KindEvent {
		return nil
	}
	for _, category := range rule.Categories {
		if !namesCategory(theirs, category, true) {
			return more("orada yazmayan bir kategoriyi sayıyordu", fmt.Sprintf("They do not name the category %q: leave categories empty unless the words name one.", category))
		}
	}
	if len(rule.Categories) == 0 {
		for _, category := range llm.Categories {
			if namesCategory(said, category, false) {
				return more("“"+category+"” sözünü saymıyordu", fmt.Sprintf("They name the category %q and the rule counts every product: put it into categories.", category))
			}
		}
	}
	if rule.Price != "" && !priced.MatchString(plain(theirs)) {
		return more("orada yazmayan bir fiyat türünü sayıyordu", `They say nothing about the price: set price to "any".`)
	}
	if (rule.least() > 1 || rule.MaxCount > 0) && !fewOnly.MatchString(plain(strings.ReplaceAll(said, "\n", " "))) &&
		!rule.namesTimes(said) && !rule.saysOne(quantitiesOf(answered), often) {
		return more("orada yazmayan bir sayı kullanıyordu", "They name no number of times: set min_count and max_count to 0. \"Did not\" without a number means not once.")
	}
	return nil
}

// namesTimes says whether the words have a number that can be the rule's
// number of times: one with a unit, or one that is of nothing else ("2'den
// fazla alanlara"). "Bir" alone is no number.
func (r Rule) namesTimes(said string) bool {
	quantities := quantitiesOf(said)
	if len(r.about(quantities, often)) > 0 {
		return true
	}
	all := tokensOf(said)
	for i, t := range all {
		taken := slices.ContainsFunc(quantities, func(q quantity) bool { return q.from <= t.from && t.from < q.to })
		if _, _, _, ok := numberAt(all, i); ok && !taken && t.word != "bir" {
			return true
		}
	}
	return false
}

// shortNames are what people call a city beside its name.
var shortNames = map[string]string{"antep": "gaziantep", "urfa": "sanliurfa", "maras": "kahramanmaras", "afyon": "afyonkarahisar", "izmit": "kocaeli"}

// namesCity says whether the words name the city, with whatever ending:
// "İstanbullulara", "antepliler".
func namesCity(text, city string) bool {
	for _, word := range words(plain(text)) {
		if strings.HasPrefix(word, plain(city)) {
			return true
		}
		for short, long := range shortNames {
			if long == plain(city) && strings.HasPrefix(word, short) {
				return true
			}
		}
	}
	return false
}

// namesCategory says whether the words name the category of the store. "Üst ve
// alt giyim" names two; with any, "giyim" alone names all three.
func namesCategory(text, category string, any bool) bool {
	kind, noun, two := strings.Cut(plain(category), " ")
	if !two {
		noun = kind
	}
	is := regexp.MustCompile(`^` + noun + folded(ending).String() + `$`)
	all := words(plain(text))
	for i, word := range all {
		if !is.MatchString(word) {
			continue
		}
		if !two {
			return true
		}
		before := all[max(0, i-4):i]
		if slices.Contains(before, kind) || (any && clothes.MatchString(word) && !slices.ContainsFunc(before, func(w string) bool { return w == "ust" || w == "alt" || w == "dis" })) {
			return true
		}
	}
	return false
}

var (
	dwellers = folded(`^(?:[dt][ae]ki|l[ıu])l[ae]r[ae]?$`)
	placed   = folded(`^(?:[dt][ae]ki|l[ıu]|[dt][ae])?$`)
	whoever  = folded(`^(?:herkes|kadın|erkek)\p{L}*$|^\p{L}+(?:[ae]n|m[ıu]ş)l[ae]r[ae]$`)
	toThem   = folded(`[ae]$`)
	// What may stand between a city and its people: "İstanbul'da yaşayan aktif
	// kadın müşterilere". Anything else ("mağazamızı") is what stands there.
	aboutThem = folded(`^(?:ve|veya|ile|ya|da|tüm|bütün|yaşayan|oturan|bulunan|olan|alışveriş|sipariş|sepet\p{L}*|ürün|yapan|veren|alan)$`)
)

// peopleOf says whether the brief speaks to the people of a city:
// "İstanbul'daki kullanıcılara", "İstanbullulara", "İzmir ve Ankara'dakilere".
// "İstanbul mağazamızı duyur" and "Aydınlı müşterilerimizi anlat" do not. It
// returns where the words stand; zeros for nowhere.
func peopleOf(brief, city string, cities map[string]bool) (from, to int) {
	all := tokensOf(brief)
	// after is the city's ending in a word that begins with one of the cities.
	after := func(t token, city string) (string, bool) {
		rest, ok := strings.CutPrefix(t.word, plain(city))
		return rest + t.suffix, ok
	}
	spoken := func(i int) bool {
		return toThem.MatchString(all[i].word+all[i].suffix) || (i+1 < len(all) && all[i+1].word == "icin")
	}
	for i, t := range all {
		rest, ok := after(t, city)
		if !ok {
			continue
		}
		if dwellers.MatchString(rest) && spoken(i) {
			return t.from, t.to
		}
		if !placed.MatchString(rest) {
			continue
		}
	next:
		for j := i + 1; j < len(all) && j <= i+6 && !strings.ContainsAny(brief[all[j-1].to:all[j].from], ".!?;:\n"); j++ {
			word := all[j].word
			switch {
			case (person.MatchString(word) || whoever.MatchString(word)) && spoken(j):
				return t.from, all[j].to
			case aboutThem.MatchString(word), which.MatchString(word):
				continue
			}
			for other := range cities {
				if rest, ok := after(all[j], other); ok {
					if dwellers.MatchString(rest) && spoken(j) {
						return t.from, all[j].to
					}
					if placed.MatchString(rest) {
						continue next
					}
				}
			}
			break
		}
	}
	return 0, 0
}

// didIt finds the words that say what somebody did ("sepetine ürün ekleyip"),
// and not what a thing does ("sepetinde bekleyen ürünler"): the first is no
// topic. It returns where they stand, from the cart or the order they name;
// zeros for nowhere.
func didIt(brief, what string) (from, to int) {
	all := tokensOf(brief)
	for i, t := range all {
		if deedOf(all, i).what != what || !doing.MatchString(t.word) || (i+1 < len(all) && strings.HasPrefix(all[i+1].word, "urun")) {
			continue
		}
		for j := i; j >= max(0, i-3); j-- {
			if carted.MatchString(all[j].word) || buying.MatchString(all[j].word) {
				return all[j].from, t.to
			}
		}
	}
	return 0, 0
}

var doing = folded(`^(?:ekle|at|koy|bırak|yap|al|ver)(?:y?(?:an|en|ıp|up)|m[ıu]ş|m[ae]y[ae]n|m[ae]yıp)$`)

// cite is a stretch of the brief, or of an answer, that a rule cites.
type cite struct {
	text     string
	from, to int
}

// token is a word or a number of a text, and as the patterns see it: small
// letters, none of them Turkish, and apart from it what stands after an
// apostrophe, or directly after a number.
type token struct {
	from, to     int
	word, suffix string
}

var gluedOn = regexp.MustCompile(`^(%?\d[\d.,–-]*)(\p{L}+)$`)

func tokensOf(text string) []token {
	var all []token
	for _, at := range tokens.FindAllStringIndex(text, -1) {
		word, suffix, _ := strings.Cut(strings.ReplaceAll(plain(text[at[0]:at[1]]), "’", "'"), "'")
		if m := gluedOn.FindStringSubmatch(word); m != nil {
			word, suffix = m[1], m[2]
		}
		all = append(all, token{at[0], at[1], word, suffix})
	}
	return all
}

// deed is what a verb says somebody did, or did not do: an order, the cart,
// becoming a member. The zero deed is no such verb.
type deed struct {
	what string
	not  bool
}

const (
	anOrder    = "order"
	theCart    = "cart"
	membership = "member"
)

var (
	// "Yapan", "almış", "verip", "harcayanlara"; "altı" is a number.
	ordered    = folded(`^(?:(?:yap|al|ver|harca)y?(?:an|en|ıp|mış)|yaptı|aldı|verdi|harcadı)(?:l[ae]r\p{L}*|[ae]|k)?$`)
	notOrdered = folded(`^(?:yap|al|ver|harca|uğra|gel)m[ae](?:y[ae]n|yıp|mış|dı|z)(?:l[ae]r\p{L}*|[ae])?$`)
	added      = folded(`^(?:(?:ekle|at|koy|bırak)y?(?:an|en|[ıu]p|m[ıu]ş)|ekledi|attı|bekleyen|bekleten|unutan|unutmuş|kalan|kalmış|duran|terk)(?:l[ae]r\p{L}*|[ae])?$`)
	notAdded   = folded(`^(?:ekle|at|koy|bırak)m[ae](?:y[ae]n|yıp|mış|dı|z)(?:l[ae]r\p{L}*|[ae])?$`)
	being      = folded(`^(?:ol|bulun)(m[ae]y[ae]n|m[ae]mış|an|muş|up)(?:l[ae]r\p{L}*|[ae])?$`)
	stopped    = folded(`^(?:yap|al|ver)m[ae]yı$`)
	consent    = folded(`^(?:izin|izn|onay|rıza)`)
	except     = folded(`^(?:hariç|dışında|haricinde)`)
	// "Bunlara gönderme": whom the words mean is turned around.
	doNotSend = folded(`^(?:gönder|yolla|ilet|at)m[ae](?:yın(?:ız)?|y[ae]lım)?$|^gitmesin$`)
	// Words that leave somebody out, anywhere in what the marketer wrote.
	leavesOut = folded(`(?:^|\P{L})(?:hariç|dışı|haricinde|değil|başka|çıkar|istisna|gitmesin|(?:ol|yaşa|otur|bulun)m[ae]y[ae]n)|(?:gönder|yolla|ilet|at)m[ae](?:\P{L}|y[ıa]|$)`)
	fewOnly   = folded(`(?:^| )(?:nadir\p{L}*|seyrek|az|fazla|en çok \d+)(?: |$)`)
)

// deedOf is what the word at i says somebody did.
func deedOf(all []token, i int) deed {
	before := func(n int) string {
		if i >= n {
			return all[i-n].word
		}
		return ""
	}
	word := all[i].word
	starts := strings.HasPrefix
	if m := being.FindStringSubmatch(word); m != nil {
		not := starts(m[1], "ma")
		switch {
		case starts(before(1), "alisveris") || starts(before(1), "siparis"):
			return deed{anOrder, not}
		case starts(before(1), "sepet") || (starts(before(1), "urun") && starts(before(2), "sepet")):
			return deed{theCart, not}
		case starts(before(1), "uye"):
			return deed{membership, not}
		}
		return deed{}
	}
	switch {
	case consent.MatchString(before(1)):
		return deed{}
	case ordered.MatchString(word):
		return deed{anOrder, false}
	case notOrdered.MatchString(word), stopped.MatchString(word) && i+1 < len(all) && (starts(all[i+1].word, "birak") || starts(all[i+1].word, "kes")):
		return deed{anOrder, true}
	case added.MatchString(word):
		return deed{theCart, false}
	case notAdded.MatchString(word):
		return deed{theCart, true}
	}
	return deed{}
}

// subject is what an event rule, or one of the model's rules, is about, and
// whether it chooses those who did not do it.
func subject(kind, event string, negated bool) deed {
	switch {
	case kind == KindEvent && event == db.CartAdd:
		return deed{theCart, negated}
	case kind == KindEvent:
		return deed{anOrder, negated}
	case kind == KindSpend, kind == KindTop:
		return deed{anOrder, false}
	case kind == KindJoined:
		return deed{membership, false}
	}
	return deed{}
}

// saysTheOpposite refuses a rule that chooses the other people than its own
// words name: the buyers instead of the non-buyers, or the other way round,
// the cities that are left out, men for women. "Except" turns the words
// around. Words that say both ("alıp ... almayan") need a rule for each.
func saysTheOpposite(rule Rule, cites []cite, plan []llm.Rule, theirs string) error {
	said, words := "", " "
	did, not := false, false
	about := subject(rule.Kind, rule.Event, rule.Negated)
	for _, c := range cites {
		said = strings.TrimSpace(said + " " + c.text[c.from:c.to])
		all := tokensOf(c.text)
		for i, t := range all {
			if t.to <= c.from || c.to <= t.from {
				continue
			}
			words += t.word + " "
			d := deedOf(all, i)
			if d.what == "" || d.what != about.what {
				continue
			}
			// To the end of the clause: "alışveriş yapanlara mesaj gönderme".
			spared := false
			for j := i + 1; j < len(all) && !strings.ContainsAny(c.text[all[j-1].to:all[j].from], ",.;!?\n"); j++ {
				spared = spared || doNotSend.MatchString(all[j].word)
			}
			if spared {
				return nil
			}
			turned := i+1 < len(all) && except.MatchString(all[i+1].word)
			did, not = did || d.not == turned, not || d.not != turned
		}
	}
	opposite := func(names, field string) error {
		return Mismatch{
			Why:      "İstek “" + said + "” diyor, ama kural " + names + " seçiyordu: tersi.",
			ForModel: fmt.Sprintf("The words %q name other people than the rule chooses: the opposite. %s", said, field),
		}
	}
	switch {
	case rule.Kind == KindCity && rule.Excluded && len(cites) > 0 && !leavesOut.MatchString(plain(theirs)):
		return opposite("o şehirlerin dışını", "Nothing in the brief leaves these cities out. Set excluded to false.")
	case rule.Kind == KindGender && !leavesOut.MatchString(plain(theirs)):
		women, men := strings.Contains(words, " kadin") || strings.Contains(words, " hanim"), strings.Contains(words, " erkek")
		if rule.Gender == "male" && women && !men {
			return opposite("erkekleri", "Set gender to female.")
		}
		if rule.Gender == "female" && men && !women {
			return opposite("kadınları", "Set gender to male.")
		}
	}
	if (about.what != anOrder && about.what != theCart) || rule.MaxCount > 0 || rule.MaxTotal > 0 {
		return nil // "at most two orders" is of those who did, and of those who did not
	}
	names := map[deed]string{
		{anOrder, false}: "alışveriş yapanları", {anOrder, true}: "alışveriş yapmayanları",
		{theCart, false}: "sepete ekleyenleri", {theCart, true}: "sepete eklemeyenleri",
	}[about]
	switch {
	case did && not:
		if !slices.ContainsFunc(plan, func(r llm.Rule) bool {
			return subject(r.Kind, r.Event, r.Negated) == deed{about.what, !about.not}
		}) {
			return Mismatch{
				Why:      "İstek “" + said + "” ile hem yapanları hem yapmayanları anlatıyor, ama kural yalnız " + names + " sayıyordu.",
				ForModel: fmt.Sprintf("The words %q say both who did it and who did not, and the plan has a rule for only one of them. Give one rule to each, one of them with negated true, each with its own words and period.", said),
			}
		}
	case not && !about.not:
		return opposite(names, "The words say who did NOT do it. Set negated to true, or use a negated event rule.")
	case did && about.not && !(rule.least() > 1 && fewOnly.MatchString(words)):
		return opposite(names, "The words say who DID it. Set negated to false.")
	}
	return nil
}

// speaksOf says whether the words an event rule cites speak of what it
// counts: buying, or the cart. A rule of another kind is not asked.
func speaksOf(rule Rule, cites []cite) bool {
	if rule.Kind != KindEvent || len(cites) == 0 {
		return true
	}
	about := subject(rule.Kind, rule.Event, false).what
	for _, c := range cites {
		all := tokensOf(c.text)
		for i, t := range all {
			if t.to <= c.from || c.to <= t.from {
				continue
			}
			if names := map[string]*regexp.Regexp{anOrder: buying, theCart: carted}[about]; names.MatchString(t.word) || (deedOf(all, i).what == about && !visited.MatchString(t.word)) {
				return true
			}
		}
	}
	return false
}

var (
	buying  = folded(`^(?:alışveriş|sipariş|satın|harca)`)
	visited = folded(`^(?:uğra|gel)`) // "uğramayan" is read as "did not buy"
)

// quantity is a number of a text with what it counts: "18 ile 25 yaş", "en az
// iki kez", "son 30 günde", "500 TL üzeri".
type quantity struct {
	from, to  int
	said      string
	sort      sortOf
	low, high int
	bound     boundOf
	// Of a number of days: how many days are one ("ay" is about 30), "son",
	// "-dır", and "önce" or "hariç".
	unit               int
	last, lasting, ago bool
	// The other side has a limit of its own: "18'den büyük, 30'dan küçük".
	paired bool
	// What the next verb says was done.
	deed deed
}

type sortOf int

const (
	bareNumber sortOf = iota // "25-35 arası": of what is not said
	years
	days
	often
	money
	headcount
	percents
)

type boundOf int

const (
	plainly boundOf = iota // "3 kez alışveriş yapan"
	exactly                // "sadece 1 kere", "2-4 kez", "30'lu yaşlar"
	least                  // "en az 3", "3 ve üzeri"
	over                   // "3'ten fazla"
	above                  // "25 yaş üstü": with the 25 or without it
	most                   // "en fazla 3", "3 ve altı"
	under                  // "3'ten az"
	below                  // "25 yaş altı"
	roughly                // "30 yaş civarı": nobody can hold a rule to it
)

// ofTime is what "gün" may end in and still be a day: "ayakkabı" is no month.
const ofTime = `(?:$|[dt][ae]n?$|d[ıu]r|l[ae]r|l[ıu]k|y?[ıuae]n?$|nın$)`

var counted = []struct {
	word *regexp.Regexp
	sort sortOf
	days int
}{
	{folded(`^yaş(?:$|ın|la|t|[ae]$|ı$)`), years, 0},
	{folded(`^gün` + ofTime), days, 1},
	{folded(`^hafta` + ofTime), days, 7},
	{folded(`^ay` + ofTime), days, 30},
	{folded(`^(?:yıl|sene)` + ofTime), days, 365},
	{folded(`^(?:kez|kere|defa|sefer$|adet|sipariş|alışveriş|ürün|parça)`), often, 0},
	{folded(`^(?:tl|lira)`), money, 0},
	{folded(`^(?:müşteri|kişi|üye|kullanıcı)`), headcount, 0},
}

var (
	ablative = folded(`[dt][ae]n$`)
	decade   = folded(`^l(?:ı|u|ar|er)`)
	joining  = folded(`^(?:ile|ila)$`)
	onlyThis = folded(`^(?:sadece|yalnız|yalnızca|tam|tek)$`)
	grouped  = regexp.MustCompile(`^\d{1,3}(?:\.\d{3})+$`)
)

// numberAt reads a number at a word, in digits or in words, and where the
// words after it begin. A token such as "18-25" has two.
func numberAt(all []token, i int) (low, high, next int, ok bool) {
	word := strings.TrimPrefix(all[i].word, "%")
	if word[0] >= '0' && word[0] <= '9' {
		var parts []int
		for _, part := range strings.FieldsFunc(word, func(r rune) bool { return r == '-' || r == '–' }) {
			if grouped.MatchString(part) {
				part = strings.ReplaceAll(part, ".", "")
			}
			n, err := strconv.Atoi(part)
			if err != nil {
				return 0, 0, i + 1, false // "1,5" and a date
			}
			parts = append(parts, n)
		}
		if len(parts) == 0 || len(parts) > 2 {
			return 0, 0, i + 1, false
		}
		low, high, next = parts[0], parts[len(parts)-1], i+1
		if next < len(all) && all[next].word == "bin" {
			low, high, next = low*1000, high*1000, next+1
		}
		return low, high, next, true
	}
	total, group, at := 0, 0, i
read:
	for ; at < len(all); at++ {
		word := all[at].word
		one, ten := plainOnes[word], plainTens[word]
		switch {
		case one > 0 && group%10 == 0:
			group += one
		case ten > 0 && group%100 == 0:
			group += ten
		case word == "yuz" && group < 10:
			group = max(1, group) * 100
		case word == "bin" && total == 0:
			total, group = max(1, group)*1000, 0
		default:
			break read
		}
		if all[at].suffix != "" {
			at++
			break
		}
	}
	return total + group, total + group, at, at > i
}

// quantitiesOf reads the quantities of a text. A number whose kind cannot be
// told ("8 Mart", "saat 10'da", "2. ürün") is none.
func quantitiesOf(text string) []quantity {
	all := tokensOf(text)
	// together says whether nothing but spaces, a dash or a bracket stands
	// between two neighbours.
	together := func(i int) bool {
		return i+1 < len(all) && !strings.ContainsAny(text[all[i].to:all[i+1].from], ".,!?;:\n")
	}
	var found []quantity
	for i := 0; i < len(all); i++ {
		// "25 yaş altı": under, and no six.
		if all[i].word == "alti" && i > 0 && together(i-1) && (unitOf(all[i-1]) >= 0 || all[i-1].word[0] <= '9') {
			continue
		}
		q := quantity{from: all[i].from}
		at := i
		tek := all[i].word == "tek"
		if tek { // "tek bir sipariş"
			if at++; at < len(all) && all[at].word == "bir" {
				at++
			}
			q.low, q.high, q.bound = 1, 1, exactly
		} else {
			var ok bool
			if q.low, q.high, at, ok = numberAt(all, i); !ok {
				continue
			}
		}
		end := at - 1 // the last word of the quantity
		// The second number of "18 ile 25", "18 - 25", "18'den 25'e", "iki üç".
		second := func() {
			next, need := at, false
			switch {
			case at >= len(all) || !together(at-1):
				return
			case joining.MatchString(all[at].word):
				next++
			case all[at].word == "ve":
				next, need = next+1, true
			case strings.ContainsAny(text[all[at-1].to:all[at].from], "-–"), ablative.MatchString(all[at-1].word + all[at-1].suffix), plainOnes[all[at].word] > 0:
			default:
				return
			}
			if next >= len(all) {
				return
			}
			low, high, after, ok := numberAt(all, next)
			for j := after; need && ok; j++ { // "18 ve 25 yaş arası"
				if j >= len(all) || j > after+1 {
					return
				}
				need = !strings.HasPrefix(all[j].word, "ara")
			}
			if ok && low == high && low > q.low {
				q.high, at, end = low, after, after-1
			}
		}
		if !tek {
			second()
		}
		if q.high < q.low {
			continue
		}
		if q.high > q.low {
			q.bound = exactly
		}
		// What is counted, over "den fazla" and "ve üzeri".
		unit := -1
		if end < len(all) {
			unit = unitOf(token{word: all[end].suffix})
		}
		for j := at; unit < 0 && j < len(all) && j < at+4 && together(j-1); j++ {
			if unit = unitOf(all[j]); unit >= 0 {
				end = j
			} else if !q.limit(all, j) && !between.MatchString(all[j].word) {
				break
			}
		}
		if unit >= 0 {
			q.sort, q.unit = counted[unit].sort, counted[unit].days
			at = max(at, end+1)
			// "18 yaş ile 25 yaş", "30 günden 60 güne".
			if q.high == q.low && !tek {
				kept := end
				if second(); end > kept {
					if at < len(all) && unitOf(all[at]) == unit {
						end, at = at, at+1
					}
					q.bound = exactly
				}
			}
			for j := at; j < len(all) && j < at+2 && together(j-1); j++ {
				if !q.limit(all, j) && !between.MatchString(all[j].word) {
					break
				}
			}
			tail := all[end].word + all[end].suffix
			q.lasting = lastingUntilNow.MatchString(tail)
			if m := end + 1; m < len(all) && q.sort == days {
				q.ago = strings.HasPrefix(all[m].word, "once") || except.MatchString(all[m].word)
			}
		}
		// What stands before it.
		first, percent := false, strings.HasPrefix(all[i].word, "%")
		j := i - 1
	before:
		for ; j >= 0 && together(j); j-- {
			before, word := "", all[j].word
			if j > 0 {
				before = all[j-1].word
			}
			switch {
			case word == "son":
				q.last = true
			case word == "ilk":
				first = true
			case word == "yuzde":
				percent = true
			case word == "en" && all[j+1].word == "az", word == "asgari", word == "minimum":
				q.bound = least
			case word == "en" && (all[j+1].word == "cok" || all[j+1].word == "fazla"), word == "azami", word == "maksimum":
				q.bound = most
			case before == "en" && (word == "az" || word == "cok" || word == "fazla"), strings.HasPrefix(word, "toplam"):
			case strings.HasPrefix(word, "yaklasik"), word == "ortalama":
				q.bound = roughly
			case onlyThis.MatchString(word):
				if q.bound == plainly && unit >= 0 && q.sort != days && q.sort != years {
					q.bound = exactly
				}
			default:
				break before
			}
		}
		if j >= 0 && q.bound == most {
			_, _, _, q.paired = numberAt(all, j) // "en az 2, en fazla 5 kez"
		}
		switch {
		case percent:
			q.sort = percents
		case unit < 0 && first:
			q.sort = headcount // "ilk 100"
		case unit < 0 && q.high > q.low && at < len(all) && strings.HasPrefix(all[at].word, "ara"):
			// "25-35 arası"
		case unit < 0 || (first && q.sort == days) || (q.unit == 365 && q.low >= 1900):
			continue // "ilk 30 günde", "2025 yılında"
		case q.sort == years && q.low == q.high && decade.MatchString(all[i].suffix):
			q.high, q.bound = q.low+9, exactly
		}
		// "Bir" is a number only where something else says so.
		if all[i].word == "bir" && at-i <= 2 && q.high == 1 && q.bound == plainly {
			if !(q.sort == often && timesOver.MatchString(all[end].word)) && !(q.sort == days && (q.last || q.lasting || q.ago)) {
				continue
			}
		}
		q.to = all[end].to
		q.said = text[q.from:q.to]
		for j := end + 1; j < len(all) && q.deed.what == "" && !strings.ContainsAny(text[all[j-1].to:all[j].from], ".!?;\n"); j++ {
			q.deed = deedOf(all, j)
		}
		// "Over 18" and then "under 30".
		if n := len(found) - 1; n >= 0 && found[n].sort == q.sort && slices.Contains([]boundOf{least, over, above}, found[n].bound) && slices.Contains([]boundOf{most, under, below}, q.bound) {
			found[n].paired, q.paired = true, true
		}
		found = append(found, q)
		i = end
	}
	return found
}

var (
	lastingUntilNow = folded(`d[ıu]r(?:l[ae]r)?$`)
	between         = folded(`^(?:ve|veya|ya|da|daha|farklı|ayrı)$`)
	timesOver       = folded(`^(?:kez|kere|defa|sefer)`)
)

func unitOf(t token) int {
	for i, u := range counted {
		if t.word != "" && u.word.MatchString(t.word) {
			return i
		}
	}
	return -1
}

// limit reads the word at j as one that makes a number a limit ("den fazla",
// "ve üzeri", "altı"), and says whether it is one.
func (q *quantity) limit(all []token, j int) bool {
	if j > 1 && all[j-1].word == "daha" {
		all = slices.Delete(slices.Clone(all), j-1, j) // "ve daha fazla"
		j--
	}
	before := all[j-1].word + all[j-1].suffix
	than, and := ablative.MatchString(before), before == "ve" || before == "veya" || before == "da"
	starts := func(words ...string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return strings.HasPrefix(all[j].word, word) })
	}
	bound := plainly
	switch {
	case than && starts("fazla", "cok", "uzun", "buyuk", "eski", "once"):
		bound = over
	case than && starts("az", "kisa", "kucuk", "yeni"):
		bound = under
	case and && starts("uzer", "ust", "fazla", "yukari", "buyuk"):
		bound = least
	case and && starts("alti", "asagi", "kucuk", "az"):
		bound = most
	case starts("uzer", "ust", "yukari", "buyuk"):
		bound = above
	case starts("alti", "asagi", "kucuk"):
		bound = below
	case starts("civar", "kadar"):
		bound = roughly
	default:
		return false
	}
	q.bound = bound
	return true
}

// carries says whether a rule of this kind has a place for such a number.
func (r Rule) carries(sort sortOf) bool {
	switch sort {
	case years, bareNumber:
		return r.Kind == KindAge
	case days:
		return r.Period != nil && r.Audience()
	case often:
		return r.Kind == KindEvent
	case money:
		return r.Kind == KindSpend
	}
	return r.Kind == KindTop
}

// about is the cited quantities of one sort that are the rule's own. Where
// the verb after them tells ("son 90 günde alıp son 30 günde almayan"), only
// those of its own verb.
func (r Rule) about(cited []quantity, sort sortOf) []quantity {
	var all, own []quantity
	subject := subject(r.Kind, r.Event, r.Negated)
	for _, q := range cited {
		if q.sort != sort || !r.carries(sort) {
			continue
		}
		if q.deed == subject {
			own = append(own, q)
		}
		// "Twice" of "added twice and did not buy" is not the order's.
		if sort != often || q.deed.what == "" || (q.deed.what == subject.what && !(r.Negated && !q.deed.not && r.least() == 1)) {
			all = append(all, q)
		}
	}
	if len(own) > 0 {
		return own
	}
	return all
}

// saysOne says whether the rule says one of the quantities of this sort.
func (r Rule) saysOne(all []quantity, sort sortOf) bool {
	return slices.ContainsFunc(all, func(q quantity) bool { return q.sort == sort && r.says(q) })
}

// says says whether the numbers of the rule are those of the quantity.
func (r Rule) says(q quantity) bool {
	const noLimit = 1 << 30
	upTo := func(limit int) int {
		if limit == 0 {
			return noLimit
		}
		return limit
	}
	if !r.carries(q.sort) {
		return false
	}
	switch q.sort {
	case years, bareNumber:
		return q.within(r.MinAge, upTo(r.MaxAge), true)
	case money:
		return q.within(r.MinTotal, upTo(r.MaxTotal), true)
	case often:
		if r.Negated {
			return q.within(0, r.least()-1, false)
		}
		return q.within(r.least(), upTo(r.MaxCount), false)
	case headcount:
		return r.People == q.low
	case percents:
		return r.TopPercent == q.low
	}
	return r.counts(q)
}

// within says whether "from low to high" is what the quantity says. loose is
// for an age and an amount: "older than 25" may begin with 25 or with 26. A
// number of times is exact: "more than 3" begins with 4.
func (q quantity) within(low, high int, loose bool) bool {
	const noLimit = 1 << 30
	n := q.low
	if q.deed.not && q.sort != years && q.sort != bareNumber {
		// "Did not buy twice" is at most once.
		switch q.bound {
		case plainly, least:
			return low <= 1 && high == n-1
		case over, above:
			return low <= 1 && (high == n || high == n-1)
		}
		return true
	}
	if q.paired {
		// Each of the two looks at its own side.
		if q.bound == least || q.bound == over || q.bound == above {
			high = noLimit
		} else {
			low = 0
		}
	}
	switch q.bound {
	case roughly:
		return true
	case exactly:
		return low == n && high == q.high
	case least:
		return low == n && high == noLimit
	case over:
		return (low == n+1 || (loose && low == n)) && high == noLimit
	case above:
		return (low == n || low == n+1) && high == noLimit
	case most:
		return low <= 1 && high == n
	case under:
		return low <= 1 && (high == n-1 || (loose && high == n))
	case below:
		return low <= 1 && (high == n-1 || high == n)
	}
	return low == n && (high == n || high == noLimit)
}

// counts says whether the period of the rule is the days the quantity names.
// "Son 30 gün" is from 30 to 0 and nothing near it: a day has one length. A
// month and a year do not, so "3 ay" may be 90 or 92 days, and "1 yıl" 366.
// "Longer ago than a year" may begin with the day after it.
func (r Rule) counts(q quantity) bool {
	from, to := r.Period.FromDaysAgo, r.Period.ToDaysAgo
	if r.Period.AllTime {
		return false
	}
	near := func(n, day int) bool {
		low, high := n*q.unit, n*q.unit
		switch q.unit {
		case 30:
			low, high = min(low, n*365/12-2), min(31*n, n*365/12+2)
		case 365:
			high = 366 * n
		}
		return min(low, 3650) <= day && day <= high // a period reaches back ten years
	}
	after := func(n, day int) bool { return near(n, day) || near(n, day-1) }
	lastDays := to == 0 && near(q.low, from)
	before := after(q.low, to) && from > to
	switch {
	case q.bound == roughly:
		return true
	case q.high > q.low:
		return (after(q.low, to) && near(q.high, from)) || (to == 0 && (q.last || q.lasting || r.Negated) && (near(q.low, from) || near(q.high, from)))
	case q.bound == most || q.bound == under || q.bound == below:
		return (to == 0 || q.paired) && (near(q.low, from) || near(q.low, from+1))
	case q.ago:
		return before || (from == to && near(q.low, to))
	case r.Kind == KindJoined && !q.last:
		return before || (from == to && near(q.low, to)) || (lastDays && !q.lasting && q.bound == plainly)
	case q.bound != plainly && r.Negated:
		return to == 0 && after(q.low, from)
	case q.bound != plainly, q.lasting && !q.last && !r.Negated:
		return before || lastDays // "3 gündür sepetinde bekleyen"
	}
	return lastDays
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
