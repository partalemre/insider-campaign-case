package campaign

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
	"campaign/internal/llm"
)

// Reviser is the model when the marketer wishes a written text otherwise.
type Reviser interface {
	Revise(ctx context.Context, channel string, asked llm.Asked, text llm.Text, wish string) (llm.Revision, string, error)
	// Another writes a second version of a text for an A/B test.
	Another(ctx context.Context, channel string, asked llm.Asked, text llm.Text) (llm.Text, string, error)
}

// reviseTimeout is the longest one wish may take, with every correction.
const reviseTimeout = 2 * time.Minute

// Unrevised means that a wish changed nothing: the text stands as it was.
// Why is a sentence for the marketer.
type Unrevised struct{ Why string }

func (u Unrevised) Error() string { return "the text was not revised: " + u.Why }

// What a wish that is not about the style is told.
const (
	onTheAudienceStep = "Metne dokunmadım. Kitle, indirim ve kanal bu kutudan değişmez: bunu Kitle adımında değiştir."
	sameAddress       = "Metne dokunmadım. “Sen” ya da “siz” iki mesajda da aynıdır ve isteğinden gelir: isteğine “siz diye yaz” ekle."
	notUnderstood     = "Bunu bir üslup isteği olarak anlayamadım, metne dokunmadım. “Daha kısa”, “daha samimi” ya da “daha resmi” gibi yazabilirsin."
	alreadySo         = "Metinde bunun için değişecek bir şey bulamadım; metin aynı kaldı."
)

// A wish about who, how much or by which channel, in the plain forms people
// write it in. Code says so without asking the model; for every other form
// the model says it, and whatever it says, a text cannot change any of the
// three: the people, the channel and the promise come from the plan, and
// Check and lost hold the text to the promise.
var planWish = regexp.MustCompile(`(herkese|\p{L}+(lara|lere))( da| de)? (gönder|gitsin|yolla|at\b|yaz\b)` +
	`|(sadece|yalnız|yalnızca) (sms|e-?posta|e-?mail|mail)( ile| olarak)? (gönder|gitsin|yolla|at\b|olsun)` +
	`|(sms|e-?posta|e-?mail|mail)('?\p{L}{1,3})? (gönderme|gitmesin|yollama|iptal)` +
	`|indirim\p{L}* (artır|arttır|azalt|düşür|yükselt|kaldır|çıkar|iptal|değiştir|olmasın|yazma\b)`)

// aboutThePlan says whether a wish wants something the plan decides: one of
// the forms above, or a percentage that the marketer has not promised.
func aboutThePlan(wish, theirs string) bool {
	small := lower(wish)
	for _, n := range percentsOf(small) {
		if !saysPercent(theirs, n, false) {
			return true
		}
	}
	return planWish.MatchString(small)
}

// Wish is what the marketer types under a text: how it should sound, for the
// version on their screen.
type Wish struct {
	Version int    `json:"version"`
	Wish    string `json:"wish"`
}

// stands is a text of a campaign as it is stored, with what decides whether
// it may change.
type stands struct {
	brief, subject, body string
	plan                 Plan
	answers              []Answer
	edited               bool
	accepted             []string
}

// mayChange reads a text and holds the campaign's row for the rest of the
// transaction: a text changes only while the campaign waits for approval,
// and only for the version on the screen of whoever asks, as in ChangeText.
func mayChange(ctx context.Context, tx pgx.Tx, id int64, key string, version int) (stands, error) {
	s, err := open(ctx, tx, id, version)
	if err != nil {
		return s, err
	}
	err = tx.QueryRow(ctx, "SELECT subject, body, edited, accepted FROM texts WHERE campaign_id = $1 AND "+keyed+" = $2", id, key).
		Scan(&s.subject, &s.body, &s.edited, &s.accepted)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, ErrNoSuch
	}
	return s, err
}

// open is mayChange without a text: the campaign's own part.
func open(ctx context.Context, tx pgx.Tx, id int64, version int) (stands, error) {
	var s stands
	var status string
	var now int
	var plan *Plan
	err := tx.QueryRow(ctx, "SELECT brief, status, version, plan, answers FROM campaigns WHERE id = $1 FOR UPDATE", id).
		Scan(&s.brief, &status, &now, &plan, &s.answers)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return s, ErrNotFound
	case err != nil:
		return s, err
	case status == Sending || status == Done:
		return s, ErrSettled
	case status == Scheduled:
		return s, ErrWaits // approved for a later hour (schedule.go)
	case status != Ready || plan == nil || now != version:
		return s, ErrChanged
	}
	s.plan = *plan
	return s, nil
}

// keeping returns the question asked of every text that the model writes for
// one that stands: what is wrong with it, in sentences for the marketer and
// for the model, and which findings of the old text it may keep. Wrong is
// whatever the check finds that it did not find in the old one, and a
// promise, a date or the name that was there and is gone.
func keeping(old stands, channel string) func(subject, body string) (why, forModel, accepted []string) {
	theirs := Theirs(old.brief, old.answers)
	had := judged(old.plan, theirs, channel, old.subject, old.body, old.edited, old.accepted)
	claims := Claims(old.plan, old.brief, old.answers, channel, old.subject, old.body)
	return func(subject, body string) (why, forModel, accepted []string) {
		accepted = []string{}
		for _, f := range judged(old.plan, theirs, channel, subject, body, false, nil) {
			before := slices.IndexFunc(had, func(other Finding) bool { return other.key() == f.key() })
			switch {
			case f.Hard || before < 0:
				why, forModel = append(why, f.Text), append(forModel, f.forModel)
			case !had[before].Stops:
				// It stood in the old text and the marketer let it: they wrote
				// it, or accepted it.
				accepted = append(accepted, f.key())
			}
		}
		for _, words := range lost(claims, subject, body) {
			why = append(why, "“"+words+"” metinden düşmüş; o, isteğindeki söz.")
			forModel = append(forModel, fmt.Sprintf("The text no longer says %q, which the brief promises. Keep it.", words))
		}
		if strings.Contains(old.body, "{{first_name}}") && !strings.Contains(body, "{{first_name}}") {
			why = append(why, "Selamdaki ad düşmüş.")
			forModel = append(forModel, "The greeting lost the placeholder {{first_name}}. Keep it.")
		}
		return why, forModel, accepted
	}
}

// changed counts a change of a text. The people do not change with a text:
// the list stays, as the list of the new version.
func changed(ctx context.Context, tx pgx.Tx, id int64) error {
	_, err := tx.Exec(ctx, `UPDATE campaigns SET version = version + 1,
		listed_version = CASE WHEN listed_version = version THEN version + 1 END WHERE id = $1`, id)
	return err
}

// Revise changes one text at the marketer's wish. The model is given the
// text and the wish and changes only what the wish is about; then the same
// check that every text passes looks at it, without the wish: what is typed
// under a text promises nothing. A text that has something wrong the old one
// did not have, or that has lost a promise, goes back to the model with the
// reason, Attempts times in all, and then the old text stays (Unrevised).
//
// The campaign is not held while the model works. The new text is stored only
// if the version is still the one the wish was made for; the old one is kept
// beside it (GoBack).
func Revise(ctx context.Context, pool *pgxpool.Pool, reviser Reviser, id int64, key string, wish Wish) error {
	channel := channelOf(key)
	ctx, stop := context.WithTimeout(ctx, reviseTimeout)
	defer stop()
	said := strings.Join(strings.Fields(wish.Wish), " ")
	if said == "" || utf8.RuneCountInString(said) > MaxAnswerLength {
		return ErrNoSuch
	}
	var old stands
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) (err error) {
		old, err = mayChange(ctx, tx, id, key, wish.Version)
		return err
	}); err != nil {
		return err
	}
	theirs := Theirs(old.brief, old.answers)
	if aboutThePlan(said, theirs) {
		return Unrevised{onTheAudienceStep}
	}
	keeps := keeping(old, channel)

	asked := askedFor(old)
	var subject, body, model string
	var accepted []string
	for attempt := 1; ; attempt++ {
		revised, by, err := reviser.Revise(ctx, channel, asked, llm.Text{Subject: old.subject, Body: old.body}, said)
		if err != nil {
			log.Printf("revise: campaign %d, %s: %v", id, channel, err)
			return Unrevised{whyNot(err) + " Metin aynı kaldı."}
		}
		switch revised.About {
		case llm.AboutStyle:
		case llm.AboutAudience, llm.AboutOffer, llm.AboutChannel:
			return Unrevised{onTheAudienceStep}
		case llm.AboutAddress:
			return Unrevised{sameAddress}
		default:
			return Unrevised{notUnderstood}
		}
		subject, body = tidy(channel, withoutName(revised.Subject), revised.Body)
		model = by
		if subject == old.subject && body == old.body {
			return Unrevised{alreadySo}
		}
		var why, forModel []string
		why, forModel, accepted = keeps(subject, body)
		if len(why) == 0 {
			break
		}
		if attempt == Attempts {
			return Unrevised{"Düzeltilen metin kontrolden geçmedi, eskisi duruyor. " + strings.Join(why, " ")}
		}
		asked.Draft, asked.Feedback = llm.Text{Subject: subject, Body: body}, strings.Join(forModel, "\n")
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := mayChange(ctx, tx, id, key, wish.Version); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE texts SET earlier = earlier || jsonb_build_array(jsonb_build_object('subject', subject, 'body', body,
				'written_by', written_by, 'edited', edited, 'accepted', accepted, 'corrected', corrected)),
				subject = $3, body = $4, written_by = $5, edited = false, accepted = $6, corrected = '[]'
			WHERE campaign_id = $1 AND `+keyed+` = $2`, id, key, subject, body, model, accepted); err != nil {
			return err
		}
		return changed(ctx, tx, id)
	})
}

// GoBack puts back the text that stood before the last revision, with what
// was known about it: who wrote it, and what the marketer accepted in it.
func GoBack(ctx context.Context, pool *pgxpool.Pool, id int64, key string, seen int) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := mayChange(ctx, tx, id, key, seen); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE texts SET subject = earlier->-1->>'subject', body = earlier->-1->>'body', written_by = earlier->-1->>'written_by',
				edited = (earlier->-1->>'edited')::boolean, accepted = earlier->-1->'accepted', corrected = earlier->-1->'corrected', earlier = earlier - -1
			WHERE campaign_id = $1 AND `+keyed+` = $2 AND jsonb_array_length(earlier) > 0`, id, key)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNoSuch
		}
		return changed(ctx, tx, id)
	})
}

// askedFor is what the model is told about a campaign whose text it revises:
// what it was told when it wrote the text (PrepareLoop).
func askedFor(s stands) llm.Asked {
	asked := llm.Asked{Brief: s.brief, Address: Address(Theirs(s.brief, s.answers)),
		SMSRoom: SMSLimit - utf8.RuneCountInString(Footer(db.SMS)) - NameRoom + len("{{first_name}}")}
	for _, answer := range s.answers {
		asked.Answers = append(asked.Answers, llm.Answer{Question: answer.Question, Answer: answer.Answer})
	}
	for _, r := range s.plan.Rules {
		if r.Kind == KindOffer {
			asked.Offer = r.Text
		}
		asked.NoDiscount = asked.NoDiscount || r.Kind == KindNoOffer
	}
	return asked
}

// Note is what the screen says beside a text that is ready: what its words
// rest on, and how many earlier texts "Eskiye dön" can take back.
type Note struct {
	Channel string  `json:"channel"`
	Claims  []Claim `json:"claims"`
	Earlier int     `json:"earlier"`
}

// notesOf is the notes of texts of a view, in their order.
func notesOf(ctx context.Context, pool querier, plan *Plan, view View, texts []TextView) ([]Note, error) {
	notes := []Note{}
	if plan == nil {
		return notes, nil
	}
	rows, err := pool.Query(ctx, "SELECT id, jsonb_array_length(earlier) FROM texts WHERE campaign_id = $1", view.ID)
	if err != nil {
		return nil, err
	}
	earlier := map[int64]int{}
	var id int64
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&id, &n}, func() error { earlier[id] = n; return nil }); err != nil {
		return nil, err
	}
	for _, text := range texts {
		if text.Status == "ready" {
			notes = append(notes, Note{Channel: text.Channel, Earlier: earlier[text.ID],
				Claims: claimsOnce(*plan, view.Brief, view.Answers, text.Channel, text.Subject, text.Body)})
		}
	}
	return notes, nil
}

// The live view is made four times a second and the claims of a text are the
// same every time, so what was found for the last texts is kept. It is no
// state: the same question has the same answer, and it can be thrown away.
var kept = struct {
	sync.Mutex
	claims map[string][]Claim
}{claims: map[string][]Claim{}}

func claimsOnce(plan Plan, brief string, answers []Answer, channel, subject, body string) []Claim {
	question, _ := json.Marshal([]any{plan, brief, answers, channel, subject, body})
	kept.Lock()
	claims, known := kept.claims[string(question)]
	kept.Unlock()
	if known {
		return claims
	}
	claims = Claims(plan, brief, answers, channel, subject, body)
	kept.Lock()
	defer kept.Unlock()
	if len(kept.claims) >= 200 {
		clear(kept.claims)
	}
	kept.claims[string(question)] = claims
	return claims
}
