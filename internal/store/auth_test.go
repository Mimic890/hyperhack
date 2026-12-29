package store

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestUsersSessionsAndTokens(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	u := User{ID: "u1", Email: "a@example.com", Name: "Ann", Role: "user", Created: now}
	must(s.UpsertUser(ctx, u))
	got, ok, err := s.User(ctx, "u1")
	if err != nil || !ok || got.Name != "Ann" || got.Created.Unix() != now.Unix() {
		t.Fatalf("user = %+v %v %v", got, ok, err)
	}
	if _, ok, _ := s.User(ctx, "missing"); ok {
		t.Error("missing user found")
	}
	u.Name = "Anna"
	must(s.UpsertUser(ctx, u))
	if got, _, _ := s.User(ctx, "u1"); got.Name != "Anna" {
		t.Errorf("renamed = %q", got.Name)
	}

	must(s.CreateSession(ctx, Session{TokenHash: "h1", UserID: "u1", CSRF: "c1", Created: now, Expires: now.Add(7 * 24 * time.Hour), Remember: true}))
	must(s.CreateSession(ctx, Session{TokenHash: "h2", UserID: "u1", CSRF: "c2", Created: now, Expires: now.Add(7 * 24 * time.Hour)}))
	se, ok, err := s.GetSession(ctx, "h1")
	if err != nil || !ok || !se.Remember || se.CSRF != "c1" || !se.Expires.Equal(now.Add(7*24*time.Hour)) {
		t.Fatalf("session = %+v %v %v", se, ok, err)
	}
	if _, ok, _ := s.GetSession(ctx, "nope"); ok {
		t.Error("missing session found")
	}
	must(s.ExtendSession(ctx, "h1", now.Add(10*24*time.Hour)))
	if se, _, _ := s.GetSession(ctx, "h1"); !se.Expires.Equal(now.Add(10 * 24 * time.Hour)) {
		t.Errorf("extended = %v", se.Expires)
	}
	must(s.DeleteOtherSessions(ctx, "u1", "h1"))
	if _, ok, _ := s.GetSession(ctx, "h2"); ok {
		t.Error("other session survived")
	}
	if _, ok, _ := s.GetSession(ctx, "h1"); !ok {
		t.Error("kept session deleted")
	}
	must(s.DeleteSession(ctx, "h1"))
	if _, ok, _ := s.GetSession(ctx, "h1"); ok {
		t.Error("session not deleted")
	}

	must(s.AddToken(ctx, "t1", "u1", TokenVerify, now.Add(15*time.Minute)))
	if id, ok, err := s.TakeToken(ctx, "t1", TokenVerify, now); err != nil || !ok || id != "u1" {
		t.Fatalf("take = %q %v %v", id, ok, err)
	}
	if _, ok, _ := s.TakeToken(ctx, "t1", TokenVerify, now); ok {
		t.Error("token used twice")
	}
	must(s.AddToken(ctx, "t2", "u1", TokenVerify, now.Add(-time.Minute)))
	if _, ok, _ := s.TakeToken(ctx, "t2", TokenVerify, now); ok {
		t.Error("expired token accepted")
	}
	must(s.AddToken(ctx, "t3", "u1", TokenReset, now.Add(time.Hour)))
	if _, ok, _ := s.TakeToken(ctx, "t3", TokenVerify, now); ok {
		t.Error("token accepted with wrong kind")
	}
	exp, err := s.ExpiredTokens(ctx, TokenReset, now.Add(2*time.Hour))
	if err != nil || len(exp) != 1 || exp[0].TokenHash != "t3" {
		t.Errorf("expired tokens = %v %v", exp, err)
	}

	must(s.SaveTwoFA(ctx, TwoFA{UserID: "u1", Method: "totp", TOTPSecret: "S", Recovery: []string{"r1", "r2"}, PendingExpires: now.Unix()}))
	tf, ok, err := s.TwoFA(ctx, "u1")
	if err != nil || !ok || tf.Method != "totp" || tf.TOTPSecret != "S" || !slices.Equal(tf.Recovery, []string{"r1", "r2"}) {
		t.Fatalf("2fa = %+v %v %v", tf, ok, err)
	}

	must(s.CreateChallenge(ctx, Challenge{TokenHash: "m1", UserID: "u1", Method: "email", CodeHash: "ch", CodeSent: now.Unix(), Remember: true, Next: "/admin", Expires: now.Add(10 * time.Minute)}))
	ch, ok, err := s.GetChallenge(ctx, "m1")
	if err != nil || !ok || ch.Method != "email" || ch.CodeHash != "ch" || !ch.Remember || ch.Next != "/admin" {
		t.Fatalf("challenge = %+v %v %v", ch, ok, err)
	}
	ch.Attempts = 2
	must(s.UpdateChallenge(ctx, ch))
	if ch2, _, _ := s.GetChallenge(ctx, "m1"); ch2.Attempts != 2 {
		t.Errorf("attempts = %d", ch2.Attempts)
	}
	must(s.PruneAuth(ctx, now.Add(11*time.Minute)))
	if _, ok, _ := s.GetChallenge(ctx, "m1"); ok {
		t.Error("expired challenge survived prune")
	}
	if tf, _, _ := s.TwoFA(ctx, "u1"); tf.PendingExpires != 0 || tf.Method != "totp" || tf.TOTPSecret != "S" {
		t.Errorf("prune touched active 2fa: %+v", tf)
	}
	must(s.AddToken(ctx, "t4", "u1", TokenVerify, now))
	must(s.CreateSession(ctx, Session{TokenHash: "h3", UserID: "u1", CSRF: "c", Created: now, Expires: now.Add(-time.Second)}))
	must(s.PruneAuth(ctx, now.Add(time.Second)))
	if _, ok, _ := s.GetSession(ctx, "h3"); ok {
		t.Error("expired session survived prune")
	}
	if exp, _ := s.ExpiredTokens(ctx, TokenVerify, now.Add(time.Second)); len(exp) != 0 {
		t.Errorf("expired tokens left: %v", exp)
	}

	// Like of a user stays in the counter after the account is gone.
	_, _, err = s.SetVote(ctx, "u1", "post", Like)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordUserView(ctx, "u1", "post"); err != nil {
		t.Fatal(err)
	}
	if first, _ := s.RecordUserView(ctx, "u1", "post"); first {
		t.Error("second view counted as first")
	}
	must(s.DeleteUser(ctx, "u1"))
	if _, ok, _ := s.User(ctx, "u1"); ok {
		t.Error("user mirror survived delete")
	}
	if v, _ := s.PostVotes(ctx, "post"); v.Likes != 1 {
		t.Errorf("likes after delete = %d, want 1", v.Likes)
	}
	if v, _ := s.VoteOf(ctx, "u1", "post"); v != None {
		t.Error("vote row survived delete")
	}
	if tf, ok, _ := s.TwoFA(ctx, "u1"); ok {
		t.Errorf("2fa row survived delete: %+v", tf)
	}
}

func TestMigrateAnonymousVotes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	old := `
CREATE TABLE counters (slug TEXT NOT NULL, metric TEXT NOT NULL, label TEXT NOT NULL, n INTEGER NOT NULL, PRIMARY KEY (slug, metric, label)) WITHOUT ROWID;
CREATE TABLE votes (vid BLOB NOT NULL, slug TEXT NOT NULL, vote INTEGER NOT NULL CHECK (vote = 1), PRIMARY KEY (vid, slug)) WITHOUT ROWID;
CREATE TABLE searches (query TEXT PRIMARY KEY, n INTEGER NOT NULL, zero INTEGER NOT NULL, day TEXT NOT NULL) WITHOUT ROWID;
CREATE TABLE daily_views (day TEXT NOT NULL, slug TEXT NOT NULL, n INTEGER NOT NULL, PRIMARY KEY (day, slug)) WITHOUT ROWID;
INSERT INTO counters (slug, metric, label, n) VALUES ('a', 'vote', 'like', 4), ('a', 'caption', 'x', 1);
INSERT INTO votes (vid, slug, vote) VALUES (x'01', 'a', 1);
PRAGMA user_version = 1;`
	if _, err := raw.Exec(old); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()

	s, err := Open(dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	ctx := context.Background()
	// The number stays; the anonymous row is gone and the table takes user ids.
	if v, _ := s.PostVotes(ctx, "a"); v.Likes != 4 {
		t.Errorf("old likes = %d, want 4", v.Likes)
	}
	var cols []string
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM pragma_table_info('votes')`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		cols = append(cols, n)
	}
	_ = rows.Close()
	if !slices.Equal(cols, []string{"user_id", "slug"}) {
		t.Fatalf("votes columns = %v", cols)
	}
	if _, likes, err := s.SetVote(ctx, "u9", "a", Like); err != nil || likes != 5 {
		t.Errorf("new like after migration: %d %v", likes, err)
	}
}

func TestOpenAgainKeepsData(t *testing.T) {
	s, dir := open(t)
	ctx := context.Background()
	if err := s.UpsertUser(ctx, User{ID: "u1", Email: "a@example.com", Name: "A", Role: "user", Created: time.Unix(1, 0)}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s2.Close() }()
	if u, ok, _ := s2.User(ctx, "u1"); !ok || u.Email != "a@example.com" {
		t.Errorf("user after reopen = %+v %v", u, ok)
	}
}
