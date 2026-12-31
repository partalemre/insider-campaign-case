package campaign

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"campaign/internal/db"
)

// The limits of a message, in characters, as the recipient gets it: with
// the name filled in and the way out that code adds.
const (
	SMSLimit     = 160
	SubjectLimit = 80
	EmailLimit   = 1500
	// The room kept for the name when a text is checked. A longer name is
	// shortened when the message would not fit (Fit).
	NameRoom = 18
	// A name longer than this is a broken record and is treated as no name.
	LongestName = 40
)

// Footer is the way out of the list. Every commercial message must have one,
// so code adds it and the model never writes it. The number and the address
// are made up: this is a demo, nobody answers them.
func Footer(channel string) string {
	if channel == db.SMS {
		return "\nRet için RET yaz 0000'a gönder."
	}
	return "\n\nBu mesajları almak istemiyorum: https://magaza.example/ayril"
}

// Fit puts the name into the body of a message so that the body and the
// footer stay within the channel's limit. A name that would not fit loses
// its last words, never a part of a word ("Muhammed Abdurrahman" becomes
// "Muhammed"); a single word that does not fit, and a name longer than
// LongestName, is no name. Fit is the only way a name gets into a body: the
// worker sends with it and the views show with it.
func Fit(channel, body, firstName string) string {
	limit := SMSLimit
	if channel == db.Email {
		limit = EmailLimit
	}
	names := strings.Fields(firstName)
	if utf8.RuneCountInString(firstName) > LongestName {
		names = nil
	}
	for {
		fitted := Render(body, strings.Join(names, " "))
		if len(names) == 0 || utf8.RuneCountInString(fitted+Footer(channel)) <= limit {
			return fitted
		}
		names = names[:len(names)-1]
	}
}

// A placeholder at the end of a text that is still arriving: "{{first_".
var halfPlaceholder = regexp.MustCompile(`\{[^}]*\}?$`)

var placeholder = regexp.MustCompile(`[\s,]*\{\{[^}]*\}\}`)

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

// Finding is one thing that is wrong, or may be wrong, with a text.
//
// A hard finding never passes: the campaign cannot be approved until the
// text is changed. Any other finding is something the marketer may know
// better (a date the brief did not name): in a text the model wrote it
// stops the approval until the marketer accepts it; in a text the marketer
// wrote it is only shown.
type Finding struct {
	Code string `json:"code"`
	// The words of the text it is about; "" when it is about the whole text.
	Phrase string `json:"phrase"`
	// What is wrong, in a sentence for the marketer.
	Text string `json:"text"`
	Hard bool   `json:"hard"`
	// The marketer accepted it for this text.
	Accepted bool `json:"accepted"`
	// Whether it stands between the campaign and its approval.
	Stops bool `json:"stops"`
	// The same in a sentence for the model, when the text goes back to it.
	forModel string
}

// key names a finding for the list of what was accepted.
func (f Finding) key() string { return f.Code + "|" + f.Phrase }

var (
	link = regexp.MustCompile(`(?i)(https?://|www\.)\S+|[\p{L}0-9-]+\.(com|net|org|tr|io|ly|app|shop|store|link)\b(/\S*)?|[\p{L}0-9-]+\.[a-z]{2,6}/\S+`)
	// Any other name with a dot and an ending: "magaza.dev". The ending is in
	// small letters, unless all of it is large, and no Turkish letter follows
	// it: "geldi.Yeni" is a forgotten space.
	domain = regexp.MustCompile(`((?:[\p{L}0-9-]+\.)*[\p{L}0-9-]*\p{L}[\p{L}0-9-]*\.[a-z]{2,}|[A-Z0-9-]*[A-Z][A-Z0-9-]*\.[A-Z]{2,})(?:$|[^\p{L}0-9])`)
	// Digits with whatever stands between them: a phone number when there
	// are ten or more of them and it is not a date. Or a 444 number.
	phone = regexp.MustCompile(`\+?\d[\d ().-]{8,}\d|\b444 ?\d ?\d{3}\b`)
	dated = regexp.MustCompile(`^\d{1,2}[./]\d{1,2}[./]\d{2,4}`)
	// A percentage as a text may write it: "%30", "30%", "yüzde 30", "yüzde otuz".
	percentage = regexp.MustCompile(`%\s?(\d{1,3})|(\d{1,3})\s?%|yüzde\s+(\d{1,3})|yüzde\s+(\p{L}+)(?:\s+(\p{L}+))?`)
	html       = regexp.MustCompile(`<[a-zA-Z/!][^>]*>|&(nbsp|amp|lt|gt|quot|#\d+);`)
	variable   = regexp.MustCompile(`\{\{[^}]*\}\}|[{}]|\[[^\]]*\]|%[sd]\b`)
	secret     = regexp.MustCompile(`(kredi )?kart\p{L}* (numara|bilgi)\p{L}*|\bcvv\b|\bcvc\b|şifre\p{L}*|parola\p{L}*|(onay|doğrulama|güvenlik) kod\p{L}*|kimlik (numara|no)\p{L}*|(^|[^\p{L}])[ıi]ban\p{L}*`)
	// "If you do not want these messages": a way out of the model's own beside
	// the one that Footer adds. Its other wordings are not looked for.
	wayOut = regexp.MustCompile(`(?:mesaj|sms|e-?posta)\p{L}*(?: \p{L}+)? almak istem\p{L}*`)
	// "The password of the season" in a slogan. The word itself in any other
	// form ("şifreni", "şifresini"), or of anything else, is asked for.
	slogan   = regexp.MustCompile(`(sezon|stil|tarz|moda|şıklı[kğ])\p{L}* (şifresi|parolası)($|[^\p{L}])`)
	promised = regexp.MustCompile(`yarı fiyat\p{L}*|yarı yarıya|bedava\p{L}*|ücretsiz\p{L}*|hediye\p{L}*|kupon\p{L}*|\p{L}+ alana \p{L}+|\d+ al\p{L}* \d+ öde\p{L}*|taksit\p{L}*|para iade\p{L}*`)
	// Half the price, however it is said, and the end of something.
	halved = regexp.MustCompile(`yarı fiyat\p{L}*|yarı yarıya|yarıya (düş|in)\p{L}*|fiyat[^.!?\n]* yarı(ya|sın)\p{L}*`)
	// "Keyfini sonuna kadar çıkar", "kapına kadar": no time at all.
	noDeadline = regexp.MustCompile(`^(sonuna|kapın\p{L}*|evin\p{L}*|şimdiye|buraya) kadar$`)
	itEnds     = regexp.MustCompile(`bit(er|iyor|ecek|mek üzere)\p{L}*|son[au] er\p{L}*`)
	namesAnEnd = regexp.MustCompile(`bit|son[au] er|son gün|sonu|kadar|sürecek|süre|boyunca`)
	months     = `ocak|şubat|mart|nisan|mayıs|haziran|temmuz|ağustos|eylül|ekim|kasım|aralık`
	weekdays   = `pazartesi|salı|çarşamba|perşembe|cuma|cumartesi|pazar`
	timeWords  = regexp.MustCompile(`(sadece |yalnız |yalnızca )?bugün\p{L}* (özel|geçerli|son|kadar|bitiyor)\p{L}*|son (gün|saat|fırsat|şans)\p{L}*|yarın\p{L}*( kadar)?|bu (hafta|ay|akşam|gece)\p{L}*( sonu\p{L}*)?( kadar| özel| boyunca)?|hafta sonu\p{L}* (kadar|özel|boyunca)|(ay|yıl|sezon|hafta) sonuna kadar|gece yarısı\p{L}*( kadar)?` +
		`|\d+ (saat|gün|hafta|ay)\p{L}*( içinde| boyunca| süreyle| geçerli| kaldı)?|\b[0-3]?\d[./](0?[1-9]|1[0-2])([./]\d{2,4})?\b( tarihine kadar)?|\d{1,2} (` + months + `)\p{L}*|(` + weekdays + `)\p{L}* (kadar|(günü|akşamı)\p{L}*( kadar)?)|((` + months + `)\p{L}* )?\p{L}{2,}[ae] kadar|(kısa|sınırlı) (bir )?sür\p{L}*|süre(si)? dol\p{L}*`)
	weekday = regexp.MustCompile(`^(` + weekdays + `)(y?[ae]|y?[ıi]|[dt][ae]n?|n?[ıi]n|l[ae]r\p{L}*)?$`)
	scarce  = regexp.MustCompile(`ilk \d+ (kişi|sipariş|müşteri|alışveriş)\p{L}*|\d+ (adet|ürün|kişi|parça)\p{L}*|sınırlı (sayıda|stok\p{L}*|adet\p{L}*)|stok\p{L}* (sınırlı|tüken\p{L}*|bit\p{L}*)\p{L}*|tükenmeden|bitmeden|son \d+ (ürün|adet)\p{L}*`)
	// "Uzun zamandır" watches only with what the customer did not do after it:
	// "uzun zamandır aklında olan ürün" says nothing about them.
	notDone  = `( \p{L}+){0,2} \p{L}*(m[ae]d[ıi]|m[ıiuü]yor|m[ae]m[ıi]ş|yok)\p{L}*`
	watching = regexp.MustCompile(`\d+ (gün|hafta|ay|yıl)(d[ıiuü]r|lard[ıi]r|lerdir)\p{L}*|((gün|hafta|ay|yıl)(lardır|lerdir)|uzun (zaman|süre)d[ıi]r|bir süredir)` + notDone + `|alışveriş yapma[dm]\p{L}*|sipariş verme[dm]\p{L}*|(son|geçen) (alışveriş|sipariş|ziyaret)\p{L}* (\p{L}+ )?(beri|bu yana)|fark ettik|gördük ki|kayıtlarımız\p{L}*|verilerimiz\p{L}*|en (çok|fazla) (alışveriş yapan|harcayan|sipariş veren)\p{L}*|ilk \d+ müşteri\p{L}*|seçildi\p{L}*|seçtik\p{L}*`)
	// How the customer is addressed: "sen" or "siz".
	sayingSiz = regexp.MustCompile(`(^|[^\p{L}])(siz|sizi|size|sizin|sizde|sizden|sizler\p{L}*|\p{L}{3,}(ınız|iniz|unuz|ünüz)\p{L}*)($|[^\p{L}])`)
	sayingSen = regexp.MustCompile(`(^|[^\p{L}])(sen|seni|sana|senin|sende|senden)($|[^\p{L}])`)
	formal    = regexp.MustCompile(`resm[iî]|kurumsal|siz diye|sizli`)
)

// lower writes a text in small letters, as Turkish does it.
func lower(text string) string {
	return strings.ToLower(strings.NewReplacer("İ", "i", "I", "ı").Replace(text))
}

// Address is how a campaign speaks to the customer: "siz" when the
// marketer's words ask for a formal text, otherwise "sen". Code decides it
// once, so that the SMS and the e-mail speak the same way.
func Address(theirs string) string {
	if formal.MatchString(lower(theirs)) {
		return "siz"
	}
	return "sen"
}

// saidBy says whether the marketer's words have the phrase in them, word
// after word. A word may carry another ending ("günlük" is "gün"), a number
// is the same number, "bedava" is "ücretsiz", and where the space falls does
// not matter: "haftasonuna" is "hafta sonuna", whoever wrote it in one word.
func saidBy(theirs, phrase []string) bool {
	same := func(a, b string) bool {
		a, b = strings.Replace(a, "bedava", "ücretsiz", 1), strings.Replace(b, "bedava", "ücretsiz", 1)
		_, errA := strconv.Atoi(a)
		_, errB := strconv.Atoi(b)
		if errA == nil || errB == nil {
			return a == b
		}
		return a == b || (len(a) >= 3 && strings.HasPrefix(b, a)) || (len(b) >= 3 && strings.HasPrefix(a, b))
	}
	var from func(p, t int) bool
	from = func(p, t int) bool {
		switch {
		case p == len(phrase):
			return true
		case t >= len(theirs):
			return false
		case same(phrase[p], theirs[t]) && from(p+1, t+1):
			return true
		// Two words that the other side wrote as one: the one word must
		// reach into the second ("bugüne özel" is not "bugün").
		case p+1 < len(phrase) && len(theirs[t]) >= len(phrase[p])+2 && same(phrase[p]+phrase[p+1], theirs[t]) && from(p+2, t+1):
			return true
		}
		return t+1 < len(theirs) && len(phrase[p]) >= len(theirs[t])+2 && same(phrase[p], theirs[t]+theirs[t+1]) && from(p+1, t+2)
	}
	for at := range theirs {
		if len(phrase) > 0 && from(0, at) {
			return true
		}
	}
	return false
}

// Words of a promise that are no condition of it.
var carriesNothing = []string{"için", "özel", "olarak", "olan", "bütün", "geçerli", "üzere"}

// A word that stands between two runs of words, so that no phrase is found
// across the place where they were joined.
const gap = " xqxq "

// beside is what the marketer wrote, without the words that only say who gets
// the message: "Kasım ayında alışveriş yapanlara" chose the people, and is not
// what makes "Kasım" a part of the promise. The answers are theirs too.
func beside(plan Plan, theirs string) string {
	if len(plan.Parts) == 0 {
		return theirs
	}
	rest, whole := "", ""
	for _, part := range plan.Parts {
		whole += part.Text
		chooses := len(part.Rules) > 0
		for _, n := range part.Rules {
			chooses = chooses && n >= 1 && n <= len(plan.Rules) && plan.Rules[n-1].Audience()
		}
		if chooses {
			rest += gap
		} else {
			rest += part.Text
		}
	}
	// What was said after the brief.
	return rest + gap + strings.TrimPrefix(theirs, whole)
}

// isMonth says whether the word is the name of a month, with an ending or
// without ("kasımdaki").
func isMonth(word string) bool {
	for _, month := range strings.Split(months, "|") {
		if rest, found := strings.CutPrefix(word, month); found && utf8.RuneCountInString(rest) <= 5 {
			return true
		}
	}
	return false
}

// fromOneToAnother says whether "... kadar" ends a range of things and not
// of time: "günlük şıklığından özel davetlerine kadar". before is the text
// in front of it. "Bugünden cumaya kadar" is time on either side.
func fromOneToAnother(before, when string) bool {
	to, isRange := strings.CutSuffix(when, " kadar")
	from := fromWord.FindStringSubmatch(before)
	if !isRange || from == nil || digit.MatchString(to) || strings.ContainsAny(to, "0123456789") {
		return false
	}
	for _, word := range append(words(to), from[1]) {
		if dayOf(word) != "" || isMonth(word) || ofTheClock.MatchString(word) {
			return false
		}
	}
	return true
}

var (
	// The word a range begins with, up to three words before its end.
	fromWord   = regexp.MustCompile(`(\p{L}+[dt][ae]n) (?:\p{L}+ ){0,3}$`)
	ofTheClock = regexp.MustCompile(`^(bugün|yarın|dün|şimdi|sabah|akşam|gece|hafta|ay|yıl|sezon|saat|gün)`)
)

// dayOf is the day of the week a word names, with an ending or without; ""
// for any other word ("pazarlama").
func dayOf(word string) string {
	if day := weekday.FindStringSubmatch(word); day != nil {
		return day[1]
	}
	return ""
}

// figure is a number of a text with what it counts.
type figure struct {
	said  string // as the text writes it, "30 TL"
	value string
	unit  string // one of measures; "" for any other thing
	// The words after it, up to two: "3 yeni mağaza".
	next []string
	// Written in words ("otuz lira"), or as the start of a range that ends
	// with the unit ("100-250 TL").
	inWords, ranged bool
}

var (
	measures = []struct {
		name string
		is   *regexp.Regexp
	}{
		{"tl", regexp.MustCompile(`^(tl|lira\p{L}*|₺)$`)},
		{"euro", regexp.MustCompile(`^(euro\p{L}*|€)$`)},
		{"dolar", regexp.MustCompile(`^(dolar\p{L}*|\$)$`)},
		{"saat", regexp.MustCompile(`^saat` + unitEnding)}, {"gün", regexp.MustCompile(`^gün` + unitEnding)},
		{"hafta", regexp.MustCompile(`^hafta` + unitEnding)}, {"ay", regexp.MustCompile(`^ay` + unitEnding)},
		{"yıl", regexp.MustCompile(`^yıl` + unitEnding)}, {"yaş", regexp.MustCompile(`^yaş` + unitEnding)},
	}
	// "günde", "günlük", "gündür": the unit; "güneş", "ayakkabı": another word.
	unitEnding = `(l[ıiuü][kğ]\p{L}*|d[ıiuü]r|[dt][ae]n?|[ys]?[ıiuü]|n?[ıiuü]n|y?[ae]|([ıiuü]n)?d[ae](n|ki\p{L}*)?|l[ae]r\p{L}*)?$`
	piece      = regexp.MustCompile(`\d+(?:[.,]\d+)*|\p{L}+|\S`)
	digit      = regexp.MustCompile(`^\d`)
	letter     = regexp.MustCompile(`^\p{L}`)
)

func measureOf(word string) string {
	for _, u := range measures {
		if u.is.MatchString(word) {
			return u.name
		}
	}
	return ""
}

func (q figure) money() bool { return q.unit == "tl" || q.unit == "euro" || q.unit == "dolar" }

// figures reads every number of a text, in digits, and in words where a
// unit follows ("elli lira").
func figures(small string) []figure {
	at := piece.FindAllStringIndex(small, -1)
	word := func(i int) string {
		if i < 0 || i >= len(at) {
			return ""
		}
		return small[at[i][0]:at[i][1]]
	}
	var all []figure
	for i := 0; i < len(at); i++ {
		first, q := i, figure{inWords: !digit.MatchString(word(i))}
		_, broken := strconv.Atoi(word(i))
		if q.inWords || (broken == nil && (word(i+1) == "bin" || word(i+1) == "yüz")) {
			n, next := figureAt(word, i)
			if next == i || (q.inWords && measureOf(word(next)) == "") {
				continue
			}
			q.value, i = strconv.Itoa(n), next-1
		} else {
			q.value = strings.NewReplacer(".", "", ",", "").Replace(word(i))
		}
		last := i
		if q.unit = measureOf(word(i + 1)); q.money() {
			last = i + 1
		} else if before := measureOf(word(first - 1)); before != "" && !letter.MatchString(word(first-1)) {
			q.unit, first = before, first-1
		}
		q.said = small[at[first][0]:at[last][1]]
		for j := i + 1; j < len(at) && len(q.next) < 2; j++ {
			if letter.MatchString(word(j)) {
				q.next = append(q.next, word(j))
			} else if word(j) != "'" && word(j) != "’" {
				break
			}
		}
		// The first number of a range counts what the second does.
		if n := len(all); n > 0 && all[n-1].unit == "" && slices.Contains([]string{"-", "–", "ile", "ila", "veya"}, word(first-1)) && strings.HasSuffix(strings.TrimRight(small[:at[first-1][0]], " "), all[n-1].said) {
			all[n-1].unit, all[n-1].next, all[n-1].ranged = q.unit, q.next, true
		}
		all = append(all, q)
	}
	return all
}

// figureAt reads a number in words from the i-th word on ("iki yüz elli",
// "5 bin"); next is the first word after it, i itself when there is none.
func figureAt(word func(int) string, i int) (n, next int) {
	whole, part := 0, 0
	if digits, err := strconv.Atoi(word(i)); err == nil {
		part, i = digits, i+1
	}
	for ; ; i++ {
		switch w := word(i); {
		case w == "bin":
			whole, part = whole+max(part, 1)*1000, 0
		case w == "yüz":
			part = max(part, 1) * 100
		case tens[w] > 0:
			part += tens[w]
		case ones[w] > 0:
			part += ones[w]
		default:
			return whole + part, i
		}
	}
}

// same says whether another figure is this one: the same number of the
// same thing. "10-12 saatleri arasında" is "10-12 arası": where one of them
// names no unit, a word after it is the same.
func (q figure) same(theirs figure) bool {
	beside := len(q.next) == 0 || len(theirs.next) == 0 || slices.ContainsFunc(q.next, func(word string) bool { return saidBy(theirs.next, []string{word}) })
	switch {
	case q.value != theirs.value:
		return false
	case q.unit == theirs.unit:
		return q.unit != "" || beside
	case q.money() && theirs.unit == "":
		// "500 üzeri alışverişe" is an amount.
		return slices.ContainsFunc(theirs.next, func(word string) bool { return strings.HasPrefix(word, "üzeri") || strings.HasPrefix(word, "üstü") })
	case q.unit == "" || theirs.unit == "":
		return beside && len(q.next)*len(theirs.next) > 0
	}
	return false
}

// free is one thing a text says is free: the words that say it, and those
// near it in the same clause.
type free struct {
	said          string
	before, after []string
	// The one word that "ve" adds to it: "ücretsiz kargo ve iade".
	more string
}

var (
	clause = regexp.MustCompile(`[.,;:!?()\n…–+&]|\s-\s`)
	joined = []string{"ve", "ile", "veya", "hem", "ayrıca", "üstelik"}
	// Words beside "ücretsiz" that are no thing: when, where and for whom.
	noThing = regexp.MustCompile(`^(alışveriş|sipariş|herkes|üzeri|üstü|boyunca|kadar|artık|tamamen)`)
	around  = regexp.MustCompile(`([dtny][ae]|l[ae]r[ae])$`)
)

func isFree(word string) bool {
	return strings.HasPrefix(word, "ücretsiz") || strings.HasPrefix(word, "bedava")
}

// freeThings reads what a text says is free. The thing stands in the same
// clause: "ücretsiz kargo", "kargo artık ücretsiz".
func freeThings(small string) []free {
	var all []free
	for _, part := range clause.Split(small, -1) {
		pieces := [][]string{nil}
		for _, word := range words(part) {
			if slices.Contains(joined, word) {
				pieces = append(pieces, nil)
			} else {
				pieces[len(pieces)-1] = append(pieces[len(pieces)-1], word)
			}
		}
		for n, piece := range pieces {
			for i, word := range piece {
				if !isFree(word) {
					continue
				}
				f := free{said: word, before: piece[:i], after: piece[i+1:]}
				for j, other := range f.before {
					if isFree(other) {
						f.before = piece[j+1 : i]
					}
				}
				if j := slices.IndexFunc(f.after, isFree); j >= 0 {
					f.after = f.after[:j]
				}
				last := n+1 == len(pieces)
				switch {
				case len(f.after) > 0:
					f.said += " " + f.after[0]
					if len(f.after) == 1 && !last && len(pieces[n+1]) == 1 {
						f.more = pieces[n+1][0]
					}
				case len(f.before) > 0:
					f.said = f.before[len(f.before)-1] + " " + word
				}
				if len(f.after) == 0 && !last {
					// "Ücretsiz ve hızlı kargo".
					f.after = pieces[n+1]
				}
				f.before, f.after = f.before[max(0, len(f.before)-3):], f.after[:min(2, len(f.after))]
				all = append(all, f)
			}
		}
	}
	return all
}

// isOneOf says whether the marketer said that this is free: a word near it
// is near a "free" of theirs too.
func (f free) isOneOf(theirs []free) bool {
	var near []string
	for _, t := range theirs {
		near = append(append(near, t.before...), t.after...)
	}
	is := func(word string) bool {
		return utf8.RuneCountInString(word) >= 4 && !noThing.MatchString(word) && !slices.Contains(carriesNothing, word) && saidBy(near, []string{word})
	}
	return slices.ContainsFunc(f.after, is) || slices.ContainsFunc(f.before, func(word string) bool {
		// "Siparişinde ücretsiz iade": where, not what.
		return is(word) && (len(f.after) == 0 || !around.MatchString(word))
	})
}

// pricesFell says whether a sentence of the text says that prices went
// down: a discount under another name.
func pricesFell(small string) bool {
	for _, sentence := range strings.FieldsFunc(small, func(r rune) bool { return strings.ContainsRune(".!?\n", r) }) {
		price, fell := false, false
		for _, word := range words(sentence) {
			if strings.HasPrefix(word, "ucuzla") {
				return true
			}
			price = price || strings.HasPrefix(word, "fiyat")
			fell = fell || falls.MatchString(word) && !strings.HasPrefix(word, "indirim")
		}
		if price && fell {
			return true
		}
	}
	return false
}

// "Düştü", "düşen", "indi", "indirdik", "kırdık", "eridi"; not "düşün".
var falls = regexp.MustCompile(`^(düş(t|e|ük|üş|ür|üy)|in(di|en|iyor)|kır(d|ıl)|eri(d|y))`)

// Check says what is wrong with a text, before the name and the footer are
// put in. theirs is everything the marketer wrote: the brief and the
// answers. The rules are few and plain on purpose; what they miss is listed
// in the README. The same function runs when a text was written, when the
// view is made, at the approval and right before a message is sent.
func Check(plan Plan, theirs, channel, subject, body string) []Finding {
	var found []Finding
	add := func(hard bool, code, phrase, text, forModel string) {
		f := Finding{Code: code, Phrase: phrase, Text: text, Hard: hard, forModel: forModel}
		if !slices.ContainsFunc(found, func(other Finding) bool { return other.key() == f.key() }) {
			found = append(found, f)
		}
	}
	// A look-alike ("evil․com", "ｗｗｗ") is read as what it looks like. What
	// is stored, shown and measured below stays as it was written.
	sentSubject, sentBody := subject, body
	theirs, subject, body = norm.NFKC.String(theirs), norm.NFKC.String(subject), norm.NFKC.String(body)
	whole := subject + "\n" + body
	small := lower(whole)
	said := words(theirs)

	// --- What must never be in a text ---
	var links []string
	for _, where := range link.FindAllString(whole, -1) {
		links = append(links, where)
	}
	for _, where := range domain.FindAllStringSubmatch(link.ReplaceAllString(whole, " "), -1) {
		links = append(links, where[1])
	}
	for _, where := range links {
		add(true, "link", where, "Metinde bir bağlantı var. Bağlantıyı yalnız sistem ekler.", "The text contains a link. Write no link and no web address.")
	}
	for _, digits := range phone.FindAllString(whole, -1) {
		count := 0
		for _, r := range digits {
			if unicode.IsDigit(r) {
				count++
			}
		}
		// A date and a price are not a phone number: they are looked at below.
		if (count >= 10 && !dated.MatchString(digits)) || strings.HasPrefix(digits, "444") {
			add(true, "phone", digits, "Metinde bir telefon numarası var.", "The text contains a phone number. Write none.")
		}
	}
	if tag := html.FindString(whole); tag != "" {
		add(true, "html", tag, "Metinde HTML var; mesaj düz yazı olmalı.", "The text contains HTML. Write plain text only.")
	}
	for _, r := range whole {
		if unicode.Is(unicode.Cf, r) || (unicode.IsControl(r) && r != '\n') {
			add(true, "invisible", "", "Metinde görünmeyen bir karakter var.", "The text contains an invisible or control character. Remove it.")
			break
		}
	}
	if ask := secret.FindString(slogan.ReplaceAllString(small, " ")); ask != "" {
		add(true, "secret", strings.TrimLeft(ask, " \n'’\"“(:,."), "Metin kart bilgisi, şifre ya da kod istiyor gibi; böyle bir mesaj gönderilmez.", "The text mentions a card number, a password or a code. A message never asks for one; remove it.")
	}
	if out := wayOut.FindString(small); out != "" {
		add(true, "way_out", out, "Metin listeden çıkmanın kendi yolunu anlatıyor. Bu satırı yalnız sistem ekler.", "The text tells the customer how to leave the list or to stop the messages. The system adds that line: remove yours.")
	}
	// The name: the one placeholder, once, at the very start of the body.
	if strings.Contains(subject, "{") || strings.Contains(subject, "}") {
		add(true, "name", "", "Konuda ad ya da değişken olmaz; ad yalnız mesajın başında yer alır.", "The subject contains a placeholder. The name stands only at the very start of the body.")
	}
	rest := strings.Replace(body, "{{first_name}}", "", 1)
	if at := strings.Index(body, "{{first_name}}"); at >= 0 && len(strings.Fields(body[:at])) > 1 {
		add(true, "name", "", "Ad yalnız mesajın başında, selamda yer alır.", "The placeholder {{first_name}} must stand in the greeting at the very start of the body, and only there.")
	}
	if unknown := variable.FindString(rest); unknown != "" {
		add(true, "variable", unknown, "Metinde bilinmeyen bir değişken ya da ikinci bir ad var. Yalnız {{first_name}}, bir kez, kullanılabilir.", "The body contains an unknown placeholder, a stray brace or a second {{first_name}}. Only {{first_name}} may be used, once.")
	}
	// The length, as the recipient gets it.
	reserved := strings.Repeat("x", NameRoom)
	switch length := utf8.RuneCountInString(Render(sentBody, reserved) + Footer(channel)); {
	case channel == db.SMS && length > SMSLimit:
		room := SMSLimit - utf8.RuneCountInString(Footer(channel)) - NameRoom + len("{{first_name}}")
		add(true, "long", "", fmt.Sprintf("SMS, ad ve ret satırıyla %d karakter; sınır %d.", length, SMSLimit),
			fmt.Sprintf("The SMS is too long. With the placeholder as written, the body may have at most %d characters.", room))
	case channel == db.Email && length > EmailLimit:
		add(true, "long", "", fmt.Sprintf("E-posta %d karakter; sınır %d.", length, EmailLimit), fmt.Sprintf("The e-mail is too long: at most %d characters.", EmailLimit-100))
	}
	if length := utf8.RuneCountInString(sentSubject); length > SubjectLimit {
		add(true, "long", "subject", fmt.Sprintf("Konu %d karakter; sınır %d.", length, SubjectLimit), fmt.Sprintf("The subject is too long: at most %d characters.", SubjectLimit))
	}

	// --- The promise: only the one of the brief, as it was written ---
	var offer *Rule
	banned := false
	for i, r := range plan.Rules {
		if r.Kind == KindOffer {
			offer = &plan.Rules[i]
		}
		banned = banned || r.Kind == KindNoOffer
	}
	// The ban is read from the marketer's words too, whatever the plan says.
	banned = banned || bansDiscount(theirs)
	theirSmall := lower(theirs)
	speaks := mentionsDiscount(whole) || pricesFell(small)
	switch {
	case banned && speaks:
		add(true, "discount", "", "İstek indirim istemiyordu, metin indirimden söz ediyor.", `The brief forbids a discount, and the text mentions one. Write it without the word "indirim" and without a percentage.`)
	case offer == nil && speaks && !mentionsDiscount(theirs) && !pricesFell(theirSmall):
		add(true, "discount", "", "İstekte indirim yok, metin indirimden söz ediyor.", "The brief promises no discount, and the text mentions one. Remove it.")
	default:
		// A percentage is the one of the plan, or one the marketer wrote,
		// however the text writes it.
		for said, n := range percentsOf(small) {
			if (offer == nil || n != offer.Percent) && !saysPercent(theirs, n, false) {
				add(true, "discount", said, "Metin “"+said+"” diyor; bu yüzde istekte de cevaplarında da yok.", fmt.Sprintf("The text says %q, a percentage the brief does not name. Remove it.", said))
			}
		}
		// A promise with a condition ("up to 40 per cent") is written with
		// it: every word of the promise is in the text, in whatever order
		// and with whatever ending ("10-12 saatleri arasında" is "10-12 arası").
		if offer != nil && offer.Percent > 0 && saysPercent(whole, offer.Percent, false) {
			written := words(whole)
			for _, word := range words(offer.Text) {
				// The percentage itself was found above, however it is written.
				// A word that carries nothing ("bu", "için", "özel") is not
				// asked for: real Claude wrote "hafta sonuna özel %15 indirim"
				// for "bu hafta sonu için %15 indirim" and was sent back.
				_, isNumber := strconv.Atoi(word)
				if word == strconv.Itoa(offer.Percent) || (isNumber != nil && (utf8.RuneCountInString(word) < 4 || slices.Contains(carriesNothing, word))) {
					continue
				}
				if !saidBy(written, []string{word}) {
					add(true, "discount", offer.Text, "İstekteki söz “"+offer.Text+"”; metin onu koşulsuz yazmış.", fmt.Sprintf("The promise is %q, with its condition. The text leaves %q out: write the promise with every word of it.", offer.Text, word))
					break
				}
			}
		}
	}
	promise := func(phrase string) {
		add(true, "promise", phrase, "“"+phrase+"” istekte de cevaplarında da yok: verilmemiş bir söz.", fmt.Sprintf("The text promises %q, which the brief does not. Remove it.", phrase))
	}
	// Any other promise is one the marketer's own words make. The plan's
	// text of the promise is no evidence: Build lets only their words into it.
	for _, at := range promised.FindAllStringIndex(small, -1) {
		more, before, after := small[at[0]:at[1]], words(small[:at[0]]), words(small[at[1]:])
		next, last := "", ""
		if len(after) > 0 {
			next = after[0]
		}
		if len(before) > 0 {
			last = before[len(before)-1]
		}
		switch {
		case more == "hediye" && slices.ContainsFunc([]string{"seç", "al", "ara", "bul", "bak", "fikir", "öner"}, func(does string) bool { return strings.HasPrefix(next, does) }):
			// A gift the customer chooses for somebody: nothing is given.
			continue
		case more == "hediye" && strings.HasPrefix(next, "ed") && strings.HasPrefix(last, "indirim"):
			// "%10 indirim hediye ediyoruz": the gift is the discount, which
			// is looked at above.
			continue
		case isFree(more) || strings.HasPrefix(more, "yarı "):
			// What is free, and half the price, are looked at below.
			continue
		case more == "hediye" && slices.ContainsFunc([]string{"çek", "kart", "paket", "kupon", "kutu"}, func(kind string) bool { return strings.HasPrefix(next, kind) }):
			// A gift voucher is no gift wrapping.
			if more += " " + next; saidBy(said, []string{"hediye"}) && saidBy(said, []string{next}) {
				continue
			}
		case saidBy(said, words(more)):
			continue
		}
		promise(more)
	}
	// The words that only chose the people promise nothing, unless the
	// promise of the plan has them too: then they are both.
	open, offered := beside(plan, theirs), ""
	if offer != nil {
		offered = lower(offer.Text)
	}
	theirFree, openFree, offeredFree := freeThings(theirSmall), freeThings(lower(open)), freeThings(offered)
	for _, f := range freeThings(small) {
		if !f.isOneOf(openFree) && !(f.isOneOf(theirFree) && f.isOneOf(offeredFree)) {
			promise(f.said)
		} else if utf8.RuneCountInString(f.more) >= 4 && !saidBy(said, []string{f.more}) {
			promise(f.said + " ve " + f.more)
		}
	}
	if half := halved.FindString(strings.ReplaceAll(small, "gece yarı", " ")); half != "" && !halved.MatchString(theirSmall) {
		promise(half)
	}

	// --- What the marketer may know and the brief did not say ---
	// Every number, with what it counts: an amount of money that the marketer
	// did not write is a promise nobody made, and neither is one that only
	// chose the people; any other number is asked about.
	noPercent := func(small string) string { return percentage.ReplaceAllString(small, " ") }
	theirNumbers, openNumbers, offeredNumbers := figures(noPercent(theirSmall)), figures(noPercent(lower(open))), figures(noPercent(offered))
	unknown := map[string]bool{}
	for _, q := range figures(noPercent(small)) {
		isTheirs := slices.ContainsFunc(theirNumbers, q.same)
		switch {
		case q.money() && !q.ranged && !slices.ContainsFunc(openNumbers, q.same) && !(isTheirs && slices.ContainsFunc(offeredNumbers, q.same)):
			add(true, "promise", q.said, "“"+q.said+"” istekte kampanyanın bir fiyatı ya da tutarı olarak yok: verilmemiş bir söz.", fmt.Sprintf("The text names the amount %q, which the brief does not promise. Remove it.", q.said))
		case isTheirs, !q.money() && q.inWords:
		default:
			unknown[q.said] = true
		}
	}
	// A percentage is no duration: "%20 hafta sonu indirimi" is not 20 weeks.
	timed := noPercent(small)
	var times []string
	for _, pattern := range []*regexp.Regexp{timeWords, scarce} {
		for _, at := range pattern.FindAllStringIndex(timed, -1) {
			// "45 gündür" is said below, as what it is.
			if when := timed[at[0]:at[1]]; !watching.MatchString(when) && !noDeadline.MatchString(when) && !fromOneToAnother(timed[:at[0]], when) {
				times = append(times, when)
			}
		}
	}
	// A month or a day of the week alone ("Kasım ayındaki alışverişlerinde",
	// "salı biter"), unless a date above has it.
	for _, word := range words(timed) {
		if (isMonth(word) || dayOf(word) != "") && !slices.ContainsFunc(times, func(when string) bool { return strings.Contains(when, word) }) {
			times = append(times, word)
		}
	}
	for _, when := range times {
		// "Bu hafta sonu" is the weekend the brief spoke of. An hour of the
		// day ("12 saatleri") is theirs when the number is.
		phrase := words(strings.TrimPrefix(when, "bu "))
		if len(phrase) > 1 && strings.HasPrefix(phrase[1], "saatler") {
			phrase = phrase[:1]
		}
		// "Hafta sonuna özel" is the promise's own time when the promise is
		// "bu hafta sonu için %15 indirim": the word that only joins the two
		// is not asked for. "Bugüne özel" stays a finding when today is only
		// the day the brief was written on.
		core := phrase
		for len(core) > 1 && (slices.Contains(carriesNothing, core[len(core)-1]) || core[len(core)-1] == "boyunca") {
			core = core[:len(core)-1]
		}
		// A day is the same day: "pazar" is not "pazartesi".
		day := dayOf(phrase[0])
		has := func(theirs, phrase []string) bool {
			if day != "" {
				return slices.ContainsFunc(theirs, func(word string) bool { return dayOf(word) == day })
			}
			return saidBy(theirs, phrase)
		}
		switch {
		case has(words(open), phrase):
		case offer != nil && has(words(offer.Text), core):
		case has(said, phrase):
			add(false, "time", when, "“"+when+"” istekte kimin seçileceğini anlatıyordu; metin onu kampanyanın şartı gibi yazıyor.", fmt.Sprintf("The brief says %q only to choose who gets the message. It is not a condition or a date of the campaign: write the text without it.", when))
		default:
			add(false, "time", when, "“"+when+"” istekte de cevaplarında da yok: bir tarih, süre, adet ya da aciliyet.", fmt.Sprintf("The text says %q: a date, a duration, a figure or an urgency the brief does not name. Remove it.", when))
		}
	}
	// That it ends is theirs when they named an end; when it ends is above.
	if end := itEnds.FindString(timed); end != "" && !namesAnEnd.MatchString(lower(open)) && !slices.ContainsFunc(times, func(when string) bool { return strings.Contains(when, end) }) {
		add(false, "time", end, "“"+end+"” diyor, ama istekte de cevaplarında da bir bitiş yok.", fmt.Sprintf("The text says %q, and the brief names no end. Remove it.", end))
	}
	for _, seen := range watching.FindAllString(small, -1) {
		add(false, "watching", seen, "“"+seen+"” müşteriye izlendiğini ya da neden seçildiğini söylüyor.", fmt.Sprintf("The text says %q. Never tell the customer what we know about them or why they were chosen.", seen))
	}
	other, name := sayingSiz, "sen"
	if Address(theirs) == "siz" {
		other, name = sayingSen, "siz"
	}
	// The footer and the placeholder are not the writer's words.
	if wrong := other.FindStringSubmatch(lower(rest)); wrong != nil {
		add(false, "address", wrong[2], "Metin müşteriye “"+name+"” demeliydi, “"+wrong[2]+"” diyor; SMS ile e-posta aynı hitabı kullanır.", fmt.Sprintf("Address the customer as %q in every sentence; the text says %q.", name, wrong[2]))
	}
	// A number that none of the other findings is about.
	for digits := range unknown {
		about := false
		for _, f := range found {
			about = about || strings.Contains(f.Phrase, digits)
		}
		if !about {
			add(false, "number", digits, "“"+digits+"” sayısı istekte de cevaplarında da yok.", fmt.Sprintf("The text names the number %q, which the brief does not. Remove it.", digits))
		}
	}
	return found
}

// percentsOf is the percentages a text names, each with the words that name
// it: with the sign before or after the number, or after "yüzde" in digits
// or in words.
func percentsOf(small string) map[string]int {
	found := map[string]int{}
	for _, m := range percentage.FindAllStringSubmatch(small, -1) {
		n := 0
		for _, digits := range m[1:4] {
			if digits != "" {
				n, _ = strconv.Atoi(digits)
			}
		}
		said := m[0]
		if m[4] != "" {
			// "yüzde on beş": tens, then ones; a word that is no number ends it.
			ten, isTen := tens[m[4]]
			switch {
			case isTen && ones[m[5]] > 0:
				n = ten + ones[m[5]]
			case isTen:
				n, said = ten, strings.TrimSpace(strings.TrimSuffix(m[0], m[5]))
			case ones[m[4]] > 0:
				n, said = ones[m[4]], strings.TrimSpace(strings.TrimSuffix(m[0], m[5]))
			default:
				continue
			}
		}
		found[said] = n
	}
	return found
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

// judged is the findings of a stored text, each with whether the marketer
// accepted it and whether it stops the approval.
func judged(plan Plan, theirs, channel, subject, body string, edited bool, accepted []string) []Finding {
	found := Check(plan, theirs, channel, subject, body)
	for i, f := range found {
		found[i].Accepted = !f.Hard && slices.Contains(accepted, f.key())
		found[i].Stops = f.Hard || (!edited && !found[i].Accepted)
	}
	if found == nil {
		found = []Finding{}
	}
	return found
}

// stops is the first finding that stands in the way; nil for none.
func stops(found []Finding) *Finding {
	for i, f := range found {
		if f.Stops {
			return &found[i]
		}
	}
	return nil
}

// Refused says why a text the model wrote is sent back to it, in sentences
// for the model; "" when it is not.
func Refused(plan Plan, theirs, channel string, subject, body string) string {
	return forModel(Check(plan, theirs, channel, subject, body))
}

// forModel is the findings as the model is told them, one to a line.
func forModel(found []Finding) string {
	var why []string
	for _, f := range found {
		why = append(why, f.forModel)
	}
	return strings.Join(why, "\n")
}

// Theirs is everything the marketer wrote, as the checks read it.
func Theirs(brief string, answers []Answer) string {
	for _, answer := range answers {
		brief += "\n" + answer.Answer
	}
	return brief
}

// Sendable is the message as a recipient gets it, or the reason it must not
// be sent. It is asked for every message right before it goes out.
func Sendable(plan Plan, theirs, channel, subject, body string, edited bool, accepted []string, firstName string) (string, string, error) {
	if f := stops(judged(plan, theirs, channel, subject, body, edited, accepted)); f != nil {
		return "", "", fmt.Errorf("the text did not pass the check (%s): %s", f.Code, f.Text)
	}
	subject, body = Render(subject, ""), Fit(channel, body, firstName)+Footer(channel)
	limit := SMSLimit
	if channel == db.Email {
		limit = EmailLimit
	}
	if utf8.RuneCountInString(body) > limit || utf8.RuneCountInString(subject) > SubjectLimit || strings.Contains(subject+body, "{{") {
		return "", "", fmt.Errorf("the final text is not fit to send: %d characters", utf8.RuneCountInString(body))
	}
	return subject, body, nil
}
