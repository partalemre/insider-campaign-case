package campaign_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/llm"
)

// troubled is a model that fails: with planErr for a plan, with textErr for
// a text. Otherwise it answers as the fake does.
type troubled struct {
	fakeWriter
	textErr error
}

func (w troubled) Write(ctx context.Context, channel string, asked llm.Asked, onText func(llm.Text)) (llm.Text, string, error) {
	if w.textErr != nil {
		// Half of a text had arrived.
		onText(llm.Text{Body: "Merhaba"})
		return llm.Text{}, "", w.textErr
	}
	return w.fakeWriter.Write(ctx, channel, asked, onText)
}

// Whatever happens to a request to the model, the marketer reads a plain
// sentence and the campaign does not stay "being written": a timeout, an
// overloaded API, a wrong key, no credit, a refused request, a refusal of
// the model, an answer that is too long, a dropped connection, the day's
// spending limit, an answer in the wrong shape.
func TestEveryFailureOfTheModelIsAPlainSentenceAndNothingStaysBeingWritten(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	for kind, says := range map[string]string{
		llm.Timeout: "zamanında cevap vermedi",
		llm.Busy:    "çok yoğun",
		llm.Key:     "API anahtarı geçersiz",
		llm.Credit:  "kredi kalmamış",
		llm.Request: "model adı yanlış olabilir",
		llm.Refusal: "yazmayı kabul etmedi",
		llm.Cut:     "yarıda kaldı",
		llm.Dropped: "bağlantı koptu",
		llm.Limit:   "harcama tavanı doldu",
		llm.Shape:   "beklenen biçimde değil",
	} {
		failure := llm.Failure{Kind: kind, Err: errors.New("as the log has it")}

		// While the brief is read: the campaign has nothing to go back to.
		view := prepared(t, pool, troubled{fakeWriter: fakeWriter{planErr: failure}}, newCampaign(t, pool))
		if view.Status != campaign.Failed || !strings.HasPrefix(view.Error, "İstek okunamadı. ") || !strings.Contains(view.Error, says) || strings.Contains(view.Error, "log has it") {
			t.Errorf("%s, for the plan: status %q, error %q", kind, view.Status, view.Error)
		}

		// While the texts are written: back to the audience, with no text
		// left half written, and the texts can be asked for again.
		id := newCampaign(t, pool)
		view = written(t, pool, troubled{fakeWriter: fakeWriter{plan: samplePlan()}, textErr: failure}, id)
		if view.Status != campaign.Chosen || len(view.Texts) != 0 || !strings.HasPrefix(view.Error, "Mesajlar yazılamadı. ") || !strings.Contains(view.Error, says) ||
			!strings.Contains(view.Error, "yeniden deneyebilirsin") || view.Audience == nil || view.Audience.Matching != 7 {
			t.Errorf("%s, for a text: status %q, %d texts, error %q", kind, view.Status, len(view.Texts), view.Error)
			continue
		}
		if err := campaign.StartWriting(ctx, pool, id, noon); err != nil {
			t.Fatal(err)
		}
		if view = prepared(t, pool, fakeWriter{plan: samplePlan()}, id); view.Status != campaign.Ready || len(view.Texts) != 2 || view.Error != "" {
			t.Errorf("%s: asked again, status %q, %d texts, error %q", kind, view.Status, len(view.Texts), view.Error)
		}
	}
}

// The owner's words: after a tap on an alternative or a ready answer the
// campaign became "hazırlanamadı". Now the proposal the marketer had stays:
// their last word is taken back, and the screen says why.
func TestAfterATapThatCannotBeCarriedOutTheProposalStays(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	proposal := samplePlan()
	proposal.Rules[0].Assumed, proposal.Rules[0].Alternatives = "Dönemi 30 gün aldım.", []string{"Son 7 gün", "Son 90 gün"}
	turned := samplePlan()
	turned.Rules = append([]llm.Rule{}, turned.Rules...)
	turned.Rules[1].Negated = false // the opposite of the brief: refused three times
	asked := 0
	writer := fakeWriter{plans: func(a llm.Asked) llm.Plan {
		asked++
		if len(a.Answers) == 1 && a.Answers[0].Answer == "Son 7 gün" {
			return turned
		}
		return proposal
	}}
	id := newCampaign(t, pool)
	before := prepared(t, pool, writer, id)
	if before.Status != campaign.Chosen || before.Audience.Matching != 7 {
		t.Fatalf("the proposal: status %q (%s)", before.Status, before.Error)
	}
	if err := campaign.Say(ctx, pool, id, campaign.Said{Version: before.Version, Rule: 1, Text: "Son 7 gün"}); err != nil {
		t.Fatal(err)
	}
	after := prepared(t, pool, writer, id)
	if after.Status != campaign.Chosen || len(after.Answers) != 0 || after.Audience == nil || after.Audience.Matching != 7 || len(after.Rules) != len(before.Rules) ||
		!strings.HasPrefix(after.Error, "Bu cevapla öneri yenilenemedi. ") || !strings.Contains(after.Error, "tersi") || !strings.HasSuffix(after.Error, "Önceki öneri duruyor.") ||
		after.Version <= before.Version || asked != 1+campaign.Attempts {
		t.Fatalf("after the tap: status %q, answers %+v, error %q, the model was asked %d times", after.Status, after.Answers, after.Error, asked)
	}
	// Another word of the marketer is taken as before, and the note goes.
	if err := campaign.Say(ctx, pool, id, campaign.Said{Version: after.Version, Rule: 1, Text: "Son 90 gün"}); err != nil {
		t.Fatal(err)
	}
	if again := prepared(t, pool, writer, id); again.Status != campaign.Chosen || len(again.Answers) != 1 || again.Error != "" {
		t.Errorf("after another tap: status %q, answers %+v, error %q", again.Status, again.Answers, again.Error)
	}
	// The texts can still be asked for: nothing was lost.
	if view := written(t, pool, writer, id); view.Status != campaign.Ready {
		t.Errorf("the texts after all that: status %q (%s)", view.Status, view.Error)
	}
}

// The day's spending limit: what the requests cost is added up by day, and
// when the limit is reached no request is sent until the next day.
func TestTheDaysSpendingLimitStopsNewRequests(t *testing.T) {
	ctx := context.Background()
	pool := witnessed(t)
	now := noon
	spend := campaign.Spend{Pool: pool, LimitUSD: 1, Now: func() time.Time { return now }}
	if err := spend.Before(ctx); err != nil {
		t.Fatalf("before anything was spent: %v", err)
	}
	spend.After(ctx, llm.Usage{What: "plan", Model: "claude-opus-5-6", Input: 1000, Output: 500, USD: 0.6})
	if err := spend.Before(ctx); err != nil {
		t.Fatalf("under the limit: %v", err)
	}
	spend.After(ctx, llm.Usage{What: "sms", Model: "claude-opus-5-6", Input: 900, Output: 100, USD: 0.45})
	if err := spend.Before(ctx); !errors.Is(err, campaign.ErrSpent) {
		t.Fatalf("over the limit: %v, want ErrSpent", err)
	}
	var requests int
	var in, out, micro int64
	if err := pool.QueryRow(ctx, "SELECT requests, tokens_in, tokens_out, micro_usd FROM spend WHERE day = $1", db.DayStart(now, 0)).Scan(&requests, &in, &out, &micro); err != nil ||
		requests != 2 || in != 1900 || out != 600 || micro != 1_050_000 {
		t.Errorf("the day's row: %v, %d requests, %d in, %d out, %d millionths of a dollar", err, requests, in, out, micro)
	}
	// Late in the evening it is still the same day; after midnight in Istanbul it is not.
	now = time.Date(2026, 12, 30, 23, 59, 0, 0, db.Istanbul)
	if err := spend.Before(ctx); !errors.Is(err, campaign.ErrSpent) {
		t.Errorf("at 23:59 of the same day: %v", err)
	}
	now = time.Date(2026, 12, 31, 0, 1, 0, 0, db.Istanbul)
	if err := spend.Before(ctx); err != nil {
		t.Errorf("the next day: %v", err)
	}
	// No limit is no limit.
	if err := (campaign.Spend{Pool: pool, Now: func() time.Time { return noon }}).Before(ctx); err != nil {
		t.Errorf("without a limit: %v", err)
	}
}
