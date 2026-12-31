package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"campaign/internal/web"
)

func scrape(handler http.Handler) *httptest.ResponseRecorder {
	answer := httptest.NewRecorder()
	handler.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return answer
}

var (
	sampleLine = regexp.MustCompile(`^([a-z_]+)(?:\{(.*)\})? (\d+(?:\.\d+)?)$`)
	labelPair  = regexp.MustCompile(`^([a-z]+)="([a-z_]+)"$`)
	// Whatever a label may say. Anything else, a number or a name, fails.
	labels = map[string][]string{
		"channel": {"sms", "email"},
		"state":   {"queued", "retrying", "unknown", "sent", "failed", "consent_withdrawn", "purchased", "stopped"},
		"status":  {"understanding", "asking", "chosen", "writing", "ready", "scheduled", "sending", "done", "failed"},
		"reason":  {"asked", "down", "refused", "retry_after"},
	}
)

// samples reads the answer line by line, as Prometheus does, and fails on a
// line or a label it does not know.
func samples(t *testing.T, body string) map[string]float64 {
	t.Helper()
	got, typed := map[string]float64{}, map[string]bool{}
	for line := range strings.Lines(body) {
		line = strings.TrimSuffix(line, "\n")
		if name, ok := strings.CutPrefix(line, "# TYPE "); ok {
			typed[strings.TrimSuffix(name, " gauge")] = true
			continue
		}
		if strings.HasPrefix(line, "# HELP ") {
			continue
		}
		parts := sampleLine.FindStringSubmatch(line)
		if parts == nil || !typed[parts[1]] {
			t.Errorf("the line %q is not a number with a type", line)
			continue
		}
		if parts[2] != "" {
			for pair := range strings.SplitSeq(parts[2], ",") {
				label := labelPair.FindStringSubmatch(pair)
				if label == nil || !slices.Contains(labels[label[1]], label[2]) {
					t.Errorf("the line %q has the label %q, which is not on a closed list", line, pair)
				}
			}
		}
		key := strings.TrimSuffix(line, " "+parts[3])
		if _, twice := got[key]; twice {
			t.Errorf("%s is there twice", key)
		}
		got[key], _ = strconv.ParseFloat(parts[3], 64)
	}
	return got
}

func TestTheMetricsAreTheSendingInNumbersAndNameNobody(t *testing.T) {
	now := time.Now()
	handler, pool := waiting(t, web.App{Now: func() time.Time { return now }}, now, 2)
	if got := post(handler, "/api/campaigns/1/approve", `{"version":1,"sms":6,"email":8,"repeat":""}`, nil); got.Code != http.StatusOK {
		t.Fatalf("the approval: %d %s", got.Code, got.Body)
	}
	before := samples(t, scrape(handler).Body.String())
	if _, there := before["campaign_worker_last_seen_seconds"]; there {
		t.Error("no worker ever gave a sign of life, and the metrics say when one did")
	}
	ctx := context.Background()
	for _, statement := range []string{
		`UPDATE messages SET status = 'sent', sent_at = now() WHERE id IN (SELECT id FROM messages WHERE channel = 'sms' ORDER BY id LIMIT 2)`,
		`UPDATE channels SET reason = 'asked', detail = 'a secret of the provider', per_second = 40 WHERE channel = 'email'`,
		`INSERT INTO workers (id, seen_at) VALUES (gen_random_uuid(), now() - interval '1 hour'), (gen_random_uuid(), now() - interval '20 seconds')`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}

	answer := scrape(handler)
	body := answer.Body.String()
	if kind := answer.Header().Get("Content-Type"); answer.Code != http.StatusOK || !strings.HasPrefix(kind, "text/plain; version=0.0.4") {
		t.Fatalf("GET /metrics = %d %q", answer.Code, kind)
	}
	got := samples(t, body)
	for name, want := range map[string]float64{
		`campaign_messages{channel="sms",state="sent"}`:            2,
		`campaign_messages{channel="sms",state="queued"}`:          4,
		`campaign_messages{channel="email",state="queued"}`:        8,
		`campaign_messages{channel="email",state="purchased"}`:     0,
		`campaign_campaigns{status="sending"}`:                     1,
		`campaign_campaigns{status="ready"}`:                       1,
		`campaign_campaigns{status="done"}`:                        0,
		`campaign_channel_waiting{channel="email",reason="asked"}`: 1,
		`campaign_channel_waiting{channel="email",reason="down"}`:  0,
		`campaign_channel_waiting{channel="sms",reason="asked"}`:   0,
		`campaign_channel_pace_per_second{channel="sms"}`:          70,
		`campaign_channel_pace_per_second{channel="email"}`:        40,
	} {
		if n, there := got[name]; !there || n != want {
			t.Errorf("%s = %v (there: %v), want %v", name, n, there, want)
		}
	}
	if seen := got["campaign_worker_last_seen_seconds"]; seen < 20 || seen > 60 {
		t.Errorf("the newest sign of life was %v seconds ago, want about 20", seen)
	}

	// Nothing of a person, a campaign or a message. The ids of customers are
	// small numbers that a count may equal: that no label carries one is what
	// samples checks.
	rows, _ := pool.Query(ctx, `SELECT first_name FROM customers WHERE first_name <> ''
		UNION SELECT phone FROM customers WHERE phone <> '' UNION SELECT email FROM customers WHERE email <> ''
		UNION SELECT brief FROM campaigns UNION SELECT body FROM texts UNION SELECT subject FROM texts WHERE subject <> ''
		UNION SELECT id::text FROM messages UNION SELECT id::text FROM workers UNION SELECT detail FROM channels WHERE detail <> ''`)
	private, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(private) < 40 {
		t.Fatalf("%d private values, %v", len(private), err)
	}
	for _, value := range private {
		if strings.Contains(body, value) {
			t.Errorf("the metrics contain %q", value)
		}
	}
	if found := regexp.MustCompile(`@|\+|\d{7,}`).FindString(body); found != "" {
		t.Errorf("the metrics contain %q, which looks like an address or a number of somebody", found)
	}
}

func TestTheMetricsWaitForTheDatabase(t *testing.T) {
	handler, _ := api(t, false)
	if answer := scrape(handler); answer.Code != http.StatusServiceUnavailable {
		t.Errorf("before the database is prepared: %d, want 503", answer.Code)
	}
	if answer := scrape(handlerFor(t, stoppedDatabaseURL(t))); answer.Code != http.StatusServiceUnavailable {
		t.Errorf("with the database stopped: %d, want 503", answer.Code)
	}
}
