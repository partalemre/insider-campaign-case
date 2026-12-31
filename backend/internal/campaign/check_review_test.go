package campaign_test

import (
	"strings"
	"testing"

	"campaign/internal/campaign"
	"campaign/internal/db"
)

// The limits of the Case, written out here and not read from the app: 160
// characters for an SMS as it is received, 80 for a subject.
func TestTheLimitsAreThoseOfTheCase(t *testing.T) {
	const news = "Herkese yeni sezonu duyur."
	plan := planned(t, news)
	long := func(letters int) string { return hello + strings.Repeat("a", letters) }
	name := "Abdurrahmangazi Ef" // 18, the room kept for a name
	for letters, want := range map[int]string{100: "", 101: "long"} {
		if got := len([]rune(campaign.Render(long(letters), name) + campaign.Footer(db.SMS))); got != 60+letters {
			t.Fatalf("the SMS of this test has %d characters, want %d", got, 60+letters)
		}
		if got := codes(campaign.Check(plan, news, db.SMS, "", long(letters))); got != want {
			t.Errorf("an SMS of %d characters: found %q, want %q", 60+letters, got, want)
		}
	}
	for letters, want := range map[int]string{80: "", 81: "long"} {
		if got := codes(campaign.Check(plan, news, db.Email, strings.Repeat("a", letters), hello+"yeni sezon geldi.")); got != want {
			t.Errorf("a subject of %d characters: found %q, want %q", letters, got, want)
		}
	}
	_, body, err := campaign.Sendable(plan, news, db.SMS, "", long(100), false, nil, name)
	if err != nil || len([]rune(body)) != 160 {
		t.Errorf("the message sent has %d characters, want 160: %v", len([]rune(body)), err)
	}
	if fitted := campaign.Fit(db.SMS, long(101), name) + campaign.Footer(db.SMS); len([]rune(fitted)) > 160 {
		t.Errorf("a name brought the message to %d characters", len([]rune(fitted)))
	}
}
