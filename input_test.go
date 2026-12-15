package main

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/evilclub-org/kit/evil"
)

// oldGallery builds a gallery.db with the old app's own schema.
func oldGallery(t *testing.T) string {
	t.Helper()
	schema, err := os.ReadFile("testdata/gallery_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "gallery.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(string(schema)); err != nil {
		t.Fatal(err)
	}
	oct := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC).Unix()
	nov := time.Date(2026, 11, 15, 20, 0, 0, 0, time.UTC).Unix()
	for _, q := range []string{
		`INSERT INTO users (id, email, name, created_at) VALUES
			(1, 'Ada.Lovelace@Example.org ', 'Ada Lovelace', 0), (2, 'bo@example.org', 'Bo', 0),
			(3, 'cy@example.org', 'Cy Young', 0), (4, 'di@example.org', '', 0)`,
		`INSERT INTO submissions (id, user_id, owner, repo, repo_key, title, description, readme_excerpt, repo_url, live_url,
			status, hidden, rating, comparisons, wins, losses, draws, created_at, updated_at) VALUES
			(10, 1, 'ada', 'knob', 'ada/knob', 'the knob', 'turn it', '', 'https://github.com/ada/knob', 'https://ada.github.io/knob/', 'live', 0, 1100, 9, 6, 3, 0, ?, ?),
			(11, 2, 'bo', 'morse', 'bo/morse', '', '', 'type with one key', 'https://github.com/bo/morse', 'https://bo.github.io/morse/', 'live', 0, 1050, 9, 5, 4, 0, ?, ?),
			(12, 3, 'cy', 'cheat', 'cy/cheat', 'cheater', '', '', 'https://github.com/cy/cheat', 'https://cy.github.io/cheat/', 'live', 1, 1300, 9, 9, 0, 0, ?, ?),
			(13, 4, 'di', 'late', 'di/late', 'too late', '', '', 'https://github.com/di/late', 'http://di.github.io/late/', 'never_deployed', 0, 1000, 0, 0, 0, 0, ?, ?),
			(14, 1, 'ada', 'dial', 'ada/dial', 'the dial', '', '', 'https://github.com/ada/dial', 'https://ada.github.io/dial/', 'live', 0, 990, 9, 2, 7, 0, ?, ?)`,
		`INSERT INTO votes (voter_id, a_id, b_id, lo_id, hi_id, result, k, a_before, b_before, a_after, b_after, created_at)
			VALUES (2, 10, 11, 10, 11, 'a', 32, 1000, 1000, 1016, 984, ?)`,
	} {
		var args []any
		for range strings.Count(q, "?") / 2 {
			args = append(args, oct, oct)
		}
		if strings.Contains(q, "INTO votes") {
			args = []any{nov * 1e9} // the old gallery stored vote times in nanoseconds
		}
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// fakeSite is site's side: who owns which email hash, and the placings it was sent.
type fakeSite struct {
	mu       sync.Mutex
	owners   map[string]string
	placings []string
	badKey   int
}

func (f *fakeSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("X-Event-Key") != "ev_test" {
		f.badKey++
		http.Error(w, "no", http.StatusForbidden)
		return
	}
	switch r.URL.Path {
	case "/_site/claims":
		var in struct{ Hashes []string }
		json.NewDecoder(r.Body).Decode(&in)
		out := map[string]string{}
		for _, h := range in.Hashes {
			if o, ok := f.owners[h]; ok {
				out[h] = o
			}
		}
		json.NewEncoder(w).Encode(out)
	case "/_site/report":
		var in struct {
			Placings []struct{ Handle, Title, Note string }
		}
		json.NewDecoder(r.Body).Decode(&in)
		for _, p := range in.Placings {
			f.placings = append(f.placings, p.Handle+" "+p.Title+" ("+p.Note+")")
		}
		w.Write([]byte(`{"taken":1}`))
	}
}

type testApp struct {
	*app
	dir  string
	h    http.Handler
	site *fakeSite
}

func newTestApp(t *testing.T) *testApp {
	t.Helper()
	dir := t.TempDir()
	if err := importGallery(dir, oldGallery(t)); err != nil {
		t.Fatal(err)
	}
	fs := &fakeSite{owners: map[string]string{}}
	srv := httptest.NewServer(fs)
	t.Cleanup(srv.Close)
	t.Setenv("BASE_PATH", "/events/input")
	t.Setenv("EVENT_KEY", "ev_test")
	t.Setenv("SITE_HOOK", srv.URL)
	a, err := newApp(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.db.Close() })
	return &testApp{app: a, dir: dir, h: a.routes(), site: fs}
}

func (ta *testApp) get(who, path string) *httptest.ResponseRecorder {
	return ta.do(who, "GET", path)
}

func (ta *testApp) do(who, method, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if who != "" {
		handle, role, _ := strings.Cut(who, ".")
		r.Header.Set(evil.HeaderHandle, handle)
		if role == "admin" {
			r.Header.Set(evil.HeaderRole, evil.RoleAdmin)
		}
	}
	w := httptest.NewRecorder()
	ta.h.ServeHTTP(w, r)
	return w
}

func TestImport(t *testing.T) {
	ta := newTestApp(t)
	raw, _ := os.ReadFile(filepath.Join(ta.dir, "input.db"))
	if bytes.Contains(bytes.ToLower(raw), []byte("example.org")) || bytes.Contains(raw, []byte("Lovelace")) {
		t.Fatal("an email or a full name was copied into the archive")
	}
	all, _ := ta.db.projects("", true)
	got := map[int64]project{}
	for _, p := range all {
		got[p.ID] = p
	}
	for id, want := range map[int64]int{10: 1, 11: 2, 14: 3, 12: 0, 13: 0} { // 12 was hidden, 13 got no votes
		if got[id].Rank != want {
			t.Errorf("project %d rank = %d, want %d", id, got[id].Rank, want)
		}
	}
	if p := got[10]; p.Author != "Ada" || p.EmailHash != emailHash("ada.lovelace@example.org") {
		t.Errorf("author %q, hash matches auth's: %v", p.Author, p.EmailHash == emailHash("ada.lovelace@example.org"))
	}
	if got[11].Title != "bo/morse" || got[11].About != "type with one key" {
		t.Errorf("fallbacks: %+v", got[11])
	}
	if got[13].LiveURL != "" || got[12].Hidden != "admin" {
		t.Errorf("never deployed keeps no link (%q); hidden stays hidden (%q)", got[13].LiveURL, got[12].Hidden)
	}
	if ran := ta.ran(); ran != "15 Nov 2026" {
		t.Errorf("ran = %q", ran)
	}
}

func TestOwnersAndPlacings(t *testing.T) {
	ta := newTestApp(t)
	ta.site.owners[emailHash("ada.lovelace@example.org")] = "ada"
	if err := ta.syncOwners(); err != nil {
		t.Fatal(err)
	}
	if p, _ := ta.db.project(10); p.Handle != "ada" {
		t.Fatalf("not claimed: %+v", p)
	}
	if got := strings.Join(ta.site.placings, "|"); got != "ada 1st place (input: the knob)|ada 3rd place (input: the dial)" {
		t.Errorf("placings = %s", got)
	}
	if !strings.Contains(ta.get("", "/events/input/").Body.String(), `href="/members/ada">@ada</a>`) {
		t.Error("the gallery doesn't show the owner")
	}
	var entries []map[string]string
	json.Unmarshal(ta.get("", "/_event/entries").Body.Bytes(), &entries)
	if len(entries) != 2 || entries[0]["handle"] != "ada" || entries[0]["note"] != "1st of 3" || entries[0]["url"] != "/events/input/p/10" {
		t.Errorf("entries = %v", entries)
	}

	// the owner hides one, then leaves the club: it goes back to the old name, and back in the gallery
	if w := ta.do("ada", "POST", "/events/input/p/14/hide"); w.Code != http.StatusSeeOther {
		t.Fatalf("hide = %d", w.Code)
	}
	if ta.get("", "/events/input/p/14").Code != http.StatusNotFound || ta.get("ada", "/events/input/p/14").Code != 200 {
		t.Error("hidden: strangers must not see it, the owner must")
	}
	delete(ta.site.owners, emailHash("ada.lovelace@example.org"))
	ta.syncOwners()
	if p, _ := ta.db.project(14); p.Handle != "" || p.Hidden != "" {
		t.Errorf("after leaving: %+v", p)
	}
}

func TestReimportKeepsClaims(t *testing.T) {
	ta := newTestApp(t)
	ta.site.owners[emailHash("bo@example.org")] = "bo"
	ta.syncOwners()
	ta.do("bo", "POST", "/events/input/p/11/hide")
	ta.db.db.Close()
	if err := importGallery(ta.dir, oldGallery(t)); err != nil {
		t.Fatal(err)
	}
	db, _ := openStore(filepath.Join(ta.dir, "input.db"))
	defer db.db.Close()
	if p, _ := db.project(11); p.Handle != "bo" || p.Hidden != "owner" {
		t.Errorf("re-import lost the claim or the hiding: %+v", p)
	}
}

func TestWhoMayHide(t *testing.T) {
	ta := newTestApp(t)
	ta.site.owners[emailHash("bo@example.org")] = "bo"
	ta.syncOwners()
	for _, c := range []struct {
		who, path string
		want      int
	}{
		{"", "/events/input/p/11/hide", http.StatusForbidden},
		{"ada", "/events/input/p/11/hide", http.StatusForbidden},
		{"boss.admin", "/events/input/p/11/hide", http.StatusSeeOther},
		{"bo", "/events/input/p/11/show", http.StatusForbidden}, // an admin hid it
		{"boss.admin", "/events/input/p/11/show", http.StatusSeeOther},
		{"bo", "/events/input/p/11/hide", http.StatusSeeOther},
		{"bo", "/events/input/p/11/show", http.StatusSeeOther},
		{"bo", "/events/input/p/999/hide", http.StatusNotFound},
	} {
		if w := ta.do(c.who, "POST", c.path); w.Code != c.want {
			t.Errorf("%q POST %s = %d, want %d", c.who, c.path, w.Code, c.want)
		}
	}
	r := httptest.NewRequest("POST", "/events/input/p/11/hide", nil)
	r.Header.Set(evil.HeaderHandle, "bo")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	ta.h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("cross-site POST = %d", w.Code)
	}
}

func TestPages(t *testing.T) {
	ta := newTestApp(t)
	for path, want := range map[string]int{
		"/events/input": http.StatusMovedPermanently, "/events/input/": 200, "/events/input/board": 200,
		"/events/input/p/10": 200, "/events/input/p/12": 404, "/events/input/p/nope": 404, "/events/input/zzz": 404,
	} {
		if w := ta.get("", path); w.Code != want {
			t.Errorf("GET %s = %d, want %d", path, w.Code, want)
		}
	}
	if ta.get("boss.admin", "/events/input/p/12").Code != 200 {
		t.Error("admins see hidden projects")
	}
	w := ta.get("", "/events/input/")
	body := w.Body.String()
	if strings.Contains(body, "cheater") || !strings.Contains(body, `data-src="https://ada.github.io/knob/"`) || strings.Contains(body, "http://di.github.io") {
		t.Error("gallery shows a hidden project, or an unsafe preview")
	}
	if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-src https:") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("csp = %s", csp)
	}
	board := ta.get("", "/events/input/board").Body.String()
	if strings.Index(board, "the knob") > strings.Index(board, "the dial") || strings.Contains(board, "too late") {
		t.Error("leaderboard order or contents")
	}
}

func TestEmptyArchive(t *testing.T) {
	t.Setenv("EVENT_KEY", "")
	a, err := newApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.db.Close()
	h := a.routes()
	for _, path := range []string{"/events/input/", "/events/input/board", "/events/input/about", "/events/input/start", "/_event/entries"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		body, _ := io.ReadAll(w.Body)
		if w.Code != 200 || bytes.Contains(body, []byte("null")) {
			t.Errorf("%s = %d %s", path, w.Code, body)
		}
	}
	if err := a.syncOwners(); err != nil {
		t.Errorf("with no key, syncing must do nothing: %v", err)
	}
}

func TestPlace(t *testing.T) {
	for n, want := range map[int]string{0: "", 1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 22: "22nd", 101: "101st", 111: "111th"} {
		if got := (project{Rank: n}).Place(); got != want {
			t.Errorf("Place(%d) = %q", n, got)
		}
	}
}

func TestStartAndAbout(t *testing.T) {
	ta := newTestApp(t)
	start := ta.get("", "/events/input/start")
	if start.Code != 200 || !strings.Contains(start.Body.String(), "evil-input.zip") || !strings.Contains(start.Body.String(), "submitting and voting are closed") {
		t.Errorf("start = %d", start.Code)
	}
	about := ta.get("", "/events/input/about").Body.String()
	if !strings.Contains(about, "the knob") || strings.Contains(about, "cheater") {
		t.Error("about shows the top 3, and nothing hidden")
	}

	// The starter files: plain text one by one (so index.html never runs on our origin)…
	for _, f := range starterFiles {
		w := ta.get("", "/events/input/starter/"+f)
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
			t.Errorf("%s = %d %s", f, w.Code, w.Header().Get("Content-Type"))
		}
	}
	for _, bad := range []string{"main.go", "input.db", "x"} {
		if w := ta.get("", "/events/input/starter/"+bad); w.Code != 404 {
			t.Errorf("starter/%s = %d", bad, w.Code)
		}
	}
	// …and together as a zip with an evil-input/ folder, like the old gallery handed out.
	w := ta.get("", "/events/input/starter/evil-input.zip")
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("zip: %v %s", err, w.Header().Get("Content-Type"))
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if strings.Join(names, " ") != "evil-input/index.html evil-input/README.md evil-input/SHIP_CHECKLIST.md" {
		t.Errorf("zip holds %v", names)
	}
}

func TestOldTime(t *testing.T) {
	want := time.Date(2026, 11, 25, 19, 30, 0, 0, time.UTC)
	for _, n := range []int64{want.Unix(), want.UnixMilli(), want.UnixMicro(), want.UnixNano()} {
		if got := oldTime(n); !got.Equal(want) {
			t.Errorf("oldTime(%d) = %v", n, got)
		}
	}
}

func TestMostCommonDay(t *testing.T) {
	at := func(d, h int) int64 { return time.Date(2026, 11, d, h, 0, 0, 0, time.UTC).UnixNano() }
	// an evening of votes, and one straggler two days later
	if got := mostCommonDay([]int64{at(25, 17), at(25, 18), at(25, 18), at(27, 9)}); got != "2026-11-25" {
		t.Errorf("got %s", got)
	}
	if got := mostCommonDay([]int64{at(26, 1), at(25, 1)}); got != "2026-11-25" {
		t.Errorf("a tie goes to the earlier day, got %s", got)
	}
	if got := mostCommonDay(nil); got != "" {
		t.Errorf("no stamps, got %q", got)
	}
}
