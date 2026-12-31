package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"campaign/internal/provider"
	"campaign/internal/web"
)

// The panel of faults is on the provider's own page, which the browser sees
// through this server. A press of one of its buttons goes the same way: the
// app's own page may press it, another site may not, and the page the
// browser comes back to may send that one form and no other.
func TestAButtonOfTheFaultPanelIsPressedThroughTheServerAndOnlyFromItsOwnPage(t *testing.T) {
	ledger, err := provider.Open(filepath.Join(t.TempDir(), "ledger.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ledger.Close() })
	theirs := httptest.NewServer(provider.Handler(ledger, provider.NewFaults(nil)))
	t.Cleanup(theirs.Close)
	address, _ := url.Parse(theirs.URL)
	app := web.Guard(web.Handler(web.App{PageDir: t.TempDir(), Provider: address, Prepared: func() bool { return true }, Now: time.Now}), "", "")

	press := func(origin string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/ledger/faults", strings.NewReader("fault=429"))
		request.Host = "localhost:8080"
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Origin", origin)
		answer := httptest.NewRecorder()
		app.ServeHTTP(answer, request)
		return answer
	}
	page := func() (string, string) {
		request := httptest.NewRequest(http.MethodGet, "/ledger", nil)
		request.Host = "localhost:8080"
		answer := httptest.NewRecorder()
		app.ServeHTTP(answer, request)
		return answer.Body.String(), answer.Header().Get("Content-Security-Policy")
	}

	if answer := press("http://evil.example"); answer.Code != http.StatusForbidden {
		t.Errorf("a press from another site: %d, want 403", answer.Code)
	}
	if body, _ := page(); !strings.Contains(body, "Şu anda hiçbiri açık değil") {
		t.Error("the press of another site switched a fault on")
	}

	answer := press("http://localhost:8080")
	if answer.Code != http.StatusSeeOther || answer.Header().Get("Location") != "/ledger" {
		t.Fatalf("a press from the app's own page: %d to %q, want 303 to /ledger", answer.Code, answer.Header().Get("Location"))
	}
	body, policy := page()
	if !strings.Contains(body, "Şu anda açık: 429 ver") {
		t.Error("the page does not say that the fault is on")
	}
	if !strings.Contains(policy, "form-action 'self'") {
		t.Errorf("the page with the form has the policy %q", policy)
	}
}
