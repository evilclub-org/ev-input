package main

import (
	"archive/zip"
	"bytes"
	"embed"
	"net/http"
	"time"
)

// The starter people downloaded on the day, unchanged: index.html, README.md and
// SHIP_CHECKLIST.md. Served one by one as plain text, and together as evil-input.zip.
//
//go:embed starter
var starterFS embed.FS

var starterFiles = []string{"index.html", "README.md", "SHIP_CHECKLIST.md"}

const starterZip = "evil-input.zip"

// zipStarter packs the starter into an evil-input/ folder, the way the old gallery handed it out.
func zipStarter() ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	when := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC) // fixed, so the zip is the same every time
	for _, name := range starterFiles {
		b, err := starterFS.ReadFile("starter/" + name)
		if err != nil {
			return nil, err
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: "evil-input/" + name, Method: zip.Deflate, Modified: when})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(b); err != nil {
			return nil, err
		}
	}
	err := zw.Close()
	return buf.Bytes(), err
}

func (a *app) starterFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if name == starterZip {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+starterZip+`"`)
		w.Write(a.zip)
		return
	}
	for _, f := range starterFiles {
		if f == name {
			b, _ := starterFS.ReadFile("starter/" + f)
			// Plain text, so index.html shows as code here instead of running on this origin.
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Write(b)
			return
		}
	}
	a.notFound(w, r)
}

type startData struct {
	Zip, Index, Readme string
}

func (a *app) start(w http.ResponseWriter, r *http.Request) {
	index, _ := starterFS.ReadFile("starter/index.html")
	readme, _ := starterFS.ReadFile("starter/README.md")
	a.ui.Render(w, r, "start", a.page(r, "start here", "start here", startData{starterZip, string(index), string(readme)}))
}

type aboutData struct {
	Ran      string
	Projects int
	Ranked   int
	Top      []project
}

func (a *app) about(w http.ResponseWriter, r *http.Request) {
	list, err := a.db.projects("", false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	d := aboutData{Ran: a.ran(), Projects: len(list), Ranked: a.db.ranked(), Top: []project{}}
	for _, p := range list {
		if p.Rank > 0 && p.Rank <= 3 {
			d.Top = append(d.Top, p)
		}
	}
	a.ui.Render(w, r, "about", a.page(r, "about", "about", d))
}
