package web_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/db/dbtest"
	"campaign/internal/web"
)

// api is the app's routes over a test database with the ten witnesses.
func api(t *testing.T, prepared bool) (http.Handler, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	if err := db.SeedPeople(context.Background(), pool, time.Now(), db.People()[:10]); err != nil {
		t.Fatal(err)
	}
	return web.Handler(web.App{DB: pool, PageDir: t.TempDir(), Writer: "test-model",
		Prepared: func() bool { return prepared }, Now: time.Now}), pool
}

func post(handler http.Handler, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestABriefBecomesACampaignInTheList(t *testing.T) {
	handler, _ := api(t, true)
	created := post(handler, "/api/campaigns", `{"brief":"  İstanbul'daki kullanıcılara haber ver.  "}`, nil)
	if created.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s, want 201", created.Code, created.Body)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/campaigns", nil))
	var list []campaign.Summary
	json.Unmarshal(recorder.Body.Bytes(), &list)
	if len(list) != 1 || list[0].Brief != "İstanbul'daki kullanıcılara haber ver." || list[0].Status != campaign.Understanding {
		t.Errorf("the list: %s", recorder.Body)
	}
}

func TestThePeopleBehindTheDotsThroughTheAPI(t *testing.T) {
	handler, pool := api(t, true)
	get := func(path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		return recorder
	}
	var people campaign.People
	answer := get("/api/people")
	json.Unmarshal(answer.Body.Bytes(), &people)
	if answer.Code != http.StatusOK || people.Total != 10 || people.PerDot != 1 || len(people.People) != 10 {
		t.Fatalf("GET /api/people = %d %s", answer.Code, answer.Body)
	}
	// No phone number and no e-mail address in what the browser gets.
	if body := answer.Body.String(); strings.Contains(body, "+90") || strings.Contains(body, "@") {
		t.Errorf("the people carry an address: %s", body)
	}

	pool.Exec(context.Background(), `INSERT INTO campaigns (brief, status, plan) VALUES ('Ankara', 'ready',
		'{"parts":[],"questions":[],"rules":[{"kind":"city","city":"Ankara"}]}')`)
	var verdicts []campaign.Verdict
	answer = get("/api/campaigns/1/people")
	json.Unmarshal(answer.Body.Bytes(), &verdicts)
	// Only the tenth witness lives in Ankara.
	if answer.Code != http.StatusOK || len(verdicts) != 10 || len(verdicts[0].Failed) != 1 || len(verdicts[9].Failed) != 0 {
		t.Errorf("GET /api/campaigns/1/people = %d %s", answer.Code, answer.Body)
	}
	// One person's texts: before any text is written there is only why a
	// channel is closed to them. The second witness refused the SMS.
	var texts campaign.PersonTexts
	answer = get("/api/campaigns/1/people/2")
	json.Unmarshal(answer.Body.Bytes(), &texts)
	if answer.Code != http.StatusOK || texts.SMS.Blocked != "refused" || texts.Email.Blocked != "" || texts.SMS.Body != "" {
		t.Errorf("GET /api/campaigns/1/people/2 = %d %s", answer.Code, answer.Body)
	}
	for _, path := range []string{"/api/campaigns/99/people", "/api/campaigns/x/people", "/api/campaigns/1/people/99", "/api/campaigns/1/people/x"} {
		if missing := get(path); missing.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, missing.Code)
		}
	}
}

func TestAskingForTheTextsThroughTheAPI(t *testing.T) {
	handler, pool := api(t, true)
	ctx := context.Background()
	// Three campaigns written straight into the tables: one whose audience
	// is known, one for a city where nobody lives, one with an open question.
	for _, row := range [][2]string{
		{"chosen", `{"parts":[],"questions":[],"rules":[{"kind":"city","city":"İstanbul"}]}`},
		{"chosen", `{"parts":[],"questions":[],"rules":[{"kind":"city","city":"Hakkari"}]}`},
		{"asking", `{"parts":[],"questions":["Kime?"],"rules":[]}`},
	} {
		if _, err := pool.Exec(ctx, "INSERT INTO campaigns (brief, status, plan) VALUES ('istek', $1, $2)", row[0], row[1]); err != nil {
			t.Fatal(err)
		}
	}
	texts := func() (count int) {
		pool.QueryRow(ctx, "SELECT count(*) FROM texts").Scan(&count)
		return count
	}
	for _, try := range []string{"the first click", "the second click"} {
		answer := post(handler, "/api/campaigns/1/write", `{"version":1}`, nil)
		var view campaign.View
		json.Unmarshal(answer.Body.Bytes(), &view)
		if answer.Code != http.StatusOK || view.Status != campaign.Writing || len(view.Texts) != 2 || texts() != 2 {
			t.Fatalf("%s: %d %s; %d texts in the table, want 200, writing and 2", try, answer.Code, answer.Body, texts())
		}
	}
	for path, want := range map[string]int{
		"/api/campaigns/2/write":  http.StatusUnprocessableEntity, // nobody to write to
		"/api/campaigns/3/write":  http.StatusConflict,            // the audience is not known
		"/api/campaigns/99/write": http.StatusNotFound,
		"/api/campaigns/x/write":  http.StatusNotFound,
	} {
		if answer := post(handler, path, `{"version":1}`, nil); answer.Code != want {
			t.Errorf("POST %s = %d %s, want %d", path, answer.Code, answer.Body, want)
		}
	}
	// A tab that shows another version of the campaign starts nothing, and
	// neither does a request that names none.
	if _, err := pool.Exec(ctx, `INSERT INTO campaigns (brief, status, version, plan) VALUES ('istek', 'chosen', 3,
		'{"parts":[],"questions":[],"rules":[{"kind":"city","city":"İstanbul"}]}')`); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"version":2}`, `{}`} {
		if answer := post(handler, "/api/campaigns/4/write", body, nil); answer.Code != http.StatusConflict || !strings.Contains(answer.Body.String(), "eski hâlini") {
			t.Errorf("POST write %s for version 3 = %d %s, want 409", body, answer.Code, answer.Body)
		}
	}
	if texts() != 2 {
		t.Errorf("%d texts in the table after the refusals, want 2", texts())
	}
}

func TestAPostFromAnotherSiteOrAnOverlongBriefIsRejected(t *testing.T) {
	handler, pool := api(t, true)
	long := `{"brief":"` + strings.Repeat("ş", web.MaxBriefLength+1) + `"}`
	for name, try := range map[string]struct {
		body    string
		headers map[string]string
		want    int
	}{
		"another site, by Origin":         {`{"brief":"x"}`, map[string]string{"Origin": "https://evil.example"}, 403},
		"another site, by Sec-Fetch-Site": {`{"brief":"x"}`, map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		"a form, not JSON":                {`brief=x`, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, 415},
		"a brief one character too long":  {long, nil, 400},
		"a body far too large":            {`{"brief":"` + strings.Repeat("x", 20<<10) + `"}`, nil, 400},
		"an empty brief":                  {`{"brief":"   "}`, nil, 400},
		"an unknown field":                {`{"brief":"x","status":"ready"}`, nil, 400},
	} {
		if got := post(handler, "/api/campaigns", try.body, try.headers); got.Code != try.want {
			t.Errorf("%s: %d %s, want %d", name, got.Code, got.Body, try.want)
		}
	}
	var count int
	pool.QueryRow(context.Background(), "SELECT count(*) FROM campaigns").Scan(&count)
	if count != 0 {
		t.Errorf("%d campaigns were created by rejected requests", count)
	}
	// The app's own page, and a brief of exactly the longest length, pass.
	ok := post(handler, "/api/campaigns", `{"brief":"`+strings.Repeat("ş", web.MaxBriefLength)+`"}`,
		map[string]string{"Origin": "http://example.com", "Sec-Fetch-Site": "same-origin"})
	if ok.Code != http.StatusCreated {
		t.Errorf("the app's own request: %d %s, want 201", ok.Code, ok.Body)
	}
}

func TestTheAPIAnswers503UntilTheDatabaseIsPrepared(t *testing.T) {
	handler, _ := api(t, false)
	for _, path := range []string{"/api/app", "/api/campaigns", "/readyz"} {
		if code, _ := get(handler, path); code != http.StatusServiceUnavailable {
			t.Errorf("%s = %d before the database is prepared, want 503", path, code)
		}
	}
	if code, _ := get(handler, "/healthz"); code != http.StatusOK {
		t.Errorf("/healthz = %d, want 200 also while preparing", code)
	}
}

// The live stream sends the whole view, and sends it again only when it changed.
func TestTheLiveStreamSendsTheViewAndThenEveryChange(t *testing.T) {
	handler, pool := api(t, true)
	server := httptest.NewServer(handler)
	defer server.Close()
	id, err := campaign.Create(context.Background(), pool, "İstanbul'daki kullanıcılara haber ver.")
	if err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/campaigns/1/events", nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if got := response.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("Content-Type %q", got)
	}
	lines := bufio.NewScanner(response.Body)
	next := func() campaign.View {
		for lines.Scan() {
			if data, found := strings.CutPrefix(lines.Text(), "data: "); found {
				var view campaign.View
				if err := json.Unmarshal([]byte(data), &view); err != nil {
					t.Fatal(err)
				}
				return view
			}
		}
		t.Fatalf("the stream ended: %v", lines.Err())
		return campaign.View{}
	}
	if first := next(); first.ID != id || first.Status != campaign.Understanding {
		t.Fatalf("the first event: %+v", first)
	}
	if _, err := pool.Exec(ctx, "UPDATE campaigns SET status = 'failed', error = 'deneme' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	if second := next(); second.Status != campaign.Failed || second.Error != "deneme" {
		t.Fatalf("the second event: %+v", second)
	}
}

func TestApprovingThroughTheAPI(t *testing.T) {
	handler, pool := api(t, true)
	ctx := context.Background()
	// A campaign that waits for approval, written straight into the tables.
	plan := `{"parts":[],"questions":[],"rules":[{"kind":"city","city":"İstanbul"}]}`
	if _, err := pool.Exec(ctx, `INSERT INTO campaigns (brief, status, plan) VALUES ('İstanbul', 'ready', $1);
		`, plan); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO texts (campaign_id, channel, subject, body, status) VALUES
		(1, 'sms', '', 'Merhaba {{first_name}},', 'ready'), (1, 'email', 'Konu', 'Merhaba {{first_name}},', 'ready')`); err != nil {
		t.Fatal(err)
	}
	// Nine witnesses live in İstanbul: 6 get the SMS, 8 the e-mail.
	if got := post(handler, "/api/campaigns/1/approve", `{"version":1,"sms":6,"email":9}`, nil); got.Code != http.StatusConflict {
		t.Fatalf("numbers that are not true: %d %s, want 409", got.Code, got.Body)
	}
	approved := post(handler, "/api/campaigns/1/approve", `{"version":1,"sms":6,"email":8}`, nil)
	var view campaign.View
	json.Unmarshal(approved.Body.Bytes(), &view)
	if approved.Code != http.StatusOK || view.Status != campaign.Sending || view.Sending.SMS.Total != 6 || view.Sending.Email.Queued != 8 {
		t.Fatalf("approval: %d %s", approved.Code, approved.Body)
	}
	if again := post(handler, "/api/campaigns/1/approve", `{"version":1,"sms":6,"email":8}`, nil); again.Code != http.StatusOK {
		t.Errorf("the same approval again: %d %s, want 200", again.Code, again.Body)
	}

	// A campaign for a city where nobody lives would send nothing: refused.
	if _, err := pool.Exec(ctx, `INSERT INTO campaigns (brief, status, plan) VALUES ('Hakkari', 'ready',
		'{"parts":[],"questions":[],"rules":[{"kind":"city","city":"Hakkari"}]}')`); err != nil {
		t.Fatal(err)
	}
	empty := post(handler, "/api/campaigns/2/approve", `{"version":1,"sms":0,"email":0}`, nil)
	if after, _ := campaign.Load(ctx, pool, 2, time.Now()); empty.Code != http.StatusUnprocessableEntity || after.Status != campaign.Ready {
		t.Errorf("a campaign for nobody: %d %s, status %q; want 422 and still ready", empty.Code, empty.Body, after.Status)
	}
	if missing := post(handler, "/api/campaigns/99/approve", `{"version":1,"sms":0,"email":0}`, nil); missing.Code != http.StatusNotFound {
		t.Errorf("a campaign that does not exist: %d, want 404", missing.Code)
	}
}

// What the model proposed by itself is stopped by the server, not by the
// screen: the texts are refused until the marketer accepts it, and an
// acceptance is taken only for the version of the campaign they saw.
// A text is changed and a finding accepted through the API: a text that
// must not go out is answered with 422 and the reason, and is not stored.
func TestATextIsChangedThroughTheAPI(t *testing.T) {
	handler, pool := api(t, true)
	ctx := context.Background()
	for _, statement := range []string{
		`INSERT INTO campaigns (brief, status, plan) VALUES ('İstanbul', 'ready', '{"parts":[],"questions":[],"rules":[{"kind":"city","cities":["İstanbul"]}]}')`,
		`INSERT INTO texts (campaign_id, channel, subject, body, status) VALUES
			(1, 'sms', '', 'Merhaba {{first_name}}, son gün! Mağazamıza bekleriz.', 'ready'), (1, 'email', 'Konu', 'Merhaba {{first_name}},', 'ready')`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if got := post(handler, "/api/campaigns/1/approve", `{"version":1,"sms":6,"email":8}`, nil); got.Code != http.StatusUnprocessableEntity {
		t.Fatalf("an approval over an open finding: %d %s, want 422", got.Code, got.Body)
	}
	refused := post(handler, "/api/campaigns/1/texts/sms", `{"version":1,"subject":"","body":"Merhaba {{first_name}}, 24.co/k adresine bekleriz.","accept":null}`, nil)
	if refused.Code != http.StatusUnprocessableEntity || !strings.Contains(refused.Body.String(), "bağlantı") {
		t.Errorf("a text with a link: %d %s", refused.Code, refused.Body)
	}
	if got := post(handler, "/api/campaigns/1/texts/sms", `{"version":7,"subject":"","body":"Merhaba","accept":null}`, nil); got.Code != http.StatusConflict {
		t.Errorf("another version: %d %s, want 409", got.Code, got.Body)
	}
	accepted := post(handler, "/api/campaigns/1/texts/sms", `{"version":1,"subject":"","body":"","accept":{"code":"time","phrase":"son gün"}}`, nil)
	var view campaign.View
	json.Unmarshal(accepted.Body.Bytes(), &view)
	if accepted.Code != http.StatusOK || view.Version != 2 || len(view.Texts[0].Findings) != 1 || view.Texts[0].Findings[0].Stops {
		t.Fatalf("the acceptance: %d %s", accepted.Code, accepted.Body)
	}
	if got := post(handler, "/api/campaigns/1/approve", `{"version":2,"sms":6,"email":8}`, nil); got.Code != http.StatusOK {
		t.Errorf("the approval after it: %d %s", got.Code, got.Body)
	}
	if got := post(handler, "/api/campaigns/1/texts/sms", `{"version":2,"subject":"","body":"Merhaba","accept":null}`, nil); got.Code != http.StatusConflict {
		t.Errorf("a change after the approval: %d %s, want 409", got.Code, got.Body)
	}
}

func TestAProposalIsAcceptedThroughTheAPIBeforeTheTextsAreWritten(t *testing.T) {
	handler, pool := api(t, true)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO campaigns (brief, status, plan) VALUES ('Müşterilerin yarısına gönder', 'chosen',
		'{"parts":[],"questions":[],"rules":[{"kind":"everyone","assumed":"İstekte yazmıyordu, bunu ben ekledim.","unconfirmed":true}]}')`); err != nil {
		t.Fatal(err)
	}
	said := func(body string) (int, campaign.View) {
		answer := post(handler, "/api/campaigns/1/say", body, nil)
		var view campaign.View
		json.Unmarshal(answer.Body.Bytes(), &view)
		return answer.Code, view
	}
	if answer := post(handler, "/api/campaigns/1/write", `{"version":1}`, nil); answer.Code != http.StatusConflict || !strings.Contains(answer.Body.String(), "kabul etmeden") {
		t.Fatalf("asking for the texts of an unaccepted proposal = %d %s, want 409", answer.Code, answer.Body)
	}
	for body, want := range map[string]int{
		`{"version":7,"question":0,"rule":1,"answer":0,"text":""}`:        http.StatusConflict,   // another version than the one stored
		`{"version":1,"question":0,"rule":2,"answer":0,"text":""}`:        http.StatusBadRequest, // no such rule
		`{"version":1,"question":0,"rule":1,"answer":0,"text":"Herkese"}`: http.StatusBadRequest, // not one of its alternatives
		`{"version":1,"rule":1,"mind":"changed"}`:                         http.StatusBadRequest, // not what the API takes
	} {
		if code, _ := said(body); code != want {
			t.Errorf("%s = %d, want %d", body, code, want)
		}
	}
	if answer := post(handler, "/api/campaigns/9/say", `{"version":1,"question":0,"rule":1,"answer":0,"text":""}`, nil); answer.Code != http.StatusNotFound {
		t.Errorf("a campaign there is not = %d, want 404", answer.Code)
	}
	var texts int
	pool.QueryRow(ctx, "SELECT count(*) FROM texts").Scan(&texts)
	if texts != 0 {
		t.Fatalf("%d texts were written for a proposal nobody accepted", texts)
	}

	// The acceptance: the answer is stored and the plan will be made again.
	code, view := said(`{"version":1,"question":0,"rule":1,"answer":0,"text":""}`)
	if code != http.StatusOK || view.Status != campaign.Understanding || view.Version != 2 || len(view.Answers) != 1 ||
		view.Answers[0].Kind != "accept" || view.Answers[0].Answer != "Herkese gönder" {
		t.Fatalf("the acceptance = %d, %+v", code, view)
	}
	// The same tap again finds another version, and changes nothing.
	if code, _ := said(`{"version":1,"question":0,"rule":1,"answer":0,"text":""}`); code != http.StatusConflict {
		t.Errorf("the same acceptance again = %d, want 409", code)
	}
	// Once the campaign is approved, nothing that was said changes.
	pool.Exec(ctx, "UPDATE campaigns SET status = 'sending' WHERE id = 1")
	if answer := post(handler, "/api/campaigns/1/say", `{"version":2,"question":0,"rule":0,"answer":1,"text":""}`, nil); answer.Code != http.StatusConflict || !strings.Contains(answer.Body.String(), "değişmez") {
		t.Errorf("taking an answer back after the texts = %d %s, want 409", answer.Code, answer.Body)
	}
}
