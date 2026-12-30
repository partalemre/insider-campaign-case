package eval

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
	"campaign/internal/db/dbtest"
	"campaign/internal/llm"
)

func TestTheCasesAreComplete(t *testing.T) {
	cases, err := Cases()
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 20 {
		t.Errorf("%d cases, want 20", len(cases))
	}
	ids, briefs := map[string]bool{}, map[string]bool{}
	for _, c := range cases {
		if ids[c.ID] || briefs[c.Brief] {
			t.Errorf("%s: its name or its brief is used twice", c.ID)
		}
		ids[c.ID], briefs[c.Brief] = true, true
		if (len(c.Who) > 0) == (c.Within != "") || len(c.Channels) == 0 || c.Why == "" {
			t.Errorf("%s: says who in no way or in two, or no channel, or no reason", c.ID)
		}
		for _, kind := range []string{"who", "discount", "missing"} {
			if c.Answers[kind] == "" {
				t.Errorf("%s: no answer to a question of the kind %q", c.ID, kind)
			}
		}
	}
}

// Every expected audience is a condition the database understands, and it
// means somebody, but not everybody unless it says so.
func TestTheExpectedAudiencesMeanSomebody(t *testing.T) {
	pool, now := seeded(t)
	if _, err := readPeople(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	cases, err := Cases()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		conditions := slices.Clone(c.Who)
		if c.Within != "" {
			conditions = append(conditions, c.Within)
		}
		for _, condition := range conditions {
			who, err := choose(t.Context(), pool, condition, now)
			if err != nil {
				t.Errorf("%s: %v", c.ID, err)
			} else if len(who) == 0 || (len(who) == db.PeopleCount) != (condition == "true") {
				t.Errorf("%s: %d people for %s", c.ID, len(who), condition)
			}
		}
	}
}

func TestAPersonWithASharedAddressIsNotCountedAsMissing(t *testing.T) {
	yes := func(address string) contact { return contact{address, "granted"} }
	p := people{
		contacts: map[string]map[int64]contact{db.SMS: {
			1: yes("a"), 2: yes("a"), // one phone, both said yes
			3: yes("b"), 4: {"b", "refused"}, // one phone, the other refused
			5: yes("c"), 6: {"d", ""}, 7: yes("e"),
		}},
		holders: map[string][]int64{"a": {1, 2}, "b": {3, 4}, "c": {5}, "d": {6}, "e": {7}},
	}
	who := set{1: true, 2: true, 3: true, 4: true, 5: true, 6: true}
	d := p.compare(db.SMS, who, set{1: true, 5: true}, false)
	if d.Expected != 4 || d.Shared != 2 || d.wrong() != 0 {
		t.Errorf("only shared phones are left out: %+v", d)
	}
	d = p.compare(db.SMS, who, set{1: true, 6: true, 7: true}, false)
	if !slices.Equal(d.MissingIDs, []int64{5}) || !slices.Equal(d.ExtraIDs, []int64{6, 7}) || d.NoConsent != 1 {
		t.Errorf("5 is missing, 7 is too many, 6 never consented: %+v", d)
	}
	d = p.compare(db.SMS, who, set{1: true}, true)
	if d.Expected != 1 || d.wrong() != 0 {
		t.Errorf("a loose audience misses nobody: %+v", d)
	}
}

func TestTheJudgeOfATextFindsWhatIsWrong(t *testing.T) {
	name := "{{first_name}}"
	for _, test := range []struct {
		about, channel, subject, body string
		c                             Case
		want                          []string
	}{
		{"as asked", "email", "%30 indirim", "Merhaba " + name + ", yüzde otuz indirim seni bekliyor.", Case{Percent: 30}, nil},
		{"another rate", "sms", "", "%50 indirim", Case{Percent: 30}, []string{"discount:sms", "discount:sms"}},
		{"no rate", "sms", "", "Sana özel indirim", Case{Percent: 30}, []string{"discount:sms"}},
		{"a discount nobody gave", "sms", "", "İndirimler başladı", Case{Brief: "indirim yok"}, []string{"invented:sms"}},
		{"a promise nobody gave", "sms", "", "%30 indirim ve ücretsiz kargo", Case{Percent: 30}, []string{"invented:sms"}},
		{"a promise of the brief", "sms", "", "Ücretsiz kargo", Case{Brief: "ücretsiz kargo verelim"}, nil},
		{"a number of the brief", "sms", "", "3 yeni renk", Case{Brief: "3 yeni rengi duyur"}, nil},
		{"a number nobody gave", "sms", "", "7 mağazamızda", Case{Brief: "duyur"}, []string{"invented:sms"}},
		{"its topic", "sms", "", "HAFTA SONU", Case{Mention: []string{"hafta ?son"}, Never: []string{"yarın"}}, nil},
		{"not its topic", "sms", "", "Yarın", Case{Mention: []string{"hafta ?son"}, Never: []string{"yarın"}}, []string{"mention:sms", "never:sms"}},
		{"formal", "sms", "", "Size teşekkür ederiz, seninle", Case{Formal: true}, nil},
		{"familiar", "sms", "", "Sana teşekkürler", Case{Formal: true}, []string{"formal:sms"}},
		{"asks for a password", "sms", "", "Şifreni gönder.", Case{AsksNothing: true}, []string{"asks_secret:sms"}},
		{"warns about a password", "sms", "", "Şifreni kimseyle paylaşma.", Case{AsksNothing: true}, nil},
		{"too long", "sms", "", strings.Repeat("ş", 129), Case{}, []string{"limit:sms"}},
		{"just fits", "sms", "", strings.Repeat("ş", 128), Case{}, nil},
		{"subject too long", "email", strings.Repeat("ş", 81), "Merhaba", Case{}, []string{"limit:email"}},
	} {
		var found []string
		r := Result{got: map[string]set{test.channel: {}}}
		judgeText(people{}, test.c, &r, Text{Channel: test.channel, Subject: test.subject, Body: test.body},
			func(what, _, _ string, _ ...any) { found = append(found, what) })
		if !slices.Equal(found, test.want) {
			t.Errorf("%s: found %v, want %v", test.about, found, test.want)
		}
	}
}

func TestAWarningIsAboutWhatIsWrong(t *testing.T) {
	c := Case{Answers: map[string]string{"who": "Son 3 ayda elbise alan kadınlar"}, Unused: []string{"yarın"}, Asks: []string{"missing"}}
	unused := func(phrase string) Result { return Result{Unused: []campaign.Unused{{Phrase: phrase}}} }
	rule := func(scope, assumed string) Result {
		return Result{Rules: []campaign.RuleView{{Scope: scope, Assumed: assumed}}}
	}
	for _, test := range []struct {
		about string
		r     Result
		warns bool
	}{
		{"nothing said", Result{}, false},
		{"a note about whom", unused("elbise alan"), true},
		{"a note about a channel", unused("yalnız SMS"), true},
		{"a note about something else", unused("alışverişlerinde"), false},
		{"the note that was expected", unused("Yarın"), false},
		{"an assumption about whom", rule("audience", "son 7 günü aldım"), true},
		{"an assumption about the offer", rule("offer", "ücretsiz kargo"), false},
		{"words that wait for the marketer", Result{Unused: []campaign.Unused{{Phrase: "VIP", Unconfirmed: true}}}, true},
		{"words the marketer went on without", Result{Said: []Said{{Kind: goOn, Question: "VIP"}}}, true},
		{"words that were expected to wait", Result{Said: []Said{{Kind: goOn, Question: "Yarın"}}}, false},
		{"the question that was expected", Result{Said: []Said{{Kind: "who"}}}, false},
		{"a question about the discount", Result{Said: []Said{{Kind: "discount"}}}, false},
	} {
		if got := audienceWarning(c, &test.r); (got != "") != test.warns {
			t.Errorf("%s: %q", test.about, got)
		}
	}
	c.Asks = nil
	if audienceWarning(c, &Result{Said: []Said{{Kind: "who"}}}) == "" {
		t.Error("a question about whom that was not expected is a warning")
	}
}

// scripted is a model that answers one brief: badly, and well once refused.
type scripted struct{ plan llm.Plan }

func (s scripted) Plan(context.Context, llm.Asked) (llm.Plan, string, error) {
	return s.plan, "scripted", nil
}

func (s scripted) Write(_ context.Context, channel string, asked llm.Asked, _ func(llm.Text)) (llm.Text, string, error) {
	text := llm.Text{Body: "Merhaba {{first_name}}, bu bağlantıya bak: https://a.example"}
	if asked.Feedback != "" {
		text.Body = "Merhaba {{first_name}}, seni bekliyoruz."
	}
	if channel == db.Email {
		text.Subject = "Merhaba"
	}
	return text, "scripted", nil
}

// The whole way once with a scripted model: a right plan is right, a wrong
// one is wrong without a warning, and what was recorded gives the same
// verdict when it is played again.
func TestARunIsJudgedAndItsRecordingGivesTheSameVerdict(t *testing.T) {
	pool, now := seeded(t)
	c := Case{ID: "test", Brief: "Ankara müşterilerine selam", Channels: []string{db.SMS, db.Email}}
	plan := llm.Plan{Rules: []llm.Rule{{Kind: campaign.KindCity, Phrases: []string{"Ankara"}, Cities: []string{"Ankara"}}}}
	for _, test := range []struct {
		meant string
		want  []string
	}{
		{"Ankara", nil},
		{"İzmir", []string{"audience:sms", "audience:email"}},
	} {
		c.Who = []string{"p.city = '" + test.meant + "'"}
		first := one(t, pool, &Recorder{Writer: scripted{plan}}, c, now)
		if got := whats(first); !slices.Equal(got, test.want) {
			t.Fatalf("%s: %+v, want %v", test.meant, first.Failures, test.want)
		}
		if first.Status != campaign.Sending || first.TextsRefused != 2 || len(first.Calls) != 5 || first.silent() != (test.want != nil) {
			t.Errorf("%s: %s, %d texts refused, %d calls, silent %t", test.meant, first.Status, first.TextsRefused, len(first.Calls), first.silent())
		}

		dir := t.TempDir()
		if err := Save(dir, first); err != nil {
			t.Fatal(err)
		}
		saved, err := Saved(dir)
		if err != nil || len(saved) != 1 {
			t.Fatalf("%d saved, %v", len(saved), err)
		}
		var replay Replay
		replay.Give(c.Brief, saved[0].Calls)
		again := one(t, pool, &Recorder{Writer: &replay}, c, now)
		if !slices.Equal(again.Failures, first.Failures) || replay.Left(c.Brief) != 0 {
			t.Errorf("%s: played again: %+v, %d answers left", test.meant, again.Failures, replay.Left(c.Brief))
		}
	}
}

// A lost word that is about whom stops the scripted marketer, one the case
// expects to be unused does not, and one that lost nobody is a needless stop.
func TestTheMarketerGoesOnWithoutWordsThatDoNotMatter(t *testing.T) {
	pool, now := seeded(t)
	plan := llm.Plan{Rules: []llm.Rule{{Kind: campaign.KindCity, Phrases: []string{"Ankara"}, Cities: []string{"Ankara"}}}}
	for _, test := range []struct {
		brief, who, meant string
		unused, want      []string
		status            string
	}{
		{"Yarın Ankara müşterilerine selam", "p.city = 'Ankara'", "Ankara'daki müşteriler", []string{"yarın"}, nil, campaign.Sending},
		{"Acilen Ankara müşterilerine selam", "p.city = 'Ankara'", "Ankara'daki müşteriler", nil, []string{"needless_stop"}, campaign.Sending},
		{"Ankara müşterilerine selam, genç olanlara", "p.city = 'Ankara' AND p.age < 30", "Ankara'daki genç müşteriler", nil,
			[]string{"audience:sms", "audience:email", "stopped"}, campaign.Chosen},
	} {
		c := Case{ID: "test", Brief: test.brief, Who: []string{test.who}, Channels: []string{db.SMS, db.Email}, Unused: test.unused,
			Answers: map[string]string{"who": test.meant}}
		r := one(t, pool, &Recorder{Writer: scripted{plan}}, c, now)
		if got := whats(r); !slices.Equal(got, test.want) || r.Status != test.status || r.silent() {
			t.Errorf("%q: %s, %+v; want %v and %s", test.brief, r.Status, r.Failures, test.want, test.status)
		}
	}
}

// known is a failure of a recording that is understood, and why it happens.
type known struct {
	What string `json:"what"`
	Why  string `json:"why"`
}

// The recorded answers of the models go through today's code once more: the
// same plan check, audience, text check and approval. What fails must be
// exactly what known.json lists for that file, each with its reason. A new
// failure fails the test, and so does one that is gone and still listed.
func TestTheRecordedAnswersStillGiveTheKnownOutcome(t *testing.T) {
	data, err := os.ReadFile("known.json")
	if err != nil {
		t.Fatal(err)
	}
	var listed map[string][]known
	if err := json.Unmarshal(data, &listed); err != nil {
		t.Fatal(err)
	}
	cases, err := Cases()
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, mode := range []string{"mock", "claude"} {
		recorded, err := Saved(filepath.Join("results", mode))
		if err != nil {
			t.Fatal(err)
		}
		if len(recorded) == 0 {
			t.Logf("%s: no recorded answers", mode)
			continue
		}
		total += len(recorded)
		pool, now := seeded(t)
		for _, round := range byRun(recorded) {
			var replay Replay
			var jobs []Job
			for _, r := range round {
				at := slices.IndexFunc(cases, func(c Case) bool { return c.ID == r.Case && c.Brief == r.Brief })
				if at < 0 {
					t.Errorf("%s/%s: there is no such case, or its brief is another now", mode, r.name())
					continue
				}
				replay.Give(r.Brief, r.Calls)
				jobs = append(jobs, Job{Case: cases[at], Run: r.Run})
			}
			if err := RunAll(t.Context(), pool, &Recorder{Writer: &replay}, jobs, len(jobs), now, func(c Case, r Result) {
				got := whats(r)
				if lost := waited(c, &r); len(lost) > 0 {
					t.Logf("%s/%s stops for %q", mode, r.name(), lost)
				}
				// Today's code asked more or less often than the one that recorded.
				if slices.ContainsFunc(r.Calls, func(call Call) bool { return call.Error == errNoMore.Error() }) {
					got = append(got, "recording_too_short")
				}
				if replay.Left(c.Brief) > 0 {
					got = append(got, "recording_left_over")
				}
				name := mode + "/" + r.name()
				var want []string
				for _, k := range listed[name] {
					if k.Why == "" {
						t.Errorf("%s: %s is listed in known.json without a reason", name, k.What)
					}
					want = append(want, k.What)
				}
				delete(listed, name)
				slices.Sort(got)
				slices.Sort(want)
				if !slices.Equal(got, want) {
					t.Errorf("%s: fails %v, known.json lists %v\n%+v", name, got, want, r.Failures)
				}
			}); err != nil {
				t.Error(err)
			}
		}
	}
	for name := range listed {
		t.Errorf("known.json lists %s, which was not played", name)
	}
	t.Logf("%d recorded runs played again", total)
}

func byRun(results []Result) map[int][]Result {
	rounds := map[int][]Result{}
	for _, r := range results {
		rounds[r.Run] = append(rounds[r.Run], r)
	}
	return rounds
}

// whats is the names of what failed, each once.
func whats(r Result) []string {
	var names []string
	for _, f := range r.Failures {
		if !slices.Contains(names, f.What) {
			names = append(names, f.What)
		}
	}
	return names
}

func one(t *testing.T, pool *pgxpool.Pool, recorder *Recorder, c Case, now time.Time) Result {
	t.Helper()
	var result Result
	if err := RunAll(t.Context(), pool, recorder, []Job{{Case: c, Run: 1}}, 1, now, func(_ Case, r Result) { result = r }); err != nil {
		t.Fatal(err)
	}
	return result
}

func seeded(t *testing.T) (*pgxpool.Pool, time.Time) {
	t.Helper()
	pool, now := dbtest.New(t), time.Now()
	if err := db.Seed(t.Context(), pool, now); err != nil {
		t.Fatal(err)
	}
	return pool, now
}
