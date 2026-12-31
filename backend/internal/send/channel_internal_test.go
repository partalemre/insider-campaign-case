package send

import (
	"net/http"
	"testing"
	"time"
)

// What a result makes of a channel. The settings are those the app runs
// with: three failures in a row, a first pause of a second, half a minute at
// the most.
func TestWhatAResultMakesOfAChannel(t *testing.T) {
	w := New(nil, "")
	works := health{epoch: 7}
	failing := health{epoch: 7, failures: 2}
	closed := health{epoch: 7, pauses: 3, reason: down, detail: "before"}

	for _, c := range []struct {
		name    string
		before  health
		event   event
		late    bool // the request left before the last pause began
		want    health
		pause   time.Duration
		reopens bool
	}{
		{name: "a good answer ends a row of failures", before: failing, want: works, reopens: true},
		{name: "a good answer opens a closed channel", before: closed, want: works, reopens: true},

		{name: "the first failure closes nothing", before: works, event: event{kind: down, detail: "500"},
			want: health{epoch: 7, failures: 1}},
		{name: "the third in a row does", before: failing, event: event{kind: down, detail: "500"},
			want: health{epoch: 8, pauses: 1, reason: down, detail: "500"}, pause: time.Second},
		{name: "one failure keeps a closed channel closed, for longer", before: closed, event: event{kind: down, detail: "500"},
			want: health{epoch: 8, pauses: 4, reason: down, detail: "500"}, pause: 8 * time.Second},

		{name: "asked to wait: that long", before: works, event: event{kind: asked, wait: 90 * time.Second, detail: "429"},
			want: health{epoch: 8, pauses: 1, reason: asked, detail: "429"}, pause: 90 * time.Second},
		{name: "asked to wait longer than our own longest pause: that long", before: closed, event: event{kind: asked, wait: longestWait},
			want: health{epoch: 8, pauses: 4, reason: asked}, pause: longestWait},
		{name: "asked to wait, not how long: a pause of our own", before: works, event: event{kind: asked},
			want: health{epoch: 8, pauses: 1, reason: asked}, pause: time.Second},

		{name: "refused: closed at once", before: works, event: event{kind: refused, detail: "401"},
			want: health{epoch: 8, pauses: 1, reason: refused, detail: "401"}, pause: time.Second},
		{name: "refused again: twice as long", before: health{epoch: 7, pauses: 1, reason: refused}, event: event{kind: refused},
			want: health{epoch: 8, pauses: 2, reason: refused}, pause: 2 * time.Second},
		{name: "a wait that cannot be followed: closed at once", before: works, event: event{kind: retryAfter, detail: "soon"},
			want: health{epoch: 8, pauses: 1, reason: retryAfter, detail: "soon"}, pause: time.Second},

		{name: "the fifth pause is the last that doubles", before: health{pauses: 4, reason: down}, event: event{kind: down},
			want: health{epoch: 1, pauses: 5, reason: down}, pause: 16 * time.Second},
		{name: "the sixth is the longest", before: health{pauses: 5, reason: down}, event: event{kind: down},
			want: health{epoch: 1, pauses: 6, reason: down}, pause: 30 * time.Second},
		{name: "and it stays so for days", before: health{pauses: 10_000, reason: down}, event: event{kind: down},
			want: health{epoch: 1, pauses: 10_001, reason: down}, pause: 30 * time.Second},

		{name: "a good answer from before the pause opens nothing", before: closed, late: true, want: closed},
		{name: "a failure from before the pause does not lengthen it", before: closed, late: true, event: event{kind: down}, want: closed},
		{name: "nor does a refusal", before: closed, late: true, event: event{kind: refused}, want: closed},
		{name: "nor a wait that cannot be followed", before: closed, late: true, event: event{kind: retryAfter}, want: closed},
		{name: "a wait asked for before the pause is kept, and is no new pause", before: closed, late: true,
			event: event{kind: asked, wait: time.Hour}, want: closed, pause: time.Hour},
		{name: "a failure from before the pause does not count in an open channel", before: failing, late: true, event: event{kind: down}, want: failing},
		{name: "a wait asked for before a pause that is over closes the channel again, like any other", before: failing, late: true,
			event: event{kind: asked, wait: time.Hour, detail: "429"}, want: health{epoch: 8, pauses: 1, reason: asked, detail: "429"}, pause: time.Hour},
		{name: "asked to wait before the pause, not how long: nothing to keep", before: works, late: true, event: event{kind: asked}, want: works},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, pause, opens := w.after(c.before, c.event, !c.late)
			if got != c.want || pause != c.pause || opens != c.reopens {
				t.Errorf("got  %+v, pause %v, opens %v\nwant %+v, pause %v, opens %v", got, pause, opens, c.want, c.pause, c.reopens)
			}
		})
	}
}

func TestHowARetryAfterIsRead(t *testing.T) {
	ours := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	theirs := ours.Add(-365 * 24 * time.Hour) // the provider's clock is a year behind
	date := func(at time.Time) string { return at.Format(http.TimeFormat) }

	for _, c := range []struct {
		name, value, date string
		wait              time.Duration
		given, ok         bool
	}{
		{name: "no header"},
		{name: "an empty one", value: "  "},
		{name: "seconds", value: "120", wait: 2 * time.Minute, given: true, ok: true},
		{name: "no wait", value: "0", given: true, ok: true},
		{name: "fifteen minutes", value: "900", wait: 15 * time.Minute, given: true, ok: true},
		{name: "a second more than fifteen minutes", value: "901", given: true},
		{name: "a number that fits nowhere", value: "99999999999999999999999", given: true},
		{name: "a negative number", value: "-5", given: true},
		{name: "a broken number", value: "1.5", given: true},
		{name: "a word", value: "soon", given: true},
		{name: "a date, counted from the provider's clock", value: date(theirs.Add(time.Minute)), date: date(theirs), wait: time.Minute, given: true, ok: true},
		{name: "a date with no Date beside it, counted from ours", value: date(ours.Add(time.Minute)), wait: time.Minute, given: true, ok: true},
		{name: "a date with a broken Date beside it", value: date(ours.Add(time.Minute)), date: "today", wait: time.Minute, given: true, ok: true},
		{name: "a date that is over", value: date(ours.Add(-time.Minute)), date: date(ours), given: true, ok: true},
		{name: "a date fifteen minutes ahead", value: date(ours.Add(15 * time.Minute)), date: date(ours), wait: 15 * time.Minute, given: true, ok: true},
		{name: "a date fifteen minutes and a second ahead", value: date(ours.Add(15*time.Minute + time.Second)), date: date(ours), given: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			header := http.Header{}
			if c.value != "" {
				header.Set("Retry-After", c.value)
			}
			if c.date != "" {
				header.Set("Date", c.date)
			}
			wait, given, ok := waitAsked(header, ours)
			// A wait that is not followed has no length that matters.
			if given != c.given || ok != c.ok || ok && wait != c.wait {
				t.Errorf("got %v, given %v, ok %v; want %v, %v, %v", wait, given, ok, c.wait, c.given, c.ok)
			}
		})
	}
}
