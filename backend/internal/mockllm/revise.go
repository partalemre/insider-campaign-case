package mockllm

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// revised is the mock's answer to a wish about a text that is written.
type revised struct {
	About   string `json:"about"`
	Subject string `json:"subject,omitempty"`
	Body    string `json:"body"`
}

// The line of the system prompt that tells a revision from a first text.
const reviseLine = "\nTask: revise\n"

var (
	wishTag = regexp.MustCompile(`(?s)\A<wish-[a-z0-9]+>\n(.*)\n</wish-[a-z0-9]+>\z`)
	// The few wishes about the style that the mock knows. A wish it does not
	// know is said to be unclear, and the text stays.
	shorterWish = folded(`\b(kısa|kısalt\p{L}*|özet\p{L}*)\b`)
	warmerWish  = folded(`\b(samimi|sıcak|içten)\b`)
	formalWish  = folded(`\b(resmi|resmî|ciddi|kurumsal)\b`)
	// What a wish is about when it is not the style.
	aboutOffer    = folded(`%|\b(indirim|yüzde|kupon|hediye|bedava|ücretsiz|kampanya)\p{L}*`)
	aboutAudience = folded(`\b(kitle|herkes|kadın|erkek|şehir|müşteri|kişi)\p{L}*|\p{L}+(lara|lere)\b`)
	aboutChannel  = folded(`\b(sms|e-?posta|e-?mail|mail|kanal)\p{L}*`)
	aboutAddress  = folded(`\b(siz|sen)( diye)?\b`)
	sentence      = regexp.MustCompile(`[^.!?\n]+[.!?]*[ \n]*|\n+`)
	// What a shorter text can do without: a sentence that names no promise.
	keeps = folded(`%|\d|\b(indirim|yüzde|ücretsiz|bedava|hediye|kadar|özel)\p{L}*`)
)

// The greeting is one word: the check lets the name stand after no more.
var (
	warmer = strings.NewReplacer("Merhaba", "Selam", "İyi alışverişler dileriz.", "Görüşmek üzere!", "İyi alışverişler!", "Görüşmek üzere!", "bekliyor.", "bekliyor!", "beklemektedir.", "bekliyor!")
	formal = strings.NewReplacer("Selam", "Merhaba", "bekliyor.", "beklemektedir.", "bekliyor!", "beklemektedir.", "İyi alışverişler!", "İyi alışverişler dileriz.", "Görüşmek üzere!", "İyi alışverişler dileriz.", "!", ".")
)

// revise answers a wish: the text is the answer of the model that stands
// before the wish. What it does with the text is fixed, as the mock's texts
// are, and only the words the wish is about change.
func revise(channel string, req request) revised {
	wish, text := "", emailText{}
	for i, message := range req.Messages {
		if said := wishTag.FindStringSubmatch(string(message.Content)); said != nil && message.Role == "user" && i > 0 {
			wish = flat(said[1])
			json.Unmarshal([]byte(req.Messages[i-1].Content), &text)
		}
	}
	for _, other := range []struct {
		pattern *regexp.Regexp
		about   string
	}{{aboutOffer, "offer"}, {aboutChannel, "channel"}, {aboutAudience, "audience"}, {aboutAddress, "address"}} {
		if other.pattern.MatchString(wish) {
			return revised{About: other.about}
		}
	}
	known := false
	if shorterWish.MatchString(wish) {
		known, text.Body = true, shortened(text.Body)
	}
	if warmerWish.MatchString(wish) {
		known, text.Subject, text.Body = true, warmer.Replace(text.Subject), warmer.Replace(text.Body)
	} else if formalWish.MatchString(wish) {
		known, text.Subject, text.Body = true, formal.Replace(text.Subject), formal.Replace(text.Body)
	}
	if !known {
		return revised{About: "unclear"}
	}
	// Other words may be longer ones; an SMS that no longer fits says less.
	if channel == "sms" && utf8.RuneCountInString(text.Body) > smsRoom {
		text.Body = shortened(text.Body)
	}
	return revised{About: "style", Subject: text.Subject, Body: text.Body}
}

// shortened leaves out the last sentence that names no promise, as long as
// something besides the greeting stays.
func shortened(body string) string {
	all := sentence.FindAllString(body, -1)
	said := 0
	for _, one := range all {
		if strings.TrimSpace(one) != "" && !strings.HasSuffix(strings.TrimSpace(one), ",") {
			said++
		}
	}
	for i := len(all) - 1; i >= 0 && said > 1; i-- {
		if bare := strings.TrimSpace(all[i]); bare != "" && !strings.Contains(bare, "{{") && !keeps.MatchString(flat(bare)) {
			return strings.TrimSpace(strings.Join(slices.Delete(all, i, i+1), ""))
		}
	}
	return body
}
