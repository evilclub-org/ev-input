// input: the club's first event, a gallery of tiny 800×400 inputs, kept as an archive.
// Voting has ended; what's left is the gallery, the final leaderboard, and each project's
// way back to its maker once they join the club.
package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/evilclub-org/kit/evil"
	"github.com/evilclub-org/kit/ui"
)

//go:embed all:templates
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

type app struct {
	db   *store
	ui   *ui.Site
	base string // /events/input
	site string // where site listens inside the network, http://site:8080
	key  string // EVENT_KEY: proves to site that this is the input event
	web  *http.Client
	zip  []byte // the starter as evil-input.zip
}

func main() {
	dir := evil.Env("DATA_DIR", "data")
	if len(os.Args) > 1 && os.Args[1] == "import" {
		if len(os.Args) != 3 {
			log.Fatal("usage: ev-input import gallery.db")
		}
		if err := importGallery(dir, os.Args[2]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && strings.TrimLeft(os.Args[1], "-") == "healthcheck" {
		os.Exit(evil.Healthcheck(":" + evil.Env("PORT", "8080")))
	}
	a, err := newApp(dir)
	if err != nil {
		log.Fatal(err)
	}
	go a.upkeep()
	evil.Run(a.routes())
}

func newApp(dir string) (*app, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	db, err := openStore(filepath.Join(dir, "input.db"))
	if err != nil {
		return nil, err
	}
	a := &app{
		db:   db,
		base: evil.Base(),
		site: strings.TrimSuffix(evil.Env("SITE_HOOK", "http://site:8080"), "/"),
		key:  evil.Env("EVENT_KEY", ""),
		web:  &http.Client{Timeout: 20 * time.Second},
	}
	if a.base == "" {
		a.base = "/events/input"
	}
	if a.key == "" {
		log.Print("EVENT_KEY is not set: the archive shows, but projects can't find their owners. Add the event in site's admin → events and copy its key here.")
	}
	if a.zip, err = zipStarter(); err != nil {
		return nil, err
	}
	tmpl, _ := fs.Sub(templateFS, "templates")
	a.ui, err = ui.New(ui.Config{Base: a.base}, tmpl, "*.html")
	return a, err
}

func (a *app) routes() http.Handler {
	b := a.base
	mux := http.NewServeMux()
	a.ui.Mount(mux)
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET "+b+"/static/", http.StripPrefix(b+"/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET "+b, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, b+"/", http.StatusMovedPermanently) })
	mux.HandleFunc("GET "+b+"/{$}", a.gallery)
	mux.HandleFunc("GET "+b+"/board", a.board)
	mux.HandleFunc("GET "+b+"/start", a.start)
	mux.HandleFunc("GET "+b+"/starter/{file}", a.starterFile)
	mux.HandleFunc("GET "+b+"/about", a.about)
	mux.HandleFunc("GET "+b+"/p/{id}", a.projectPage)
	mux.HandleFunc("POST "+b+"/p/{id}/hide", a.hide(true))
	mux.HandleFunc("POST "+b+"/p/{id}/show", a.hide(false))
	mux.HandleFunc("GET /_event/entries", a.entries) // site asks, over the internal network
	mux.HandleFunc("/", a.notFound)

	h := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		// Previews are other people's pages: https only, and the iframe's sandbox (scripts,
		// nothing else) keeps them away from this page and the visitor's login.
		hd.Set("Content-Security-Policy", "frame-src https:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
		h.ServeHTTP(w, r)
	})
}

func (a *app) notFound(w http.ResponseWriter, r *http.Request) {
	a.ui.RenderStatus(w, r, http.StatusNotFound, "missing", a.page(r, "not here", "", nil))
}

func (a *app) fail(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, "something broke on our side", http.StatusInternalServerError)
}

func itoa(n int) string { return strconv.Itoa(n) }
