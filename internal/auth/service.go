package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/Mimic890/hyperhack/internal/pocketbase"
	"github.com/Mimic890/hyperhack/internal/store"
)

// Limits and lifetimes of the sign-in flows.
const (
	verifyTTL     = 15 * time.Minute
	resetTTL      = 30 * time.Minute
	challengeTTL  = 10 * time.Minute
	codeTTL       = 10 * time.Minute
	resendEvery   = time.Minute
	setupTTL      = 10 * time.Minute
	maxAttempts   = 5
	recoveryCount = 8
)

// Second factor methods. Empty means the account has no second factor.
const (
	TwoFactorTOTP  = "totp"
	TwoFactorEmail = "email"
)

// Token purposes keep hashes of different flows apart.
const (
	purposeSession  = "session"
	purposeMFA      = "mfa"
	purposeVerify   = "verify"
	purposeReset    = "reset"
	purposeEmailOTP = "email-code"
	purposeWebDAV   = "webdav"
)

var (
	ErrInvalidInput       = errors.New("invalid input")
	ErrEmailExists        = errors.New("email already registered")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnverified         = errors.New("email not verified")
	ErrToken              = errors.New("invalid or expired link")
	ErrMFA                = errors.New("invalid or expired code")
	ErrTwoFAOn            = errors.New("second factor already enabled")
	ErrThrottled          = errors.New("too many attempts")
	ErrMailDelivery       = errors.New("could not send the email")
	ErrUserGone           = errors.New("user no longer exists")
)

// Identity is what the service needs from PocketBase. Tests replace it with a fake.
type Identity interface {
	EnsureUsersCollection(ctx context.Context) error
	CreateUser(ctx context.Context, email, password, name string) (pocketbase.User, error)
	FindUserByEmail(ctx context.Context, email string) (pocketbase.User, error)
	GetUser(ctx context.Context, id string) (pocketbase.User, error)
	AuthWithPassword(ctx context.Context, email, password string) (pocketbase.User, error)
	SetVerified(ctx context.Context, id string, verified bool) error
	SetName(ctx context.Context, id, name string) error
	SetPassword(ctx context.Context, id, password string) error
	DeleteUser(ctx context.Context, id string) error
	ListUnverifiedBefore(ctx context.Context, before time.Time) ([]pocketbase.User, error)
}

// Mailer delivers transactional email.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Options are the service settings.
type Options struct {
	SiteURL *url.URL
	Secret  []byte        // HMAC key for session, link and code hashes
	TTL     time.Duration // session lifetime
	Renew   time.Duration // extend a session when less than this is left
	Log     *slog.Logger
}

// Service runs the account flows: registration, sign-in, sessions and the second factor.
type Service struct {
	st   *store.Store
	id   Identity
	mail Mailer
	opts Options
	log  *slog.Logger
	now  func() time.Time
}

// New returns a Service.
func New(st *store.Store, id Identity, m Mailer, o Options) *Service {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{st: st, id: id, mail: m, opts: o, log: o.Log.With("component", "auth"), now: time.Now}
}

// SignIn is a ready browser session: the cookie value, its Max-Age (0 = until the
// browser closes) and the CSRF token for the session forms.
type SignIn struct {
	Token  string
	MaxAge int
	CSRF   string
}

// MFA is a sign-in waiting for its second factor.
type MFA struct {
	Token  string
	Method string // TwoFactorTOTP or TwoFactorEmail
}

// LoginResult is the outcome of a password check.
type LoginResult struct {
	User store.User
	In   *SignIn // set when no second factor is active
	MFA  *MFA    // set when a code is needed
}

// Auth is the signed-in state of a request.
type Auth struct {
	User      store.User
	CSRF      string
	TokenHash string
	Remember  bool
	Renewed   bool // expiry was extended; refresh the remember cookie
}

// Bootstrap prepares PocketBase: the users collection fields and rules.
func (s *Service) Bootstrap(ctx context.Context) error { return s.id.EnsureUsersCollection(ctx) }

// Register creates an unverified account and emails the confirmation link.
func (s *Service) Register(ctx context.Context, name, email, password string) error {
	name, email = strings.TrimSpace(name), normalizeEmail(email)
	if !ValidName(name) || !ValidEmail(email) || !ValidPassword(password) {
		return ErrInvalidInput
	}
	u, err := s.id.CreateUser(ctx, email, password, name)
	if errors.Is(err, pocketbase.ErrEmailExists) {
		old, ferr := s.id.FindUserByEmail(ctx, email)
		if ferr != nil || old.Verified {
			return ErrEmailExists
		}
		// Registering again replaces a pending, unconfirmed account.
		_ = s.st.DeleteTokens(ctx, old.ID, store.TokenVerify)
		if derr := s.id.DeleteUser(ctx, old.ID); derr != nil {
			return ErrEmailExists
		}
		u, err = s.id.CreateUser(ctx, email, password, name)
	}
	if err != nil {
		return err
	}
	if err := s.st.UpsertUser(ctx, mirrorUser(u)); err != nil {
		return err
	}
	if err := s.sendVerify(ctx, u); err != nil {
		return errors.Join(ErrMailDelivery, err)
	}
	return nil
}

// Verify confirms the email with the link token and returns the verified user.
func (s *Service) Verify(ctx context.Context, token string) (store.User, error) {
	if token == "" {
		return store.User{}, ErrToken
	}
	uid, ok, err := s.st.TakeToken(ctx, TokenHash(s.opts.Secret, purposeVerify, token), store.TokenVerify, s.now())
	if err != nil || !ok {
		return store.User{}, ErrToken
	}
	u, err := s.id.GetUser(ctx, uid)
	if err != nil {
		return store.User{}, ErrToken
	}
	if !u.Verified {
		if err := s.id.SetVerified(ctx, u.ID, true); err != nil {
			return store.User{}, err
		}
		u.Verified = true
	}
	mu := mirrorUser(u)
	if err := s.st.UpsertUser(ctx, mu); err != nil {
		return store.User{}, err
	}
	return mu, nil
}

// Login checks the password. With a second factor enabled the result carries a
// challenge instead of a session; the emailed code is sent right away.
func (s *Service) Login(ctx context.Context, email, password string, remember bool, next string) (LoginResult, error) {
	email = normalizeEmail(email)
	if email == "" || password == "" {
		return LoginResult{}, ErrInvalidCredentials
	}
	pu, err := s.id.AuthWithPassword(ctx, email, password)
	if errors.Is(err, pocketbase.ErrInvalidCredentials) {
		return LoginResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, err
	}
	if !pu.Verified {
		return LoginResult{}, ErrUnverified
	}
	mu := mirrorUser(pu)
	if err := s.st.UpsertUser(ctx, mu); err != nil {
		return LoginResult{}, err
	}
	tf, has, err := s.st.TwoFA(ctx, pu.ID)
	if err != nil {
		return LoginResult{}, err
	}
	if !has || tf.Method == "" {
		in, err := s.newSession(ctx, pu.ID, remember)
		if err != nil {
			return LoginResult{}, err
		}
		return LoginResult{User: mu, In: &in}, nil
	}
	tok := RandomToken()
	ch := store.Challenge{
		TokenHash: TokenHash(s.opts.Secret, purposeMFA, tok), UserID: pu.ID, Method: tf.Method,
		Remember: remember, Next: LocalNext(next), Expires: s.now().Add(challengeTTL),
	}
	if tf.Method == TwoFactorEmail {
		code := EmailCode()
		ch.CodeHash = TokenHash(s.opts.Secret, purposeEmailOTP+":"+pu.ID, code)
		ch.CodeSent = s.now().Unix()
		if err := s.st.CreateChallenge(ctx, ch); err != nil {
			return LoginResult{}, err
		}
		if err := s.sendCodeMail(ctx, pu.Email, pu.Name, code); err != nil {
			return LoginResult{}, err
		}
	} else if err := s.st.CreateChallenge(ctx, ch); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{User: mu, MFA: &MFA{Token: tok, Method: tf.Method}}, nil
}

// VerifyMFA finishes a sign-in waiting for its second factor. A TOTP account also
// accepts one of its recovery codes.
func (s *Service) VerifyMFA(ctx context.Context, mfaToken, code string) (in SignIn, next string, err error) {
	hash := TokenHash(s.opts.Secret, purposeMFA, mfaToken)
	ch, ok, err := s.st.GetChallenge(ctx, hash)
	if err != nil {
		return SignIn{}, "", err
	}
	if !ok || mfaToken == "" {
		return SignIn{}, "", ErrMFA
	}
	now := s.now()
	if !now.Before(ch.Expires) {
		_ = s.st.DeleteChallenge(ctx, hash)
		return SignIn{}, "", ErrMFA
	}
	code = NormalizeCode(code)
	valid := false
	var tf store.TwoFA
	var oldRecovery, newRecovery string
	usedRecovery := false
	switch ch.Method {
	case TwoFactorTOTP:
		var has bool
		tf, has, err = s.st.TwoFA(ctx, ch.UserID)
		if err != nil {
			return SignIn{}, ch.Next, err
		}
		if has && len(code) == 6 && ValidTOTP(tf.TOTPSecret, code, now) {
			valid = true
		} else if has && len(code) > 6 {
			if rest, used := matchRecovery(s.opts.Secret, tf.Recovery, code); used {
				old, _ := json.Marshal(tf.Recovery)
				next, _ := json.Marshal(rest)
				oldRecovery, newRecovery, usedRecovery, valid = string(old), string(next), true, true
			}
		}
	case TwoFactorEmail:
		want := TokenHash(s.opts.Secret, purposeEmailOTP+":"+ch.UserID, code)
		valid = code != "" && now.Unix() <= ch.CodeSent+int64(codeTTL/time.Second) &&
			subtle.ConstantTimeCompare([]byte(want), []byte(ch.CodeHash)) == 1
	}
	if !valid {
		if err := s.st.BumpChallenge(ctx, ch.TokenHash, maxAttempts); err != nil {
			s.log.Warn("bump challenge", "err", err)
		}
		return SignIn{}, ch.Next, ErrMFA
	}
	// The challenge is claimed atomically before a session exists: two parallel
	// requests with the same correct code (or recovery code) cannot both win.
	claimed, err := s.st.ClaimChallenge(ctx, ch.TokenHash, maxAttempts)
	if err != nil {
		return SignIn{}, ch.Next, err
	}
	if !claimed {
		return SignIn{}, ch.Next, ErrMFA
	}
	if usedRecovery {
		ok, err := s.st.TakeRecovery(ctx, ch.UserID, oldRecovery, newRecovery)
		if err != nil {
			return SignIn{}, ch.Next, err
		}
		if !ok {
			return SignIn{}, ch.Next, ErrMFA
		}
	}
	in, err = s.newSession(ctx, ch.UserID, ch.Remember)
	return in, ch.Next, err
}

// ResendMFA sends a fresh email code for a pending sign-in. It returns how long to
// wait before asking again.
func (s *Service) ResendMFA(ctx context.Context, mfaToken string) (time.Duration, error) {
	hash := TokenHash(s.opts.Secret, purposeMFA, mfaToken)
	ch, ok, err := s.st.GetChallenge(ctx, hash)
	if err != nil {
		return 0, err
	}
	if !ok || ch.Method != TwoFactorEmail || !s.now().Before(ch.Expires) {
		return 0, ErrMFA
	}
	now := s.now()
	if wait := int64(resendEvery/time.Second) - (now.Unix() - ch.CodeSent); wait > 0 {
		return time.Duration(wait) * time.Second, ErrThrottled
	}
	u, ok, err := s.st.User(ctx, ch.UserID)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrMFA
	}
	code := EmailCode()
	ch.CodeHash = TokenHash(s.opts.Secret, purposeEmailOTP+":"+ch.UserID, code)
	ch.CodeSent = now.Unix()
	if err := s.st.UpdateChallenge(ctx, ch); err != nil {
		return 0, err
	}
	return 0, s.sendCodeMail(ctx, u.Email, u.Name, code)
}

// Authenticate checks a session cookie value. When less than the renew window is
// left, the session is extended and Renewed is set.
func (s *Service) Authenticate(ctx context.Context, token string) (Auth, bool) {
	if token == "" {
		return Auth{}, false
	}
	hash := TokenHash(s.opts.Secret, purposeSession, token)
	se, ok, err := s.st.GetSession(ctx, hash)
	if err != nil || !ok {
		return Auth{}, false
	}
	now := s.now()
	if !now.Before(se.Expires) {
		_ = s.st.DeleteSession(ctx, hash)
		return Auth{}, false
	}
	u, ok, err := s.st.User(ctx, se.UserID)
	if err != nil || !ok {
		_ = s.st.DeleteSession(ctx, hash)
		return Auth{}, false
	}
	a := Auth{User: u, CSRF: se.CSRF, TokenHash: hash, Remember: se.Remember}
	if se.Expires.Sub(now) < s.opts.Renew {
		if err := s.st.ExtendSession(ctx, hash, now.Add(s.opts.TTL)); err == nil {
			a.Renewed = true
		}
	}
	return a, true
}

// RefreshUser re-reads the user from PocketBase, so a role change or deletion
// takes effect on live admin sessions and WebDAV passwords. A user gone from
// PocketBase loses every stored session.
func (s *Service) RefreshUser(ctx context.Context, userID string) (store.User, error) {
	u, err := s.id.GetUser(ctx, userID)
	if errors.Is(err, pocketbase.ErrNotFound) {
		_ = s.st.DeleteSessionsOf(ctx, userID)
		return store.User{}, ErrUserGone
	}
	if err != nil {
		return store.User{}, err
	}
	mu := mirrorUser(u)
	if err := s.st.UpsertUser(ctx, mu); err != nil {
		return store.User{}, err
	}
	return mu, nil
}

// Logout ends one session.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.st.DeleteSession(ctx, TokenHash(s.opts.Secret, purposeSession, token))
}

// LogoutAll ends every session of the user.
func (s *Service) LogoutAll(ctx context.Context, userID string) error {
	return s.st.DeleteSessionsOf(ctx, userID)
}

// ChangeName sets the display name.
func (s *Service) ChangeName(ctx context.Context, userID, name string) (store.User, error) {
	name = strings.TrimSpace(name)
	if !ValidName(name) {
		return store.User{}, ErrInvalidInput
	}
	u, ok, err := s.st.User(ctx, userID)
	if err != nil {
		return store.User{}, err
	}
	if !ok {
		return store.User{}, ErrInvalidInput
	}
	if err := s.id.SetName(ctx, userID, name); err != nil {
		return store.User{}, err
	}
	u.Name = name
	if err := s.st.UpsertUser(ctx, u); err != nil {
		return store.User{}, err
	}
	return u, nil
}

// ChangePassword checks the current password, sets the new one and ends the user's
// other sessions. The session with keepHash stays signed in.
func (s *Service) ChangePassword(ctx context.Context, userID, current, newPassword, keepHash string) error {
	if !ValidPassword(newPassword) {
		return ErrInvalidInput
	}
	u, ok, err := s.st.User(ctx, userID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidCredentials
	}
	if _, err := s.id.AuthWithPassword(ctx, u.Email, current); errors.Is(err, pocketbase.ErrInvalidCredentials) {
		return ErrInvalidCredentials
	} else if err != nil {
		return err
	}
	if err := s.id.SetPassword(ctx, userID, newPassword); err != nil {
		return err
	}
	return s.st.DeleteOtherSessions(ctx, userID, keepHash)
}

// RequestReset emails a reset link when the account exists. It never tells the
// caller whether the address is registered.
func (s *Service) RequestReset(ctx context.Context, email string) error {
	email = normalizeEmail(email)
	if !ValidEmail(email) {
		return nil
	}
	pu, err := s.id.FindUserByEmail(ctx, email)
	if errors.Is(err, pocketbase.ErrNotFound) || (err == nil && !pu.Verified) {
		return nil
	}
	if err != nil {
		return err
	}
	tok := RandomToken()
	if err := s.st.DeleteTokens(ctx, pu.ID, store.TokenReset); err != nil {
		return err
	}
	if err := s.st.AddToken(ctx, TokenHash(s.opts.Secret, purposeReset, tok), pu.ID, store.TokenReset, s.now().Add(resetTTL)); err != nil {
		return err
	}
	subject, body := s.resetMail(pu.Name, s.link("/reset", tok))
	if err := s.mail.Send(ctx, pu.Email, subject, body); err != nil {
		s.log.Warn("reset mail failed", "err", err)
	}
	return nil
}

// ResetPassword sets a new password from a reset link and ends every session.
func (s *Service) ResetPassword(ctx context.Context, token, newPassword string) error {
	if !ValidPassword(newPassword) {
		return ErrInvalidInput
	}
	if token == "" {
		return ErrToken
	}
	uid, ok, err := s.st.TakeToken(ctx, TokenHash(s.opts.Secret, purposeReset, token), store.TokenReset, s.now())
	if err != nil || !ok {
		return ErrToken
	}
	if err := s.id.SetPassword(ctx, uid, newPassword); err != nil {
		return err
	}
	_ = s.st.DeleteTokens(ctx, uid, store.TokenReset)
	_ = s.st.DeleteSessionsOf(ctx, uid)
	return nil
}

// SignIn starts a session directly for a user who just proved who they are
// (email link confirmed, or a fresh password reset sign-in).
func (s *Service) SignIn(ctx context.Context, userID string, remember bool) (SignIn, error) {
	return s.newSession(ctx, userID, remember)
}

// MFAInfo reports the method of a pending sign-in, or "" when the challenge is gone.
func (s *Service) MFAInfo(ctx context.Context, mfaToken string) (string, bool) {
	if mfaToken == "" {
		return "", false
	}
	ch, ok, err := s.st.GetChallenge(ctx, TokenHash(s.opts.Secret, purposeMFA, mfaToken))
	if err != nil || !ok || !s.now().Before(ch.Expires) {
		return "", false
	}
	return ch.Method, true
}

// CheckPassword confirms the password of the signed-in user for a sensitive action.
func (s *Service) CheckPassword(ctx context.Context, userID, password string) error {
	u, ok, err := s.st.User(ctx, userID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidCredentials
	}
	if _, err := s.id.AuthWithPassword(ctx, u.Email, password); errors.Is(err, pocketbase.ErrInvalidCredentials) {
		return ErrInvalidCredentials
	} else if err != nil {
		return err
	}
	return nil
}

// TwoFAMethod returns "", TwoFactorTOTP or TwoFactorEmail.
func (s *Service) TwoFAMethod(ctx context.Context, userID string) (string, error) {
	tf, ok, err := s.st.TwoFA(ctx, userID)
	if err != nil || !ok {
		return "", err
	}
	return tf.Method, nil
}

// StartTOTP creates a pending TOTP secret and returns it with a QR code image.
func (s *Service) StartTOTP(ctx context.Context, userID, email string) (secret string, qr []byte, err error) {
	tf, ok, err := s.st.TwoFA(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	if !ok {
		tf = store.TwoFA{UserID: userID}
	}
	if tf.Method != "" {
		return "", nil, ErrTwoFAOn
	}
	secret = NewTOTPSecret()
	tf.PendingSecret = secret
	tf.PendingHash = ""
	tf.PendingExpires = s.now().Add(setupTTL).Unix()
	tf.PendingSent = 0
	if err := s.st.SaveTwoFA(ctx, tf); err != nil {
		return "", nil, err
	}
	qr, err = QRPng(secret, email, s.opts.SiteURL.Hostname())
	if err != nil {
		return "", nil, err
	}
	return secret, qr, nil
}

// ActivateTOTP checks the first code against the pending secret, turns TOTP on and
// returns the recovery codes. They are shown once and never stored in plain text.
func (s *Service) ActivateTOTP(ctx context.Context, userID, code string) ([]string, error) {
	tf, ok, err := s.st.TwoFA(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !ok || tf.Method != "" || tf.PendingSecret == "" || s.now().Unix() > tf.PendingExpires {
		return nil, ErrToken
	}
	if !ValidTOTP(tf.PendingSecret, code, s.now()) {
		return nil, ErrMFA
	}
	plain, hashes := NewRecoveryCodes(s.opts.Secret, recoveryCount)
	tf.Method = TwoFactorTOTP
	tf.TOTPSecret = tf.PendingSecret
	tf.Recovery = hashes
	tf.PendingSecret, tf.PendingHash, tf.PendingExpires, tf.PendingSent = "", "", 0, 0
	if err := s.st.SaveTwoFA(ctx, tf); err != nil {
		return nil, err
	}
	return plain, nil
}

// StartEmail2FA emails a setup code for the "code by email" second factor.
func (s *Service) StartEmail2FA(ctx context.Context, userID string) error {
	u, ok, err := s.st.User(ctx, userID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidInput
	}
	tf, has, err := s.st.TwoFA(ctx, userID)
	if err != nil {
		return err
	}
	if !has {
		tf = store.TwoFA{UserID: userID}
	}
	if tf.Method != "" {
		return ErrTwoFAOn
	}
	now := s.now()
	if tf.PendingSent != 0 && now.Unix()-tf.PendingSent < int64(resendEvery/time.Second) {
		return ErrThrottled
	}
	code := EmailCode()
	tf.PendingSecret = ""
	tf.PendingHash = TokenHash(s.opts.Secret, purposeEmailOTP+":"+userID, code)
	tf.PendingExpires = now.Add(setupTTL).Unix()
	tf.PendingSent = now.Unix()
	if err := s.st.SaveTwoFA(ctx, tf); err != nil {
		return err
	}
	return s.sendCodeMail(ctx, u.Email, u.Name, code)
}

// ActivateEmail2FA turns the emailed code on after it is confirmed.
func (s *Service) ActivateEmail2FA(ctx context.Context, userID, code string) error {
	tf, has, err := s.st.TwoFA(ctx, userID)
	if err != nil {
		return err
	}
	if !has || tf.Method != "" || tf.PendingHash == "" || s.now().Unix() > tf.PendingExpires {
		return ErrToken
	}
	want := TokenHash(s.opts.Secret, purposeEmailOTP+":"+userID, NormalizeCode(code))
	if subtle.ConstantTimeCompare([]byte(want), []byte(tf.PendingHash)) != 1 {
		return ErrMFA
	}
	tf.Method = TwoFactorEmail
	tf.TOTPSecret, tf.Recovery = "", nil
	tf.PendingSecret, tf.PendingHash, tf.PendingExpires, tf.PendingSent = "", "", 0, 0
	return s.st.SaveTwoFA(ctx, tf)
}

// Disable2FA turns the second factor off and drops its secrets.
func (s *Service) Disable2FA(ctx context.Context, userID string) error {
	return s.st.DeleteTwoFA(ctx, userID)
}

// DeleteAccount removes the user from PocketBase and everything local. Like counters stay.
func (s *Service) DeleteAccount(ctx context.Context, userID, password string) error {
	u, ok, err := s.st.User(ctx, userID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidInput
	}
	if _, err := s.id.AuthWithPassword(ctx, u.Email, password); errors.Is(err, pocketbase.ErrInvalidCredentials) {
		return ErrInvalidCredentials
	} else if err != nil {
		return err
	}
	if err := s.id.DeleteUser(ctx, userID); err != nil && !errors.Is(err, pocketbase.ErrNotFound) {
		return err
	}
	return s.st.DeleteUser(ctx, userID)
}

// Run sweeps expired sessions and tokens, and deletes accounts that never confirmed
// their email within the link lifetime. It stops when ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	s.Sweep(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Sweep(ctx)
		}
	}
}

// Sweep removes expired rows and unconfirmed accounts. Run calls it every minute.
func (s *Service) Sweep(ctx context.Context) {
	now := s.now()
	s.sweepUnverified(ctx, now)
	if err := s.st.PruneAuth(ctx, now); err != nil {
		s.log.Warn("prune auth", "err", err)
	}
}

// sweepUnverified deletes accounts whose confirmation link expired unconfirmed.
// It runs before PruneAuth, while the expired verify tokens still point at them.
func (s *Service) sweepUnverified(ctx context.Context, now time.Time) {
	expired, err := s.st.ExpiredTokens(ctx, store.TokenVerify, now)
	if err != nil {
		s.log.Warn("expired verify tokens", "err", err)
		return
	}
	users := map[string]bool{}
	for _, t := range expired {
		users[t.UserID] = true
	}
	for uid := range users {
		_ = s.st.DeleteTokens(ctx, uid, store.TokenVerify)
		pu, err := s.id.GetUser(ctx, uid)
		if errors.Is(err, pocketbase.ErrNotFound) {
			_ = s.st.DeleteUser(ctx, uid)
			continue
		}
		if err != nil {
			s.log.Warn("sweep user", "err", err)
			continue
		}
		if pu.Verified {
			continue
		}
		if err := s.id.DeleteUser(ctx, uid); err != nil && !errors.Is(err, pocketbase.ErrNotFound) {
			s.log.Warn("delete unverified account", "err", err)
			continue
		}
		if err := s.st.DeleteUser(ctx, uid); err != nil {
			s.log.Warn("delete unverified account", "err", err)
		}
		s.log.Info("unverified account removed")
	}
}

// newSession creates a session row and returns the cookie value and CSRF token.
func (s *Service) newSession(ctx context.Context, userID string, remember bool) (SignIn, error) {
	tok, csrf := RandomToken(), RandomToken()
	now := s.now()
	err := s.st.CreateSession(ctx, store.Session{
		TokenHash: TokenHash(s.opts.Secret, purposeSession, tok), UserID: userID, CSRF: csrf,
		Created: now, Expires: now.Add(s.opts.TTL), Remember: remember,
	})
	if err != nil {
		return SignIn{}, err
	}
	in := SignIn{Token: tok, CSRF: csrf}
	if remember {
		in.MaxAge = int(s.opts.TTL / time.Second)
	}
	return in, nil
}

// sendVerify stores a verify token and emails the link.
func (s *Service) sendVerify(ctx context.Context, u pocketbase.User) error {
	tok := RandomToken()
	if err := s.st.DeleteTokens(ctx, u.ID, store.TokenVerify); err != nil {
		return err
	}
	if err := s.st.AddToken(ctx, TokenHash(s.opts.Secret, purposeVerify, tok), u.ID, store.TokenVerify, s.now().Add(verifyTTL)); err != nil {
		return err
	}
	subject, body := s.verifyMail(u.Name, s.link("/verify", tok))
	if err := s.mail.Send(ctx, u.Email, subject, body); err != nil {
		s.log.Warn("verify mail failed", "err", err)
		return err
	}
	return nil
}

func (s *Service) sendCodeMail(ctx context.Context, email, name, code string) error {
	subject, body := s.codeMail(name, code)
	if err := s.mail.Send(ctx, email, subject, body); err != nil {
		s.log.Warn("code mail failed", "err", err)
		return err
	}
	return nil
}

func (s *Service) link(path, token string) string {
	u := *s.opts.SiteURL
	u.Path = path
	u.RawQuery = url.Values{"token": {token}}.Encode()
	return u.String()
}

func (s *Service) verifyMail(name, link string) (subject, body string) {
	host := s.opts.SiteURL.Hostname()
	subject = "Подтвердите почту — " + host + " / Confirm your email"
	body = "Здравствуйте, " + name + "!\n\n" +
		"Чтобы подтвердить почту, откройте ссылку (действует 15 минут):\n" + link + "\n\n" +
		"Если вы не регистрировались, просто удалите это письмо.\n\n" +
		"— — —\n\n" +
		"Hi " + name + ",\n\n" +
		"Confirm your email by opening this link (valid for 15 minutes):\n" + link + "\n\n" +
		"If you did not sign up, just ignore this email.\n"
	return subject, body
}

func (s *Service) resetMail(name, link string) (subject, body string) {
	host := s.opts.SiteURL.Hostname()
	subject = "Сброс пароля — " + host + " / Password reset"
	body = "Здравствуйте, " + name + "!\n\n" +
		"Чтобы задать новый пароль, откройте ссылку (действует 30 минут):\n" + link + "\n\n" +
		"Если вы не просили сброс, просто удалите это письмо: пароль останется прежним.\n\n" +
		"— — —\n\n" +
		"Hi " + name + ",\n\n" +
		"To set a new password, open this link (valid for 30 minutes):\n" + link + "\n\n" +
		"If you did not ask for a reset, just ignore this email; your password stays the same.\n"
	return subject, body
}

func (s *Service) codeMail(name, code string) (subject, body string) {
	host := s.opts.SiteURL.Hostname()
	subject = "Код для входа — " + host + " / Sign-in code"
	body = "Здравствуйте, " + name + "!\n\n" +
		"Код для входа: " + code + "\n\n" +
		"Код действует 10 минут. Если вы не входили, смените пароль.\n\n" +
		"— — —\n\n" +
		"Hi " + name + ",\n\n" +
		"Your sign-in code: " + code + "\n\n" +
		"The code is valid for 10 minutes. If this was not you, change your password.\n"
	return subject, body
}

// matchRecovery drops one matching recovery code hash and reports whether it matched.
func matchRecovery(secret []byte, hashes []string, code string) ([]string, bool) {
	norm := NormalizeRecovery(code)
	if norm == "" {
		return hashes, false
	}
	want := HashRecoveryCode(secret, norm)
	for i, h := range hashes {
		if subtle.ConstantTimeCompare([]byte(h), []byte(want)) == 1 {
			return append(hashes[:i:i], hashes[i+1:]...), true
		}
	}
	return hashes, false
}

// LocalNext keeps a redirect target on this site: an absolute path starting with one
// slash, with no backslash, scheme or second slash.
func LocalNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") ||
		strings.Contains(next, "://") {
		return "/"
	}
	for i := 0; i < len(next); i++ {
		if c := next[i]; c < 0x20 || c == 0x7f || c == '\\' {
			return "/"
		}
	}
	return next
}

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func mirrorUser(u pocketbase.User) store.User {
	return store.User{ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role, Created: u.Created}
}

// NewWebDAVPassword makes a random WebDAV password for the admin, stores only its
// hash and returns the plaintext once.
func (s *Service) NewWebDAVPassword(ctx context.Context, userID string) (string, error) {
	pass := RandomToken()
	if err := s.st.SetWebDAVPassword(ctx, userID, TokenHash(s.opts.Secret, purposeWebDAV, pass), s.now()); err != nil {
		return "", err
	}
	return pass, nil
}

// ClearWebDAVPassword removes the user's WebDAV password.
func (s *Service) ClearWebDAVPassword(ctx context.Context, userID string) error {
	return s.st.ClearWebDAVPassword(ctx, userID)
}

// WebDAVPasswordSet reports whether the user has a WebDAV password and when it was made.
func (s *Service) WebDAVPasswordSet(ctx context.Context, userID string) (created time.Time, ok bool, err error) {
	_, created, ok, err = s.st.WebDAVPassword(ctx, userID)
	return created, ok, err
}

// WebDAVConfigured reports whether any admin has a stored WebDAV password.
func (s *Service) WebDAVConfigured(ctx context.Context) bool {
	hashes, err := s.st.WebDAVHashes(ctx)
	if err != nil {
		s.log.Error("read webdav passwords", "err", err)
		return false
	}
	return len(hashes) > 0
}

// CheckWebDAVPassword reports whether pass matches the stored WebDAV password of an admin.
func (s *Service) CheckWebDAVPassword(ctx context.Context, pass string) bool {
	if pass == "" {
		return false
	}
	hashes, err := s.st.WebDAVHashes(ctx)
	if err != nil {
		s.log.Error("read webdav passwords", "err", err)
		return false
	}
	want := TokenHash(s.opts.Secret, purposeWebDAV, pass)
	for _, h := range hashes {
		if subtle.ConstantTimeCompare([]byte(h), []byte(want)) == 1 {
			owner, ok, err := s.st.WebDAVOwner(ctx, h)
			if err != nil || !ok {
				continue
			}
			u, err := s.RefreshUser(ctx, owner)
			// A demoted or deleted admin no longer opens /dav/.
			return err == nil && u.Role == store.RoleAdmin
		}
	}
	return false
}
