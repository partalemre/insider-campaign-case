// Package web holds the HTTP routes of the app.
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"

	"campaign/internal/campaign"
	"campaign/internal/db"
)

// readyTimeout is the longest /readyz waits for the database. Without it a
// frozen database would keep the request waiting instead of answering
// "not ready".
const readyTimeout = 2 * time.Second

// MaxBriefLength is the longest brief the app takes, in characters.
const MaxBriefLength = 1000

// App is what the routes need.
type App struct {
	DB *pgxpool.Pool
	// Prepared says whether the migrations and the seed are done.
	Prepared func() bool
	// PageDir is the folder of the built frontend.
	PageDir string
	// Writer is the name of the model that writes the texts.
	Writer string
	// Provider is the address of the sending service, whose ledger pages
	// are shown through this server. Nil when there is none.
	Provider *url.URL
	Now      func() time.Time
	// Load reads the view of a campaign: campaign.Load, unless a test puts
	// a reading that fails in its place.
	Load func(ctx context.Context, pool *pgxpool.Pool, id int64, now time.Time) (campaign.View, error)
	// Reviser is the model that changes a text at a wish (revise.go).
	Reviser campaign.Reviser
}

// Handler returns the routes of the app.
func Handler(app App) http.Handler {
	if app.Load == nil {
		app.Load = campaign.Load
	}
	mux := http.NewServeMux()

	// Alive: answers as long as the program runs. It never asks the database.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeStatus(w, http.StatusOK, "alive")
	})

	// Ready: 200 only when the database answered a ping in time and the
	// migrations and the seed are done.
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()
		if err := app.DB.Ping(ctx); err != nil {
			log.Printf("readyz: database unreachable: %v", err)
			writeStatus(w, http.StatusServiceUnavailable, "database unreachable")
			return
		}
		if !app.Prepared() {
			writeStatus(w, http.StatusServiceUnavailable, "starting")
			return
		}
		writeStatus(w, http.StatusOK, "ready")
	})
	mux.Handle("GET /metrics", app.whenPrepared(http.HandlerFunc(app.metrics)))

	api := http.NewServeMux()
	api.HandleFunc("GET /api/app", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, campaign.AppInfo{Writer: app.Writer})
	})
	api.HandleFunc("GET /api/people", func(w http.ResponseWriter, r *http.Request) {
		people, err := campaign.ListPeople(r.Context(), app.DB, app.Now(), campaign.MaxDots)
		if err != nil {
			unexpected(w, err)
			return
		}
		writeJSON(w, http.StatusOK, people)
	})
	api.HandleFunc("POST /api/people/{person}/consents/{channel}/withdraw", app.withdraw)
	api.HandleFunc("GET /api/campaigns", app.list)
	api.HandleFunc("POST /api/campaigns", app.create)
	api.HandleFunc("GET /api/campaigns/{id}", app.show)
	api.HandleFunc("GET /api/campaigns/{id}/events", app.events)
	api.HandleFunc("GET /api/campaigns/{id}/people", app.verdicts)
	api.HandleFunc("GET /api/campaigns/{id}/people/{person}", app.textsFor)
	api.HandleFunc("POST /api/campaigns/{id}/brief", app.rebrief)
	api.HandleFunc("POST /api/campaigns/{id}/say", app.say)
	api.HandleFunc("POST /api/campaigns/{id}/write", app.write)
	api.HandleFunc("POST /api/campaigns/{id}/texts/{channel}", app.changeText)
	api.HandleFunc("POST /api/campaigns/{id}/texts/{channel}/preview", app.preview)
	api.HandleFunc("POST /api/campaigns/{id}/approve", app.approve)
	api.HandleFunc("POST /api/campaigns/{id}/texts/{channel}/revise", app.revise)
	api.HandleFunc("POST /api/campaigns/{id}/texts/{channel}/back", app.goBack)
	api.HandleFunc("POST /api/campaigns/{id}/second", app.second)
	api.HandleFunc("POST /api/campaigns/{id}/stop", app.stop)
	api.HandleFunc("GET /api/campaigns/{id}/proof", app.proof)
	api.HandleFunc("POST /api/campaigns/{id}/people/{person}/bought", app.bought)
	api.HandleFunc("POST /api/campaigns/{id}/unschedule", app.unschedule)
	mux.Handle("/api/", app.whenPrepared(ownSiteOnly(api)))

	// The provider's own pages, through this server's port.
	if app.Provider != nil {
		proxy := httputil.NewSingleHostReverseProxy(app.Provider)
		proxy.Transport = &http.Transport{ResponseHeaderTimeout: 5 * time.Second}
		for _, path := range []string{"/ledger", "/ledger.json", "/ledger/entries.json"} {
			mux.Handle("GET "+path, proxy)
		}
		// The panel on the ledger's page: its buttons switch a fault of the
		// provider on. Like every request that changes something it passes
		// the guard first: asked for by this server's name, from its own page.
		mux.Handle("POST /ledger/faults", proxy)
	}

	// Everything else is a file of the built frontend. The file server would
	// answer a folder's address with the list of its files; the only address
	// ending in "/" that is served is the page itself.
	files := http.FileServer(http.Dir(app.PageDir))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
	return mux
}

// whenPrepared answers 503 until the database is ready for the API.
func (app App) whenPrepared(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !app.Prepared() {
			fail(w, http.StatusServiceUnavailable, "Sunucu hazırlanıyor, birazdan yeniden dene.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ownSiteOnly rejects a POST that another site made the browser send. A
// browser names the sending site in Origin, and says in Sec-Fetch-Site
// whether it is this one. A POST must also be JSON, which a plain form on
// another site cannot send.
func ownSiteOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			origin, err := url.Parse(r.Header.Get("Origin"))
			site := r.Header.Get("Sec-Fetch-Site")
			switch {
			case site != "" && site != "same-origin",
				r.Header.Get("Origin") != "" && (err != nil || origin.Host != r.Host):
				fail(w, http.StatusForbidden, "Bu istek başka bir siteden geldi.")
				return
			case !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json"):
				fail(w, http.StatusUnsupportedMediaType, "İstek JSON olmalı.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (app App) list(w http.ResponseWriter, r *http.Request) {
	list, err := campaign.List(r.Context(), app.DB)
	if err != nil {
		unexpected(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (app App) create(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Brief string `json:"brief"`
	}
	if !readJSON(w, r, &request) {
		return
	}
	brief, ok := briefOf(w, request.Brief)
	if !ok {
		return
	}
	id, err := campaign.Create(r.Context(), app.DB, brief)
	if err != nil {
		unexpected(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// briefOf is a brief as it is stored, and answers itself when it is empty
// or too long.
func briefOf(w http.ResponseWriter, written string) (string, bool) {
	brief := strings.TrimSpace(written)
	switch {
	case brief == "":
		fail(w, http.StatusBadRequest, "İstek boş.")
		return "", false
	case utf8.RuneCountInString(brief) > MaxBriefLength:
		fail(w, http.StatusBadRequest, fmt.Sprintf("İstek en çok %d karakter olabilir.", MaxBriefLength))
		return "", false
	}
	return brief, true
}

// rebrief writes the brief of a campaign anew: the same campaign is read
// from the start. Its answers, its texts and its list go with the old words.
func (app App) rebrief(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var rebrief campaign.Rebrief
	if err != nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	if !readJSON(w, r, &rebrief) {
		return
	}
	brief, ok := briefOf(w, rebrief.Brief)
	if !ok {
		return
	}
	switch err := campaign.ChangeBrief(r.Context(), app.DB, id, rebrief.Version, brief); {
	case errors.Is(err, campaign.ErrNotFound):
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
	case errors.Is(err, campaign.ErrSettled):
		fail(w, http.StatusConflict, "Gönderim başladıktan sonra istek değişmez.")
	case errors.Is(err, campaign.ErrWaits):
		fail(w, http.StatusConflict, waitsForItsHour)
	case errors.Is(err, campaign.ErrChanged):
		fail(w, http.StatusConflict, "Kampanya bu arada değişti; bu ekran eski hâlini gösteriyordu. İstek değişmedi: yeni hâline bakıp yeniden dene.")
	case err != nil:
		unexpected(w, err)
	default:
		app.done(w, r, id)
	}
}

func (app App) show(w http.ResponseWriter, r *http.Request) {
	// A campaign that waits for approval with a list older than a day gets a
	// new one when somebody opens it: the list on the screen is one that can
	// be approved. When this fails the view still comes, and says its age.
	if id, err := strconv.ParseInt(r.PathValue("id"), 10, 64); err == nil {
		if _, err := campaign.Refresh(r.Context(), app.DB, id, app.Now()); err != nil && !errors.Is(err, campaign.ErrNotFound) {
			log.Printf("api: the list of campaign %d was not made anew: %v", id, err)
		}
	}
	if view, ok := app.load(w, r); ok {
		writeJSON(w, http.StatusOK, view)
	}
}

// done answers a request that did what it was asked, with the campaign as
// it is now. When only the reading of the new view fails, the answer is 204:
// what was done is never reported as failed. The screen then waits for the
// live view.
func (app App) done(w http.ResponseWriter, r *http.Request, id int64) {
	view, err := app.Load(r.Context(), app.DB, id, app.Now())
	if err != nil {
		log.Printf("api: campaign %d: done, but the new view could not be read: %v", id, err)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// verdicts is what a campaign makes of each person behind the dots. It is
// not part of the view: the view is sent again at every change, and a line
// for every customer does not belong there.
func (app App) verdicts(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		var verdicts []campaign.Verdict
		if verdicts, err = campaign.Verdicts(r.Context(), app.DB, id, app.Now(), campaign.MaxDots); err == nil {
			writeJSON(w, http.StatusOK, verdicts)
			return
		}
	}
	if _, isNumber := err.(*strconv.NumError); isNumber || errors.Is(err, campaign.ErrNotFound) {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	unexpected(w, err)
}

// textsFor is the texts of a campaign as one person would get them.
func (app App) textsFor(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	person, err2 := strconv.ParseInt(r.PathValue("person"), 10, 64)
	if err != nil || err2 != nil {
		fail(w, http.StatusNotFound, "Kampanya ya da kişi bulunamadı.")
		return
	}
	switch texts, err := campaign.TextsFor(r.Context(), app.DB, id, person, app.Now()); {
	case errors.Is(err, campaign.ErrNotFound):
		fail(w, http.StatusNotFound, "Kampanya ya da kişi bulunamadı.")
	case err != nil:
		unexpected(w, err)
	default:
		writeJSON(w, http.StatusOK, texts)
	}
}

// write starts the writing of the texts: the marketer has seen the audience
// and goes on. Asking again changes nothing.
// withdraw writes down that a customer no longer wants messages on a
// channel, as an unsubscribe link or an answer to an SMS would. A message
// that is still in a queue for them is held back when its turn comes.
func (app App) withdraw(w http.ResponseWriter, r *http.Request) {
	person, err := strconv.ParseInt(r.PathValue("person"), 10, 64)
	channel := r.PathValue("channel")
	if err != nil || (channel != db.SMS && channel != db.Email) {
		fail(w, http.StatusNotFound, "Böyle bir kişi ya da kanal yok.")
		return
	}
	switch found, err := campaign.Withdraw(r.Context(), app.DB, person, channel, app.Now()); {
	case err != nil:
		unexpected(w, err)
	case !found:
		fail(w, http.StatusNotFound, "Böyle bir kişi ya da kanal yok.")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (app App) write(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	var seen campaign.Seen
	if !readJSON(w, r, &seen) {
		return
	}
	switch err := campaign.StartWritingAs(r.Context(), app.DB, id, seen.Version, app.Now()); {
	case errors.Is(err, campaign.ErrNotFound):
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
	case errors.Is(err, campaign.ErrChanged):
		fail(w, http.StatusConflict, "Kampanya bu arada değişti; bu ekran eski hâlini gösteriyordu. Mesaj yazılmadı: yeni kitleye bakıp yeniden geç.")
	case errors.Is(err, campaign.ErrNobody):
		fail(w, http.StatusUnprocessableEntity, "Kitlede kimse yok. Mesaj yazılmadı.")
	case errors.Is(err, campaign.ErrNoAudience):
		fail(w, http.StatusConflict, "Kitle belli olmadan mesaj yazılmaz.")
	case errors.Is(err, campaign.ErrUnconfirmed):
		fail(w, http.StatusConflict, "İstekte yazmayan bir öneri ya da kullanmadığım bir söz var. Sen kabul etmeden mesaj yazılmaz.")
	case errors.Is(err, campaign.ErrUnreachable):
		fail(w, http.StatusUnprocessableEntity, "Kurallara uyanlar var, ama hiçbirine mesaj gidemiyor. Mesaj yazılmadı.")
	case err != nil:
		unexpected(w, err)
	default:
		app.done(w, r, id)
	}
}

// say takes an answer, a choice or an acceptance of the marketer. The plan
// is then made again; the screen sees it through the live view.
func (app App) say(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var said campaign.Said
	if err != nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	if !readJSON(w, r, &said) {
		return
	}
	switch err := campaign.Say(r.Context(), app.DB, id, said); {
	case errors.Is(err, campaign.ErrNotFound):
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
	case errors.Is(err, campaign.ErrSettled):
		fail(w, http.StatusConflict, "Gönderim başladıktan sonra seçimler değişmez. İsteği düzeltip yeni bir kampanya hazırlayabilirsin.")
	case errors.Is(err, campaign.ErrWaits):
		fail(w, http.StatusConflict, waitsForItsHour)
	case errors.Is(err, campaign.ErrChanged):
		fail(w, http.StatusConflict, "Kampanya bu arada değişti. Ekrandaki yeni hâline bakıp yeniden seç.")
	case errors.Is(err, campaign.ErrNoSuch):
		fail(w, http.StatusBadRequest, "Bu cevap kampanyadaki bir soruya ya da seçeneğe karşılık gelmiyor, ya da çok uzun.")
	case err != nil:
		unexpected(w, err)
	default:
		app.done(w, r, id)
	}
}

// changeText stores a text the marketer wrote, or their acceptance of
// something the check found. A text with a hard finding is not stored: the
// answer lists what was found.
func (app App) changeText(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var edit campaign.Edit
	if err != nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	if !readJSON(w, r, &edit) {
		return
	}
	var rejected campaign.Rejected
	switch err := campaign.ChangeText(r.Context(), app.DB, id, r.PathValue("channel"), edit); {
	case errors.Is(err, campaign.ErrNotFound):
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
	case errors.Is(err, campaign.ErrSettled):
		fail(w, http.StatusConflict, "Gönderim başladıktan sonra mesajlar değişmez.")
	case errors.Is(err, campaign.ErrWaits):
		fail(w, http.StatusConflict, waitsForItsHour)
	case errors.Is(err, campaign.ErrChanged):
		fail(w, http.StatusConflict, "Bu metin sen yazarken değişti: başka bir sekmede ya da başka biri kaydetti. Yazdığın kaydedilmedi ve silinmedi; ekrandaki yeni hâline bakıp yeniden kaydedebilirsin.")
	case errors.Is(err, campaign.ErrNoSuch):
		fail(w, http.StatusBadRequest, "Böyle bir mesaj ya da bulgu yok, ya da metin boş.")
	case errors.As(err, &rejected):
		why := ""
		for _, finding := range rejected.Findings {
			why += " " + finding.Text
		}
		fail(w, http.StatusUnprocessableEntity, "Bu metin kaydedilmedi."+why)
	case err != nil:
		unexpected(w, err)
	default:
		app.done(w, r, id)
	}
}

// preview shows a text the marketer is writing as two customers would get
// it. Nothing is stored.
func (app App) preview(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var draft campaign.Draft
	if err != nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	if !readJSON(w, r, &draft) {
		return
	}
	switch preview, err := campaign.PreviewDraft(r.Context(), app.DB, id, r.PathValue("channel"), draft); {
	case errors.Is(err, campaign.ErrNotFound):
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
	case errors.Is(err, campaign.ErrNoSuch):
		fail(w, http.StatusBadRequest, "Bu kampanyada böyle bir mesaj yok.")
	case err != nil:
		unexpected(w, err)
	default:
		writeJSON(w, http.StatusOK, preview)
	}
}

func (app App) approve(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var seen campaign.Approval
	if err != nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	if !readJSON(w, r, &seen) {
		return
	}
	switch err := campaign.Approve(r.Context(), app.DB, id, seen, app.Now()); {
	case errors.Is(err, campaign.ErrNotFound):
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
	case errors.Is(err, campaign.ErrNobody):
		fail(w, http.StatusUnprocessableEntity, "Bu kampanyanın alıcısı yok: kurallara uyan ve izni olan kimse bulunmadı. Hiçbir şey gönderilmedi.")
	case errors.Is(err, campaign.ErrAllHadIt):
		fail(w, http.StatusUnprocessableEntity, "Listedeki herkes bu mesajı daha önce almış: onlara göndermeyince gönderilecek kimse kalmıyor. Hiçbir şey gönderilmedi. Metni değiştirebilir ya da yine de göndermeyi seçebilirsin.")
	case errors.Is(err, campaign.ErrChoose):
		fail(w, http.StatusConflict, "Listedeki bazı kişiler bu mesajı başka bir kampanyayla daha önce almış. Hiçbir şey gönderilmedi; onlara gönderilsin mi, seçip yeniden onayla.")
	case errors.Is(err, campaign.ErrStale):
		// The new list is made now, so that it is what the screen shows next.
		if _, err := campaign.Refresh(r.Context(), app.DB, id, app.Now()); err != nil {
			log.Printf("api: the list of campaign %d was not made anew: %v", id, err)
		}
		fail(w, http.StatusConflict, "Alıcı listesi bir günden eski. Hiçbir şey gönderilmedi; liste yenilendi, yeni listeye bakıp yeniden onayla.")
	case errors.Is(err, campaign.ErrChanged):
		fail(w, http.StatusConflict, "Onayladığın kampanya ya da liste artık bu değil. Hiçbir şey gönderilmedi; ekrandaki yeni hâline bakıp yeniden onayla.")
	case errors.Is(err, campaign.ErrNoSuch):
		fail(w, http.StatusBadRequest, "Daha önce alanlar için seçim ya “gönderme” ya da “yine de gönder” olabilir.")
	case errors.Is(err, campaign.ErrWaits):
		fail(w, http.StatusConflict, "Bu kampanya başka bir saat için onaylandı ve onu bekliyor. Hiçbir şey değişmedi; saati değiştirmek ya da şimdi göndermek için önce vazgeç.")
	case errors.Is(err, campaign.ErrWhen):
		fail(w, http.StatusUnprocessableEntity, "Gönderim saati boş ya da geçmiş. Hiçbir şey gönderilmedi ve hiçbir şey planlanmadı; İstanbul saatiyle ileri bir saat seç.")
	case errors.As(err, &campaign.Rejected{}):
		fail(w, http.StatusUnprocessableEntity, "Mesajlarda düzeltilmesi ya da kabul edilmesi gereken bir şey var. Hiçbir şey gönderilmedi.")
	case err != nil:
		unexpected(w, err)
	default:
		app.done(w, r, id)
	}
}

// waitsForItsHour is what a request to change a campaign is told while the
// campaign waits for the hour it was approved for.
const waitsForItsHour = "Bu kampanya gönderim saatini bekliyor. Değiştirmek için önce Onay adımında vazgeç."

// unschedule takes back the approval of a campaign that waits for its hour.
func (app App) unschedule(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	var seen campaign.Seen
	if !readJSON(w, r, &seen) {
		return
	}
	switch err := campaign.Unschedule(r.Context(), app.DB, id, seen.Version); {
	case errors.Is(err, campaign.ErrNotFound):
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
	case errors.Is(err, campaign.ErrSettled):
		fail(w, http.StatusConflict, "Gönderim başladı; artık vazgeçilemez.")
	case errors.Is(err, campaign.ErrChanged):
		fail(w, http.StatusConflict, "Bu kampanya artık saatini beklemiyor; ekrandaki yeni hâline bak.")
	case err != nil:
		unexpected(w, err)
	default:
		app.done(w, r, id)
	}
}

// stop ends the sending of a campaign for good. What had not gone out does
// not go out; what was on its way is asked about at the sending service.
func (app App) stop(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	switch err := campaign.Stop(r.Context(), app.DB, id); {
	case errors.Is(err, campaign.ErrNotFound):
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
	case errors.Is(err, campaign.ErrNotSending):
		fail(w, http.StatusConflict, "Bu kampanya şu an gönderilmiyor: ya bitti ya da daha önce durduruldu. Hiçbir şey değişmedi.")
	case err != nil:
		unexpected(w, err)
	default:
		app.done(w, r, id)
	}
}

// proof is what the sending service's own ledger says about a campaign,
// beside the app's record. The ledger is asked now, with a timeout; an
// answer that does not come is said, never replaced by the app's own count.
func (app App) proof(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || app.Provider == nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	theirs, err := app.ledgerOf(ctx, id)
	if err != nil {
		log.Printf("api: campaign %d: the provider's ledger could not be read: %v", id, err)
		fail(w, http.StatusBadGateway, "Gönderim servisinin kayıt defteri şu an okunamadı. Sayılar gösterilmiyor; biraz sonra yeniden dene.")
		return
	}
	proof, err := campaign.ProofOf(ctx, app.DB, id, theirs)
	if err != nil {
		unexpected(w, err)
		return
	}
	writeJSON(w, http.StatusOK, proof)
}

// ledgerOf asks the sending service for everything it accepted under the
// tag of a campaign.
func (app App) ledgerOf(ctx context.Context, id int64) ([]campaign.LedgerEntry, error) {
	address := app.Provider.JoinPath("/ledger/entries.json")
	address.RawQuery = url.Values{"tag": {strconv.FormatInt(id, 10)}}.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return nil, err
	}
	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the provider answered %d", answer.StatusCode)
	}
	var theirs []campaign.LedgerEntry
	// A ledger of a hundred thousand lines is about 40 MB; more is not read.
	if err := json.NewDecoder(io.LimitReader(answer.Body, 64<<20)).Decode(&theirs); err != nil {
		return nil, err
	}
	return theirs, nil
}

// bought writes a purchase of a customer, made now, to try what a campaign
// for people who did not buy does with them. It is a trial with a made-up
// customer of the seed, and the screen says so.
func (app App) bought(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	person, err2 := strconv.ParseInt(r.PathValue("person"), 10, 64)
	if err != nil || err2 != nil {
		fail(w, http.StatusNotFound, "Böyle bir kampanya ya da kişi yok.")
		return
	}
	switch found, err := campaign.Bought(r.Context(), app.DB, id, person, app.Now()); {
	case errors.Is(err, campaign.ErrNotFound) || (err == nil && !found):
		fail(w, http.StatusNotFound, "Böyle bir kampanya ya da kişi yok.")
	case err != nil:
		unexpected(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// events is the live view of a campaign, as server-sent events. Each event
// is the complete view, sent when it differs from the last one sent. A
// browser that reconnects, or a page that is reloaded, gets the current view
// first and needs nothing replayed.
func (app App) events(w http.ResponseWriter, r *http.Request) {
	view, ok := app.load(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	flusher := w.(http.Flusher)

	look := time.NewTicker(250 * time.Millisecond)
	defer look.Stop()
	// A comment line now and then keeps idle connections from being closed.
	breathe := time.NewTicker(15 * time.Second)
	defer breathe.Stop()
	var sent []byte
	for {
		if data, _ := json.Marshal(view); !bytes.Equal(data, sent) {
			fmt.Fprintf(w, "event: campaign\ndata: %s\n\n", data)
			flusher.Flush()
			sent = data
		}
		select {
		case <-r.Context().Done():
			return
		case <-breathe.C:
			io.WriteString(w, ": still here\n\n")
			flusher.Flush()
			continue
		case <-look.C:
		}
		// When the database does not answer, the last view stays and the next look tries again.
		if next, err := campaign.Load(r.Context(), app.DB, view.ID, app.Now()); err == nil {
			view = next
		}
	}
}

// load reads the campaign the path names, and answers itself when it cannot.
func (app App) load(w http.ResponseWriter, r *http.Request) (campaign.View, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return campaign.View{}, false
	}
	view, err := campaign.Load(r.Context(), app.DB, id, app.Now())
	if errors.Is(err, campaign.ErrNotFound) {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return campaign.View{}, false
	} else if err != nil {
		unexpected(w, err)
		return campaign.View{}, false
	}
	return view, true
}

// readJSON reads a small JSON body with only the known keys.
func readJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		fail(w, http.StatusBadRequest, "İstek okunamadı ya da çok uzun.")
		return false
	}
	return true
}

func unexpected(w http.ResponseWriter, err error) {
	log.Printf("api: %v", err)
	fail(w, http.StatusInternalServerError, "Sunucuda beklenmeyen bir hata oldu.")
}

func fail(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, campaign.Failure{Error: message})
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(value)
}

func writeStatus(w http.ResponseWriter, code int, status string) {
	writeJSON(w, code, map[string]string{"status": status})
}
