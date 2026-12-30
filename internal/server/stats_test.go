package server

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Mimic890/hyperhack/internal/store"
)

func TestPercentile(t *testing.T) {
	bounds := []float64{1, 2, 3}
	counts := []int64{5, 3, 2}
	for _, tc := range []struct {
		p    float64
		want float64
	}{{0.5, 1}, {0.8, 2}, {0.9, 3}, {0.99, 3}} {
		if got := percentile(counts, bounds, tc.p); got != tc.want {
			t.Errorf("p%.2f = %v, want %v", tc.p, got, tc.want)
		}
	}
	if got := percentile(nil, bounds, 0.95); got != 0 {
		t.Errorf("empty = %v", got)
	}
}

func TestAPIRUM(t *testing.T) {
	s := seoSite(t)
	body := `{"slug":"zametka","ttfb":120,"lcp":350,"load":800}`
	if rec := s.do("POST", "/api/rum", body, jsonSameOrigin); rec.Code != http.StatusNoContent {
		t.Fatalf("rum = %d", rec.Code)
	}
	day := store.Day(time.Now())
	rows, err := s.d.Store.RUMRows(context.Background(), day, day)
	if err != nil || len(rows) != 3 {
		t.Fatalf("rum rows = %+v, %v", rows, err)
	}
	for _, c := range []struct {
		body string
		hdr  map[string]string
		code int
	}{
		{`{"slug":"zametka","ttfb":-1,"load":10}`, jsonSameOrigin, 400},
		{`{"slug":"zametka","ttfb":10,"load":0}`, jsonSameOrigin, 400},
		{`{"slug":"nope","ttfb":10,"load":10}`, jsonSameOrigin, 404},
		{`{"slug":"zametka","ttfb":10,"load":10,"x":1}`, jsonSameOrigin, 400},
		{`not json`, jsonSameOrigin, 400},
		{`{"slug":"zametka","ttfb":10,"load":10}`, map[string]string{"Content-Type": "application/json", "Origin": "https://evil.example"}, 403},
	} {
		if rec := s.do("POST", "/api/rum", c.body, c.hdr); rec.Code != c.code {
			t.Errorf("rum %s = %d, want %d", c.body, rec.Code, c.code)
		}
	}
	if rec := s.do("GET", "/api/rum", "", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET rum = %d", rec.Code)
	}
}

func TestBeaconUniques(t *testing.T) {
	// Two views from the same visitor: one unique.
	s := seoSite(t)
	send := func(slug, view string) {
		t.Helper()
		body := `{"slug":"` + slug + `","view":"` + view + `","first":true,"source":"direct","device":"desktop","lang":"en","theme":"light"}`
		if rec := s.do("POST", "/api/beacon", body, jsonSameOrigin); rec.Code != http.StatusNoContent {
			t.Fatalf("beacon = %d", rec.Code)
		}
	}
	send("zametka", view1)
	// A second delta (no first) from the same visitor does not add another unique.
	if rec := s.do("POST", "/api/beacon", `{"slug":"zametka","view":"`+view2+`","first":true,"source":"direct","device":"desktop","lang":"en","theme":"light"}`, jsonSameOrigin); rec.Code != http.StatusNoContent {
		t.Fatalf("second view = %d", rec.Code)
	}
	got, err := s.d.Store.UniquesRange(context.Background(), store.Day(time.Now()), store.Day(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if n := got[store.Day(time.Now())]; n != 1 {
		t.Errorf("uniques = %d, want 1", n)
	}
}

func TestAdminStats(t *testing.T) {
	s, pb, ml := accountsSite(t)
	// Guest and plain readers never see the stats page.
	if rec := s.get("/admin/stats"); rec.Code != http.StatusSeeOther {
		t.Errorf("guest = %d", rec.Code)
	}
	c := adminLogin(t, s, pb, ml)
	day := store.Day(time.Now())
	ctx := context.Background()
	incs := []store.Inc{
		{Slug: "a", Metric: store.View, N: 5},
		{Slug: "a", Metric: store.ReadView, N: 2},
		{Slug: "a", Metric: store.ReadSecs, N: 120},
		{Slug: "a", Metric: store.Depth, Label: "100", N: 1},
		{Slug: "a", Metric: store.Source, Label: "telegram", N: 3},
		{Slug: "a", Metric: store.Device, Label: "mobile", N: 3},
		{Metric: store.Uniques, N: 4},
	}
	if err := s.d.Store.Add(ctx, day, incs...); err != nil {
		t.Fatal(err)
	}
	if err := s.d.Store.AddRUM(ctx, day, "a", store.RUMValue{TTFB: 120, LCP: 340, Load: 780}); err != nil {
		t.Fatal(err)
	}
	buckets := make([]int64, len(latencyBuckets))
	buckets[3] = 8
	if err := s.d.Store.AddHTTP(ctx, day, []store.HTTPDelta{{Route: "GET /posts/{slug}", N: 8, Sum: 0.4, Buckets: buckets}}); err != nil {
		t.Fatal(err)
	}
	if err := s.d.Store.LogSearch(ctx, day, "нет такого", true); err != nil {
		t.Fatal(err)
	}

	rec := s.get("/admin/stats", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("stats = %d: %.300s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	mustContain(t, body, "Analytics", "Заметка", "telegram", "mobile", "нет такого",
		"TTFB", "LCP", "Full load", "GET /posts/{slug}", "7 days", "30 days", "90 days",
		`href="/admin/stats?days=30"`, "is-active", "Top 5 by views", "Searches with no results",
		"Likes in period", "1 min", `class="stats-scroll"`, `class="chart-bar"`, `data-day="`, `data-views="5"`,
		`class="admin-back"`, `href="/admin" aria-label="Back"`, `src="/static/stats.js`,
		`class="lg lg-views" data-label="Views"`)
	if !strings.Contains(body, "30 days") {
		t.Error("window labels missing")
	}
	// Other windows and a bogus days value fall back to an allowed window.
	for _, q := range []string{"?days=7", "?days=90", "?days=13"} {
		if rec := s.get("/admin/stats"+q, c); rec.Code != http.StatusOK {
			t.Errorf("stats%s = %d", q, rec.Code)
		}
	}
	// The admin list links to the page.
	mustContain(t, s.get("/admin", c).Body.String(), `href="/admin/stats"`)
}

func TestFormatSpan(t *testing.T) {
	for _, tc := range []struct {
		sec  int64
		lang string
		want string
	}{
		{0, "en", "0 s"}, {45, "en", "45 s"}, {60, "en", "1 min"}, {125, "en", "2 min 5 s"},
		{3600, "en", "1 h"}, {3720, "en", "1 h 2 min"}, {45, "ru", "45 с"}, {60, "ru", "1 мин"},
		{125, "ru", "2 мин 5 с"}, {3720, "ru", "1 ч 2 мин"},
	} {
		if got := formatSpan(tc.sec, tc.lang); got != tc.want {
			t.Errorf("formatSpan(%d, %s) = %q, want %q", tc.sec, tc.lang, got, tc.want)
		}
	}
}

func TestFlushHTTP(t *testing.T) {
	s, pb, ml := accountsSite(t)
	_ = pb
	_ = ml
	p := newPages(slog.New(slog.DiscardHandler), s.cfg, s.d)
	p.metrics.request("GET /posts/{slug}", 200, 40*time.Millisecond)
	p.flushHTTP(context.Background())
	day := store.Day(time.Now())
	rows, err := s.d.Store.HTTPRows(context.Background(), day, day)
	if err != nil || len(rows) != 1 || rows[0].Route != "GET /posts/{slug}" || rows[0].N != 1 {
		t.Fatalf("http rows = %+v, %v", rows, err)
	}
	if rows[0].Sum < 0.03 || rows[0].Sum > 0.05 {
		t.Errorf("sum = %v", rows[0].Sum)
	}
	// The second flush has nothing new.
	p.flushHTTP(context.Background())
	rows, err = s.d.Store.HTTPRows(context.Background(), day, day)
	if err != nil || len(rows) != 1 || rows[0].N != 1 {
		t.Errorf("after second flush = %+v, %v", rows, err)
	}
}

func TestStatsCSSScoped(t *testing.T) {
	b, err := webFS.ReadFile("web/static/css/stats.css")
	if err != nil {
		t.Fatal(err)
	}
	// The home popular block has its own .stats span; the stats page must not style bare .stats.
	if regexp.MustCompile(`(?m)^\.stats(\s|,|\{)`).Match(b) {
		t.Error("stats.css styles bare .stats; scope it under .analytics or a stats-* class")
	}
}
