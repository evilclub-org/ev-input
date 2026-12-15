package main

import (
	"net/http"
	"strconv"
	"time"

	"github.com/evilclub-org/kit/evil"
	"github.com/evilclub-org/kit/ui"
)

func (a *app) page(r *http.Request, title, here string, data any) ui.Page {
	return ui.Page{
		Title:   title + " · input",
		Path:    "~" + a.base,
		Here:    "events",
		Sub:     []ui.Link{{Text: "gallery", Href: a.base + "/", Key: "g"}, {Text: "leaderboard", Href: a.base + "/board", Key: "l"}, {Text: "start here", Href: a.base + "/start", Key: "s"}, {Text: "about", Href: a.base + "/about", Key: "a"}},
		SubHere: here,
		Width:   "wide",
		Data:    data,
	}
}

type galleryData struct {
	Projects []project
	Me       string
	Admin    bool
	Ran      string // "16 Oct – 15 Nov 2026", from the import
	Ranked   int
}

func (a *app) gallery(w http.ResponseWriter, r *http.Request) {
	me := evil.UserFrom(r)
	list, err := a.db.projects(me.Handle, me.IsAdmin())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	p := a.page(r, "gallery", "gallery", galleryData{list, me.Handle, me.IsAdmin(), a.ran(), a.db.ranked()})
	p.Title = "input · evil club"
	a.ui.Render(w, r, "gallery", p)
}

func (a *app) board(w http.ResponseWriter, r *http.Request) {
	list, err := a.db.projects("", false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	ranked := []project{}
	for _, p := range list {
		if p.Rank > 0 {
			ranked = append(ranked, p)
		}
	}
	a.ui.Render(w, r, "board", a.page(r, "leaderboard", "leaderboard", ranked))
}

type projectData struct {
	P      project
	Me     string
	Admin  bool
	Ranked int
	Done   string
}

func (a *app) projectPage(w http.ResponseWriter, r *http.Request) {
	me := evil.UserFrom(r)
	p := a.find(w, r)
	if p == nil {
		return
	}
	if p.Hidden != "" && !p.Mine(me.Handle) && !me.IsAdmin() {
		a.notFound(w, r)
		return
	}
	d := projectData{P: *p, Me: me.Handle, Admin: me.IsAdmin(), Ranked: a.db.ranked(), Done: r.URL.Query().Get("done")}
	a.ui.Render(w, r, "project", a.page(r, p.Title, "gallery", d))
}

// hide lets a project's owner take it out of the gallery (and put it back). Admins can too;
// an owner can't undo an admin's hiding.
func (a *app) hide(hide bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me := evil.UserFrom(r)
		p := a.find(w, r)
		if p == nil {
			return
		}
		owner := p.Mine(me.Handle)
		if !owner && !me.IsAdmin() || owner && !me.IsAdmin() && p.Hidden == "admin" {
			http.Error(w, "not yours", http.StatusForbidden)
			return
		}
		who, done := "", "shown"
		if hide {
			who, done = "owner", "hidden"
			if !owner {
				who = "admin"
			}
		}
		if err := a.db.setHidden(p.ID, who); err != nil {
			a.fail(w, r, err)
			return
		}
		http.Redirect(w, r, a.base+"/p/"+strconv.FormatInt(p.ID, 10)+"?done="+done, http.StatusSeeOther)
	}
}

func (a *app) find(w http.ResponseWriter, r *http.Request) *project {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.notFound(w, r)
		return nil
	}
	p, err := a.db.project(id)
	if err != nil {
		a.fail(w, r, err)
		return nil
	}
	if p == nil {
		a.notFound(w, r)
	}
	return p
}

// ran is when input happened, as the import found it: "25 Nov 2026", or "16 Oct – 15 Nov 2026".
func (a *app) ran() string {
	from, err1 := time.Parse(time.DateOnly, a.db.meta("from"))
	to, err2 := time.Parse(time.DateOnly, a.db.meta("to"))
	if err1 != nil || err2 != nil {
		return ""
	}
	if from.Equal(to) {
		return from.Format("2 Jan 2006")
	}
	if from.Year() == to.Year() {
		return from.Format("2 Jan") + " – " + to.Format("2 Jan 2006")
	}
	return from.Format("2 Jan 2006") + " – " + to.Format("2 Jan 2006")
}
