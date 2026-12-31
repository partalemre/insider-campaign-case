package web_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"campaign/internal/web"
)

// Another site can point its own name at 127.0.0.1. The browser then asks
// this server under that name, with a Host and an Origin that agree.
func TestARequestUnderAnotherNameIsRefused(t *testing.T) {
	routes, _ := api(t, true)
	handler := web.Guard(routes, "", "")
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		request := httptest.NewRequest(method, "/api/campaigns", strings.NewReader(`{"brief":"x"}`))
		request.Host = "evil.example"
		request.Header.Set("Origin", "http://evil.example")
		request.Header.Set("Content-Type", "application/json")
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, request)
		if answer.Code != http.StatusForbidden {
			t.Errorf("%s under the name evil.example: %d %s, want 403", method, answer.Code, answer.Body)
		}
	}
}

// ask sends a request through the guard to routes that answer 200 to anything.
func ask(extraNames, build, method, path, host string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, nil)
	request.Host = host
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	answer := httptest.NewRecorder()
	web.Guard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), extraNames, build).ServeHTTP(answer, request)
	return answer
}

func TestTheAppAnswersOnlyToItsOwnNames(t *testing.T) {
	for host, want := range map[string]int{
		"localhost": 200, "localhost:8080": 200, "localhost:49152": 200, "127.0.0.1": 200, "127.0.0.1:8090": 200,

		"": 403, ":8080": 403, "evil.example": 403, "evil.example:8080": 403,
		"localhost.evil.example": 403, "evil-localhost": 403, "localhost.": 403, "LOCALHOST": 403,
		"evil.example@localhost": 403, "localhost:8080@evil.example": 403, "localhost/evil.example": 403, "localhost evil": 403,
		"127.0.0.1.evil.example": 403, "127.0.0.2": 403, "0.0.0.0:8080": 403, "[::1]:8080": 403,
		"server:8080": 403,
	} {
		if got := ask("", "", "GET", "/", host, nil); got.Code != want {
			t.Errorf("Host %q: %d, want %d", host, got.Code, want)
		}
	}
	// The test setup allows one name more, and only that one.
	for host, want := range map[string]int{"server:8080": 200, "localhost:8080": 200, "server.evil.example": 403, "": 403} {
		if got := ask(" server ", "", "GET", "/", host, nil); got.Code != want {
			t.Errorf("Host %q with server allowed: %d, want %d", host, got.Code, want)
		}
	}
	// It holds for every address of the server.
	for _, path := range []string{"/healthz", "/readyz", "/api/app", "/api/campaigns/1/events", "/ledger", "/assets/app.js"} {
		if got := ask("", "", "GET", path, "evil.example", nil); got.Code != http.StatusForbidden {
			t.Errorf("GET %s for evil.example: %d, want 403", path, got.Code)
		}
	}
}

func TestAChangingRequestComesFromTheAppsOwnPage(t *testing.T) {
	for origin, want := range map[string]int{
		"http://localhost:8080": 200,
		// Not from a browser: a browser always names the page that posts.
		"": 200,

		"http://evil.example": 403, "http://localhost:3000": 403, "http://127.0.0.1:8080": 403,
		"http://localhost:8080.evil.example": 403, "null": 403,
	} {
		headers := map[string]string{}
		if origin != "" {
			headers["Origin"] = origin
		}
		for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
			if got := ask("", "", method, "/api/campaigns", "localhost:8080", headers); got.Code != want {
				t.Errorf("%s from Origin %q: %d, want %d", method, origin, got.Code, want)
			}
		}
		// The form of the ledger's page is no exception.
		if got := ask("", "", "POST", "/ledger/faults", "localhost:8080", headers); got.Code != want {
			t.Errorf("POST /ledger/faults from Origin %q: %d, want %d", origin, got.Code, want)
		}
		// A request that only reads changes nothing, and its answer is not shown to another site.
		if got := ask("", "", "GET", "/api/campaigns", "localhost:8080", headers); got.Code != 200 {
			t.Errorf("GET from Origin %q: %d, want 200", origin, got.Code)
		}
	}
	if got := ask("", "", "POST", "/api/campaigns", "localhost:8080", map[string]string{"Sec-Fetch-Site": "cross-site"}); got.Code != 403 {
		t.Errorf("a POST the browser calls cross-site: %d, want 403", got.Code)
	}
}

func TestEveryAnswerCarriesTheSecurityHeaders(t *testing.T) {
	for name, answer := range map[string]*httptest.ResponseRecorder{
		"the page":  ask("", "", "GET", "/", "localhost", nil),
		"the API":   ask("", "", "GET", "/api/app", "localhost", nil),
		"readyz":    ask("", "", "GET", "/readyz", "localhost", nil),
		"a ledger":  ask("", "", "GET", "/ledger", "localhost", nil),
		"a refusal": ask("", "", "GET", "/", "evil.example", nil),
	} {
		if got := answer.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options %q", name, got)
		}
		policy := answer.Header().Get("Content-Security-Policy")
		// Only the ledger has a form, the panel of faults, and it may be sent
		// to this server alone. No other page may send a form anywhere.
		forms := "form-action 'none'"
		if name == "a ledger" {
			forms = "form-action 'self'"
		}
		for _, part := range []string{"default-src 'none'", "base-uri 'none'", forms, "frame-ancestors 'none'"} {
			if !strings.Contains(policy, part) {
				t.Errorf("%s: the policy %q does not say %s", name, policy, part)
			}
		}
		if strings.Count(policy, "form-action") != 1 {
			t.Errorf("%s: the policy %q speaks of forms more than once", name, policy)
		}
		// Only the ledger, which has no script, may have its style inside the page.
		if strings.Contains(policy, "unsafe") != (name == "a ledger") || strings.Contains(policy, "script-src") == (name == "a ledger") {
			t.Errorf("%s: the policy is %q", name, policy)
		}
	}
}

func TestThePageIsAskedForAgainAndSaysItsBuild(t *testing.T) {
	pageDir := t.TempDir()
	if got := web.BuildOf(pageDir); got != "" {
		t.Errorf("the build of no page is %q", got)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(pageDir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("app.js", "1")
	write("index.html", `<head><meta name="build" content="0123abcd"></head>`)
	build := web.BuildOf(pageDir)
	if build != "0123abcd" {
		t.Fatalf("the build of the page is %q", build)
	}
	handler := web.Guard(web.Handler(web.App{PageDir: pageDir, Prepared: func() bool { return true }}), "", build)
	get := func(path string, headers map[string]string) *httptest.ResponseRecorder {
		request := httptest.NewRequest("GET", path, nil)
		request.Host = "localhost"
		for name, value := range headers {
			request.Header.Set(name, value)
		}
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, request)
		return answer
	}

	page := get("/", nil)
	if page.Code != 200 || page.Header().Get("Cache-Control") != "no-cache" || page.Header().Get("X-Page-Build") != build {
		t.Errorf("the page: %d %v", page.Code, page.Header())
	}
	if got := get("/healthz", nil).Header().Get("X-Page-Build"); got != build {
		t.Errorf("another answer says the build %q", got)
	}
	if got := get("/app.js", nil).Header().Get("Cache-Control"); got != "" {
		t.Errorf("a file of the page has Cache-Control %q, which is only for the page", got)
	}

	// A browser that has this build is told so. One that has a build from
	// after it gets the page: going back to an older version is a change too.
	if got := get("/", map[string]string{"If-None-Match": page.Header().Get("ETag")}); got.Code != http.StatusNotModified {
		t.Errorf("the same build again: %d, want 304", got.Code)
	}
	newer := map[string]string{"If-None-Match": `"later"`, "If-Modified-Since": "Fri, 01 Jan 2100 00:00:00 GMT"}
	if got := get("/", newer); got.Code != 200 {
		t.Errorf("another, newer build in the browser: %d, want 200", got.Code)
	}
}
