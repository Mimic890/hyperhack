package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mimic890/hyperhack/internal/auth"
	"github.com/Mimic890/hyperhack/internal/config"
	"github.com/Mimic890/hyperhack/internal/content"
	"github.com/Mimic890/hyperhack/internal/pocketbase"
	"github.com/Mimic890/hyperhack/internal/store"
	"github.com/Mimic890/hyperhack/internal/vault"
)

// fakePB is an in-memory Identity for the account flow tests.
type fakePB struct {
	mu    sync.Mutex
	seq   int
	users map[string]pocketbase.User
	pass  map[string]string
}

func newFakePB() *fakePB {
	return &fakePB{users: map[string]pocketbase.User{}, pass: map[string]string{}}
}

func (f *fakePB) EnsureUsersCollection(context.Context) error { return nil }

func (f *fakePB) CreateUser(_ context.Context, email, password, name string) (pocketbase.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if strings.EqualFold(u.Email, email) {
			return pocketbase.User{}, pocketbase.ErrEmailExists
		}
	}
	f.seq++
	u := pocketbase.User{ID: fmt.Sprintf("u%d", f.seq), Email: email, Name: name, Role: "user", Created: time.Now()}
	f.users[u.ID] = u
	f.pass[u.ID] = password
	return u, nil
}

func (f *fakePB) FindUserByEmail(_ context.Context, email string) (pocketbase.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if strings.EqualFold(u.Email, email) {
			return u, nil
		}
	}
	return pocketbase.User{}, pocketbase.ErrNotFound
}

func (f *fakePB) GetUser(_ context.Context, id string) (pocketbase.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok {
		return pocketbase.User{}, pocketbase.ErrNotFound
	}
	return u, nil
}

func (f *fakePB) AuthWithPassword(_ context.Context, email, password string) (pocketbase.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, u := range f.users {
		if strings.EqualFold(u.Email, email) && f.pass[id] == password {
			return u, nil
		}
	}
	return pocketbase.User{}, pocketbase.ErrInvalidCredentials
}

func (f *fakePB) SetVerified(_ context.Context, id string, verified bool) error {
	return f.update(id, func(u *pocketbase.User) { u.Verified = verified })
}

func (f *fakePB) SetName(_ context.Context, id, name string) error {
	return f.update(id, func(u *pocketbase.User) { u.Name = name })
}

func (f *fakePB) SetPassword(_ context.Context, id, password string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.users[id]; !ok {
		return pocketbase.ErrNotFound
	}
	f.pass[id] = password
	return nil
}

func (f *fakePB) DeleteUser(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.users[id]; !ok {
		return pocketbase.ErrNotFound
	}
	delete(f.users, id)
	delete(f.pass, id)
	return nil
}

func (f *fakePB) ListUnverifiedBefore(_ context.Context, before time.Time) ([]pocketbase.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []pocketbase.User
	for _, u := range f.users {
		if !u.Verified && u.Created.Before(before) {
			out = append(out, u)
		}
	}
	return out, nil
}

func (f *fakePB) update(id string, fn func(*pocketbase.User)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok {
		return pocketbase.ErrNotFound
	}
	fn(&u)
	f.users[id] = u
	return nil
}

func (f *fakePB) setRole(id, role string) {
	_ = f.update(id, func(u *pocketbase.User) { u.Role = role })
}

// mailSpy keeps the sent messages for the assertions.
type mailSpy struct {
	mu   sync.Mutex
	msgs []spyMsg
	fail error
}

type spyMsg struct{ To, Subject, Body string }

func (m *mailSpy) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.msgs = append(m.msgs, spyMsg{to, subject, body})
	return nil
}

func (m *mailSpy) last(t *testing.T, to string) spyMsg {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.msgs) - 1; i >= 0; i-- {
		if m.msgs[i].To == to {
			return m.msgs[i]
		}
	}
	t.Fatalf("no mail to %s", to)
	return spyMsg{}
}

func (m *mailSpy) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.msgs)
}

var (
	linkRe   = regexp.MustCompile(`https://example\.com/(verify|reset)\?token=([A-Za-z0-9_-]+)`)
	codeRe   = regexp.MustCompile(`(?m)^Код для входа: (\d{6})$`)
	csrfRe   = regexp.MustCompile(`name="csrf" value="([A-Za-z0-9_-]+)"`)
	secretRe = regexp.MustCompile(`<code id="totp-secret">([A-Z2-7]+)</code>`)
)

func linkToken(t *testing.T, body, kind string) string {
	t.Helper()
	m := linkRe.FindAllStringSubmatch(body, -1)
	for _, g := range m {
		if g[1] == kind {
			return g[2]
		}
	}
	t.Fatalf("no %s link in:\n%s", kind, body)
	return ""
}

// accountsSite is a site with accounts on, an in-memory PocketBase and a mail spy.
func accountsSite(t *testing.T, mods ...func(*config.Config)) (*testSite, *fakePB, *mailSpy) {
	t.Helper()
	cfg := testConfig()
	cfg.PocketBaseURL = "http://pb.test"
	cfg.AuthSecret = strings.Repeat("a", 32)
	cfg.SessionTTL = 7 * 24 * time.Hour
	cfg.SessionRenew = 2 * 24 * time.Hour
	cfg.RateAuth = config.Rate{N: 1000, Per: time.Minute}
	cfg.RateAdmin = config.Rate{N: 1000, Per: time.Minute}
	cfg.MaxPostBytes, cfg.MaxAssetBytes, cfg.MaxObjects = 1<<20, 5<<20, 200
	cfg.RSSLimit = 10
	st, err := store.Open(t.TempDir(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	pb, ml := newFakePB(), &mailSpy{}
	svc := auth.New(st, pb, ml, auth.Options{SiteURL: cfg.SiteURL, Secret: []byte(cfg.AuthSecret), TTL: cfg.SessionTTL, Renew: cfg.SessionRenew})

	v, dir := editorVault(t, map[string]string{
		"a.md":       "---\ntitle: Заметка\ndate: 2026-11-02\nlang: ru\n---\nText.\n",
		"zametka.md": "---\ntitle: Note\ndate: 2026-11-01\n---\nText.\n",
	})
	cfg.VaultDir, cfg.DataDir = dir, t.TempDir()
	for _, m := range mods {
		m(cfg)
	}
	s := &testSite{}
	s.cfg = cfg
	s.idx.Store(v.Index())
	s.d = testDeps(t, v.Index)
	s.d.Store, s.d.Auth = st, svc
	s.d.Vault = v
	s.d.Sync = v.Sync
	s.h = New(slog.New(slog.DiscardHandler), cfg, s.d)
	return s, pb, ml
}

// editorVault writes posts into a temp vault folder and scans it.
func editorVault(t *testing.T, files map[string]string) (*vault.Vault, string) {
	t.Helper()
	dir := t.TempDir()
	for key, src := range files {
		full := filepath.Join(dir, filepath.FromSlash(key))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	v := vault.New(dir, content.NewRenderer("en"), vault.Options{MaxPostBytes: 1 << 20, MaxAssetBytes: 5 << 20, MaxObjects: 200}, slog.New(slog.DiscardHandler))
	if err := v.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	return v, dir
}

func formHdr() map[string]string {
	return map[string]string{
		"Content-Type":   "application/x-www-form-urlencoded",
		"Origin":         "https://example.com",
		"Sec-Fetch-Site": "same-origin",
	}
}

func (s *testSite) postForm(t *testing.T, path string, vals url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return s.do("POST", path, vals.Encode(), formHdr(), cookies...)
}

func cookieOf(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func altchaValue(t *testing.T, s *testSite) string {
	t.Helper()
	b, err := json.Marshal(solve(t, s))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// registerAndVerify creates a verified account and returns its session cookie.
func registerAndVerify(t *testing.T, s *testSite, ml *mailSpy, name, email, password string) *http.Cookie {
	t.Helper()
	vals := url.Values{"name": {name}, "email": {email}, "password": {password}, "password2": {password}, "altcha": {altchaValue(t, s)}}
	if rec := s.postForm(t, "/register", vals); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Check your email") {
		t.Fatalf("register = %d %s", rec.Code, rec.Body.String())
	}
	token := linkToken(t, ml.last(t, email).Body, "verify")
	rec := s.get("/verify?token=" + token)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `name="password"`) {
		t.Fatalf("verify form = %d", rec.Code)
	}
	rec = s.postForm(t, "/verify", url.Values{"token": {token}, "password": {password}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?ok=verified" {
		t.Fatalf("verify = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if cookieOf(rec, "sid") != nil {
		t.Fatal("verify must not sign the reader in")
	}
	rec = login(t, s, email, password, false, "/account")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login after verify = %d", rec.Code)
	}
	c := cookieOf(rec, "sid")
	if c == nil {
		t.Fatal("login after verify set no session cookie")
	}
	return c
}

func login(t *testing.T, s *testSite, email, password string, remember bool, next string) *httptest.ResponseRecorder {
	t.Helper()
	vals := url.Values{"email": {email}, "password": {password}, "next": {next}, "altcha": {altchaValue(t, s)}}
	if remember {
		vals.Set("remember", "1")
	}
	return s.postForm(t, "/login", vals)
}

func csrfFrom(t *testing.T, body string) string {
	t.Helper()
	m := csrfRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no csrf token in page")
	}
	return m[1]
}

func TestAccountsPagesAndGates(t *testing.T) {
	s, _, _ := accountsSite(t)
	if rec := s.get("/account"); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?next=/account" {
		t.Errorf("guest /account = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := s.get("/admin"); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?next=/admin" {
		t.Errorf("guest /admin = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	rec := s.get("/login")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("login page = %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	body := rec.Body.String()
	mustContain(t, body,
		`<meta name="robots" content="noindex">`,
		`<form class="auth-form" method="post" action="/login" data-altcha`,
		`name="altcha"`, `name="email"`, `name="password"`, `name="remember"`,
		`src="/static/altcha.js?v=`, `src="/static/auth.js?v=`,
		`href="/login" title="Sign in"`,
		`href="/register"`, `href="/forgot"`,
	)
	if got := s.get("/register").Code; got != 200 {
		t.Errorf("register page = %d", got)
	}
	if got := s.get("/forgot").Code; got != 200 {
		t.Errorf("forgot page = %d", got)
	}
	if got := s.get("/reset").Code; got != 404 {
		t.Errorf("/reset without token = %d", got)
	}
	if got := s.get("/reset?token=abc").Code; got != 200 {
		t.Errorf("/reset = %d", got)
	}
	if rec := s.get("/login/2fa"); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Errorf("/login/2fa without a challenge = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if got := s.get("/logout").Code; got != http.StatusMethodNotAllowed {
		t.Errorf("GET /logout = %d, want 405", got)
	}
	// Accounts off: the routes do not exist.
	off := seoSite(t)
	for _, path := range []string{"/login", "/register", "/account", "/admin", "/forgot"} {
		if got := off.get(path).Code; got != 404 {
			t.Errorf("accounts off: %s = %d, want 404", path, got)
		}
	}
	if strings.Contains(off.get("/posts/zametka").Body.String(), "login-modal") {
		t.Error("login window rendered with accounts off")
	}
}

func TestRegisterVerifyLogin(t *testing.T) {
	s, pb, ml := accountsSite(t)
	password := "very-secret-password-1"
	vals := url.Values{"name": {"Ann"}, "email": {"ann@example.com"}, "password": {password}, "password2": {password}}
	// Missing ALTCHA is refused with the form again.
	if rec := s.postForm(t, "/register", vals); rec.Code != 400 || !strings.Contains(rec.Body.String(), "anti-bot check failed") {
		t.Fatalf("register without altcha = %d", rec.Code)
	}
	vals.Set("altcha", altchaValue(t, s))
	if rec := s.postForm(t, "/register", vals); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Check your email") || !strings.Contains(rec.Body.String(), "ann@example.com") {
		t.Fatalf("register = %d %s", rec.Code, rec.Body.String())
	}
	if ml.count() != 1 {
		t.Fatalf("mails = %d", ml.count())
	}
	msg := ml.last(t, "ann@example.com")
	if !strings.Contains(msg.Subject, "Confirm your email") || !strings.Contains(msg.Body, "15 minutes") {
		t.Errorf("verify mail = %q", msg.Subject)
	}
	token := linkToken(t, msg.Body, "verify")
	// The account exists in PocketBase, unverified; login says to confirm first.
	if u, _ := pb.FindUserByEmail(context.Background(), "ann@example.com"); u.Verified {
		t.Error("user verified before the link")
	}
	if rec := login(t, s, "ann@example.com", password, false, "/"); rec.Code != 403 || !strings.Contains(rec.Body.String(), "Confirm your email first") {
		t.Errorf("unverified login = %d", rec.Code)
	}
	// The verify link shows a password form and consumes nothing on GET.
	rec := s.get("/verify?token=" + token)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `name="password"`) {
		t.Fatalf("verify form = %d", rec.Code)
	}
	if rec := s.get("/verify?token=" + token); rec.Code != http.StatusOK {
		t.Errorf("second GET verify = %d", rec.Code)
	}
	if rec := s.postForm(t, "/verify", url.Values{"token": {token}, "password": {"wrong-password-1"}}); rec.Code != 401 || !strings.Contains(rec.Body.String(), "Wrong password") {
		t.Errorf("verify wrong password = %d", rec.Code)
	}
	rec = s.postForm(t, "/verify", url.Values{"token": {token}, "password": {password}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?ok=verified" || cookieOf(rec, "sid") != nil {
		t.Fatalf("verify = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := s.postForm(t, "/verify", url.Values{"token": {token}, "password": {password}}); rec.Code != 400 || !strings.Contains(rec.Body.String(), "The link did not work") {
		t.Errorf("second verify = %d", rec.Code)
	}
	// Now the password login works and the account page opens.
	rec = login(t, s, "ann@example.com", password, false, "/account")
	c := cookieOf(rec, "sid")
	if c == nil {
		t.Fatal("login after verify set no cookie")
	}
	if p := s.get("/account", c); p.Code != 200 || !strings.Contains(p.Body.String(), "ann@example.com") {
		t.Errorf("account after verify = %d", p.Code)
	}
}

func TestSessionAndLogin(t *testing.T) {
	s, _, ml := accountsSite(t)
	password := "very-secret-password-1"
	c := registerAndVerify(t, s, ml, "Ann", "ann@example.com", password)
	page := s.get("/account", c)
	if page.Code != 200 {
		t.Fatalf("account = %d", page.Code)
	}
	mustContain(t, page.Body.String(), "Ann", "ann@example.com", "Sign out on all devices", "Change password", `data-dialog-open="change-password"`, `<dialog class="login-modal" id="change-password"`, "Two-factor", "Delete account")
	// Logout ends the session and clears the cookie.
	vals := url.Values{"csrf": {csrfFrom(t, page.Body.String())}}
	rec := s.postForm(t, "/logout", vals, c)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("logout = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if cc := cookieOf(rec, "sid"); cc == nil || cc.MaxAge >= 0 {
		t.Error("logout did not clear the cookie")
	}
	if rec := s.get("/account", c); rec.Code != http.StatusSeeOther {
		t.Errorf("/account with the ended session = %d", rec.Code)
	}
	// Wrong password.
	if rec := login(t, s, "ann@example.com", "nope-nope-nope", false, "/"); rec.Code != 401 || !strings.Contains(rec.Body.String(), "Wrong email or password") {
		t.Errorf("bad login = %d", rec.Code)
	}
	// Missing ALTCHA.
	rec = s.postForm(t, "/login", url.Values{"email": {"ann@example.com"}, "password": {password}})
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "anti-bot check failed") {
		t.Errorf("login without altcha = %d", rec.Code)
	}
	// Correct password with next and remember.
	rec = login(t, s, "ann@example.com", password, true, "/account")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/account" {
		t.Fatalf("login = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	cc := cookieOf(rec, "sid")
	if cc == nil || !cc.HttpOnly || !cc.Secure || cc.SameSite != http.SameSiteLaxMode || cc.MaxAge != int((7*24*time.Hour).Seconds()) {
		t.Errorf("remember cookie = %+v", cc)
	}
	if got := s.get("/account", cc); got.Code != 200 {
		t.Errorf("account after login = %d", got.Code)
	}
	// Without remember the cookie has no Max-Age.
	if cc := cookieOf(login(t, s, "ann@example.com", password, false, "/"), "sid"); cc == nil || cc.MaxAge != 0 {
		t.Errorf("session cookie = %+v", cc)
	}
	// The next target stays on this site: a second slash is not a local path.
	if rec := login(t, s, "ann@example.com", password, false, "//evil.example/x"); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Errorf("open redirect: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// GET on a POST-only account path is 405.
	for _, path := range []string{"/logout", "/account/name", "/account/delete", "/login/2fa/resend"} {
		if got := s.get(path).Code; got != http.StatusMethodNotAllowed {
			t.Errorf("GET %s = %d, want 405", path, got)
		}
	}
}

func TestTOTPFlow(t *testing.T) {
	s, _, ml := accountsSite(t)
	password := "very-secret-password-1"
	c := registerAndVerify(t, s, ml, "Ann", "ann@example.com", password)
	csrf := csrfFrom(t, s.get("/account", c).Body.String())

	// The setup page first asks for the account password (no side effects on GET).
	if rec := s.get("/account/2fa/totp", c); rec.Code != 200 || !strings.Contains(rec.Body.String(), `name="password"`) || strings.Contains(rec.Body.String(), "data:image/png") {
		t.Fatalf("totp confirm page = %d", rec.Code)
	}
	if rec := s.postForm(t, "/account/2fa/totp", url.Values{"csrf": {csrf}, "password": {"wrong-password-1"}}, c); rec.Code != 401 || !strings.Contains(rec.Body.String(), "Wrong password") {
		t.Fatalf("totp wrong password = %d", rec.Code)
	}
	// Start the setup: the page carries a QR data URL and the secret.
	rec := s.postForm(t, "/account/2fa/totp", url.Values{"csrf": {csrf}, "password": {password}}, c)
	if rec.Code != 200 {
		t.Fatalf("totp page = %d", rec.Code)
	}
	body := rec.Body.String()
	mustContain(t, body, `src="data:image/png;base64,`, `id="totp-secret"`, `autocomplete="one-time-code"`)
	m := secretRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no TOTP secret on the page")
	}
	secret := m[1]

	// A wrong code keeps the setup page with the same secret.
	rec = s.postForm(t, "/account/2fa/totp/activate", url.Values{"csrf": {csrf}, "code": {"000000"}}, c)
	if rec.Code != 401 || !strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("bad totp code = %d", rec.Code)
	}

	code, err := auth.TOTPCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	rec = s.postForm(t, "/account/2fa/totp/activate", url.Values{"csrf": {csrf}, "code": {code}}, c)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Recovery codes") {
		t.Fatalf("activate totp = %d", rec.Code)
	}
	codes := regexp.MustCompile(`<li>([A-Z0-9-]+)</li>`).FindAllStringSubmatch(rec.Body.String(), -1)
	if len(codes) != 8 {
		t.Fatalf("recovery codes = %d, want 8", len(codes))
	}
	if got := s.get("/account", c).Body.String(); !strings.Contains(got, "Two-factor authentication") || !strings.Contains(got, "On</strong> — code from an app") || !strings.Contains(got, "twofa-check") || !strings.Contains(got, "Disable 2FA") || !strings.Contains(got, `data-dialog-open="disable-2fa"`) || !strings.Contains(got, `<dialog class="login-modal" id="disable-2fa"`) || !strings.Contains(got, "Recovery codes left: 8") {
		t.Errorf("account page after totp: %s", got)
	}

	// Login now goes through the code step.
	rec = login(t, s, "ann@example.com", password, false, "/account")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login/2fa" {
		t.Fatalf("login with 2fa = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	mfa := cookieOf(rec, "mfa")
	if mfa == nil || cookieOf(rec, "sid") != nil {
		t.Fatal("2fa login must hand out only the mfa cookie")
	}
	if p := s.get("/login/2fa", mfa); p.Code != 200 || !strings.Contains(p.Body.String(), "6-digit code") {
		t.Fatalf("2fa page = %d", p.Code)
	}
	code, _ = auth.TOTPCode(secret, time.Now().Add(30*time.Second))
	rec = s.postForm(t, "/login/2fa", url.Values{"code": {code}}, mfa)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/account" || cookieOf(rec, "sid") == nil {
		t.Fatalf("2fa verify = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if cc := cookieOf(rec, "mfa"); cc == nil || cc.MaxAge >= 0 {
		t.Error("mfa cookie was not cleared")
	}
	if rec := s.postForm(t, "/login/2fa", url.Values{"code": {"000000"}}, mfa); rec.Code == 200 {
		t.Error("reused mfa cookie accepted")
	}
	// The same TOTP code cannot be replayed in a fresh challenge.
	rec = login(t, s, "ann@example.com", password, false, "/")
	mfa = cookieOf(rec, "mfa")
	if rec := s.postForm(t, "/login/2fa", url.Values{"code": {code}}, mfa); rec.Code != http.StatusUnauthorized {
		t.Errorf("replayed TOTP code = %d, want 401", rec.Code)
	}

	// A recovery code works once.
	rec = login(t, s, "ann@example.com", password, false, "/")
	mfa = cookieOf(rec, "mfa")
	rec = s.postForm(t, "/login/2fa", url.Values{"code": {codes[0][1]}}, mfa)
	if rec.Code != http.StatusSeeOther || cookieOf(rec, "sid") == nil {
		t.Fatalf("recovery code = %d", rec.Code)
	}
	rec = login(t, s, "ann@example.com", password, false, "/")
	mfa = cookieOf(rec, "mfa")
	if rec = s.postForm(t, "/login/2fa", url.Values{"code": {codes[0][1]}}, mfa); rec.Code != 401 {
		t.Errorf("reused recovery code = %d", rec.Code)
	}

	// Logout-all needs password + 2FA code while 2FA is on.
	if rec := s.postForm(t, "/account/logout-all", url.Values{"csrf": {csrf}, "password": {password}}, c); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/account?err=2fa" {
		t.Errorf("logout-all without 2FA code = %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// Disabling asks for the password and turns the factor off.
	acct := s.get("/account", c).Body.String()
	if !strings.Contains(acct, "Recovery codes left: 7") {
		t.Error("recovery code was not used up")
	}
	csrf = csrfFrom(t, acct)
	rec = s.postForm(t, "/account/2fa/disable", url.Values{"csrf": {csrf}, "password": {"wrong-password-1"}}, c)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/account?err=password" {
		t.Errorf("disable with a bad password = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	rec = s.postForm(t, "/account/2fa/disable", url.Values{"csrf": {csrf}, "password": {password}}, c)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/account?ok=2fa_off" {
		t.Errorf("disable = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := login(t, s, "ann@example.com", password, false, "/"); rec.Code != http.StatusSeeOther || cookieOf(rec, "sid") == nil {
		t.Errorf("login after disable = %d", rec.Code)
	}
}

func TestEmail2FAFlow(t *testing.T) {
	s, _, ml := accountsSite(t)
	password := "very-secret-password-1"
	c := registerAndVerify(t, s, ml, "Ann", "ann@example.com", password)
	csrf := csrfFrom(t, s.get("/account", c).Body.String())

	if rec := s.get("/account/2fa/email", c); rec.Code != 200 || !strings.Contains(rec.Body.String(), `name="password"`) || strings.Contains(rec.Body.String(), "We sent a code by email") {
		t.Fatalf("email 2fa confirm page = %d", rec.Code)
	}
	rec := s.postForm(t, "/account/2fa/email", url.Values{"csrf": {csrf}, "password": {password}}, c)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "We sent a code by email") {
		t.Fatalf("email 2fa setup = %d", rec.Code)
	}
	m := codeRe.FindStringSubmatch(ml.last(t, "ann@example.com").Body)
	if m == nil {
		t.Fatal("no setup code in mail")
	}
	rec = s.postForm(t, "/account/2fa/email/activate", url.Values{"csrf": {csrf}, "code": {m[1]}}, c)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Recovery codes") {
		t.Fatalf("activate email 2fa = %d", rec.Code)
	}

	rec = login(t, s, "ann@example.com", password, false, "/")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login/2fa" {
		t.Fatalf("login with email 2fa = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	mfa := cookieOf(rec, "mfa")
	m = codeRe.FindStringSubmatch(ml.last(t, "ann@example.com").Body)
	if m == nil {
		t.Fatal("no sign-in code in mail")
	}
	if p := s.get("/login/2fa", mfa); !strings.Contains(p.Body.String(), "/login/2fa/resend") {
		t.Error("email 2fa page has no resend button")
	}
	// Resend right away is throttled.
	if rec := s.postForm(t, "/login/2fa/resend", nil, mfa); rec.Code != http.StatusTooManyRequests {
		t.Errorf("immediate resend = %d, want 429", rec.Code)
	}
	rec = s.postForm(t, "/login/2fa", url.Values{"code": {m[1]}}, mfa)
	if rec.Code != http.StatusSeeOther || cookieOf(rec, "sid") == nil {
		t.Fatalf("email code verify = %d", rec.Code)
	}

	// Five wrong codes drop the challenge; the form then sends the reader back to /login.
	rec = login(t, s, "ann@example.com", password, false, "/")
	mfa = cookieOf(rec, "mfa")
	for i := range 4 {
		if r := s.postForm(t, "/login/2fa", url.Values{"code": {"111111"}}, mfa); r.Code == http.StatusSeeOther {
			t.Fatalf("wrong code %d accepted", i+1)
		}
	}
	if rec := s.postForm(t, "/login/2fa", url.Values{"code": {"111111"}}, mfa); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Errorf("fifth wrong code = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := s.postForm(t, "/login/2fa", url.Values{"code": {"111111"}}, mfa); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Errorf("after the challenge is gone = %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestPasswordResetFlow(t *testing.T) {
	s, _, ml := accountsSite(t)
	password := "very-secret-password-1"
	c := registerAndVerify(t, s, ml, "Ann", "ann@example.com", password)

	// Unknown address: same answer, no mail.
	before := ml.count()
	if rec := s.postForm(t, "/forgot", url.Values{"email": {"nobody@example.com"}, "altcha": {altchaValue(t, s)}}); rec.Code != 200 || !strings.Contains(rec.Body.String(), "If the account exists") {
		t.Fatalf("forgot unknown = %d", rec.Code)
	}
	if ml.count() != before {
		t.Error("mail sent to an unknown address")
	}
	if rec := s.postForm(t, "/forgot", url.Values{"email": {"ann@example.com"}}); rec.Code != 400 {
		t.Errorf("forgot without altcha = %d", rec.Code)
	}
	if rec := s.postForm(t, "/forgot", url.Values{"email": {"ann@example.com"}, "altcha": {altchaValue(t, s)}}); rec.Code != 200 {
		t.Fatalf("forgot = %d", rec.Code)
	}
	msg := ml.last(t, "ann@example.com")
	if !strings.Contains(msg.Body, "30 minutes") {
		t.Errorf("reset mail body: %s", msg.Body)
	}
	token := linkToken(t, msg.Body, "reset")
	if rec := s.get("/reset?token=" + token); rec.Code != 200 || !strings.Contains(rec.Body.String(), `name="password2"`) {
		t.Fatalf("reset page = %d", rec.Code)
	}
	// A short password is refused without using the link.
	if rec := s.postForm(t, "/reset", url.Values{"token": {token}, "password": {"short"}, "password2": {"short"}}); rec.Code != 400 || !strings.Contains(rec.Body.String(), "8 to 71") {
		t.Errorf("short password = %d", rec.Code)
	}
	// Mismatch does not use the link either.
	if rec := s.postForm(t, "/reset", url.Values{"token": {token}, "password": {"new-password-123"}, "password2": {"new-password-999"}}); rec.Code != 400 || !strings.Contains(rec.Body.String(), "do not match") {
		t.Errorf("mismatch = %d", rec.Code)
	}
	rec := s.postForm(t, "/reset", url.Values{"token": {token}, "password": {"new-password-123"}, "password2": {"new-password-123"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?ok=reset" {
		t.Fatalf("reset = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// The old session and the old password are dead; the new password works.
	if rec := s.get("/account", c); rec.Code != http.StatusSeeOther {
		t.Error("session survived a password reset")
	}
	if rec := login(t, s, "ann@example.com", password, false, "/"); rec.Code != 401 {
		t.Error("old password still works")
	}
	if rec := login(t, s, "ann@example.com", "new-password-123", false, "/"); rec.Code != http.StatusSeeOther || cookieOf(rec, "sid") == nil {
		t.Errorf("new password login = %d", rec.Code)
	}
	// The link is single-use.
	if rec := s.postForm(t, "/reset", url.Values{"token": {token}, "password": {"another-password-1"}, "password2": {"another-password-1"}}); rec.Code != 400 {
		t.Errorf("reused reset link = %d", rec.Code)
	}
}

func TestAccountActions(t *testing.T) {
	s, pb, ml := accountsSite(t)
	password := "very-secret-password-1"
	c := registerAndVerify(t, s, ml, "Ann", "ann@example.com", password)
	page := s.get("/account", c).Body.String()
	csrf := csrfFrom(t, page)

	// Name change needs the CSRF token.
	if rec := s.postForm(t, "/account/name", url.Values{"name": {"Anna"}}, c); rec.Code != 403 {
		t.Errorf("name without csrf = %d, want 403", rec.Code)
	}
	if rec := s.postForm(t, "/account/name", url.Values{"csrf": {csrf}, "name": {"Anna"}}, c); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/account?ok=name" {
		t.Fatalf("name = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if got := s.get("/account", c).Body.String(); !strings.Contains(got, "Anna") {
		t.Error("new name not shown")
	}
	if u, _ := pb.FindUserByEmail(context.Background(), "ann@example.com"); u.Name != "Anna" {
		t.Errorf("pb name = %q", u.Name)
	}
	// Cross-site POST is refused before anything else.
	rec := s.do("POST", "/account/name", url.Values{"csrf": {csrf}, "name": {"Evil"}}.Encode(), map[string]string{
		"Content-Type": "application/x-www-form-urlencoded", "Origin": "https://evil.example",
	}, c)
	if rec.Code != 403 {
		t.Errorf("cross-site account post = %d", rec.Code)
	}

	// A second device signs in; changing the password keeps only the current session.
	second := cookieOf(login(t, s, "ann@example.com", password, false, "/"), "sid")
	if second == nil {
		t.Fatal("second login failed")
	}
	csrf = csrfFrom(t, s.get("/account", c).Body.String())
	rec = s.postForm(t, "/account/password", url.Values{"csrf": {csrf}, "current": {"bad-current-1"}, "password": {"new-password-123"}, "password2": {"new-password-123"}}, c)
	if rec.Header().Get("Location") != "/account?err=password" {
		t.Errorf("bad current password = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	rec = s.postForm(t, "/account/password", url.Values{"csrf": {csrf}, "current": {password}, "password": {"new-password-123"}, "password2": {"new-password-123"}}, c)
	if rec.Header().Get("Location") != "/account?ok=password" {
		t.Errorf("change password = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := s.get("/account", c); rec.Code != 200 {
		t.Error("current session died with the password change")
	}
	if rec := s.get("/account", second); rec.Code != http.StatusSeeOther {
		t.Error("other session survived the password change")
	}

	// Likes: signed-in only, and the counter keeps the like after the account is deleted.
	vote := func(v string) *httptest.ResponseRecorder {
		return s.do("POST", "/api/vote", `{"slug":"a","vote":"`+v+`"}`, jsonSameOrigin, c)
	}
	if rec := s.do("POST", "/api/vote", `{"slug":"a","vote":"like"}`, jsonSameOrigin); rec.Code != 401 {
		t.Errorf("guest vote = %d, want 401", rec.Code)
	}
	if rec := vote("like"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `{"likes":1,"vote":"like"}`) {
		t.Fatalf("vote like = %d %s", rec.Code, rec.Body)
	}
	if rec := vote("like"); !strings.Contains(rec.Body.String(), `"likes":1`) {
		t.Errorf("repeat like = %s", rec.Body)
	}
	if rec := vote("none"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"likes":0`) {
		t.Fatalf("unlike = %d %s", rec.Code, rec.Body)
	}
	if rec := vote("like"); rec.Code != 200 {
		t.Fatalf("re-like = %d", rec.Code)
	}

	// Sign out everywhere ends both sessions.
	csrf = csrfFrom(t, s.get("/account", c).Body.String())
	rec = s.postForm(t, "/account/logout-all", url.Values{"csrf": {csrf}, "password": {"new-password-123"}}, c)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?ok=logout_all" {
		t.Errorf("logout all = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := s.get("/account", c); rec.Code != http.StatusSeeOther {
		t.Error("session survived logout-all")
	}

	// Delete the account: PB record and sessions go, the like counter stays.
	c = cookieOf(login(t, s, "ann@example.com", "new-password-123", false, "/"), "sid")
	csrf = csrfFrom(t, s.get("/account", c).Body.String())
	rec = s.postForm(t, "/account/delete", url.Values{"csrf": {csrf}, "password": {"bad-password-1"}}, c)
	if rec.Header().Get("Location") != "/account?err=password" {
		t.Errorf("delete with a bad password = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	rec = s.postForm(t, "/account/delete", url.Values{"csrf": {csrf}, "password": {"new-password-123"}}, c)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Account deleted") {
		t.Fatalf("delete = %d", rec.Code)
	}
	if _, err := pb.FindUserByEmail(context.Background(), "ann@example.com"); !errors.Is(err, pocketbase.ErrNotFound) {
		t.Error("PB user survived the delete")
	}
	if rec := s.get("/account", c); rec.Code != http.StatusSeeOther {
		t.Error("session survived the delete")
	}
	if v, _ := s.d.Store.PostVotes(context.Background(), "a"); v.Likes != 1 {
		t.Errorf("likes after delete = %d, want 1", v.Likes)
	}
}

func TestAdminGateAndVotesUI(t *testing.T) {
	s, pb, ml := accountsSite(t)
	password := "very-secret-password-1"
	c := registerAndVerify(t, s, ml, "Ann", "ann@example.com", password)
	if rec := s.get("/admin", c); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin /admin = %d, want 403", rec.Code)
	}
	// Guest sees the like button wrapped in a login form and the login window.
	post := s.get("/posts/a").Body.String()
	mustContain(t, post, `class="votes"`, `data-error=`, `data-auth=""`, `<form class="vote-login" method="get" action="/login">`, `id="login-modal"`, `action="/login" data-altcha`, `name="next" value="/posts/a"`)
	if strings.Contains(post, `data-vote="like"`) {
		t.Error("guest post page has an active vote button")
	}
	// The signed-in user sees the active button and no login window.
	post = s.get("/posts/a", c).Body.String()
	mustContain(t, post, `data-auth="1"`, `class="vote like specular-button" data-vote="like" aria-pressed="false"`, `src="/static/auth.js?v=`)
	if strings.Contains(post, `id="login-modal"`) {
		t.Error("login window rendered for a signed-in reader")
	}
	if rec := s.do("POST", "/api/vote", `{"slug":"a","vote":"like"}`, jsonSameOrigin, c); rec.Code != 200 {
		t.Fatalf("vote = %d", rec.Code)
	}
	mustContain(t, s.get("/posts/a", c).Body.String(), `aria-pressed="true"`, `<span class="n">1</span>`)

	// Promote the account in PocketBase: the next login sees the admin role.
	pb.setRole("u1", "admin")
	c2 := cookieOf(login(t, s, "ann@example.com", password, false, "/admin"), "sid")
	rec := s.get("/admin", c2)
	if rec.Code != 200 {
		t.Fatalf("admin page = %d", rec.Code)
	}
	mustContain(t, rec.Body.String(), "Admin", `href="/admin/new"`, `href="/admin/home"`, `href="/admin/edit?key=a.md"`)
}

func TestSignedInViewsCountOnce(t *testing.T) {
	s, _, ml := accountsSite(t)
	password := "very-secret-password-1"
	c := registerAndVerify(t, s, ml, "Ann", "ann@example.com", password)
	beacon := func(view string, first bool, cookie *http.Cookie) *httptest.ResponseRecorder {
		if cookie == nil {
			return s.do("POST", "/api/beacon", beaconBody(view, first, 5), jsonSameOrigin)
		}
		return s.do("POST", "/api/beacon", beaconBody(view, first, 5), jsonSameOrigin, cookie)
	}
	if rec := beacon(view1, true, c); rec.Code != 204 {
		t.Fatalf("beacon = %d", rec.Code)
	}
	if rec := beacon(view2, true, c); rec.Code != 204 {
		t.Fatalf("beacon = %d", rec.Code)
	}
	mustContain(t, s.get("/posts/zametka").Body.String(), "Views: 1")
	// Another account still counts as its own view.
	c2 := registerAndVerify(t, s, ml, "Bob", "bob@example.com", "very-secret-password-2")
	if rec := beacon(view1, true, c2); rec.Code != 204 {
		t.Fatalf("beacon = %d", rec.Code)
	}
	mustContain(t, s.get("/posts/zametka").Body.String(), "Views: 2")
	// Guests keep the daily unique-visitor rule.
	if rec := beacon("cccccccccccccccccccccccccccccccc", true, nil); rec.Code != 204 {
		t.Fatalf("guest beacon = %d", rec.Code)
	}
	mustContain(t, s.get("/posts/zametka").Body.String(), "Views: 3")
}

func TestSweepRemovesUnverified(t *testing.T) {
	s, pb, _ := accountsSite(t)
	ctx := context.Background()
	u, err := pb.CreateUser(ctx, "late@example.com", "very-secret-password-1", "Late")
	if err != nil {
		t.Fatal(err)
	}
	// Keep a live token and an expired one; the sweep must drop the expired one and the account.
	if err := s.d.Store.AddToken(ctx, "live", u.ID, store.TokenVerify, time.Now().Add(15*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.d.Store.AddToken(ctx, "dead", u.ID, store.TokenVerify, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	s.d.Auth.Sweep(ctx)
	if _, err := pb.GetUser(ctx, u.ID); !errors.Is(err, pocketbase.ErrNotFound) {
		t.Error("unverified account survived the sweep")
	}
	if _, ok, _ := s.d.Store.User(ctx, u.ID); ok {
		t.Error("mirror row survived the sweep")
	}
	// A verified account is not touched by the sweep even with an expired token.
	u2, _ := pb.CreateUser(ctx, "ok@example.com", "very-secret-password-2", "Ok")
	_ = pb.SetVerified(ctx, u2.ID, true)
	if err := s.d.Store.AddToken(ctx, "old", u2.ID, store.TokenVerify, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	s.d.Auth.Sweep(ctx)
	if _, err := pb.GetUser(ctx, u2.ID); err != nil {
		t.Error("verified account was deleted by the sweep")
	}
}

func TestRegisterMailFailure(t *testing.T) {
	s, pb, ml := accountsSite(t)
	ml.fail = errors.New("mail: 550 mailbox does not exist")
	vals := url.Values{"name": {"Mail Fail"}, "email": {"nobody@hyperhack.ru"}, "password": {"very-secret-password-1"}, "password2": {"very-secret-password-1"}, "altcha": {altchaValue(t, s)}}
	rec := s.postForm(t, "/register", vals)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("register mail fail = %d", rec.Code)
	}
	mustContain(t, rec.Body.String(), "Could not send the email to this address.")
	if strings.Contains(rec.Body.String(), "accounts service") {
		t.Error("generic unavailable message shown for a mail failure")
	}
	// The pending account can be registered again once mail works.
	ml.fail = nil
	vals.Set("altcha", altchaValue(t, s))
	rec = s.postForm(t, "/register", vals)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Check your email") {
		t.Errorf("retry register = %d", rec.Code)
	}
	_ = pb
}

func TestRegisterPreHijack(t *testing.T) {
	s, pb, ml := accountsSite(t)
	reg := func(password string) *httptest.ResponseRecorder {
		vals := url.Values{"name": {"Victim"}, "email": {"victim@example.com"}, "password": {password}, "password2": {password}, "altcha": {altchaValue(t, s)}}
		return s.postForm(t, "/register", vals)
	}
	rec := reg("attacker-password-1")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Check your email") {
		t.Fatalf("first register = %d", rec.Code)
	}
	// A second registration for the same address looks identical but never replaces
	// the pending account or its password; the address owner gets the mail.
	rec = reg("victim-password-1")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Check your email") {
		t.Fatalf("second register = %d", rec.Code)
	}
	if ml.count() != 2 {
		t.Fatalf("mails = %d, want 2", ml.count())
	}
	if u, _ := pb.FindUserByEmail(context.Background(), "victim@example.com"); u.Verified {
		t.Fatal("account verified before the link")
	}
	// The link only works with the password of the original registration.
	token := linkToken(t, ml.last(t, "victim@example.com").Body, "verify")
	if rec := s.postForm(t, "/verify", url.Values{"token": {token}, "password": {"victim-password-1"}}); rec.Code != 401 {
		t.Errorf("verify with the second password = %d, want 401", rec.Code)
	}
	rec = s.postForm(t, "/verify", url.Values{"token": {token}, "password": {"attacker-password-1"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login?ok=verified" {
		t.Fatalf("verify with the original password = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// A verified address gets the same answer and no new mail.
	before := ml.count()
	if rec := reg("another-password-1"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Check your email") {
		t.Fatalf("register verified = %d", rec.Code)
	}
	if ml.count() != before {
		t.Errorf("verified address got new mail: %d -> %d", before, ml.count())
	}
}

func TestLoginPerAccountThrottle(t *testing.T) {
	s, _, ml := accountsSite(t)
	password := "very-secret-password-1"
	_ = registerAndVerify(t, s, ml, "Ann", "ann@example.com", password)
	for i := range 10 {
		if rec := login(t, s, "ann@example.com", "wrong-password-1", false, "/"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong login %d = %d", i+1, rec.Code)
		}
	}
	rec := login(t, s, "ann@example.com", password, false, "/")
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "Too many attempts") {
		t.Errorf("correct password after failures = %d, want 429", rec.Code)
	}
}
