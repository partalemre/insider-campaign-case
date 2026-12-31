package web_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/web"
)

// A sending for a later hour through the API (BON-2): the hour is Istanbul's,
// written as a datetime-local field writes it; an empty or past one is
// refused with a sentence; while the campaign waits nothing about it is
// changed; the approval can be taken back.
func TestASendingForALaterHourThroughTheAPI(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, db.Istanbul)
	handler, pool := waiting(t, web.App{Now: func() time.Time { return now }}, now, 1)
	queued := func() (n int) {
		pool.QueryRow(ctx, "SELECT count(*) FROM messages").Scan(&n)
		return n
	}
	approval := func(later bool, at string) string {
		return fmt.Sprintf(`{"version":1,"sms":6,"email":8,"repeat":"","later":%v,"at":%q}`, later, at)
	}
	for name, body := range map[string]string{
		"later with no hour":  approval(true, ""),
		"an hour that passed": approval(true, "2026-12-30T11:59"),
		"an hour, not later":  approval(false, "2026-12-31T09:00"),
	} {
		got := post(handler, "/api/campaigns/1/approve", body, nil)
		view, _ := campaign.Load(ctx, pool, 1, now)
		if got.Code != http.StatusUnprocessableEntity || !strings.Contains(got.Body.String(), "boş ya da geçmiş") || view.Status != campaign.Ready || queued() != 0 {
			t.Errorf("%s: %d %s; status %q, %d messages", name, got.Code, got.Body, view.Status, queued())
		}
	}

	got := post(handler, "/api/campaigns/1/approve", approval(true, "2026-12-31T09:00"), nil)
	view := viewOf(t, got.Body.Bytes())
	hour := time.Date(2026, 12, 31, 9, 0, 0, 0, db.Istanbul)
	if got.Code != http.StatusOK || view.Status != campaign.Scheduled || view.SendAt == nil || !view.SendAt.Equal(hour) || view.Sending != nil || queued() != 0 {
		t.Fatalf("approved for later: %d %s; %d messages", got.Code, got.Body, queued())
	}
	// While it waits: no other brief, no answer, no other text.
	for path, body := range map[string]string{
		"/api/campaigns/1/brief":     `{"version":1,"brief":"Herkese gönder."}`,
		"/api/campaigns/1/say":       `{"version":1,"rule":1,"text":"Ankara"}`,
		"/api/campaigns/1/texts/sms": `{"version":1,"subject":"","body":"Merhaba."}`,
	} {
		if got := post(handler, path, body, nil); got.Code != http.StatusConflict || !strings.Contains(got.Body.String(), "gönderim saatini bekliyor") {
			t.Errorf("%s while it waits: %d %s", path, got.Code, got.Body)
		}
	}
	// Taken back, for the version on the screen only.
	if got := post(handler, "/api/campaigns/1/unschedule", `{"version":7}`, nil); got.Code != http.StatusConflict {
		t.Errorf("taken back for another version: %d %s", got.Code, got.Body)
	}
	got = post(handler, "/api/campaigns/1/unschedule", `{"version":1}`, nil)
	if view = viewOf(t, got.Body.Bytes()); got.Code != http.StatusOK || view.Status != campaign.Ready || view.SendAt != nil || queued() != 0 {
		t.Fatalf("taken back: %d %s", got.Code, got.Body)
	}
	// Approved as before, without the two new fields: the sending starts now.
	got = post(handler, "/api/campaigns/1/approve", `{"version":1,"sms":6,"email":8,"repeat":""}`, nil)
	if view = viewOf(t, got.Body.Bytes()); got.Code != http.StatusOK || view.Status != campaign.Sending || queued() != 14 {
		t.Fatalf("approved for now: %d %s; %d messages", got.Code, got.Body, queued())
	}
	if got := post(handler, "/api/campaigns/1/unschedule", `{"version":1}`, nil); got.Code != http.StatusConflict || !strings.Contains(got.Body.String(), "vazgeçilemez") {
		t.Errorf("taken back after the start: %d %s", got.Code, got.Body)
	}
}
