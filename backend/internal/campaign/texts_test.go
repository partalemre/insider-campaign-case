package campaign_test

import (
	"context"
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
