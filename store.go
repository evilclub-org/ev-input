package main

import (
	"database/sql"
	"errors"
	"time"

	_ "modernc.org/sqlite"
)

// The archive keeps what the gallery showed and nothing more: no emails, no votes, no
// sessions. A project's author is a hash of their email until the club says whose it is.
const schema = `
CREATE TABLE IF NOT EXISTS projects (
  id         INTEGER PRIMARY KEY,         -- the old gallery's submission id
  title      TEXT NOT NULL,
  repo       TEXT NOT NULL,               -- owner/name on GitHub
  repo_url   TEXT NOT NULL,
  live_url   TEXT NOT NULL DEFAULT '',    -- https only; '' = never came up
  about      TEXT NOT NULL DEFAULT '',    -- description, or the start of the README
  author     TEXT NOT NULL DEFAULT '',    -- first name as the gallery showed it, until claimed
  email_hash TEXT NOT NULL DEFAULT '',
  handle     TEXT NOT NULL DEFAULT '',    -- the member it belongs to, once they've joined
  hidden     TEXT NOT NULL DEFAULT '',    -- '' | owner | admin
  rating     REAL NOT NULL DEFAULT 1000,
  wins       INTEGER NOT NULL DEFAULT 0,
  losses     INTEGER NOT NULL DEFAULT 0,
  draws      INTEGER NOT NULL DEFAULT 0,
  rank       INTEGER NOT NULL DEFAULT 0,  -- final place; 0 = no votes, or hidden at the end
  at         INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
`

type store struct {
	db  *sql.DB
	now func() time.Time
}

func openStore(path string) (*store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &store{db: db, now: time.Now}, nil
}

type project struct {
	ID                   int64
	Title, Repo, RepoURL string
	LiveURL, About       string
	Author, EmailHash    string
	Handle, Hidden       string
	Rating               float64
	Wins, Losses, Draws  int
	Rank                 int
	At                   time.Time
}

// By is how the project's author is shown: their handle once claimed, else the old name.
func (p project) By() string {
	if p.Handle != "" {
		return "@" + p.Handle
	}
	if p.Author != "" {
		return p.Author
	}
	return "someone"
}

// Mine: the visitor made this.
func (p project) Mine(handle string) bool { return handle != "" && p.Handle == handle }

// Place is "1st", "2nd", "3rd", "4th" … or "".
func (p project) Place() string {
	if p.Rank == 0 {
		return ""
	}
	suffix := "th"
	if p.Rank%100 < 11 || p.Rank%100 > 13 {
		switch p.Rank % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return itoa(p.Rank) + suffix
}

const cols = `id, title, repo, repo_url, live_url, about, author, email_hash, handle, hidden, rating, wins, losses, draws, rank, at`

func scan(row interface{ Scan(...any) error }) (project, error) {
	var p project
	var at int64
	err := row.Scan(&p.ID, &p.Title, &p.Repo, &p.RepoURL, &p.LiveURL, &p.About, &p.Author, &p.EmailHash, &p.Handle,
		&p.Hidden, &p.Rating, &p.Wins, &p.Losses, &p.Draws, &p.Rank, &at)
	p.At = time.Unix(at, 0)
	return p, err
}

// projects in final order: ranked first, then the rest, newest first. withHidden is for
// admins; owners see their own hidden ones too.
func (s *store) projects(viewer string, admin bool) ([]project, error) {
	rows, err := s.db.Query(`SELECT `+cols+` FROM projects
		WHERE hidden = '' OR ? OR (handle != '' AND handle = ?)
		ORDER BY rank = 0, rank, at DESC`, admin, viewer)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []project{}
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *store) project(id int64) (*project, error) {
	p, err := scan(s.db.QueryRow(`SELECT `+cols+` FROM projects WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// ranked counts the projects that got a final place.
func (s *store) ranked() int {
	var n int
	s.db.QueryRow(`SELECT count(*) FROM projects WHERE rank > 0`).Scan(&n)
	return n
}

func (s *store) setHidden(id int64, who string) error {
	_, err := s.db.Exec(`UPDATE projects SET hidden = ? WHERE id = ?`, who, id)
	return err
}

// hashes lists every author hash, for asking the club who they belong to.
func (s *store) hashes() ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT email_hash FROM projects WHERE email_hash != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var h string
		rows.Scan(&h)
		out = append(out, h)
	}
	return out, rows.Err()
}

// setOwners applies the club's answer: hash -> handle. A hash it didn't answer for has no
// member (any more), so its projects go back to the old name.
func (s *store) setOwners(owners map[string]string) (changed int, err error) {
	err = s.tx(func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT id, email_hash, handle FROM projects WHERE email_hash != ''`)
		if err != nil {
			return err
		}
		type change struct {
			id     int64
			handle string
		}
		var todo []change
		for rows.Next() {
			var id int64
			var hash, handle string
			rows.Scan(&id, &hash, &handle)
			if owners[hash] != handle {
				todo = append(todo, change{id, owners[hash]})
			}
		}
		rows.Close()
		for _, c := range todo {
			// a project its old owner hid stays hidden only while it's theirs
			if _, err := tx.Exec(`UPDATE projects SET handle = ?, hidden = CASE WHEN hidden = 'owner' AND ? = '' THEN '' ELSE hidden END WHERE id = ?`,
				c.handle, c.handle, c.id); err != nil {
				return err
			}
		}
		changed = len(todo)
		return nil
	})
	return changed, err
}

func (s *store) meta(key string) string {
	var v string
	s.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	return v
}

func (s *store) setMeta(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *store) tx(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}
