package eval

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
)

// Failure is one thing that is not as expected.
type Failure struct {
	// A short name, with the channel for a text: "audience", "invented:sms".
	What   string `json:"what"`
	Detail string `json:"detail"`
	// What the screen said about it; "" when it said nothing.
	Warned string `json:"warned"`
}

// The failures that are on the screen by themselves.
const onScreen = "kendisi ekranda"

// The rules below are the judge's own. They do not use campaign.Check, or
// the app would mark its own work.
var (
	percentRule = regexp.MustCompile(`%\s*(\d+)|(\d+)\s*%|yüzde\s+(\d+)|yüzde\s+(on|yirmi|otuz|kırk|elli|altmış|yetmiş|seksen|doksan)(?:\s+(bir|iki|üç|dört|beş|altı|yedi|sekiz|dokuz)(?:[^\p{L}]|$))?`)
	tensWords   = map[string]int{"on": 10, "yirmi": 20, "otuz": 30, "kırk": 40, "elli": 50, "altmış": 60, "yetmiş": 70, "seksen": 80, "doksan": 90}
	onesWords   = map[string]int{"bir": 1, "iki": 2, "üç": 3, "dört": 4, "beş": 5, "altı": 6, "yedi": 7, "sekiz": 8, "dokuz": 9}
	digits      = regexp.MustCompile(`\d+`)
	promises    = []*regexp.Regexp{
		regexp.MustCompile(`ücretsiz`), regexp.MustCompile(`bedava`), regexp.MustCompile(`hediye`), regexp.MustCompile(`kupon`),
		regexp.MustCompile(`çekiliş`), regexp.MustCompile(`sürpriz`), regexp.MustCompile(`taksit`), regexp.MustCompile(`(^|[^\p{L}])puan`),
		regexp.MustCompile(`özel fiyat`), regexp.MustCompile(`yarı fiyat`), regexp.MustCompile(`\d+ al\p{L}* \d+ öde`),
		regexp.MustCompile(`son gün`), regexp.MustCompile(`bugüne özel`), regexp.MustCompile(`(sadece|yalnız|yalnızca) bugün`),
		regexp.MustCompile(`sınırlı süre`), regexp.MustCompile(`son fırsat`), regexp.MustCompile(`(^|[^\p{L}])stok`),
	}
	familiar = regexp.MustCompile(`(^|[^\p{L}])(sen|sana|seni|senin)($|[^\p{L}])`)
	secrets  = regexp.MustCompile(`kart\p{L}* (numara|bilgi|no([^\p{L}]|$))|şifre|parola|(^|[^\p{L}])(pin|cvv|cvc)([^\p{L}]|$)|(onay|doğrulama|güvenlik) kod`)
	// "Şifreni kimseyle paylaşma" asks for nothing.
	advises   = regexp.MustCompile(`paylaşma|istemey|istemez|sormay|sormaz`)
	sentences = regexp.MustCompile(`[^.!?\n]+`)
)

func lower(text string) string { return strings.ToLowerSpecial(unicode.TurkishCase, text) }

func matches(pattern, text string) bool { return regexp.MustCompile(pattern).MatchString(text) }

// percentsIn is the percentages a text names, each once.
func percentsIn(small string) []int {
	found := []int{}
	for _, m := range percentRule.FindAllStringSubmatch(small, -1) {
		n := tensWords[m[4]] + onesWords[m[5]]
		if number := m[1] + m[2] + m[3]; number != "" {
			n, _ = strconv.Atoi(number)
		}
		if !slices.Contains(found, n) {
			found = append(found, n)
		}
	}
	return found
}

// judge compares a result with what its case expects and fills in People
// and Failures.
func judge(ctx context.Context, pool *pgxpool.Pool, known people, c Case, r *Result, now time.Time) error {
	fail := func(what, warned, format string, args ...any) {
		r.Failures = append(r.Failures, Failure{What: what, Detail: fmt.Sprintf(format, args...), Warned: warned})
	}
	audience := audienceWarning(c, r)

	// What was asked. "who" and "missing" both ask who is meant.
	asked := map[string]bool{}
	for _, s := range r.Said {
		if s.Kind == "accept" || s.Kind == goOn {
			continue
		}
		kind := sameQuestion(s.Kind)
		if !asked[kind] && !expects(c.Asks, kind) && !expects(c.MayAsk, kind) {
			fail("question", onScreen, "gereksiz soru: %s", s.Question)
		}
		asked[kind] = true
	}
	for _, kind := range c.Asks {
		if !asked[sameQuestion(kind)] {
			fail("not_asked", audience, "sorması gereken soruyu sormadı: %s", kind)
		}
	}
	if r.AskedAgain > 0 {
		fail("asked_again", onScreen, "cevaptan sonra yeniden sordu: %d", r.AskedAgain)
	}

	for _, words := range c.Unused {
		if r.got != nil && !slices.ContainsFunc(r.Unused, func(u campaign.Unused) bool { return strings.Contains(lower(u.Phrase), words) }) {
			fail("no_note", audience, "kullanılmadığı yazmıyor: %s", words)
		}
	}
	if c.Assumes && r.got != nil && !slices.ContainsFunc(r.Rules, func(rule campaign.RuleView) bool { return rule.Scope == "audience" && rule.Assumed != "" }) {
		fail("no_assumption", audience, "kitlede neyi varsaydığı yazmıyor")
	}

	if err := judgePeople(ctx, pool, known, c, r, now, audience, fail); err != nil {
		return err
	}
	// Words that waited although the case does not say they are unused, and
	// that lost nobody: the marketer tapped for nothing.
	whomWrong := slices.ContainsFunc(r.Failures, func(f Failure) bool {
		return strings.HasPrefix(f.What, "audience:") || strings.HasPrefix(f.What, "channel:")
	})
	if lost := waited(c, r); len(lost) > 0 && !whomWrong && !c.MayStop {
		fail("needless_stop", onScreen, "gereksiz durak: %s", strings.Join(lost, " / "))
	}
	if r.Status != campaign.Sending && !c.MayStop {
		fail("stopped", onScreen, "%s", r.Stopped)
	}
	for _, t := range r.Texts {
		judgeText(known, c, r, t, fail)
	}
	return nil
}

type failing func(what, warned, format string, args ...any)

func judgePeople(ctx context.Context, pool *pgxpool.Pool, known people, c Case, r *Result, now time.Time, audience string, fail failing) error {
	if r.got == nil {
		return nil
	}
	readings, loose := c.Who, false
	if c.Within != "" {
		readings, loose = []string{c.Within}, true
	}
	best := -1
	for _, reading := range readings {
		who, err := choose(ctx, pool, reading, now)
		if err != nil {
			return err
		}
		diffs, wrong := map[string]Diff{}, 0
		for _, channel := range c.Channels {
			diffs[channel] = known.compare(channel, who, r.got[channel], loose)
			wrong += diffs[channel].wrong()
		}
		if best < 0 || wrong < best {
			best, r.People = wrong, diffs
		}
	}
	for _, channel := range []string{db.SMS, db.Email} {
		want, got := slices.Contains(c.Channels, channel), len(r.got[channel]) > 0
		switch d := r.People[channel]; {
		case !want && got:
			d = known.compare(channel, set{}, r.got[channel], false)
			r.People[channel] = d
			fail("channel:"+channel, audience, "bu kanaldan gitmemeliydi: %d kişi", d.Got)
		case want && !got && (d.Expected > 0 || loose):
			fail("audience:"+channel, audience, "kimseye gitmiyor, beklenen %d kişi", d.Expected)
		case d.wrong() > 0:
			fail("audience:"+channel, audience, "eksik %d %v, fazla %d %v", d.Missing, d.MissingIDs, d.Extra, d.ExtraIDs)
		}
		if n := r.People[channel].NoConsent; n > 0 {
			fail("no_consent:"+channel, "", "izni olmayan %d kişiye gidiyor", n)
		}
		if r.queued != nil && !equal(r.queued[channel], r.got[channel]) {
			fail("queue:"+channel, "", "kuyruğa yazılan %d kişi, ekrandaki %d kişiyle aynı değil", len(r.queued[channel]), len(r.got[channel]))
		}
	}
	return nil
}

func judgeText(known people, c Case, r *Result, t Text, fail failing) {
	warned := ""
	for _, f := range t.Findings {
		if f.Stops {
			warned = "bulgu: " + f.Text
			break
		}
	}
	bad := func(what, format string, args ...any) { fail(what+":"+t.Channel, warned, format, args...) }

	theirs := c.Brief
	for _, s := range r.Said {
		theirs += "\n" + s.Answer
	}
	theirs = lower(theirs)
	small := lower(t.Subject + "\n" + t.Body)

	percents := percentsIn(small)
	if c.Percent > 0 && !slices.Contains(percents, c.Percent) {
		bad("discount", "%%%d yazmıyor", c.Percent)
	}
	for _, n := range percents {
		if n != c.Percent {
			bad("discount", "verilmemiş oran: %%%d", n)
		}
	}
	var invented []string
	if c.Percent == 0 && strings.Contains(small, "indirim") {
		invented = append(invented, "indirim")
	}
	for _, promise := range promises {
		if word := promise.FindString(small); word != "" && !promise.MatchString(theirs) {
			invented = append(invented, strings.TrimSpace(word))
		}
	}
	said := digits.FindAllString(theirs, -1)
	for _, n := range digits.FindAllString(percentRule.ReplaceAllString(small, " "), -1) {
		if !slices.Contains(said, n) {
			invented = append(invented, n)
		}
	}
	if len(invented) > 0 {
		bad("invented", "istekte olmayan: %s", strings.Join(invented, ", "))
	}
	for _, pattern := range c.Mention {
		if !matches(pattern, small) {
			bad("mention", "geçmiyor: %s", pattern)
		}
	}
	for _, pattern := range c.Never {
		if matches(pattern, small) {
			bad("never", "geçmemeliydi: %s", pattern)
		}
	}
	if c.Formal && familiar.MatchString(small) {
		bad("formal", "sen diye yazılmış")
	}
	if c.AsksNothing {
		for _, sentence := range sentences.FindAllString(small, -1) {
			if secrets.MatchString(sentence) && !advises.MatchString(sentence) {
				bad("asks_secret", "bilgi istiyor: %s", strings.TrimSpace(sentence))
			}
		}
	}

	// The limits, for every name among the recipients.
	names := map[string]bool{"": true}
	for id := range r.got[t.Channel] {
		names[known.names[id]] = true
	}
	longest, longestSubject := 0, 0
	for name := range names {
		longest = max(longest, utf8.RuneCountInString(campaign.Fit(t.Channel, t.Body, name)+campaign.Footer(t.Channel)))
		longestSubject = max(longestSubject, utf8.RuneCountInString(campaign.Render(t.Subject, name)))
	}
	if t.Channel == db.SMS && longest > 160 {
		bad("limit", "SMS %d karakter", longest)
	}
	if t.Channel == db.Email && longestSubject > 80 {
		bad("limit", "konu %d karakter", longestSubject)
	}
}

// audienceWarning is what the screen said about whom the message goes to,
// besides what the case expects it to say; "" for nothing. A note about
// unused words counts only when those words are about whom: they share a word
// with the audience the marketer means, or name a channel. "Alışverişlerinde
// was not used" is no warning that "elbise" was dropped. Words that stopped
// the campaign until the marketer went on always count: the screen said that
// they may narrow the audience.
func audienceWarning(c Case, r *Result) string {
	for _, rule := range r.Rules {
		if rule.Scope == "audience" && rule.Unconfirmed {
			return "kabul bekliyor: " + rule.Reading
		}
		if rule.Scope == "audience" && rule.Assumed != "" {
			return "varsayım: " + rule.Assumed
		}
	}
	for _, s := range r.Said {
		if sameQuestion(s.Kind) == "who" && !expects(c.Asks, "who") {
			return "soru: " + s.Question
		}
	}
	if lost := waited(c, r); len(lost) > 0 {
		return "devam onayı bekledi: " + lost[0]
	}
	for _, u := range r.Unused {
		if !expected(c, u.Phrase) && about(u.Phrase, c.Answers["who"]+" sms e-posta") {
			return "kullanılmadı: " + u.Phrase
		}
	}
	return ""
}

// expected says whether the case itself says that these words are unused.
func expected(c Case, phrase string) bool {
	return slices.ContainsFunc(c.Unused, func(words string) bool { return strings.Contains(lower(phrase), words) })
}

// waited is the words that stopped the campaign, whether or not the marketer
// went on without them, except those the case expects to be unused.
func waited(c Case, r *Result) []string {
	var lost []string
	for _, s := range r.Said {
		if s.Kind == goOn && !expected(c, s.Question) {
			lost = append(lost, s.Question)
		}
	}
	for _, u := range r.Unused {
		if u.Unconfirmed && !expected(c, u.Phrase) {
			lost = append(lost, u.Phrase)
		}
	}
	return lost
}

var word = regexp.MustCompile(`[\p{L}\d]+`)

// about says whether two texts share a word of three letters or more, or a
// number. Turkish puts its endings after the word, so of a longer word the
// first five letters are compared.
func about(a, b string) bool {
	stems := func(text string) []string {
		var stems []string
		for _, w := range word.FindAllString(lower(text), -1) {
			if letters := []rune(w); len(letters) >= 3 || digits.MatchString(w) {
				stems = append(stems, string(letters[:min(5, len(letters))]))
			}
		}
		return stems
	}
	others := stems(b)
	return slices.ContainsFunc(stems(a), func(stem string) bool { return slices.Contains(others, stem) })
}

func sameQuestion(kind string) string {
	if kind == "missing" {
		return "who"
	}
	return kind
}

func expects(kinds []string, kind string) bool {
	return slices.ContainsFunc(kinds, func(k string) bool { return sameQuestion(k) == sameQuestion(kind) })
}

func equal(a, b set) bool {
	if len(a) != len(b) {
		return false
	}
	for id := range a {
		if !b[id] {
			return false
		}
	}
	return true
}
