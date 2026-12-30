package provider_test

import (
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"campaign/internal/provider"
)

// askFault asks for a fault on purpose.
func askFault(t *testing.T, h http.Handler, body string) {
	t.Helper()
	if w := request(h, "POST", "/faults", "", body); w.Code != http.StatusOK {
		t.Fatalf("POST /faults %s: got %d %s, want 200", body, w.Code, w.Body)
	}
}

func TestEveryFaultOnPurpose(t *testing.T) {
	for _, c := range []struct {
		name, ask  string
		code       int
		retryAfter string // "", "seconds" or "date"
		wait       time.Duration
		accepted   bool
	}{
		{"500", `{"fault":"500"}`, 500, "", 0, false},
		{"503", `{"fault":"503"}`, 503, "", 0, false},
		{"429 in seconds", `{"fault":"429"}`, 429, "seconds", 0, false},
		{"429 with a date", `{"fault":"429-date"}`, 429, "date", 0, false},
		{"an invalid address", `{"fault":"invalid-address"}`, 400, "", 0, false},
		{"a late answer", `{"fault":"late"}`, 202, "", 2 * time.Second, true},
		{"a later answer", `{"fault":"late","delay_ms":7000}`, 202, "", 7 * time.Second, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { // waiting takes no real time
				h := open(t, newLedgerPath(t))
				askFault(t, h, c.ask)

				start := time.Now()
				w := request(h, "POST", "/messages", "k", sms)
				if w.Code != c.code {
					t.Errorf("got %d %s, want %d", w.Code, w.Body, c.code)
				}
				if waited := time.Since(start); waited != c.wait {
					t.Errorf("answered after %v, want %v", waited, c.wait)
				}
				header := w.Header().Get("Retry-After")
				switch c.retryAfter {
				case "":
					if header != "" {
						t.Errorf("Retry-After: got %q, want none", header)
					}
				case "seconds":
					if n, err := strconv.Atoi(header); err != nil || n != 2 {
						t.Errorf("Retry-After: got %q, want 2", header)
					}
				case "date":
					if at, err := http.ParseTime(header); err != nil || at.Sub(start) != 2*time.Second {
						t.Errorf("Retry-After: got %q, want the date two seconds from %v", header, start)
					}
				}
				if got := ask(t, h, "GET", "/messages/k").State == "accepted"; got != c.accepted {
					t.Errorf("accepted: got %v, want %v", got, c.accepted)
				}

				// It happened once. The same key is taken now, as one message.
				accept(t, h, "k", sms)
				// A key that was turned away did not come before; a taken one did.
				want := provider.Counts{Accepted: 1, SMS: 1, Keys: 1}
				if c.accepted {
					want.RepeatedKeys = 1
				}
				if got := counts(t, h, "/ledger.json"); got != want {
					t.Errorf("the ledger: got %+v, want %+v", got, want)
				}
			})
		})
	}
}

// post sends a message over a real connection.
func post(client *http.Client, url, key string) (int, error) {
	r, err := http.NewRequest("POST", url+"/messages", strings.NewReader(sms))
	if err != nil {
		return 0, err
	}
	r.Header.Set("Idempotency-Key", key)
	answer, err := client.Do(r)
	if err != nil {
		return 0, err
	}
	defer answer.Body.Close()
	_, err = io.Copy(io.Discard, answer.Body)
	return answer.StatusCode, err
}

func TestADroppedConnectionLeavesTheMessageAccepted(t *testing.T) {
	h := open(t, newLedgerPath(t))
	server := httptest.NewServer(h)
	defer server.Close()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 10 * time.Second}

	askFault(t, h, `{"fault":"drop"}`)
	if code, err := post(client, server.URL, "k"); !errors.Is(err, io.EOF) {
		t.Fatalf("got %d, %v, want a closed connection", code, err)
	}
	// Both questions close the matter.
	for _, q := range [][2]string{{"GET", "/messages/k"}, {"POST", "/messages/k/cancel"}} {
		if got := ask(t, h, q[0], q[1]); got.State != "accepted" || got.ID != "1" {
			t.Errorf("%s %s: got %+v, want accepted with id 1", q[0], q[1], got)
		}
	}
	if code, err := post(client, server.URL, "k"); err != nil || code != http.StatusAccepted {
		t.Errorf("sent again: got %d, %v, want 202", code, err)
	}
	if got := look(t, h); got.Accepted != 1 || got.Repeats != 1 {
		t.Errorf("the ledger: got %+v, want one message whose key came twice", got.Figures)
	}
}

// Go's own client sends a request with an Idempotency-Key again by itself
// when a connection it had used before closes without an answer. The worker's
// client is one of those, so the key has to be recognized even though the
// worker never sends a message twice.
func TestGoSendsAgainByItselfOnAUsedConnection(t *testing.T) {
	h := open(t, newLedgerPath(t))
	server := httptest.NewServer(h)
	defer server.Close()
	client := &http.Client{Transport: &http.Transport{}, Timeout: 10 * time.Second}

	if code, err := post(client, server.URL, "first"); err != nil || code != http.StatusAccepted {
		t.Fatalf("got %d, %v, want 202", code, err)
	}
	askFault(t, h, `{"fault":"drop"}`)
	if code, err := post(client, server.URL, "k"); err != nil || code != http.StatusAccepted {
		t.Errorf("got %d, %v, want 202", code, err)
	}
	if got := look(t, h); got.Accepted != 2 || got.Repeats != 1 {
		t.Errorf("the ledger: got %+v, want two messages, one of whose keys came twice", got.Figures)
	}
}

func TestFaultsHappenAsOftenAndToWhomTheyWereAskedFor(t *testing.T) {
	h := open(t, newLedgerPath(t))
	askFault(t, h, `{"fault":"500","to":"a@example.test"}`)
	askFault(t, h, `{"fault":"503","times":2}`)
	askFault(t, h, `{"fault":"429"}`)

	var got []string
	send := func(body string) {
		got = append(got, strconv.Itoa(request(h, "POST", "/messages", strconv.Itoa(len(got)), body).Code))
	}
	request(h, "POST", "/messages", "bad", `{}`) // a wrong request uses none of them up
	send(sms)
	send(email)
	send(sms)
	send(sms)
	send(sms)
	send(email)
	if want := "503 500 503 429 202 202"; strings.Join(got, " ") != want {
		t.Errorf("got %v, want %s", got, want)
	}
}

func TestAFaultThatDoesNotExistIsRefused(t *testing.T) {
	h := open(t, newLedgerPath(t))
	for _, body := range []string{
		``, `{}`, `{"fault":"404"}`, `{"fault":"500","times":-1}`, `{"fault":"500","times":10001}`,
		`{"fault":"500","delay_ms":5}`, `{"fault":"late","delay_ms":-1}`, `{"fault":"late","delay_ms":60001}`, `{"fault":"500","for":1}`,
	} {
		if w := request(h, "POST", "/faults", "", body); w.Code != http.StatusBadRequest {
			t.Errorf("POST /faults %s: got %d %s, want 400", body, w.Code, w.Body)
		}
	}
	accept(t, h, "k", sms)
}

// what sends n messages, each with its own key, and names what happened to each.
func what(t *testing.T, own *rand.Rand, n int) (happened []string, h http.Handler) {
	l, err := provider.Open(newLedgerPath(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	h = provider.Handler(l, provider.NewFaults(own))
	for i := range n {
		happened = append(happened, func() (name string) {
			defer func() {
				if p := recover(); p == http.ErrAbortHandler {
					name = "drop"
				} else if p != nil {
					panic(p)
				}
			}()
			start := time.Now()
			w := request(h, "POST", "/messages", strconv.Itoa(i), sms)
			switch header := w.Header().Get("Retry-After"); {
			case w.Code == http.StatusAccepted && time.Since(start) > 0:
				return "late"
			case w.Code == http.StatusAccepted:
				return ""
			case strings.HasSuffix(header, "GMT"):
				return "429-date"
			default:
				return strconv.Itoa(w.Code)
			}
		}())
	}
	return happened, h
}

func TestFaultsOfItsOwnAccordAreOffByDefault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		happened, _ := what(t, nil, 5000)
		if got := strings.Join(happened, ""); got != "" {
			t.Errorf("faults nobody asked for: %s", got)
		}
	})
}

func TestFaultsOfItsOwnAccordAreRareAndShort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const n = 20_000
		happened, h := what(t, rand.New(rand.NewPCG(1, 2)), n)

		times := map[string]int{}
		faults, taken, run, well := 0, 0, 0, 50
		for i, name := range happened {
			if name == "" || name == "late" || name == "drop" {
				taken++
			}
			if name == "" {
				run = 0
				well++
				continue
			}
			times[name]++
			faults++
			if run == 0 && well < 50 {
				t.Errorf("message %d: a new run after only %d messages that went well", i, well)
			}
			if run++; run > 3 {
				t.Errorf("message %d: %d faults in a row, want at most 3", i, run)
			}
			well = 0
		}
		if faults < n/500 || faults > n/50 {
			t.Errorf("%d faults in %d messages, want between 0.2%% and 2%%", faults, n)
		}
		for _, name := range []string{"500", "503", "429", "429-date", "late", "drop"} {
			if times[name] == 0 {
				t.Errorf("%s never happened: %v", name, times)
			}
		}
		if len(times) != 6 {
			t.Errorf("something else happened: %v", times)
		}
		if got := counts(t, h, "/ledger.json").Accepted; got != taken {
			t.Errorf("the ledger has %d messages, want the %d that were taken", got, taken)
		}
	})
}
