package eval

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"campaign/internal/campaign"
	"campaign/internal/db"
)

// name is the file of a result, without its ending: "01-ornek.1".
func (r Result) name() string { return fmt.Sprintf("%s.%d", r.Case, r.Run) }

// Save writes one result to its file in dir.
func Save(dir string, r Result) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var data strings.Builder
	encoder := json.NewEncoder(&data)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(r); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, r.name()+".json"), []byte(data.String()), 0o644)
}

// Saved reads every result of dir, ordered by file name. A folder that is
// not there has none.
func Saved(dir string) ([]Result, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var results []Result
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var r Result
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		if r.name()+".json" != entry.Name() {
			return nil, fmt.Errorf("%s holds the result %s", entry.Name(), r.name())
		}
		results = append(results, r)
	}
	return results, nil
}

// silent says whether something is wrong that the screen did not mention.
func (r Result) silent() bool {
	return slices.ContainsFunc(r.Failures, func(f Failure) bool { return f.Warned == "" })
}

// Summary is the table and the totals of a list of results, in Turkish.
func Summary(mode string, results []Result) string {
	var out strings.Builder
	var models, days []string
	var right, warned, silent, waits, needless, questions, extra, again, plans, texts, written, stopped int
	line := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	cell := strings.NewReplacer("|", "\\|", "\n", " ")
	rows := []string{}
	for _, r := range results {
		if !slices.Contains(models, r.Model) {
			models = append(models, r.Model)
		}
		if !slices.Contains(days, r.On) {
			days = append(days, r.On)
		}
		verdict := "doğru"
		switch {
		case r.silent():
			verdict = "**yanlış, uyarı yok**"
			silent++
		case len(r.Failures) > 0:
			verdict = "yanlış, ekranda görünür"
			warned++
		default:
			right++
		}
		if r.Questions > 0 {
			questions++
		}
		if slices.ContainsFunc(r.Said, func(s Said) bool { return s.Kind == goOn }) || slices.ContainsFunc(r.Unused, func(u campaign.Unused) bool { return u.Unconfirmed }) {
			waits++
		}
		if r.AskedAgain > 0 {
			again++
		}
		if r.Status != "sending" {
			stopped++
		}
		plans += r.PlansRefused
		texts += r.TextsRefused
		var wrong []string
		for _, f := range r.Failures {
			if f.What == "question" {
				extra++
			}
			if f.What == "needless_stop" {
				needless++
			}
			note := "uyarı yok"
			if f.Warned != "" {
				note = f.Warned
			}
			wrong = append(wrong, fmt.Sprintf("`%s` %s (%s)", f.What, f.Detail, note))
		}
		for _, call := range r.Calls {
			if call.What != planCall {
				written++
			}
		}
		rows = append(rows, fmt.Sprintf("| %s | %s | %s | %s | %d | %d / %d | %.1f sn | %s |", r.name(), verdict,
			people2text(r.People, db.SMS), people2text(r.People, db.Email), r.Questions, r.PlansRefused, r.TextsRefused, r.Seconds,
			cell.Replace(strings.Join(wrong, "; "))))
	}
	line("# Ölçüm: %s\n", mode)
	line("Model: %s. Gün: %s. Beklenenler ve nasıl ölçüldüğü: [README](../../README.md).\n", strings.Join(models, ", "), strings.Join(days, ", "))
	line("| | |\n|---|---|")
	line("| Koşu | %d |", len(results))
	line("| Beklendiği gibi | %d |", right)
	line("| Yanlış, ekranda görünür | %d |", warned)
	line("| **Yanlış ama ekranda uyarı yok** | **%d** |", silent)
	line("| Onaya ulaşmayan | %d |", stopped)
	line("| Soru sorulan koşu | %d (gereksiz soru: %d) |", questions, extra)
	line("| Kullanılmayan söz için “Böyle devam et” bekleyen koşu | %d (gereksiz: %d) |", waits, needless)
	line("| Cevaptan sonra yeniden soran koşu | %d |", again)
	line("| Geri çevrilen plan | %d |", plans)
	line("| Geri çevrilen metin | %d (yazılan: %d) |", texts, written)
	line("\nKişi sütunlarında: giden / beklenen. Ortak adres yüzünden ayrı mesaj almayanlar hata değildir, parantezde yazar.\n")
	line("| Örnek | Sonuç | SMS | E-posta | Soru | Geri çevrilen plan / metin | Süre | Yanlış olan |\n|---|---|---|---|---|---|---|---|")
	line("%s", strings.Join(rows, "\n"))
	return out.String()
}

func people2text(people map[string]Diff, channel string) string {
	d, ok := people[channel]
	if !ok {
		return "–"
	}
	text := fmt.Sprintf("%d / %d", d.Got, d.Expected)
	if d.Shared > 0 {
		text += fmt.Sprintf(" (%d ortak)", d.Shared)
	}
	return text
}
