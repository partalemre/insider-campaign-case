package campaign

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"campaign/internal/db"
)

// querier is a pool or a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// query collects the values of a statement, so that every value travels as a
// parameter and none is ever pasted into the SQL text.
type query struct{ args []any }

func (q *query) arg(value any) string {
	q.args = append(q.args, value)
	return fmt.Sprintf("$%d", len(q.args))
}

// conditions has one condition on a customer c for each audience rule, in the
// order of the rules, under the rule's number (counted from 1, as the screen
// counts them). They are built from the closed list of rule kinds; nothing
// the model wrote becomes SQL. "The last N days" starts at midnight in
// Istanbul, N days ago.
//
// Who gets a message, how many people are left after each rule and why one
// person is out are all asked with these same conditions.
type condition struct {
	rule int
	sql  string
}

func (q *query) conditions(rules []Rule, now time.Time) []condition {
	var conditions []condition
	for i, r := range rules {
		switch r.Kind {
		case KindEvent:
			not := ""
			if r.Negated {
				not = "NOT "
			}
			// The customers who did it are listed once, and not looked up
			// again for every customer: asked inside an expression, as
			// "failed" asks it, a lookup per customer took 40 times longer.
			conditions = append(conditions, condition{i + 1, fmt.Sprintf(
				"c.id %sIN (SELECT e.customer_id FROM customer_events e WHERE e.kind = %s AND e.occurred_at >= %s)",
				not, q.arg(r.Event), q.arg(db.DayStart(now, r.Days)))})
		case KindCity:
			conditions = append(conditions, condition{i + 1, "c.city = " + q.arg(r.City)})
		}
	}
	return conditions
}

// matches is the condition that a customer c fits every audience rule.
func (q *query) matches(rules []Rule, now time.Time) string {
	all := []string{"true"}
	for _, c := range q.conditions(rules, now) {
		all = append(all, c.sql)
	}
	return strings.Join(all, " AND ")
}

// failed is, for a customer c, the number of the first audience rule they do
// not fit, and 0 when they fit them all.
func (q *query) failed(rules []Rule, now time.Time) string {
	cases := ""
	for _, c := range q.conditions(rules, now) {
		cases += fmt.Sprintf("WHEN NOT (%s) THEN %d ", c.sql, c.rule)
	}
	if cases == "" {
		return "0"
	}
	return "CASE " + cases + "ELSE 0 END"
}

// reachable is the condition that a customer c may be sent a message on a
// channel: they said yes to it and have an address for it. A refusal and a
// missing consent record both fail it. This is added by code to every
// channel, whatever the plan says.
func reachable(channel string) string {
	address := "c.phone"
	if channel == db.Email {
		address = "c.email"
	}
	return fmt.Sprintf(`(%s IS NOT NULL AND EXISTS (SELECT 1 FROM consents k
		WHERE k.customer_id = c.id AND k.channel = '%s' AND k.status = 'granted'))`, address, channel)
}

// Count says how many people the rules match, how many are left after each
// rule, and what the matching people may be sent. Every number comes from the
// same rows, one per customer, so they cannot disagree: the four groups add
// up to the matching people, and a channel's recipients are two of them.
func Count(ctx context.Context, conn querier, rules []Rule, now time.Time) (Audience, error) {
	var q query
	rows, err := conn.Query(ctx, fmt.Sprintf(`SELECT failed, sms, email, count(*) FROM
		(SELECT %s AS failed, %s AS sms, %s AS email FROM customers c) v
		GROUP BY failed, sms, email`, q.failed(rules, now), reachable(db.SMS), reachable(db.Email)), q.args...)
	if err != nil {
		return Audience{}, err
	}
	a := Audience{Steps: []Step{}}
	out := map[int]int{} // by the rule that put them out
	var failed, count int
	var sms, email bool
	_, err = pgx.ForEachRow(rows, []any{&failed, &sms, &email, &count}, func() error {
		a.Total += count
		if failed != 0 {
			out[failed] += count
			return nil
		}
		switch {
		case sms && email:
			a.Groups.Both = count
		case sms:
			a.Groups.SMSOnly = count
		case email:
			a.Groups.EmailOnly = count
		default:
			a.Groups.Neither = count
		}
		return nil
	})
	left := a.Total
	for _, c := range q.conditions(rules, now) {
		left -= out[c.rule]
		a.Steps = append(a.Steps, Step{Rule: c.rule, Left: left})
	}
	a.Matching = left
	a.SMS = a.Groups.Both + a.Groups.SMSOnly
	a.Email = a.Groups.Both + a.Groups.EmailOnly
	return a, err
}

// MaxDots is the most people the screen draws as dots. With more customers
// than this one dot stands for several, and the screen says so.
const MaxDots = 5000

// dots is the customers the screen draws, as c: every customer while there
// are at most maxDots, otherwise every k-th by number, where k is the
// smallest step that fits. It says how many customers there are and k.
func dots(ctx context.Context, conn querier, maxDots int) (from, where string, total, perDot int, err error) {
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM customers").Scan(&total); err != nil {
		return "", "", 0, 0, err
	}
	perDot = max(1, (total+maxDots-1)/maxDots)
	return "(SELECT *, row_number() OVER (ORDER BY id) AS nth FROM customers) c",
		fmt.Sprintf("(c.nth - 1) %% %d = 0", perDot), total, perDot, nil
}

// ListPeople returns the customers behind the dots. The columns are named
// one by one: a phone number or an e-mail address is never selected, so it
// cannot reach a browser. Days are counted in Istanbul's calendar; -1 means
// that there is no such event.
func ListPeople(ctx context.Context, conn querier, now time.Time, maxDots int) (People, error) {
	from, where, total, perDot, err := dots(ctx, conn, maxDots)
	if err != nil {
		return People{}, err
	}
	since := func(kind string) string {
		return fmt.Sprintf(`coalesce($1::date - (max(e.occurred_at) FILTER (WHERE e.kind = '%s') AT TIME ZONE 'Europe/Istanbul')::date, -1)`, kind)
	}
	rows, err := conn.Query(ctx, fmt.Sprintf(`SELECT c.id, coalesce(c.first_name, ''), c.city,
			extract(year FROM age($1::date, c.birth_date))::int, c.gender,
			%s, count(e.id) FILTER (WHERE e.kind = '%s'), %s, %s, %s
		FROM %s LEFT JOIN customer_events e ON e.customer_id = c.id
		WHERE %s
		GROUP BY c.id, c.first_name, c.city, c.birth_date, c.gender, c.phone, c.email ORDER BY c.id`,
		since(db.CartAdd), db.Purchase, since(db.Purchase), reachable(db.SMS), reachable(db.Email), from, where),
		db.DayStart(now, 0).Format(time.DateOnly))
	if err != nil {
		return People{}, err
	}
	people, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p Person, err error) {
		return p, row.Scan(&p.ID, &p.FirstName, &p.City, &p.Age, &p.Gender, &p.CartDays, &p.Orders, &p.OrderDays, &p.SMS, &p.Email)
	})
	if people == nil {
		people = []Person{}
	}
	return People{Total: total, PerDot: perDot, People: people}, err
}

// fails is, for a customer c, the numbers of all the audience rules they do
// not fit, in order.
func (q *query) fails(rules []Rule, now time.Time) string {
	var each []string
	for _, c := range q.conditions(rules, now) {
		each = append(each, fmt.Sprintf("CASE WHEN NOT (%s) THEN %d END", c.sql, c.rule))
	}
	if len(each) == 0 {
		return "ARRAY[]::int[]"
	}
	return "array_remove(ARRAY[" + strings.Join(each, ", ") + "], NULL)"
}

// Verdicts says, for the customers behind the dots, what a campaign makes of
// each: every rule they do not fit, and the state of their messages. It
// is empty while the audience is not known (no plan yet, or an open question).
func Verdicts(ctx context.Context, conn querier, campaignID int64, now time.Time, maxDots int) ([]Verdict, error) {
	var plan *Plan
	err := conn.QueryRow(ctx, "SELECT plan FROM campaigns WHERE id = $1", campaignID).Scan(&plan)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if plan == nil || len(plan.Questions) > 0 {
		return []Verdict{}, nil
	}
	from, where, _, _, err := dots(ctx, conn, maxDots)
	if err != nil {
		return nil, err
	}
	q := query{args: []any{campaignID}}
	state := func(channel string) string {
		return fmt.Sprintf(`coalesce((SELECT m.status FROM messages m
			WHERE m.campaign_id = $1 AND m.customer_id = c.id AND m.channel = '%s'), '')`, channel)
	}
	rows, err := conn.Query(ctx, fmt.Sprintf("SELECT c.id, %s, %s, %s FROM %s WHERE %s ORDER BY c.id",
		q.fails(plan.Rules, now), state(db.SMS), state(db.Email), from, where), q.args...)
	if err != nil {
		return nil, err
	}
	verdicts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (v Verdict, err error) {
		err = row.Scan(&v.ID, &v.Failed, &v.SMS, &v.Email)
		if v.Failed == nil {
			v.Failed = []int{}
		}
		return v, err
	})
	if verdicts == nil {
		verdicts = []Verdict{}
	}
	return verdicts, err
}

// Enqueue writes the messages of a campaign to the queue: one for every
// person the rules match who can be reached on a channel, with the text, the
// name and the address as they are at this moment. It returns how many it
// wrote for each channel.
//
// The approval calls it today. Scheduled sending will call the same function
// later, at the scheduled moment.
func Enqueue(ctx context.Context, tx pgx.Tx, campaignID int64, now time.Time) (sms, email int, err error) {
	var plan Plan
	var version int
	if err := tx.QueryRow(ctx, "SELECT plan, version FROM campaigns WHERE id = $1", campaignID).Scan(&plan, &version); err != nil {
		return 0, 0, err
	}
	written := map[string]int{}
	for _, channel := range []string{db.SMS, db.Email} {
		address := "c.phone"
		if channel == db.Email {
			address = "c.email"
		}
		q := query{args: []any{campaignID, version, channel}}
		tag, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO messages (campaign_id, campaign_version, customer_id, channel, text_id, first_name, address)
			SELECT $1, $2, c.id, $3, t.id, c.first_name, %s
			FROM customers c, texts t
			WHERE t.campaign_id = $1 AND t.channel = $3 AND %s AND %s`, address, reachable(channel), q.matches(plan.Rules, now)), q.args...)
		if err != nil {
			return 0, 0, err
		}
		written[channel] = int(tag.RowsAffected())
	}
	return written[db.SMS], written[db.Email], nil
}

// TextsFor returns the texts of a campaign as one person would get them:
// their name put in by Render, as the worker does it, and for each channel
// why no message can go to them, if none can. A channel is open exactly when
// reachable says so: a consent that was given, and an address.
func TextsFor(ctx context.Context, conn querier, campaignID, personID int64) (PersonTexts, error) {
	texts := PersonTexts{ID: personID}
	var name *string
	var phone, email bool
	var consent [2]string
	err := conn.QueryRow(ctx, `SELECT c.first_name, c.phone IS NOT NULL, c.email IS NOT NULL,
			coalesce((SELECT k.status FROM consents k WHERE k.customer_id = c.id AND k.channel = 'sms'), ''),
			coalesce((SELECT k.status FROM consents k WHERE k.customer_id = c.id AND k.channel = 'email'), '')
		FROM customers c WHERE c.id = $2 AND EXISTS (SELECT 1 FROM campaigns WHERE id = $1)`, campaignID, personID).
		Scan(&name, &phone, &email, &consent[0], &consent[1])
	if errors.Is(err, pgx.ErrNoRows) {
		return PersonTexts{}, ErrNotFound
	} else if err != nil {
		return PersonTexts{}, err
	}
	blocked := func(consent string, address bool) string {
		switch {
		case consent == "refused":
			return "refused"
		case consent != "granted":
			return "no_consent"
		case !address:
			return "no_address"
		}
		return ""
	}
	texts.SMS.Blocked, texts.Email.Blocked = blocked(consent[0], phone), blocked(consent[1], email)

	firstName := ""
	if name != nil {
		firstName = *name
	}
	rows, err := conn.Query(ctx, "SELECT channel, subject, body FROM texts WHERE campaign_id = $1 ORDER BY id", campaignID)
	if err != nil {
		return PersonTexts{}, err
	}
	var channel, subject, body string
	_, err = pgx.ForEachRow(rows, []any{&channel, &subject, &body}, func() error {
		into := &texts.SMS
		if channel == db.Email {
			into = &texts.Email
		}
		into.Subject, into.Body = subject, Render(body, firstName)
		return nil
	})
	return texts, err
}
