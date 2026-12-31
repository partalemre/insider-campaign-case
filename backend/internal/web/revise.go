package web

import (
	"errors"
	"net/http"
	"strconv"

	"campaign/internal/campaign"
)

// revise changes a text at a wish of the marketer ("daha samimi olsun"). It
// answers when the model has: with the new view, or with the reason why the
// text stands as it was.
func (app App) revise(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var wish campaign.Wish
	if err != nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	if !readJSON(w, r, &wish) {
		return
	}
	app.answerRevision(w, r, id, campaign.Revise(r.Context(), app.DB, app.Reviser, id, r.PathValue("channel"), wish))
}

// goBack puts back the text that stood before the last revision.
func (app App) goBack(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var seen campaign.Seen
	if err != nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	if !readJSON(w, r, &seen) {
		return
	}
	app.answerRevision(w, r, id, campaign.GoBack(r.Context(), app.DB, id, r.PathValue("channel"), seen.Version))
}

func (app App) answerRevision(w http.ResponseWriter, r *http.Request, id int64, err error) {
	var unrevised campaign.Unrevised
	switch {
	case err == nil:
		app.done(w, r, id)
	case errors.As(err, &unrevised):
		fail(w, http.StatusUnprocessableEntity, unrevised.Why)
	case errors.Is(err, campaign.ErrNotFound):
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
	case errors.Is(err, campaign.ErrSettled):
		fail(w, http.StatusConflict, "Gönderim başladıktan sonra mesajlar değişmez.")
	case errors.Is(err, campaign.ErrWaits):
		fail(w, http.StatusConflict, waitsForItsHour)
	case errors.Is(err, campaign.ErrChanged):
		fail(w, http.StatusConflict, "Kampanya bu arada değişti: başka bir sekmede ya da başka biri değiştirdi. Metne dokunulmadı; ekrandaki yeni hâline bakıp yeniden dene.")
	case errors.Is(err, campaign.ErrNoSuch):
		fail(w, http.StatusBadRequest, "Böyle bir mesaj yok, dönülecek eski bir metin yok, ya da yazdığın boş ya da çok uzun.")
	default:
		unexpected(w, err)
	}
}

// second writes, keeps or removes the second texts of an A/B test.
func (app App) second(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var ask campaign.AskSecond
	if err != nil {
		fail(w, http.StatusNotFound, "Kampanya bulunamadı.")
		return
	}
	if !readJSON(w, r, &ask) {
		return
	}
	app.answerRevision(w, r, id, campaign.ChangeSecond(r.Context(), app.DB, app.Reviser, id, ask))
}
