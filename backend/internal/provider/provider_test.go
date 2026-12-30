package provider_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"campaign/internal/provider"
)

const sms = `{"channel":"sms","to":"+905550000001","body":"Merhaba","tag":"12"}`
const email = `{"channel":"email","to":"a@example.test","subject":"Selam","body":"Merhaba","tag":"12"}`

// open starts a provider on the ledger file at path, as a start of the
// program would.
func open(t *testing.T, path string) http.Handler {
	t.Helper()
	l, err := provider.Open(path)
	if err != nil {
		t.Fatalf("open ledger: %v", err)
	}
	t.Cleanup(func() { l.Close() })
	return provider.Handler(l, provider.NewFaults(nil))
}

func newLedgerPath(t *testing.T) string {
	return filepath.Join(t.TempDir(), "ledger.jsonl")
}

func request(h http.Handler, method, target, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// accept posts a message that must be accepted and returns its id.
func accept(t *testing.T, h http.Handler, key, body string) string {
	t.Helper()
	w := request(h, "POST", "/messages", key, body)
	if w.Code != http.StatusAccepted {
		t.Fatalf("POST /messages: got %d %s, want 202", w.Code, w.Body)
	}
	var answer struct{ ID string }
	decode(t, w, &answer)
	return answer.ID
}

func decode(t *testing.T, w *httptest.ResponseRecorder, into any) {
	t.Helper()
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type: got %q, want application/json", got)
	}
	if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
		t.Fatalf("answer %q is not the expected JSON: %v", w.Body, err)
	}
}

func counts(t *testing.T, h http.Handler, target string) provider.Counts {
	t.Helper()
	var c provider.Counts
	decode(t, request(h, "GET", target, "", ""), &c)
	return c
}

func entries(t *testing.T, h http.Handler, target string) []provider.Entry {
	t.Helper()
	var es []provider.Entry
	decode(t, request(h, "GET", target, "", ""), &es)
	return es
}

func lines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		return nil
	}
	if !bytes.HasSuffix(data, []byte("\n")) {
		t.Fatalf("the ledger file does not end with a newline: %q", data)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestHealthChecksAnswerReady(t *testing.T) {
	h := open(t, newLedgerPath(t))
	for _, target := range []string{"/healthz", "/readyz"} {
		w := request(h, "GET", target, "", "")
		if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"status":"ready"}` {
			t.Errorf("GET %s: got %d %s", target, w.Code, w.Body)
		}
	}
}

func TestAcceptedMessageIsOneLineAndIsCounted(t *testing.T) {
	path := newLedgerPath(t)
	h := open(t, path)

	if id := accept(t, h, "key-1", sms); id != "1" {
		t.Errorf("first id: got %q, want 1", id)
	}
	if id := accept(t, h, "key-2", email); id != "2" {
		t.Errorf("second id: got %q, want 2", id)
	}

	if got := lines(t, path); len(got) != 2 {
		t.Fatalf("ledger file: got %d lines, want 2: %q", len(got), got)
	}
	want := provider.Counts{Accepted: 2, SMS: 1, Email: 1, Keys: 2}
	if got := counts(t, h, "/ledger.json"); got != want {
		t.Errorf("counts: got %+v, want %+v", got, want)
	}

	es := entries(t, h, "/ledger/entries.json")
	if len(es) != 2 {
		t.Fatalf("entries: got %d, want 2", len(es))
	}
	first := provider.Entry{N: 1, Key: "key-1", Message: provider.Message{
		Channel: "sms", To: "+905550000001", Body: "Merhaba", Tag: "12",
	}, AcceptedAt: es[0].AcceptedAt}
	if es[0] != first {
		t.Errorf("first entry: got %+v, want %+v", es[0], first)
	}
	if es[1].N != 2 || es[1].Subject != "Selam" {
		t.Errorf("second entry: got %+v", es[1])
	}
	if age := time.Since(es[0].AcceptedAt); age < 0 || age > time.Minute {
		t.Errorf("accepted_at %v is not now", es[0].AcceptedAt)
	}
	// The field names are what other programs read.
	body := request(h, "GET", "/ledger/entries.json", "", "").Body.String()
	for _, field := range []string{`"n":1`, `"key":"key-1"`, `"subject":""`, `"accepted_at":"`} {
		if !strings.Contains(body, field) {
			t.Errorf("entries.json has no %s: %s", field, body)
		}
	}
}

func TestEmptyLedgerAnswersZeroesAndAnEmptyList(t *testing.T) {
	h := open(t, newLedgerPath(t))
	if got := counts(t, h, "/ledger.json"); got != (provider.Counts{}) {
		t.Errorf("counts: got %+v, want zeroes", got)
	}
	for _, target := range []string{"/ledger/entries.json", "/ledger/entries.json?tag=12"} {
		if got := strings.TrimSpace(request(h, "GET", target, "", "").Body.String()); got != "[]" {
			t.Errorf("GET %s: got %s, want []", target, got)
		}
	}
}

func TestARepeatedKeyIsAnsweredAsTheFirstWasAndIsNoSecondMessage(t *testing.T) {
	path := newLedgerPath(t)
	h := open(t, path)

	first := accept(t, h, "same-key", sms)
	accept(t, h, "other-key", email)
	for range 2 {
		if again := accept(t, h, "same-key", sms); again != first {
			t.Errorf("the repeated key got id %q, the first got %q", again, first)
		}
	}

	// One repeated key, however often it came; and the same after a restart.
	want := provider.Counts{Accepted: 2, SMS: 1, Email: 1, Keys: 2, RepeatedKeys: 1}
	for name, h := range map[string]http.Handler{"before": h, "after": open(t, path)} {
		if got := counts(t, h, "/ledger.json"); got != want {
			t.Errorf("counts %s a restart: got %+v, want %+v", name, got, want)
		}
		if got := entries(t, h, "/ledger/entries.json"); len(got) != 2 {
			t.Errorf("entries %s a restart: got %d, want 2", name, len(got))
		}
	}
	after := open(t, path)
	if id := accept(t, after, "same-key", sms); id != first {
		t.Errorf("after a restart the repeated key got id %q, want %q", id, first)
	}
	if id := accept(t, after, "third-key", sms); id != "3" {
		t.Errorf("the next new message got id %q, want 3", id)
	}
}

func TestTheSameKeyManyTimesAtOnceIsOneMessage(t *testing.T) {
	h := open(t, newLedgerPath(t))
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			w := request(h, "POST", "/messages", "same-key", sms)
			if w.Code != http.StatusAccepted || !strings.Contains(w.Body.String(), `"id":"1"`) {
				t.Errorf("got %d %s, want 202 with id 1", w.Code, w.Body)
			}
		})
	}
	wg.Wait()
	want := provider.Counts{Accepted: 1, SMS: 1, Keys: 1, RepeatedKeys: 1}
	if got := counts(t, h, "/ledger.json"); got != want {
		t.Errorf("counts: got %+v, want %+v", got, want)
	}
}

// The ledger of an installation from before a repeated key was recognized:
// it really accepted the message twice, and keeps saying so.
func TestAnOlderLedgerStillOpens(t *testing.T) {
	path := newLedgerPath(t)
	line := `{"n":%d,"key":"a","channel":"sms","to":"+905550000001","subject":"","body":"b","tag":"12","accepted_at":"2026-12-01T10:00:00Z"}` + "\n"
	if err := os.WriteFile(path, fmt.Appendf(nil, line+line, 1, 2), 0o644); err != nil {
		t.Fatal(err)
	}
	h := open(t, path)
	want := provider.Counts{Accepted: 2, SMS: 2, Keys: 1, RepeatedKeys: 1}
	if got := counts(t, h, "/ledger.json"); got != want {
		t.Errorf("counts: got %+v, want %+v", got, want)
	}
	if id := accept(t, h, "a", sms); id != "1" {
		t.Errorf("the old key got id %q, want 1", id)
	}
}

// ask asks one of the two questions about a key.
func ask(t *testing.T, h http.Handler, method, target string) provider.State {
	t.Helper()
	w := request(h, method, target, "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("%s %s: got %d %s, want 200", method, target, w.Code, w.Body)
	}
	var s provider.State
	decode(t, w, &s)
	return s
}

func TestTheTwoQuestionsAboutAKey(t *testing.T) {
	path := newLedgerPath(t)
	h := open(t, path)
	accept(t, h, "before", sms)
	taken := accept(t, h, "taken", sms)

	accepted, gone, never := provider.State{State: "accepted", ID: taken}, provider.State{State: "cancelled"}, provider.State{State: "not_received"}
	for _, step := range []struct {
		method, target string
		want           provider.State
	}{
		{"GET", "/messages/taken", accepted},
		{"POST", "/messages/taken/cancel", accepted}, // too late: "I got it"
		{"GET", "/messages/taken", accepted},
		{"GET", "/messages/lost", never},
		{"GET", "/messages/lost", never}, // asking changes nothing
		{"POST", "/messages/lost/cancel", gone},
		{"POST", "/messages/lost/cancel", gone},
		{"GET", "/messages/lost", gone},
	} {
		if got := ask(t, h, step.method, step.target); got != step.want {
			t.Errorf("%s %s: got %+v, want %+v", step.method, step.target, got, step.want)
		}
	}

	// The message arrives after its key was cancelled, also after a restart.
	for name, h := range map[string]http.Handler{"before": h, "after": open(t, path)} {
		if w := request(h, "POST", "/messages", "lost", sms); w.Code != http.StatusConflict {
			t.Errorf("a cancelled key %s a restart: got %d %s, want 409", name, w.Code, w.Body)
		}
		if got := ask(t, h, "GET", "/messages/lost"); got != gone {
			t.Errorf("the cancelled key %s a restart: got %+v", name, got)
		}
		// The key that was accepted is still answered as the first time.
		if id := accept(t, h, "taken", sms); id != taken {
			t.Errorf("the accepted key %s a restart: got id %q, want %q", name, id, taken)
		}
		if got := counts(t, h, "/ledger.json"); got.Accepted != 2 {
			t.Errorf("accepted %s a restart: got %d, want 2", name, got.Accepted)
		}
	}
}

// Whoever is first wins, and both sides hear the same.
func TestAMessageAndItsCancellationAtTheSameTimeAgree(t *testing.T) {
	h := open(t, newLedgerPath(t))
	for i := range 100 {
		key := fmt.Sprint("key-", i)
		var code int
		var state provider.State
		var wg sync.WaitGroup
		wg.Go(func() { code = request(h, "POST", "/messages", key, sms).Code })
		wg.Go(func() {
			json.Unmarshal(request(h, "POST", "/messages/"+key+"/cancel", "", "").Body.Bytes(), &state)
		})
		wg.Wait()
		if (code == http.StatusAccepted) != (state.State == "accepted") || (code == http.StatusConflict) != (state.State == "cancelled") {
			t.Errorf("%s: the message got %d and the cancellation %q", key, code, state.State)
		}
	}
}

func TestRejectedMessageWritesNothing(t *testing.T) {
	cases := []struct {
		name, key, body string
	}{
		{"no key header", "", sms},
		{"body is not JSON", "k", `hello`},
		{"empty body", "k", ``},
		{"unknown field", "k", `{"channel":"sms","to":"+905550000009","body":"b","priority":1}`},
		{"something after the object", "k", sms + sms},
		{"unknown channel", "k", `{"channel":"push","to":"+905550000009","body":"b"}`},
		{"no channel", "k", `{"to":"+905550000009","body":"b"}`},
		{"empty to", "k", `{"channel":"sms","to":"","body":"b"}`},
		{"empty body text", "k", `{"channel":"sms","to":"+905550000009","body":""}`},
		{"e-mail without subject", "k", `{"channel":"email","to":"a@example.test","body":"b"}`},
		{"SMS with subject", "k", `{"channel":"sms","to":"+905550000009","subject":"s","body":"b"}`},
		{"body over 64 KB", "k", `{"channel":"sms","to":"+905550000009","body":"` + strings.Repeat("a", 64<<10) + `"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := newLedgerPath(t)
			h := open(t, path)

			w := request(h, "POST", "/messages", c.key, c.body)
			if w.Code != http.StatusBadRequest {
				t.Errorf("got %d %s, want 400", w.Code, w.Body)
			}
			var answer struct{ Error string }
			decode(t, w, &answer)
			if answer.Error == "" {
				t.Errorf("the answer does not say what is wrong: %s", w.Body)
			}
			if got := lines(t, path); len(got) != 0 {
				t.Errorf("ledger file: got %d lines, want none", len(got))
			}
			if got := counts(t, h, "/ledger.json"); got != (provider.Counts{}) {
				t.Errorf("counts: got %+v, want zeroes", got)
			}
		})
	}
}

func TestAnInvalidAddressIsRefused(t *testing.T) {
	for _, c := range []struct {
		channel, to string
		valid       bool
	}{
		{"sms", "+905550000001", true}, // the two forms of the seed
		{"email", "musteri1@example.com", true},
		{"sms", "05550000001", false},
		{"sms", "+90 555 000 00 01", false},
		{"sms", "+90555", false},
		{"sms", "+9055500000011234567", false},
		{"sms", "a@example.test", false},
		{"email", "+905550000001", false},
		{"email", "example.test", false},
		{"email", "a@", false},
		{"email", "Ece <a@example.test>", false},
		{"email", "a@example.test, b@example.test", false},
	} {
		h := open(t, newLedgerPath(t))
		w := request(h, "POST", "/messages", "k", message(c.channel, c.to, "12"))
		accepted := counts(t, h, "/ledger.json").Accepted
		if c.valid && (w.Code != http.StatusAccepted || accepted != 1) {
			t.Errorf("%s to %q: got %d %s, want 202", c.channel, c.to, w.Code, w.Body)
		}
		if !c.valid && (w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid address") || accepted != 0) {
			t.Errorf("%s to %q: got %d %s, want 400 invalid address and nothing accepted", c.channel, c.to, w.Code, w.Body)
		}
	}
}

func TestTagRestrictsCountsAndEntries(t *testing.T) {
	h := open(t, newLedgerPath(t))
	accept(t, h, "a", sms)
	accept(t, h, "a", sms)
	accept(t, h, "b", email)
	accept(t, h, "c", `{"channel":"sms","to":"+905550000009","body":"b","tag":"13"}`)
	accept(t, h, "d", `{"channel":"sms","to":"+905550000009","body":"b"}`)

	for target, want := range map[string]provider.Counts{
		"/ledger.json":        {Accepted: 4, SMS: 3, Email: 1, Keys: 4, RepeatedKeys: 1},
		"/ledger.json?tag=12": {Accepted: 2, SMS: 1, Email: 1, Keys: 2, RepeatedKeys: 1},
		"/ledger.json?tag=13": {Accepted: 1, SMS: 1, Keys: 1},
		"/ledger.json?tag=":   {Accepted: 1, SMS: 1, Keys: 1},
		"/ledger.json?tag=99": {},
	} {
		if got := counts(t, h, target); got != want {
			t.Errorf("GET %s: got %+v, want %+v", target, got, want)
		}
	}

	var got []int
	for _, e := range entries(t, h, "/ledger/entries.json?tag=13") {
		got = append(got, e.N)
	}
	if fmt.Sprint(got) != "[3]" {
		t.Errorf("entries of tag 13: got %v, want [3]", got)
	}
	if got := len(entries(t, h, "/ledger/entries.json")); got != 4 {
		t.Errorf("all entries: got %d, want 4", got)
	}
}

func TestCountsSurviveARestart(t *testing.T) {
	path := newLedgerPath(t)
	before := open(t, path)
	accept(t, before, "a", sms)
	accept(t, before, "a", sms)
	accept(t, before, "b", email)

	after := open(t, path)
	if got, want := counts(t, after, "/ledger.json"), counts(t, before, "/ledger.json"); got != want {
		t.Errorf("counts after the restart: got %+v, want %+v", got, want)
	}
	if got, want := fmt.Sprint(entries(t, after, "/ledger/entries.json")), fmt.Sprint(entries(t, before, "/ledger/entries.json")); got != want {
		t.Errorf("entries after the restart:\n got %s\nwant %s", got, want)
	}
	if id := accept(t, after, "c", sms); id != "3" {
		t.Errorf("first id after the restart: got %q, want 3", id)
	}
}

func TestHalfWrittenLastLineIsDropped(t *testing.T) {
	path := newLedgerPath(t)
	before := open(t, path)
	accept(t, before, "a", sms)
	accept(t, before, "b", email)

	// The process was killed in the middle of the third line.
	whole := lines(t, path)
	cut := whole[0] + "\n" + whole[1] + "\n" + whole[1][:len(whole[1])/2]
	if err := os.WriteFile(path, []byte(cut), 0o644); err != nil {
		t.Fatal(err)
	}

	after := open(t, path)
	want := provider.Counts{Accepted: 2, SMS: 1, Email: 1, Keys: 2}
	if got := counts(t, after, "/ledger.json"); got != want {
		t.Errorf("counts: got %+v, want %+v", got, want)
	}

	// The next line must not be glued to the half one: it has to be there
	// after one more restart.
	if id := accept(t, after, "c", sms); id != "3" {
		t.Errorf("id after the cut line: got %q, want 3", id)
	}
	if got := lines(t, path); len(got) != 3 {
		t.Errorf("ledger file: got %d lines, want 3: %q", len(got), got)
	}
	again := open(t, path)
	want = provider.Counts{Accepted: 3, SMS: 2, Email: 1, Keys: 3}
	if got := counts(t, again, "/ledger.json"); got != want {
		t.Errorf("counts after one more restart: got %+v, want %+v", got, want)
	}
}

func TestUnreadableWholeLineStopsTheStart(t *testing.T) {
	path := newLedgerPath(t)
	accept(t, open(t, path), "a", sms)
	whole := lines(t, path)
	if err := os.WriteFile(path, []byte("not json\n"+whole[0]+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if l, err := provider.Open(path); err == nil {
		l.Close()
		t.Error("a ledger with a broken whole line was opened without an error")
	}
}

// A ledger line is longer than the body it records: it also holds the key,
// and JSON writes < as six bytes. Reading must have no line limit.
func TestLargestMessageSurvivesARestart(t *testing.T) {
	path := newLedgerPath(t)
	body := strings.Repeat("<", 60<<10)
	accept(t, open(t, path), "big", `{"channel":"sms","to":"+905550000009","body":"`+body+`"}`)

	es := entries(t, open(t, path), "/ledger/entries.json")
	if len(es) != 1 || es[0].Body != body {
		t.Errorf("the message did not come back whole after the restart: %d entries", len(es))
	}
}

func TestConcurrentMessagesAreAllRecorded(t *testing.T) {
	path := newLedgerPath(t)
	h := open(t, path)

	const n = 50
	ids := make([]string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			w := request(h, "POST", "/messages", fmt.Sprintf("key-%d", i), sms)
			var answer struct{ ID string }
			if w.Code == http.StatusAccepted && json.Unmarshal(w.Body.Bytes(), &answer) == nil {
				ids[i] = answer.ID
			}
			// Reading while others write: the entries are handed out without a copy.
			for _, target := range []string{"/ledger.json", "/ledger/entries.json?tag=12", "/ledger"} {
				if w := request(h, "GET", target, "", ""); w.Code != http.StatusOK {
					t.Errorf("GET %s: got %d, want 200", target, w.Code)
				}
			}
		})
	}
	wg.Wait()

	distinct := map[string]bool{}
	for _, id := range ids {
		if id != "" {
			distinct[id] = true
		}
	}
	if len(distinct) != n {
		t.Errorf("got %d distinct ids, want %d", len(distinct), n)
	}
	got := lines(t, path)
	if len(got) != n {
		t.Fatalf("ledger file: got %d lines, want %d", len(got), n)
	}
	for i, line := range got {
		var e provider.Entry
		if err := json.Unmarshal([]byte(line), &e); err != nil || e.N != i+1 {
			t.Errorf("line %d: n=%d, err=%v", i+1, e.N, err)
		}
	}
	want := provider.Counts{Accepted: n, SMS: n, Keys: n}
	if got := counts(t, h, "/ledger.json"); got != want {
		t.Errorf("counts: got %+v, want %+v", got, want)
	}
}

func TestFailedWriteAnswers500AndIsNotCounted(t *testing.T) {
	path := newLedgerPath(t)
	l, err := provider.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	h := provider.Handler(l, provider.NewFaults(nil))
	accept(t, h, "a", sms)
	// A closed file is the write failure a test can cause.
	l.Close()

	w := request(h, "POST", "/messages", "b", sms)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("got %d %s, want 500", w.Code, w.Body)
	}
	var answer struct{ Error string }
	decode(t, w, &answer)
	if answer.Error == "" {
		t.Errorf("the answer does not say what is wrong: %s", w.Body)
	}
	// A cancellation that is not in the file is not promised.
	if w := request(h, "POST", "/messages/b/cancel", "", ""); w.Code != http.StatusInternalServerError {
		t.Errorf("cancel: got %d %s, want 500", w.Code, w.Body)
	}
	want := provider.Counts{Accepted: 1, SMS: 1, Keys: 1}
	if got := counts(t, h, "/ledger.json"); got != want {
		t.Errorf("counts: got %+v, want %+v", got, want)
	}
	if got := lines(t, path); len(got) != 1 {
		t.Errorf("ledger file: got %d lines, want 1", len(got))
	}
}

func TestLedgerPageShowsTotalsAndEscapesTags(t *testing.T) {
	// With a made-up clock all of it happens within one second.
	synctest.Test(t, ledgerPage)
}

func ledgerPage(t *testing.T) {
	h := open(t, newLedgerPath(t))
	accept(t, h, "a", sms)
	accept(t, h, "a", sms)
	accept(t, h, "b", email)
	accept(t, h, "c", `{"channel":"sms","to":"+905550000009","body":"b","tag":"<b>9</b>"}`)
	accept(t, h, "d", `{"channel":"sms","to":"+905550000009","body":"b","tag":"10"}`)

	w := request(h, "GET", "/ledger", "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("got %d, want 200", w.Code)
	}
	if got := w.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("Content-Type: got %q", got)
	}
	html := w.Body.String()
	for _, want := range []string{
		`<html lang="tr">`,
		`<h1>Gönderim servisinin kayıt defteri</h1>`,
		`<th scope="row">Kabul edilen mesaj</th><td>4</td>`,
		`<th scope="row">SMS</th><td>3</td>`,
		`<th scope="row">E-posta</th><td>1</td>`,
		`<th scope="row">Farklı anahtar</th><td>4</td>`,
		`<th scope="row">Birden çok kez gelen anahtar</th><td>1</td>`,
		`<th scope="col">Kampanya</th><th scope="col">Kabul edilen</th><th scope="col">SMS</th><th scope="col">E-posta</th><th scope="col">Birden çok kez gelen anahtar</th><th scope="col">Aynı adrese ikinci mesaj</th><th scope="col">En yoğun saniye</th>`,
		`<th scope="row">Aynı anahtarla yeniden gelen istek</th><td>1</td>`,
		`<th scope="row">Aynı kampanyada aynı adrese ikinci mesaj</th><td>0</td>`,
		`<th scope="row">En yoğun saniyede kabul edilen</th><td>4</td>`,
		`<th scope="row">En yoğun saniyede SMS</th><td>3</td>`,
		`<th scope="row">En yoğun saniyede e-posta</th><td>1</td>`,
		`<tr><td>12</td><td>2</td><td>1</td><td>1</td><td>1</td><td>0</td><td>2</td></tr>`,
		`<tr><td>a</td><td>12</td><td>2</td></tr>`,
		`<tr><td>&lt;b&gt;9&lt;/b&gt;</td><td>1</td><td>1</td><td>0</td><td>0</td><td>0</td><td>1</td></tr>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("the page has no %s", want)
		}
	}
	if strings.Contains(html, "<b>") {
		t.Error("the page prints a tag without escaping it")
	}
	if strings.Contains(html, "<script") {
		t.Error("the page has a script")
	}

	// Newest tag first, by when it was first seen and not by its text.
	newest, middle, oldest := strings.Index(html, "<td>10</td>"), strings.Index(html, "<td>&lt;b&gt;"), strings.Index(html, "<td>12</td>")
	if newest < 0 || !(newest < middle && middle < oldest) {
		t.Errorf("tag rows are not newest first: 10 at %d, <b>9</b> at %d, 12 at %d", newest, middle, oldest)
	}
}

// message is the body of a message to one address in one campaign.
func message(channel, to, tag string) string {
	subject := ""
	if channel == "email" {
		subject = "Selam"
	}
	b, _ := json.Marshal(provider.Message{Channel: channel, To: to, Subject: subject, Body: "Merhaba", Tag: tag})
	return string(b)
}

// figures is the full answer of /ledger.json.
type figures struct {
	provider.Figures
	Campaigns []provider.TagFigures
	Repeated  []provider.RepeatedKey
}

func look(t *testing.T, h http.Handler) figures {
	t.Helper()
	var f figures
	decode(t, request(h, "GET", "/ledger.json", "", ""), &f)
	return f
}

func TestASecondMessageToOneAddressInOneCampaignIsSeen(t *testing.T) {
	const phone, other = "+905550000001", "+905550000002"
	type sent struct{ key, channel, to, tag string }
	for name, c := range map[string]struct {
		sent []sent
		want int
	}{
		"another address":             {[]sent{{"a", "sms", phone, "12"}, {"b", "sms", other, "12"}}, 0},
		"another campaign":            {[]sent{{"a", "sms", phone, "12"}, {"b", "sms", phone, "13"}}, 0},
		"the same key again":          {[]sent{{"a", "sms", phone, "12"}, {"a", "sms", phone, "12"}}, 0},
		"another key":                 {[]sent{{"a", "sms", phone, "12"}, {"b", "sms", phone, "12"}}, 1},
		"two more keys":               {[]sent{{"a", "sms", phone, "12"}, {"b", "sms", phone, "12"}, {"c", "sms", phone, "12"}}, 2},
		"an e-mail in capitals":       {[]sent{{"a", "email", "a@example.test", "12"}, {"b", "email", "A@Example.test", "12"}}, 1},
		"an SMS and an e-mail to one": {[]sent{{"a", "sms", phone, "12"}, {"b", "email", "a@example.test", "12"}}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			h := open(t, newLedgerPath(t))
			for _, m := range c.sent {
				accept(t, h, m.key, message(m.channel, m.to, m.tag))
			}
			if got := look(t, h).SecondMessages; got != c.want {
				t.Errorf("second messages: got %d, want %d", got, c.want)
			}
		})
	}
}

func TestTheBusiestSecondIsAnySecondAndNotOneOfTheClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // the clock is a made-up one, which starts at a full second
		h := open(t, newLedgerPath(t))
		key := 0
		burst := func(n int, channel string) time.Time {
			for range n {
				key++
				to := map[string]string{"sms": "+905550000001", "email": "a@example.test"}[channel]
				accept(t, h, fmt.Sprint(key), message(channel, to, "12"))
			}
			return time.Now()
		}
		burst(4, "email")
		time.Sleep(1900 * time.Millisecond)
		from := burst(3, "sms") // at 1.9
		time.Sleep(200 * time.Millisecond)
		burst(3, "sms") // at 2.1: within a second of the first three
		time.Sleep(800 * time.Millisecond)
		burst(2, "sms") // at 2.9: exactly a second after them, so not with them

		got := look(t, h).BusiestSecond
		if got.All.Accepted != 6 || !got.All.From.Equal(from) || got.SMS != got.All || got.Email.Accepted != 4 {
			t.Errorf("busiest second: got %+v, want 6 SMS from %v and 4 e-mails", got, from)
		}
	})
}

func TestLedgerJSONGivesTheFiguresOfEveryCampaign(t *testing.T) {
	path := newLedgerPath(t)
	h := open(t, path)
	empty := strings.TrimSpace(request(h, "GET", "/ledger.json", "", "").Body.String())
	none := `{"accepted":0}`
	if want := `{"accepted":0,"sms":0,"email":0,"keys":0,"repeated_keys":0,"repeats":0,"second_messages":0,` +
		`"busiest_second":{"all":` + none + `,"sms":` + none + `,"email":` + none + `},"campaigns":[],"repeated":[]}`; empty != want {
		t.Errorf("an empty ledger:\n got %s\nwant %s", empty, want)
	}

	accept(t, h, "a", message("sms", "+905550000001", "12"))
	accept(t, h, "a", message("sms", "+905550000001", "12"))
	accept(t, h, "a", message("sms", "+905550000001", "12"))
	accept(t, h, "b", message("sms", "+905550000001", "12"))
	accept(t, h, "c", message("email", "a@example.test", "13"))

	for name, h := range map[string]http.Handler{"before": h, "after": open(t, path)} {
		got := look(t, h)
		if got.Counts != (provider.Counts{Accepted: 3, SMS: 2, Email: 1, Keys: 3, RepeatedKeys: 1}) || got.Repeats != 2 || got.SecondMessages != 1 {
			t.Errorf("all, %s a restart: got %+v", name, got.Figures)
		}
		if want := []provider.RepeatedKey{{Key: "a", Tag: "12", Came: 3}}; !slices.Equal(got.Repeated, want) {
			t.Errorf("repeated, %s a restart: got %+v, want %+v", name, got.Repeated, want)
		}
		if len(got.Campaigns) != 2 || got.Campaigns[0].Tag != "13" || got.Campaigns[1].Tag != "12" {
			t.Fatalf("campaigns, %s a restart: got %+v, want 13 and 12", name, got.Campaigns)
		}
		if c := got.Campaigns[0]; c.Counts != (provider.Counts{Accepted: 1, Email: 1, Keys: 1}) || c.Repeats != 0 || c.SecondMessages != 0 || c.BusiestSecond.Email.Accepted != 1 {
			t.Errorf("campaign 13, %s a restart: got %+v", name, c)
		}
		if c := got.Campaigns[1]; c.Counts != (provider.Counts{Accepted: 2, SMS: 2, Keys: 2, RepeatedKeys: 1}) || c.Repeats != 2 || c.SecondMessages != 1 || c.BusiestSecond.SMS.Accepted < 1 {
			t.Errorf("campaign 12, %s a restart: got %+v", name, c)
		}
	}

	// The browser tests compare this answer as a whole.
	if got := strings.TrimSpace(request(h, "GET", "/ledger.json?tag=12", "", "").Body.String()); got != `{"accepted":2,"sms":2,"email":0,"keys":2,"repeated_keys":1}` {
		t.Errorf("one tag: got %s", got)
	}
}

func TestAnythingElseIsNotFound(t *testing.T) {
	h := open(t, newLedgerPath(t))
	for _, c := range []struct{ method, target string }{
		{"GET", "/"},
		{"GET", "/nothing"},
		{"GET", "/messages"},
		{"POST", "/ledger"},
		{"DELETE", "/ledger.json"},
		{"GET", "/ledger/"},
	} {
		w := request(h, c.method, c.target, "k", sms)
		if w.Code != http.StatusNotFound || strings.TrimSpace(w.Body.String()) != `{"error":"not found"}` {
			t.Errorf("%s %s: got %d %s, want 404 not found", c.method, c.target, w.Code, w.Body)
		}
	}
}
