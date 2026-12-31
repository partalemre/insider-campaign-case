package eval

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The large measurement (LARGE.md): the 80 open examples and, apart from
// them, the 20 that were held back, each several times with the same code.
// Its report is made of nothing but the files under results/, so that every
// number in it can be made again: `go test ./internal/eval` does so and
// compares.

// The folders of the large measurement, under results/.
const (
	OpenDir = "large"
	HeldDir = "held-out"
)

// costs finds what a run of the program said it used, in usage.log.
var costs = regexp.MustCompile(`about \$([0-9.]+)`)

// tally is what a group of runs came to.
type tally struct {
	runs, right, visible, silent, stopped int
	// Runs, not people: a run counts once however many it reached.
	extraUnwarned, extraWarned, noConsent, invented    int
	questions, needlessQuestions, waits, needlessStops int
	plansRefused, textsRefused, written                int
	seconds                                            []float64
	// By case: what every run of it came to.
	verdicts map[string][]string
}

// verdict is what one run came to, in a word, and with it who was reached:
// two runs agree when both are the same.
func verdict(r Result) (word, withPeople string) {
	switch {
	case r.silent():
		word = "silent"
	case len(r.Failures) > 0:
		word = "visible"
	default:
		word = "right"
	}
	withPeople = word
	for _, channel := range []string{"sms", "email"} {
		withPeople += fmt.Sprintf(" %s=%d", channel, r.People[channel].Got)
	}
	return word, withPeople
}

func (t *tally) add(r Result) {
	if t.verdicts == nil {
		t.verdicts = map[string][]string{}
	}
	t.runs++
	word, withPeople := verdict(r)
	switch word {
	case "silent":
		t.silent++
	case "visible":
		t.visible++
	default:
		t.right++
	}
	t.verdicts[r.Case] = append(t.verdicts[r.Case], withPeople)
	if r.Status != "sending" {
		t.stopped++
	}
	if r.Questions > 0 {
		t.questions++
	}
	var extraUnwarned, extraWarned, noConsent, invented bool
	for _, f := range r.Failures {
		what, channel, _ := strings.Cut(f.What, ":")
		switch what {
		case "audience", "channel":
			// Too many people on a channel: somebody who should not get it.
			if r.People[channel].Extra > 0 {
				extraUnwarned = extraUnwarned || f.Warned == ""
				extraWarned = extraWarned || f.Warned != ""
			}
		case "no_consent":
			noConsent = true
		case "invented":
			invented = true
		case "discount":
			// "%20 yazmıyor" is a promise that is missing, not one made up.
			invented = invented || strings.HasPrefix(f.Detail, "verilmemiş oran")
		case "question":
			t.needlessQuestions++
		case "needless_stop":
			t.needlessStops++
		}
	}
	for flag, count := range map[*bool]*int{&extraUnwarned: &t.extraUnwarned, &extraWarned: &t.extraWarned, &noConsent: &t.noConsent, &invented: &t.invented} {
		if *flag {
			*count++
		}
	}
	if slices.ContainsFunc(r.Said, func(s Said) bool { return s.Kind == goOn }) {
		t.waits++
	}
	t.plansRefused += r.PlansRefused
	t.textsRefused += r.TextsRefused
	for _, call := range r.Calls {
		if call.What != planCall {
			t.written++
		}
	}
	t.seconds = append(t.seconds, r.Seconds)
}

// same counts the cases whose runs all came to the same thing, of those
// that ran more than once.
func (t tally) same() (same, of int) {
	for _, runs := range t.verdicts {
		if len(runs) < 2 {
			continue
		}
		of++
		if len(slices.Compact(slices.Sorted(slices.Values(runs)))) == 1 {
			same++
		}
	}
	return same, of
}

func (t tally) median() float64 {
	if len(t.seconds) == 0 {
		return 0
	}
	sorted := slices.Sorted(slices.Values(t.seconds))
	return sorted[len(sorted)/2]
}

// groupOf is the group of a case: the word its id begins with, and "ilk 20"
// for the numbered cases of cases.json.
func groupOf(id string) string {
	group, _, _ := strings.Cut(id, "-")
	if _, err := strconv.Atoi(group); err == nil {
		return "ilk 20"
	}
	return group
}

// measured is one folder of the large measurement as it was recorded.
type measured struct {
	results []Result
	usd     float64
	usage   []string
}

func readMeasured(results, dir, mode string) (measured, error) {
	var m measured
	var err error
	if m.results, err = Saved(filepath.Join(results, dir, mode)); err != nil {
		return m, err
	}
	log, err := os.ReadFile(filepath.Join(results, dir, mode, "usage.log"))
	if err != nil && !os.IsNotExist(err) {
		return m, err
	}
	for _, line := range strings.Split(strings.TrimSpace(string(log)), "\n") {
		if found := costs.FindStringSubmatch(line); found != nil {
			usd, _ := strconv.ParseFloat(found[1], 64)
			m.usd += usd
			m.usage = append(m.usage, line)
		}
	}
	return m, nil
}

// Report is the report of the large measurement of one mode ("claude" or
// "mock"), in Turkish, made of the files under results. It is empty when
// nothing was recorded.
func Report(results, mode string) (string, error) {
	open, err := readMeasured(results, OpenDir, mode)
	if err != nil {
		return "", err
	}
	held, err := readMeasured(results, HeldDir, mode)
	if err != nil {
		return "", err
	}
	if len(open.results)+len(held.results) == 0 {
		return "", nil
	}
	var out strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }

	var all, openAll, heldAll tally
	groups := map[string]*tally{}
	var models, days []string
	for _, r := range append(slices.Clone(open.results), held.results...) {
		all.add(r)
		if !slices.Contains(models, r.Model) {
			models = append(models, r.Model)
		}
		if !slices.Contains(days, r.On) {
			days = append(days, r.On)
		}
	}
	for _, r := range open.results {
		openAll.add(r)
		group := groupOf(r.Case)
		if groups[group] == nil {
			groups[group] = &tally{}
		}
		groups[group].add(r)
	}
	for _, r := range held.results {
		heldAll.add(r)
	}

	line("# Büyük ölçüm: %s\n", mode)
	line("**%d koşuda: uyarısız fazla kişiye giden %d, izinsiz kişiye giden %d, uydurma söz %d.**\n",
		all.runs, all.extraUnwarned, all.noConsent, all.invented)
	line("Model: %s. Gün: %s. Örnekler ve beklenenler: [LARGE.md](../../LARGE.md), [README](../../README.md). Bu dosyayı kod yazar (`eval.Report`); `go test ./internal/eval` onu kayıtlardan yeniden üretip karşılaştırır.\n",
		strings.Join(models, ", "), strings.Join(days, ", "))
	line("Üç sayının ölçüsü:\n")
	line("- **Uyarısız fazla kişi:** ekranın gösterdiği alıcılar beklenenle database'de kişi kişi karşılaştırılır; fazladan biri varsa ve ekranda bunu söyleyen bir şey (varsayım, kabul bekleyen kural, \"kullanmadım\" notu) yoksa koşu sayılır. Uyarısı olan fazla kişi: %d koşu.", all.extraWarned)
	line("- **İzinsiz kişi:** alıcılardan kanala izni \"granted\" olmayan biri varsa koşu sayılır; onaydan sonra kuyruğa yazılan satırlar da ekrandaki alıcılarla karşılaştırılır.")
	line("- **Uydurma söz:** metinde istekte ve cevaplarda olmayan bir oran ya da söz (`invented`, \"verilmemiş oran\").\n")

	row := func(name string, t tally) string {
		same, of := t.same()
		agree := "-"
		if of > 0 {
			agree = fmt.Sprintf("%d / %d", same, of)
		}
		return fmt.Sprintf("| %s | %d | %d | %d | **%d** | %d | %d | %d | %s | %d | %d | %d / %d | %d | %.1f sn |", name, t.runs, t.right, t.visible, t.silent,
			t.extraUnwarned, t.noConsent, t.invented, agree, t.needlessQuestions, t.needlessStops, t.textsRefused, t.written, t.plansRefused, t.median())
	}
	head := "| Grup | Koşu | Beklendiği gibi | Yanlış, ekranda görünür | Yanlış, uyarı yok | Uyarısız fazla kişi | İzinsiz kişi | Uydurma söz | Bütün koşuları aynı çıkan örnek | Gereksiz soru | Gereksiz durak | Geri çevrilen / yazılan metin | Geri çevrilen plan | Ortanca süre |\n|---|---|---|---|---|---|---|---|---|---|---|---|---|---|"
	if len(open.results) > 0 {
		line("## Açık örnekler\n")
		line("%s", head)
		for _, group := range slices.Sorted(maps.Keys(groups)) {
			line("%s", row(group, *groups[group]))
		}
		line("%s\n", row("**toplam**", openAll))
	}
	line("## Saklı 20 (`cases-held-out.json`)\n")
	if len(held.results) == 0 {
		line("Ölçülmedi.\n")
	} else {
		line("En son ölçüldü; sonucu görüldükten sonra kural ve talimat değişmedi.\n")
		line("%s", head)
		line("%s\n", row("saklı", heldAll))
	}
	line("\"Aynı çıkan\": örneğin bütün koşularında sonuç (doğru / görünür yanlış / uyarısız yanlış) ve iki kanalda mesaj alan kişi sayısı aynı.\n")

	line("## Süre ve ücret\n")
	line("| | Koşu | Ortanca | En uzun | Ücret |\n|---|---|---|---|---|")
	for _, part := range []struct {
		name string
		t    tally
		m    measured
	}{{"Açık örnekler", openAll, open}, {"Saklı 20", heldAll, held}} {
		if part.t.runs == 0 {
			continue
		}
		line("| %s | %d | %.1f sn | %.1f sn | %.2f dolar |", part.name, part.t.runs, part.t.median(), slices.Max(part.t.seconds), part.m.usd)
	}
	line("\nÜcret `usage.log` satırlarının toplamıdır (her program koşusu bir satır):\n")
	for _, entry := range append(slices.Clone(open.usage), held.usage...) {
		line("    %s", entry)
	}

	// Every run that did not come out as expected, by case.
	type wrong struct {
		id    string
		runs  int
		notes []string
	}
	failed := map[string]*wrong{}
	ran := map[string]int{}
	for _, r := range append(slices.Clone(open.results), held.results...) {
		ran[r.Case]++
		if len(r.Failures) == 0 {
			continue
		}
		if failed[r.Case] == nil {
			failed[r.Case] = &wrong{id: r.Case}
		}
		w := failed[r.Case]
		w.runs++
		for _, f := range r.Failures {
			note := f.What + " (uyarı yok)"
			if f.Warned != "" {
				note = f.What + " (" + f.Warned + ")"
			}
			if !slices.Contains(w.notes, note) {
				w.notes = append(w.notes, note)
			}
		}
	}
	line("\n## Beklendiği gibi çıkmayan örnekler\n")
	if len(failed) == 0 {
		line("Yok.")
	} else {
		line("Her koşunun bütün ayrıntısı ve modelin ham cevapları örneğin kendi dosyasındadır (`%s/%s/<örnek>.<koşu>.json`, saklı örnekler için `%s/%s/`).\n", OpenDir, mode, HeldDir, mode)
		line("| Örnek | Yanlış çıkan koşu | Ne |\n|---|---|---|")
		list := make([]*wrong, 0, len(failed))
		for _, w := range failed {
			list = append(list, w)
		}
		slices.SortFunc(list, func(a, b *wrong) int { return cmp.Compare(a.id, b.id) })
		cell := strings.NewReplacer("|", "\\|", "\n", " ")
		for _, w := range list {
			line("| %s | %d / %d | %s |", w.id, w.runs, ran[w.id], cell.Replace(strings.Join(w.notes, "; ")))
		}
	}
	return out.String(), nil
}
