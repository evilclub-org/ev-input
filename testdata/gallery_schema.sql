-- The old gallery's schema, copied from its store.go, so the import is tested against it.
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY,
  email TEXT NOT NULL UNIQUE COLLATE NOCASE,
  name TEXT NOT NULL,
  source TEXT NOT NULL DEFAULT 'gallery',   -- 'signup' = imported from the club sign-up list
  signup_id TEXT NOT NULL DEFAULT '',
  banned INTEGER NOT NULL DEFAULT 0,
  votes_used INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  last_login INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS sessions (
  hash BLOB PRIMARY KEY,                    -- sha256 of the cookie token; the token itself is never stored
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS login_tokens (
  hash BLOB PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at INTEGER NOT NULL,
  used_at INTEGER
);
CREATE TABLE IF NOT EXISTS submissions (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  owner TEXT NOT NULL,
  repo TEXT NOT NULL,
  repo_key TEXT NOT NULL UNIQUE,            -- lower(owner/repo): one account per repo
  title TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  readme_excerpt TEXT NOT NULL DEFAULT '',
  repo_url TEXT NOT NULL,
  live_url TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  status_note TEXT NOT NULL DEFAULT '',
  hidden INTEGER NOT NULL DEFAULT 0,
  rating REAL NOT NULL DEFAULT 1000,
  comparisons INTEGER NOT NULL DEFAULT 0,
  wins INTEGER NOT NULL DEFAULT 0,
  losses INTEGER NOT NULL DEFAULT 0,
  draws INTEGER NOT NULL DEFAULT 0,
  pending_since INTEGER NOT NULL DEFAULT 0,
  checked_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS submissions_user ON submissions(user_id);
CREATE TABLE IF NOT EXISTS votes (
  id INTEGER PRIMARY KEY,
  voter_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  a_id INTEGER NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
  b_id INTEGER NOT NULL REFERENCES submissions(id) ON DELETE CASCADE,
  lo_id INTEGER NOT NULL,
  hi_id INTEGER NOT NULL,
  result TEXT NOT NULL CHECK (result IN ('a','b','draw')),
  k REAL NOT NULL,
  a_before REAL NOT NULL, b_before REAL NOT NULL,
  a_after REAL NOT NULL, b_after REAL NOT NULL,
  created_at INTEGER NOT NULL,
  UNIQUE (voter_id, lo_id, hi_id)
);
