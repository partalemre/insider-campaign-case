package mockllm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"campaign/internal/llm"
)

// The sentence of the case.
const sample = "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

const model = "mock-llm"

func samplePlan() llm.Plan {
	return llm.Plan{
		Rules: []llm.Rule{
			{Kind: "event", Event: "cart_add", Days: 30, Phrases: []string{"Son 30 günde", "sepetine ürün ekleyip"}},
			{Kind: "event", Event: "purchase", Negated: true, Days: 30, Phrases: []string{"Son 30 günde", "alışveriş yapmayan"}},
			{Kind: "city", City: "İstanbul", Phrases: []string{"İstanbul'daki kullanıcılara"}},
			{Kind: "topic", Phrases: []string{"%30 indirim hatırlatması"}},
			{Kind: "tone", Phrases: []string{"Samimi ama kısa olsun."}},
		},
		Questions: []llm.Question{},
	}
}

func notUnderstood(words string) llm.Question {
	return llm.Question{Phrase: words, Question: "“" + words + "” sözünü anlamadım. Ne demek istediğini başka sözlerle yazar mısın?"}
}

func whichPeriod(words string) llm.Question {
	return llm.Question{Phrase: words, Question: "Hangi süre içinde? İstekte gün sayısı yazmıyor."}
}

func serve(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(Handler{})
	t.Cleanup(server.Close)
	return server.URL
}

// planOf asks through the app's own client, so the request is the one the
// app sends and the answer passes the checks the app makes.
func planOf(t *testing.T, brief string) llm.Plan {
	t.Helper()
	plan, answeredBy, err := llm.New(serve(t), "no-key", model).Plan(context.Background(), brief)
	if err != nil {
		t.Fatalf("Plan(%q): %v", brief, err)
	}
	if answeredBy != model {
		t.Errorf("the plan came from %q, want the requested %q", answeredBy, model)
	}
	checkPlaceable(t, brief, plan)
	return plan
}

// checkPlaceable is what the app's campaign.Build asks of the phrases: each
// is in the brief, and where each first stands no two overlap.
func checkPlaceable(t *testing.T, brief string, plan llm.Plan) {
	t.Helper()
	var phrases []string
	for _, rule := range plan.Rules {
		if len(rule.Phrases) == 0 {
			t.Errorf("the %s rule has no phrase", rule.Kind)
		}
		phrases = append(phrases, rule.Phrases...)
	}
	for _, question := range plan.Questions {
		phrases = append(phrases, question.Phrase)
	}
	sort.Strings(phrases)
	phrases = slices.Compact(phrases)
	sort.Slice(phrases, func(i, j int) bool { return strings.Index(brief, phrases[i]) < strings.Index(brief, phrases[j]) })
	end := 0
	for _, phrase := range phrases {
		at := strings.Index(brief, phrase)
		if phrase == "" || at < 0 {
			t.Errorf("the phrase %q is not in the brief %q", phrase, brief)
		} else if at < end {
			t.Errorf("the phrase %q overlaps the one before it in %q", phrase, brief)
		}
		end = at + len(phrase)
	}
}

func TestSampleSentenceGivesThePlanOfTheCase(t *testing.T) {
	if got, want := planOf(t, sample), samplePlan(); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestVariationChangesOnlyItsOwnValues(t *testing.T) {
	tests := []struct {
		name, old, new string
		change         func(*llm.Plan)
	}{
		{"city", "İstanbul'daki", "İzmir'deki", func(p *llm.Plan) {
			p.Rules[2].City, p.Rules[2].Phrases = "İzmir", []string{"İzmir'deki kullanıcılara"}
		}},
		{"city with a hard consonant and a typographic apostrophe", "İstanbul'daki", "Sinop’taki", func(p *llm.Plan) {
			p.Rules[2].City, p.Rules[2].Phrases = "Sinop", []string{"Sinop’taki kullanıcılara"}
		}},
		{"days", "Son 30 günde", "Son 7 günde", func(p *llm.Plan) {
			p.Rules[0].Days, p.Rules[0].Phrases[0] = 7, "Son 7 günde"
			p.Rules[1].Days, p.Rules[1].Phrases[0] = 7, "Son 7 günde"
		}},
		{"discount", "%30", "%15", func(p *llm.Plan) {
			p.Rules[3].Phrases = []string{"%15 indirim hatırlatması"}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			want := samplePlan()
			test.change(&want)
			if got := planOf(t, strings.Replace(sample, test.old, test.new, 1)); !reflect.DeepEqual(got, want) {
				t.Errorf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestWordsNotUnderstoodBecomeQuestionsAndNoRule(t *testing.T) {
	rules := samplePlan().Rules
	cartAdd, purchase, city, topic, tone := rules[0], rules[1], rules[2], rules[3], rules[4]
	tests := []struct {
		name, brief string
		want        llm.Plan
	}{
		{
			"a word inside a known wording",
			strings.Replace(sample, "İstanbul'daki", "İstanbul'daki sadık", 1),
			llm.Plan{
				Rules:     []llm.Rule{cartAdd, purchase, topic, tone},
				Questions: []llm.Question{notUnderstood("İstanbul'daki sadık kullanıcılara")},
			},
		},
		{
			"a whole sentence",
			strings.Replace(sample, "gönder. ", "gönder. Yarın sabah dokuzda yolla. ", 1),
			llm.Plan{
				Rules:     []llm.Rule{cartAdd, purchase, city, topic, tone},
				Questions: []llm.Question{notUnderstood("Yarın sabah dokuzda yolla")},
			},
		},
		{
			"nothing known at all",
			"Herkese bayram mesajı at.",
			llm.Plan{Rules: []llm.Rule{}, Questions: []llm.Question{notUnderstood("Herkese bayram mesajı at")}},
		},
		{
			"events with no period",
			strings.Replace(sample, "Son 30 günde ", "", 1),
			llm.Plan{
				Rules:     []llm.Rule{city, topic, tone},
				Questions: []llm.Question{whichPeriod("sepetine ürün ekleyip"), whichPeriod("alışveriş yapmayan")},
			},
		},
		{
			"a period with no event",
			"Son 30 günde İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder.",
			llm.Plan{Rules: []llm.Rule{city, topic}, Questions: []llm.Question{notUnderstood("Son 30 günde")}},
		},
		{
			"a second period",
			strings.Replace(sample, "alışveriş", "Son 7 günde alışveriş", 1),
			llm.Plan{
				Rules:     []llm.Rule{cartAdd, purchase, city, topic, tone},
				Questions: []llm.Question{notUnderstood("Son 7 günde")},
			},
		},
		{
			"a known word that is only the start of another",
			strings.Replace(sample, "gönder.", "gönderme.", 1),
			llm.Plan{
				Rules:     []llm.Rule{cartAdd, purchase, city, topic, tone},
				Questions: []llm.Question{notUnderstood("gönderme")},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := planOf(t, test.brief); !reflect.DeepEqual(got, test.want) {
				t.Errorf("brief %q\ngot  %+v\nwant %+v", test.brief, got, test.want)
			}
		})
	}
}

func TestTextsPassTheClientsCheckAndPromiseOnlyWhatTheBriefDoes(t *testing.T) {
	withoutDiscount := strings.Replace(sample, "%30 indirim hatırlatması", "hatırlatma", 1)
	tests := []struct {
		name, channel, brief string
		want                 llm.Text
	}{
		{"sms", "sms", sample, llm.Text{
			Body: "Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim senin.",
		}},
		{"sms with another discount", "sms", strings.Replace(sample, "%30", "%15", 1), llm.Text{
			Body: "Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor. Alışverişini tamamlarsan %15 indirim senin.",
		}},
		{"sms without a discount", "sms", withoutDiscount, llm.Text{
			Body: "Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor. Alışverişini tamamlamak için sepetine göz at.",
		}},
		{"email", "email", sample, llm.Text{
			Subject: "Sepetindeki ürünler için %30 indirim",
			Body:    "Merhaba {{first_name}},\n\nSepetine eklediğin ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim uygulanacak.",
		}},
		{"email without a discount", "email", withoutDiscount, llm.Text{
			Subject: "Sepetindeki ürünler seni bekliyor",
			Body:    "Merhaba {{first_name}},\n\nSepetine eklediğin ürünler seni bekliyor. Alışverişini tamamlamak için sepetine göz at.",
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stages := map[llm.Text]bool{}
			var last llm.Text
			got, answeredBy, err := llm.New(serve(t), "no-key", model).Write(context.Background(), test.channel, test.brief, func(soFar llm.Text) {
				stages[soFar] = true
				last = soFar
			})
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Errorf("got  %+v\nwant %+v", got, test.want)
			}
			if answeredBy != model {
				t.Errorf("the text came from %q, want the requested %q", answeredBy, model)
			}
			if len(stages) < 8 {
				t.Errorf("the text arrived in %d different stages, want at least 8", len(stages))
			}
			if last != test.want {
				t.Errorf("the last stage is %+v, want the whole text", last)
			}
		})
	}
}

func post(t *testing.T, url string, body any) *http.Response {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Post(url, "application/json", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { response.Body.Close() })
	return response
}

// smsRequest is a text call written by hand, with the string forms of
// "system" and "content" that the app's client does not use.
func smsRequest(stream bool) map[string]any {
	return map[string]any{
		"model": "some-model", "max_tokens": 100, "stream": stream,
		"system":   "You write one SMS.\n\nChannel: sms\n\nAnswer with JSON.",
		"messages": []any{map[string]string{"role": "user", "content": "<brief>\n" + sample + "\n</brief>"}},
	}
}

func planRequest(stream bool) map[string]any {
	request := smsRequest(stream)
	request["output_config"] = map[string]any{"format": map[string]any{"type": "json_schema", "schema": map[string]any{}}}
	return request
}

// readStream returns the names of the events in order, the model named by
// message_start and the text the deltas add up to.
func readStream(t *testing.T, response *http.Response) (names []string, startModel string, deltas []string) {
	t.Helper()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %d", response.StatusCode)
	}
	if got := response.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("Content-Type %q, want text/event-stream", got)
	}
	lines := bufio.NewScanner(response.Body)
	name := ""
	for lines.Scan() {
		line := lines.Text()
		if event, ok := strings.CutPrefix(line, "event: "); ok {
			name = event
			continue
		}
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			if line != "" {
				t.Errorf("a line that is neither event nor data: %q", line)
			}
			continue
		}
		var event struct {
			Type    string
			Message struct{ Model string }
			Delta   struct{ Type, Text string }
		}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			t.Fatalf("event %s: %v in %s", name, err, data)
		}
		if event.Type != name {
			t.Errorf("event %q carries the type %q", name, event.Type)
		}
		names = append(names, name)
		switch name {
		case "message_start":
			startModel = event.Message.Model
		case "content_block_delta":
			if event.Delta.Type != "text_delta" {
				t.Errorf("a delta of type %q", event.Delta.Type)
			}
			deltas = append(deltas, event.Delta.Text)
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	return names, startModel, deltas
}

func TestStreamIsTheEventFlowOfTheAPI(t *testing.T) {
	tests := []struct {
		name               string
		request            map[string]any
		fewest, most       int
		firstDelta, answer string
	}{
		{"sms", smsRequest(true), 8, 12, `{"body":"Merhaba`,
			`{"body":"Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor. Alışverişini tamamlarsan %30 indirim senin."}`},
		{"plan", planRequest(true), 2, 5, `{"rules":[{"kind":"event","event":"cart_add","negated":false,"days":30,"city":"","phrases":["Son 30 günde","sepetine`, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			names, startModel, deltas := readStream(t, post(t, serve(t)+"/v1/messages", test.request))
			want := []string{"message_start", "content_block_start", "ping"}
			for range deltas {
				want = append(want, "content_block_delta")
			}
			want = append(want, "content_block_stop", "message_delta", "message_stop")
			if !slices.Equal(names, want) {
				t.Errorf("events %v\nwant   %v", names, want)
			}
			if len(deltas) < test.fewest || len(deltas) > test.most {
				t.Errorf("%d deltas, want %d to %d: %q", len(deltas), test.fewest, test.most, deltas)
			}
			if len(deltas) > 0 && deltas[0] != test.firstDelta {
				t.Errorf("the first delta is %q, want %q", deltas[0], test.firstDelta)
			}
			if got := strings.Join(deltas, ""); test.answer != "" && got != test.answer {
				t.Errorf("the deltas add up to %s\nwant %s", got, test.answer)
			}
			if startModel != "some-model" {
				t.Errorf("message_start names the model %q, want the requested one", startModel)
			}
		})
	}
}

func TestEmailComesInMorePiecesThanSMS(t *testing.T) {
	request := smsRequest(true)
	request["system"] = "Channel: email"
	_, _, deltas := readStream(t, post(t, serve(t)+"/v1/messages", request))
	if len(deltas) <= 12 {
		t.Errorf("%d deltas, want more than the 12 of an SMS: %q", len(deltas), deltas)
	}
	if !strings.HasPrefix(strings.Join(deltas, ""), `{"subject":"`) {
		t.Errorf("the e-mail does not start with its subject: %q", deltas)
	}
}

func TestDelayIsWaitedBeforeEveryPiece(t *testing.T) {
	const delay = 5 * time.Millisecond
	server := httptest.NewServer(Handler{Delay: delay})
	defer server.Close()
	start := time.Now()
	_, _, deltas := readStream(t, post(t, server.URL+"/v1/messages", smsRequest(true)))
	if took, fewest := time.Since(start), time.Duration(len(deltas))*delay; took < fewest {
		t.Errorf("%d pieces took %v, want at least %v", len(deltas), took, fewest)
	}
}

func TestAnswerWithoutStreamIsOneMessage(t *testing.T) {
	response := post(t, serve(t)+"/v1/messages", planRequest(false))
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("status %d, Content-Type %q", response.StatusCode, response.Header.Get("Content-Type"))
	}
	var message struct {
		ID, Type, Role, Model string
		StopReason            string  `json:"stop_reason"`
		StopSequence          *string `json:"stop_sequence"`
		Content               []struct{ Type, Text string }
		Usage                 struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		}
	}
	if err := json.NewDecoder(response.Body).Decode(&message); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(message.ID, "msg_") || message.Type != "message" || message.Role != "assistant" ||
		message.Model != "some-model" || message.StopReason != "end_turn" || message.StopSequence != nil ||
		message.Usage.InputTokens < 1 || message.Usage.OutputTokens < 1 {
		t.Errorf("not a finished message of the API: %+v", message)
	}
	if len(message.Content) != 1 || message.Content[0].Type != "text" {
		t.Fatalf("content %+v, want one text block", message.Content)
	}
	var plan llm.Plan
	if err := json.Unmarshal([]byte(message.Content[0].Text), &plan); err != nil {
		t.Fatal(err)
	}
	if want := samplePlan(); !reflect.DeepEqual(plan, want) {
		t.Errorf("got  %+v\nwant %+v", plan, want)
	}
}

func TestEmptyPlanKeepsEveryKeyAndEmptyLists(t *testing.T) {
	request := planRequest(false)
	request["messages"] = []any{map[string]string{"role": "user", "content": "<brief>\ngönder\n</brief>"}}
	var message struct{ Content []struct{ Text string } }
	if err := json.NewDecoder(post(t, serve(t)+"/v1/messages", request).Body).Decode(&message); err != nil || len(message.Content) != 1 {
		t.Fatalf("%v, content %+v", err, message.Content)
	}
	if got, want := message.Content[0].Text, `{"rules":[],"questions":[]}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestErrorsHaveTheShapeOfTheAPI(t *testing.T) {
	without := func(key string) map[string]any {
		request := smsRequest(true)
		delete(request, key)
		return request
	}
	change := func(key string, value any) map[string]any {
		request := smsRequest(true)
		request[key] = value
		return request
	}
	tests := []struct {
		name, method, path string
		body               any
		status             int
		kind               string
	}{
		{"a body that is not JSON", "POST", "/v1/messages", "Merhaba", 400, "invalid_request_error"},
		{"no model", "POST", "/v1/messages", without("model"), 400, "invalid_request_error"},
		{"no max_tokens", "POST", "/v1/messages", without("max_tokens"), 400, "invalid_request_error"},
		{"max_tokens of zero", "POST", "/v1/messages", change("max_tokens", 0), 400, "invalid_request_error"},
		{"no messages", "POST", "/v1/messages", change("messages", []any{}), 400, "invalid_request_error"},
		{"no brief", "POST", "/v1/messages", change("messages", []any{map[string]string{"role": "user", "content": "Merhaba"}}), 400, "invalid_request_error"},
		{"neither a format nor a channel", "POST", "/v1/messages", change("system", "Write something."), 400, "invalid_request_error"},
		{"a null format, which is no format", "POST", "/v1/messages", change("output_config", map[string]any{"format": nil, "effort": "low"}), 200, ""},
		{"an unknown field", "POST", "/v1/messages", change("thinking", map[string]string{"type": "adaptive"}), 200, ""},
		{"the wrong method", "GET", "/v1/messages", "", 405, "invalid_request_error"},
		{"an unknown path", "POST", "/v1/complete", smsRequest(true), 404, "not_found_error"},
		{"the root", "GET", "/", "", 404, "not_found_error"},
	}
	url := serve(t)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data, ok := test.body.(string)
			if !ok {
				encoded, _ := json.Marshal(test.body)
				data = string(encoded)
			}
			request, err := http.NewRequest(test.method, url+test.path, strings.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, _ := io.ReadAll(response.Body)
			if response.StatusCode != test.status {
				t.Fatalf("status %d, want %d: %s", response.StatusCode, test.status, body)
			}
			requestID := response.Header.Get("request-id")
			if !strings.HasPrefix(requestID, "req_") {
				t.Errorf("the request-id header is %q", requestID)
			}
			if test.kind == "" {
				return
			}
			if got := response.Header.Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type %q, want application/json", got)
			}
			var failure struct {
				Type  string
				Error struct{ Type, Message string }
				ID    string `json:"request_id"`
			}
			decoder := json.NewDecoder(bytes.NewReader(body))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&failure); err != nil {
				t.Fatalf("%v in %s", err, body)
			}
			if failure.Type != "error" || failure.Error.Type != test.kind || failure.Error.Message == "" || failure.ID != requestID {
				t.Errorf("got %s", body)
			}
		})
	}
}

func TestHealthRoutesSayReady(t *testing.T) {
	url := serve(t)
	for _, path := range []string{"/healthz", "/readyz"} {
		response, err := http.Get(url + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != `{"status":"ready"}` {
			t.Errorf("%s: status %d, body %s", path, response.StatusCode, body)
		}
	}
}
