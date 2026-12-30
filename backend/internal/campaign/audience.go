package campaign

import (
	"context"
	"errors"
	"fmt"
	"strconv"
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
// parameter and none is ever pasted into the SQL text, and the tables that
// the conditions need joined to the customer c.
type query struct {
	args  []any
	joins []string
	// The conditions as they are asked inside from, and the number of the
	// rule that ranks people; 0 when none does.
	inner []condition
	top   int
	// The conditions as they are asked outside from, and the one channel
	// the plan sends on; "" when it sends on both.
	outer []condition
	only  string
}

func (q *query) arg(value any) string {
	q.args = append(q.args, value)
	return fmt.Sprintf("$%d", len(q.args))
}

// from is the customers c with, for every condition, whether they fit it
// (f1, f2, ...) and the number it looks at (v1, v2, ...) as columns. The
// conditions that conditions returns read those columns, so every statement
// built on it asks the same thing.
//
// A rule that ranks people needs a second step: the rank is taken among the
// customers who fit every other rule and have a score above 0, the highest
// score first and, of two with the same score, the lower number first.
//
// The last step says whether the customer fits every rule (fits) and, for
// each channel, why no message goes to them on it (why_sms, why_email; ""
// when one does). This is the one place that decides who may be messaged,
// whatever the plan says:
//
//   - "off": the plan sends on the other channel only;
//   - "refused", "no_consent": they said no, or never said yes;
//   - "no_address": no phone number, or no e-mail address;
//   - "shared_refused": somebody else with the same number or address said
//     no. Whoever answers that phone has refused, so nothing goes to it;
//   - "shared": somebody else in this audience has the same number or
//     address and gets the message. One address gets one message: it goes
//     to the customer with the lower number.
func (q *query) from(customers string) string {
	source := q.narrowed(customers)
	fits := matches(q.outer)
	why := func(channel, address string) string {
		off := "false"
		if q.only != "" && q.only != channel {
			off = "true"
		}
		open := fmt.Sprintf("c.consent_%[1]s = 'granted' AND c.%[2]s IS NOT NULL AND NOT c.shut_%[1]s", channel, address)
		return fmt.Sprintf(`CASE WHEN %[3]s THEN 'off' WHEN c.consent_%[1]s = 'refused' THEN 'refused' WHEN c.consent_%[1]s IS NULL THEN 'no_consent'
			WHEN c.%[2]s IS NULL THEN 'no_address' WHEN c.shut_%[1]s THEN 'shared_refused'
			WHEN (%[4]s) AND row_number() OVER (PARTITION BY c.%[2]s, (%[4]s) AND %[5]s ORDER BY c.id) > 1 THEN 'shared'
			ELSE '' END AS why_%[1]s`, channel, address, off, fits, open)
	}
	return fmt.Sprintf("(SELECT c.*, (%s) AS fits, %s, %s FROM %s) c", fits, why(db.SMS, "phone"), why(db.Email, "email"), source)
}

// narrowed is the first two steps of from.
func (q *query) narrowed(customers string) string {
	columns, pool := "", []string{"true"}
	for _, c := range q.inner {
		columns += fmt.Sprintf(", %s AS v%d, (%s) AS f%d", c.value, c.rule, c.sql, c.rule)
		if c.rule != q.top {
			pool = append(pool, "("+c.sql+")")
		} else {
			pool = append(pool, c.value+" > 0")
		}
	}
	// Their consents, and whether another holder of their number or address refused.
	for _, channel := range [][2]string{{db.SMS, "phone"}, {db.Email, "email"}} {
		columns += fmt.Sprintf(", k_%[1]s.status AS consent_%[1]s, (x_%[1]s.address IS NOT NULL AND k_%[1]s.status IS DISTINCT FROM 'refused') AS shut_%[1]s", channel[0])
	}
	consents := ""
	for _, channel := range [][2]string{{db.SMS, "phone"}, {db.Email, "email"}} {
		consents += fmt.Sprintf(` LEFT JOIN consents k_%[1]s ON k_%[1]s.customer_id = c.id AND k_%[1]s.channel = '%[1]s'
			LEFT JOIN (SELECT o.%[2]s AS address FROM customers o JOIN consents k ON k.customer_id = o.id
				WHERE k.channel = '%[1]s' AND k.status = 'refused' AND o.%[2]s IS NOT NULL GROUP BY o.%[2]s) x_%[1]s ON x_%[1]s.address = c.%[2]s`, channel[0], channel[1])
	}
	source := fmt.Sprintf("(SELECT c.*%s, (%s) AS pool FROM %s %s%s) c", columns, strings.Join(pool, " AND "), customers, strings.Join(q.joins, " "), consents)
	if q.top == 0 {
		return source
	}
	return fmt.Sprintf(`(SELECT c.*, CASE WHEN c.pool THEN row_number() OVER (PARTITION BY c.pool ORDER BY c.v%d DESC, c.id) END AS place,
		count(*) OVER (PARTITION BY c.pool) AS pooled FROM %s) c`, q.top, source)
}

// condition is what one audience rule asks of a customer c.
type condition struct {
	// The rule's number, counted from 1, as the screen counts them.
	rule int
	sql  string
	// The number in the customer's record that the rule looks at: how many
	// times they did the event in the period. "0" for a rule that counts nothing.
	value string
}

// conditions has one condition on a customer c for each audience rule, in the
// order of the rules. They are built from the closed list of rule kinds;
// nothing the model wrote becomes SQL. Days are days of Istanbul's calendar:
// "the last N days" starts at midnight N days ago.
//
// Who gets a message, how many people are left after each rule, which rules a
// person does not fit and the number the screen shows beside a rule are all
// asked with these same conditions. Call it once for a statement.
func (q *query) conditions(rules []Rule, now time.Time) []condition {
	today := db.DayStart(now, 0)
	date := func(daysAgo int) string { return q.arg(db.DayStart(now, daysAgo).Format(time.DateOnly)) + "::date" }
	// events joins what the customers did in a period, counted or summed
	// once for all of them, and returns the customer's own number. Asked
	// inside an expression for every customer, a lookup took 40 times longer.
	events := func(n int, what, kind string, p *Period, more string) string {
		// Nothing dated after today counts, in any period: a record from the
		// future (a clock that was wrong, an order entered ahead) is not
		// something the customer has done.
		until := 0
		if p != nil && !p.AllTime {
			until = p.ToDaysAgo
		}
		when := " AND e.occurred_at < " + q.arg(db.DayStart(now, until-1))
		if p != nil && !p.AllTime {
			when += " AND e.occurred_at >= " + q.arg(db.DayStart(now, p.FromDaysAgo))
		}
		q.joins = append(q.joins, fmt.Sprintf(`LEFT JOIN (SELECT e.customer_id, %s AS n FROM customer_events e
			WHERE e.kind = %s%s%s GROUP BY e.customer_id) r%d ON r%d.customer_id = c.id`, what, q.arg(kind), when, more, n, n))
		return fmt.Sprintf("coalesce(r%d.n, 0)", n)
	}
	between := func(value string, least, most int) string {
		if most > 0 {
			return fmt.Sprintf("%s BETWEEN %d AND %d", value, least, most)
		}
		return fmt.Sprintf("%s >= %d", value, least)
	}
	q.inner, q.top, q.only = nil, 0, ""
	for i, r := range rules {
		c := condition{rule: i + 1, value: "0"}
		switch r.Kind {
		case KindChannel:
			q.only = r.Channel
			continue
		case KindEveryone:
			c.sql = "true"
		case KindEvent:
			more := ""
			if len(r.Categories) > 0 {
				more += " AND e.category = ANY(" + q.arg(r.Categories) + ")"
			}
			if r.Price != "" {
				more += fmt.Sprintf(" AND e.discounted = %t", r.Price == "discounted_only")
			}
			c.value = events(c.rule, "count(*)", r.Event, r.Period, more)
			if c.sql = between(c.value, r.least(), r.MaxCount); r.Negated {
				c.sql = fmt.Sprintf("%s < %d", c.value, r.least())
			}
		case KindSpend:
			// Somebody who spent nothing is not "up to 500 TL": at least 1.
			c.value = events(c.rule, "sum(e.amount)", db.Purchase, r.Period, "")
			c.sql = between(c.value, max(1, r.MinTotal), r.MaxTotal)
		case KindTop:
			what := "count(*)"
			if r.By == "spend" {
				what = "sum(e.amount)"
			}
			c.value = events(c.rule, what, db.Purchase, r.Period, "")
			c.sql = "true" // asked outside, where the rank is known
			q.top = c.rule
		case KindJoined:
			c.sql = "c.joined_on IS NOT NULL"
			if p := r.Period; p != nil && !p.AllTime {
				c.sql += fmt.Sprintf(" AND c.joined_on BETWEEN %s AND %s", date(p.FromDaysAgo), date(p.ToDaysAgo))
			}
		case KindCity:
			c.sql = fmt.Sprintf("c.city = ANY(%s)", q.arg(append([]string{}, r.Cities...)))
			if r.Excluded {
				c.sql = "NOT " + c.sql
			}
		case KindGender:
			c.sql = "c.gender = " + q.arg(r.Gender)
		case KindAge:
			age := fmt.Sprintf("extract(year FROM age(%s, c.birth_date))", date(0))
			c.sql = fmt.Sprintf("%s >= %d", age, r.MinAge)
			if r.MaxAge > 0 {
				c.sql += fmt.Sprintf(" AND %s <= %d", age, r.MaxAge)
			}
		case KindBirthday:
			if r.When == "this_month" {
				c.sql = fmt.Sprintf("extract(month FROM c.birth_date) = %d", today.Month())
				break
			}
			// The days of this week, Monday to Sunday, or today alone.
			days := []string{today.Format("0102")}
			if r.When == "this_week" {
				monday := today.AddDate(0, 0, -(int(today.Weekday())+6)%7)
				days = nil
				for d := range 7 {
					days = append(days, monday.AddDate(0, 0, d).Format("0102"))
				}
			}
			c.sql = fmt.Sprintf("to_char(c.birth_date, 'MMDD') = ANY(%s)", q.arg(days))
		default:
			continue
		}
		q.inner = append(q.inner, c)
	}
	// Outside from, a condition is its column. The rule that ranks asks for
	// a place among the first N, or among the first N per cent rounded up,
	// so that a percentage of a few people is never nobody.
	outer := make([]condition, len(q.inner))
	for n, c := range q.inner {
		outer[n] = condition{rule: c.rule, sql: fmt.Sprintf("c.f%d", c.rule), value: fmt.Sprintf("c.v%d", c.rule)}
		if c.rule == q.top {
			r := rules[c.rule-1]
			limit := strconv.Itoa(r.People)
			if r.People == 0 {
				limit = fmt.Sprintf("ceil(c.pooled * %d / 100.0)", r.TopPercent)
			}
			outer[n].sql = fmt.Sprintf("coalesce(c.place <= %s, false)", limit)
		}
	}
	q.outer = outer
	return outer
}

// matches is the condition that a customer c fits every audience rule.
func matches(conditions []condition) string {
	all := []string{"true"}
	for _, c := range conditions {
		all = append(all, "("+c.sql+")")
	}
	return strings.Join(all, " AND ")
}

// failed is, for a customer c, the number of the first audience rule they do
// not fit, and 0 when they fit them all.
func failed(conditions []condition) string {
	cases := ""
	for _, c := range conditions {
		cases += fmt.Sprintf("WHEN NOT (%s) THEN %d ", c.sql, c.rule)
	}
	if cases == "" {
		return "0"
	}
	return "CASE " + cases + "ELSE 0 END"
}

// reachable is the condition that a customer c has said yes to a channel and
// has an address for it, whatever campaign: the people behind the dots are
// listed with it. Who gets a message of a campaign is said by from.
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
	conditions := q.conditions(rules, now)
	rows, err := conn.Query(ctx, fmt.Sprintf(`SELECT failed, why_sms, why_email, count(*) FROM
		(SELECT %s AS failed, c.why_sms, c.why_email FROM %s) v
		GROUP BY failed, why_sms, why_email`, failed(conditions), q.from("customers c")), q.args...)
	if err != nil {
		return Audience{}, err
	}
	a := Audience{Steps: []Step{}}
	out := map[int]int{} // by the rule that put them out
	var failed, count int
	var whySMS, whyEmail string
	_, err = pgx.ForEachRow(rows, []any{&failed, &whySMS, &whyEmail, &count}, func() error {
		a.Total += count
		if failed != 0 {
			out[failed] += count
			return nil
		}
		sms, email := whySMS == "", whyEmail == ""
		if strings.HasPrefix(whySMS, "shared") {
			a.Shared.SMS += count
		}
		if strings.HasPrefix(whyEmail, "shared") {
			a.Shared.Email += count
		}
		switch {
		case sms && email:
			a.Groups.Both += count
		case sms:
			a.Groups.SMSOnly += count
		case email:
			a.Groups.EmailOnly += count
		default:
			a.Groups.Neither += count
		}
		return nil
	})
	left := a.Total
	for _, c := range conditions {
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
			%s, count(e.id) FILTER (WHERE e.kind = '%s'), %s, %s, %s, to_char(c.birth_date, 'MM-DD'),
			coalesce(sum(e.amount) FILTER (WHERE e.kind = 'purchase' AND e.occurred_at >= $2), 0),
			coalesce($1::date - c.joined_on, -1)
		FROM %s LEFT JOIN customer_events e ON e.customer_id = c.id AND e.occurred_at < $3
		WHERE %s
		GROUP BY c.id, c.first_name, c.city, c.birth_date, c.gender, c.phone, c.email, c.joined_on ORDER BY c.id`,
		since(db.CartAdd), db.Purchase, since(db.Purchase), reachable(db.SMS), reachable(db.Email), from, where),
		db.DayStart(now, 0).Format(time.DateOnly), db.DayStart(now, 365), db.DayStart(now, -1))
	if err != nil {
		return People{}, err
	}
	people, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (p Person, err error) {
		return p, row.Scan(&p.ID, &p.FirstName, &p.City, &p.Age, &p.Gender, &p.CartDays, &p.Orders, &p.OrderDays, &p.SMS, &p.Email, &p.Birthday, &p.SpentYear, &p.JoinedDays)
	})
	if people == nil {
		people = []Person{}
	}
	return People{Total: total, PerDot: perDot, People: people}, err
}

// fails is, for a customer c, the numbers of all the audience rules they do
// not fit, in order; values is the number each rule looks at, in the order
// of the audience rules.
func fails(conditions []condition) (fails, values string) {
	if len(conditions) == 0 {
		return "ARRAY[]::int[]", "ARRAY[]::int[]"
	}
	var each, numbers []string
	for _, c := range conditions {
		each = append(each, fmt.Sprintf("CASE WHEN NOT (%s) THEN %d END", c.sql, c.rule))
		numbers = append(numbers, c.value)
	}
	return "array_remove(ARRAY[" + strings.Join(each, ", ") + "], NULL)", "ARRAY[" + strings.Join(numbers, ", ") + "]::int[]"
}

// Verdicts says, for the customers behind the dots, what a campaign makes of
// each: every rule they do not fit, the number each rule looks at, and the
// state of their messages. It
// is empty while the audience is not known (no plan yet, or an open question).
func Verdicts(ctx context.Context, conn querier, campaignID int64, now time.Time, maxDots int) ([]Verdict, error) {
	var plan *Plan
	err := conn.QueryRow(ctx, "SELECT plan FROM campaigns WHERE id = $1", campaignID).Scan(&plan)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if plan == nil || plan.Open() {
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
	unfit, values := fails(q.conditions(plan.Rules, now))
	rows, err := conn.Query(ctx, fmt.Sprintf("SELECT c.id, %s, %s, %s, %s, c.why_sms, c.why_email FROM %s WHERE %s ORDER BY c.id",
		unfit, values, state(db.SMS), state(db.Email), q.from(from), where), q.args...)
	if err != nil {
		return nil, err
	}
	verdicts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (v Verdict, err error) {
		err = row.Scan(&v.ID, &v.Failed, &v.Values, &v.SMS, &v.Email, &v.WhySMS, &v.WhyEmail)
		if v.Failed == nil {
			v.Failed = []int{}
		}
		if v.Values == nil {
			v.Values = []int{}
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
		q.conditions(plan.Rules, now)
		tag, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO messages (campaign_id, campaign_version, customer_id, channel, text_id, first_name, address)
			SELECT $1, $2, c.id, $3, t.id, c.first_name, %s
			FROM %s CROSS JOIN texts t
			WHERE t.campaign_id = $1 AND t.channel = $3 AND c.fits AND c.why_%s = ''`, address, q.from("customers c"), channel), q.args...)
		if err != nil {
			return 0, 0, err
		}
		written[channel] = int(tag.RowsAffected())
	}
	return written[db.SMS], written[db.Email], nil
}

// TextsFor returns the texts of a campaign as one person would get them:
// their name put in by Fit, as the worker does it, and for each channel why
// no message goes to them on it, if none does. The reason is the one from
// decides: it is asked with the plan of the campaign, so a shared number, a
// refusal of somebody else at the same address and a channel the campaign
// does not use are said here too.
func TextsFor(ctx context.Context, conn querier, campaignID, personID int64, now time.Time) (PersonTexts, error) {
	texts := PersonTexts{ID: personID}
	var plan *Plan
	err := conn.QueryRow(ctx, "SELECT plan FROM campaigns WHERE id = $1", campaignID).Scan(&plan)
	if errors.Is(err, pgx.ErrNoRows) {
		return PersonTexts{}, ErrNotFound
	} else if err != nil {
		return PersonTexts{}, err
	}
	// Without a plan, or while who is still asked, only the person's own
	// consent and address can be said.
	var rules []Rule
	if plan != nil && !plan.Open() {
		rules = plan.Rules
	}
	q := query{args: []any{personID}}
	q.conditions(rules, now)
	var name *string
	err = conn.QueryRow(ctx, fmt.Sprintf("SELECT c.first_name, c.why_sms, c.why_email FROM %s WHERE c.id = $1", q.from("customers c")), q.args...).
		Scan(&name, &texts.SMS.Blocked, &texts.Email.Blocked)
	if errors.Is(err, pgx.ErrNoRows) {
		return PersonTexts{}, ErrNotFound
	} else if err != nil {
		return PersonTexts{}, err
	}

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
		// Half a placeholder of a text that is still arriving is not shown.
		subject, body = halfPlaceholder.ReplaceAllString(subject, ""), halfPlaceholder.ReplaceAllString(body, "")
		into.Subject, into.Body = Render(subject, firstName), Fit(channel, body, firstName)
		return nil
	})
	return texts, err
}
