// Package config loads and validates settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Mimic890/hyperhack/internal/content"
)

// Rate is a request limit: N requests per Per.
type Rate struct {
	N   int
	Per time.Duration
}

// Config holds all settings. Secrets are never logged; use Summary for logs.
type Config struct {
	SiteName    string
	AuthorName  string
	SiteURL     *url.URL
	DefaultLang string
	GitHubURL   string

	// DevMode allows a plain http SITE_URL for a local or VPN dev site and drops the CSP
	// upgrade-insecure-requests directive there. Production is always https.
	DevMode bool

	ReindexToken  string
	AltchaHMACKey string
	VisitorSecret string

	// Accounts: PocketBase stores users; the service reaches its API server-side only.
	PocketBaseURL     string // empty turns accounts off
	PocketBaseSUEmail string
	PocketBaseSUPass  string
	AuthSecret        string // HMAC key for session tokens, codes and links
	SessionTTL        time.Duration
	SessionRenew      time.Duration
	RateAuth          Rate
	RateAdmin         Rate

	// Outgoing transactional mail.
	SMTPHost     string
	SMTPPort     int
	SMTPTLSName  string // certificate name; empty means SMTPHost
	SMTPUser     string
	SMTPPassword string
	SMTPFrom     string

	AltchaExpires   time.Duration
	AltchaMaxNumber int64

	ReadingWPM int

	LogLevel  slog.Level
	LogFormat string

	DataDir  string
	VaultDir string

	RateVote    Rate
	RateBeacon  Rate
	RateReindex Rate
	RateSearch  Rate
	RateDav     Rate

	PopularDays int
	PageSize    int
	// Retention in days: raw analytics rows (RUM, server latency) and search queries.
	AnalyticsRetentionDays int
	SearchRetentionDays    int
	RSSLimit               int

	// PrefetchAhead is how many articles below the screen a touch device warms up in advance.
	PrefetchAhead int

	DefaultOGImage string
	IndexNowKey    string

	MetricsAllow   []netip.Prefix
	ReindexAllow   []netip.Prefix
	TrustedProxies []netip.Prefix

	MaxPostBytes  int64
	MaxAssetBytes int64
	MaxObjects    int
}

const minSecretLen = 32

// placeholder marks the sample values in .env.example; they are public, so they must never run.
const placeholder = "change-me"

var indexNowKeyRe = regexp.MustCompile(`^[a-zA-Z0-9-]{8,128}$`)

// Load reads the config through getenv (os.Getenv in production).
// It returns every problem at once. Errors name variables, never their values.
func Load(getenv func(string) string) (*Config, error) {
	l := loader{getenv: getenv}
	c := &Config{
		SiteName:    l.required("SITE_NAME"),
		AuthorName:  l.str("AUTHOR_NAME", strings.TrimSpace(getenv("SITE_NAME"))),
		SiteURL:     l.url("SITE_URL", true, "http", "https"),
		DefaultLang: l.enum("DEFAULT_LANG", "en", "en", "ru"),
		GitHubURL:   l.optionalURL("GITHUB_URL"),

		DevMode: l.boolean("DEV_MODE", false),

		ReindexToken:  l.secret("REINDEX_TOKEN"),
		AltchaHMACKey: l.secret("ALTCHA_HMAC_KEY"),
		VisitorSecret: l.secret("VISITOR_SECRET"),

		PocketBaseURL: l.optionalURL("POCKETBASE_URL", "http", "https"),
		SMTPPort:      l.int("SMTP_PORT", 587, 1, 65535),
		SMTPTLSName:   l.str("SMTP_TLS_NAME", ""),
		SessionTTL:    time.Duration(l.int("SESSION_TTL_DAYS", 7, 1, 365)) * 24 * time.Hour,
		SessionRenew:  time.Duration(l.int("SESSION_RENEW_DAYS", 2, 1, 364)) * 24 * time.Hour,
		RateAuth:      l.rate("RATE_LIMIT_AUTH", "30/15m"),
		RateAdmin:     l.rate("RATE_LIMIT_ADMIN", "120/1m"),

		AltchaExpires:   l.duration("ALTCHA_EXPIRES", "5m", 10*time.Second, time.Hour),
		AltchaMaxNumber: int64(l.int("ALTCHA_MAX_NUMBER", 100000, 1000, 10_000_000)),

		ReadingWPM: l.int("READING_WPM", 200, 50, 1000),

		LogLevel:  l.level("LOG_LEVEL"),
		LogFormat: l.enum("LOG_FORMAT", "json", "json", "text"),

		DataDir:  l.str("DATA_DIR", "/data"),
		VaultDir: l.str("VAULT_DIR", "/vault"),

		RateVote:    l.rate("RATE_LIMIT_VOTE", "10/1m"),
		RateBeacon:  l.rate("RATE_LIMIT_BEACON", "30/1m"),
		RateReindex: l.rate("RATE_LIMIT_REINDEX", "5/1m"),
		RateSearch:  l.rate("RATE_LIMIT_SEARCH", "30/1m"),
		RateDav:     l.rate("RATE_LIMIT_DAV", "600/1m"),

		PopularDays:            l.int("POPULAR_DAYS", 30, 1, 3650),
		AnalyticsRetentionDays: l.int("ANALYTICS_RETENTION_DAYS", 90, 1, 3650),
		SearchRetentionDays:    l.int("SEARCH_RETENTION_DAYS", 90, 1, 3650),
		PageSize:               l.int("PAGE_SIZE", 10, 1, 100),
		RSSLimit:               l.int("RSS_LIMIT", 20, 1, 1000),
		PrefetchAhead:          l.int("PREFETCH_AHEAD", 3, 0, 20),

		DefaultOGImage: l.asset("DEFAULT_OG_IMAGE"),
		IndexNowKey:    l.match("INDEXNOW_KEY", indexNowKeyRe, "8–128 characters a-z, A-Z, 0-9 or -"),

		MetricsAllow:   l.prefixes("METRICS_ALLOW", ""),
		ReindexAllow:   l.prefixes("REINDEX_ALLOW", ""),
		TrustedProxies: l.prefixes("TRUSTED_PROXIES", "127.0.0.0/8,::1/128"),

		MaxPostBytes:  int64(l.int("MAX_POST_BYTES", 1<<20, 1024, 64<<20)),
		MaxAssetBytes: int64(l.int("MAX_ASSET_BYTES", 50<<20, 1024, 1<<30)),
		MaxObjects:    l.int("MAX_OBJECTS", 10000, 1, 1_000_000),
	}
	if !c.DevMode && c.SiteURL != nil && c.SiteURL.Scheme != "https" {
		l.fail("SITE_URL", "must use https; set DEV_MODE=true for a local or VPN dev site")
	}
	if c.SessionRenew >= c.SessionTTL {
		l.fail("SESSION_RENEW_DAYS", "must be smaller than SESSION_TTL_DAYS")
	}
	if c.PocketBaseURL != "" {
		if !c.DevMode && strings.HasPrefix(c.PocketBaseURL, "http://") && !privatePBHost(c.PocketBaseURL) {
			l.fail("POCKETBASE_URL", "must use https in production; plain http is allowed for DEV_MODE, loopback or a private container network host")
		}
		c.PocketBaseSUEmail = l.required("POCKETBASE_SUPERUSER_EMAIL")
		c.PocketBaseSUPass = l.password("POCKETBASE_SUPERUSER_PASSWORD")
		c.AuthSecret = l.secret("AUTH_SECRET")
		c.SMTPHost = l.required("SMTP_HOST")
		c.SMTPUser = l.required("SMTP_USER")
		c.SMTPPassword = l.password("SMTP_PASSWORD")
		c.SMTPFrom = l.str("SMTP_FROM", "")
		if c.SMTPFrom == "" {
			l.fail("SMTP_FROM", "required when POCKETBASE_URL is set")
		} else if addrs, err := mail.ParseAddressList(c.SMTPFrom); err != nil || len(addrs) != 1 {
			l.fail("SMTP_FROM", "must be one email address, optionally with a display name")
		}
	}
	if err := errors.Join(l.errs...); err != nil {
		return nil, err
	}
	return c, nil
}

// AccountsEnabled reports whether user accounts are configured (PocketBase + mail).
func (c *Config) AccountsEnabled() bool { return c.PocketBaseURL != "" }

// Summary returns non-secret settings for the startup log.
func (c *Config) Summary() []any {
	return []any{
		"site_url", c.SiteURL.String(),
		"dev_mode", c.DevMode,
		"default_lang", c.DefaultLang,
		"log_level", c.LogLevel.String(),
		"log_format", c.LogFormat,
		"data_dir", c.DataDir,
		"vault_dir", c.VaultDir,
		"indexnow", c.IndexNowKey != "",
		"trusted_proxies", len(c.TrustedProxies),
		"accounts", c.PocketBaseURL != "",
		"smtp_host", c.SMTPHost,
	}
}

type loader struct {
	getenv func(string) string
	errs   []error
}

func (l *loader) fail(name, format string, a ...any) {
	l.errs = append(l.errs, fmt.Errorf("%s: "+format, append([]any{name}, a...)...))
}

func (l *loader) str(name, def string) string {
	if v := strings.TrimSpace(l.getenv(name)); v != "" {
		return v
	}
	return def
}

func (l *loader) required(name string) string {
	v := l.str(name, "")
	if v == "" {
		l.fail(name, "required")
	}
	return v
}

func (l *loader) secret(name string) string {
	v := l.getenv(name)
	if len(v) < minSecretLen {
		l.fail(name, "required, at least %d bytes", minSecretLen)
	}
	l.rejectPlaceholder(name, v)
	return v
}

func (l *loader) rejectPlaceholder(name, v string) {
	if strings.Contains(strings.ToLower(v), placeholder) {
		l.fail(name, "still the placeholder from .env.example; generate a value with: openssl rand -base64 48")
	}
}

func (l *loader) enum(name, def string, allowed ...string) string {
	v := strings.ToLower(l.str(name, def))
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	l.fail(name, "must be one of %s", strings.Join(allowed, ", "))
	return def
}

func (l *loader) boolean(name string, def bool) bool {
	v := strings.ToLower(l.str(name, ""))
	switch v {
	case "":
		return def
	case "true":
		return true
	case "false":
		return false
	}
	l.fail(name, "must be true or false")
	return def
}

func (l *loader) int(name string, def, min, max int) int {
	s := l.str(name, "")
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < min || n > max {
		l.fail(name, "must be an integer in [%d, %d]", min, max)
		return def
	}
	return n
}

func (l *loader) duration(name, def string, min, max time.Duration) time.Duration {
	d, err := time.ParseDuration(l.str(name, def))
	if err != nil || d < min || d > max {
		l.fail(name, "must be a duration in [%s, %s]", min, max)
	}
	return d
}

func (l *loader) level(name string) slog.Level {
	var lv slog.Level
	if err := lv.UnmarshalText([]byte(l.str(name, "info"))); err != nil {
		l.fail(name, "must be one of debug, info, warn, error")
	}
	return lv
}

func (l *loader) url(name string, required bool, schemes ...string) *url.URL {
	s := l.str(name, "")
	if s == "" {
		if required {
			l.fail(name, "required")
		}
		return nil
	}
	u, err := url.Parse(strings.TrimRight(s, "/"))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		l.fail(name, "must be an absolute URL without credentials, query or fragment")
		return nil
	}
	for _, sc := range schemes {
		if u.Scheme == sc {
			return u
		}
	}
	l.fail(name, "scheme must be %s", strings.Join(schemes, " or "))
	return nil
}

// asset reads an optional key inside assets/ (same rule as a post cover).
func (l *loader) asset(name string) string {
	v := strings.TrimPrefix(l.str(name, ""), "/")
	if v == "" {
		return ""
	}
	if k, err := content.Classify(v); err != nil || k != content.KindAsset {
		l.fail(name, "must be a file inside assets/ with an allowed extension")
		return ""
	}
	return v
}

func (l *loader) match(name string, re *regexp.Regexp, rule string) string {
	v := l.str(name, "")
	if v != "" && !re.MatchString(v) {
		l.fail(name, "must be %s", rule)
		return ""
	}
	return v
}

func (l *loader) optionalURL(name string, schemes ...string) string {
	if len(schemes) == 0 {
		schemes = []string{"https"}
	}
	if u := l.url(name, false, schemes...); u != nil {
		return u.String()
	}
	return ""
}

// password reads a required non-secret-shaped value that must not keep the sample placeholder.
func (l *loader) password(name string) string {
	v := l.required(name)
	l.rejectPlaceholder(name, v)
	return v
}

func (l *loader) rate(name, def string) Rate {
	r, err := ParseRate(l.str(name, def))
	if err != nil {
		l.fail(name, "%v", err)
	}
	return r
}

func (l *loader) prefixes(name, def string) []netip.Prefix {
	p, err := ParsePrefixes(l.str(name, def))
	if err != nil {
		l.fail(name, "%v", err)
	}
	return p
}

// ParseRate parses "N/duration", e.g. "10/1m".
func ParseRate(s string) (Rate, error) {
	n, per, ok := strings.Cut(s, "/")
	if !ok {
		return Rate{}, errors.New(`must look like "10/1m"`)
	}
	count, err := strconv.Atoi(n)
	if err != nil || count < 1 || count > 1_000_000 {
		return Rate{}, errors.New("count must be in [1, 1000000]")
	}
	d, err := time.ParseDuration(per)
	if err != nil || d < time.Second || d > 24*time.Hour {
		return Rate{}, errors.New("period must be in [1s, 24h]")
	}
	return Rate{N: count, Per: d}, nil
}

// privatePBHost reports whether a plain-http PocketBase URL points at loopback, a
// private network address or a single-label container name (Docker Compose network).
func privatePBHost(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if host == "localhost" || !strings.Contains(host, ".") {
		return true
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return false
}

// ParsePrefixes parses a comma-separated list of CIDRs or bare IPs. Empty input gives nil.
func ParsePrefixes(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for f := range strings.SplitSeq(s, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if !strings.Contains(f, "/") {
			a, err := netip.ParseAddr(f)
			if err != nil {
				return nil, fmt.Errorf("invalid IP %q", f)
			}
			out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(f)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q", f)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}
