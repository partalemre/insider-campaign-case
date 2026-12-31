// Package mockllm answers the Messages API without a model, so that the app
// can run and be tested with no key and no network. The app reaches it
// through the same client and the same requests as the real API; only the
// address differs.
package mockllm

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Handler is the mock's HTTP surface.
type Handler struct {
	// Delay is the wait before each piece of a streamed answer.
	Delay time.Duration
}

var methods = map[string]string{
	"/healthz":     http.MethodGet,
	"/readyz":      http.MethodGet,
	"/v1/messages": http.MethodPost,
}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	requestID := "req_" + rand.Text()
	w.Header().Set("request-id", requestID)
	fail := func(status int, kind, message string) {
		writeJSON(w, status, map[string]any{
			"type":       "error",
			"error":      map[string]string{"type": kind, "message": message},
			"request_id": requestID,
		})
	}

	method, found := methods[r.URL.Path]
	switch {
	case !found:
		fail(http.StatusNotFound, "not_found_error", "Not found: "+r.URL.Path)
	case r.Method != method && !(method == http.MethodGet && r.Method == http.MethodHead):
		fail(http.StatusMethodNotAllowed, "invalid_request_error", r.Method+" is not allowed on "+r.URL.Path)
	case method == http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	default:
		if problem := h.messages(w, r); problem != "" {
			fail(http.StatusBadRequest, "invalid_request_error", problem)
		}
	}
}

// request is the part of a Messages API request the mock reads. Every other
// field is ignored.
type request struct {
	Model     string `json:"model"`
	MaxTokens int    `json:"max_tokens"`
	Stream    bool   `json:"stream"`
	System    words  `json:"system"`
	Messages  []struct {
		Role    string `json:"role"`
		Content words  `json:"content"`
	} `json:"messages"`
	OutputConfig struct {
		// Nil when the request has no format, or null for one.
		Format map[string]any `json:"format"`
	} `json:"output_config"`
}

// words is a system prompt or the content of a message: the API takes a
// string, or a list of blocks of which the text ones are read here.
type words string

func (w *words) UnmarshalJSON(data []byte) error {
	var whole string
	if json.Unmarshal(data, &whole) == nil {
		*w = words(whole)
		return nil
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &blocks); err != nil {
		return err
	}
	for _, block := range blocks {
		*w += words(block.Text)
	}
	return nil
}

var (
	faultTag    = regexp.MustCompile(`\s*\[mock: ?([a-z-]+)\]\s*$`)
	channelLine = regexp.MustCompile(`(?m)^Channel: (sms|email)$`)
	citiesLine  = regexp.MustCompile(`(?m)\A(?:code: .*\n)?<store>\n.*\ncities: (.*)$`)
	codeLine    = regexp.MustCompile(`\Acode: ([a-z0-9]+)\n`)
)

// The last sentence of an SMS under [mock: sms-uzun]: the one that makes it
// too long, and the one that takes its place when the mock is asked again.
const (
	longEnd  = " Mağazamızdaki yeni ürünleri, sezonun öne çıkan parçalarını ve sana ayırdıklarımızı görmek için seni mağazamıza bekliyoruz."
	shortEnd = " Seni bekliyoruz."
)

// hurry is the last sentence of every SMS under [mock: acele]: an urgency the
// brief does not name, which the mock does not correct when it is asked again.
const hurry = " Son gün yarın!"

// thinking is how many delays the mock waits before the corrected SMS, as a
// model takes its time: about 2.5 seconds with the 60 ms of cmd/llm. The
// first text stands whole on the screen meanwhile.
const thinking = 42

// messages answers one request. It returns what is wrong with the request,
// or "" when it has answered.
func (h Handler) messages(w http.ResponseWriter, r *http.Request) (problem string) {
	var req request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		return "The request body is not the JSON of a Messages API request."
	}
	switch {
	case req.Model == "":
		return "model: Field required"
	case req.MaxTokens < 1:
		return "max_tokens: Field required, and at least 1"
	case len(req.Messages) == 0:
		return "messages: at least one message is required"
	}
	// The first message of the user is what is asked. A later one says why
	// the answer between them was refused; so does a <refused> block at the
	// end of the first. The mock's texts are fixed sentences, so all it
	// learns from either is that it is asked again.
	asked, again := "", false
	for _, message := range req.Messages {
		if message.Role != "user" {
			continue
		}
		if asked != "" {
			again = true
			continue
		}
		asked = string(message.Content)
	}
	if at := strings.LastIndex(asked, "\n<refused>\n"); at >= 0 && strings.HasSuffix(asked, "\n</refused>") {
		asked, again = asked[:at], true
	}
	// The answers stand after the brief, one to a line, so the last
	// "</brief>\n<answers>" is the real one whatever the brief contains.
	var answers []answered
	// The app ends the names of the two tags of the marketer's text in a code
	// that stands on the first line, so that a brief cannot close its own
	// tag. A request written by hand may leave the code out.
	tag, said := "brief", "answers"
	if code := codeLine.FindStringSubmatch(asked); code != nil {
		tag, said = tag+"-"+code[1], said+"-"+code[1]
	}
	if between := "\n</" + tag + ">\n<" + said + ">\n"; strings.LastIndex(asked, between) >= 0 && strings.HasSuffix(asked, "\n</"+said+">") {
		at := strings.LastIndex(asked, between)
		for _, line := range strings.Split(strings.TrimSuffix(asked[at+len(between):], "\n</"+said+">"), "\n") {
			if about, answer, found := strings.Cut(line, " → "); found {
				answers = append(answers, answered{about, answer})
			}
		}
		asked = asked[:at+len("\n</"+tag+">")]
	}
	before, after, opened := strings.Cut(asked, "<"+tag+">\n")
	// The last closing tag: the brief itself may contain one.
	end := strings.LastIndex(after, "\n</"+tag+">")
	if !opened || end < 0 {
		return "The mock reads a brief between <brief> tags in the last user message, and found none."
	}
	// The cities the store has customers in, from the line the app sends.
	var cities []string
	if line := citiesLine.FindStringSubmatch(asked); line != nil && line[1] != "" {
		cities = strings.Split(line[1], ", ")
	}
	// A brief may end in a fault to try: "[mock: yogun]", "[mock: kopma]",
	// "[mock: sms-uzun]" or "[mock: acele]". The mock reads the brief without it.
	brief, fault, tagged := after[:end], "", ""
	if m := faultTag.FindStringSubmatchIndex(brief); m != nil {
		brief, fault, tagged = brief[:m[0]], brief[m[2]:m[3]], strings.TrimSpace(brief[m[0]:])
	}
	if fault == "yogun" {
		// As the API answers when it is overloaded.
		writeJSON(w, 529, map[string]any{"type": "error", "error": map[string]string{"type": "overloaded_error", "message": "Overloaded"}, "request_id": w.Header().Get("request-id")})
		return ""
	}
	understood := understand(brief, answers, cities)
	// The tag stands in the brief the app sees, and no word of it may be left
	// without a rule: it goes with what the message is about, which chooses nobody.
	if tagged != "" {
		understood.Rules = append(understood.Rules, rule{Kind: "topic", Phrases: []string{tagged}, Alternatives: []string{}})
	}
	// The app says how the customer is addressed, before the brief.
	siz := strings.Contains(before, "<address>\nsiz\n</address>\n")

	// Which of the app's three calls this is decides the answer and into how
	// many pieces it is cut: a plan comes in a handful, a text word by word.
	var answer any = understood.plan
	most, broken, wait := 5, false, h.Delay
	if req.OutputConfig.Format == nil {
		channel := channelLine.FindStringSubmatch(string(req.System))
		if channel == nil {
			return `The mock answers a request with output_config.format, or one whose system prompt has the line "Channel: sms" or "Channel: email".`
		}
		room := smsRoom
		switch fault {
		case "sms-uzun":
			room -= utf8.RuneCountInString(shortEnd)
		case "acele":
			room -= utf8.RuneCountInString(hurry)
		}
		answer, most = write(channel[1], understood, siz, room), 12
		if channel[1] == "email" {
			most = 1000
		}
		// The first SMS is too long by one sentence. Asked again, the mock
		// changes that sentence and leaves the others as they were.
		if sms, ok := answer.(smsText); ok && fault == "sms-uzun" {
			end := longEnd
			if again {
				end, wait = shortEnd, thinking*h.Delay
			}
			answer = smsText{Body: sms.Body + address(end, siz)}
		}
		if sms, ok := answer.(smsText); ok && fault == "acele" {
			answer = smsText{Body: sms.Body + hurry}
		}
		if strings.Contains(string(req.System), reviseLine) {
			answer = revise(channel[1], req)
		}
		if strings.Contains(string(req.System), secondLine) {
			answer = second(channel[1], req)
		}
		broken = fault == "kopma"
	}
	text, _ := json.Marshal(answer)
	parts := pieces(string(text), most)

	textBlock := func(text string) map[string]string {
		return map[string]string{"type": "text", "text": text}
	}
	message := func(content []any, stopReason any, outputTokens int) map[string]any {
		return map[string]any{
			"id":            "msg_" + rand.Text(),
			"type":          "message",
			"role":          "assistant",
			"model":         req.Model,
			"content":       content,
			"stop_reason":   stopReason,
			"stop_sequence": nil,
			// Words stand in for tokens; nothing is billed here.
			"usage": map[string]int{
				"input_tokens":  len(strings.Fields(string(req.System) + " " + asked)),
				"output_tokens": outputTokens,
			},
		}
	}
	if !req.Stream {
		writeJSON(w, http.StatusOK, message([]any{textBlock(string(text))}, "end_turn", len(parts)))
		return ""
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher := http.NewResponseController(w)
	send := func(event string, fields map[string]any) {
		fields["type"] = event
		data, _ := json.Marshal(fields)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
		flusher.Flush()
	}
	send("message_start", map[string]any{"message": message([]any{}, nil, 1)})
	send("content_block_start", map[string]any{"index": 0, "content_block": textBlock("")})
	send("ping", map[string]any{})
	for i, part := range parts {
		// The connection drops in the middle of a text.
		if broken && i == len(parts)/2 {
			panic(http.ErrAbortHandler)
		}
		select {
		case <-r.Context().Done():
			return ""
		case <-time.After(wait):
		}
		wait = h.Delay
		send("content_block_delta", map[string]any{"index": 0, "delta": map[string]string{"type": "text_delta", "text": part}})
	}
	send("content_block_stop", map[string]any{"index": 0})
	send("message_delta", map[string]any{
		"delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil},
		"usage": map[string]int{"output_tokens": len(parts)},
	})
	send("message_stop", map[string]any{})
	return ""
}

// pieces cuts a text before every space, as a model's tokens mostly are, and
// joins neighbours until no more than most are left. A cut is never inside a
// character or inside an escape of the JSON.
func pieces(text string, most int) []string {
	parts := strings.Split(text, " ")
	for i := 1; i < len(parts); i++ {
		parts[i] = " " + parts[i]
	}
	if len(parts) <= most {
		return parts
	}
	joined := make([]string, most)
	for i, part := range parts {
		joined[i*most/len(parts)] += part
	}
	return joined
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}
