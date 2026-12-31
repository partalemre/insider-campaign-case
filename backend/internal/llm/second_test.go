package llm

import (
	"context"
	"strings"
	"testing"
)

// A second version is asked for with the rules of the first, after it, and a
// refused one goes back with its reasons. It is paid for as any request is.
func TestASecondVersionIsAskedForAfterTheFirst(t *testing.T) {
	client, bodies := served(t, streamed(`{"body":"Merhaba {{first_name}}, %10 indirim burada."}`, "end_turn"))
	var used []Usage
	client.After = func(_ context.Context, one Usage) { used = append(used, one) }
	second, _, err := client.Another(context.Background(), "sms", Asked{Brief: "Herkese %10 indirim.", Draft: Text{Body: "Kötü taslak"}, Feedback: "Keep the promise."},
		Text{Body: "Merhaba {{first_name}}, %10 indirim senin."})
	if err != nil || second.Body != "Merhaba {{first_name}}, %10 indirim burada." {
		t.Fatalf("%+v: %v", second, err)
	}
	at := -1
	for _, part := range []string{"Herkese %10 indirim.", "indirim senin.", "Write the second version.", "Kötü taslak", "Keep the promise."} {
		next := strings.Index((*bodies)[0], part)
		if next <= at {
			t.Errorf("%q stands at %d, after %d", part, next, at)
		}
		at = next
	}
	for _, says := range []string{"Channel: sms", `\nTask: second\n`, "nothing more"} {
		if !strings.Contains((*bodies)[0], says) {
			t.Errorf("the instruction does not say %q", says)
		}
	}
	if len(used) != 1 || used[0].What != "sms second" {
		t.Errorf("counted: %+v", used)
	}
	if _, _, err := client.Another(context.Background(), "email", Asked{Brief: "Duyur."}, Text{Subject: "a", Body: "b"}); err == nil {
		t.Error("an e-mail without a subject was taken")
	}
}
