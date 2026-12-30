package web_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/db/dbtest"
	"campaign/internal/web"
)

// waiting is the app over the ten witnesses with campaigns that wait for
// approval, each with the same two texts and its list frozen at `at`. Nine
// witnesses live in İstanbul: 6 get the SMS, 8 the e-mail.
func waiting(t *testing.T, app web.App, at time.Time, campaigns int) (http.Handler, *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	if err := db.SeedPeople(ctx, pool, at, db.People()[:10]); err != nil {
		t.Fatal(err)
	}
	for id := 1; id <= campaigns; id++ {
		for _, statement := range []string{
			`INSERT INTO campaigns (brief, status, plan) VALUES ('İstanbul', 'ready', '{"parts":[],"questions":[],"rules":[{"kind":"city","city":"İstanbul"}]}')`,
			`INSERT INTO texts (campaign_id, channel, subject, body, status) SELECT max(id), 'sms', '', 'Merhaba {{first_name}}, yeni sezon geldi.', 'ready' FROM campaigns`,
			`INSERT INTO texts (campaign_id, channel, subject, body, status) SELECT max(id), 'email', 'Yeni sezon', 'Merhaba {{first_name}},', 'ready' FROM campaigns`,
		} {
			if _, err := pool.Exec(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		if made, err := campaign.Refresh(ctx, pool, int64(id), at); !made || err != nil {
			t.Fatalf("the list of campaign %d: %v, %v", id, made, err)
		}
	}
	app.DB, app.PageDir, app.Writer, app.Prepared = pool, t.TempDir(), "test-model", func() bool { return true }
	return web.Handler(app), pool
}

func viewOf(t *testing.T, body []byte) (view campaign.View) {
	t.Helper()
	if err := json.Unmarshal(body, &view); err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	return view
}

// The sample brief sent twice: the second approval is told that everybody
// had the message, has to choose, and is not left with "nobody to send to".
func TestTheSameMessageASecondTimeNeedsAChoiceThroughTheAPI(t *testing.T) {
	now := time.Now()
	handler, pool := waiting(t, web.App{Now: func() time.Time { return now }}, now, 2)
	if got := post(handler, "/api/campaigns/1/approve", `{"version":1,"sms":6,"email":8,"repeat":""}`, nil); got.Code != http.StatusOK {
		t.Fatalf("the first campaign: %d %s", got.Code, got.Body)
	}
	shown := post(handler, "/api/campaigns/2/texts/sms/preview", `{"subject":"","body":"Merhaba {{first_name}}, bugün gel."}`, nil)
	if shown.Code != http.StatusOK || !strings.Contains(shown.Body.String(), `"body_named":"Merhaba Ece, bugün gel."`) || !strings.Contains(shown.Body.String(), `"body_nameless":"Merhaba, bugün gel."`) {
		t.Errorf("the preview of a draft: %d %s", shown.Code, shown.Body)
	}

	for body, want := range map[string]struct {
		code int
		says string
	}{
		`{"version":1,"sms":6,"email":8,"repeat":""}`:      {http.StatusConflict, "seçip yeniden onayla"},
		`{"version":1,"sms":6,"email":8,"repeat":"skip"}`:  {http.StatusUnprocessableEntity, "yine de göndermeyi seçebilirsin"},
		`{"version":1,"sms":6,"email":8,"repeat":"maybe"}`: {http.StatusBadRequest, ""},
	} {
		got := post(handler, "/api/campaigns/2/approve", body, nil)
		after, _ := campaign.Load(context.Background(), pool, 2, now)
		if got.Code != want.code || !strings.Contains(got.Body.String(), want.says) || after.Status != campaign.Ready {
			t.Errorf("%s = %d %s, status %q; want %d, “%s” and still ready", body, got.Code, got.Body, after.Status, want.code, want.says)
		}
	}
	got := post(handler, "/api/campaigns/2/approve", `{"version":1,"sms":6,"email":8,"repeat":"send"}`, nil)
	if view := viewOf(t, got.Body.Bytes()); got.Code != http.StatusOK || view.Status != campaign.Sending || view.Sending.SMS.Total != 6 || view.List.Choice != "send" {
		t.Errorf("to them too: %d %s", got.Code, got.Body)
	}
}

// A list older than a day: nothing goes, and the answer has made the new
// list that the screen shows next.
func TestAListOfYesterdayIsMadeAnewThroughTheAPI(t *testing.T) {
	now := time.Now()
	handler, pool := waiting(t, web.App{Now: func() time.Time { return now }}, now, 1)
	now = now.Add(25 * time.Hour)
	got := post(handler, "/api/campaigns/1/approve", `{"version":1,"sms":6,"email":8,"repeat":""}`, nil)
	view, _ := campaign.Load(context.Background(), pool, 1, now)
	if got.Code != http.StatusConflict || !strings.Contains(got.Body.String(), "bir günden eski") || view.Status != campaign.Ready ||
		view.Version != 2 || !view.List.At.Equal(now.UTC().Truncate(time.Microsecond)) {
		t.Fatalf("a list of yesterday: %d %s; then version %d, list %+v", got.Code, got.Body, view.Version, view.List)
	}
	var messages int
	pool.QueryRow(context.Background(), "SELECT count(*) FROM messages").Scan(&messages)
	if messages != 0 {
		t.Errorf("%d messages were written", messages)
	}
}

// When what was asked was done and only the reading of the new view fails,
// the answer does not say that it failed.
func TestWhatWasDoneIsNotReportedAsFailedWhenOnlyTheReadingFails(t *testing.T) {
	now := time.Now()
	failing := func(context.Context, *pgxpool.Pool, int64, time.Time) (campaign.View, error) {
		return campaign.View{}, errors.New("the database went away after the commit")
	}
	handler, pool := waiting(t, web.App{Now: func() time.Time { return now }, Load: failing}, now, 1)
	stored := post(handler, "/api/campaigns/1/texts/sms", `{"version":1,"subject":"","body":"Merhaba {{first_name}}, sezon açıldı.","accept":null}`, nil)
	approved := post(handler, "/api/campaigns/1/approve", `{"version":2,"sms":6,"email":8,"repeat":""}`, nil)
	if stored.Code != http.StatusNoContent || approved.Code != http.StatusNoContent || stored.Body.Len()+approved.Body.Len() != 0 {
		t.Errorf("the text: %d %s; the approval: %d %s; want 204 twice", stored.Code, stored.Body, approved.Code, approved.Body)
	}
	view, err := campaign.Load(context.Background(), pool, 1, now)
	if err != nil || view.Status != campaign.Sending || view.Texts[0].Body != "Merhaba {{first_name}}, sezon açıldı." || view.Sending.SMS.Total != 6 {
		t.Errorf("status %q, SMS %q, sending %+v (%v); want both done", view.Status, view.Texts[0].Body, view.Sending, err)
	}
	// What was not done is still an error.
	if again := post(handler, "/api/campaigns/1/texts/sms", `{"version":2,"subject":"","body":"Başka","accept":null}`, nil); again.Code != http.StatusConflict {
		t.Errorf("a text after the approval: %d, want 409", again.Code)
	}
}

func TestTheBriefIsWrittenAnewThroughTheAPI(t *testing.T) {
	now := time.Now()
	handler, pool := waiting(t, web.App{Now: func() time.Time { return now }}, now, 1)
	for body, want := range map[string]int{
		`{"version":1,"brief":"   "}`: http.StatusBadRequest,
		`{"version":1,"brief":"` + strings.Repeat("a", web.MaxBriefLength+1) + `"}`: http.StatusBadRequest,
		`{"version":7,"brief":"Ankara'dakilere haber ver."}`:                        http.StatusConflict,
		`{"brief":"Ankara'dakilere haber ver.","to":"all"}`:                         http.StatusBadRequest,
	} {
		if got := post(handler, "/api/campaigns/1/brief", body, nil); got.Code != want {
			t.Errorf("%.60s = %d %s, want %d", body, got.Code, got.Body, want)
		}
	}
	if got := post(handler, "/api/campaigns/9/brief", `{"version":1,"brief":"x"}`, nil); got.Code != http.StatusNotFound {
		t.Errorf("a campaign there is not = %d", got.Code)
	}
	got := post(handler, "/api/campaigns/1/brief", `{"version":1,"brief":"  Ankara'dakilere haber ver.  "}`, nil)
	if view := viewOf(t, got.Body.Bytes()); got.Code != http.StatusOK || view.ID != 1 || view.Brief != "Ankara'dakilere haber ver." ||
		view.Status != campaign.Understanding || view.Version != 2 || len(view.Texts) != 0 || view.List != nil {
		t.Fatalf("the new brief: %d %s", got.Code, got.Body)
	}
	var campaigns int
	pool.QueryRow(context.Background(), "SELECT count(*) FROM campaigns").Scan(&campaigns)
	if campaigns != 1 {
		t.Errorf("%d campaigns, want the one", campaigns)
	}
}
