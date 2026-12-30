package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/altcha-org/altcha-lib-go/v2"

	"github.com/Mimic890/hyperhack/internal/store"
)

var vidRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

var voteValues = map[string]int{"like": store.Like, "none": store.None}

func voteName(v int) string {
	for name, n := range voteValues {
		if n == v {
			return name
		}
	}
	return "none"
}

// sameOrigin is the CSRF check for /api/* and /prefs: an explicit cross-site
// Sec-Fetch-Site is refused, a present Origin must match the host the request
// actually reached, and a missing Origin with no Sec-Fetch-Site needs a matching
// Referer. The site's configured SITE_URL is not the request's origin: the reader
// may be on another domain, a LAN address or localhost in development.
func (p *pages) sameOrigin(r *http.Request) bool {
	sfs := r.Header.Get("Sec-Fetch-Site")
	if sfs != "" && sfs != "same-origin" {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		if sfs == "same-origin" {
			// Some mobile in-app browsers omit Origin or send null on same-origin posts.
			return true
		}
		return p.refererMatches(r)
	}
	if strings.EqualFold(origin, "null") {
		return sfs == "same-origin"
	}
	want, ok := p.requestOrigin(r)
	if !ok {
		return false
	}
	got, ok := parseOrigin(origin)
	return ok && got == want
}

// requestOrigin is the public scheme and host the request reached. Behind a configured
// trusted proxy the forwarded values are used; otherwise they are ignored. Without
// TLS or forwarded headers the configured site scheme is the only known public one.
func (p *pages) requestOrigin(r *http.Request) (string, bool) {
	scheme := ""
	if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil && contains(p.cfg.TrustedProxies, ap.Addr().Unmap()) {
		if v := firstForwarded(r, "X-Forwarded-Proto"); v != "" {
			scheme = v
		}
		if v := firstForwarded(r, "X-Forwarded-Host"); v != "" {
			host = v
		}
	}
	if scheme == "" && r.URL != nil {
		scheme = r.URL.Scheme
	}
	if scheme == "" && p.cfg.SiteURL != nil {
		scheme = p.cfg.SiteURL.Scheme
	}
	return normalizeHostPort(scheme, host)
}

func firstForwarded(r *http.Request, name string) string {
	v := r.Header.Get(name)
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

func (p *pages) refererMatches(r *http.Request) bool {
	ref := r.Header.Get("Referer")
	if ref == "" {
		return false
	}
	u, err := url.Parse(ref)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil {
		return false
	}
	got, ok := normalizeHostPort(u.Scheme, u.Host)
	if !ok {
		return false
	}
	want, ok := p.requestOrigin(r)
	return ok && got == want
}

func parseOrigin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.Opaque != "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	return normalizeHostPort(u.Scheme, u.Host)
}

func normalizeHostPort(scheme, host string) (string, bool) {
	scheme = strings.ToLower(strings.TrimSpace(scheme))
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || strings.ContainsAny(host, "/\\?#@ 	\r\n") {
		return "", false
	}
	host = strings.TrimSuffix(host, ".")
	var h, port string
	if strings.HasPrefix(host, "[") {
		i := strings.IndexByte(host, ']')
		if i < 0 {
			return "", false
		}
		h, host = host[1:i], host[i+1:]
		switch {
		case host == "":
		case strings.HasPrefix(host, ":"):
			port = host[1:]
		default:
			return "", false
		}
	} else {
		var err error
		if h, port, err = net.SplitHostPort(host); err != nil {
			if strings.Contains(host, ":") {
				return "", false
			}
			h, port = host, ""
		}
	}
	h = strings.TrimSuffix(h, ".")
	if h == "" {
		return "", false
	}
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	} else {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", false
		}
		port = strconv.Itoa(n)
	}
	return scheme + "://" + net.JoinHostPort(h, port), true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, status int) {
	http.Error(w, http.StatusText(status), status)
}

// readVID returns the vote cookie if it is well formed.
func readVID(r *http.Request) string {
	if c, err := r.Cookie("vid"); err == nil && vidRe.MatchString(c.Value) {
		return c.Value
	}
	return ""
}

// vidHash is what the store keeps, so a database copy does not hold usable cookies.
func vidHash(vid string) []byte {
	h := sha256.Sum256([]byte(vid))
	return h[:]
}

// ensureVID returns the vote cookie, setting a new random one if missing.
func (p *pages) ensureVID(w http.ResponseWriter, r *http.Request) string {
	if vid := readVID(r); vid != "" {
		return vid
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	vid := hex.EncodeToString(b)
	http.SetCookie(w, &http.Cookie{
		Name: "vid", Value: vid, Path: "/", MaxAge: cookieMaxAge,
		HttpOnly: true, Secure: p.cfg.SiteURL.Scheme == "https", SameSite: http.SameSiteLaxMode,
	})
	return vid
}

// apiAltcha handles GET /api/altcha: a fresh signed challenge.
func (p *pages) apiAltcha(w http.ResponseWriter, r *http.Request) {
	if p.limit(p.lim.vote, "altcha")(w, r) {
		return
	}
	if !p.sameOrigin(r) {
		p.vlog.Warn("origin check failed", "endpoint", "altcha")
		apiError(w, http.StatusForbidden)
		return
	}
	ch, err := p.altcha.challenge()
	if err != nil {
		p.vlog.Error("altcha challenge", "err", err)
		apiError(w, http.StatusInternalServerError)
		return
	}
	writeJSON(w, ch)
}

type voteRequest struct {
	Slug   string         `json:"slug"`
	Vote   string         `json:"vote"`
	Altcha altcha.Payload `json:"altcha"`
}

type voteResponse struct {
	Likes int64  `json:"likes"`
	Vote  string `json:"vote"`
}

// apiVote handles POST /api/vote. With accounts on, only a signed-in user can like,
// one like per user per post, without ALTCHA. With accounts off (demo) it keeps the
// anonymous cookie + ALTCHA path.
func (p *pages) apiVote(w http.ResponseWriter, r *http.Request) {
	if p.limit(p.lim.vote, "vote")(w, r) {
		return
	}
	if !p.sameOrigin(r) {
		p.vlog.Warn("origin check failed", "endpoint", "vote")
		apiError(w, http.StatusForbidden)
		return
	}
	var req voteRequest
	if status, err := decodeJSON(w, r, &req); err != nil {
		apiError(w, status)
		return
	}
	vote, ok := voteValues[req.Vote]
	if !ok {
		apiError(w, http.StatusBadRequest)
		return
	}
	ix := p.index()
	if ix == nil {
		apiError(w, http.StatusServiceUnavailable)
		return
	}
	post := ix.Get(req.Slug)
	if post == nil {
		apiError(w, http.StatusNotFound)
		return
	}
	ctx := r.Context()
	if p.auth != nil {
		a, ok := p.authOf(r)
		if !ok {
			apiError(w, http.StatusUnauthorized)
			return
		}
		prev, likes, err := p.store.SetVote(ctx, a.User.ID, post.Slug, vote)
		if err != nil {
			apiError(w, http.StatusServiceUnavailable)
			return
		}
		p.vlog.Debug("vote", "slug", post.Slug, "vote", req.Vote, "was", voteName(prev))
		writeJSON(w, voteResponse{Likes: likes, Vote: req.Vote})
		return
	}
	if err := p.altcha.verify(req.Altcha); err != nil {
		p.vlog.Warn("altcha failed", "reason", err)
		apiError(w, http.StatusForbidden)
		return
	}
	prev, likes, err := p.store.SetVote(ctx, hex.EncodeToString(vidHash(p.ensureVID(w, r))), post.Slug, vote)
	if err != nil {
		apiError(w, http.StatusServiceUnavailable)
		return
	}
	p.vlog.Debug("vote", "slug", post.Slug, "vote", req.Vote, "was", voteName(prev))
	writeJSON(w, voteResponse{Likes: likes, Vote: req.Vote})
}

// rumBeacon is the browser timing report of one post page load, milliseconds.
type rumBeacon struct {
	Slug string `json:"slug"`
	TTFB int    `json:"ttfb"`
	LCP  int    `json:"lcp"`
	Load int    `json:"load"`
}

// apiRUM handles POST /api/rum: TTFB, LCP and full load time of a post page.
func (p *pages) apiRUM(w http.ResponseWriter, r *http.Request) {
	if p.limit(p.lim.beacon, "beacon")(w, r) {
		return
	}
	if !p.sameOrigin(r) {
		p.mlog.Warn("origin check failed", "endpoint", "rum")
		apiError(w, http.StatusForbidden)
		return
	}
	var b rumBeacon
	if status, err := decodeJSON(w, r, &b); err != nil {
		apiError(w, status)
		return
	}
	ok := b.Slug != "" && len(b.Slug) <= 200 &&
		b.TTFB >= 0 && b.TTFB <= 60000 && b.LCP >= 0 && b.LCP <= 60000 && b.Load > 0 && b.Load <= 60000
	if !ok {
		apiError(w, http.StatusBadRequest)
		return
	}
	ix := p.index()
	if ix == nil {
		apiError(w, http.StatusServiceUnavailable)
		return
	}
	if ix.Get(b.Slug) == nil {
		apiError(w, http.StatusNotFound)
		return
	}
	if err := p.store.AddRUM(r.Context(), store.Day(time.Now()), b.Slug, store.RUMValue{TTFB: b.TTFB, LCP: b.LCP, Load: b.Load}); err != nil {
		apiError(w, http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// apiBeacon handles POST /api/beacon: one delta of a page view's metrics.
func (p *pages) apiBeacon(w http.ResponseWriter, r *http.Request) {
	if p.limit(p.lim.beacon, "beacon")(w, r) {
		return
	}
	if !p.sameOrigin(r) {
		p.mlog.Warn("origin check failed", "endpoint", "beacon")
		apiError(w, http.StatusForbidden)
		return
	}
	var b beacon
	if status, err := decodeJSON(w, r, &b); err != nil {
		apiError(w, status)
		return
	}
	if b.validate() != nil {
		apiError(w, http.StatusBadRequest)
		return
	}
	ix := p.index()
	if ix == nil {
		apiError(w, http.StatusServiceUnavailable)
		return
	}
	post := ix.Get(b.Slug)
	if post == nil {
		apiError(w, http.StatusNotFound) // nothing stored for unknown slugs
		return
	}
	ip, ua := clientIP(r, p.cfg.TrustedProxies), r.UserAgent()
	var day string
	var incs []store.Inc
	if p.auth != nil {
		if a, ok := p.authOf(r); ok {
			// Signed-in views count once per post, ever: the mark lives in the database.
			// The visitor-based view step is skipped; the first view is counted right here.
			if b.First {
				first, err := p.store.RecordUserView(r.Context(), a.User.ID, post.Slug)
				if err != nil {
					apiError(w, http.StatusServiceUnavailable)
					return
				}
				if first {
					incs = append(incs,
						store.Inc{Slug: post.Slug, Metric: store.View, Label: "", N: 1},
						store.Inc{Slug: post.Slug, Metric: store.Source, Label: b.Source, N: 1},
						store.Inc{Slug: post.Slug, Metric: store.Device, Label: b.Device, N: 1},
						store.Inc{Slug: post.Slug, Metric: store.Lang, Label: b.Lang, N: 1},
						store.Inc{Slug: post.Slug, Metric: store.Theme, Label: b.Theme, N: 1})
				}
			}
			var more []store.Inc
			day, more = p.visitors.apply(&b, post, ip, ua, false)
			incs = append(incs, more...)
		} else {
			day, incs = p.visitors.apply(&b, post, ip, ua, true)
		}
	} else {
		day, incs = p.visitors.apply(&b, post, ip, ua, true)
	}
	if err := p.store.Add(r.Context(), day, incs...); err != nil {
		apiError(w, http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
