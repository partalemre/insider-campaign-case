package campaign

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Claim is something a text says that has to come from the marketer: a
// discount, a date, a quantity, a condition. The screen underlines it and
// lights the words it rests on.
type Claim struct {
	In string `json:"in"` // "subject" or "body"
	// The words as they stand in the text, and how many letters of the text
	// follow them. Counted from the end, the place is the same whatever name
	// was put into the greeting.
	Words string `json:"words"`
	After int    `json:"after"`
	// The marketer's words it rests on; never empty.
	From []Ground `json:"from"`
	// What Check calls it: Finding.Code.
	code string
}

// Ground is words of the marketer: of the brief (Answer 0), or of an answer,
// counted from 1. Before is how many letters of it stand before them.
type Ground struct {
	Answer int    `json:"answer"`
	Before int    `json:"before"`
	Words  string `json:"words"`
}

// typed is a run of letters without a space, with its place in letters.
// source is where it stands: 0 for the brief, or the number of an answer.
type typed struct {
	source, start, end int
	text               string
}

func typedWords(text string, source int) []typed {
	var all []typed
	letters := []rune(text)
	for i := 0; i < len(letters); {
		if unicode.IsSpace(letters[i]) {
			i++
			continue
		}
		start := i
		for i < len(letters) && !unicode.IsSpace(letters[i]) {
			i++
		}
		all = append(all, typed{source, start, i, string(letters[start:i])})
	}
	return all
}

// Claims is what a text says that rests on words of the marketer, each with
// those words. Nothing here compares a text with a brief: Check does, and is
// asked. A claim is what Check would find if the marketer had written
// nothing, and does not find as things are. What it rests on is the fewest
// of the marketer's words, standing together, with which Check is satisfied.
// So the two never disagree, and a new rule of Check needs nothing here.
//
// What Check finds has no source and is not a claim. What Check does not
// look at is not a claim either: a place without a line is not "correct".
func Claims(plan Plan, brief string, answers []Answer, channel, subject, body string) []Claim {
	claims := []Claim{}
	theirs := typedWords(brief, 0)
	for i, answer := range answers {
		theirs = append(theirs, typedWords(answer.Answer, i+1)...)
	}
	alone := func(visible []typed) []Finding {
		plan, words := onlyWith(plan, brief, answers, visible)
		return Check(plan, words, channel, subject, body)
	}
	has := func(found []Finding, claim Finding) bool {
		return slices.ContainsFunc(found, func(f Finding) bool { return f.key() == claim.key() })
	}
	found := Check(plan, Theirs(brief, answers), channel, subject, body)
	pieces := map[string]string{"subject": subject, "body": body}
	for _, claim := range alone(nil) {
		if claim.Phrase == "" || !slices.Contains([]string{"discount", "promise", "time", "number"}, claim.Code) ||
			slices.ContainsFunc(found, func(f Finding) bool { return f.Phrase == claim.Phrase }) || has(alone(theirs), claim) {
			continue
		}
		// The first words after which Check is satisfied, then without the
		// ones before them that it does not need.
		end := sort.Search(len(theirs), func(n int) bool { return !has(alone(theirs[:n]), claim) })
		start := sort.Search(end, func(n int) bool { return has(alone(theirs[n+1:end]), claim) })
		for in, piece := range pieces {
			for _, at := range placesOf(piece, claim.Phrase) {
				claims = append(claims, claimAt(claim.Code, in, piece, at[0], at[1], theirs[start:end]))
			}
		}
	}
	if offer := slices.IndexFunc(plan.Rules, func(r Rule) bool { return r.Kind == KindOffer }); offer >= 0 {
		for in, piece := range pieces {
			misses := func(rest string) bool {
				subject, body := "", rest
				if in == "subject" {
					subject, body = rest, ""
				}
				return slices.ContainsFunc(Check(plan, Theirs(brief, answers), channel, subject, body), func(f Finding) bool {
					return f.Code == "discount" && f.Phrase == plan.Rules[offer].Text
				})
			}
			claims = wholePromise(claims, plan, offer, answers, theirs, in, piece, func(rest string) bool { return misses(rest) && !misses(piece) })
		}
	}
	// Nothing is lit for words that Check has something against: not for the
	// promise when it says that the promise is written without its condition
	// (it then names the promise, not the words of the text), and not for a
	// claim that a finding stands in.
	claims = slices.DeleteFunc(claims, func(claim Claim) bool {
		return slices.ContainsFunc(found, func(f Finding) bool {
			lostCondition := f.Code == "discount" && slices.ContainsFunc(plan.Rules, func(r Rule) bool { return r.Kind == KindOffer && r.Text == f.Phrase })
			return (lostCondition && claim.code == "discount") || (f.Phrase != "" && len(placesOf(claim.Words, f.Phrase)) > 0)
		})
	})
	// The order in which they are read, whatever order they were found in.
	slices.SortFunc(claims, func(a, b Claim) int {
		if a.In != b.In {
			return strings.Compare(b.In, a.In)
		}
		return b.After + utf8.RuneCountInString(b.Words) - a.After - utf8.RuneCountInString(a.Words)
	})
	return claims
}

// onlyWith is the plan and the marketer's words as if they had written only
// the visible ones: every other letter is a space, so everything keeps its
// place and the parts of the plan are still the brief in pieces. The promise
// of the plan keeps the words of it that are visible and says no percentage:
// a percentage must come from the words.
func onlyWith(plan Plan, brief string, answers []Answer, visible []typed) (Plan, string) {
	hide := func(text string, source int) string {
		letters := []rune(text)
		shown := make([]bool, len(letters))
		for _, one := range visible {
			if one.source == source {
				for i := one.start; i < one.end; i++ {
					shown[i] = true
				}
			}
		}
		for i := range letters {
			if !shown[i] {
				letters[i] = ' '
			}
		}
		return string(letters)
	}
	theirs := hide(brief, 0)
	rest := []rune(theirs)
	parts := make([]Part, len(plan.Parts))
	for i, part := range plan.Parts {
		n := min(utf8.RuneCountInString(part.Text), len(rest))
		parts[i], rest = part, rest[n:]
		parts[i].Text = string([]rune(theirs)[len([]rune(theirs))-len(rest)-n : len([]rune(theirs))-len(rest)])
	}
	for i, answer := range answers {
		theirs += "\n" + hide(answer.Answer, i+1)
	}
	rules := slices.Clone(plan.Rules)
	for i, r := range rules {
		switch r.Kind {
		case KindOffer:
			promise, kept := words(r.Text), []string{}
			for _, one := range visible {
				for _, word := range words(one.text) {
					if slices.Contains(promise, word) {
						kept = append(kept, word)
					}
				}
			}
			rules[i] = Rule{Kind: KindOffer, Text: strings.Join(kept, " ")}
		case KindNoOffer:
			rules[i] = Rule{Kind: KindTopic}
		}
	}
	// With no word about a discount at all, Check has one finding for the
	// whole text and does not say which words it is about.
	return Plan{Parts: parts, Rules: rules}, theirs + "\nindirim"
}

// placesOf is where the words of a finding stand in a text, in letters. A
// finding has them in small letters; a letter stays one letter in lower. A
// place inside a longer word is none.
func placesOf(text, phrase string) [][2]int {
	letters, wanted := []rune(lower(text)), []rune(phrase)
	joined := func(a, b rune) bool {
		return (unicode.IsLetter(a) || unicode.IsDigit(a)) && (unicode.IsLetter(b) || unicode.IsDigit(b))
	}
	var places [][2]int
	for at := 0; at+len(wanted) <= len(letters); at++ {
		end := at + len(wanted)
		if !slices.Equal(letters[at:end], wanted) || (at > 0 && joined(letters[at-1], letters[at])) || (end < len(letters) && joined(letters[end-1], letters[end])) {
			continue
		}
		places = append(places, [2]int{at, end})
	}
	return places
}

func claimAt(code, in, piece string, start, end int, on []typed) Claim {
	letters := []rune(piece)
	return Claim{code: code, In: in, Words: string(letters[start:end]), After: len(letters) - end, From: groundsOf(on)}
}

// groundsOf joins neighbours of one source to one run of words, without the
// marks at its two ends.
func groundsOf(on []typed) []Ground {
	const marks = ".,;:!?\"'()“”‘’…"
	var all []Ground
	for i := 0; i < len(on); {
		last := i
		for last+1 < len(on) && on[last+1].source == on[i].source && on[last+1].start == on[last].end+1 {
			last++
		}
		var said []string
		for _, one := range on[i : last+1] {
			said = append(said, one.text)
		}
		text := strings.Join(said, " ")
		bare := strings.TrimLeft(text, marks)
		before := on[i].start + utf8.RuneCountInString(text) - utf8.RuneCountInString(bare)
		if bare = strings.TrimRight(bare, marks); bare != "" {
			all = append(all, Ground{Answer: on[i].source, Before: before, Words: bare})
		}
		i = last + 1
	}
	return all
}

// wholePromise makes the claims about the promise as long as the promise is
// written: "%30" in "%30 indirim senin" becomes "%30 indirim", resting on
// "%30 indirim" of the brief. Words of its condition that stand elsewhere in
// the text ("hafta içi") are a claim when Check misses them without them;
// they rest on the promise as the marketer wrote it. needs asks that.
func wholePromise(claims []Claim, plan Plan, offer int, answers []Answer, theirs []typed, in, piece string, needs func(rest string) bool) []Claim {
	promise := words(plan.Rules[offer].Text)
	promises := func(one typed) bool {
		its := words(one.text)
		return len(its) > 0 && !slices.ContainsFunc(its, func(word string) bool {
			return !slices.ContainsFunc(promise, func(its string) bool { return saidBy([]string{its}, []string{word}) })
		})
	}
	letters, tokens := []rune(piece), typedWords(piece, 0)
	// A percentage belongs to the promise however the text writes it: "yüzde
	// otuz" for "%30".
	written := func(one typed) bool {
		return promises(one) || slices.ContainsFunc(claims, func(claim Claim) bool {
			to := len(letters) - claim.After
			return claim.code == "discount" && claim.In == in && one.start < to && one.end > to-utf8.RuneCountInString(claim.Words)
		})
	}
	for i := 0; i < len(tokens); i++ {
		if !written(tokens[i]) {
			continue
		}
		first := i
		for i+1 < len(tokens) && written(tokens[i+1]) {
			i++
		}
		start, end := tokens[first].start, tokens[i].end
		for end > start+1 && !unicode.IsLetter(letters[end-1]) && !unicode.IsDigit(letters[end-1]) && letters[end-1] != '%' {
			end--
		}
		// The claims these words are a part of, or beside: they become one.
		var on []typed
		others := claims[:0:0]
		for _, claim := range claims {
			to := len(letters) - claim.After
			from := to - utf8.RuneCountInString(claim.Words)
			if claim.In != in || to <= start || from >= end {
				others = append(others, claim)
				continue
			}
			start, end = min(start, from), max(end, to)
			for _, ground := range claim.From {
				on = append(on, besideToo(theirs, ground, promises)...)
			}
		}
		// The other words of the promise that the text writes here, where the
		// marketer wrote them, in one word or in two.
		if len(on) > 0 {
			here, place := words(string(letters[start:end])), placeOf(plan, offer, answers, theirs)
			for i, one := range place {
				if says := words(one.text); len(says) > 0 && saidBy(here, says) {
					on = append(on, one)
				}
				if i+1 < len(place) && saidBy(here, words(one.text+" "+place[i+1].text)) {
					on = append(on, one, place[i+1])
				}
			}
		}
		if len(on) == 0 {
			rest := string(letters[:start]) + strings.Repeat(" ", end-start) + string(letters[end:])
			if !needs(rest) {
				continue
			}
			on = placeOf(plan, offer, answers, theirs)
			if len(on) == 0 {
				continue
			}
		}
		slices.SortFunc(on, func(a, b typed) int { return (a.source-b.source)*1_000_000 + a.start - b.start })
		claims = append(others, claimAt("discount", in, piece, start, end, slices.Compact(on)))
	}
	return claims
}

// besideToo is the marketer's words of a ground with the words of the promise
// that stand beside them.
func besideToo(theirs []typed, ground Ground, promises func(typed) bool) []typed {
	inside := func(one typed) bool {
		return one.source == ground.Answer && one.end > ground.Before && one.start < ground.Before+utf8.RuneCountInString(ground.Words)
	}
	first := slices.IndexFunc(theirs, inside)
	if first < 0 {
		return nil
	}
	last := first
	for last+1 < len(theirs) && inside(theirs[last+1]) {
		last++
	}
	for first > 0 && theirs[first-1].source == ground.Answer && promises(theirs[first-1]) {
		first--
	}
	for last+1 < len(theirs) && theirs[last+1].source == ground.Answer && promises(theirs[last+1]) {
		last++
	}
	return theirs[first : last+1]
}

// placeOf is where the marketer wrote the promise: the parts of the brief
// tied to its rule, or the answer it came from.
func placeOf(plan Plan, offer int, answers []Answer, theirs []typed) []typed {
	var on []typed
	at := 0
	for _, part := range plan.Parts {
		end := at + utf8.RuneCountInString(part.Text)
		if slices.Contains(part.Rules, offer+1) {
			for _, one := range theirs {
				if one.source == 0 && one.end > at && one.start < end {
					on = append(on, one)
				}
			}
		}
		at = end
	}
	if said := plan.Rules[offer].Answer; said != "" {
		n := slices.IndexFunc(answers, func(a Answer) bool { return strings.Contains(a.Answer, said) })
		for _, one := range theirs {
			if n >= 0 && one.source == n+1 {
				on = append(on, one)
			}
		}
	}
	return on
}

// lost is the words of the marketer's promises, dates and conditions that a
// text had and the text in its place does not: a change of style does not
// take back what was promised.
func lost(before []Claim, subject, body string) []string {
	now := words(subject + "\n" + body)
	var gone []string
	for _, claim := range before {
		for _, word := range words(claim.Words) {
			_, notNumber := strconv.Atoi(word)
			if notNumber != nil && (utf8.RuneCountInString(word) < 4 || slices.Contains(carriesNothing, word)) {
				continue
			}
			if !saidBy(now, []string{word}) && !slices.Contains(gone, claim.Words) {
				gone = append(gone, claim.Words)
			}
		}
	}
	return gone
}
