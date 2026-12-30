package campaign

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"campaign/internal/llm"
)

// A placeholder at the end of a text that is still arriving: "{{first_".
var halfPlaceholder = regexp.MustCompile(`\{[^}]*\}?$`)

var placeholder = regexp.MustCompile(`[\s,]*\{\{[^}]*\}\}`)

// Refused says why a text the model wrote is sent back to it, in sentences
// for the model; "" when it is not.
func Refused(plan Plan, channel string, text llm.Text) string {
	var why []string
	if strings.Contains(text.Subject, "{{") {
		why = append(why, "The subject contains a placeholder. The name stands only at the very start of the body.")
	}
	for _, r := range plan.Rules {
		if r.Kind == KindNoOffer && mentionsDiscount(text.Subject+" "+text.Body) {
			why = append(why, "The brief forbids a discount, and the text mentions one. Write it without the word \"indirim\" and without a percentage.")
		}
	}
	return strings.Join(why, "\n")
}

// mentionsDiscount says whether a text speaks of a discount: the word in
// any form, or a percentage.
func mentionsDiscount(text string) bool {
	if percentSign.MatchString(text) {
		return true
	}
	for _, word := range words(text) {
		if strings.HasPrefix(word, "indirim") || word == "yüzde" {
			return true
		}
	}
	return false
}

// withoutName takes a placeholder out of a subject, with the comma that led
// to it, and writes the first letter large again.
func withoutName(subject string) string {
	subject = strings.TrimLeft(placeholder.ReplaceAllString(subject, ""), " ,")
	first, size := utf8.DecodeRuneInString(subject)
	if size == 0 {
		return subject
	}
	if first == 'i' {
		return "İ" + subject[size:]
	}
	return string(unicode.ToUpper(first)) + subject[size:]
}
