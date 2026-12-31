package campaign

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/db"
	"campaign/internal/llm"
)

// A campaign may have a second text on each of its channels: B beside A, for
// an A/B test. The marketer asks for it; without it nothing is different.
// Which person gets which is written into the list of recipients (share), so
// it is settled before the approval and never asked again: a message carries
// the id of its text through every try and every worker.

// keyed is, in SQL, what a text is called in a request: "sms" and "email"
// for the first texts, "sms-b" and "email-b" for the second ones.
const keyed = "(channel || CASE WHEN second THEN '-' || lower(variant) ELSE '' END)"

// channelOf is the channel a key begins with.
func channelOf(key string) string {
	channel, _, _ := strings.Cut(key, "-")
	return channel
}

// KindAB is the kind of second text there is: another version of the first.
const KindAB = "ab"

// Second is the second texts of a campaign as the screen shows them.
type Second struct {
	Kind  string     `json:"kind"`
	Texts []TextView `json:"texts"`
	Notes []Note     `json:"notes"`
	// Why the two cannot be approved together, in a sentence; "" when they
	// can. Stale: a first text was changed since the second was written.
	Problem string `json:"problem"`
	Stale   bool   `json:"stale"`
	// How many people of the list get the first text and the second one.
	// After the approval those who got no message after all are left out.
	First Channels `json:"first"`
	Other Channels `json:"other"`
}

// AskSecond is what the marketer does about the second texts, for the
// version on their screen: "write" them (again, when they are out of date),
// "keep" them beside a first text that was changed, or "remove" them.
type AskSecond struct {
	Version int    `json:"version"`
	Do      string `json:"do"`
}

const (
	staleText = "A metni değişti; B onun eski hâline göre yazılmıştı. B'yi oku: yeniden yazdır, böyle kalsın de ya da kaldır."
	sameText  = "A ile B aynı metin. Birini değiştir ya da B'yi kaldır."
)

// share says who of the list gets the second text: nobody while there is
// none, half of the people when there is one. The half is drawn by a hash of
// the campaign and the person, separately among those who get both messages,
// only the SMS and only the e-mail, so that each channel is split in half
// too; a person gets the same version on both. The caller holds the
// campaign's row.
//
// The people are looked up in a set (IN), not joined: right after the list
// is written the database takes it for one row, and a join over it compared
// everybody with everybody, ten seconds for 5,000 people.
func share(ctx context.Context, tx pgx.Tx, id int64) error {
	var two bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM texts WHERE campaign_id = $1 AND second)", id).Scan(&two); err != nil {
		return err
	}
	if !two {
		_, err := tx.Exec(ctx, "UPDATE recipients SET second = false WHERE campaign_id = $1 AND second", id)
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE recipients SET second = customer_id IN (SELECT customer_id FROM (
			SELECT customer_id, row_number() OVER (ORDER BY string_agg(channel, ',' ORDER BY channel), md5($1::text || ':' || customer_id), customer_id) AS place
			FROM recipients WHERE campaign_id = $1 GROUP BY customer_id) placed WHERE place % 2 = 0)
		WHERE campaign_id = $1`, id)
	return err
}

// getsSecond says whether a person gets the second text of a campaign.
func getsSecond(ctx context.Context, conn querier, id, person int64) (second bool, err error) {
	err = conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM recipients WHERE campaign_id = $1 AND customer_id = $2 AND second)", id, person).Scan(&second)
	return second, err
}

// problemOf says what is wrong with the two texts of a campaign together.
func problemOf(ctx context.Context, conn querier, id int64) (problem string, stale bool, err error) {
	var same bool
	err = conn.QueryRow(ctx, `SELECT coalesce(bool_or(b.made_for IS DISTINCT FROM jsonb_build_object('subject', a.subject, 'body', a.body)), false),
			coalesce(bool_or(a.subject = b.subject AND a.body = b.body), false)
		FROM texts a JOIN texts b ON b.campaign_id = a.campaign_id AND b.channel = a.channel AND b.second
		WHERE a.campaign_id = $1 AND NOT a.second`, id).Scan(&stale, &same)
	switch {
	case stale:
		problem = staleText
	case same:
		problem = sameText
	}
	return problem, stale, err
}

// pairStops adds what is wrong with the two texts together to the findings
// that stop an approval.
func pairStops(ctx context.Context, tx pgx.Tx, id int64, stopped []Finding) ([]Finding, error) {
	problem, _, err := problemOf(ctx, tx, id)
	if problem != "" {
		stopped = append(stopped, Finding{Code: "second", Text: problem, Hard: true, Stops: true})
	}
	return stopped, err
}

// lay puts the texts of a campaign into its view: the first ones as they
// always were, the second ones beside them, each with its notes.
func lay(ctx context.Context, pool querier, plan *Plan, view *View, texts []TextView) (err error) {
	second := Second{Kind: KindAB, Texts: []TextView{}}
	for _, text := range texts {
		if text.Key == text.Channel {
			view.Texts = append(view.Texts, text)
		} else {
			second.Texts = append(second.Texts, text)
		}
	}
	if view.Notes, err = notesOf(ctx, pool, plan, *view, view.Texts); err != nil || len(second.Texts) == 0 {
		return err
	}
	if second.Notes, err = notesOf(ctx, pool, plan, *view, second.Texts); err != nil {
		return err
	}
	if second.Problem, second.Stale, err = problemOf(ctx, pool, view.ID); err != nil {
		return err
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE channel = 'sms' AND NOT second), count(*) FILTER (WHERE channel = 'email' AND NOT second),
			count(*) FILTER (WHERE channel = 'sms' AND second), count(*) FILTER (WHERE channel = 'email' AND second)
		FROM recipients WHERE campaign_id = $1 AND dropped = ''`, view.ID).
		Scan(&second.First.SMS, &second.First.Email, &second.Other.SMS, &second.Other.Email); err != nil {
		return err
	}
	view.Second = &second
	return nil
}

// ChangeSecond does what the marketer asks about the second texts. Like
// every change of a text it is for the version on their screen, and only
// while the campaign waits for the approval.
func ChangeSecond(ctx context.Context, pool *pgxpool.Pool, writer Reviser, id int64, ask AskSecond) error {
	var sql string
	switch ask.Do {
	case "write":
		return writeSecond(ctx, pool, writer, id, ask.Version)
	case "keep":
		sql = `UPDATE texts b SET made_for = jsonb_build_object('subject', a.subject, 'body', a.body)
			FROM texts a WHERE b.campaign_id = $1 AND b.second AND a.campaign_id = $1 AND a.channel = b.channel AND NOT a.second`
	case "remove":
		sql = "DELETE FROM texts WHERE campaign_id = $1 AND second"
	default:
		return ErrNoSuch
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := open(ctx, tx, id, ask.Version); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, sql, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNoSuch
		}
		if err := share(ctx, tx, id); err != nil {
			return err
		}
		return changed(ctx, tx, id)
	})
}

// writeSecond has the model write the second texts: all of them, or, when
// some are out of date, those. Each is held to what the first one says
// (keeping) and must not be the first one again. The campaign is not held
// while the model works, and nothing is stored unless every text passed and
// the campaign is still the one that was seen.
func writeSecond(ctx context.Context, pool *pgxpool.Pool, writer Reviser, id int64, version int) error {
	ctx, stop := context.WithTimeout(ctx, reviseTimeout)
	defer stop()
	type pair struct {
		channel string
		first   stands
		second  llm.Text
		by      string
		// Findings of the first text that the marketer has let stand.
		accepted []string
		err      error
	}
	var pairs []pair
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		campaign, err := open(ctx, tx, id, version)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT a.channel, a.subject, a.body, a.edited, a.accepted FROM texts a
			LEFT JOIN texts b ON b.campaign_id = a.campaign_id AND b.channel = a.channel AND b.second
			WHERE a.campaign_id = $1 AND NOT a.second ORDER BY
				b.made_for IS NOT DISTINCT FROM jsonb_build_object('subject', a.subject, 'body', a.body), a.id`, id)
		if err != nil {
			return err
		}
		pairs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (pair, error) {
			p := pair{first: campaign}
			return p, row.Scan(&p.channel, &p.first.subject, &p.first.body, &p.first.edited, &p.first.accepted)
		})
		if err != nil {
			return err
		}
		// The ones that are out of date stand first; with none all are written.
		var fresh int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM texts a JOIN texts b ON b.campaign_id = a.campaign_id AND b.channel = a.channel AND b.second
			WHERE a.campaign_id = $1 AND NOT a.second AND b.made_for = jsonb_build_object('subject', a.subject, 'body', a.body)`, id).Scan(&fresh); err != nil {
			return err
		}
		if fresh < len(pairs) {
			pairs = pairs[:len(pairs)-fresh]
		}
		return nil
	}); err != nil {
		return err
	}
	for _, p := range pairs {
		if f := stops(judged(p.first.plan, Theirs(p.first.brief, p.first.answers), p.channel, p.first.subject, p.first.body, p.first.edited, p.first.accepted)); f != nil {
			return Unrevised{"Önce A metninde bekleyen bulguyu çöz; B ona göre yazılır."}
		}
	}
	var writing sync.WaitGroup
	for i := range pairs {
		p := &pairs[i]
		writing.Go(func() {
			p.second, p.by, p.accepted, p.err = another(ctx, writer, p.channel, p.first)
			if p.err != nil {
				log.Printf("second: campaign %d, %s: %v", id, p.channel, p.err)
			}
		})
	}
	writing.Wait()
	for _, p := range pairs {
		if p.err != nil {
			return p.err
		}
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := open(ctx, tx, id, version); err != nil {
			return err
		}
		for _, p := range pairs {
			if _, err := tx.Exec(ctx, `INSERT INTO texts (campaign_id, channel, variant, subject, body, status, written_by, accepted, made_for)
				VALUES ($1, $2, 'B', $3, $4, 'ready', $5, $6, jsonb_build_object('subject', $7::text, 'body', $8::text))
				ON CONFLICT (campaign_id, channel, language, variant) DO UPDATE SET subject = excluded.subject, body = excluded.body, written_by = excluded.written_by,
					accepted = excluded.accepted, made_for = excluded.made_for, edited = false, corrected = '[]',
					earlier = texts.earlier || jsonb_build_array(jsonb_build_object('subject', texts.subject, 'body', texts.body,
						'written_by', texts.written_by, 'edited', texts.edited, 'accepted', texts.accepted, 'corrected', texts.corrected))`,
				id, p.channel, p.second.Subject, p.second.Body, p.by, p.accepted, p.first.subject, p.first.body); err != nil {
				return err
			}
		}
		if err := share(ctx, tx, id); err != nil {
			return err
		}
		return changed(ctx, tx, id)
	})
}

// another asks for the second version of one text, Attempts times at most.
func another(ctx context.Context, writer Reviser, channel string, first stands) (text llm.Text, by string, accepted []string, err error) {
	asked, keeps := askedFor(first), keeping(first, channel)
	for attempt := 1; ; attempt++ {
		text, by, err = writer.Another(ctx, channel, asked, llm.Text{Subject: first.subject, Body: first.body})
		if err != nil {
			return text, by, nil, errors.Join(Unrevised{"B yazılamadı. " + whyNot(err) + " A olduğu gibi duruyor."}, err)
		}
		text.Subject, text.Body = tidy(channel, withoutName(text.Subject), text.Body)
		var why, forModel []string
		why, forModel, accepted = keeps(text.Subject, text.Body)
		if text.Body == first.body {
			why = append(why, "A ile aynı metin geldi.")
			forModel = append(forModel, "This is the first version again. Write another one.")
		}
		if len(why) == 0 {
			return text, by, accepted, nil
		}
		if attempt == Attempts {
			what := "SMS"
			if channel == db.Email {
				what = "e-posta"
			}
			return text, by, nil, Unrevised{"B için yazılan " + what + " kontrolden geçmedi, B eklenmedi. " + strings.Join(why, " ")}
		}
		asked.Draft, asked.Feedback = text, strings.Join(forModel, "\n")
	}
}
