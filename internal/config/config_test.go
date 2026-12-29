package config

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func validEnv() map[string]string {
	return map[string]string{
		"SITE_NAME":       "Example",
		"SITE_URL":        "https://example.com/",
		"REINDEX_TOKEN":   strings.Repeat("r", 32),
		"ALTCHA_HMAC_KEY": strings.Repeat("a", 32),
		"VISITOR_SECRET":  strings.Repeat("v", 32),
	}
}

func load(env map[string]string) (*Config, error) {
	return Load(func(k string) string { return env[k] })
}

func TestLoadDefaults(t *testing.T) {
	c, err := load(validEnv())
	if err != nil {
		t.Fatal(err)
	}
	if c.AuthorName != "Example" || c.DefaultOGImage != "" || c.IndexNowKey != "" {
		t.Errorf("author %q, og %q, indexnow %q", c.AuthorName, c.DefaultOGImage, c.IndexNowKey)
	}
	env := validEnv()
	env["AUTHOR_NAME"], env["DEFAULT_OG_IMAGE"], env["INDEXNOW_KEY"] = "Jane", "/assets/og.png", "abcdef0123456789"
	if c2, err := load(env); err != nil || c2.AuthorName != "Jane" || c2.DefaultOGImage != "assets/og.png" || c2.IndexNowKey != "abcdef0123456789" {
		t.Errorf("custom = %+v, %v", c2, err)
	}
	if c.SiteURL.String() != "https://example.com" {
		t.Errorf("SiteURL = %s", c.SiteURL)
	}
	if c.DefaultLang != "en" || c.LogFormat != "json" || c.PageSize != 10 || c.RSSLimit != 20 {
		t.Errorf("bad defaults: %+v", c)
	}
	if c.VaultDir != "/vault" || c.DataDir != "/data" {
		t.Errorf("vault %q, data %q", c.VaultDir, c.DataDir)
	}
	if c.RateVote != (Rate{10, time.Minute}) || c.RateSearch != (Rate{30, time.Minute}) {
		t.Errorf("bad rate defaults: %+v %+v", c.RateVote, c.RateSearch)
	}
	if c.RateDav != (Rate{600, time.Minute}) || c.WebDAVPassword != "" {
		t.Errorf("bad webdav defaults: %+v %q", c.RateDav, c.WebDAVPassword)
	}
	if c.MaxPostBytes != 1<<20 || c.MaxObjects != 10000 || c.AltchaExpires != 5*time.Minute {
		t.Errorf("bad limit defaults")
	}
	if !contains(c.MetricsAllow, "127.0.0.1") || !contains(c.ReindexAllow, "192.168.1.5") || contains(c.MetricsAllow, "8.8.8.8") {
		t.Errorf("bad allow defaults: %v", c.MetricsAllow)
	}
	if c.TrustedProxies != nil {
		t.Errorf("TrustedProxies default = %v, want none", c.TrustedProxies)
	}
	if c.AnalyticsRetentionDays != 90 || c.SearchRetentionDays != 90 || c.PopularDays != 30 {
		t.Errorf("retention defaults = %d/%d/%d", c.AnalyticsRetentionDays, c.SearchRetentionDays, c.PopularDays)
	}
	env2 := validEnv()
	env2["ANALYTICS_RETENTION_DAYS"], env2["SEARCH_RETENTION_DAYS"] = "30", "180"
	if c3, err := load(env2); err != nil || c3.AnalyticsRetentionDays != 30 || c3.SearchRetentionDays != 180 {
		t.Errorf("custom retention = %+v, %v", c3, err)
	}
	bad := validEnv()
	bad["ANALYTICS_RETENTION_DAYS"] = "0"
	if _, err := load(bad); err == nil {
		t.Error("ANALYTICS_RETENTION_DAYS=0 accepted")
	}
}

func TestLoadRejectsPlaceholders(t *testing.T) {
	const long = "change-me-to-at-least-32-random-bytes"
	cases := map[string]string{
		"REINDEX_TOKEN":   long,
		"ALTCHA_HMAC_KEY": long,
		"VISITOR_SECRET":  "prefix-CHANGE-ME-suffix-with-enough-bytes",
	}
	for name, value := range cases {
		env := validEnv()
		env[name] = value
		_, err := load(env)
		if err == nil || !strings.Contains(err.Error(), name+": still the placeholder") {
			t.Errorf("%s: err = %v", name, err)
			continue
		}
		if strings.Contains(err.Error(), value) {
			t.Errorf("%s: the error leaks the value: %v", name, err)
		}
	}
}

func TestWebDAVPassword(t *testing.T) {
	env := validEnv()
	const good = "0123456789abcdef"
	env["WEBDAV_PASSWORD"] = good
	if c, err := load(env); err != nil || c.WebDAVPassword != good {
		t.Errorf("valid password: c = %+v, err = %v", c, err)
	}
	for _, bad := range []string{"short", strings.Repeat("x", 15)} {
		env["WEBDAV_PASSWORD"] = bad
		_, err := load(env)
		if err == nil || !strings.Contains(err.Error(), "WEBDAV_PASSWORD") {
			t.Errorf("short password %q: err = %v, want WEBDAV_PASSWORD error", bad, err)
		}
		if err != nil && strings.Contains(err.Error(), bad) {
			t.Errorf("short password error leaks the value: %v", err)
		}
	}
	for _, placeholder := range []string{"change-me-0123456", "prefix-CHANGE-ME-suffix"} {
		env["WEBDAV_PASSWORD"] = placeholder
		_, err := load(env)
		if err == nil || !strings.Contains(err.Error(), "WEBDAV_PASSWORD: still the placeholder") {
			t.Errorf("placeholder %q: err = %v", placeholder, err)
		}
		if err != nil && strings.Contains(err.Error(), placeholder) {
			t.Errorf("placeholder error leaks the value: %v", err)
		}
	}
}

func TestLoadErrors(t *testing.T) {
	cases := map[string]string{
		"SITE_NAME":        "",
		"SITE_URL":         "ftp://example.com",
		"REINDEX_TOKEN":    "short",
		"ALTCHA_HMAC_KEY":  "",
		"WEBDAV_PASSWORD":  "short",
		"DEFAULT_LANG":     "de",
		"LOG_LEVEL":        "loud",
		"LOG_FORMAT":       "xml",
		"PAGE_SIZE":        "0",
		"RATE_LIMIT_VOTE":  "10",
		"RATE_LIMIT_DAV":   "600",
		"METRICS_ALLOW":    "10.0.0.0/33",
		"GITHUB_URL":       "javascript:alert(1)",
		"DEFAULT_OG_IMAGE": "../etc/og.png",
		"INDEXNOW_KEY":     "short",
		"DEV_MODE":         "yes",
	}
	for name, val := range cases {
		t.Run(name, func(t *testing.T) {
			env := validEnv()
			env[name] = val
			_, err := load(env)
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("err = %v, want error naming %s", err, name)
			}
		})
	}
}

func TestErrorsHideSecrets(t *testing.T) {
	env := validEnv()
	env["REINDEX_TOKEN"] = "tooshort-secret-value"
	_, err := load(env)
	if err == nil || strings.Contains(err.Error(), "tooshort-secret-value") {
		t.Fatalf("err = %v", err)
	}
}

func TestParsePrefixes(t *testing.T) {
	p, err := ParsePrefixes(" 10.0.0.1, 2001:db8::/32 ,::ffff:192.0.2.1,")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"10.0.0.1/32", "2001:db8::/32", "192.0.2.1/32"}
	if len(p) != len(want) {
		t.Fatalf("got %v", p)
	}
	for i := range want {
		if p[i].String() != want[i] {
			t.Errorf("p[%d] = %s, want %s", i, p[i], want[i])
		}
	}
}

// TestHTTPOnlyInDevMode: a plain http SITE_URL is a startup error unless DEV_MODE is on.
func TestHTTPOnlyInDevMode(t *testing.T) {
	env := validEnv()
	env["SITE_URL"] = "http://127.0.0.1:8080"
	if _, err := load(env); err == nil || !strings.Contains(err.Error(), "SITE_URL") {
		t.Fatalf("http without DEV_MODE: err = %v, want SITE_URL error", err)
	}
	env["DEV_MODE"] = "true"
	c, err := load(env)
	if err != nil || !c.DevMode || c.SiteURL.Scheme != "http" {
		t.Fatalf("http with DEV_MODE: c = %+v, err = %v", c, err)
	}
}

func FuzzParseRate(f *testing.F) {
	for _, s := range []string{"10/1m", "1/1s", "0/1m", "5/0s", "/", "1e9/1h", "-1/1m"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		r, err := ParseRate(s)
		if err == nil && (r.N < 1 || r.Per < time.Second) {
			t.Fatalf("ParseRate(%q) = %+v, want error", s, r)
		}
	})
}

func contains(ps []netip.Prefix, ip string) bool {
	a := netip.MustParseAddr(ip)
	for _, p := range ps {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func accountsEnv() map[string]string {
	env := validEnv()
	env["POCKETBASE_URL"] = "http://pocketbase:8090/"
	env["POCKETBASE_SUPERUSER_EMAIL"] = "admin@example.com"
	env["POCKETBASE_SUPERUSER_PASSWORD"] = "super-password"
	env["AUTH_SECRET"] = strings.Repeat("s", 32)
	env["SMTP_HOST"] = "192.168.1.1"
	env["SMTP_USER"] = "no-reply@example.com"
	env["SMTP_PASSWORD"] = "smtp-password"
	env["SMTP_FROM"] = "Example <no-reply@example.com>"
	return env
}

func TestAccountsConfig(t *testing.T) {
	c, err := load(validEnv())
	if err != nil {
		t.Fatal(err)
	}
	if c.AccountsEnabled() {
		t.Error("accounts must be off without POCKETBASE_URL")
	}
	if c.SessionTTL != 7*24*time.Hour || c.SessionRenew != 2*24*time.Hour || c.SMTPPort != 587 {
		t.Errorf("defaults: ttl %v renew %v port %d", c.SessionTTL, c.SessionRenew, c.SMTPPort)
	}
	c, err = load(accountsEnv())
	if err != nil {
		t.Fatal(err)
	}
	if !c.AccountsEnabled() || c.PocketBaseURL != "http://pocketbase:8090" || c.AuthSecret == "" || c.SMTPFrom != "Example <no-reply@example.com>" {
		t.Errorf("accounts config: %+v", c)
	}
	env := accountsEnv()
	env["POCKETBASE_URL"] = "ftp://pocketbase"
	env["SESSION_RENEW_DAYS"] = "9"
	if _, err := load(env); err == nil || !strings.Contains(err.Error(), "POCKETBASE_URL") || !strings.Contains(err.Error(), "SESSION_RENEW_DAYS") {
		t.Errorf("err = %v", err)
	}
	env = accountsEnv()
	env["SMTP_FROM"] = "not-an-address"
	if _, err := load(env); err == nil || !strings.Contains(err.Error(), "SMTP_FROM") {
		t.Errorf("bad SMTP_FROM: err = %v", err)
	}
	if got := strings.Join(strings.Fields(fmt.Sprint(load2Summary(t))), " "); strings.Contains(got, "super-password") || strings.Contains(got, "smtp-password") {
		t.Errorf("summary leaks secrets: %s", got)
	}
}

func load2Summary(t *testing.T) []any {
	t.Helper()
	c, err := load(accountsEnv())
	if err != nil {
		t.Fatal(err)
	}
	return c.Summary()
}

func TestAccountsRequiredVars(t *testing.T) {
	for _, name := range []string{"POCKETBASE_SUPERUSER_EMAIL", "POCKETBASE_SUPERUSER_PASSWORD", "AUTH_SECRET", "SMTP_HOST", "SMTP_USER", "SMTP_PASSWORD", "SMTP_FROM"} {
		env := accountsEnv()
		delete(env, name)
		if _, err := load(env); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	env := accountsEnv()
	env["SMTP_PASSWORD"] = "change-me"
	env["POCKETBASE_SUPERUSER_PASSWORD"] = "prefix-change-me-suffix"
	if _, err := load(env); err == nil || !strings.Contains(err.Error(), "SMTP_PASSWORD: still the placeholder") || !strings.Contains(err.Error(), "POCKETBASE_SUPERUSER_PASSWORD: still the placeholder") {
		t.Errorf("placeholder: err = %v", err)
	}
}
