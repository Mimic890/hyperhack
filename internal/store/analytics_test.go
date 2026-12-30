package store

import (
	"context"
	"log/slog"
	"testing"
)

func TestAnalyticsDaily(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	day1, day2 := "2026-12-01", "2026-12-02"
	incs := []Inc{
		{Slug: "a", Metric: View, N: 2},
		{Slug: "b", Metric: View, N: 1},
		{Slug: "a", Metric: ReadView, N: 1},
		{Slug: "a", Metric: ReadSecs, N: 40},
		{Slug: "a", Metric: Depth, Label: "50", N: 1},
		{Slug: "a", Metric: Depth, Label: "100", N: 1},
		{Slug: "a", Metric: VoteCast, Label: "like", N: 1},
		{Slug: "a", Metric: Source, Label: "telegram", N: 2},
		{Metric: Uniques, N: 1},
		{Metric: Uniques, N: 1},
	}
	if err := s.Add(ctx, day1, incs...); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(ctx, day2, Inc{Slug: "a", Metric: View, N: 3}, Inc{Metric: Uniques, N: 1}); err != nil {
		t.Fatal(err)
	}
	// Only the listed predicates feed daily_stats: depth 50 is not a finished read.
	daily, err := s.DailyRange(ctx, day1, day2)
	if err != nil {
		t.Fatal(err)
	}
	if len(daily) != 2 {
		t.Fatalf("daily = %+v", daily)
	}
	if d := daily[0]; d.Day != day1 || d.Views != 3 || d.Reads != 1 || d.ReadSecs != 40 || d.Finished != 1 || d.Likes != 1 {
		t.Errorf("day1 = %+v", d)
	}
	if d := daily[1]; d.Views != 3 || d.Likes != 0 {
		t.Errorf("day2 = %+v", d)
	}
	un, err := s.UniquesRange(ctx, day1, day2)
	if err != nil {
		t.Fatal(err)
	}
	if un[day1] != 2 || un[day2] != 1 {
		t.Errorf("uniques = %v", un)
	}
	// Views still feed the popular table.
	if pop, err := s.Popular(ctx, day1); err != nil || len(pop) != 2 || pop[0].Slug != "a" || pop[0].Views != 5 {
		t.Errorf("popular = %+v, %v", pop, err)
	}
	posts, err := s.PostStats(ctx, day1, day2)
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 2 || posts[0].Slug != "a" || posts[0].Views != 5 || posts[0].Reads != 1 || posts[0].ReadSecs != 40 || posts[0].Finished != 1 {
		t.Errorf("post stats = %+v", posts)
	}
	src, err := s.CounterByLabel(ctx, Source)
	if err != nil || len(src) != 1 || src[0].Label != "telegram" || src[0].N != 2 {
		t.Errorf("sources = %+v, %v", src, err)
	}
	// Window boundaries: day2 is excluded when the window ends at day1.
	posts, err = s.PostStats(ctx, day1, day1)
	if err != nil || len(posts) != 2 || posts[0].Slug != "a" || posts[0].Views != 2 {
		t.Errorf("window = %+v, %v", posts, err)
	}
}

func TestRUMAggregation(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	if err := s.AddRUM(ctx, "2026-12-01", "a", RUMValue{TTFB: 80, LCP: 600, Load: 0}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddRUM(ctx, "2026-12-01", "a", RUMValue{TTFB: 120, LCP: 0, Load: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddRUM(ctx, "2026-12-02", "a", RUMValue{TTFB: 250, LCP: 0, Load: 0}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.RUMRows(ctx, "2026-12-01", "2026-12-02")
	if err != nil {
		t.Fatal(err)
	}
	byMetric := map[string]RUMRow{}
	for _, r := range rows {
		byMetric[r.Metric] = r
	}
	ttfb := byMetric[RUMTTFB]
	if ttfb.N != 3 || ttfb.Sum != 450 {
		t.Errorf("ttfb = %+v", ttfb)
	}
	// 80 → bucket 0 (<=100); 120 → bucket 1 (<=200); 250 → bucket 2 (<=300).
	if len(ttfb.Buckets) != len(RUMBounds) || ttfb.Buckets[0] != 1 || ttfb.Buckets[1] != 1 || ttfb.Buckets[2] != 1 {
		t.Errorf("ttfb buckets = %v", ttfb.Buckets)
	}
	if lcp := byMetric[RUMLCP]; lcp.N != 1 || lcp.Sum != 600 {
		t.Errorf("lcp = %+v", lcp)
	}
	if load := byMetric[RUMLoad]; load.N != 1 || load.Sum != 3000 {
		t.Errorf("load = %+v", load)
	}
	// Prune drops old RUM rows but keeps the permanent daily_stats.
	if err := s.Add(ctx, "2026-11-01", Inc{Slug: "a", Metric: View, N: 4}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddRUM(ctx, "2026-11-01", "a", RUMValue{Load: 500}); err != nil {
		t.Fatal(err)
	}
	if err := s.Prune(ctx, "2026-12-02", "2026-11-02", "2026-12-02", 100); err != nil {
		t.Fatal(err)
	}
	rows, err = s.RUMRows(ctx, "2026-11-01", "2026-12-02")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Sum == 500 {
			t.Errorf("old rum row survived the prune: %+v", r)
		}
	}
	posts, err := s.PostStats(ctx, "2026-11-01", "2026-11-01")
	if err != nil || len(posts) != 1 || posts[0].Views != 4 {
		t.Errorf("daily stats after prune = %+v, %v", posts, err)
	}
}

func TestHTTPMerge(t *testing.T) {
	s, _ := open(t)
	ctx := context.Background()
	b1 := make([]int64, 4)
	b1[1] = 3
	if err := s.AddHTTP(ctx, "2026-12-01", []HTTPDelta{{Route: "GET /", N: 3, Sum: 0.3, Buckets: b1}}); err != nil {
		t.Fatal(err)
	}
	b2 := make([]int64, 4)
	b2[1], b2[2] = 2, 5
	if err := s.AddHTTP(ctx, "2026-12-01", []HTTPDelta{{Route: "GET /", N: 7, Sum: 1.4, Buckets: b2}}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddHTTP(ctx, "2026-12-02", []HTTPDelta{{Route: "GET /", N: 1, Sum: 0.1, Buckets: b2}}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.HTTPRows(ctx, "2026-12-01", "2026-12-02")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].N != 11 || rows[0].Sum < 1.79 || rows[0].Sum > 1.81 {
		t.Fatalf("http rows = %+v", rows)
	}
	if rows[0].Buckets[1] != 7 || rows[0].Buckets[2] != 10 {
		t.Errorf("buckets = %v", rows[0].Buckets)
	}
	if err := s.Prune(ctx, "2026-12-02", "2026-11-02", "2026-12-02", 100); err != nil {
		t.Fatal(err)
	}
	rows, err = s.HTTPRows(ctx, "2026-11-01", "2026-12-02")
	if err != nil || len(rows) != 1 || rows[0].N != 1 {
		t.Errorf("after prune = %+v, %v", rows, err)
	}
}

func TestAnalyticsMigration(t *testing.T) {
	dir := t.TempDir()
	// Build an old (user_version 2) database with a daily_views row.
	old, err := Open(dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.Exec(`PRAGMA user_version = 2`); err != nil {
		t.Fatal(err)
	}
	if err := old.Add(context.Background(), "2026-11-20", Inc{Slug: "a", Metric: View, N: 6}); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	// Drop daily_stats to mimic a database from before the analytics tables.
	// (Open on the old file recreates it and backfills from daily_views.)
	raw, err := Open(dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.db.Exec(`DROP TABLE daily_stats`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.db.Exec(`PRAGMA user_version = 2`); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()

	reopened, err := Open(dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	posts, err := reopened.PostStats(context.Background(), "2026-11-20", "2026-11-20")
	if err != nil || len(posts) != 1 || posts[0].Views != 6 {
		t.Errorf("backfill = %+v, %v", posts, err)
	}
}
