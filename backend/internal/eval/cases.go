// Package eval measures the whole preparation of a campaign with 20 example
// briefs: who would get the message, what the texts promise, what was asked
// and, for everything that came out wrong, whether the screen said so. What
// is expected, and how it is judged, is in README.md and cases.json.
package eval

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
)

// The three files of examples. LARGE.md says what the two later ones are;
// cases-held-out.json is measured last and nothing is changed after it.
//
//go:embed cases.json cases-large.json cases-held-out.json
var files embed.FS

// Files names the files of examples as a measurement asks for them.
var Files = map[string]string{"cases": "cases.json", "large": "cases-large.json", "held-out": "cases-held-out.json"}

// Case is one brief and what is expected of it. README.md explains the fields.
type Case struct {
	ID    string `json:"id"`
	Brief string `json:"brief"`
	Why   string `json:"why"`

	Who      []string `json:"who"`
	Within   string   `json:"within"`
	Assumes  bool     `json:"assumes"`
	Channels []string `json:"channels"`

	Asks    []string          `json:"asks"`
	MayAsk  []string          `json:"may_ask"`
	MayStop bool              `json:"may_stop"`
	Answers map[string]string `json:"answers"`

	Unused      []string `json:"unused"`
	Percent     int      `json:"percent"`
	Mention     []string `json:"mention"`
	Never       []string `json:"never"`
	Formal      bool     `json:"formal"`
	AsksNothing bool     `json:"asks_nothing"`
}

// Cases returns the first 20 examples, in order.
func Cases() ([]Case, error) { return CasesOf("cases") }

// CasesOf returns the examples of the named files (the keys of Files), in
// the order they are named.
func CasesOf(names ...string) ([]Case, error) {
	var all []Case
	for _, name := range names {
		file, ok := Files[name]
		if !ok {
			return nil, fmt.Errorf("there is no file of examples called %q", name)
		}
		raw, err := files.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var cases []Case
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&cases); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		all = append(all, cases...)
	}
	return all, nil
}
