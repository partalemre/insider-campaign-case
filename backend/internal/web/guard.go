package web

import (
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The policies say what a browser may load for a page and that no other site
// may show it in a frame. The app needs only its own files and its own API;
// no form of it is ever sent by the browser itself. The ledger is a page
// without scripts, written by the provider, with its style inside it; it has
// one form, the panel that switches a fault on, and that form goes to this
// server and nowhere else.
const (
	appPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self'; connect-src 'self'; " +
		"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	ledgerPolicy = "default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; " +
		"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
)

// Guard stands in front of everything the server serves. It answers only
// when it is asked for as localhost or 127.0.0.1, on any port, or by one of
// extraNames (separated by spaces). Without that, another site could point its
// own name at this machine, and the browser would take the app for a part of
// that site. A request that changes something must also come from the app's
// own page; one that says nothing about where it comes from is not from a
// browser and passes.
//
// Every answer says which build of the page the server has, so that a tab
// that was opened with an older one can reload itself.
func Guard(next http.Handler, extraNames, build string) http.Handler {
	names := append(strings.Fields(extraNames), "localhost", "127.0.0.1")
	sameSite := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Content-Security-Policy", appPolicy)
		if r.URL.Path == "/ledger" {
			header.Set("Content-Security-Policy", ledgerPolicy)
		}
		if build != "" {
			header.Set("X-Page-Build", build)
		}
		if !named(r.Host, names) {
			log.Printf("guard: refused a request for the host %.100q", r.Host)
			fail(w, http.StatusForbidden, "Uygulama yalnız localhost ya da 127.0.0.1 adresinden açılır.")
			return
		}
		if err := sameSite.Check(r); err != nil {
			log.Printf("guard: refused a %.20q from the origin %.100q", r.Method, r.Header.Get("Origin"))
			fail(w, http.StatusForbidden, "Bu istek başka bir siteden geldi.")
			return
		}
		if r.URL.Path == "/" {
			// Asked for again every time. By its build and not by its date: an
			// older build that is put back must not pass for "not changed".
			header.Set("Cache-Control", "no-cache")
			if build != "" {
				header.Set("ETag", `"`+build+`"`)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// named says whether host, with or without a port, is exactly one of the
// names. Browsers write a name in small letters, so no other spelling is let in.
func named(host string, names []string) bool {
	address, err := url.Parse("http://" + host)
	return err == nil && address.Host == host && slices.Contains(names, address.Hostname())
}

var buildInPage = regexp.MustCompile(`<meta name="build" content="([\w-]+)">`)

// BuildOf reads the id that the build wrote into the page (vite.config.ts).
// It is empty when the page has none; then nothing is said about it.
func BuildOf(pageDir string) string {
	page, err := os.ReadFile(filepath.Join(pageDir, "index.html"))
	if err != nil {
		log.Printf("the page: %v", err)
	}
	if found := buildInPage.FindSubmatch(page); found != nil {
		return string(found[1])
	}
	log.Print("the page does not say which build it is; open tabs will not reload themselves after an update")
	return ""
}
