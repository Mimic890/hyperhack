// Package store keeps per-post metrics, votes and search stats in SQLite.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver "sqlite"
)

// FileName is the database file inside DATA_DIR.
const FileName = "hyperhack.db"

// Metric names in the counters table. Labels come from fixed lists or post content.
const (
	View     = "view"     // label ""
	ReadSecs = "read_s"   // label "": seconds, summed per view and clamped first
	ReadView = "read_n"   // label "": views that reported any reading time
	Depth    = "depth"    // label "25" / "50" / "75" / "100"
	Source   = "source"   // label: fixed source list
	Device   = "device"   // label: mobile / tablet / desktop
	Lang     = "lang"     // label: UI language
	Theme    = "theme"    // label: light / dark
	Outbound = "outbound" // label: a host linked from the post
	Copy     = "copy"     // label ""
	VoteCast = "vote"     // label "like": likes cast, for like trends
)

// Day is the UTC calendar day used for daily rows.
func Day(t time.Time) string { return t.UTC().Format(time.DateOnly) }

const schema = `
CREATE TABLE IF NOT EXISTS counters (
	slug TEXT NOT NULL, metric TEXT NOT NULL, label TEXT NOT NULL, n INTEGER NOT NULL,
	PRIMARY KEY (slug, metric, label)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS daily_views (
	day TEXT NOT NULL, slug TEXT NOT NULL, n INTEGER NOT NULL,
	PRIMARY KEY (day, slug)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS votes (
	user_id TEXT NOT NULL, slug TEXT NOT NULL,
	PRIMARY KEY (user_id, slug)) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS votes_slug ON votes (slug);
CREATE TABLE IF NOT EXISTS searches (
	query TEXT PRIMARY KEY, n INTEGER NOT NULL, zero INTEGER NOT NULL, day TEXT NOT NULL) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY, email TEXT NOT NULL, name TEXT NOT NULL, role TEXT NOT NULL, created INTEGER NOT NULL) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL, csrf TEXT NOT NULL,
	created INTEGER NOT NULL, expires INTEGER NOT NULL, remember INTEGER NOT NULL) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS sessions_user ON sessions (user_id);
CREATE TABLE IF NOT EXISTS user_tokens (
	token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL, kind TEXT NOT NULL, expires INTEGER NOT NULL) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS user_tokens_kind ON user_tokens (kind, expires);
CREATE INDEX IF NOT EXISTS user_tokens_user ON user_tokens (user_id);
CREATE TABLE IF NOT EXISTS user_2fa (
	user_id TEXT PRIMARY KEY,
	method TEXT NOT NULL DEFAULT '',
	totp_secret TEXT NOT NULL DEFAULT '',
	totp_last_step INTEGER NOT NULL DEFAULT 0,
	recovery TEXT NOT NULL DEFAULT '[]',
	pending_secret TEXT NOT NULL DEFAULT '',
	pending_hash TEXT NOT NULL DEFAULT '',
	pending_expires INTEGER NOT NULL DEFAULT 0,
	pending_sent INTEGER NOT NULL DEFAULT 0) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS mfa_challenges (
	token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL, method TEXT NOT NULL,
	code_hash TEXT NOT NULL DEFAULT '', code_sent INTEGER NOT NULL DEFAULT 0,
	attempts INTEGER NOT NULL DEFAULT 0, remember INTEGER NOT NULL,
	next TEXT NOT NULL DEFAULT '', expires INTEGER NOT NULL) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS user_views (
	user_id TEXT NOT NULL, slug TEXT NOT NULL, PRIMARY KEY (user_id, slug)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS daily_stats (
	day TEXT NOT NULL, slug TEXT NOT NULL,
	views INTEGER NOT NULL DEFAULT 0, likes INTEGER NOT NULL DEFAULT 0,
	reads INTEGER NOT NULL DEFAULT 0, read_s INTEGER NOT NULL DEFAULT 0,
	finished INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (day, slug)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS daily_uniques (
	day TEXT PRIMARY KEY, n INTEGER NOT NULL) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS rum (
	day TEXT NOT NULL, slug TEXT NOT NULL, metric TEXT NOT NULL,
	n INTEGER NOT NULL, sum INTEGER NOT NULL, buckets TEXT NOT NULL,
	PRIMARY KEY (day, slug, metric)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS webdav_passwords (
	user_id TEXT PRIMARY KEY, hash TEXT NOT NULL, created INTEGER NOT NULL) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS http_daily (
	day TEXT NOT NULL, route TEXT NOT NULL,
	n INTEGER NOT NULL, sum REAL NOT NULL, buckets TEXT NOT NULL,
	PRIMARY KEY (day, route)) WITHOUT ROWID;
PRAGMA user_version = 4;
`

// Store is safe for concurrent use.
type Store struct {
	db  *sql.DB
	log *slog.Logger // component store
}

// Open creates or opens dir/hyperhack.db with mode 0600, WAL and a busy timeout.
func Open(dir string, log *slog.Logger) (*Store, error) {
	path := filepath.Join(dir, FileName)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	_ = f.Close()
	if err := os.Chmod(path, 0o600); err != nil { // also fixes a file created by hand
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; reads are small
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Votes were anonymous (vid) before accounts: the rows are dropped (counters stay),
	// so the table must go before the schema recreates it for user ids.
	if err := migrateVotes(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate votes: %w", err)
	}
	var oldVer int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&oldVer); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("schema version: %w", err)
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if oldVer < 3 {
		// The per-post daily table arrived with analytics; seed its views from daily_views.
		if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO daily_stats (day, slug, views)
			SELECT day, slug, n FROM daily_views`); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("seed daily stats: %w", err)
		}
	}
	if !hasColumn(ctx, db, "user_2fa", "totp_last_step") {
		if _, err := db.ExecContext(ctx, `ALTER TABLE user_2fa ADD COLUMN totp_last_step INTEGER NOT NULL DEFAULT 0`); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("add totp_last_step: %w", err)
		}
	}
	// Older databases kept dislike counters; only "like" remains.
	if _, err := db.ExecContext(ctx, `DELETE FROM counters WHERE metric = ? AND label <> 'like'`, VoteCast); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("clean vote counters: %w", err)
	}
	return &Store{db: db, log: log.With("component", "store")}, nil
}

// hasColumn reports whether table already has the named column.
func hasColumn(ctx context.Context, db *sql.DB, table, column string) bool {
	rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return false
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil && name == column {
			return true
		}
	}
	return false
}

// migrateVotes drops the anonymous votes table from older databases. Like counters stay.
func migrateVotes(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info('votes')`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	anonymous := false
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		if name == "vid" {
			anonymous = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if anonymous {
		_, err = db.ExecContext(ctx, `DROP TABLE votes`)
	}
	return err
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Inc adds N to one counter.
type Inc struct {
	Slug, Metric, Label string
	N                   int64
}

// Add applies counter increments in one transaction. View increments also go to the daily table.
func (s *Store) Add(ctx context.Context, day string, incs ...Inc) error {
	if len(incs) == 0 {
		return nil
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, in := range incs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO counters (slug, metric, label, n) VALUES (?, ?, ?, ?)
				ON CONFLICT (slug, metric, label) DO UPDATE SET n = n + excluded.n`, in.Slug, in.Metric, in.Label, in.N); err != nil {
				return err
			}
			if err := addDaily(ctx, tx, day, in); err != nil {
				return err
			}
		}
		return nil
	})
	s.log.Debug("counters added", "rows", len(incs), "err", err)
	return s.fail("add counters", err)
}

// addDaily keeps the permanent daily tables in step with the counters:
// per post and day views, likes, reading time and finished reads; site-wide uniques.
func addDaily(ctx context.Context, tx *sql.Tx, day string, in Inc) error {
	if in.Metric == View {
		if _, err := tx.ExecContext(ctx, `INSERT INTO daily_views (day, slug, n) VALUES (?, ?, ?)
			ON CONFLICT (day, slug) DO UPDATE SET n = n + excluded.n`, day, in.Slug, in.N); err != nil {
			return err
		}
	}
	const up = `INSERT INTO daily_stats (day, slug, %s) VALUES (?, ?, ?)
		ON CONFLICT (day, slug) DO UPDATE SET %s = %s + excluded.%s`
	col := ""
	switch {
	case in.Metric == View:
		col = "views"
	case in.Metric == VoteCast && in.Label == "like":
		col = "likes"
	case in.Metric == ReadView:
		col = "reads"
	case in.Metric == ReadSecs:
		col = "read_s"
	case in.Metric == Depth && in.Label == "100":
		col = "finished"
	case in.Metric == Uniques:
		_, err := tx.ExecContext(ctx, `INSERT INTO daily_uniques (day, n) VALUES (?, ?)
			ON CONFLICT (day) DO UPDATE SET n = n + excluded.n`, day, in.N)
		return err
	}
	if col == "" {
		return nil
	}
	// col is one of the literals above, never input.
	_, err := tx.ExecContext(ctx, fmt.Sprintf(up, col, col, col, col), day, in.Slug, in.N)
	return err
}

// Total is one counter value.
type Total struct {
	Slug, Metric, Label string
	N                   int64
}

// Totals returns every counter, for /metrics.
func (s *Store) Totals(ctx context.Context) ([]Total, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT slug, metric, label, n FROM counters ORDER BY slug, metric, label`)
	if err != nil {
		return nil, s.fail("read counters", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Total
	for rows.Next() {
		var t Total
		if err := rows.Scan(&t.Slug, &t.Metric, &t.Label, &t.N); err != nil {
			return nil, s.fail("read counters", err)
		}
		out = append(out, t)
	}
	return out, s.fail("read counters", rows.Err())
}

// Views is the public all-time view count of a post.
func (s *Store) Views(ctx context.Context, slug string) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT n FROM counters WHERE slug = ? AND metric = ? AND label = ''`, slug, View).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return n, s.fail("read views", err)
}

// Viewed is a post with its views in a time window.
type Viewed struct {
	Slug  string
	Views int64
}

// Popular returns posts by views since day (inclusive), most viewed first.
// Ties go to the slug order, so the list is stable.
func (s *Store) Popular(ctx context.Context, since string) ([]Viewed, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT slug, SUM(n) FROM daily_views WHERE day >= ? GROUP BY slug ORDER BY SUM(n) DESC, slug`, since)
	if err != nil {
		return nil, s.fail("read popular", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Viewed
	for rows.Next() {
		var v Viewed
		if err := rows.Scan(&v.Slug, &v.Views); err != nil {
			return nil, s.fail("read popular", err)
		}
		out = append(out, v)
	}
	return out, s.fail("read popular", rows.Err())
}

// Vote values. None removes the like.
const (
	None = 0
	Like = 1
)

// SetVote stores the like of userID on slug and keeps the like counter in step:
// a new like adds one, removing a like takes one off. It returns the previous vote
// and the current like count. The counters keep likes of deleted accounts.
func (s *Store) SetVote(ctx context.Context, userID, slug string, vote int) (prev int, likes int64, err error) {
	if vote != None && vote != Like {
		return None, 0, s.fail("set vote", errors.New("bad vote value"))
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM votes WHERE user_id = ? AND slug = ?`, userID, slug).Scan(&one)
		if err == nil {
			prev = Like
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		switch {
		case vote == None:
			if prev == Like {
				if _, err := tx.ExecContext(ctx, `DELETE FROM votes WHERE user_id = ? AND slug = ?`, userID, slug); err != nil {
					return err
				}
				if err := addCounter(ctx, tx, slug, VoteCast, "like", -1); err != nil {
					return err
				}
			}
		case prev == None:
			if _, err := tx.ExecContext(ctx, `INSERT INTO votes (user_id, slug) VALUES (?, ?)`, userID, slug); err != nil {
				return err
			}
			if err := addCounter(ctx, tx, slug, VoteCast, "like", 1); err != nil {
				return err
			}
		}
		return tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(n), 0) FROM counters WHERE slug = ? AND metric = ? AND label = 'like'`, slug, VoteCast).Scan(&likes)
	})
	return prev, likes, s.fail("set vote", err)
}

// addCounter changes one counter by delta; the value never goes below zero.
func addCounter(ctx context.Context, tx *sql.Tx, slug, metric, label string, delta int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO counters (slug, metric, label, n) VALUES (?, ?, ?, MAX(?, 0))
		ON CONFLICT (slug, metric, label) DO UPDATE SET n = MAX(n + ?, 0)`, slug, metric, label, delta, delta)
	return err
}

// VoteOf returns the like of userID on slug, or None.
func (s *Store) VoteOf(ctx context.Context, userID, slug string) (int, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM votes WHERE user_id = ? AND slug = ?`, userID, slug).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return None, nil
	}
	if err != nil {
		return None, s.fail("read vote", err)
	}
	return Like, nil
}

// Votes is the like count of one post.
type Votes struct{ Likes int64 }

// VoteCounts returns the current like counts for every liked post.
func (s *Store) VoteCounts(ctx context.Context) (map[string]Votes, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT slug, SUM(n) FROM counters WHERE metric = ? AND label = 'like' AND n > 0 GROUP BY slug`, VoteCast)
	if err != nil {
		return nil, s.fail("read votes", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]Votes{}
	for rows.Next() {
		var slug string
		var n int64
		if err := rows.Scan(&slug, &n); err != nil {
			return nil, s.fail("read votes", err)
		}
		out[slug] = Votes{Likes: n}
	}
	return out, s.fail("read votes", rows.Err())
}

// PostVotes returns the like count for one post.
func (s *Store) PostVotes(ctx context.Context, slug string) (Votes, error) {
	var v Votes
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(n), 0) FROM counters WHERE slug = ? AND metric = ? AND label = 'like'`, slug, VoteCast).Scan(&v.Likes)
	return v, s.fail("read votes", err)
}

// LogSearch counts a normalized query; zero marks a query with no results.
func (s *Store) LogSearch(ctx context.Context, day, query string, zero bool) error {
	z := 0
	if zero {
		z = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO searches (query, n, zero, day) VALUES (?, 1, ?, ?)
		ON CONFLICT (query) DO UPDATE SET n = n + 1, zero = zero + excluded.zero, day = excluded.day`, query, z, day)
	return s.fail("log search", err)
}

// QueryCount is one stored search query.
type QueryCount struct {
	Query string
	N     int64
}

// TopSearches returns the n most frequent queries; zero selects zero-result counts.
func (s *Store) TopSearches(ctx context.Context, n int, zero bool) ([]QueryCount, error) {
	col := "n"
	if zero {
		col = "zero"
	}
	// col is one of two constants, never input.
	rows, err := s.db.QueryContext(ctx, `SELECT query, `+col+` FROM searches WHERE `+col+` > 0 ORDER BY `+col+` DESC, query LIMIT ?`, n)
	if err != nil {
		return nil, s.fail("read searches", err)
	}
	defer func() { _ = rows.Close() }()
	var out []QueryCount
	for rows.Next() {
		var q QueryCount
		if err := rows.Scan(&q.Query, &q.N); err != nil {
			return nil, s.fail("read searches", err)
		}
		out = append(out, q)
	}
	return out, s.fail("read searches", rows.Err())
}

// Prune drops search queries last seen before searchDay, keeps at most maxSearches
// (most frequent), drops daily views before viewDay and RUM/HTTP latency rows
// before analyticsDay. Permanent daily_stats and daily_uniques are never pruned.
func (s *Store) Prune(ctx context.Context, searchDay, viewDay, analyticsDay string, maxSearches int) error {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM searches WHERE day < ?`, searchDay); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM searches WHERE query NOT IN
			(SELECT query FROM searches ORDER BY n DESC, day DESC, query LIMIT ?)`, maxSearches); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM daily_views WHERE day < ?`, viewDay); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM rum WHERE day < ?`, analyticsDay); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM http_daily WHERE day < ?`, analyticsDay)
		return err
	})
	return s.fail("prune", err)
}

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// fail logs a write or read error once, as ERROR, and wraps it.
func (s *Store) fail(op string, err error) error {
	if err == nil {
		return nil
	}
	s.log.Error("sqlite", "op", op, "err", err)
	return fmt.Errorf("%s: %w", op, err)
}
