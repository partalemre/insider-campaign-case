package campaign

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"campaign/internal/db"
)

// suggest reads in a brief the moment its sending is asked for: "yarın sabah
// 10'da gönder". The approval proposes it and the marketer chooses. nil when
// the brief names none, or one that is not after now.
//
// A brief is full of moments that are not about the sending: the end of a
// discount, the day of a party, the day somebody bought. So a day counts only
// in the sentence of a verb of sending, with nothing beside it that it may
// belong to instead. A day that surely belongs to something else ("cuma günü
// başlayacak") is passed over; one that only may ("cuma indirimini") ends the
// search, and so do a second day, and an hour that stands apart from the day
// or cannot be read. A missing proposal costs one click; a wrong one may be
// clicked.
func suggest(brief string, now time.Time) *Suggested {
	now = now.In(db.Istanbul)
	var found *moment
	var phrase string
	for _, s := range sentencesOf(brief) {
		var sending []int
		for i := range s {
			if sends(s, i) {
				sending = append(sending, i)
			}
		}
		for i := 0; i < len(s); {
			m := momentAt(s, i, now)
			if m == nil {
				if hourAt(s, i, false) != nil {
					return nil // of which day?
				}
				i++
				continue
			}
			i = m.next
			if len(sending) == 0 {
				continue
			}
			tied := tieOf(brief, s, sending, m, now)
			if tied == no {
				continue
			}
			// Two verbs in a sentence may be two sendings, with one moment.
			if tied == perhaps || found != nil || len(sending) > 1 {
				return nil
			}
			found, phrase = m, brief[s[m.first].from:s[m.next-1].to]
		}
	}
	if found == nil || !found.at.After(now) {
		return nil
	}
	return &Suggested{At: found.at.Format(AtLayout), Phrase: phrase}
}

// moment is a day with its hour, and the words of a sentence that name it:
// from first up to next.
type moment struct {
	first, next int
	at          time.Time
	past        bool // "geçen cuma"
	doubt       bool // it does not say one moment: "her cuma", "yarın 3'te"
	clock       bool // it says the hour in figures
	bare        bool // a name alone, which may describe the next word: "cuma indirimi"
}

// Whether a moment is that of the sending.
const (
	no = iota
	perhaps
	yes
)

// tieOf looks at the words from a moment to the verb of sending, or to the
// next moment. sending is where the verbs of the sentence stand.
func tieOf(brief string, s []token, sending []int, m *moment, now time.Time) int {
	tied := yes
	if m.past {
		return no
	}
	if m.doubt {
		tied = perhaps
	}
	end := m.next
	for ; end < len(s) && !sends(s, end) && momentAt(s, end, now) == nil; end++ {
		word, before := wordAt(s, end), wordAt(s, end-1)
		first := end == m.next
		switch {
		case owner.MatchString(word), first && word == "ozel":
			return no
		case first && (joins.MatchString(word) || (!m.clock && ofTheDay.MatchString(word))),
			first && m.bare && !message.MatchString(word) && !person.MatchString(word),
			before == "son" && lastOf.MatchString(word),
			word == "icin" && !toMany.MatchString(before) && !doers.MatchString(before):
			tied = perhaps
		// Whoever does something, or does not, may do so on that day: "cuma
		// günü alanlara". At an hour in figures they hardly do.
		case m.clock && (doers.MatchString(word) || undone.MatchString(word) || person.MatchString(wordAt(s, end+1))):
		case doers.MatchString(word), whoDoes.MatchString(word), asked.MatchString(word), !ofTheMessage(s[end]):
			tied = perhaps
		}
	}
	if end < len(s) && !sends(s, end) {
		tied = perhaps // "cumartesi pazar": another day before any verb
	}
	// "Yarın son gün, SMS gönder": a comma ends what was said of the day. Only
	// "Yarın, ..." at the head of a sentence says nothing yet.
	for i := m.next; i <= end && i < len(s); i++ {
		if strings.ContainsAny(brief[s[i-1].to:s[i].from], ",:()–—") && (i > m.next || m.first > 0) {
			tied = perhaps
		}
	}
	if sending[len(sending)-1] < m.next {
		// The verb stands before it: "SMS gönder yarın sabah", and no more.
		if m.next < len(s) || m.first == 0 || !sends(s, m.first-1) || strings.TrimSpace(brief[s[m.first-1].to:s[m.first].from]) != "" {
			tied = perhaps
		}
	}
	return tied
}

// ofTheMessage says whether a word between a day and the verb of sending can
// only speak of the message or of whom it goes to. The lists are those of
// leftover, and like there they name what may be passed over: a word nobody
// thought of ("konser", "görüşürüz") may be what the day belongs to.
func ofTheMessage(t token) bool {
	return dweller.MatchString(t.suffix) || slices.ContainsFunc(
		[]*regexp.Regexp{filler, toMany, undone, which, goods, narrows, promises, anyNumber, units, bySMS, byEmail},
		func(list *regexp.Regexp) bool { return list.MatchString(t.word) })
}

// momentAt reads the day that starts at word i, and the hour right after it.
func momentAt(s []token, i int, now time.Time) *moment {
	word, next := wordAt(s, i), wordAt(s, i+1)
	before, before2 := wordAt(s, i-1), wordAt(s, i-2)
	today := db.DayStart(now, 0)
	in := func(days int) time.Time { return today.AddDate(0, 0, days) }
	m := &moment{first: i, next: i + 1, past: before == "gecen" || (before == "hafta" && before2 == "gecen")}
	weekday := slices.Index(weekdayNames, word) // from Monday
	needsHour := false

	switch {
	case word == "yarin":
		m.at = in(1)
	case word == "obur" && next == "gun":
		m.at, m.next = in(2), i+2
	case word == "yarindan" && (next == "sonra" || next == "sonraki"):
		m.at, m.next = in(2), i+2
		if wordAt(s, m.next) == "gun" {
			m.next++
		}
	case word == "bugun", word == "hemen", word == "simdi":
		m.at, needsHour = today, true
	case word == "bu" && hourAt(s, i+1, false) != nil:
		m.at, needsHour = today, true
	case weekday >= 0:
		sinceMonday := (int(today.Weekday()) + 6) % 7
		days := (weekday-sinceMonday+6)%7 + 1 // strictly after today
		switch {
		case before == "haftaya", before == "hafta" && (before2 == "gelecek" || before2 == "onumuzdeki"):
			days = 7 - sinceMonday + weekday
			m.first = i - 1
			if before == "hafta" {
				m.first--
			}
		case before == "bu":
			m.first, m.doubt = i-1, days == 7 // today, or in a week?
		case before == "onumuzdeki":
			m.first = i - 1
		}
		m.at, m.bare = in(days), true
		if next == "gunu" {
			m.next, m.bare = i+2, false
		}
	case dayNumber.MatchString(word) && month.MatchString(next):
		name := month.FindStringSubmatch(next)
		day, _ := strconv.Atoi(word)
		theMonth := time.Month(slices.Index(monthNames, name[1]) + 1)
		m.at = time.Date(today.Year(), theMonth, day, 0, 0, 0, 0, db.Istanbul)
		m.next, m.bare = i+2, name[2] == ""
		if year := aYear.FindStringSubmatch(wordAt(s, m.next)); year != nil && m.bare {
			n, _ := strconv.Atoi(year[1])
			m.at = time.Date(n, theMonth, day, 0, 0, 0, 0, db.Istanbul)
			m.next, m.bare = i+3, year[2] == ""
		} else if m.at.Before(today) {
			m.at = time.Date(today.Year()+1, theMonth, day, 0, 0, 0, 0, db.Istanbul)
		}
		if wordAt(s, m.next) == "gunu" {
			m.next, m.bare = m.next+1, false
		}
		// "31 Nisan" is no day; "5 ve 10 Ocak" is two.
		m.doubt = m.at.Day() != day || dayNumber.MatchString(before) || (joins.MatchString(before) && dayNumber.MatchString(before2))
	default:
		return nil
	}
	// "Her cuma", "en geç yarın", "haftaya bugün", "iki hafta sonra cuma",
	// "son gün yarın".
	if m.first == i && unsure.MatchString(before) {
		m.doubt = true
	}

	h := hourAt(s, m.next, true)
	if h == nil {
		m.doubt = m.doubt || needsHour
		h = &hour{of: 10, next: m.next}
	} else {
		m.bare = false
	}
	m.next, m.clock, m.doubt = h.next, h.clock, m.doubt || h.doubt
	m.at = time.Date(m.at.Year(), m.at.Month(), m.at.Day(), h.of, h.minute, 0, 0, db.Istanbul)
	return m
}

// hour is an hour of the day, and the word after those that name it.
type hour struct {
	of, minute, next int
	clock, doubt     bool
}

// hourAt reads the hour that starts at word i: "akşam", "saat 14:30", "sabah
// 9'da". Right after a day (afterDay) a number alone may be an hour too, and
// is one in doubt.
func hourAt(s []token, i int, afterDay bool) *hour {
	h := &hour{next: i}
	var part *partOfDay
	for n := range partsOfDay {
		if partsOfDay[n].name.MatchString(wordAt(s, i)) {
			part = &partsOfDay[n]
			h.of, h.next = part.usual, i+1
		}
	}
	if part == &partsOfDay[0] { // "öğleden", which "sonra" has to follow
		h.next++
		h.doubt = wordAt(s, i+1) != "sonra"
	}
	if part == nil && dayPart.MatchString(wordAt(s, i)) {
		return &hour{next: i + 1, doubt: true} // "akşama", "sabahları"
	}
	if part != nil && notThePart.MatchString(wordAt(s, h.next)) {
		return &hour{next: h.next + 1, doubt: true} // "gece yarısı"
	}

	said := wordAt(s, h.next) == "saat"
	at := h.next
	if said {
		at++
	}
	word, after := wordAt(s, at), wordAt(s, at+1)
	inWords := hourInWords.MatchString(word) || (said && anyNumber.MatchString(word))
	m := clock.FindStringSubmatch(word)
	near := part != nil || said || afterDay
	switch {
	case m == nil && (inWords || (near && fromTo.MatchString(word))):
		return &hour{next: at + 1, doubt: true} // "sekizde", "14-16 arası"
	case m == nil, lira.MatchString(after), len(m[1]) == 2 && m[1] > "24":
		m = nil
	case !near && !located.MatchString(m[3]) && !strings.Contains(word, ":"):
		m = nil // "3 ürün", "12.50"
	}
	if m == nil {
		if part == nil {
			return nil
		}
		return h
	}

	h.next, h.clock = at+1, true
	h.of, _ = strconv.Atoi(m[1])
	h.minute, _ = strconv.Atoi(m[2])
	// "Yarın 3 ürün alanlara" is no hour; "saat 10'a", "10'dan sonra" no moment.
	h.doubt = h.doubt || (m[3] != "" && !located.MatchString(m[3])) ||
		(!said && m[2] == "" && m[3] == "" && !half.MatchString(after) && !about.MatchString(after))
	if half.MatchString(after) {
		h.minute = 30
		h.next++
	}
	switch {
	case part == nil:
		// "Saat 3'te" is the afternoon to most, and nobody sends at night.
		h.doubt = h.doubt || h.of < 7 || h.of > 23
	case part.from <= h.of && h.of < part.to:
	case part.from <= h.of+12 && h.of+12 < part.to:
		h.of += 12
	default:
		h.doubt = true // "gece 1'de": of which day?
	}
	return h
}

// sends says whether word i asks for the sending of the message. A gift or a
// parcel that is sent, or a thing put into the cart, is another matter.
func sends(s []token, i int) bool {
	word, next := wordAt(s, i), wordAt(s, i+1)
	return !parcel.MatchString(wordAt(s, i-1)) &&
		(sendsNow.MatchString(word) || (asksToSend.MatchString(word) && wants.MatchString(next)))
}

// wordAt is word i of a sentence with its ending ("ocakta" for "Ocak'ta"),
// "" where there is none.
func wordAt(s []token, i int) string {
	if i < 0 || i >= len(s) {
		return ""
	}
	return s[i].word + s[i].suffix
}

// sentencesOf is the words of a brief, sentence by sentence; "14:30" is one.
func sentencesOf(brief string) [][]token {
	var all [][]token
	end := 0
	for i, t := range tokensOf(brief) {
		gap := brief[end:t.from]
		end = t.to
		if i == 0 || strings.ContainsAny(gap, ".!?;\n") {
			all = append(all, nil)
		}
		s := &all[len(all)-1]
		if n := len(*s); n > 0 && gap == ":" && dayNumber.MatchString(wordAt(*s, n-1)) && minutes.MatchString(t.word) {
			(*s)[n-1] = token{(*s)[n-1].from, t.to, (*s)[n-1].word + ":" + t.word, t.suffix}
			continue
		}
		*s = append(*s, t)
	}
	return all
}

// partOfDay is a part of the day: its hours, and the one meant without any.
type partOfDay struct {
	name            *regexp.Regexp
	from, to, usual int
}

var (
	weekdayNames = strings.Split(withoutTurkish.Replace(weekdays), "|")
	monthNames   = strings.Split(withoutTurkish.Replace(months), "|")

	partsOfDay = []partOfDay{
		{folded(`^öğleden$`), 12, 19, 15},
		{folded(`^sabah(?:ı|leyin)?$`), 5, 12, 9},
		{folded(`^öğle(?:n|yin)?$`), 11, 15, 12},
		{folded(`^akşam(?:ı|leyin)?$`), 16, 24, 19},
		{folded(`^gece(?:si)?$`), 20, 24, 21},
	}
	// Any other ending of theirs; "geçen" and "geçerli" are no nights.
	dayPart    = folded(`^(?:sabah|akşam)\p{L}*$|^öğle(?:[nyd]\p{L}*)?$|^gece(?:y[ae]|yarısı\p{L}*|[dl]\p{L}*|si\p{L}+)$`)
	notThePart = folded(`^(?:yarıs|üstü|yeme[kğ])`)

	dayNumber   = regexp.MustCompile(`^\d{1,2}$`)
	minutes     = regexp.MustCompile(`^[0-5]\d$`)
	month       = folded(`^(` + months + `)([dt]a|[dt]e)?$`)
	aYear       = regexp.MustCompile(`^(20\d\d)([dt][ae])?$`)
	clock       = regexp.MustCompile(`^(\d{1,2})(?:[.:]([0-5]\d))?(\p{L}*)$`)
	fromTo      = regexp.MustCompile(`^\d{1,2}(?:[.:]\d\d)?[–-]\d`)
	located     = regexp.MustCompile(`^[dt][ae]$`)
	hourInWords = folded(`^(?:bir|iki|üç|dört|beş|altı|yedi|sekiz|dokuz|on)[dt][ae]$|^buçu[kğ]`)
	half        = folded(`^buçuk(?:ta)?$`)
	about       = folded(`^(?:gibi|civar|sular)`)
	lira        = folded(`^(?:tl|lira)`)

	unsure = folded(`^(?:her|gelecek|ilk|geç|hafta|haftaya|sonra|sonraki|önceki|gün|günü|tarihi)$`)
	joins  = folded(`^(?:ve|veya|ya|yahut|ile|da|de|ise|tekrar|yine)$`)

	// What a day belongs to when it is not the sending's.
	owner = folded(`^(?:kadar|itibaren|beri|önce|sonra|değil|dahil|hariç|geçerli|var|yok|diye|boyunca|arası\p{L}*|başl\p{L}*|bit\p{L}*|süre\p{L}*|\p{L}+[ae]c[ae][kğ]\p{L}*|\p{L}+[ıu]yor\p{L}*)$`)
	// "Cuma günü indirimini" or "konserine", "son gün", "yayınlanan".
	ofTheDay = folded(`[ıu]n[ıuae]$`)
	lastOf   = folded(`^(?:gün|saat|fırsat|şans)`)
	whoDoes  = folded(`[^dt][ae]n$|^(?:eden|giden)$`)
	asked    = folded(`(?:s[ıu]n|[ae]l[ı]m)$`) // "olsun", "yapalım": what else is wanted that day
	message  = folded(`^(?:mesaj|sms)$`)

	sendsNow = folded(`^(?:(?:gönder|yolla|ilet|at)(?:y?[ıu]n(?:[ıu]z)?|y?[ae]l[ı]m|(?:[ıu]?[ln])?s[ıu]n(?:l[ae]r)?|(?:[ıu]?[ln])?m[ae]l[ı](?:y[ı]z)?|y?[ae]c[ae]ğ[ı]z|y?[ae]b[ı]l[ı]r(?:[ı]z)?)?|(?:git|çık)s[ıu]n(?:l[ae]r)?)$`)
	// "Göndermek istiyoruz", "gönderir misin".
	asksToSend = folded(`^(?:gönder|yolla|ilet|at)(?:m[ae]k|m[ae]n[ı](?:z[ı])?|(?:[ıu]?[ln])?m[ae]s[ı]n[ı]|[ıa]?r)$`)
	wants      = folded(`^(?:istiyoru[mz]|iste(?:rim|riz|dim|dik)|lazım|gerek(?:li|iyor)?|m[ı]s[ı]n(?:[ı]z)?)$`)
	parcel     = folded(`^(?:hediye|kargo|paket|sipariş|ürün|numune|sepet)`)
)

// theHourNote is what the marketer reads beside words that name the moment
// of the sending. They choose nobody and promise nothing, so the campaign
// does not wait for them on the audience step; the approval asks when
// first, and proposes the moment if it is still ahead.
const theHourNote = "Bu söz kimin seçileceğini değiştirmiyor: ne zaman gideceğini Onay adımında sen seçeceksin."

// anyDay is a moment before every sending: read from it, a brief that names
// a moment for its sending always names a later one.
var anyDay = time.Date(2000, 1, 1, 0, 0, 0, 0, db.Istanbul)

// isTheHour says whether words of the brief that no rule uses are nothing
// but the moment the brief names for its sending, or a part of it. Words
// that hold anything else ("yarın sabah mağazaya gelenlere") are not.
func isTheHour(brief, phrase string) bool {
	moment := suggest(brief, anyDay)
	return moment != nil && strings.TrimSpace(phrase) != "" && strings.Contains(plain(moment.Phrase), plain(strings.TrimSpace(phrase)))
}

// momentIn says whether words hold a day or an hour (some), and whether they
// are nothing else (only): "yarın sabah 10'da", "cuma günü", "saat 14:30'da".
// It does not look for a verb of sending: words the plan did not use and
// that are only a moment make the approval ask when, whatever the brief says
// around them, for asking costs one press and not asking may send at once.
// "Bugün", "hemen" and "şimdi" without an hour are no moment here: they ask
// for now, which is what an approval does.
func momentIn(phrase string) (some, only bool) {
	only = true
	for _, s := range sentencesOf(phrase) {
		for i := 0; i < len(s); {
			next := i
			if m := momentAt(s, i, anyDay); m != nil && (m.next > i+1 || !forNow.MatchString(wordAt(s, i))) {
				next = m.next
			} else if h := hourAt(s, i, false); h != nil {
				next = h.next
			}
			if next > i {
				some, i = true, next
			} else {
				only, i = false, i+1
			}
		}
	}
	return some, some && only
}

var (
	forNow = folded(`^(?:bugün|hemen|şimdi)$`)
	// A reason of the model that speaks of when the message goes. Its
	// instruction still says that a time of sending cannot be chosen, which
	// is no longer true, so no such reason is shown.
	aboutWhen = regexp.MustCompile(`(?:^|[^\p{L}])(?:gönderim\p{L}*\s+(?:zaman|saat|an[ıi]|tarih|gün)|zamanla|ertele|(?:ileri|sonraki|belirli)\s+(?:bir\s+)?(?:saat|tarih|zaman|gün)|onay\p{L}*[^.;]*[^\p{L}](?:gider|gönder|çıkar|yollan|iletil)|(?:saat|zaman|tarih)\p{L}*[^.;]*[^\p{L}](?:seç|ayarla|belirle|planla)\p{L}*m[ae]|ne\s+zaman)`)
)
