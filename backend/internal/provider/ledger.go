// Package provider is the mock SMS and e-mail provider. It is the independent
// witness of what the app really sent: every request it accepts goes to a
// file of its own, never to the app's database.
package provider

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Message is what the app asks the provider to send.
type Message struct {
	Channel string `json:"channel"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
	Tag     string `json:"tag"`
}

// Entry is one acceptance: one line of the ledger file.
type Entry struct {
	N   int    `json:"n"`
	Key string `json:"key"`
	Message
	AcceptedAt time.Time `json:"accepted_at"`
	// Came is how often the key has come. It changes, so it is not part of
	// the line: Entries fills it in.
	Came int `json:"-"`
}

// note is any other line of the ledger file: something that happened to a
// key and is not a message.
type note struct {
	Event string    `json:"event"`
	Key   string    `json:"key"`
	At    time.Time `json:"at"`
}

const (
	// repeated is the event of a key that came again after it was accepted.
	repeated = "repeated"
	// cancelled is the event of a key that must not be accepted any more.
	cancelled = "cancelled"
)

// ErrCancelled is the answer to a message whose key was cancelled.
var ErrCancelled = errors.New("this key was cancelled: it is not accepted any more")

// State is what the provider knows about a key.
type State struct {
	// State is "accepted", "cancelled" or "not_received".
	State string `json:"state"`
	// ID is the id the acceptance was answered with.
	ID string `json:"id,omitempty"`
}

// Counts sums up a set of entries. RepeatedKeys is how many keys came more
// than once.
type Counts struct {
	Accepted     int `json:"accepted"`
	SMS          int `json:"sms"`
	Email        int `json:"email"`
	Keys         int `json:"keys"`
	RepeatedKeys int `json:"repeated_keys"`
}

// Figures is Counts and what a second look at the ledger tells.
type Figures struct {
	Counts
	// Repeats is how many times a key came again, over all keys.
	Repeats int `json:"repeats"`
	// SecondMessages is how many messages went to an address that the same
	// campaign had already sent one to under another key.
	SecondMessages int     `json:"second_messages"`
	BusiestSecond  Busiest `json:"busiest_second"`
}

// Busiest has the busiest second of all messages and of each channel. They
// need not be the same second.
type Busiest struct {
	All   Second `json:"all"`
	SMS   Second `json:"sms"`
	Email Second `json:"email"`
}

// Second is the one second in which the most messages were accepted. It
// starts at any moment and not at a full second of the clock: a hundred
// messages at the end of one and a hundred at the start of the next are two
// hundred within a second.
type Second struct {
	Accepted int       `json:"accepted"`
	From     time.Time `json:"from,omitzero"`
}

// TagFigures is the Figures of the entries that carry one tag, which is the
// number of the campaign.
type TagFigures struct {
	Tag string `json:"tag"`
	Figures
}

// RepeatedKey is a key that came more than once.
type RepeatedKey struct {
	Key  string `json:"key"`
	Tag  string `json:"tag"`
	Came int    `json:"came"`
}

// Ledger owns the ledger file. Lines are only ever added to it.
type Ledger struct {
	mu      sync.Mutex
	file    *os.File
	size    int64
	entries []Entry
	first   map[string]Entry // the acceptance of each key
	came    map[string]int   // how often each accepted key has come
	barred  map[string]bool  // the cancelled keys
}

// Open reads the ledger file at path, creating it when it is missing, so the
// counts are the same after a restart.
func Open(path string) (*Ledger, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	// Every acceptance is written with its newline before it is answered, so
	// bytes after the last newline are a line the process died in the middle
	// of and nobody was told about. They are cut off: the next line would
	// otherwise be glued to them and lost on the following start.
	good := bytes.LastIndexByte(data, '\n') + 1
	if good < len(data) {
		log.Printf("ledger %s: dropping a half-written last line of %d bytes", path, len(data)-good)
		if err := os.Truncate(path, int64(good)); err != nil {
			return nil, err
		}
	}
	// Not nil, so an empty ledger is sent as [] and not as null.
	l := &Ledger{size: int64(good), entries: []Entry{}, first: map[string]Entry{}, came: map[string]int{}, barred: map[string]bool{}}
	read := 0
	for line := range bytes.Lines(data[:good]) {
		read++
		var e struct {
			Event string `json:"event"`
			Entry
		}
		// A complete line that cannot be read means the file was changed by
		// something else. Skipping it would make the witness lie.
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, fmt.Errorf("ledger %s, line %d: %w", path, read, err)
		}
		switch e.Event {
		case "":
			// An older version accepted a repeated key as one more message.
			// Those lines stay what they were: messages it accepted.
			l.add(e.Entry)
		case repeated:
			l.came[e.Key]++
		case cancelled:
			l.barred[e.Key] = true
		default:
			return nil, fmt.Errorf("ledger %s, line %d: unknown event %q", path, read, e.Event)
		}
	}
	l.file, err = os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return l, nil
}

// Close closes the ledger file.
func (l *Ledger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.file.Close()
}

// Accept writes one line for the message and returns it. A key that was
// accepted before is not a second message: that it came again is written
// down, and the first acceptance is returned.
func (l *Ledger) Accept(key string, m Message) (Entry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now().UTC()
	if first, ok := l.first[key]; ok {
		if err := l.write(note{repeated, key, now}); err != nil {
			return Entry{}, err
		}
		l.came[key]++
		return first, nil
	}
	if l.barred[key] {
		return Entry{}, ErrCancelled
	}
	e := Entry{N: len(l.entries) + 1, Key: key, Message: m, AcceptedAt: now}
	if err := l.write(e); err != nil {
		return Entry{}, err
	}
	l.add(e)
	return e, nil
}

// State answers "did you get this key?".
func (l *Ledger) State(key string) State {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state(key)
}

// Cancel asks that the key is not accepted any more, and returns what holds
// from now on: "cancelled", or "accepted" when the message was already taken
// and nothing can be called back. It is decided under the same lock as an
// acceptance and is in the file before it is answered, so the answer stays
// true for a message that is still on its way, and after a restart.
func (l *Ledger) Cancel(key string) (State, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s := l.state(key); s.State != "not_received" {
		return s, nil
	}
	if err := l.write(note{cancelled, key, time.Now().UTC()}); err != nil {
		return State{}, err
	}
	l.barred[key] = true
	return l.state(key), nil
}

// state is State for a caller that holds the lock.
func (l *Ledger) state(key string) State {
	if e, ok := l.first[key]; ok {
		return State{"accepted", strconv.Itoa(e.N)}
	}
	if l.barred[key] {
		return State{State: "cancelled"}
	}
	return State{State: "not_received"}
}

// add takes an acceptance that is in the file into memory.
func (l *Ledger) add(e Entry) {
	l.entries = append(l.entries, e)
	if _, ok := l.first[e.Key]; !ok {
		l.first[e.Key] = e
	}
	l.came[e.Key]++
}

// write adds one line to the file. The caller holds the lock.
func (l *Ledger) write(v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	// The line and its newline go out in one write, so a crash leaves either
	// the whole line or a tail without a newline, which Open cuts off.
	if _, err := l.file.Write(append(line, '\n')); err != nil {
		// Part of the line may be in the file; the next one must not be glued to it.
		_ = l.file.Truncate(l.size)
		return err
	}
	l.size += int64(len(line)) + 1
	return nil
}

// Entries returns what was accepted so far, in acceptance order.
func (l *Ledger) Entries() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	entries := slices.Clone(l.entries)
	for i := range entries {
		entries[i].Came = l.came[entries[i].Key]
	}
	return entries
}

// WithTag keeps the entries that carry the tag.
func WithTag(entries []Entry, tag string) []Entry {
	kept := []Entry{}
	for _, e := range entries {
		if e.Tag == tag {
			kept = append(kept, e)
		}
	}
	return kept
}

// Count sums up the entries.
func Count(entries []Entry) Counts {
	var c Counts
	seen := map[string]bool{}
	for _, e := range entries {
		c.Accepted++
		if e.Channel == "sms" {
			c.SMS++
		} else {
			c.Email++
		}
		if !seen[e.Key] && e.Came > 1 {
			c.RepeatedKeys++
		}
		seen[e.Key] = true
	}
	c.Keys = len(seen)
	return c
}

// Look works out the figures of the entries.
func Look(entries []Entry) Figures {
	f := Figures{Counts: Count(entries)}
	for _, k := range RepeatedKeys(entries) {
		f.Repeats += k.Came - 1
	}
	type place struct{ tag, to string }
	type use struct {
		place
		key string
	}
	places, uses := map[place]bool{}, map[use]bool{}
	var all, sms, email []time.Time
	for _, e := range entries {
		at := place{e.Tag, strings.ToLower(e.To)}
		if u := (use{at, e.Key}); !uses[u] {
			uses[u] = true
			if places[at] {
				f.SecondMessages++
			}
			places[at] = true
		}
		all = append(all, e.AcceptedAt)
		if e.Channel == "sms" {
			sms = append(sms, e.AcceptedAt)
		} else {
			email = append(email, e.AcceptedAt)
		}
	}
	f.BusiestSecond = Busiest{busiest(all), busiest(sms), busiest(email)}
	return f
}

// busiest finds the second that holds the most of the times.
func busiest(times []time.Time) Second {
	// The clock of the machine may have been set back in between.
	slices.SortFunc(times, time.Time.Compare)
	var most Second
	start := 0
	for i, t := range times {
		for t.Sub(times[start]) >= time.Second {
			start++
		}
		if n := i - start + 1; n > most.Accepted {
			most = Second{n, times[start]}
		}
	}
	return most
}

// RepeatedKeys lists the keys that came more than once, in the order they
// were accepted.
func RepeatedKeys(entries []Entry) []RepeatedKey {
	keys := []RepeatedKey{}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.Came > 1 && !seen[e.Key] {
			keys = append(keys, RepeatedKey{e.Key, e.Tag, e.Came})
		}
		seen[e.Key] = true
	}
	return keys
}

// LookByTag works out the figures of every tag, the newest tag first: the
// one whose first entry came last.
// The order comes from the ledger and not from the tag's text, where "9"
// would sort after "10".
func LookByTag(entries []Entry) []TagFigures {
	var tags []string
	byTag := map[string][]Entry{}
	for _, e := range entries {
		if _, seen := byTag[e.Tag]; !seen {
			tags = append(tags, e.Tag)
		}
		byTag[e.Tag] = append(byTag[e.Tag], e)
	}
	rows := make([]TagFigures, 0, len(tags))
	for _, tag := range slices.Backward(tags) {
		rows = append(rows, TagFigures{tag, Look(byTag[tag])})
	}
	return rows
}
