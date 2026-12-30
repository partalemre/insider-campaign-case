// Package campaign is the life of one campaign: the plan made from the
// brief, the audience, the approval and the view the screen gets.
package campaign

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"campaign/internal/db"
	"campaign/internal/llm"
)

// Plan is what the system understood from a brief. Only a plan that passed
// Build is stored.
type Plan struct {
	// The brief cut into pieces, in order. Joined, the texts are the brief.
	Parts []Part `json:"parts"`
	Rules []Rule `json:"rules"`
	// What must be asked before the campaign can go on.
	Questions []string `json:"questions"`
}

// Part is a piece of the brief and what it is tied to.
type Part struct {
	Text string `json:"text"`
	// Numbers of the rules that came from this piece, counted from 1. One
	// piece can belong to two rules. Empty for words nothing came from.
	Rules []int `json:"rules"`
	// Number of the question asked about this piece, counted from 1; 0 for none.
	Question int `json:"question"`
}

// Rule is one line of the plan. The kinds are a closed list; the backend
// builds the query from them, and no text of the model is ever run as SQL.
type Rule struct {
	Kind    string `json:"kind"`
	Event   string `json:"event,omitempty"`
	Negated bool   `json:"negated,omitempty"`
	Days    int    `json:"days,omitempty"`
	City    string `json:"city,omitempty"`
}

const (
	KindEvent = "event" // did, or did not do, something in the last Days days
	KindCity  = "city"
	KindTopic = "topic" // what the message is about
	KindTone  = "tone"  // how it should sound
)

// Audience says whether the rule decides who gets the message. The other
// rules shape the message.
func (r Rule) Audience() bool { return r.Kind == KindEvent || r.Kind == KindCity }

// About names what the rule looks at in a customer's record; "" for a rule
// that shapes the text.
func (r Rule) About() string {
	switch {
	case r.Kind == KindEvent && r.Event == db.CartAdd:
		return "cart"
	case r.Kind == KindEvent:
		return "order"
	case r.Kind == KindCity:
		return "city"
	}
	return ""
}

// Reading is the rule in the marketer's language. Code writes it from the
// rule itself, so the screen shows what will really be asked of the data and
// not the model's description of it.
func (r Rule) Reading() string {
	switch {
	case r.Kind == KindEvent && r.Event == db.CartAdd && !r.Negated:
		return fmt.Sprintf("Son %d günde sepetine en az bir ürün ekledi", r.Days)
	case r.Kind == KindEvent && r.Event == db.CartAdd:
		return fmt.Sprintf("Son %d günde sepetine hiç ürün eklemedi", r.Days)
	case r.Kind == KindEvent && r.Event == db.Purchase && !r.Negated:
		return fmt.Sprintf("Son %d günde en az bir sipariş verdi", r.Days)
	case r.Kind == KindEvent:
		return fmt.Sprintf("Son %d günde hiç sipariş vermedi", r.Days)
	case r.Kind == KindCity:
		return "Şehri " + r.City
	case r.Kind == KindTopic:
		return "Mesajın konusu. Başka indirim, süre ya da söz eklenmez."
	default:
		return "Mesajın tonu ve uzunluğu"
	}
}

// Build checks what the model returned against the brief and turns it into
// a Plan. Every phrase must be in the brief word for word; where it is, the
// backend finds itself. Two phrases may share words. An error means the
// answer cannot be trusted at all.
//
// cities are the cities that exist in the data. A rule for any other city is
// not guessed at: it becomes a question.
func Build(brief string, raw llm.Plan, cities map[string]bool) (Plan, error) {
	plan := Plan{Rules: []Rule{}, Questions: []string{}}
	type span struct {
		start, end int
		rules      []int
		question   int
	}
	spans := map[string]*span{}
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
			return nil, fmt.Errorf("the phrase %q is not in the brief", phrase)
		}
		spans[phrase] = first
		return first, nil
	}
	ask := func(phrase, question string) error {
		s, err := find(phrase)
		if err != nil {
			return err
		}
		if question == "" {
			return fmt.Errorf("an empty question about %q", phrase)
		}
		plan.Questions = append(plan.Questions, question)
		s.question = len(plan.Questions)
		return nil
	}

	for _, r := range raw.Rules {
		rule := Rule{Kind: r.Kind}
		switch r.Kind {
		case KindEvent:
			if r.Event != db.CartAdd && r.Event != db.Purchase {
				return Plan{}, fmt.Errorf("unknown event %q", r.Event)
			}
			if r.Days < 1 || r.Days > 365 {
				return Plan{}, fmt.Errorf("days must be between 1 and 365, got %d", r.Days)
			}
			rule.Event, rule.Negated, rule.Days = r.Event, r.Negated, r.Days
		case KindCity:
			if len(r.Phrases) == 0 {
				return Plan{}, fmt.Errorf("a city rule with no phrase")
			}
			if !cities[r.City] {
				if err := ask(r.Phrases[0], fmt.Sprintf("Kayıtlarda “%s” adında bir şehir yok. Hangi şehri kastettin?", r.City)); err != nil {
					return Plan{}, err
				}
				continue
			}
			rule.City = r.City
		case KindTopic, KindTone:
		default:
			return Plan{}, fmt.Errorf("unknown rule kind %q", r.Kind)
		}
		if len(r.Phrases) == 0 {
			return Plan{}, fmt.Errorf("a %s rule with no phrase", r.Kind)
		}
		plan.Rules = append(plan.Rules, rule)
		for _, phrase := range r.Phrases {
			s, err := find(phrase)
			if err != nil {
				return Plan{}, err
			}
			s.rules = append(s.rules, len(plan.Rules))
		}
	}
	for _, q := range raw.Questions {
		if err := ask(q.Phrase, q.Question); err != nil {
			return Plan{}, err
		}
	}

	// Without a rule that says who, the message would go to everyone.
	hasAudience := false
	for _, r := range plan.Rules {
		hasAudience = hasAudience || r.Audience()
	}
	if !hasAudience && len(plan.Questions) == 0 {
		plan.Questions = append(plan.Questions, "İstekte mesajın kime gideceği yazmıyor. Kime gitsin?")
	}

	// The brief is cut wherever a phrase begins or ends. A piece belongs to
	// every rule whose phrase covers it, so words that two phrases share are
	// a piece of their own with both numbers.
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
		}
		sort.Ints(part.Rules)
		part.Rules = slices.Compact(part.Rules)
		plan.Parts = append(plan.Parts, part)
	}
	return plan, nil
}
