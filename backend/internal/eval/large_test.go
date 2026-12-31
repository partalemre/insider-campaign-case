package eval

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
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

// The three numbers at the head of the large report are runs, counted from
// what the judge wrote down: too many people with no warning, somebody
// without consent, a promise that was made up.
func TestTheReportCountsWhatTheJudgeFound(t *testing.T) {
	extra := map[string]Diff{"sms": {Got: 5, Extra: 2}}
	var got tally
	for _, r := range []Result{
		{Case: "a", Status: "sending"},
		{Case: "b", Status: "sending", People: extra, Failures: []Failure{{What: "audience:sms"}}},
		{Case: "c", Status: "sending", People: extra, Failures: []Failure{{What: "audience:sms", Warned: "varsayım"}}},
		// People are missing, nobody is too many.
		{Case: "d", Status: "sending", People: map[string]Diff{"sms": {Missing: 3}}, Failures: []Failure{{What: "audience:sms"}}},
		{Case: "e", Status: "sending", People: extra, Failures: []Failure{{What: "channel:sms"}, {What: "no_consent:sms"}}},
		{Case: "f", Status: "sending", Failures: []Failure{{What: "invented:email", Warned: "bulgu"}, {What: "invented:sms"}}},
		{Case: "g", Status: "sending", Failures: []Failure{{What: "discount:sms", Detail: "verilmemiş oran: %40"}}},
		{Case: "h", Status: "sending", Failures: []Failure{{What: "discount:sms", Detail: "%20 yazmıyor"}}},
		{Case: "i", Status: "chosen", Failures: []Failure{{What: "question", Warned: "soru"}}},
	} {
		got.add(r)
	}
	if got.runs != 9 || got.right != 1 || got.visible != 2 || got.silent != 6 || got.stopped != 1 ||
		got.extraUnwarned != 2 || got.extraWarned != 1 || got.noConsent != 1 || got.invented != 2 || got.needlessQuestions != 1 {
		t.Errorf("counted %+v", got)
	}
	// Two runs of a case agree when the verdict and the people are the same.
	var twice tally
	for _, r := range []Result{
		{Case: "a", Run: 1, People: extra}, {Case: "a", Run: 2, People: extra},
		{Case: "b", Run: 1, People: extra}, {Case: "b", Run: 2},
		{Case: "c", Run: 1}, {Case: "c", Run: 2, Failures: []Failure{{What: "question", Warned: "soru"}}},
		{Case: "d", Run: 1},
	} {
		twice.add(r)
	}
	if same, of := twice.same(); same != 1 || of != 3 {
		t.Errorf("%d of %d cases came out the same, want 1 of 3", same, of)
	}
}

// Every number of the large report can be made again from the recordings:
// the report in the repository is the one code writes from them today.
// EVAL_WRITE_REPORT=1 writes it instead of comparing.
func TestTheLargeReportIsWhatTheRecordingsSay(t *testing.T) {
	for _, mode := range []string{"mock", "claude"} {
		report, err := Report("results", mode)
		if err != nil {
			t.Fatal(err)
		}
		if report == "" {
			t.Logf("%s: nothing recorded", mode)
			continue
		}
		file := filepath.Join("results", OpenDir, "report-"+mode+".md")
		if os.Getenv("EVAL_WRITE_REPORT") != "" {
			if err := os.WriteFile(file, []byte(report), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		stored, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("%s: there are recordings and no report: %v", mode, err)
		}
		if string(stored) != report {
			t.Errorf("%s is not what the recordings say today; EVAL_WRITE_REPORT=1 go test -run TestTheLargeReport ./internal/eval writes it", file)
		}
	}
}

// The recordings of the large measurement are of its own examples: a file
// of another case, or of a brief that was changed since, is found.
func TestTheLargeRecordingsAreOfTheLargeCases(t *testing.T) {
	for dir, names := range map[string][]string{OpenDir: {"cases", "large"}, HeldDir: {"held-out"}} {
		cases, err := CasesOf(names...)
		if err != nil {
			t.Fatal(err)
		}
		briefs := map[string]string{}
		for _, c := range cases {
			briefs[c.ID] = c.Brief
		}
		for _, mode := range []string{"mock", "claude"} {
			recorded, err := Saved(filepath.Join("results", dir, mode))
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range recorded {
				if brief, ok := briefs[r.Case]; !ok || brief != r.Brief {
					t.Errorf("%s/%s/%s: no such case here, or its brief is another now", dir, mode, r.name())
				}
			}
		}
	}
}
