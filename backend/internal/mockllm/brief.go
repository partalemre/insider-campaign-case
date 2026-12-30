package mockllm

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// plan, rule and question are llm.Plan as JSON. They are repeated here so
// that the mock needs nothing but the standard library.
type plan struct {
	Rules     []rule     `json:"rules"`
	Questions []question `json:"questions"`
}

type rule struct {
	Kind    string   `json:"kind"`
	Event   string   `json:"event"`
	Negated bool     `json:"negated"`
	Days    int      `json:"days"`
	City    string   `json:"city"`
	Phrases []string `json:"phrases"`
}

type question struct {
	Phrase   string `json:"phrase"`
	Question string `json:"question"`
}

// known is every wording the mock understands. The two event groups carry
// the names of the events themselves. "gönder" is known and asks for nothing.
var known = regexp.MustCompile(`(?P<period>Son (?P<days>\d{1,4}) günde)` +
	`|(?P<cart_add>sepetine ürün ekleyip)` +
	`|(?P<purchase>alışveriş yapmayan)` +
	`|(?P<city>(?P<name>\p{L}+)['’][dt][ae]ki kullanıcılara)` +
	`|(?P<topic>%(?P<percent>\d{1,3}) indirim hatırlatması)` +
	`|gönder\.?`)

var patterns = []string{"period", "cart_add", "purchase", "city", "topic"}

// tone is a last sentence that ends in "olsun.".
var tone = regexp.MustCompile(`(?:^|[.!?])\s*([^.!?]*[^.!?\s]\s+olsun\.)\s*$`)

// understand reads a brief by its wording alone. It is not a model and does
// not guess: words that no pattern takes become a question, never a rule.
// It also returns the discount the brief names, "" for none, because the
// texts may promise that much and no more.
func understand(brief string) (p plan, discount string) {
	p = plan{Rules: []rule{}, Questions: []question{}}
	ask := func(phrase, text string) {
		p.Questions = append(p.Questions, question{Phrase: phrase, Question: text})
	}
	leftover := func(words string) {
		words = strings.Trim(words, " \t\r\n.,;:!?")
		if strings.ContainsFunc(words, isWord) {
			ask(words, "“"+words+"” sözünü anlamadım. Ne demek istediğini başka sözlerle yazar mısın?")
		}
	}
	part := func(match []int, group string) string {
		i := 2 * known.SubexpIndex(group)
		if match[i] < 0 {
			return ""
		}
		return brief[match[i]:match[i+1]]
	}
	patternOf := func(match []int) string {
		for _, name := range patterns {
			if part(match, name) != "" {
				return name
			}
		}
		return ""
	}

	// A pattern counts once and only as whole words. A second "Son N günde"
	// would leave open which period is meant, and "gönderme" is not "gönder";
	// both stay among the words that are asked about.
	var found [][]int
	seen := map[string]bool{}
	period, days := "", 0
	for _, match := range known.FindAllStringSubmatchIndex(brief, -1) {
		name := patternOf(match)
		if seen[name] || midWord(brief, match[0]) || midWord(brief, match[1]) {
			continue
		}
		seen[name] = name != ""
		found = append(found, match)
		if name == "period" {
			period = part(match, "period")
			days, _ = strconv.Atoi(part(match, "days"))
		}
	}

	at := 0
	for _, match := range found {
		leftover(brief[at:match[0]])
		at = match[1]
		phrase := brief[match[0]:match[1]]
		switch name := patternOf(match); name {
		case "period":
			// The period belongs to the events. With no event it says nothing.
			if !seen["cart_add"] && !seen["purchase"] {
				leftover(phrase)
			}
		case "cart_add", "purchase":
			if period == "" {
				ask(phrase, "Hangi süre içinde? İstekte gün sayısı yazmıyor.")
				continue
			}
			p.Rules = append(p.Rules, rule{Kind: "event", Event: name, Negated: name == "purchase", Days: days, Phrases: []string{period, phrase}})
		case "city":
			p.Rules = append(p.Rules, rule{Kind: "city", City: part(match, "name"), Phrases: []string{phrase}})
		case "topic":
			discount = part(match, "percent")
			p.Rules = append(p.Rules, rule{Kind: "topic", Phrases: []string{phrase}})
		}
	}

	rest := brief[at:]
	if match := tone.FindStringSubmatchIndex(rest); match != nil {
		leftover(rest[:match[2]])
		p.Rules = append(p.Rules, rule{Kind: "tone", Phrases: []string{rest[match[2]:match[3]]}})
	} else {
		leftover(rest)
	}
	return p, discount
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

// write returns the SMS or the e-mail. The texts are fixed; a discount is
// named only when the brief names one.
func write(channel, discount string) any {
	const look = "Alışverişini tamamlamak için sepetine göz at."
	subject, smsEnd, emailEnd := "Sepetindeki ürünler seni bekliyor", look, look
	if discount != "" {
		subject = "Sepetindeki ürünler için %" + discount + " indirim"
		smsEnd = "Alışverişini tamamlarsan %" + discount + " indirim senin."
		emailEnd = "Alışverişini tamamlarsan %" + discount + " indirim uygulanacak."
	}
	if channel == "sms" {
		return smsText{Body: "Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor. " + smsEnd}
	}
	return emailText{Subject: subject, Body: "Merhaba {{first_name}},\n\nSepetine eklediğin ürünler seni bekliyor. " + emailEnd}
}
