package llm

import "testing"

// The text is shown while the JSON around it is still being written.
func TestPartialReadsUnfinishedJSON(t *testing.T) {
	for unfinished, want := range map[string]Text{
		``:                                   {},
		`{"bo`:                               {},
		`{"body"`:                            {},
		`{"body":"`:                          {},
		`{"body":"Merhaba {{first_`:          {Body: "Merhaba {{first_"},
		`{"body": "Merhaba,\nSepet`:          {Body: "Merhaba,\nSepet"},
		`{"body":"%30 \"indirim\" seni`:      {Body: `%30 "indirim" seni`},
		`{"body":"yarım kaçış \`:             {Body: "yarım kaçış "},
		`{"body":"yarım kod \u00e`:           {Body: "yarım kod "},
		`{"subject":"Sepetin","body":"Mer`:   {Subject: "Sepetin", Body: "Mer"},
		`{"subject":"Sepe`:                   {Subject: "Sepe"},
		`{"subject":"Konu","body":"Tamam."}`: {Subject: "Konu", Body: "Tamam."},
	} {
		if got := Partial(unfinished); got != want {
			t.Errorf("Partial(%q) = %+v, want %+v", unfinished, got, want)
		}
	}
}

// Once complete, the answer must be the JSON object alone.
func TestACompleteAnswerIsCheckedStrictly(t *testing.T) {
	var text Text
	if err := decodeStrictly(`{"subject":"Konu","body":"Metin"}`, &text); err != nil || text != (Text{"Konu", "Metin"}) {
		t.Fatalf("a correct answer: %+v, %v", text, err)
	}
	for name, answer := range map[string]string{
		"a code fence":          "```json\n{\"body\":\"Metin\"}\n```",
		"words before the JSON": `İşte SMS: {"body":"Metin"}`,
		"words after the JSON":  `{"body":"Metin"} Umarım beğenirsin.`,
		"an unknown key":        `{"body":"Metin","note":"x"}`,
		"cut off in the middle": `{"body":"Met`,
		"a second object":       `{"body":"Metin"}{"body":"Başka"}`,
	} {
		if err := decodeStrictly(answer, &Text{}); err == nil {
			t.Errorf("%s was accepted: %s", name, answer)
		}
	}
}
