package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// RoleAdmin marks a user who may open /admin. Other accounts have role "user".
const RoleAdmin = "admin"

// User is the mirrored account row. PocketBase stays the source of truth; this copy
// lets pages know who is signed in without asking PocketBase on every request.
type User struct {
	ID      string
	Email   string
	Name    string
	Role    string
	Created time.Time
}

// UpsertUser stores or updates the mirror row of a user.
func (s *Store) UpsertUser(ctx context.Context, u User) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO users (id, email, name, role, created) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET email = excluded.email, name = excluded.name, role = excluded.role`,
		u.ID, u.Email, u.Name, u.Role, u.Created.Unix())
	return s.fail("upsert user", err)
}

// User returns the mirrored user, or false when it is unknown.
func (s *Store) User(ctx context.Context, id string) (User, bool, error) {
	var u User
	var created int64
	err := s.db.QueryRowContext(ctx, `SELECT id, email, name, role, created FROM users WHERE id = ?`, id).
		Scan(&u.ID, &u.Email, &u.Name, &u.Role, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, s.fail("read user", err)
	}
	u.Created = time.Unix(created, 0)
	return u, true, nil
}

// DeleteUser removes everything the service keeps about a user: the mirror row,
// sessions, tokens, second factor settings, view marks and likes. Like counters stay.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM users WHERE id = ?`,
			`DELETE FROM sessions WHERE user_id = ?`,
			`DELETE FROM user_tokens WHERE user_id = ?`,
			`DELETE FROM user_2fa WHERE user_id = ?`,
			`DELETE FROM mfa_challenges WHERE user_id = ?`,
			`DELETE FROM user_views WHERE user_id = ?`,
			`DELETE FROM votes WHERE user_id = ?`,
			`DELETE FROM webdav_passwords WHERE user_id = ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return nil
	})
	return s.fail("delete user", err)
}

// Session is one signed-in device. TokenHash is the HMAC of the cookie value.
type Session struct {
	TokenHash string
	UserID    string
	CSRF      string
	Created   time.Time
	Expires   time.Time
	Remember  bool
}

// CreateSession stores a new session.
func (s *Store) CreateSession(ctx context.Context, se Session) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, csrf, created, expires, remember) VALUES (?, ?, ?, ?, ?, ?)`,
		se.TokenHash, se.UserID, se.CSRF, se.Created.Unix(), se.Expires.Unix(), b2i(se.Remember))
	return s.fail("create session", err)
}

// GetSession returns the session with this token hash, or false.
func (s *Store) GetSession(ctx context.Context, tokenHash string) (Session, bool, error) {
	var se Session
	var created, expires int64
	var remember int
	err := s.db.QueryRowContext(ctx, `SELECT token_hash, user_id, csrf, created, expires, remember FROM sessions WHERE token_hash = ?`, tokenHash).
		Scan(&se.TokenHash, &se.UserID, &se.CSRF, &created, &expires, &remember)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, s.fail("read session", err)
	}
	se.Created, se.Expires, se.Remember = time.Unix(created, 0), time.Unix(expires, 0), remember != 0
	return se, true, nil
}

// ExtendSession moves the expiry of a session forward.
func (s *Store) ExtendSession(ctx context.Context, tokenHash string, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET expires = ? WHERE token_hash = ?`, expires.Unix(), tokenHash)
	return s.fail("extend session", err)
}

// DeleteSession ends one session.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return s.fail("delete session", err)
}

// DeleteSessionsOf ends every session of a user.
func (s *Store) DeleteSessionsOf(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	return s.fail("delete sessions", err)
}

// DeleteOtherSessions ends every session of a user except the one with keepHash.
func (s *Store) DeleteOtherSessions(ctx context.Context, userID, keepHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, keepHash)
	return s.fail("delete other sessions", err)
}

// Token kinds of the links and codes sent by email.
const (
	TokenVerify = "verify"
	TokenReset  = "reset"
)

// Token is one email link: a verify or password reset token.
type Token struct {
	TokenHash string
	UserID    string
	Kind      string
	Expires   time.Time
}

// AddToken stores an email token.
func (s *Store) AddToken(ctx context.Context, tokenHash, userID, kind string, expires time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO user_tokens (token_hash, user_id, kind, expires) VALUES (?, ?, ?, ?)`,
		tokenHash, userID, kind, expires.Unix())
	return s.fail("add token", err)
}

// PeekToken returns the user id of an unexpired token without consuming it.
func (s *Store) PeekToken(ctx context.Context, tokenHash, kind string, now time.Time) (string, bool, error) {
	var uid string
	var exp int64
	err := s.db.QueryRowContext(ctx, `SELECT user_id, expires FROM user_tokens WHERE token_hash = ? AND kind = ?`, tokenHash, kind).Scan(&uid, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, s.fail("peek token", err)
	}
	if exp < now.Unix() {
		return "", false, nil
	}
	return uid, true, nil
}

// TakeToken consumes the token: it deletes the row and returns the user id when the
// token exists, has the right kind and has not expired.
func (s *Store) TakeToken(ctx context.Context, tokenHash, kind string, now time.Time) (userID string, ok bool, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var expires int64
		err := tx.QueryRowContext(ctx, `SELECT user_id, expires FROM user_tokens WHERE token_hash = ? AND kind = ?`, tokenHash, kind).
			Scan(&userID, &expires)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM user_tokens WHERE token_hash = ?`, tokenHash); err != nil {
			return err
		}
		ok = expires > now.Unix()
		return nil
	})
	return userID, ok, s.fail("take token", err)
}

// DeleteToken drops one token.
func (s *Store) DeleteToken(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM user_tokens WHERE token_hash = ?`, tokenHash)
	return s.fail("delete token", err)
}

// DeleteTokens drops every token of one kind for a user (e.g. before issuing a new one).
func (s *Store) DeleteTokens(ctx context.Context, userID, kind string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM user_tokens WHERE user_id = ? AND kind = ?`, userID, kind)
	return s.fail("delete tokens", err)
}

// ExpiredTokens lists tokens of one kind that are past their expiry.
func (s *Store) ExpiredTokens(ctx context.Context, kind string, now time.Time) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT token_hash, user_id, kind, expires FROM user_tokens WHERE kind = ? AND expires < ?`, kind, now.Unix())
	if err != nil {
		return nil, s.fail("read tokens", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Token
	for rows.Next() {
		var t Token
		var expires int64
		if err := rows.Scan(&t.TokenHash, &t.UserID, &t.Kind, &expires); err != nil {
			return nil, s.fail("read tokens", err)
		}
		t.Expires = time.Unix(expires, 0)
		out = append(out, t)
	}
	return out, s.fail("read tokens", rows.Err())
}

// TwoFA holds the second factor settings of a user. Method is "", "totp" or "email".
type TwoFA struct {
	UserID         string
	Method         string
	TOTPSecret     string
	TOTPLastStep   int64
	Recovery       []string // hashes of the unused recovery codes
	PendingSecret  string   // TOTP secret waiting for its first code
	PendingHash    string   // hash of the code that sets the factor up
	PendingExpires int64
	PendingSent    int64 // last time a setup code was sent, for throttling
}

// TwoFA returns the second factor row of a user, or false when the user has none.
func (s *Store) TwoFA(ctx context.Context, userID string) (TwoFA, bool, error) {
	t := TwoFA{UserID: userID}
	var recovery string
	err := s.db.QueryRowContext(ctx, `SELECT method, totp_secret, totp_last_step, recovery, pending_secret, pending_hash, pending_expires, pending_sent
		FROM user_2fa WHERE user_id = ?`, userID).
		Scan(&t.Method, &t.TOTPSecret, &t.TOTPLastStep, &recovery, &t.PendingSecret, &t.PendingHash, &t.PendingExpires, &t.PendingSent)
	if errors.Is(err, sql.ErrNoRows) {
		return TwoFA{}, false, nil
	}
	if err != nil {
		return TwoFA{}, false, s.fail("read 2fa", err)
	}
	if recovery != "" {
		if err := json.Unmarshal([]byte(recovery), &t.Recovery); err != nil {
			return TwoFA{}, false, s.fail("read 2fa recovery", err)
		}
	}
	return t, true, nil
}

// SaveTwoFA stores the second factor row of a user.
func (s *Store) SaveTwoFA(ctx context.Context, t TwoFA) error {
	rec, err := json.Marshal(t.Recovery)
	if err != nil {
		return s.fail("save 2fa", err)
	}
	if len(t.Recovery) == 0 {
		rec = []byte("[]")
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO user_2fa (user_id, method, totp_secret, totp_last_step, recovery, pending_secret, pending_hash, pending_expires, pending_sent)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET method = excluded.method, totp_secret = excluded.totp_secret,
			totp_last_step = excluded.totp_last_step, recovery = excluded.recovery,
			pending_secret = excluded.pending_secret, pending_hash = excluded.pending_hash,
			pending_expires = excluded.pending_expires, pending_sent = excluded.pending_sent`,
		t.UserID, t.Method, t.TOTPSecret, t.TOTPLastStep, string(rec), t.PendingSecret, t.PendingHash, t.PendingExpires, t.PendingSent)
	return s.fail("save 2fa", err)
}

// DeleteTwoFA removes the second factor row of a user.
func (s *Store) DeleteTwoFA(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM user_2fa WHERE user_id = ?`, userID)
	return s.fail("delete 2fa", err)
}

// Challenge is a sign-in waiting for its second factor.
type Challenge struct {
	TokenHash string
	UserID    string
	Method    string // "totp" or "email"
	CodeHash  string // hash of the email code; empty for TOTP
	CodeSent  int64  // unix seconds of the last email code
	Attempts  int
	Remember  bool
	Next      string // local path to open after the sign-in
	Expires   time.Time
}

// CreateChallenge stores a new sign-in challenge.
func (s *Store) CreateChallenge(ctx context.Context, c Challenge) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO mfa_challenges
		(token_hash, user_id, method, code_hash, code_sent, attempts, remember, next, expires) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.TokenHash, c.UserID, c.Method, c.CodeHash, c.CodeSent, c.Attempts, b2i(c.Remember), c.Next, c.Expires.Unix())
	return s.fail("create challenge", err)
}

// GetChallenge returns the challenge with this token hash, or false.
func (s *Store) GetChallenge(ctx context.Context, tokenHash string) (Challenge, bool, error) {
	var c Challenge
	var remember int
	var expires int64
	err := s.db.QueryRowContext(ctx, `SELECT token_hash, user_id, method, code_hash, code_sent, attempts, remember, next, expires
		FROM mfa_challenges WHERE token_hash = ?`, tokenHash).
		Scan(&c.TokenHash, &c.UserID, &c.Method, &c.CodeHash, &c.CodeSent, &c.Attempts, &remember, &c.Next, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Challenge{}, false, nil
	}
	if err != nil {
		return Challenge{}, false, s.fail("read challenge", err)
	}
	c.Remember, c.Expires = remember != 0, time.Unix(expires, 0)
	return c, true, nil
}

// UpdateChallenge stores new code and attempt values of a challenge.
func (s *Store) UpdateChallenge(ctx context.Context, c Challenge) error {
	_, err := s.db.ExecContext(ctx, `UPDATE mfa_challenges SET code_hash = ?, code_sent = ?, attempts = ? WHERE token_hash = ?`,
		c.CodeHash, c.CodeSent, c.Attempts, c.TokenHash)
	return s.fail("update challenge", err)
}

// DeleteChallenge drops a sign-in challenge.
func (s *Store) DeleteChallenge(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM mfa_challenges WHERE token_hash = ?`, tokenHash)
	return s.fail("delete challenge", err)
}

// ClaimChallenge removes a challenge that still has attempts left and reports
// whether this caller won it, so a correct code issues at most one session.
func (s *Store) ClaimChallenge(ctx context.Context, tokenHash string, maxAttempts int) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM mfa_challenges WHERE token_hash = ? AND attempts < ?`, tokenHash, maxAttempts)
	if err != nil {
		return false, s.fail("claim challenge", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, s.fail("claim challenge", err)
	}
	return n > 0, nil
}

// BumpChallenge counts a wrong code; at the limit the challenge is dropped.
func (s *Store) BumpChallenge(ctx context.Context, tokenHash string, maxAttempts int) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE mfa_challenges SET attempts = attempts + 1 WHERE token_hash = ?`, tokenHash); err != nil {
		return s.fail("bump challenge", err)
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM mfa_challenges WHERE token_hash = ? AND attempts >= ?`, tokenHash, maxAttempts)
	return s.fail("bump challenge", err)
}

// ClaimTOTPStep records the matched TOTP step only when it is newer than the last
// accepted one, so a code (or two parallel logins with it) cannot be replayed.
func (s *Store) ClaimTOTPStep(ctx context.Context, userID string, step int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE user_2fa SET totp_last_step = ? WHERE user_id = ? AND totp_last_step < ?`, step, userID, step)
	if err != nil {
		return false, s.fail("claim totp step", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, s.fail("claim totp step", err)
	}
	return n > 0, nil
}

// TakeRecovery removes a used recovery code only if the stored list is still oldJSON.
func (s *Store) TakeRecovery(ctx context.Context, userID, oldJSON, newJSON string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE user_2fa SET recovery = ? WHERE user_id = ? AND recovery = ?`, newJSON, userID, oldJSON)
	if err != nil {
		return false, s.fail("take recovery", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, s.fail("take recovery", err)
	}
	return n > 0, nil
}

// RecordUserView marks the post as seen by the user; first is true only the first time.
func (s *Store) RecordUserView(ctx context.Context, userID, slug string) (first bool, err error) {
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO user_views (user_id, slug) VALUES (?, ?)`, userID, slug)
	if err != nil {
		return false, s.fail("record user view", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, s.fail("record user view", err)
	}
	return n > 0, nil
}

// PruneAuth drops expired sessions, email tokens and sign-in challenges, and clears
// pending second factor setup that was never finished.
func (s *Store) PruneAuth(ctx context.Context, now time.Time) error {
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM sessions WHERE expires < ?`,
			`DELETE FROM user_tokens WHERE expires < ?`,
			`DELETE FROM mfa_challenges WHERE expires < ?`,
			`UPDATE user_2fa SET pending_secret = '', pending_hash = '', pending_expires = 0, pending_sent = 0
				WHERE pending_expires <> 0 AND pending_expires < ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, now.Unix()); err != nil {
				return err
			}
		}
		return nil
	})
	return s.fail("prune auth", err)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SetWebDAVPassword stores the hash of a user's WebDAV password, replacing an old one.
func (s *Store) SetWebDAVPassword(ctx context.Context, userID, hash string, created time.Time) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO webdav_passwords (user_id, hash, created) VALUES (?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET hash = excluded.hash, created = excluded.created`, userID, hash, created.Unix())
	return s.fail("set webdav password", err)
}

// WebDAVPassword returns the hash and creation time of a user's WebDAV password.
func (s *Store) WebDAVPassword(ctx context.Context, userID string) (hash string, created time.Time, ok bool, err error) {
	var unix int64
	err = s.db.QueryRowContext(ctx, `SELECT hash, created FROM webdav_passwords WHERE user_id = ?`, userID).Scan(&hash, &unix)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, false, nil
	}
	if err != nil {
		return "", time.Time{}, false, s.fail("read webdav password", err)
	}
	return hash, time.Unix(unix, 0), true, nil
}

// ClearWebDAVPassword removes a user's WebDAV password.
func (s *Store) ClearWebDAVPassword(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM webdav_passwords WHERE user_id = ?`, userID)
	return s.fail("clear webdav password", err)
}

// WebDAVOwner returns the user id whose WebDAV password hash matches, or false.
func (s *Store) WebDAVOwner(ctx context.Context, hash string) (string, bool, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT user_id FROM webdav_passwords WHERE hash = ?`, hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, s.fail("read webdav owner", err)
	}
	return id, true, nil
}

// WebDAVHashes returns every stored WebDAV password hash; the service checks the
// owner's current PocketBase role on each match.
func (s *Store) WebDAVHashes(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT hash FROM webdav_passwords`)
	if err != nil {
		return nil, s.fail("read webdav passwords", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, s.fail("read webdav passwords", err)
		}
		out = append(out, h)
	}
	return out, s.fail("read webdav passwords", rows.Err())
}
