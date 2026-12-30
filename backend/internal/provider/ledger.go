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
}

// Counts sums up a set of entries.
type Counts struct {
	Accepted     int `json:"accepted"`
	SMS          int `json:"sms"`
	Email        int `json:"email"`
	Keys         int `json:"keys"`
	RepeatedKeys int `json:"repeated_keys"`
}

// TagCounts is the Counts of the entries that carry one tag.
type TagCounts struct {
	Tag string
	Counts
}

// Ledger owns the ledger file. Lines are only ever added to it.
type Ledger struct {
	mu      sync.Mutex
	file    *os.File
	size    int64
	entries []Entry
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
	l := &Ledger{size: int64(good), entries: []Entry{}}
	for line := range bytes.Lines(data[:good]) {
		var e Entry
		// A complete line that cannot be read means the file was changed by
		// something else. Skipping it would make the witness lie.
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, fmt.Errorf("ledger %s, line %d: %w", path, len(l.entries)+1, err)
		}
		l.entries = append(l.entries, e)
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

// Accept writes one line for the message and returns it. The key is not
// compared with earlier ones: a repeated key is recorded again, because the
// ledger has to show that the app sent it twice.
func (l *Ledger) Accept(key string, m Message) (Entry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := Entry{N: len(l.entries) + 1, Key: key, Message: m, AcceptedAt: time.Now().UTC()}
	line, err := json.Marshal(e)
	if err != nil {
		return Entry{}, err
	}
	// The line and its newline go out in one write, so a crash leaves either
	// the whole line or a tail without a newline, which Open cuts off.
	if _, err := l.file.Write(append(line, '\n')); err != nil {
		// Part of the line may be in the file; the next one must not be glued to it.
		_ = l.file.Truncate(l.size)
		return Entry{}, err
	}
	l.size += int64(len(line)) + 1
	l.entries = append(l.entries, e)
	return e, nil
}

// Entries returns what was accepted so far, in acceptance order.
func (l *Ledger) Entries() []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	// No copy is needed: an entry is never changed once it is in the slice,
	// and the capped capacity keeps a caller's append out of the ledger's memory.
	return slices.Clip(l.entries)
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
	times := map[string]int{}
	for _, e := range entries {
		c.Accepted++
		if e.Channel == "sms" {
			c.SMS++
		} else {
			c.Email++
		}
		times[e.Key]++
		if times[e.Key] == 2 {
			c.RepeatedKeys++
		}
	}
	c.Keys = len(times)
	return c
}

// CountByTag sums up the entries of every tag, the newest tag first: the one
// whose first entry came last.
// The order comes from the ledger and not from the tag's text, where "9"
// would sort after "10".
func CountByTag(entries []Entry) []TagCounts {
	var tags []string
	byTag := map[string][]Entry{}
	for _, e := range entries {
		if _, seen := byTag[e.Tag]; !seen {
			tags = append(tags, e.Tag)
		}
		byTag[e.Tag] = append(byTag[e.Tag], e)
	}
	rows := make([]TagCounts, 0, len(tags))
	for _, tag := range slices.Backward(tags) {
		rows = append(rows, TagCounts{tag, Count(byTag[tag])})
	}
	return rows
}
