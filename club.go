package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// upkeep asks the club, every few minutes, which authors have joined.
func (a *app) upkeep() {
	for {
		if err := a.syncOwners(); err != nil {
			log.Printf("owners: %v", err)
		}
		time.Sleep(10 * time.Minute)
	}
}

// syncOwners sends site the author hashes this archive holds and gets back the ones that are
// members now. Then it reports the top three, if they've joined; site skips repeats, and an
// admin confirms them before they show.
func (a *app) syncOwners() error {
	if a.key == "" {
		return nil // nothing to prove who we are with; newApp said so in the log
	}
	hashes, err := a.db.hashes()
	if err != nil || len(hashes) == 0 {
		return err
	}
	var owners map[string]string
	if err := a.ask("/_site/claims", map[string]any{"hashes": hashes}, &owners); err != nil {
		return err
	}
	n, err := a.db.setOwners(owners)
	if err != nil {
		return err
	}
	if n > 0 {
		log.Printf("owners: %d projects changed hands", n)
	}
	list, err := a.db.projects("", false)
	if err != nil {
		return err
	}
	type placing struct {
		Handle string `json:"handle"`
		Title  string `json:"title"`
		Note   string `json:"note"`
	}
	top := []placing{}
	for _, p := range list {
		if p.Rank >= 1 && p.Rank <= 3 && p.Handle != "" {
			top = append(top, placing{p.Handle, p.Place() + " place", "input: " + p.Title})
		}
	}
	if len(top) == 0 {
		return nil
	}
	return a.ask("/_site/report", map[string]any{"placings": top}, nil)
}

func (a *app) ask(path string, body, out any) error {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPost, a.site+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Event-Key", a.key)
	res, err := a.web.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", path, res.Status)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out)
}

// entries is what site shows on members' portfolios: their projects, once claimed.
//
//	GET /_event/entries → [{"handle": "…", "title": "…", "note": "3rd of 24", "url": "/events/input/p/12"}]
func (a *app) entries(w http.ResponseWriter, r *http.Request) {
	list, err := a.db.projects("", false)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	type entry struct {
		Handle string `json:"handle"`
		Title  string `json:"title"`
		Note   string `json:"note"`
		URL    string `json:"url"`
	}
	ranked := a.db.ranked()
	out := []entry{}
	for _, p := range list {
		if p.Handle == "" {
			continue
		}
		e := entry{Handle: p.Handle, Title: p.Title, URL: a.base + "/p/" + strconv.FormatInt(p.ID, 10)}
		if p.Rank > 0 {
			e.Note = fmt.Sprintf("%s of %d", p.Place(), ranked)
		}
		out = append(out, e)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

// importGallery copies the old gallery into the archive, once (running it again updates the
// projects and keeps who claimed or hid them). It reads gallery.db without changing it, and
// keeps no email: only a hash, the same one auth sends site when someone joins.
//
//	ev-input import /data/old/gallery.db
func importGallery(dir, path string) error {
	old, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return err
	}
	defer old.Close()
	rows, err := old.Query(`SELECT s.id, s.title, s.owner, s.repo, s.repo_url, s.live_url, s.description, s.readme_excerpt,
		s.status, s.hidden, s.rating, s.comparisons, s.wins, s.losses, s.draws, s.created_at, u.email, u.name
		FROM submissions s JOIN users u ON u.id = s.user_id`)
	if err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	var list []project
	var counted = map[int64]int{}
	for rows.Next() {
		var p project
		var owner, live, desc, excerpt, status, email, name string
		var hidden bool
		var comparisons int
		var at int64
		if err := rows.Scan(&p.ID, &p.Title, &owner, &p.Repo, &p.RepoURL, &live, &desc, &excerpt, &status, &hidden,
			&p.Rating, &comparisons, &p.Wins, &p.Losses, &p.Draws, &at, &email, &name); err != nil {
			rows.Close()
			return err
		}
		p.Repo = owner + "/" + p.Repo
		if p.Title == "" {
			p.Title = p.Repo
		}
		if strings.HasPrefix(live, "https://") && status != "never_deployed" {
			p.LiveURL = live
		}
		p.About = desc
		if p.About == "" {
			p.About = excerpt
		}
		if !strings.HasPrefix(p.RepoURL, "https://") {
			p.RepoURL = "https://github.com/" + p.Repo
		}
		p.Author = firstName(name)
		p.EmailHash = emailHash(email)
		if hidden {
			p.Hidden = "admin"
		}
		p.At = time.Unix(at, 0)
		counted[p.ID] = comparisons
		list = append(list, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// the final places: visible projects that were voted on, best rating first
	sort.SliceStable(list, func(i, j int) bool { return list[i].Rating > list[j].Rating })
	rank := 0
	for i := range list {
		if list[i].Hidden == "" && counted[list[i].ID] > 0 {
			rank++
			list[i].Rank = rank
		}
	}

	db, err := openStore(filepath.Join(dir, "input.db"))
	if err != nil {
		return err
	}
	defer db.db.Close()
	err = db.tx(func(tx *sql.Tx) error {
		for _, p := range list {
			if _, err := tx.Exec(`INSERT INTO projects (`+cols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (id) DO UPDATE SET title = excluded.title, repo = excluded.repo, repo_url = excluded.repo_url,
				live_url = excluded.live_url, about = excluded.about, author = excluded.author, email_hash = excluded.email_hash,
				rating = excluded.rating, wins = excluded.wins, losses = excluded.losses, draws = excluded.draws,
				rank = excluded.rank, at = excluded.at,
				hidden = CASE WHEN projects.hidden = 'owner' THEN 'owner' ELSE excluded.hidden END`,
				p.ID, p.Title, p.Repo, p.RepoURL, p.LiveURL, p.About, p.Author, p.EmailHash, p.Hidden,
				p.Rating, p.Wins, p.Losses, p.Draws, p.Rank, p.At.Unix()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	// When it ran: the day most votes were cast (input was one evening; a straggler voting
	// days later shouldn't stretch it), or the day most projects came in if nobody voted.
	day := busiestDay(old, `SELECT created_at FROM votes`)
	if day == "" {
		day = busiestDay(old, `SELECT created_at FROM submissions`)
	}
	if day != "" {
		db.setMeta("from", day)
		db.setMeta("to", day)
	}
	fmt.Printf("imported %d projects, %d with a final place\n", len(list), rank)
	return nil
}

// busiestDay is the UTC date that most of the query's timestamps fall on, "" if none.
func busiestDay(old *sql.DB, query string) string {
	rows, err := old.Query(query)
	if err != nil {
		return ""
	}
	defer rows.Close()
	var stamps []int64
	for rows.Next() {
		var n int64
		if rows.Scan(&n) == nil {
			stamps = append(stamps, n)
		}
	}
	return mostCommonDay(stamps)
}

// mostCommonDay picks the date most stamps fall on; a tie goes to the earlier date.
func mostCommonDay(stamps []int64) string {
	count := map[string]int{}
	best := ""
	for _, n := range stamps {
		d := oldTime(n).Format(time.DateOnly)
		count[d]++
	}
	for d, c := range count {
		if best == "" || c > count[best] || c == count[best] && d < best {
			best = d
		}
	}
	return best
}

// oldTime reads the old gallery's timestamps: seconds everywhere, except votes, which it
// stored in nanoseconds (time.Now().UnixNano()). Milliseconds and microseconds too, to be safe.
func oldTime(n int64) time.Time {
	switch {
	case n > 1e17:
		return time.Unix(0, n).UTC()
	case n > 1e14:
		return time.UnixMicro(n).UTC()
	case n > 1e11:
		return time.UnixMilli(n).UTC()
	}
	return time.Unix(n, 0).UTC()
}

// firstName is the first word of the name the gallery showed: enough to recognise your own
// project, without putting full names on a public archive.
func firstName(name string) string {
	f := strings.Fields(name)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// emailHash must match auth's: sha256 of the trimmed, lowercased address.
func emailHash(email string) string {
	h := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(h[:])
}
