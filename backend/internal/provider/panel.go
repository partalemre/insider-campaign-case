package provider

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"slices"
	"time"
)

// The panel on the ledger's page switches one fault on for every message, for
// windowLength. It is for trying out by hand what the app does meanwhile; a
// number of messages, as POST /faults takes, says little there, because a
// campaign has hundreds.
const (
	windowLength = 30 * time.Second

	// The message is not taken and nobody gets an answer. Only the panel has
	// this one.
	faultSilent = "silent"
	// Not a fault: the button that ends them.
	backToNormal = "normal"
)

type button struct {
	Fault, Label string
	Means        string // what happens to a message while it is on
}

var buttons = []button{
	{faultSilent, "30 saniye cevap verme", "Gelen mesaj alınmıyor, deftere yazılmıyor ve hiç cevap verilmiyor."},
	{fault429, "429 ver", "Gelen mesaj alınmıyor, “çok fazla istek” (429) cevabı veriliyor."},
	{faultDrop, "Mesajı al ama cevap verme", "Gelen mesaj alınıp deftere yazılıyor ama cevap verilmiyor."},
}

// Press does what a button of the panel says. A fault takes the place of the
// one that was on. Back to normal also forgets what POST /faults lined up.
func (f *Faults) Press(name string) error {
	if name != backToNormal && !slices.ContainsFunc(buttons, func(b button) bool { return b.Fault == name }) {
		return errors.New("fault must be silent, 429, drop or normal")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.release != nil {
		f.release() // whoever is held by the one that was on
	}
	if name == backToNormal {
		f.pressed, f.asked = Fault{}, nil
		return nil
	}
	over, release := context.WithTimeout(context.Background(), windowLength)
	f.pressed, f.release = Fault{Fault: name, over: over}, release
	return nil
}

// left is how much longer a fault of the panel lasts; 0 when it is over.
func (f Fault) left() time.Duration {
	if f.over == nil || f.over.Err() != nil {
		return 0
	}
	end, _ := f.over.Deadline()
	return max(0, time.Until(end))
}

// hold keeps the request without an answer when the fault is that one, until
// the client leaves or the fault is over. Then it closes the connection. The
// message is not taken even then: its client may have gone.
func (f Fault) hold(r *http.Request) {
	if f.Fault != faultSilent {
		return
	}
	select {
	case <-f.over.Done():
	case <-r.Context().Done():
	}
	panic(http.ErrAbortHandler)
}

// panel is what the page says about the faults.
type panel struct {
	Buttons []button
	On      button // the zero button when none is on
	Seconds int    // how much longer, rounded up
	Waiting int    // messages that POST /faults lined a fault up for
}

func (f *Faults) panel() panel {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := panel{Buttons: buttons}
	if left := f.pressed.left(); left > 0 {
		p.On = buttons[slices.IndexFunc(buttons, func(b button) bool { return b.Fault == f.pressed.Fault })]
		p.Seconds = int((left + time.Second - 1) / time.Second)
	}
	for _, fault := range f.asked {
		p.Waiting += fault.Times
	}
	return p
}

// pressButton is the form of the panel. The page has no script, so the answer
// sends the browser back to it.
func pressButton(f *Faults) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		if err := f.Press(r.PostFormValue("fault")); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		http.Redirect(w, r, "/ledger", http.StatusSeeOther)
	}
}

// The parts of the page that belong to the panel. The seconds are counted
// down by the style alone, one step a second; a screen reader gets the number
// the page was made with. The page asks for itself again when they are over.
var _ = template.Must(page.Parse(`
{{define "panel-head"}}{{if .Seconds}}<meta http-equiv="refresh" content="{{.Seconds}}">
{{end}}<style>
.panel { margin: 1.5rem 0; padding: 1rem 0; border: solid #44534C; border-width: 1px 0; }
.panel h2 { margin: 0; font-size: 1.25rem; }
.panel form { display: flex; flex-wrap: wrap; gap: 0.5rem; }
.panel button { min-height: 44px; padding: 0.5rem 1rem; border: 1px solid #10201C; border-radius: 6px; font: inherit; color: #10201C; background: #FFFFFF; cursor: pointer; }
.panel button[aria-pressed="true"] { color: #FFFFFF; background: #10201C; }
.panel button:focus-visible { outline: 3px solid #10201C; outline-offset: 2px; }
.panel [role="status"] { color: #10201C; }
.unseen { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
@property --left { syntax: "<integer>"; inherits: false; initial-value: 0; }
@keyframes count-down { from { --left: var(--seconds); } to { --left: 0; } }
.count-down { font-variant-numeric: tabular-nums; }
.count-down::after { counter-reset: left var(--left); content: counter(left); animation: count-down calc(var(--seconds) * 1s) steps(var(--seconds)) forwards; }
</style>{{end}}
{{define "panel"}}<section class="panel" aria-labelledby="panel-title">
<h2 id="panel-title">Arıza denemesi</h2>
<p>Bu sayfa denemek içindir: düğmeler gönderim servisini bilerek bozar, uygulamanın o sırada ne yaptığını görürsün. Her arıza 30 saniye sürer ve kendiliğinden biter; yenisine basınca eskisi biter.</p>
<p role="status">{{if .Seconds}}<strong>Şu anda açık: {{.On.Label}}.</strong> {{.On.Means}} Bitmesine <span class="unseen">{{.Seconds}}</span><span class="count-down" aria-hidden="true" style="--seconds: {{.Seconds}}"></span> saniye var, bitince sayfa kendini yeniler.{{else}}<strong>Şu anda hiçbiri açık değil.</strong>{{end}}</p>
{{if .Waiting}}<p>POST /faults ile {{.Waiting}} mesajlık arıza sıraya konmuş{{if .Seconds}}, açık olan bitince başlar{{end}}. “Normale dön” onları da siler.</p>
{{end}}<form method="post" action="/ledger/faults">
{{$on := .On.Fault}}{{range .Buttons}}<button name="fault" value="{{.Fault}}" aria-pressed="{{eq .Fault $on}}">{{.Label}}</button>
{{end}}<button name="fault" value="normal">Normale dön</button>
</form>
</section>{{end}}
`))
