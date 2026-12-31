package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"campaign/internal/campaign"
	"campaign/internal/provider"
	"campaign/internal/web"
)

// A sending is stopped through the API, once: the answer is the new view,
// with the messages that never went out counted as stopped. A second stop,
// and a stop of a campaign that is not being sent, change nothing and say so.
func TestASendingIsStoppedThroughTheAPIOnce(t *testing.T) {
	now := time.Now()
	handler, pool := waiting(t, web.App{Now: func() time.Time { return now }}, now, 2)
	if answer := post(handler, "/api/campaigns/1/stop", "{}", nil); answer.Code != http.StatusConflict {
		t.Errorf("stopping a campaign that waits for approval: %d %s, want 409", answer.Code, answer.Body)
	}
	if answer := post(handler, "/api/campaigns/1/approve", `{"version":1,"sms":6,"email":8}`, nil); answer.Code != http.StatusOK {
		t.Fatalf("the approval: %d %s", answer.Code, answer.Body)
	}
	answer := post(handler, "/api/campaigns/1/stop", "{}", nil)
	if answer.Code != http.StatusOK {
		t.Fatalf("the stop: %d %s, want 200 with the view", answer.Code, answer.Body)
	}
	view := viewOf(t, answer.Body.Bytes())
	if view.Status != campaign.Sending || view.Sending == nil || view.Sending.StoppedAt == nil ||
		view.Sending.SMS.Stopped != 6 || view.Sending.Email.Stopped != 8 || view.Sending.SMS.Queued+view.Sending.Email.Queued != 0 {
		t.Errorf("after the stop: status %q, %+v; want all 14 messages stopped and the moment of the stop", view.Status, view.Sending)
	}
	if answer := post(handler, "/api/campaigns/1/stop", "{}", nil); answer.Code != http.StatusConflict || !strings.Contains(answer.Body.String(), "Hiçbir şey değişmedi") {
		t.Errorf("a second stop: %d %s, want 409 and a sentence", answer.Code, answer.Body)
	}
	for _, path := range []string{"/api/campaigns/99/stop", "/api/campaigns/x/stop"} {
		if answer := post(handler, path, "{}", nil); answer.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, answer.Code)
		}
	}
	// The other campaign is untouched.
	if n := 0; pool.QueryRow(context.Background(), "SELECT count(*) FROM campaigns WHERE id = 2 AND stopped_at IS NULL AND status = 'ready'").Scan(&n) != nil || n != 1 {
		t.Error("the stop of one campaign touched another")
	}
}

// The proof is read from the sending service's own ledger at the moment of
// the question, and names nobody. When the service does not answer, the
// answer says so: the app's own count is never shown in its place.
func TestTheProofIsReadFromTheProvidersLedgerAndNamesNobody(t *testing.T) {
	ledger, err := provider.Open(filepath.Join(t.TempDir(), "ledger.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ledger.Close() })
	theirs := httptest.NewServer(provider.Handler(ledger, provider.NewFaults(nil)))
	address, _ := url.Parse(theirs.URL)
	now := time.Now()
	handler, pool := waiting(t, web.App{Now: func() time.Time { return now }, Provider: address}, now, 1)
	if answer := post(handler, "/api/campaigns/1/approve", `{"version":1,"sms":6,"email":8}`, nil); answer.Code != http.StatusOK {
		t.Fatalf("the approval: %d %s", answer.Code, answer.Body)
	}
	// The provider takes every SMS but one, and one of them a second time
	// under another key. The app calls every SMS sent.
	ctx := context.Background()
	rows, err := pool.Query(ctx, "SELECT id::text, address FROM messages WHERE channel = 'sms' ORDER BY customer_id")
	if err != nil {
		t.Fatal(err)
	}
	var keys, addresses []string
	for rows.Next() {
		var key, to string
		if err := rows.Scan(&key, &to); err != nil {
			t.Fatal(err)
		}
		keys, addresses = append(keys, key), append(addresses, to)
	}
	for i := 1; i < len(keys); i++ {
		if _, err := ledger.Accept(keys[i], provider.Message{Channel: "sms", To: addresses[i], Body: "x", Tag: "1"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ledger.Accept("another-key", provider.Message{Channel: "sms", To: addresses[1], Body: "x", Tag: "1"}); err != nil {
		t.Fatal(err)
	}
	// A message of another campaign is not this campaign's.
	if _, err := ledger.Accept("of-another-campaign", provider.Message{Channel: "sms", To: addresses[0], Body: "x", Tag: "2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE messages SET status = 'sent', sent_at = now() WHERE channel = 'sms'"); err != nil {
		t.Fatal(err)
	}

	ask := func() *httptest.ResponseRecorder {
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/api/campaigns/1/proof", nil))
		return answer
	}
	answer := ask()
	if answer.Code != http.StatusOK {
		t.Fatalf("the proof: %d %s", answer.Code, answer.Body)
	}
	var proof campaign.Proof
	if err := json.Unmarshal(answer.Body.Bytes(), &proof); err != nil {
		t.Fatal(err)
	}
	want := campaign.Proof{
		SMS:        campaign.ProofLane{People: 6, None: 1, One: 4, More: 1, Busiest: 6},
		Email:      campaign.ProofLane{People: 8, None: 8},
		OnlyOurs:   1,
		OnlyTheirs: 1,
	}
	if proof != want {
		t.Errorf("the proof is %+v, want %+v", proof, want)
	}
	for _, to := range addresses {
		if strings.Contains(answer.Body.String(), to) {
			t.Errorf("the proof names a number: %s", answer.Body)
		}
	}

	theirs.Close()
	if answer := ask(); answer.Code != http.StatusBadGateway || !strings.Contains(answer.Body.String(), "okunamadı") {
		t.Errorf("with the provider away: %d %s, want 502 and a sentence, not numbers", answer.Code, answer.Body)
	}
}

// "Count them as having bought" writes a purchase now, for a customer that
// exists, in a campaign that exists.
func TestAPurchaseOnTrialThroughTheAPI(t *testing.T) {
	now := time.Now()
	handler, pool := waiting(t, web.App{Now: func() time.Time { return now }}, now, 1)
	if answer := post(handler, "/api/campaigns/1/people/1/bought", "{}", nil); answer.Code != http.StatusNoContent {
		t.Fatalf("a purchase on trial: %d %s, want 204", answer.Code, answer.Body)
	}
	var n int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM customer_events WHERE customer_id = 1 AND kind = 'purchase' AND occurred_at = $1", now).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d purchases of customer 1 at this moment (%v), want 1", n, err)
	}
	for _, path := range []string{"/api/campaigns/1/people/999999/bought", "/api/campaigns/99/people/1/bought", "/api/campaigns/x/people/1/bought"} {
		if answer := post(handler, path, "{}", nil); answer.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, answer.Code)
		}
	}
}
