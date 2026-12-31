package send

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// maxAnswer is how much of an answer of the provider is read. What it says
// is in the status and the headers; the body is only quoted in a reason.
const maxAnswer = 4 << 10

// longestWait is the longest wait a provider may ask for. A longer one is
// not followed to the letter: the channel closes, says why, and is tried
// with one message at every pause, as for a provider that is down. It is
// far below the day a message has: one answer that asks for 24 hours would
// otherwise let every message of the channel run out of time untried.
const longestWait = 15 * time.Minute

// newClient returns the client for the provider. It follows no redirect: a
// request that is passed on to another address would be a second sending
// that nobody counted.
func newClient(lanes int) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	// Two channels, each with its lanes: the connections are kept and used again.
	transport.MaxIdleConnsPerHost = 2 * lanes
	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

// outcome is what one request came to.
type outcome struct {
	// accepted: the provider took the message.
	accepted bool
	// final: the provider refused this message, and would refuse it again.
	final bool
	// maybe: an error of the provider or no answer at all. It may have the
	// message. When none of the three is set the provider certainly has not
	// taken it, and the message is not the reason.
	maybe bool
	// wait is how long the provider asked to wait.
	wait time.Duration
	// reason is the word the screen has a sentence for, and problem what
	// happened in full.
	reason, problem string
	// event is what the request tells about the channel.
	event event
}

// hand makes the one request of a try. The message's id goes along as the
// idempotency key: the provider takes a key once, however often it comes.
func (w *Worker) hand(ctx context.Context, m message, subject, text string) outcome {
	body, _ := json.Marshal(map[string]string{
		"channel": m.channel, "to": m.address, "subject": subject, "body": text,
		"tag": fmt.Sprint(m.campaign),
	})
	ctx, cancel := context.WithTimeout(ctx, w.Timeout)
	defer cancel()
	// Whether the request got a connection at all. Without one it never
	// left, and that is the only failure after which the provider certainly
	// does not have the message.
	var connected atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, w.Provider+"/messages", bytes.NewReader(body))
	if err != nil {
		return outcome{reason: "unreachable", problem: err.Error(), event: event{kind: down, detail: err.Error()}}
	}
	// Go's client sends a request again by itself, without telling, when it
	// carries an Idempotency-Key and its body can be read a second time.
	// Tries are counted here, so the body is made unreadable a second time.
	request.GetBody = nil
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", m.id)
	response, err := w.client.Do(request)
	if err != nil {
		reason, problem := "silent", "no answer from the provider: "+err.Error()
		if !connected.Load() {
			reason, problem = "unreachable", "the provider could not be reached: "+err.Error()
		}
		return outcome{maybe: connected.Load(), reason: reason, problem: problem, event: event{kind: down, detail: problem}}
	}
	defer response.Body.Close()
	// The status says what happened. A body that is too long, broken or
	// not what was expected changes nothing, and is never a reason to send
	// the message again.
	answer, _ := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	problem := fmt.Sprintf("the provider answered %d: %s", response.StatusCode, quote(answer))

	code := response.StatusCode
	switch {
	case code/100 == 2:
		return outcome{accepted: true}
	case code == http.StatusTooManyRequests, code == http.StatusServiceUnavailable:
		// The only two answers whose Retry-After is followed.
		wait, given, ok := waitAsked(response.Header, time.Now())
		switch {
		case given && !ok:
			problem += "; its Retry-After cannot be followed: " + quote([]byte(response.Header.Get("Retry-After")))
			return outcome{reason: "asked", problem: problem, event: event{kind: retryAfter, detail: problem}}
		case given || code == http.StatusTooManyRequests:
			return outcome{wait: wait, reason: "asked", problem: problem, event: event{kind: asked, wait: wait, detail: problem}}
		}
		return outcome{maybe: true, reason: "error", problem: problem, event: event{kind: down, detail: problem}}
	case code == http.StatusUnauthorized, code == http.StatusForbidden, code == http.StatusNotFound, code == http.StatusMethodNotAllowed:
		// Not about this message: the provider does not know the app (401,
		// 403) or not this address of its own (404, 405: a wrong route, a
		// deploy). The channel closes and is tried; no message is given up.
		return outcome{reason: "app_refused", problem: problem, event: event{kind: refused, detail: problem}}
	case code/100 == 4 && code != http.StatusRequestTimeout:
		return outcome{final: true, reason: "refused", problem: problem}
	}
	return outcome{maybe: true, reason: "error", problem: problem, event: event{kind: down, detail: problem}}
}

// waitAsked reads the Retry-After of an answer: a number of seconds or an
// HTTP date. given tells whether the header is there, ok whether it can be
// followed: readable, and not longer than longestWait.
func waitAsked(header http.Header, now time.Time) (wait time.Duration, given, ok bool) {
	value := strings.TrimSpace(header.Get("Retry-After"))
	if value == "" {
		return 0, false, false
	}
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		wait = time.Duration(seconds) * time.Second
	} else if at, err := http.ParseTime(value); err == nil {
		// The date is the provider's. Its own clock, which it sends along,
		// is what the date is counted from; ours may differ.
		if date, err := http.ParseTime(header.Get("Date")); err == nil {
			now = date
		}
		wait = max(at.Sub(now), 0)
	} else {
		return 0, true, false
	}
	return wait, true, wait <= longestWait
}

// ask puts the closing question about a message to the provider: did you
// take it? The provider answers "accepted", or "cancelled": it did not take
// the key and from now on never will, so a request that is still on its way
// cannot make the answer wrong afterwards. Anything else is no answer.
func (w *Worker) ask(ctx context.Context, m message) string {
	ctx, cancel := context.WithTimeout(ctx, w.Timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, w.Provider+"/messages/"+url.PathEscape(m.id)+"/cancel", nil)
	if err != nil {
		return ""
	}
	response, err := w.client.Do(request)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	var answer struct {
		State string `json:"state"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, maxAnswer)).Decode(&answer) != nil {
		return ""
	}
	if answer.State != "accepted" && answer.State != "cancelled" {
		return ""
	}
	return answer.State
}

// quote makes a piece of an answer fit for a reason: short, and one line.
func quote(answer []byte) string {
	const longest = 200
	if len(answer) > longest {
		answer = answer[:longest]
	}
	return strconv.QuoteToASCII(strings.TrimSpace(string(answer)))
}
