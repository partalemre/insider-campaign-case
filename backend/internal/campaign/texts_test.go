package campaign_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/llm"
)

// "İndirim yok" is a ban and not a promise: whatever kind the model gives
// it, the plan forbids a discount, nothing waits to be accepted, the writer
// is told, and a text that mentions a discount all the same goes back.
func TestNoDiscountIsABanAndNotAPromise(t *testing.T) {
	const brief = "Son 30 günde sepetine ürün ekleyenlere haber ver. İndirim yok."
	pool := witnessed(t)
	id, err := campaign.Create(context.Background(), pool, brief)
	if err != nil {
		t.Fatal(err)
	}
	var told []llm.Asked
	writer := fakeWriter{
		plan: llm.Plan{Rules: []llm.Rule{
			{Kind: "event", Event: db.CartAdd, Period: last(30), Phrases: []string{"Son 30 günde sepetine ürün ekleyenlere"}},
			{Kind: "offer", Text: "İndirim yok", Phrases: []string{"İndirim yok"}},
		}},
		texts: func(channel string, asked llm.Asked, _ func(llm.Text)) llm.Text {
			told = append(told, asked)
			text := llm.Text{Body: "Merhaba {{first_name}}, sepetindeki ürünlerde %20 İNDİRİM seni bekliyor."}
			if asked.Feedback != "" {
				text.Body = "Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor."
			}
			if channel == db.Email {
				text.Subject = "Sepetin seni bekliyor"
			}
			return text
		},
	}
	view := written(t, pool, writer, id)
	if view.Status != campaign.Ready {
		t.Fatalf("status %q: %s", view.Status, view.Error)
	}
	var ban campaign.RuleView
	for _, rule := range view.Rules {
		if rule.Scope == "offer" {
			ban = rule
		}
	}
	if ban.Reading != "Mesajda indirim geçmeyecek" || ban.Unconfirmed {
		t.Errorf("the ban is shown as %+v", ban)
	}
	// Each text was refused once and asked for again with the reason.
	if len(told) != 4 || !told[0].NoDiscount || told[0].Offer != "" || told[0].Feedback != "" || !strings.Contains(told[1].Feedback, "discount") {
		t.Errorf("the writer was told %+v", told)
	}
	for _, text := range view.Texts {
		if strings.Contains(strings.ToLower(text.Body), "indirim") || strings.Contains(text.Body, "%") {
			t.Errorf("the %s still mentions a discount: %q", text.Channel, text.Body)
		}
	}
}

// A hold on the campaign that outlived the reading of the brief must not
// make the texts wait until it runs out.
func TestTheTextsStartAtOnceWhateverHoldWasLeft(t *testing.T) {
	pool := witnessed(t)
	id := newCampaign(t, pool)
	writer := fakeWriter{plan: samplePlan()}
	if view := prepared(t, pool, writer, id); view.Status != campaign.Chosen {
		t.Fatalf("status %q: %s", view.Status, view.Error)
	}
	if _, err := pool.Exec(context.Background(), "UPDATE campaigns SET locked_until = now() + interval '1 hour' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	if err := campaign.StartWriting(context.Background(), pool, id, noon); err != nil {
		t.Fatal(err)
	}
	// prepared gives up after ten seconds; the hold is an hour.
	if view := prepared(t, pool, writer, id); view.Status != campaign.Ready {
		t.Errorf("status %q: %s", view.Status, view.Error)
	}
}

// While a text arrives, half a placeholder is never shown.
func TestHalfAPlaceholderIsNotShown(t *testing.T) {
	pool := witnessed(t)
	id := newCampaign(t, pool)
	var seen []campaign.TextView
	writer := fakeWriter{plan: samplePlan(), texts: func(channel string, _ llm.Asked, onText func(llm.Text)) llm.Text {
		if channel == db.SMS {
			onText(llm.Text{Body: "Merhaba {{first_"})
			view, err := campaign.Load(context.Background(), pool, id, noon)
			if err != nil {
				t.Error(err)
			}
			seen = view.Texts
		}
		return llm.Text{Subject: map[string]string{db.Email: "Konu"}[channel], Body: "Merhaba {{first_name}}, sepetin seni bekliyor."}
	}}
	written(t, pool, writer, id)
	if len(seen) != 2 || seen[0].Body != "Merhaba " || seen[0].BodyNamed != "Merhaba " || seen[0].BodyNameless != "Merhaba " {
		t.Errorf("in the middle of the placeholder the view has %+v", seen)
	}
}

// A text the model wrote that says what the brief did not ("bugüne özel")
// goes back once with the reason. If it comes back the same it is shown
// with what was found, and the campaign cannot be approved until the
// marketer accepts it: the last word is theirs, and code holds the door.
func TestWhatTheModelAddedStopsTheApprovalUntilItIsAccepted(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	id, err := campaign.Create(ctx, pool, "Bugün kadınlar günü. İstanbul'daki müşterilere %10 indirim.")
	if err != nil {
		t.Fatal(err)
	}
	var told []llm.Asked
	writer := fakeWriter{
		plan: llm.Plan{Rules: []llm.Rule{
			{Kind: "city", Cities: []string{"İstanbul"}, Phrases: []string{"İstanbul'daki müşterilere"}},
			{Kind: "offer", Percent: 10, Text: "%10 indirim", Phrases: []string{"%10 indirim"}},
			{Kind: "topic", Phrases: []string{"Bugün kadınlar günü"}},
		}},
		texts: func(channel string, asked llm.Asked, _ func(llm.Text)) llm.Text {
			if channel == db.Email {
				return llm.Text{Subject: "Kadınlar Günü'n kutlu olsun", Body: "Merhaba {{first_name}},\n\nSana özel %10 indirim seni bekliyor."}
			}
			told = append(told, asked)
			return llm.Text{Body: "Merhaba {{first_name}}, Kadınlar Günü'n kutlu olsun! Bugüne özel %10 indirim seni bekliyor."}
		},
	}
	view := written(t, pool, writer, id)
	// The model is asked three times at most, and from the second time on it
	// gets its own text back with the reason.
	if len(told) != campaign.Attempts || told[0].Feedback != "" || told[0].Draft.Body != "" || !strings.Contains(told[1].Feedback, "bugüne özel") ||
		!strings.Contains(told[2].Draft.Body, "Bugüne özel") || told[0].Address != "sen" || told[0].SMSRoom < 100 {
		t.Fatalf("the writer of the SMS was told %+v", told)
	}
	sms, email := view.Texts[0], view.Texts[1]
	if view.Status != campaign.Ready || len(sms.Findings) != 1 || sms.Findings[0].Code != "time" || sms.Findings[0].Hard || !sms.Findings[0].Stops || len(email.Findings) != 0 {
		t.Fatalf("status %q, findings %+v and %+v", view.Status, sms.Findings, email.Findings)
	}
	// The way out is beside the text, added by code, and is not in the body.
	if sms.Footer != campaign.Footer(db.SMS) || strings.Contains(sms.Body, "RET") || email.Footer != campaign.Footer(db.Email) {
		t.Errorf("the footers are %q and %q", sms.Footer, email.Footer)
	}
	approval := campaign.Approval{Version: view.Version, SMS: view.Audience.SMS, Email: view.Audience.Email}
	var rejected campaign.Rejected
	if err := campaign.Approve(ctx, pool, id, approval, noon); !errors.As(err, &rejected) || messages(t, pool, "true") != 0 {
		t.Fatalf("an approval with an open finding: %v, %d messages", err, messages(t, pool, "true"))
	}
	// Accepting something that was not found, or a version that is not on
	// the screen, changes nothing.
	accept := func(version int, code, phrase string) error {
		return campaign.ChangeText(ctx, pool, id, db.SMS, campaign.Edit{Version: version, Accept: &campaign.Accepted{Code: code, Phrase: phrase}})
	}
	if err := accept(view.Version, "time", "yarına kadar"); !errors.Is(err, campaign.ErrNoSuch) {
		t.Errorf("accepting what was not found: %v", err)
	}
	if err := accept(view.Version+1, "time", "bugüne özel"); !errors.Is(err, campaign.ErrChanged) {
		t.Errorf("accepting on another version: %v", err)
	}
	if err := accept(view.Version, "time", "bugüne özel"); err != nil {
		t.Fatal(err)
	}
	view, _ = campaign.Load(ctx, pool, id, noon)
	if f := view.Texts[0].Findings[0]; !f.Accepted || f.Stops || view.Version != approval.Version+1 {
		t.Fatalf("after the acceptance: %+v, version %d", f, view.Version)
	}
	approval.Version = view.Version
	if err := campaign.Approve(ctx, pool, id, approval, noon); err != nil || messages(t, pool, "true") != approval.SMS+approval.Email {
		t.Errorf("the approval after the acceptance: %v, %d messages", err, messages(t, pool, "true"))
	}
	// Once the sending has begun a text does not change.
	if err := campaign.ChangeText(ctx, pool, id, db.SMS, campaign.Edit{Version: view.Version, Body: "Merhaba"}); !errors.Is(err, campaign.ErrSettled) {
		t.Errorf("a change after the approval: %v", err)
	}
}

// A text the marketer writes goes through the same check. What must never
// be in a text refuses it, and nothing is stored. What only the marketer
// can know (a date) is shown and stops nothing: they wrote it.
func TestTheMarketersOwnTextIsCheckedAndTheirDatesOnlyWarn(t *testing.T) {
	ctx := context.Background()
	pool, id := ready(t)
	view, _ := campaign.Load(ctx, pool, id, noon)
	before := view.Texts[0].Body
	change := func(channel, subject, body string) error {
		view, _ = campaign.Load(ctx, pool, id, noon)
		return campaign.ChangeText(ctx, pool, id, channel, campaign.Edit{Version: view.Version, Subject: subject, Body: body})
	}
	var rejected campaign.Rejected
	for name, body := range map[string]string{
		"a link":             "Merhaba {{first_name}}, sepetin seni bekliyor: 24.co/k",
		"a phone number":     "Merhaba {{first_name}}, sepetin için 0850 123 45 67'yi ara.",
		"another percentage": "Merhaba {{first_name}}, sepetinde %50 indirim seni bekliyor.",
		"161 characters":     "Merhaba {{first_name}}, " + strings.Repeat("sepetin seni bekliyor ", 6),
	} {
		if err := change(db.SMS, "", body); !errors.As(err, &rejected) || !rejected.Findings[0].Hard {
			t.Errorf("%s: %v, want it refused", name, err)
		}
	}
	if view, _ = campaign.Load(ctx, pool, id, noon); view.Texts[0].Body != before || view.Texts[0].Edited {
		t.Fatalf("a refused text was stored: %+v", view.Texts[0])
	}
	if err := change(db.SMS, "ignored for an SMS", "  Merhaba {{first_name}}, sepetin seni bekliyor.\r\nYarına kadar %30 indirim senin.  "); err != nil {
		t.Fatal(err)
	}
	// A date is something the marketer knows: it is no phone number.
	if err := change(db.Email, "Sepetin için son gün", "Merhaba {{first_name}},\n\nSepetin 31.12.2026'ya kadar seni bekliyor."); err != nil {
		t.Fatal(err)
	}
	view, _ = campaign.Load(ctx, pool, id, noon)
	sms, email := view.Texts[0], view.Texts[1]
	if sms.Body != "Merhaba {{first_name}}, sepetin seni bekliyor.\nYarına kadar %30 indirim senin." || sms.Subject != "" || !sms.Edited ||
		len(sms.Findings) != 1 || sms.Findings[0].Code != "time" || sms.Findings[0].Stops ||
		email.Subject != "Sepetin için son gün" || len(email.Findings) != 2 || email.Findings[0].Stops || email.Findings[1].Stops {
		t.Fatalf("the marketer's texts are stored as %+v and %+v", sms, email)
	}
	// An empty text, and a text for a channel the campaign has not, are nothing.
	if err := change(db.SMS, "", "  "); !errors.Is(err, campaign.ErrNoSuch) {
		t.Errorf("an empty text: %v", err)
	}
	if err := change("fax", "", "Merhaba"); !errors.Is(err, campaign.ErrNoSuch) {
		t.Errorf("a channel that is none: %v", err)
	}
	if err := campaign.Approve(ctx, pool, id, campaign.Approval{Version: view.Version, SMS: seen.SMS, Email: seen.Email}, noon); err != nil {
		t.Errorf("the approval of the marketer's own texts: %v", err)
	}
}

// A text that the check refuses is not written from the start again. The
// model gets its own text back with the reason; while it corrects it, the
// first text stays in the database whole and marked as being checked, and
// nothing of the correction is shown before it is complete. What it was
// refused for stays with the corrected text. The owner counted, with real
// Claude: 8 of 26 SMS and 12 of 26 e-mails started again on the screen.
func TestARefusedTextIsCorrectedInPlace(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	id, err := campaign.Create(ctx, pool, "İstanbul'daki müşterilere %10 indirim.")
	if err != nil {
		t.Fatal(err)
	}
	const first, second = "Merhaba {{first_name}}, sana özel %10 indirim seni bekliyor. Son gün yarın!", "Merhaba {{first_name}}, sana özel %10 indirim seni bekliyor. İyi alışverişler!"
	var during []string
	writer := fakeWriter{
		plan: llm.Plan{Rules: []llm.Rule{
			{Kind: "city", Cities: []string{"İstanbul"}, Phrases: []string{"İstanbul'daki müşterilere"}},
			{Kind: "offer", Percent: 10, Text: "%10 indirim", Phrases: []string{"%10 indirim"}},
		}},
		texts: func(channel string, asked llm.Asked, onText func(llm.Text)) llm.Text {
			if channel == db.Email {
				return llm.Text{Subject: "Sana özel %10 indirim", Body: "Merhaba {{first_name}},\n\nSana özel %10 indirim seni bekliyor."}
			}
			if asked.Draft.Body == "" {
				onText(llm.Text{Body: "Merhaba"})
				return llm.Text{Body: first}
			}
			// Asked again: with the text itself and the reasons, and with
			// nowhere to show a half-written correction.
			var body string
			var checking bool
			if err := pool.QueryRow(ctx, "SELECT body, checking FROM texts WHERE campaign_id = $1 AND channel = 'sms'", id).Scan(&body, &checking); err != nil {
				t.Error(err)
			}
			during = append(during, fmt.Sprintf("%v %v %v %s", asked.Draft.Body == first, onText == nil, checking, body))
			if !strings.Contains(asked.Feedback, "son gün") || !strings.Contains(asked.Feedback, "yarın") {
				t.Errorf("the model was told %q", asked.Feedback)
			}
			return llm.Text{Body: second}
		},
	}
	view := written(t, pool, writer, id)
	if want := []string{"true true true " + first}; !reflect.DeepEqual(during, want) {
		t.Errorf("while the text was corrected: %q, want %q", during, want)
	}
	sms := view.Texts[0]
	if view.Status != campaign.Ready || sms.Body != second || sms.Checking || len(sms.Findings) != 0 || len(sms.Corrected) != 2 ||
		!strings.Contains(sms.Corrected[0]+sms.Corrected[1], "son gün") || len(view.Texts[1].Corrected) != 0 {
		t.Fatalf("status %q, text %+v", view.Status, sms)
	}
	// The marketer's own text is theirs: nothing was corrected in it.
	if err := campaign.ChangeText(ctx, pool, id, db.SMS, campaign.Edit{Version: view.Version, Body: "Merhaba {{first_name}}, %10 indirim seni bekliyor."}); err != nil {
		t.Fatal(err)
	}
	if view, err = campaign.Load(ctx, pool, id, noon); err != nil || len(view.Texts[0].Corrected) != 0 || !view.Texts[0].Edited {
		t.Errorf("after the marketer's own text: %v, %+v", err, view.Texts[0])
	}
}
