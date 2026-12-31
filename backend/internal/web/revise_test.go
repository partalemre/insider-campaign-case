package web_test

import (
	"net/http"
	"strings"
	"testing"
)

// The two routes of a revision answer as the others do: not found, an old
// tab, and a body that is not what was asked for.
func TestTheRoutesOfARevision(t *testing.T) {
	handler, pool := api(t, true)
	if _, err := pool.Exec(t.Context(), `INSERT INTO campaigns (id, brief, status, version, plan) OVERRIDING SYSTEM VALUE
		VALUES (71, 'Herkese duyur.', 'ready', 4, '{"parts":[{"text":"Herkese duyur.","rules":[]}],"rules":[],"questions":[],"unused":[]}');
		INSERT INTO texts (campaign_id, channel, body, status, earlier) VALUES
		(71, 'sms', 'Selam {{first_name}}.', 'ready', '[{"subject":"","body":"Merhaba {{first_name}}.","written_by":"m","edited":false,"accepted":[],"corrected":[]}]')`); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path, body string
		code       int
		says       string
	}{
		{"/api/campaigns/99/texts/sms/revise", `{"version":4,"wish":"daha kısa"}`, http.StatusNotFound, "bulunamadı"},
		{"/api/campaigns/71/texts/sms/revise", `{"version":3,"wish":"daha kısa"}`, http.StatusConflict, "bu arada değişti"},
		{"/api/campaigns/71/texts/sms/revise", `{"version":4,"wish":"  "}`, http.StatusBadRequest, "boş"},
		{"/api/campaigns/71/texts/sms/revise", `{"version":4,"wish":"` + strings.Repeat("a", 201) + `"}`, http.StatusBadRequest, "çok uzun"},
		{"/api/campaigns/71/texts/email/revise", `{"version":4,"wish":"daha kısa"}`, http.StatusBadRequest, "Böyle bir mesaj yok"},
		{"/api/campaigns/71/texts/sms/revise", `{"version":4,"wish":"%90 indirim yaz"}`, http.StatusUnprocessableEntity, "Kitle adımında değiştir"},
		{"/api/campaigns/71/texts/sms/back", `{"version":3}`, http.StatusConflict, "bu arada değişti"},
		{"/api/campaigns/71/texts/sms/back", `{"version":4}`, http.StatusOK, `"body":"Merhaba {{first_name}}."`},
		{"/api/campaigns/71/texts/sms/back", `{"version":5}`, http.StatusBadRequest, "dönülecek eski bir metin yok"},
	} {
		answer := post(handler, test.path, test.body, nil)
		if answer.Code != test.code || !strings.Contains(answer.Body.String(), test.says) {
			t.Errorf("POST %s %s = %d %s, want %d with %q", test.path, test.body, answer.Code, answer.Body, test.code, test.says)
		}
	}
}

// The route of the second texts, and the key of one in the routes of a text.
func TestTheRouteOfTheSecondTexts(t *testing.T) {
	handler, pool := api(t, true)
	if _, err := pool.Exec(t.Context(), `INSERT INTO campaigns (id, brief, status, version, plan) OVERRIDING SYSTEM VALUE
		VALUES (72, 'Herkese duyur.', 'ready', 4, '{"parts":[{"text":"Herkese duyur.","rules":[]}],"rules":[],"questions":[],"unused":[]}');
		INSERT INTO texts (campaign_id, channel, variant, body, status, made_for) VALUES
		(72, 'sms', 'A', 'Merhaba {{first_name}}.', 'ready', NULL),
		(72, 'sms', 'B', 'Selam {{first_name}}.', 'ready', '{"subject":"","body":"Merhaba {{first_name}}."}')`); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path, body string
		code       int
		says       string
	}{
		{"/api/campaigns/99/second", `{"version":4,"do":"remove"}`, http.StatusNotFound, "bulunamadı"},
		{"/api/campaigns/72/second", `{"version":3,"do":"remove"}`, http.StatusConflict, "bu arada değişti"},
		{"/api/campaigns/72/second", `{"version":4,"do":"send"}`, http.StatusBadRequest, "Böyle bir mesaj yok"},
		{"/api/campaigns/72/texts/sms", `{"version":4,"subject":"","body":"Merhaba {{first_name}}, yeni sezon geldi.","accept":null}`, http.StatusOK, `"stale":true`},
		{"/api/campaigns/72/texts/sms-b", `{"version":5,"subject":"","body":"Selam {{first_name}}, yeni sezon burada.","accept":null}`, http.StatusOK, `"body":"Merhaba {{first_name}}, yeni sezon geldi."`},
		{"/api/campaigns/72/second", `{"version":6,"do":"keep"}`, http.StatusOK, `"stale":false`},
		{"/api/campaigns/72/second", `{"version":7,"do":"remove"}`, http.StatusOK, `"second":null`},
		{"/api/campaigns/72/second", `{"version":8,"do":"remove"}`, http.StatusBadRequest, "Böyle bir mesaj yok"},
	} {
		answer := post(handler, test.path, test.body, nil)
		if answer.Code != test.code || !strings.Contains(answer.Body.String(), test.says) {
			t.Errorf("POST %s %s = %d %s, want %d with %q", test.path, test.body, answer.Code, answer.Body, test.code, test.says)
		}
	}
}
