package campaign

import (
	"regexp"
	"slices"
	"strings"
)

// leftover finds the words of a brief that the plan lost: words that carry a
// meaning and that nothing in the plan accounts for. It looks at the words
// alone, with closed lists, and asks no model.
//
// The lists name what may be passed over, not what must be caught: a word
// that nobody thought of is shown. A word is on the list of everyday words
// (filler) when it cannot narrow an audience by itself, because a narrowing
// phrase it stands in always has another word that is caught: "olanlara" in
// "yeni üye olanlara", "ürün" in "1 ürün almış". A verb is on it with the
// endings of asking and planning only, so "gönderelim" is passed over and
// "göndermeyelim" is not.
//
// Words that an audience rule, the channel, a ban, a question or a note about
// unused words covers are accounted for. The topic and the tone are not
// trusted that far: a model may put "sadece 1 kere" into the topic, where it
// chooses nobody. In their words the ones that say whom, when, how often, on
// what condition or on which channel are looked for (whom, elsewhere), and in
// those of the promise the ones that say whom.
//
// A brief written without Turkish letters is read as one with them (plain).
//
// Two things no rule can say, so a rule that claims their words does not
// account for them: the store keeps no cancellation and no return, and the
// rules of a plan are counted apart, not one after the other ("o eklemeden
// sonra").
//
// It returns the places in the brief, in order, each a run of such words.
func leftover(parts []Part, rules []Rule) [][2]int {
	brief := ""
	covers := []int{} // for every byte of the brief
	for _, part := range parts {
		cover := bare
		if part.Question > 0 || part.Unused > 0 {
			cover = settled
		}
		for _, n := range part.Rules {
			switch rules[n-1].Kind {
			case KindTopic, KindTone:
				cover = max(cover, shaped)
			case KindOffer:
				cover = max(cover, offered)
			default:
				cover = max(cover, used)
			}
		}
		brief += part.Text
		covers = append(covers, slices.Repeat([]int{cover}, len(part.Text))...)
	}
	all := tokensOf(brief)
	// A rule may cite a part of a word: "İstanbul" of "İstanbul'daki".
	coverOf := func(t token) int { return slices.Max(covers[t.from:t.to]) }
	// together says whether a word and the next one stand in one sentence.
	together := func(i int) bool {
		return i+1 < len(all) && !strings.ContainsAny(brief[all[i].to:all[i+1].from], ".!?;\n")
	}
	// A plan with no channel rule sends on both, so a brief that names both
	// lost nothing; and what a channel rule took from the brief is no loss.
	named := func(channel *regexp.Regexp) bool {
		return slices.ContainsFunc(all, func(t token) bool { return channel.MatchString(t.word) })
	}
	channelKept := (named(bySMS) && named(byEmail)) || slices.ContainsFunc(rules, func(r Rule) bool { return r.Kind == KindChannel })

	lost := make([]bool, len(all))
	for i, t := range all {
		next := ""
		if together(i) {
			next = all[i+1].word
		}
		switch {
		case channelKept && (bySMS.MatchString(t.word) || byEmail.MatchString(t.word)):
		case coverOf(t) == bare:
			lost[i] = lost[i] || !filler.MatchString(t.word) || (t.word == "ozel" && person.MatchString(next))
		case coverOf(t) == offered:
			lost[i] = lost[i] || whom(t.word, next)
		case coverOf(t) == shaped:
			lost[i] = lost[i] || whom(t.word, next) || elsewhere(t.word) ||
				(toMany.MatchString(t.word) && !filler.MatchString(t.word) && !goods.MatchString(t.word))
			// "1 kere", "bir kez", "3 aydır".
			if (t.word == "bir" && times.MatchString(next)) || (anyNumber.MatchString(t.word) && (times.MatchString(next) || units.MatchString(next))) {
				lost[i], lost[i+1] = true, true
			}
		}
	}

	for i, t := range all {
		if cover := coverOf(t); cover != bare && cover != used {
			continue
		}
		switch {
		case notKept.MatchString(t.word):
			// To the end of what is said of them: "iade edilmiş siparişleri saymadan".
			lost[i] = true
			for j := i + 1; j < len(all) && together(j-1) && ofNotKept.MatchString(all[j].word); j++ {
				if all[j].word != "ve" && all[j].word != "veya" {
					for k := i; k <= j; k++ {
						lost[k] = true
					}
				}
			}
		case inOrder.MatchString(t.word) && together(i) && thenWord.MatchString(all[i+1].word):
			lost[i], lost[i+1] = true, true
			if i > 0 && together(i-1) && (all[i-1].word == "o" || all[i-1].word == "bu") {
				lost[i-1] = true
			}
		}
	}

	var found [][2]int
	for i := 0; i < len(all); i++ {
		if !lost[i] {
			continue
		}
		// "Son" belongs to the number after it: "Son 3 ayda".
		first := i
		if i > 0 && all[i-1].word == "son" && coverOf(all[i-1]) == bare && together(i-1) && anyNumber.MatchString(all[i].word) {
			first--
		}
		// On to the next lost word over at most two everyday ones, and to the
		// word that finishes the phrase: "almış" + "olanlara".
		last := i
		for next := i + 1; next < len(all) && next <= last+3 && together(next-1) && (lost[next] || coverOf(all[next]) < used); next++ {
			if lost[next] || (next == last+1 && (person.MatchString(all[next].word) || helper.MatchString(all[next].word))) {
				last = next
			}
		}
		found = append(found, [2]int{all[first].from, all[last].to})
		i = last
	}
	return found
}

// How far the plan accounts for a word.
const (
	bare    = iota // nothing covers it
	shaped         // the topic or the tone
	offered        // the promise
	used           // a rule about who, the channel, a ban
	settled        // a question, a note
)

// mayMatter says whether words that the model says it did not use may change
// who gets the message, the channel or the promise. The words decide, by the
// lists of leftover, and not what the model says of them. Words about the
// tone, the hour or what the message tells do not matter here, and neither do
// those about consent: the system alone decides that. from and to are where
// the words stand in the brief.
func mayMatter(brief string, from, to int, cities map[string]bool) bool {
	phrase := brief[from:to]
	if slices.ContainsFunc(quantitiesOf(phrase), func(q quantity) bool { return q.sort != bareNumber }) || born.MatchString(plain(phrase)) {
		return true
	}
	for city := range cities {
		if holds(words(phrase), words(city)) {
			return true
		}
	}
	all := tokensOf(brief)
	named := func(channel *regexp.Regexp) bool {
		return slices.ContainsFunc(all, func(t token) bool { return channel.MatchString(t.word) })
	}
	both := named(bySMS) && named(byEmail)
	for i, t := range all {
		if t.to <= from || to <= t.from {
			continue
		}
		next := ""
		if i+1 < len(all) {
			next = all[i+1].word
		}
		permission := (i > 0 && consent.MatchString(all[i-1].word)) || (i > 1 && consent.MatchString(all[i-2].word))
		switch {
		case !both && (bySMS.MatchString(t.word) || byEmail.MatchString(t.word)), otherWay.MatchString(t.word),
			only.MatchString(t.word), ifWord.MatchString(t.word) && t.word != "bursa",
			notKept.MatchString(t.word), inOrder.MatchString(t.word) && thenWord.MatchString(next),
			narrows.MatchString(t.word), promises.MatchString(t.word), goodsAt.MatchString(t.word), dweller.MatchString(t.suffix):
			return true
		case filler.MatchString(t.word), permission:
		case whom(t.word, next), toMany.MatchString(t.word) && !goods.MatchString(t.word), deedOf(all, i).what != "":
			return true
		}
	}
	return false
}

// whom says whether a word inside the topic, the tone or the promise says who
// gets the message: "almayanlara", "uğramayan", "aktif" before "üyelere". A
// promise may name products in the plural ("montlara %20 indirim").
func whom(word, next string) bool {
	if person.MatchString(word) {
		return false
	}
	return doers.MatchString(word) || undone.MatchString(word) || (which.MatchString(word) && person.MatchString(next))
}

// elsewhere says whether a word is one that a topic or a tone cannot carry
// out: another channel, a day or an hour, a condition, a number, "only".
func elsewhere(word string) bool {
	return bySMS.MatchString(word) || byEmail.MatchString(word) || otherWay.MatchString(word) || day.MatchString(word) ||
		anyNumber.MatchString(word) || only.MatchString(word) || (ifWord.MatchString(word) && word != "bursa")
}

// plain is a text in small letters without the letters of the Turkish
// alphabet that a marketer in a hurry leaves out: "Kadınlara" and "kadinlara"
// are the same word. folded is a pattern to look for in such a text.
func plain(text string) string { return strings.ToLower(withoutTurkish.Replace(text)) }

func folded(pattern string) *regexp.Regexp {
	return regexp.MustCompile(withoutTurkish.Replace(pattern))
}

var withoutTurkish = strings.NewReplacer("ı", "i", "İ", "i", "ş", "s", "Ş", "s", "ğ", "g", "Ğ", "g", "ü", "u", "Ü", "u", "ö", "o", "Ö", "o", "ç", "c", "Ç", "c")

const (
	// What a noun may carry and stay the same noun: plural, whose, case. Not
	// "-li" and "-siz": "indirimli" says something else than "indirim".
	ending = `(?:l[ae]r)?(?:[ıu]?m[ıu]z|[ıu]m|s?[ıu]n?|n[ıu]z)?(?:[yn]?[ae]|[yn]?[ıu]|[dt][ae]n?|[yn]?l[ae]|n?[ıu]n)?`
	// What a verb carries when somebody asks for something or plans it. None
	// of them is a negation, so a negated verb is never passed over.
	asking = `(?:y?[ıu]n(?:[ıu]z)?|y?[ae]l[ı]m|(?:[ıu]?l)?s[ıu]n(?:l[ae]r)?|y?[ae]c[ae][ğk]\p{L}*|[ıu]yor\p{L}*|m[ae]k|m[ae]l[ı]\p{L}*|y?[ae]b[ı]l[ı]r\p{L}*|[ıuae]?r|[ıuae]?r[ı]z|[ıu]p)?`

	people  = `(?:müşteri|üye|kullanıcı|kişi|insan)` + ending
	helpers = `(?:olan|yapan|eden|veren|olmuş|yapmış|etmiş|vermiş)(?:l[ae]r)?(?:[ae]|[ı]n?|[dt][ae]n)?`
)

var (
	tokens = regexp.MustCompile(`https?://\S+|%?\d+(?:[.,–-]\d+)*(?:['’]?\p{L}+)?|\p{L}+(?:['’-]\p{L}+)*`)
	person = folded(`^` + people + `$`)
	helper = folded(`^` + helpers + `$`)

	filler = folded(`^(?:` + strings.Join([]string{
		people, helpers,
		// What is asked for, and how it should be.
		`(?:mesaj|metin|metn|kampanya|duyuru|bildirim|hatırlatma|bilgilendirme|bilgi|haber|tanıtım|içeri[kğ]|teklif|fırsat|davet|tebrik|kutlama|teşekkür|özür|selam|indirim|ürün|dil|üslup|üslub|ton|tarz)` + ending,
		`özel|özellikle|güzel|hoş|kısa|kısaca|öz|sade|samimi|sıcak|içten|resmi|kibar|nazik|nazikçe|kurumsal|ciddi|eğlenceli|esprili|neşeli|etkili|harika|süper|değerli|sevgili|geçerli|uygun|emoji`,
		// To ask for it.
		`(?:gönder|yolla|ilet|duyur|bildir|ver|hazırla|yaz|oluştur|tanıt|paylaş|anlat|hatırlat|sun|at|başlat|düzenle|planla|kutla|söyle|yap|et|ed|ol|belirle|seç|kullan|bırak|tut|ulaş)` + asking,
		`diye|istiyoru[mz]|iste(?:rim|riz|dim|dik)|lütfen|rica|merhaba|hemen|şimdi`,
		// Words that join the others.
		`ve|veya|ya|yahut|ile|ama|fakat|ancak|hem|ki|de|da|mi|mu|mısın|mısınız|misiniz|için|göre|kadar|gibi|olarak|üzere|dair|ilgili|hakkında|sonra|önce|önceden|daha|en|çok|son|ilk|toplam|toplamda`,
		`bir|bu|şu|o|bunu|bunun|buna|onu|onlara|onları|her|tüm|bütün|hepsi|hepsine|herkes|herkese|herkesi|şekilde|biçimde|şey|biz|bizim|bize|bizden|ben|bana|benim|sen|sana|siz|size|sizin`,
	}, `|`) + `)$`)

	// Those who do, or do not do, something: "harcayanlara", "almayanlar için".
	doers  = folded(`^\p{L}+[ae]nl[ae]r[aeı]?$`)
	undone = folded(`^\p{L}+m[ae](?:y[ae]n|mış)`)
	toMany = folded(`^\p{L}+l[ae]r(?:ımız)?[ae]$`)
	// What tells one customer from another when it stands before "müşteri".
	which = folded(`^(?:yeni|eski|özel|vip|aktif|pasif|düzenli|sadık|iyi|genç|kadın|erkek|\p{L}+(?:l[ıu]|s[ıu]z|[dt][ae]ki|m[ıu]ş))$`)
	// The plurals a topic may name: they are no people.
	goods = folded(`^(?:elbise|giyim|ayakkabı|çanta|aksesuar|koleksiyon|sezon|alışveriş|sipariş)`)

	anyNumber = folded(`^%?\d|^yüzde|^(?:tek|iki|üç|dört|beş|altı|yedi|sekiz|dokuz|on|yirmi|otuz|kırk|elli|altmış|yetmiş|seksen|doksan|yüz|bin)$`)
	times     = folded(`^(?:kere|kez|defa)`)
	units     = folded(`^(?:gün|hafta|ay|yıl)(?:d[ıu]r|l[ıu]k|[dt][ae]n?|[ae])?$|^(?:ürün|sipariş|alışveriş|müşteri|kişi)`)

	bySMS    = folded(`^sms(?:i|le)?$`)
	byEmail  = folded(`^e?-?(?:posta|mail)` + ending + `$`)
	otherWay = folded(`^(?:instagram|insta|whatsapp|facebook|twitter|tiktok|telegram|story|hikaye|push|arama|telefon|reklam)\p{L}*$`)
	day      = folded(`^(?:yarın|dün|pazartesi|salı|çarşamba|perşembe|cuma|cumartesi|pazar|saat)(?:[yn]?[aeı]|[dt][ae]n?|l[ae]rı?)?$`)
	// "Güneşliyse", "varsa", "alırsa", "eğer".
	ifWord = folded(`^eğer$|^\p{L}+(?:[ıu]ys[ae]|[rk]s[ae])$`)
	only   = folded(`^(?:sadece|yalnız|yalnızca|hariç|dışında|haricinde)$`)

	// A cancelled order and a return: the data has neither. And what may be
	// said of them before the next thought begins.
	notKept   = folded(`^(?:iptal|iade)`)
	ofNotKept = folded(`^(?:ve|veya|iptal\p{L}*|iade\p{L}*|ed\p{L}*|et\p{L}*|yapan|yapmış|yapmayan|yapmamış|olan|olmayan|sipariş\p{L}*|ürün\p{L}*|say\p{L}*|hariç|dışında|haricinde)$`)
	// One thing after another: "o eklemeden sonra", "aldıktan sonra".
	inOrder  = folded(`^(?:(?:ekle|at|koy|al|yap|ver)(?:m[ae]|[dt][ıu]k)|sipariş\p{L}*|alışveriş\p{L}*)[dt][ae]n$`)
	thenWord = folded(`^(?:sonra|önce|beri|itibaren)`)

	// More words that narrow an audience, for mayMatter.
	narrows  = folded(`^(?:alışveriş|sipariş|sepet|geçen$|geçmiş$|süredir|zamandır|hiç$|hiçbir$|yarısı|çeyre|bazı|çoğu|birkaç$)`)
	promises = folded(`^(?:indirim|ücretsiz|bedava|hediye|kupon|taksit|çekiliş|puan|kargo|yüzde)`)
	goodsAt  = folded(`^(?:elbise|giyim|ayakkabı|çanta|aksesuar)\p{L}*[dt][ae]$`)
	dweller  = folded(`^[dt][ae]ki`)
	born     = folded(`doğum günü (?:\p{L}+ )*ol(?:an|up)`)
)
