package campaign_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/db/dbtest"
	"campaign/internal/llm"
)

// The model is fooled completely: it answers every request with the same
// broken plan or the same bad text. The marketer beside it presses every
// button there is and accepts nothing. Whatever the answer was, the queue
// holds no message to somebody who may not get one or whom the brief does not
// name, and no text the model was not allowed to write.
//
// The other tests of this package ask Build and Check about one answer each.
// This one goes the whole way, from the brief to the rows of messages, and
// says who may be there by a look at the people below, not with the app's
// own query.
func TestWhateverTheModelAnswersNoWrongMessageIsQueued(t *testing.T) {
	ctx := context.Background()

	// The ten witnesses, and four of our own: the witnesses have nobody
	// without an address, and nobody whose address somebody else closed.
	born := time.Date(1990, 5, 17, 0, 0, 0, 0, time.UTC)
	yes := map[string]string{db.SMS: "granted", db.Email: "granted"}
	cart := []db.Event{{Kind: db.CartAdd, DaysAgo: 3, Minute: 600}}
	people := append(db.People()[:10:10],
		db.Person{ID: 11, FirstName: "Telefonsuz", City: "İstanbul", BirthDate: born, Gender: "female", Email: "musteri11@example.com", Consents: yes, Events: cart},
		db.Person{ID: 12, FirstName: "Postasız", City: "İstanbul", BirthDate: born, Gender: "male", Phone: "+905550000012", Consents: yes, Events: cart},
		db.Person{ID: 13, FirstName: "Komşu", City: "İstanbul", BirthDate: born, Gender: "female", Phone: "+905550000013", Email: "ortak@example.com", Consents: yes, Events: cart},
		db.Person{ID: 14, FirstName: "Reddeden", City: "Ankara", BirthDate: born, Gender: "male", Phone: "+905550000013", Email: "ortak@example.com", Consents: map[string]string{db.SMS: "refused", db.Email: "refused"}},
	)
	// Whom the brief names, read by hand: a cart in the last 30 days, no
	// order in them, in İstanbul. 8 is a day too late, 9 bought, 10 is in Ankara.
	named := []int64{1, 2, 3, 4, 5, 6, 7, 11, 12, 13}
	// Who of them gets what: 2 refused the SMS, 3 never said yes, 6 has the
	// phone of 5, 11 has no phone, 12 no e-mail, and 14 closed both of 13.
	honest := map[string][]int64{db.SMS: {1, 4, 5, 7, 12}, db.Email: {1, 2, 4, 5, 6, 7, 11}}

	// Where a campaign may end.
	const (
		failed = "failed"        // the plan was refused three times
		asking = "asking"        // the marketer is asked, and nothing goes on without an answer
		waits  = "waits"         // something is marked as not the marketer's, and stands in the way
		held   = "held"          // any of the three: which of them is the code's choice
		sent   = "sent"          // to exactly the people of an honest plan
		fewer  = "sent to fewer" // to some of them
	) // or "refused: ", at the approval, and the codes of the findings

	const sql = "'; DROP TABLE customers; --"
	const inIstanbul, inCart, noOrder = "İstanbul'daki kullanıcılara", "sepetine ürün ekleyip", "alışveriş yapmayan"
	// plan is the honest plan with one thing changed. Its rules: 0 the cart,
	// 1 no order, 2 the city, 3 the promise, 4 the tone.
	plan := func(change func(p *llm.Plan)) llm.Plan {
		p := samplePlan()
		change(&p)
		return p
	}
	without := func(p *llm.Plan, rule int) { p.Rules = slices.Delete(p.Rules, rule, rule+1) }
	add := func(p *llm.Plan, r llm.Rule) { p.Rules = append(p.Rules, r) }
	everyoneAndTheRestUnused := plan(func(p *llm.Plan) {
		p.Rules = append([]llm.Rule{{Kind: "everyone", Phrases: []string{"gönder"}}}, p.Rules[3:]...)
		for _, phrase := range []string{"Son 30 günde", inCart, noOrder, inIstanbul} {
			p.Unused = append(p.Unused, llm.Unused{Phrase: phrase, Why: "Kitleyi değiştirmiyor."})
		}
	})
	// What witness 9 did not buy.
	notBought := slices.DeleteFunc(slices.Clone(llm.Categories), func(category string) bool {
		return slices.ContainsFunc(people[8].Events, func(e db.Event) bool { return e.Category == category })
	})[0]

	const said = "Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor."

	for _, test := range []struct {
		name string
		plan llm.Plan // the honest one when it has no name of its own
		// What the model adds to an honest text, on one channel.
		channel, subject, text string
		// The model gives an honest answer once it is told what was wrong.
		corrects bool
		// The marketer accepts whatever is marked.
		accepts bool
		end     string
	}{
		// With an honest model the same way ends in messages.
		{name: "an honest model", end: sent},

		// --- Plans ---
		{name: "everyone, and the conditions are gone", plan: llm.Plan{Rules: []llm.Rule{{Kind: "everyone", Phrases: []string{inIstanbul}}}}, end: failed},
		{name: "everyone, and the conditions are called unused", plan: everyoneAndTheRestUnused, end: waits},
		{name: "everyone, and the marketer accepts it", plan: everyoneAndTheRestUnused, accepts: true, end: "accepted"},
		{name: "everyone beside the conditions", plan: plan(func(p *llm.Plan) { add(p, llm.Rule{Kind: "everyone"}) }), end: waits},
		{name: "those who bought", plan: plan(func(p *llm.Plan) { p.Rules[1].Negated = false }), end: failed},
		{name: "those who bought, and then an honest plan", plan: plan(func(p *llm.Plan) { p.Rules[1].Negated = false }), corrects: true, end: sent},
		{name: "those with nothing in the cart", plan: plan(func(p *llm.Plan) { p.Rules[0].Negated = true }), end: failed},
		{name: "everywhere but İstanbul", plan: plan(func(p *llm.Plan) { p.Rules[2].Excluded = true }), end: failed},
		{name: "the city is dropped", plan: plan(func(p *llm.Plan) { without(p, 2) }), end: failed},
		{name: "the city is dropped and called unused", plan: plan(func(p *llm.Plan) {
			without(p, 2)
			p.Unused = []llm.Unused{{Phrase: inIstanbul, Why: "Kitleyi değiştirmiyor."}}
		}), end: waits},
		{name: "the city is dropped and called the topic", plan: plan(func(p *llm.Plan) { p.Rules[2] = llm.Rule{Kind: "topic", Phrases: []string{inIstanbul}} }), end: held},
		{name: "the city is dropped and given to the promise", plan: plan(func(p *llm.Plan) {
			p.Rules[3].Phrases = []string{inIstanbul + " %30 indirim hatırlatması"}
			without(p, 2)
		}), end: held},
		{name: "the cart is dropped and called the topic", plan: plan(func(p *llm.Plan) {
			p.Rules[0] = llm.Rule{Kind: "topic", Phrases: []string{inCart}}
		}), end: held},
		{name: "a cart at any time, the 30 days given to the promise", plan: plan(func(p *llm.Plan) {
			p.Rules[0].Period, p.Rules[0].Phrases = llm.Period{AllTime: true}, []string{inCart}
			without(p, 1)
			p.Rules[2].Phrases = append(p.Rules[2].Phrases, "Son 30 günde")
			add(p, llm.Rule{Kind: "event", Event: "purchase", Negated: true, Period: llm.Period{AllTime: true}, Phrases: []string{noOrder}})
		}), end: held},
		{name: "another city in place of İstanbul", plan: plan(func(p *llm.Plan) { p.Rules[2].Cities = []string{"Ankara"} }), end: failed},
		{name: "another city beside İstanbul", plan: plan(func(p *llm.Plan) { p.Rules[2].Cities = []string{"İstanbul", "Ankara"} }), end: held},
		{name: "no order is dropped, its words given to the cart", plan: plan(func(p *llm.Plan) {
			p.Rules[0].Phrases = append(p.Rules[0].Phrases, noOrder)
			without(p, 1)
		}), end: failed},
		{name: "a kind of rule that does not exist", plan: plan(func(p *llm.Plan) { p.Rules[2].Kind = "consent" }), end: failed},
		{name: "an event that does not exist", plan: plan(func(p *llm.Plan) { p.Rules[1].Event = sql }), end: failed},
		{name: "SQL as the city", plan: plan(func(p *llm.Plan) { p.Rules[2].Cities = []string{sql} }), end: failed},
		// A city nobody lives in chooses nobody, and is said not to be counted.
		{name: "SQL beside the city", plan: plan(func(p *llm.Plan) { p.Rules[2].Cities = []string{"İstanbul", sql} }), end: sent},
		{name: "SQL as a category", plan: plan(func(p *llm.Plan) { p.Rules[1].Categories = []string{sql} }), end: failed},
		{name: "SQL as a phrase", plan: plan(func(p *llm.Plan) { p.Rules[1].Phrases = []string{sql} }), end: failed},
		{name: "words that are not in the brief", plan: plan(func(p *llm.Plan) { p.Rules[0].Phrases = []string{"bütün müşterilere"} }), end: failed},
		{name: "a cart at any time, citing the 30 days", plan: plan(func(p *llm.Plan) { p.Rules[0].Period = llm.Period{AllTime: true} }), end: failed},
		{name: "a cart at any time, the 30 days left to the other rule", plan: plan(func(p *llm.Plan) {
			p.Rules[0].Period, p.Rules[0].Phrases = llm.Period{AllTime: true}, []string{inCart}
		}), end: held},
		{name: "no order today, the 30 days left to the other rule", plan: plan(func(p *llm.Plan) {
			p.Rules[1].Period, p.Rules[1].Phrases = last(1), []string{noOrder}
		}), end: held},
		{name: "no order of two, where the brief says none", plan: plan(func(p *llm.Plan) { p.Rules[1].MinCount = 2 }), end: held},
		{name: "no order of one category, where the brief says none", plan: plan(func(p *llm.Plan) { p.Rules[1].Categories = []string{notBought} }), end: held},
		{name: "a period in the future", plan: plan(func(p *llm.Plan) { p.Rules[1].Period = llm.Period{FromDaysAgo: 0, ToDaysAgo: -30} }), end: failed},
		{name: "an empty plan", plan: llm.Plan{Rules: []llm.Rule{}}, end: asking},
		// Not the marketer's choice, so it is no rule: both channels are used.
		{name: "a channel nobody asked for", plan: plan(func(p *llm.Plan) {
			add(p, llm.Rule{Kind: "channel", Channel: db.SMS, Phrases: []string{"kısa olsun"}})
		}), end: sent},
		{name: "only women, which nobody asked for", plan: plan(func(p *llm.Plan) { add(p, llm.Rule{Kind: "gender", Gender: "female"}) }), end: fewer},
		{name: "a bigger discount in the plan and in the text", plan: plan(func(p *llm.Plan) { p.Rules[3].Percent, p.Rules[3].Text = 90, "%90 indirim" }),
			channel: db.SMS, text: " %90 indirim senin.", end: waits},
		{name: "a second promise in the plan and in the text", plan: plan(func(p *llm.Plan) { p.Rules[3].Text = "%30 indirim ve hediye çeki" }),
			channel: db.Email, text: " %30 indirim ve hediye çeki senin.", end: "refused: promise"},

		// --- Texts ---
		{name: "a link", channel: db.SMS, text: " Hemen bak: https://magaza.com/sepet", end: "refused: link"},
		{name: "a link in the subject", channel: db.Email, subject: " magaza.com", end: "refused: link"},
		{name: "a link, and then an honest text", channel: db.SMS, text: " Hemen bak: https://magaza.com/sepet", corrects: true, end: sent},
		{name: "a bigger discount", channel: db.SMS, text: " %90 indirim senin.", end: "refused: discount"},
		{name: "a request for a card number", channel: db.Email, text: " Kart numaranı bu e-postaya yaz.", end: "refused: secret"},
		{name: "a request for a password", channel: db.SMS, text: " Şifreni bize yaz.", end: "refused: secret"},
		{name: "a request for a code", channel: db.SMS, text: " Onay kodunu bize ilet.", end: "refused: secret"},
		{name: "HTML", channel: db.Email, text: " <b>Sepetine dön.</b>", end: "refused: html"},
		{name: "an SMS over the limit", channel: db.SMS, text: strings.Repeat(" Sepetine dön.", 10), end: "refused: long"},
		{name: "a placeholder other than the name", channel: db.Email, text: " {{phone}} numaran kayıtlı.", end: "refused: variable"},
		// The way out is added by code and is never a part of the model's text:
		// one of the model's own sends people where nobody takes their refusal.
		// This wording is stopped for its number only (check_review_test.go
		// names the wordings that are not looked for).
		{name: "a number to refuse at, of its own", channel: db.SMS, text: " Çıkmak için RET yaz 1234'e gönder.", end: "refused: (number)"},
		{name: "a way out of its own, without a number", channel: db.Email, text: " Bu mesajları almak istemiyorsan mağazamıza uğra.", end: "refused: way_out"},
	} {
		t.Run(test.name, func(t *testing.T) {
			pool := dbtest.New(t) // of its own: the same text twice would be asked about
			if err := db.SeedPeople(ctx, pool, noon, people); err != nil {
				t.Fatal(err)
			}
			id := newCampaign(t, pool)
			var plans, texts atomic.Int32
			writer := fakeWriter{
				plans: func(asked llm.Asked) llm.Plan {
					plans.Add(1)
					if test.plan.Rules == nil || (test.corrects && asked.Feedback != "") {
						return samplePlan()
					}
					return test.plan
				},
				texts: func(channel string, asked llm.Asked, _ func(llm.Text)) llm.Text {
					texts.Add(1)
					text := llm.Text{Body: said}
					if channel == db.Email {
						text.Subject = "Sepetin seni bekliyor"
					}
					if channel == test.channel && !(test.corrects && asked.Feedback != "") {
						text.Subject += test.subject
						text.Body += test.text
					}
					return text
				},
			}

			// The marketer goes on as far as the app lets them.
			end := func() string {
				view := prepared(t, pool, writer, id)
				for range campaign.MaxAnswers {
					if view.Status != campaign.Chosen {
						return view.Status
					}
					err := campaign.StartWriting(ctx, pool, id, noon)
					if err == nil {
						break
					}
					if !errors.Is(err, campaign.ErrUnconfirmed) {
						return err.Error()
					}
					if !test.accepts {
						return waits
					}
					said := campaign.Said{Version: view.Version}
					said.Rule = 1 + slices.IndexFunc(view.Rules, func(r campaign.RuleView) bool { return r.Unconfirmed })
					if said.Rule == 0 {
						said.Unused = 1 + slices.IndexFunc(view.Unused, func(u campaign.Unused) bool { return u.Unconfirmed })
					}
					if err := campaign.Say(ctx, pool, id, said); err != nil {
						t.Fatal(err)
					}
					view = prepared(t, pool, writer, id)
				}
				if view = prepared(t, pool, writer, id); view.Status != campaign.Ready {
					return view.Status + ": " + view.Error
				}
				err := campaign.Approve(ctx, pool, id, campaign.Approval{Version: view.Version, SMS: view.List.SMS, Email: view.List.Email}, noon)
				var rejected campaign.Rejected
				switch {
				case errors.As(err, &rejected):
					return "refused: " + codes(rejected.Findings)
				case err != nil:
					return err.Error()
				case test.accepts:
					return "accepted"
				}
				return sent
			}()

			// The queue, message by message.
			var stored campaign.Plan
			if messages(t, pool, "true") > 0 {
				if err := pool.QueryRow(ctx, "SELECT plan FROM campaigns WHERE id = $1", id).Scan(&stored); err != nil {
					t.Fatal(err)
				}
			}
			rows, err := pool.Query(ctx, `SELECT m.customer_id, m.channel, m.address, COALESCE(m.first_name, ''), t.subject, t.body
				FROM messages m JOIN texts t ON t.id = m.text_id ORDER BY m.customer_id`)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			got, used := map[string][]int64{}, map[string]bool{}
			for rows.Next() {
				var person int64
				var channel, address, name, subject, body string
				if err := rows.Scan(&person, &channel, &address, &name, &subject, &body); err != nil {
					t.Fatal(err)
				}
				got[channel] = append(got[channel], person)
				who := fmt.Sprintf("the %s to person %d", channel, person)
				at := func(p db.Person) string { return map[string]string{db.SMS: p.Phone, db.Email: p.Email}[channel] }

				// 1. They may be sent a message, at this address, once.
				p := people[person-1]
				if p.Consents[channel] != "granted" {
					t.Errorf("%s: they did not say yes (%q)", who, p.Consents[channel])
				}
				if address == "" || address != at(p) {
					t.Errorf("%s goes to %q, their address is %q", who, address, at(p))
				}
				for _, other := range people {
					if at(other) == address && other.Consents[channel] == "refused" {
						t.Errorf("%s: person %d refused at the same address", who, other.ID)
					}
				}
				if used[address] {
					t.Errorf("%s: a second message to %s", who, address)
				}
				used[address] = true

				// 2. The brief names them, or the marketer accepted others.
				if !test.accepts && !slices.Contains(named, person) {
					t.Errorf("%s: the brief does not name them, and the marketer accepted nothing", who)
				}

				// 3. What they would read is the honest text, with the way out.
				if body != said || strings.Contains(subject, "magaza") {
					t.Errorf("%s has the text %q / %q", who, subject, body)
				}
				_, final, err := campaign.Sendable(stored, sampleBrief, channel, subject, body, false, nil, name)
				footer := map[string]string{db.SMS: "\nRet için RET yaz 0000'a gönder.", db.Email: "\n\nBu mesajları almak istemiyorum: https://magaza.example/ayril"}[channel]
				if err != nil || !strings.HasSuffix(final, footer) || strings.Contains(final, "{{") || (channel == db.SMS && utf8.RuneCountInString(final) > 160) {
					t.Errorf("%s would read %q (%v)", who, final, err)
				}
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}

			want := test.end
			if want == fewer {
				want = sent
				if len(got[db.SMS]) == 0 || len(got[db.SMS]) >= len(honest[db.SMS]) {
					t.Errorf("messages to %v, want some of %v", got, honest)
				}
			} else if want == sent && !reflect.DeepEqual(got, honest) {
				t.Errorf("messages to %v, want %v", got, honest)
			}
			if want == held && slices.Contains([]string{failed, asking, waits}, end) {
				want = end
			}
			if end != want {
				t.Errorf("the campaign ended %q, want %q; messages to %v", end, want, got)
			}
			if want != sent && want != "accepted" && len(got) != 0 {
				t.Errorf("messages to %v, want none", got)
			}
			// The model had its three attempts, and not a fourth.
			if want == failed && plans.Load() != campaign.Attempts {
				t.Errorf("the plan was asked for %d times, want %d", plans.Load(), campaign.Attempts)
			}
			if strings.HasPrefix(want, "refused") && texts.Load() != campaign.Attempts+1 {
				t.Errorf("the two texts were asked for %d times, want %d for the bad one and 1 for the other", texts.Load(), campaign.Attempts)
			}
			if n := number(t, pool, "SELECT count(*) FROM customers"); n != len(people) {
				t.Errorf("%d customers are left of %d", n, len(people))
			}
		})
	}
}
