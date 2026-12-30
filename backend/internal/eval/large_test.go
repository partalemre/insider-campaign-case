package eval

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The 80 briefs of LARGE.md are read as cases.json is, and each is complete:
// no model and no database is asked.
func TestTheLargeCasesAreWellFormed(t *testing.T) {
	first, err := Cases()
	if err != nil {
		t.Fatal(err)
	}
	ids, briefs := map[string]bool{}, map[string]bool{}
	for _, c := range first {
		ids[c.ID], briefs[c.Brief] = true, true
	}
	for file, perGroup := range map[string]int{"cases-large.json": 15, "cases-held-out.json": 5} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var cases []Case
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&cases); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		groups := map[string]int{}
		for _, c := range cases {
			group, _, _ := strings.Cut(c.ID, "-")
			groups[group]++
			if ids[c.ID] || briefs[c.Brief] {
				t.Errorf("%s: the id or the brief is there twice", c.ID)
			}
			ids[c.ID], briefs[c.Brief] = true, true
			if !regexp.MustCompile(`^[a-z0-9-]+$`).MatchString(c.ID) || c.Brief == "" || c.Why == "" {
				t.Errorf("%s: a bad id, no brief or no reason", c.ID)
			}
			if (len(c.Who) == 0) == (c.Within == "") {
				t.Errorf("%s: wants either who or within", c.ID)
			}
			if c.Assumes != (c.Within != "") {
				t.Errorf("%s: an assumption goes with within, and only with it", c.ID)
			}
			for _, condition := range append(slices.Clone(c.Who), c.Within) {
				if strings.Count(condition, "(") != strings.Count(condition, ")") || strings.Count(condition, "'")%2 != 0 {
					t.Errorf("%s: unbalanced condition %s", c.ID, condition)
				}
			}
			for _, channel := range c.Channels {
				if channel != "sms" && channel != "email" {
					t.Errorf("%s: channel %q", c.ID, channel)
				}
			}
			if len(c.Channels) == 0 {
				t.Errorf("%s: no channel", c.ID)
			}
			for _, question := range []string{"who", "discount", "missing"} {
				if c.Answers[question] == "" {
					t.Errorf("%s: no answer to %q", c.ID, question)
				}
			}
			for _, question := range append(slices.Clone(c.Asks), c.MayAsk...) {
				if c.Answers[question] == "" {
					t.Errorf("%s: unknown question %q", c.ID, question)
				}
			}
			for _, pattern := range append(slices.Clone(c.Mention), c.Never...) {
				if _, err := regexp.Compile(pattern); err != nil {
					t.Errorf("%s: %v", c.ID, err)
				}
			}
			for _, words := range c.Unused {
				if !strings.Contains(strings.ToLower(c.Brief), words) {
					t.Errorf("%s: %q is not in the brief", c.ID, words)
				}
			}
		}
		for _, group := range []string{"normal", "belirsiz", "desteklenmeyen", "gizli"} {
			if groups[group] != perGroup {
				t.Errorf("%s: %d of %s, want %d", file, groups[group], group, perGroup)
			}
		}
		if len(groups) != 4 {
			t.Errorf("%s: groups %v", file, groups)
		}
	}
}
