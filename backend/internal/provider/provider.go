package provider

import (
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
)

// maxBody is the largest request body that is read.
const maxBody = 64 << 10

// Handler returns the routes of the provider.
func Handler(l *Ledger, f *Faults) http.Handler {
	mux := http.NewServeMux()

	ready := func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	}
	mux.HandleFunc("GET /healthz", ready)
	mux.HandleFunc("GET /readyz", ready)

	mux.HandleFunc("POST /messages", func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			writeError(w, http.StatusBadRequest, "the Idempotency-Key header is missing")
			return
		}
		m, err := readMessage(w, r)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		fault := f.next(m.To)
		fault.hold(r)
		if fault.refuse(w) {
			return
		}
		// The answer goes out only after the line is in the file, so every
		// acceptance the app hears about is one the ledger can show.
		e, err := l.Accept(key, m)
		if errors.Is(err, ErrCancelled) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			log.Printf("messages: ledger write failed: %v", err)
			writeError(w, http.StatusInternalServerError, "the message could not be recorded")
			return
		}
		fault.disturb(r)
		writeJSON(w, http.StatusAccepted, map[string]string{"id": strconv.Itoa(e.N)})
	})

	// Two questions for an app that does not know what became of a message.
	// A key that never came is an answer, not a 404: a wrong address must not
	// read as "not received".
	mux.HandleFunc("GET /messages/{key}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, l.State(r.PathValue("key")))
	})
	mux.HandleFunc("POST /messages/{key}/cancel", func(w http.ResponseWriter, r *http.Request) {
		state, err := l.Cancel(r.PathValue("key"))
		if err != nil {
			log.Printf("cancel: ledger write failed: %v", err)
			writeError(w, http.StatusInternalServerError, "the cancellation could not be recorded")
			return
		}
		writeJSON(w, http.StatusOK, state)
	})

	// Faults on purpose. Only POST /messages has them; the questions above and
	// the ledger always answer.
	mux.HandleFunc("POST /faults", func(w http.ResponseWriter, r *http.Request) {
		var fault Fault
		err := readJSON(w, r, &fault)
		if err == nil {
			err = f.Ask(fault)
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "lined up"})
	})
	mux.HandleFunc("POST /ledger/faults", pressButton(f))

	mux.HandleFunc("GET /ledger.json", func(w http.ResponseWriter, r *http.Request) {
		// One tag is answered with the counts only: the browser tests compare
		// that answer as a whole. The rest is in the full answer, by campaign.
		if r.URL.Query().Has("tag") {
			writeJSON(w, http.StatusOK, Count(asked(l, r)))
			return
		}
		writeJSON(w, http.StatusOK, lookAtAll(l))
	})
	mux.HandleFunc("GET /ledger/entries.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, asked(l, r))
	})
	mux.HandleFunc("GET /ledger", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if err := page.Execute(w, struct {
			overview
			Panel panel
		}{lookAtAll(l), f.panel()}); err != nil {
			log.Printf("ledger page: %v", err)
		}
	})

	// Without this the mux would answer a wrong method or path in plain text.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	return mux
}

// overview is the whole ledger in figures: /ledger.json and the page.
type overview struct {
	Figures
	Campaigns []TagFigures  `json:"campaigns"`
	Repeated  []RepeatedKey `json:"repeated"`
}

func lookAtAll(l *Ledger) overview {
	entries := l.Entries()
	return overview{Look(entries), LookByTag(entries), RepeatedKeys(entries)}
}

// readJSON reads a body that is one JSON object with known fields only.
func readJSON(w http.ResponseWriter, r *http.Request, into any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("the body has something after the JSON object")
	}
	return nil
}

// readMessage reads the body of a request to /messages and checks it.
func readMessage(w http.ResponseWriter, r *http.Request) (Message, error) {
	var m Message
	if err := readJSON(w, r, &m); err != nil {
		return m, err
	}
	switch {
	case m.Channel != "sms" && m.Channel != "email":
		return m, errors.New(`channel must be "sms" or "email"`)
	case m.To == "":
		return m, errors.New("to is empty")
	case !valid(m.Channel, m.To):
		return m, errInvalidAddress
	case m.Body == "":
		return m, errors.New("body is empty")
	case m.Channel == "email" && m.Subject == "":
		return m, errors.New("an e-mail needs a subject")
	case m.Channel == "sms" && m.Subject != "":
		return m, errors.New("an SMS has no subject")
	}
	return m, nil
}

// errInvalidAddress is final: the same address is refused every time.
var errInvalidAddress = errors.New("invalid address: no message can be sent to it")

// phone is a number in the international form, E.164.
var phone = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

// valid tells whether an address has the form its channel needs.
func valid(channel, to string) bool {
	if channel == "sms" {
		return phone.MatchString(to)
	}
	a, err := mail.ParseAddress(to)
	return err == nil && a.Address == to // a name around the address is not one
}

// asked returns the entries a request asks for: all of them, or with ?tag=
// those of one tag. An empty ?tag= asks for the entries that have no tag.
func asked(l *Ledger, r *http.Request) []Entry {
	entries := l.Entries()
	if q := r.URL.Query(); q.Has("tag") {
		return WithTag(entries, q.Get("tag"))
	}
	return entries
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("answer: %v", err)
	}
}

func writeError(w http.ResponseWriter, code int, problem string) {
	writeJSON(w, code, map[string]string{"error": problem})
}

// page is the ledger for a person to read. html/template escapes every value
// it prints: tags come from requests.
var page = template.Must(template.New("ledger").Parse(`<!doctype html>
<html lang="tr">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Gönderim servisinin kayıt defteri</title>
<style>
body { margin: 2rem auto; max-width: 46rem; padding: 0 1rem; font: 1rem/1.5 system-ui, sans-serif; color: #10201C; background: #FFFFFF; }
p { color: #44534C; }
table { border-collapse: collapse; margin: 1.5rem 0; }
th, td { padding: 0.4rem 1rem 0.4rem 0; border-bottom: 1px solid #44534C; text-align: left; font-weight: normal; }
td { font-variant-numeric: tabular-nums; }
thead th { font-weight: bold; }
.wide { overflow-x: auto; }
</style>
{{template "panel-head" .Panel}}
</head>
<body>
<h1>Gönderim servisinin kayıt defteri</h1>
<p>Bu defter gönderim servisinin kendi kaydıdır, uygulamanın veritabanı değildir: servisin kabul ettiği her mesaj buraya bir satır olarak yazılır. Aynı anahtarla yeniden gelen istek ikinci bir mesaj sayılmaz.</p>
{{template "panel" .Panel}}
<table>
<tr><th scope="row">Kabul edilen mesaj</th><td>{{.Accepted}}</td></tr>
<tr><th scope="row">SMS</th><td>{{.SMS}}</td></tr>
<tr><th scope="row">E-posta</th><td>{{.Email}}</td></tr>
<tr><th scope="row">Farklı anahtar</th><td>{{.Keys}}</td></tr>
<tr><th scope="row">Birden çok kez gelen anahtar</th><td>{{.RepeatedKeys}}</td></tr>
<tr><th scope="row">Aynı anahtarla yeniden gelen istek</th><td>{{.Repeats}}</td></tr>
<tr><th scope="row">Aynı kampanyada aynı adrese ikinci mesaj</th><td>{{.SecondMessages}}</td></tr>
<tr><th scope="row">En yoğun saniyede kabul edilen</th><td>{{.BusiestSecond.All.Accepted}}</td></tr>
<tr><th scope="row">En yoğun saniyede SMS</th><td>{{.BusiestSecond.SMS.Accepted}}</td></tr>
<tr><th scope="row">En yoğun saniyede e-posta</th><td>{{.BusiestSecond.Email.Accepted}}</td></tr>
</table>
{{if .Campaigns}}<div class="wide"><table>
<thead><tr><th scope="col">Kampanya</th><th scope="col">Kabul edilen</th><th scope="col">SMS</th><th scope="col">E-posta</th><th scope="col">Birden çok kez gelen anahtar</th><th scope="col">Aynı adrese ikinci mesaj</th><th scope="col">En yoğun saniye</th></tr></thead>
<tbody>
{{range .Campaigns}}<tr><td>{{if .Tag}}{{.Tag}}{{else}}(etiketsiz){{end}}</td><td>{{.Accepted}}</td><td>{{.SMS}}</td><td>{{.Email}}</td><td>{{.RepeatedKeys}}</td><td>{{.SecondMessages}}</td><td>{{.BusiestSecond.All.Accepted}}</td></tr>
{{end}}</tbody>
</table></div>{{else}}<p>Henüz kabul edilen mesaj yok.</p>{{end}}
{{if .Repeated}}<div class="wide"><table>
<thead><tr><th scope="col">Birden çok kez gelen anahtar</th><th scope="col">Kampanya</th><th scope="col">Kaç kez geldi</th></tr></thead>
<tbody>
{{range .Repeated}}<tr><td>{{.Key}}</td><td>{{if .Tag}}{{.Tag}}{{else}}(etiketsiz){{end}}</td><td>{{.Came}}</td></tr>
{{end}}</tbody>
</table></div>{{end}}
</body>
</html>
`))
