package server

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/altcha-org/altcha-lib-go/v2"

	"github.com/Mimic890/hyperhack/internal/auth"
	"github.com/Mimic890/hyperhack/internal/store"
)

const (
	cookieSession = "sid"
	cookieMFA     = "mfa"
	formMaxBytes  = 8 << 10
)

// accountData is what the sign-in and account templates need.
type accountData struct {
	Email, Name, Next, Error, Notice, Token, Method, Secret, TwoFA, Confirm string
	QR                                                                      template.URL
	Recovery                                                                []string
	RecoveryLeft                                                            int
	Admin, Remember                                                         bool
	WebDAVSet                                                               bool
	WebDAVCreated, WebDAVShown                                              string
}

// accountRoutes registers the sign-in, account and admin routes; accounts must be on.
func (p *pages) accountRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /login", p.loginForm)
	mux.HandleFunc("POST /login", p.login)
	mux.HandleFunc("GET /login/2fa", p.twofaPage)
	mux.HandleFunc("POST /login/2fa", p.twofaVerify)
	mux.HandleFunc("POST /login/2fa/resend", p.twofaResend)
	mux.HandleFunc("GET /register", p.registerForm)
	mux.HandleFunc("POST /register", p.register)
	mux.HandleFunc("GET /verify", p.verifyForm)
	mux.HandleFunc("POST /verify", p.verify)
	mux.HandleFunc("GET /forgot", p.forgotForm)
	mux.HandleFunc("POST /forgot", p.forgot)
	mux.HandleFunc("GET /reset", p.resetForm)
	mux.HandleFunc("POST /reset", p.reset)
	mux.HandleFunc("GET /account", p.account)
	mux.HandleFunc("POST /logout", p.logout)
	mux.HandleFunc("POST /account/name", p.accountName)
	mux.HandleFunc("POST /account/password", p.accountPassword)
	mux.HandleFunc("POST /account/logout-all", p.accountLogoutAll)
	mux.HandleFunc("POST /account/delete", p.accountDelete)
	mux.HandleFunc("GET /account/2fa/totp", p.accountTOTP)
	mux.HandleFunc("POST /account/2fa/totp", p.accountTOTPStart)
	mux.HandleFunc("POST /account/2fa/totp/activate", p.accountTOTPActivate)
	mux.HandleFunc("GET /account/2fa/email", p.accountEmail2FA)
	mux.HandleFunc("POST /account/2fa/email", p.accountEmail2FAStart)
	mux.HandleFunc("POST /account/2fa/email/activate", p.accountEmail2FAActivate)
	mux.HandleFunc("POST /account/2fa/disable", p.accountDisable2FA)
	mux.HandleFunc("POST /account/webdav/new", p.accountWebDAVNew)
	mux.HandleFunc("POST /account/webdav/clear", p.accountWebDAVClear)
	p.editorRoutes(mux)
}

// authKey carries the signed-in state through the request context.
type authKey struct{}

// authOf returns the signed-in user of this request, if any.
func (p *pages) authOf(r *http.Request) (auth.Auth, bool) {
	a, ok := r.Context().Value(authKey{}).(auth.Auth)
	if !ok || a.User.ID == "" {
		return auth.Auth{}, false
	}
	return a, true
}

// authMiddleware reads the session cookie once per request, extends a sliding
// session and puts the user into the request context.
func (p *pages) authMiddleware(next http.Handler) http.Handler {
	if p.auth == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(cookieSession); err == nil && c.Value != "" {
			if a, ok := p.auth.Authenticate(r.Context(), c.Value); ok {
				if a.Renewed && a.Remember {
					p.setCookie(w, cookieSession, c.Value, int(p.cfg.SessionTTL.Seconds()))
				}
				r = r.WithContext(context.WithValue(r.Context(), authKey{}, a))
			}
		}
		next.ServeHTTP(w, r)
	})
}

// setCookie writes a site cookie. HttpOnly and Secure (unless the dev site is plain http).
func (p *pages) setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: p.cfg.SiteURL.Scheme == "https", SameSite: http.SameSiteLaxMode,
	})
}

func (p *pages) clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: p.cfg.SiteURL.Scheme == "https", SameSite: http.SameSiteLaxMode,
	})
}

// formStart is the common guard of the auth forms: same-origin check, small body, parsed form.
func (p *pages) formStart(w http.ResponseWriter, r *http.Request) bool {
	return p.formStartLimit(w, r, formMaxBytes)
}

// formStartLimit is formStart with a body cap of maxBytes (the editor sends whole posts).
func (p *pages) formStartLimit(w http.ResponseWriter, r *http.Request, maxBytes int64) bool {
	if !p.sameOrigin(r) {
		p.log.Warn("origin check failed", "endpoint", r.URL.Path)
		p.errorPage(w, r, http.StatusForbidden)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := r.ParseForm(); err != nil {
		p.errorPage(w, r, http.StatusBadRequest)
		return false
	}
	return true
}

// csrfOK checks the hidden token of a signed-in form against the session's token.
func csrfOK(r *http.Request, a auth.Auth) bool {
	return subtle.ConstantTimeCompare([]byte(r.PostFormValue("csrf")), []byte(a.CSRF)) == 1
}

// formAltcha verifies the hidden ALTCHA payload of a form.
func (p *pages) formAltcha(w http.ResponseWriter, r *http.Request) bool {
	var payload altcha.Payload
	if err := json.Unmarshal([]byte(r.PostFormValue("altcha")), &payload); err != nil {
		return false
	}
	if err := p.altcha.verify(payload); err != nil {
		p.log.Warn("altcha failed", "reason", err)
		return false
	}
	return true
}

// accountPage renders a sign-in or account page: never indexed, never cached.
func (p *pages) accountPage(w http.ResponseWriter, status int, name string, d pageData) {
	d.NoIndex = true
	w.Header().Set("Cache-Control", "no-store")
	p.render(w, status, name, d)
}

// authJS adds the ALTCHA solver to a sign-in form page. auth.js itself is on every
// page when accounts are on (pages.data), because the login window needs it too.
func (p *pages) authJS(d pageData) pageData {
	d.JS = append(d.JS, p.scripts["altcha.js"].url)
	return d
}

// --- sign-in ---

func (p *pages) loginForm(w http.ResponseWriter, r *http.Request) {
	next := auth.LocalNext(r.URL.Query().Get("next"))
	if _, ok := p.authOf(r); ok {
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	d := p.authJS(p.data(r))
	d.Acc.Next = next
	d.Acc.Notice = mapLookup(loginNotices, r.URL.Query().Get("ok"))
	p.accountPage(w, http.StatusOK, "login", d)
}

var loginNotices = map[string]string{
	"verified":     "login_ok_verified",
	"reset":        "login_ok_reset",
	"logout_all":   "login_ok_logout_all",
	"webdav_clear": "acc_ok_webdav_clear",
}

func (p *pages) login(w http.ResponseWriter, r *http.Request) {
	if p.limit(p.lim.auth, "login")(w, r) {
		return
	}
	if !p.formStart(w, r) {
		return
	}
	next := auth.LocalNext(r.PostFormValue("next"))
	email := strings.TrimSpace(r.PostFormValue("email"))
	remember := r.PostFormValue("remember") != ""
	renderErr := func(status int, key string) {
		d := p.authJS(p.data(r))
		d.Acc.Email, d.Acc.Next, d.Acc.Error, d.Acc.Remember = email, next, key, remember
		p.accountPage(w, status, "login", d)
	}
	if !p.formAltcha(w, r) {
		renderErr(http.StatusBadRequest, "err_altcha")
		return
	}
	res, err := p.auth.Login(r.Context(), email, r.PostFormValue("password"), remember, next)
	switch {
	case errors.Is(err, auth.ErrThrottled):
		renderErr(http.StatusTooManyRequests, "err_throttled")
		return
	case errors.Is(err, auth.ErrInvalidCredentials):
		renderErr(http.StatusUnauthorized, "err_login")
		return
	case errors.Is(err, auth.ErrUnverified):
		renderErr(http.StatusForbidden, "err_unverified")
		return
	case err != nil:
		p.log.Error("login", "err", err)
		renderErr(http.StatusServiceUnavailable, "err_unavailable")
		return
	}
	if res.MFA != nil {
		p.setCookie(w, cookieMFA, res.MFA.Token, 0)
		http.Redirect(w, r, "/login/2fa", http.StatusSeeOther)
		return
	}
	p.setCookie(w, cookieSession, res.In.Token, res.In.MaxAge)
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (p *pages) twofaForm(w http.ResponseWriter, r *http.Request, status int, notice, errKey string) {
	method := ""
	if c, err := r.Cookie(cookieMFA); err == nil {
		method, _ = p.auth.MFAInfo(r.Context(), c.Value)
	}
	if method == "" {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	d := p.authJS(p.data(r))
	d.Acc.Method, d.Acc.Error, d.Acc.Notice = method, errKey, notice
	p.accountPage(w, status, "twofa", d)
}

func (p *pages) twofaPage(w http.ResponseWriter, r *http.Request) {
	p.twofaForm(w, r, http.StatusOK, "", "")
}

func (p *pages) twofaVerify(w http.ResponseWriter, r *http.Request) {
	if p.limit(p.lim.auth, "2fa")(w, r) {
		return
	}
	if !p.formStart(w, r) {
		return
	}
	token := ""
	if c, err := r.Cookie(cookieMFA); err == nil {
		token = c.Value
	}
	in, next, err := p.auth.VerifyMFA(r.Context(), token, r.PostFormValue("code"))
	switch {
	case errors.Is(err, auth.ErrThrottled):
		p.twofaForm(w, r, http.StatusTooManyRequests, "", "err_throttled")
		return
	case errors.Is(err, auth.ErrMFA):
		p.twofaForm(w, r, http.StatusUnauthorized, "", "err_code")
		return
	case err != nil:
		p.log.Error("2fa", "err", err)
		p.twofaForm(w, r, http.StatusServiceUnavailable, "", "err_unavailable")
		return
	}
	p.setCookie(w, cookieSession, in.Token, in.MaxAge)
	p.clearCookie(w, cookieMFA)
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (p *pages) twofaResend(w http.ResponseWriter, r *http.Request) {
	if p.limit(p.lim.auth, "2fa-resend")(w, r) {
		return
	}
	if !p.formStart(w, r) {
		return
	}
	token := ""
	if c, err := r.Cookie(cookieMFA); err == nil {
		token = c.Value
	}
	_, err := p.auth.ResendMFA(r.Context(), token)
	switch {
	case errors.Is(err, auth.ErrThrottled):
		p.twofaForm(w, r, http.StatusTooManyRequests, "", "err_code_sent")
		return
	case errors.Is(err, auth.ErrMFA):
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	case err != nil:
		p.log.Error("2fa resend", "err", err)
		p.twofaForm(w, r, http.StatusServiceUnavailable, "", "err_unavailable")
		return
	}
	p.twofaForm(w, r, http.StatusOK, "notice_code_sent", "")
}

// --- registration and email links ---

func (p *pages) registerForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.authOf(r); ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	d := p.authJS(p.data(r))
	p.accountPage(w, http.StatusOK, "register", d)
}

func (p *pages) register(w http.ResponseWriter, r *http.Request) {
	if p.limit(p.lim.auth, "register")(w, r) {
		return
	}
	if !p.formStart(w, r) {
		return
	}
	name, email := strings.TrimSpace(r.PostFormValue("name")), strings.TrimSpace(r.PostFormValue("email"))
	password, confirm := r.PostFormValue("password"), r.PostFormValue("password2")
	renderErr := func(status int, key string) {
		d := p.authJS(p.data(r))
		d.Acc.Name, d.Acc.Email, d.Acc.Error = name, email, key
		p.accountPage(w, status, "register", d)
	}
	if !p.formAltcha(w, r) {
		renderErr(http.StatusBadRequest, "err_altcha")
		return
	}
	if !auth.ValidName(name) || !auth.ValidEmail(email) || !auth.ValidPassword(password) {
		renderErr(http.StatusBadRequest, "err_invalid_fields")
		return
	}
	if password != confirm {
		renderErr(http.StatusBadRequest, "err_password_mismatch")
		return
	}
	err := p.auth.Register(r.Context(), name, email, password)
	switch {
	case errors.Is(err, auth.ErrEmailExists):
		renderErr(http.StatusConflict, "err_email_taken")
		return
	case errors.Is(err, auth.ErrInvalidInput):
		renderErr(http.StatusBadRequest, "err_invalid_fields")
		return
	case errors.Is(err, auth.ErrMailDelivery):
		p.log.Warn("register: mail not delivered", "err", err)
		renderErr(http.StatusServiceUnavailable, "err_mail_send")
		return
	case err != nil:
		p.log.Error("register", "err", err)
		renderErr(http.StatusServiceUnavailable, "err_unavailable")
		return
	}
	d := p.data(r)
	d.Title, d.Text, d.Acc.Email = "verify_sent_title", "verify_sent_text", email
	p.accountPage(w, http.StatusOK, "message", d)
}

// verifyFailed shows the shared "link did not work" page.
func (p *pages) verifyFailed(w http.ResponseWriter, r *http.Request, status int) {
	d := p.data(r)
	d.Title, d.Text = "verify_failed_title", "verify_failed_text"
	p.accountPage(w, status, "message", d)
}

// verifyForm shows the confirm form for a verification link; it never consumes
// the token, so a mail scanner prefetching the link changes nothing.
func (p *pages) verifyForm(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if !p.auth.CheckVerifyToken(r.Context(), token) {
		p.verifyFailed(w, r, http.StatusBadRequest)
		return
	}
	d := p.data(r)
	d.Acc.Token = token
	p.accountPage(w, http.StatusOK, "verifyform", d)
}

func (p *pages) verify(w http.ResponseWriter, r *http.Request) {
	if p.limit(p.lim.auth, "verify")(w, r) {
		return
	}
	if !p.formStart(w, r) {
		return
	}
	token, password := r.PostFormValue("token"), r.PostFormValue("password")
	_, err := p.auth.Verify(r.Context(), token, password)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		d := p.data(r)
		d.Acc.Token, d.Acc.Error = token, "acc_err_password"
		p.accountPage(w, http.StatusUnauthorized, "verifyform", d)
		return
	case errors.Is(err, auth.ErrToken):
		p.verifyFailed(w, r, http.StatusBadRequest)
		return
	case err != nil:
		p.log.Error("verify", "err", err)
		p.errorPage(w, r, http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, "/login?ok=verified", http.StatusSeeOther)
}

func (p *pages) forgotForm(w http.ResponseWriter, r *http.Request) {
	d := p.authJS(p.data(r))
	p.accountPage(w, http.StatusOK, "forgot", d)
}

func (p *pages) forgot(w http.ResponseWriter, r *http.Request) {
	if p.limit(p.lim.auth, "forgot")(w, r) {
		return
	}
	if !p.formStart(w, r) {
		return
	}
	email := strings.TrimSpace(r.PostFormValue("email"))
	renderErr := func(status int, key string) {
		d := p.authJS(p.data(r))
		d.Acc.Email, d.Acc.Error = email, key
		p.accountPage(w, status, "forgot", d)
	}
	if !p.formAltcha(w, r) {
		renderErr(http.StatusBadRequest, "err_altcha")
		return
	}
	if err := p.auth.RequestReset(r.Context(), email); err != nil {
		p.log.Error("forgot", "err", err)
		renderErr(http.StatusServiceUnavailable, "err_unavailable")
		return
	}
	d := p.data(r)
	d.Acc.Email, d.Acc.Notice = email, "notice_reset_sent"
	p.accountPage(w, http.StatusOK, "forgot", d)
}

func (p *pages) resetForm(w http.ResponseWriter, r *http.Request) {
	d := p.data(r)
	d.Acc.Token = r.URL.Query().Get("token")
	if d.Acc.Token == "" {
		p.errorPage(w, r, http.StatusNotFound)
		return
	}
	p.accountPage(w, http.StatusOK, "reset", d)
}

func (p *pages) reset(w http.ResponseWriter, r *http.Request) {
	if p.limit(p.lim.auth, "reset")(w, r) {
		return
	}
	if !p.formStart(w, r) {
		return
	}
	token := r.PostFormValue("token")
	password, confirm := r.PostFormValue("password"), r.PostFormValue("password2")
	renderErr := func(status int, key string) {
		d := p.data(r)
		d.Acc.Token, d.Acc.Error = token, key
		p.accountPage(w, status, "reset", d)
	}
	if token == "" {
		renderErr(http.StatusBadRequest, "err_link")
		return
	}
	if !auth.ValidPassword(password) {
		renderErr(http.StatusBadRequest, "err_invalid_password")
		return
	}
	if password != confirm {
		renderErr(http.StatusBadRequest, "err_password_mismatch")
		return
	}
	err := p.auth.ResetPassword(r.Context(), token, password)
	switch {
	case errors.Is(err, auth.ErrToken):
		renderErr(http.StatusBadRequest, "err_link")
		return
	case errors.Is(err, auth.ErrInvalidInput):
		renderErr(http.StatusBadRequest, "err_invalid_password")
		return
	case err != nil:
		p.log.Error("reset", "err", err)
		renderErr(http.StatusServiceUnavailable, "err_unavailable")
		return
	}
	http.Redirect(w, r, "/login?ok=reset", http.StatusSeeOther)
}

// --- account pages ---

var accountNotices = map[string]string{
	"verified":     "acc_ok_verified",
	"name":         "acc_ok_name",
	"password":     "acc_ok_password",
	"2fa":          "acc_ok_2fa",
	"2fa_off":      "acc_ok_2fa_off",
	"logout_all":   "login_ok_logout_all",
	"webdav_clear": "acc_ok_webdav_clear",
}

var accountErrors = map[string]string{
	"name":              "acc_err_name",
	"password":          "acc_err_password",
	"password2":         "acc_err_password_rules",
	"password_mismatch": "err_password_mismatch",
	"2fa_expired":       "err_link",
	"2fa":               "err_2fa",
	"throttled":         "err_throttled",
	"webdav":            "acc_err_webdav",
}

func mapLookup(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return ""
}

// accountData fills the common fields of the /account page.
func (p *pages) accountData(r *http.Request, a auth.Auth) pageData {
	d := p.data(r)
	d.Acc.Notice = mapLookup(accountNotices, r.URL.Query().Get("ok"))
	d.Acc.Error = mapLookup(accountErrors, r.URL.Query().Get("err"))
	d.Acc.Admin = a.User.Role == store.RoleAdmin
	d.Acc.TwoFA = ""
	if tf, ok, err := p.store.TwoFA(r.Context(), a.User.ID); err == nil && ok {
		d.Acc.TwoFA = tf.Method
		d.Acc.RecoveryLeft = len(tf.Recovery)
	}
	if d.Acc.Admin && p.auth != nil {
		if created, ok, err := p.auth.WebDAVPasswordSet(r.Context(), a.User.ID); err == nil && ok {
			d.Acc.WebDAVSet = true
			d.Acc.WebDAVCreated = created.Format("2006-01-02 15:04")
		}
	}
	return d
}

// accountWebDAVNew makes a fresh WebDAV password for the admin and shows it once.
func (p *pages) accountWebDAVNew(w http.ResponseWriter, r *http.Request) {
	a, ok := p.accountAction(w, r)
	if !ok {
		return
	}
	if a.User.Role != store.RoleAdmin {
		p.adminDenied(w, r)
		return
	}
	if !p.confirmSensitive(w, r, a) {
		return
	}
	pass, err := p.auth.NewWebDAVPassword(r.Context(), a.User.ID)
	if err != nil {
		p.log.Error("new webdav password", "err", err)
		http.Redirect(w, r, "/account?err=webdav", http.StatusSeeOther)
		return
	}
	d := p.accountData(r, a)
	d.Acc.WebDAVShown = pass
	d.Acc.WebDAVSet = true
	d.Acc.WebDAVCreated = time.Now().Format("2006-01-02 15:04")
	p.accountPage(w, http.StatusOK, "account", d)
}

// accountWebDAVClear removes the admin's WebDAV password.
func (p *pages) accountWebDAVClear(w http.ResponseWriter, r *http.Request) {
	a, ok := p.accountAction(w, r)
	if !ok {
		return
	}
	if a.User.Role != store.RoleAdmin {
		p.adminDenied(w, r)
		return
	}
	if !p.confirmSensitive(w, r, a) {
		return
	}
	if err := p.auth.ClearWebDAVPassword(r.Context(), a.User.ID); err != nil {
		p.log.Error("clear webdav password", "err", err)
		http.Redirect(w, r, "/account?err=webdav", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/account?ok=webdav_clear", http.StatusSeeOther)
}

func (p *pages) account(w http.ResponseWriter, r *http.Request) {
	a, ok := p.authOf(r)
	if !ok {
		http.Redirect(w, r, "/login?next=/account", http.StatusSeeOther)
		return
	}
	d := p.accountData(r, a)
	p.accountPage(w, http.StatusOK, "account", d)
}

// accountAction guards a signed-in form: rate limit, session, origin, body, CSRF.
func (p *pages) accountAction(w http.ResponseWriter, r *http.Request) (auth.Auth, bool) {
	if p.limit(p.lim.auth, "account")(w, r) {
		return auth.Auth{}, false
	}
	a, ok := p.authOf(r)
	if !ok {
		http.Redirect(w, r, "/login?next=/account", http.StatusSeeOther)
		return auth.Auth{}, false
	}
	if !p.formStart(w, r) {
		return auth.Auth{}, false
	}
	if !csrfOK(r, a) {
		p.log.Warn("csrf check failed", "endpoint", r.URL.Path)
		p.errorPage(w, r, http.StatusForbidden)
		return auth.Auth{}, false
	}
	return a, true
}

// confirmSensitive checks password + 2FA code for WebDAV, logout-all and delete.
func (p *pages) confirmSensitive(w http.ResponseWriter, r *http.Request, a auth.Auth) bool {
	err := p.auth.CheckAccountAction(r.Context(), a.User.ID, r.PostFormValue("password"), r.PostFormValue("code"))
	switch {
	case err == nil:
		return true
	case errors.Is(err, auth.ErrInvalidCredentials):
		http.Redirect(w, r, "/account?err=password", http.StatusSeeOther)
	case errors.Is(err, auth.ErrMFA):
		http.Redirect(w, r, "/account?err=2fa", http.StatusSeeOther)
	case errors.Is(err, auth.ErrThrottled):
		http.Redirect(w, r, "/account?err=throttled", http.StatusSeeOther)
	default:
		p.log.Error("confirm account action", "err", err)
		http.Redirect(w, r, "/account?err=password", http.StatusSeeOther)
	}
	return false
}

func (p *pages) accountName(w http.ResponseWriter, r *http.Request) {
	a, ok := p.accountAction(w, r)
	if !ok {
		return
	}
	_, err := p.auth.ChangeName(r.Context(), a.User.ID, r.PostFormValue("name"))
	if errors.Is(err, auth.ErrInvalidInput) {
		http.Redirect(w, r, "/account?err=name", http.StatusSeeOther)
		return
	}
	if err != nil {
		p.log.Error("change name", "err", err)
		http.Redirect(w, r, "/account?err=name", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/account?ok=name", http.StatusSeeOther)
}

func (p *pages) accountPassword(w http.ResponseWriter, r *http.Request) {
	a, ok := p.accountAction(w, r)
	if !ok {
		return
	}
	newPassword, confirm := r.PostFormValue("password"), r.PostFormValue("password2")
	if !auth.ValidPassword(newPassword) {
		http.Redirect(w, r, "/account?err=password2", http.StatusSeeOther)
		return
	}
	if newPassword != confirm {
		http.Redirect(w, r, "/account?err=password_mismatch", http.StatusSeeOther)
		return
	}
	err := p.auth.ChangePassword(r.Context(), a.User.ID, r.PostFormValue("current"), newPassword, a.TokenHash)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		http.Redirect(w, r, "/account?err=password", http.StatusSeeOther)
		return
	case errors.Is(err, auth.ErrInvalidInput):
		http.Redirect(w, r, "/account?err=password2", http.StatusSeeOther)
		return
	case err != nil:
		p.log.Error("change password", "err", err)
		http.Redirect(w, r, "/account?err=password", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/account?ok=password", http.StatusSeeOther)
}

func (p *pages) accountLogoutAll(w http.ResponseWriter, r *http.Request) {
	a, ok := p.accountAction(w, r)
	if !ok {
		return
	}
	if !p.confirmSensitive(w, r, a) {
		return
	}
	if err := p.auth.LogoutAll(r.Context(), a.User.ID); err != nil {
		p.log.Error("logout all", "err", err)
	}
	p.clearCookie(w, cookieSession)
	http.Redirect(w, r, "/login?ok=logout_all", http.StatusSeeOther)
}

func (p *pages) accountDelete(w http.ResponseWriter, r *http.Request) {
	a, ok := p.accountAction(w, r)
	if !ok {
		return
	}
	if !p.confirmSensitive(w, r, a) {
		return
	}
	err := p.auth.DeleteAccount(r.Context(), a.User.ID, r.PostFormValue("password"))
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		http.Redirect(w, r, "/account?err=password", http.StatusSeeOther)
		return
	case err != nil:
		p.log.Error("delete account", "err", err)
		http.Redirect(w, r, "/account?err=password", http.StatusSeeOther)
		return
	}
	p.clearCookie(w, cookieSession)
	// The confirmation page is the first page without the account: drop the request user.
	r = r.WithContext(context.WithValue(r.Context(), authKey{}, auth.Auth{}))
	d := p.data(r)
	d.Title, d.Text = "account_deleted_title", "account_deleted_text"
	p.accountPage(w, http.StatusOK, "message", d)
}

// --- second factor ---

// totpPage renders the pending TOTP secret with its QR code.
func (p *pages) totpPage(w http.ResponseWriter, r *http.Request, status int, secret, errKey, email string) {
	qr, err := auth.QRPng(secret, email, p.cfg.SiteName)
	if err != nil {
		p.log.Error("totp qr", "err", err)
		p.errorPage(w, r, http.StatusInternalServerError)
		return
	}
	d := p.data(r)
	d.Acc.Secret, d.Acc.Error = secret, errKey
	d.Acc.QR = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(qr))
	d.JS = append(d.JS, p.scripts["auth.js"].url)
	p.accountPage(w, status, "totp", d)
}

// confirm2FA asks for the account password before a second factor can be set up:
// a stolen session cookie alone must not attach a new authenticator.
func (p *pages) confirm2FA(w http.ResponseWriter, r *http.Request, method, errKey string, status int) {
	if _, ok := p.authOf(r); !ok {
		http.Redirect(w, r, "/login?next=/account", http.StatusSeeOther)
		return
	}
	d := p.data(r)
	d.Acc.Confirm, d.Acc.Error = method, errKey
	p.accountPage(w, status, "twofaconfirm", d)
}

func (p *pages) accountTOTP(w http.ResponseWriter, r *http.Request) {
	p.confirm2FA(w, r, "totp", "", http.StatusOK)
}

func (p *pages) accountTOTPStart(w http.ResponseWriter, r *http.Request) {
	a, ok := p.accountAction(w, r)
	if !ok {
		return
	}
	if err := p.auth.CheckPassword(r.Context(), a.User.ID, r.PostFormValue("password")); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			p.confirm2FA(w, r, "totp", "acc_err_password", http.StatusUnauthorized)
			return
		}
		p.log.Error("confirm password", "err", err)
		p.errorPage(w, r, http.StatusServiceUnavailable)
		return
	}
	secret, _, err := p.auth.StartTOTP(r.Context(), a.User.ID, a.User.Email)
	switch {
	case errors.Is(err, auth.ErrTwoFAOn):
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	case err != nil:
		p.log.Error("start totp", "err", err)
		p.errorPage(w, r, http.StatusServiceUnavailable)
		return
	}
	p.totpPage(w, r, http.StatusOK, secret, "", a.User.Email)
}

func (p *pages) accountTOTPActivate(w http.ResponseWriter, r *http.Request) {
	a, ok := p.accountAction(w, r)
	if !ok {
		return
	}
	codes, err := p.auth.ActivateTOTP(r.Context(), a.User.ID, r.PostFormValue("code"))
	switch {
	case errors.Is(err, auth.ErrMFA):
		if tf, exists, _ := p.store.TwoFA(r.Context(), a.User.ID); exists && tf.PendingSecret != "" {
			p.totpPage(w, r, http.StatusUnauthorized, tf.PendingSecret, "err_code", a.User.Email)
			return
		}
		http.Redirect(w, r, "/account?err=2fa_expired", http.StatusSeeOther)
		return
	case errors.Is(err, auth.ErrToken):
		http.Redirect(w, r, "/account?err=2fa_expired", http.StatusSeeOther)
		return
	case err != nil:
		p.log.Error("activate totp", "err", err)
		http.Redirect(w, r, "/account?err=2fa_expired", http.StatusSeeOther)
		return
	}
	d := p.data(r)
	d.Acc.Recovery = codes
	d.JS = append(d.JS, p.scripts["auth.js"].url)
	p.accountPage(w, http.StatusOK, "recovery", d)
}

func (p *pages) email2faPage(w http.ResponseWriter, r *http.Request, status int, notice, errKey string) {
	d := p.data(r)
	d.Acc.Error, d.Acc.Notice = errKey, notice
	p.accountPage(w, status, "email2fa", d)
}

func (p *pages) accountEmail2FA(w http.ResponseWriter, r *http.Request) {
	p.confirm2FA(w, r, "email", "", http.StatusOK)
}

func (p *pages) accountEmail2FAStart(w http.ResponseWriter, r *http.Request) {
	a, ok := p.accountAction(w, r)
	if !ok {
		return
	}
	if err := p.auth.CheckPassword(r.Context(), a.User.ID, r.PostFormValue("password")); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			p.confirm2FA(w, r, "email", "acc_err_password", http.StatusUnauthorized)
			return
		}
		p.log.Error("confirm password", "err", err)
		p.errorPage(w, r, http.StatusServiceUnavailable)
		return
	}
	err := p.auth.StartEmail2FA(r.Context(), a.User.ID)
	switch {
	case errors.Is(err, auth.ErrTwoFAOn):
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	case errors.Is(err, auth.ErrThrottled):
		// A code was sent a moment ago; the form is still on its way.
	case err != nil:
		p.log.Error("start email 2fa", "err", err)
		p.errorPage(w, r, http.StatusServiceUnavailable)
		return
	}
	p.email2faPage(w, r, http.StatusOK, "notice_code_sent", "")
}

func (p *pages) accountEmail2FAActivate(w http.ResponseWriter, r *http.Request) {
	a, ok := p.accountAction(w, r)
	if !ok {
		return
	}
	codes, err := p.auth.ActivateEmail2FA(r.Context(), a.User.ID, r.PostFormValue("code"))
	switch {
	case errors.Is(err, auth.ErrMFA):
		p.email2faPage(w, r, http.StatusUnauthorized, "", "err_code")
		return
	case errors.Is(err, auth.ErrToken):
		http.Redirect(w, r, "/account?err=2fa_expired", http.StatusSeeOther)
		return
	case err != nil:
		p.log.Error("activate email 2fa", "err", err)
		http.Redirect(w, r, "/account?err=2fa_expired", http.StatusSeeOther)
		return
	}
	d := p.data(r)
	d.Acc.Recovery = codes
	d.JS = append(d.JS, p.scripts["auth.js"].url)
	p.accountPage(w, http.StatusOK, "recovery", d)
}

func (p *pages) accountDisable2FA(w http.ResponseWriter, r *http.Request) {
	a, ok := p.accountAction(w, r)
	if !ok {
		return
	}
	err := p.auth.CheckPassword(r.Context(), a.User.ID, r.PostFormValue("password"))
	if errors.Is(err, auth.ErrInvalidCredentials) {
		http.Redirect(w, r, "/account?err=password", http.StatusSeeOther)
		return
	}
	if err != nil {
		p.log.Error("disable 2fa", "err", err)
		http.Redirect(w, r, "/account?err=password", http.StatusSeeOther)
		return
	}
	if err := p.auth.Disable2FA(r.Context(), a.User.ID); err != nil {
		p.log.Error("disable 2fa", "err", err)
		http.Redirect(w, r, "/account?err=password", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/account?ok=2fa_off", http.StatusSeeOther)
}

// --- session end and the admin stub ---

func (p *pages) logout(w http.ResponseWriter, r *http.Request) {
	a, ok := p.accountAction(w, r)
	if !ok {
		return
	}
	if c, err := r.Cookie(cookieSession); err == nil {
		_ = p.auth.Logout(r.Context(), c.Value)
	}
	p.clearCookie(w, cookieSession)
	_ = a
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
