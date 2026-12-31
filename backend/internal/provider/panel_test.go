package provider_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// press presses a button of the panel as a browser does.
func press(h http.Handler, value string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/ledger/faults", strings.NewReader("fault="+value))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// mustPress presses a button that must send the browser back to the page.
func mustPress(t *testing.T, h http.Handler, value string) {
	t.Helper()
	if w := press(h, value); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/ledger" {
		t.Fatalf("%s: got %d to %q, want 303 to /ledger", value, w.Code, w.Header().Get("Location"))
	}
}

// sendTo sends a message and gives the code of the answer, or 0 when the
// connection was closed without one.
func sendTo(h http.Handler, key string) (code int) {
	defer func() {
		if p := recover(); p != nil && p != http.ErrAbortHandler {
			panic(p)
		}
	}()
	return request(h, "POST", "/messages", key, sms).Code
}

func pageOf(h http.Handler) string {
	return request(h, "GET", "/ledger", "", "").Body.String()
}

const noneIsOn = "Şu anda hiçbiri açık değil."

func TestEveryButtonDoesWhatItSaysFor30Seconds(t *testing.T) {
	for _, c := range []struct {
		value, label string
		code         int
		wait         time.Duration
		state        string
	}{
		{"silent", "30 saniye cevap verme", 0, 20 * time.Second, "not_received"},
		{"429", "429 ver", 429, 0, "not_received"},
		{"drop", "Mesajı al ama cevap verme", 0, 0, "accepted"},
	} {
		t.Run(c.value, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { // waiting takes no real time
				h := open(t, newLedgerPath(t))
				mustPress(t, h, c.value)
				if c.value != "silent" { // more than one message, until the end
					for _, key := range []string{"a", "b", "c"} {
						if code := sendTo(h, key); code != c.code {
							t.Errorf("message %s: got %d, want %d", key, code, c.code)
						}
					}
				}
				time.Sleep(10 * time.Second)
				start := time.Now()
				if code := sendTo(h, "k"); code != c.code {
					t.Errorf("got %d, want %d", code, c.code)
				}
				if waited := time.Since(start); waited != c.wait {
					t.Errorf("it took %v, want %v", waited, c.wait)
				}
				if got := ask(t, h, "GET", "/messages/k").State; got != c.state {
					t.Errorf("the message is %s, want %s", got, c.state)
				}

				time.Sleep(20*time.Second - c.wait - time.Nanosecond)
				if c.wait == 0 && !strings.Contains(pageOf(h), "Şu anda açık: "+c.label+".") {
					t.Error("it is over before its 30 seconds are")
				}
				time.Sleep(time.Nanosecond)
				if !strings.Contains(pageOf(h), noneIsOn) {
					t.Error("the page says it is still on after 30 seconds")
				}
				if code := sendTo(h, "after"); code != http.StatusAccepted {
					t.Errorf("after 30 seconds: got %d, want 202", code)
				}
			})
		})
	}
}

func TestBackToNormalEndsAFaultAndLetsGoOfWhoIsHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := open(t, newLedgerPath(t))
		askFault(t, h, `{"fault":"500","times":3}`)
		mustPress(t, h, "silent")
		start, codes := time.Now(), make(chan int)
		for _, key := range []string{"a", "b"} {
			go func() { codes <- sendTo(h, key) }()
		}
		time.Sleep(3 * time.Second)
		mustPress(t, h, "normal")
		for range 2 {
			if code := <-codes; code != 0 {
				t.Errorf("a held request was answered with %d", code)
			}
		}
		if waited := time.Since(start); waited != 3*time.Second {
			t.Errorf("they were held for %v, want 3s", waited)
		}
		if got := look(t, h).Accepted; got != 0 {
			t.Errorf("%d messages were taken from requests that got no answer", got)
		}
		// What POST /faults lined up is gone too.
		if code := sendTo(h, "k"); code != http.StatusAccepted {
			t.Errorf("back to normal: got %d, want 202", code)
		}
		mustPress(t, h, "normal") // with nothing on it does no harm
	})
}

func TestAnotherButtonTakesThePlaceOfTheOneThatIsOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := open(t, newLedgerPath(t))
		mustPress(t, h, "silent")
		held := make(chan int)
		go func() { held <- sendTo(h, "a") }()
		time.Sleep(20 * time.Second)
		mustPress(t, h, "429")
		if code := <-held; code != 0 {
			t.Errorf("the held request was answered with %d", code)
		}
		time.Sleep(20 * time.Second) // the first one would be over by now
		if code := sendTo(h, "b"); code != http.StatusTooManyRequests {
			t.Errorf("got %d, want 429 for 30 seconds of its own", code)
		}
	})
}

func TestThePanelComesBeforeWhatWasLinedUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := open(t, newLedgerPath(t))
		askFault(t, h, `{"fault":"500"}`)
		askFault(t, h, `{"fault":"503","times":2}`)
		mustPress(t, h, "429")
		if code := sendTo(h, "a"); code != http.StatusTooManyRequests {
			t.Errorf("got %d, want the 429 of the panel", code)
		}
		if html := pageOf(h); !strings.Contains(html, "POST /faults ile 3 mesajlık arıza sıraya konmuş, açık olan bitince başlar.") {
			t.Error("the page does not say that three more are lined up")
		}
		time.Sleep(30 * time.Second)
		if code := sendTo(h, "b"); code != http.StatusInternalServerError {
			t.Errorf("got %d, want the 500 that was lined up", code)
		}
		if html := pageOf(h); !strings.Contains(html, "POST /faults ile 2 mesajlık arıza sıraya konmuş.") {
			t.Error("the page does not say that two are left")
		}
	})
}

// Over a real connection: the server has to notice that the client left, and
// nothing may go back to one that stayed.
func TestAHeldRequestOnARealConnection(t *testing.T) {
	h := open(t, newLedgerPath(t))
	server := httptest.NewServer(h)
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 200 * time.Millisecond}
	mustPress(t, h, "silent")
	if code, err := post(client, server.URL, "gone"); err == nil {
		t.Errorf("got %d, want no answer", code)
	}
	start := time.Now()
	server.Close() // waits for the requests that are still being worked on
	if waited := time.Since(start); waited > 10*time.Second {
		t.Errorf("the request was held for %v after its client had left", waited)
	}

	server = httptest.NewServer(h)
	defer server.Close()
	client.Timeout = 10 * time.Second
	time.AfterFunc(time.Second, func() { press(h, "normal") })
	if code, err := post(client, server.URL, "stayed"); !errors.Is(err, io.EOF) {
		t.Errorf("got %d, %v, want a closed connection", code, err)
	}
	if got := look(t, h).Accepted; got != 0 {
		t.Errorf("%d messages were taken, want none", got)
	}
}

func TestThePageSaysWhichFaultIsOnAndForHowLong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := open(t, newLedgerPath(t))
		html := pageOf(h)
		for _, want := range []string{
			noneIsOn, "Bu sayfa denemek içindir", `<form method="post" action="/ledger/faults">`,
			`<button name="fault" value="silent" aria-pressed="false">30 saniye cevap verme</button>`,
			`<button name="fault" value="429" aria-pressed="false">429 ver</button>`,
			`<button name="fault" value="drop" aria-pressed="false">Mesajı al ama cevap verme</button>`,
			`<button name="fault" value="normal">Normale dön</button>`,
		} {
			if !strings.Contains(html, want) {
				t.Errorf("nothing is on: the page has no %s", want)
			}
		}
		for _, no := range []string{`http-equiv="refresh"`, `" aria-pressed="true"`, "POST /faults"} {
			if strings.Contains(html, no) {
				t.Errorf("nothing is on: the page has %s", no)
			}
		}

		mustPress(t, h, "429")
		time.Sleep(12*time.Second + 300*time.Millisecond) // 17.7 seconds are left
		html = pageOf(h)
		for _, want := range []string{
			`<p role="status"><strong>Şu anda açık: 429 ver.</strong>`,
			`Bitmesine <span class="unseen">18</span><span class="count-down" aria-hidden="true" style="--seconds: 18"></span> saniye var`,
			`<meta http-equiv="refresh" content="18">`,
			`value="429" aria-pressed="true"`, `value="silent" aria-pressed="false"`, `value="drop" aria-pressed="false"`,
		} {
			if !strings.Contains(html, want) {
				t.Errorf("429 is on: the page has no %s", want)
			}
		}
		// ZgotmplZ is what html/template writes for a value it does not trust.
		for _, no := range []string{noneIsOn, "<script", "ZgotmplZ"} {
			if strings.Contains(html, no) {
				t.Errorf("429 is on: the page has %s", no)
			}
		}
	})
}

func TestTheFormTakesOnlyItsOwnButtons(t *testing.T) {
	h := open(t, newLedgerPath(t))
	for _, value := range []string{"", "500", "Silent"} {
		if w := press(h, value); w.Code != http.StatusBadRequest {
			t.Errorf("%q: got %d, want 400", value, w.Code)
		}
	}
	if w := request(h, "GET", "/ledger/faults?fault=429", "", ""); w.Code != http.StatusNotFound {
		t.Errorf("GET: got %d, want 404", w.Code)
	}
	// Only the panel has the silence.
	if w := request(h, "POST", "/faults", "", `{"fault":"silent"}`); w.Code != http.StatusBadRequest {
		t.Errorf("POST /faults: got %d, want 400", w.Code)
	}
	if !strings.Contains(pageOf(h), noneIsOn) {
		t.Error("a refused request switched a fault on")
	}
}
