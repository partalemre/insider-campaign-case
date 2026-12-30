package web_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/web"
)

// These tests talk to the real database. Without one they fail; they are
// never skipped, so a green run always means the database was really used.
func realDatabaseURL(t *testing.T) string {
	t.Helper()
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Fatal("DATABASE_URL is not set: these tests need the real database")
	}
	return dbURL
}

// handlerFor builds the app's routes on the given database, with a page
// folder that holds one small index.html.
func handlerFor(t *testing.T, dbURL string) http.Handler {
	t.Helper()
	pageDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pageDir, "index.html"), []byte(pageMarker), 0o644); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(context.Background(), dbURL)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(pool.Close)
	return web.Handler(web.App{DB: pool, PageDir: pageDir, Prepared: func() bool { return true }, Now: time.Now})
}

const pageMarker = "<title>the built page</title>"

// get calls the handler and reports the status code and how long it took.
func get(handler http.Handler, path string) (int, time.Duration) {
	recorder := httptest.NewRecorder()
	start := time.Now()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	return recorder.Code, time.Since(start)
}

// stoppedDatabaseURL points at a port where nothing listens, like a database
// whose container is stopped.
func stoppedDatabaseURL(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	return "postgres://postgres@" + address + "/campaign?sslmode=disable"
}

// inTime is the limit for a /readyz answer: the 2 seconds of the requirement
// (TRK-4) plus a little slack. The number is written here and not taken from
// the code, so a longer timeout in the code cannot loosen the tests.
const inTime = 2500 * time.Millisecond

func TestHealthzAnswersWithoutTheDatabase(t *testing.T) {
	handler := handlerFor(t, stoppedDatabaseURL(t))
	if code, _ := get(handler, "/healthz"); code != http.StatusOK {
		t.Fatalf("/healthz = %d, want 200: it must not depend on the database", code)
	}
}

func TestServesTheBuiltPage(t *testing.T) {
	handler := handlerFor(t, stoppedDatabaseURL(t))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), pageMarker) {
		t.Fatalf("GET / = %d %q, want the index.html of the page folder", recorder.Code, recorder.Body.String())
	}
}

func TestAFolderOfThePageIsNotListed(t *testing.T) {
	pageDir := t.TempDir()
	os.Mkdir(filepath.Join(pageDir, "assets"), 0o755)
	for _, name := range []string{"index.html", "assets/app.js"} {
		if err := os.WriteFile(filepath.Join(pageDir, name), []byte(pageMarker), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	handler := web.Handler(web.App{PageDir: pageDir, Prepared: func() bool { return true }, Now: time.Now})
	for path, want := range map[string]int{
		"/":              http.StatusOK,
		"/assets/app.js": http.StatusOK,
		"/assets/":       http.StatusNotFound,
		"/assets":        http.StatusMovedPermanently, // to /assets/, which is not there
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != want || strings.Contains(recorder.Body.String(), "app.js") {
			t.Errorf("GET %s = %d %q, want %d and no file names", path, recorder.Code, recorder.Body.String(), want)
		}
	}
}

func TestReadyzSaysReadyWithTheRealDatabase(t *testing.T) {
	handler := handlerFor(t, realDatabaseURL(t))
	if code, _ := get(handler, "/readyz"); code != http.StatusOK {
		t.Fatalf("/readyz = %d, want 200 with the database up", code)
	}
}

func TestReadyzSaysNotReadyWhenTheDatabaseIsStopped(t *testing.T) {
	handler := handlerFor(t, stoppedDatabaseURL(t))
	code, took := get(handler, "/readyz")
	if code != http.StatusServiceUnavailable {
		t.Fatalf("/readyz = %d, want 503 with the database stopped", code)
	}
	if took > inTime {
		t.Fatalf("/readyz took %v, want at most %v", took, inTime)
	}
}

// A frozen database is worse than a stopped one: connections stay open and
// nothing answers. /readyz must still answer in time, and must say "ready"
// again once the database is back, without a restart of the program.
func TestReadyzAnswersInTimeWhenTheDatabaseFreezesAndRecovers(t *testing.T) {
	proxy := startProxy(t, realDatabaseURL(t))
	handler := handlerFor(t, proxy.url)

	if code, _ := get(handler, "/readyz"); code != http.StatusOK {
		t.Fatalf("before the freeze /readyz = %d, want 200", code)
	}

	proxy.frozen.Store(true)
	// The pool is limited to 2 connections (see startProxy). By the fourth
	// call both are stuck in a hanging attempt, so this also covers the pool
	// being full, which a page that keeps asking reaches within seconds.
	for call := 1; call <= 4; call++ {
		code, took := get(handler, "/readyz")
		if code != http.StatusServiceUnavailable {
			t.Fatalf("frozen, call %d: /readyz = %d, want 503", call, code)
		}
		if took > inTime {
			t.Fatalf("frozen, call %d: /readyz took %v, want at most %v", call, took, inTime)
		}
	}

	proxy.frozen.Store(false)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if code, _ := get(handler, "/readyz"); code == http.StatusOK {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("/readyz did not return to 200 after the database came back")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// proxy sits between the pool and the real database. While frozen it keeps
// every connection open and passes nothing on, which is what a paused
// database container looks like from outside.
type proxy struct {
	url    string
	frozen atomic.Bool
}

func startProxy(t *testing.T, dbURL string) *proxy {
	t.Helper()
	target, err := url.Parse(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })

	p := &proxy{}
	proxied := *target
	proxied.Host = listener.Addr().String()
	query := proxied.Query()
	query.Set("pool_max_conns", "2")
	proxied.RawQuery = query.Encode()
	p.url = proxied.String()

	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return // listener closed: the test is over
			}
			server, err := net.Dial("tcp", target.Host)
			if err != nil {
				client.Close()
				continue
			}
			go p.pass(server, client)
			go p.pass(client, server)
		}
	}()
	return p
}

func (p *proxy) pass(to, from net.Conn) {
	defer to.Close()
	buffer := make([]byte, 32*1024)
	for {
		n, err := from.Read(buffer)
		if err != nil {
			return
		}
		for p.frozen.Load() {
			time.Sleep(10 * time.Millisecond)
		}
		if _, err := to.Write(buffer[:n]); err != nil {
			return
		}
	}
}
