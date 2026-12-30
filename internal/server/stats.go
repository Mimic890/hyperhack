package server

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/Mimic890/hyperhack/internal/store"
)

// statsWindows are the day windows offered on /admin/stats.
var statsWindows = []int{7, 30, 90}

// statsBar is one day column of the chart, in SVG plot units.
type statsBar struct {
	Day, Title, Short string
	Views, Uniques    int64
	X, VX, VY, VH     float64
	UX, UY, UH        float64
	ShowLabel         bool
}

// statsPost is one row of the per-post table.
type statsPost struct {
	Title, Slug, URL         string
	Views, Likes, Finished   int64
	Finish, AvgRead, LoadP95 string
	FinishedPct              int
	Bar                      int // share of the most viewed post, for the top list
	Gone                     bool
}

// statsSlice is one labelled share (a source or a device).
type statsSlice struct {
	Label string
	N     int64
	Pct   int
}

// statsRoute is one server route latency line.
type statsRoute struct {
	Route         string
	N             int64
	Avg, P95, P99 string
}

// statsRUM is the summary of one browser timing metric.
type statsRUM struct {
	Metric        string
	N             int64
	Avg, P95, P99 string
}

// statsData is everything the stats page renders.
type statsData struct {
	Windows          []int
	Days             int
	From, To         string
	WindowLabel      string
	Views, Uniques   int64
	Finished         int64
	Likes            int64
	AvgRead          string
	ChartW           float64
	Bars             []statsBar
	Posts            []statsPost
	Top              []statsPost
	Sources, Devices []statsSlice
	ZeroQueries      []store.QueryCount
	Routes           []statsRoute
	RUM              []statsRUM
}

// adminStats renders /admin/stats: the site analytics built from the SQLite tables.
func (p *pages) adminStats(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.adminPage(w, r); !ok {
		return
	}
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && slices.Contains(statsWindows, n) {
			days = n
		}
	}
	d := p.data(r)
	st, err := p.buildStats(r.Context(), days, d.Lang)
	if err != nil {
		p.log.Error("build stats", "err", err)
		d.Title, d.Text = "stats_error_title", "stats_error_text"
		p.accountPage(w, http.StatusInternalServerError, "message", d)
		return
	}
	d.St = st
	d.JS = append(d.JS, p.scripts["stats.js"].url)
	p.accountPage(w, http.StatusOK, "stats", d)
}

// flushHTTP writes the in-memory per-route latency histograms to SQLite under today's day.
func (p *pages) flushHTTP(ctx context.Context) {
	deltas := p.metrics.drainHTTP()
	if len(deltas) == 0 {
		return
	}
	if err := p.store.AddHTTP(ctx, store.Day(time.Now()), deltas); err != nil {
		p.log.Warn("flush http latency", "err", err)
	}
}

// flushLoop flushes the HTTP latency histograms every d.
func (p *pages) flushLoop(d time.Duration) {
	t := time.NewTicker(d)
	defer t.Stop()
	for range t.C {
		p.flushHTTP(context.Background())
	}
}

// buildStats gathers the window numbers for /admin/stats.
func (p *pages) buildStats(ctx context.Context, days int, lang string) (statsData, error) {
	now := time.Now()
	to := store.Day(now)
	from := store.Day(now.AddDate(0, 0, -(days - 1)))
	out := statsData{Windows: statsWindows, Days: days, From: from, To: to, WindowLabel: fmt.Sprintf("%d", days)}

	daily, err := p.store.DailyRange(ctx, from, to)
	if err != nil {
		return out, err
	}
	uniques, err := p.store.UniquesRange(ctx, from, to)
	if err != nil {
		return out, err
	}
	postStats, err := p.store.PostStats(ctx, from, to)
	if err != nil {
		return out, err
	}
	rumRows, err := p.store.RUMRows(ctx, from, to)
	if err != nil {
		return out, err
	}
	httpRows, err := p.store.HTTPRows(ctx, from, to)
	if err != nil {
		return out, err
	}
	zero, err := p.store.TopSearches(ctx, 10, true)
	if err != nil {
		return out, err
	}
	sources, err := p.store.CounterByLabel(ctx, store.Source)
	if err != nil {
		return out, err
	}
	devices, err := p.store.CounterByLabel(ctx, store.Device)
	if err != nil {
		return out, err
	}

	// Per-day chart: fill missing days with zeros.
	byDay := map[string]store.DayStat{}
	for _, d := range daily {
		byDay[d.Day] = d
		out.Views += d.Views
		out.Finished += d.Finished
		out.Likes += d.Likes
	}
	var reads, readSecs int64
	for _, u := range uniques {
		out.Uniques += u
	}
	for _, d := range daily {
		reads += d.Reads
		readSecs += d.ReadSecs
	}
	if reads > 0 {
		out.AvgRead = formatSpan(readSecs/reads, lang)
	} else {
		out.AvgRead = "—"
	}

	// RUM lookups by slug and metric.
	rumBySlug := map[string]map[string]*store.RUMRow{}
	for i := range rumRows {
		r := &rumRows[i]
		m := rumBySlug[r.Slug]
		if m == nil {
			m = map[string]*store.RUMRow{}
			rumBySlug[r.Slug] = m
		}
		m[r.Metric] = r
	}
	// Browser timings, all posts together.
	rumAll := map[string]*store.RUMRow{}
	for i := range rumRows {
		r := &rumRows[i]
		cur := rumAll[r.Metric]
		if cur == nil {
			cur = &store.RUMRow{Slug: "", Metric: r.Metric, Buckets: make([]int64, len(store.RUMBounds))}
			rumAll[r.Metric] = cur
		}
		cur.N += r.N
		cur.Sum += r.Sum
		for j, c := range r.Buckets {
			if j < len(cur.Buckets) {
				cur.Buckets[j] += c
			}
		}
	}
	rumBounds := make([]float64, len(store.RUMBounds))
	for i, b := range store.RUMBounds {
		rumBounds[i] = float64(b)
	}
	for _, metric := range []string{store.RUMTTFB, store.RUMLCP, store.RUMLoad} {
		row := rumAll[metric]
		line := statsRUM{Metric: metric, Avg: "—", P95: "—", P99: "—"}
		if row != nil && row.N > 0 {
			line.N = row.N
			line.Avg = formatMS(row.Sum, row.N)
			line.P95 = formatMSFloat(percentile(row.Buckets, rumBounds, 0.95), 1)
			line.P99 = formatMSFloat(percentile(row.Buckets, rumBounds, 0.99), 1)
		}
		out.RUM = append(out.RUM, line)
	}

	// Per-post table.
	ix := p.index()
	posts := make([]statsPost, 0, len(postStats))
	for _, ps := range postStats {
		sp := statsPost{Slug: ps.Slug, Title: ps.Slug, URL: "/posts/" + ps.Slug, Gone: ix == nil || ix.Get(ps.Slug) == nil}
		if !sp.Gone {
			sp.Title = ix.Get(ps.Slug).Title
		}
		sp.Views = ps.Views
		sp.Likes = ps.Likes
		sp.Finished = ps.Finished
		sp.Finish = "—"
		if ps.Views > 0 {
			pct := ps.Finished * 100 / ps.Views
			if pct > 100 {
				pct = 100
			}
			sp.FinishedPct = int(pct)
			sp.Finish = fmt.Sprintf("%d%%", pct)
		}
		sp.AvgRead = "—"
		if ps.Reads > 0 {
			sp.AvgRead = formatSpan(ps.ReadSecs/ps.Reads, lang)
		}
		sp.LoadP95 = "—"
		if m := rumBySlug[ps.Slug]; m != nil {
			if r := m[store.RUMLoad]; r != nil && r.N > 0 {
				sp.LoadP95 = formatMSFloat(percentile(r.Buckets, rumBounds, 0.95), 1)
			}
		}
		posts = append(posts, sp)
	}
	out.Posts = posts
	if len(posts) > 5 {
		out.Top = append([]statsPost(nil), posts[:5]...)
	} else {
		out.Top = append([]statsPost(nil), posts...)
	}
	if len(out.Top) > 0 && out.Top[0].Views > 0 {
		maxViews := out.Top[0].Views
		for i := range out.Top {
			out.Top[i].Bar = int(out.Top[i].Views * 100 / maxViews)
		}
	}

	// Daily chart bars.
	maxN := int64(1)
	for _, d := range daily {
		if d.Views > maxN {
			maxN = d.Views
		}
	}
	for _, n := range uniques {
		if n > maxN {
			maxN = n
		}
	}
	step := 3.0
	out.ChartW = float64(days) * step
	labelEvery := max(1, days/6)
	for i := range days {
		day := now.AddDate(0, 0, -(days - 1 - i)).Format(time.DateOnly)
		d := byDay[day]
		u := uniques[day]
		bar := statsBar{
			Day: day, Views: d.Views, Uniques: u, Short: day[5:],
			Title: fmt.Sprintf("%s: %d / %d", day, d.Views, u),
			X:     float64(i) * step, VX: float64(i) * step, UX: float64(i)*step + 1.4,
			ShowLabel: i == 0 || i == days-1 || i%labelEvery == 0,
		}
		bar.VH = round2(40 * float64(d.Views) / float64(maxN))
		bar.VY = round2(40 - bar.VH)
		bar.UH = round2(40 * float64(u) / float64(maxN))
		bar.UY = round2(40 - bar.UH)
		out.Bars = append(out.Bars, bar)
	}

	// Sources and devices (all-time counters).
	out.Sources = sliceShare(sources)
	out.Devices = sliceShare(devices)
	out.ZeroQueries = zero

	// Server latency per route, merged over the window.
	type agg struct {
		n   int64
		sum float64
		b   []int64
	}
	byRoute := map[string]*agg{}
	for _, r := range httpRows {
		a := byRoute[r.Route]
		if a == nil {
			a = &agg{b: make([]int64, len(latencyBuckets))}
			byRoute[r.Route] = a
		}
		a.n += r.N
		a.sum += r.Sum
		for i, c := range r.Buckets {
			if i < len(a.b) {
				a.b[i] += c
			}
		}
	}
	routes := make([]statsRoute, 0, len(byRoute))
	for route, a := range byRoute {
		if a.n == 0 {
			continue
		}
		routes = append(routes, statsRoute{
			Route: route, N: a.n,
			Avg: formatMSFloat(a.sum/float64(a.n)*1000, 1),
			P95: formatMSFloat(percentile(a.b, latencyBuckets, 0.95)*1000, 1),
			P99: formatMSFloat(percentile(a.b, latencyBuckets, 0.99)*1000, 1),
		})
	}
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].N != routes[j].N {
			return routes[i].N > routes[j].N
		}
		return routes[i].Route < routes[j].Route
	})
	if len(routes) > 12 {
		routes = routes[:12]
	}
	out.Routes = routes
	return out, nil
}

// percentile estimates the p quantile from bucket counts with ascending upper bounds;
// the last bound is returned for the overflow tail.
func percentile(counts []int64, bounds []float64, p float64) float64 {
	var total int64
	for _, c := range counts {
		total += c
	}
	if total == 0 || len(bounds) == 0 {
		return 0
	}
	target := int64(math.Ceil(p * float64(total)))
	var cum int64
	for i, c := range counts {
		cum += c
		if cum >= target {
			if i >= len(bounds) {
				return bounds[len(bounds)-1]
			}
			return bounds[i]
		}
	}
	return bounds[len(bounds)-1]
}

// sliceShare converts label counts into rows with a percent of the total.
func sliceShare(counts []store.LabelCount) []statsSlice {
	var total int64
	for _, c := range counts {
		total += c.N
	}
	out := make([]statsSlice, 0, len(counts))
	for _, c := range counts {
		pct := 0
		if total > 0 {
			pct = int(c.N * 100 / total)
		}
		out = append(out, statsSlice{Label: c.Label, N: c.N, Pct: pct})
	}
	return out
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// formatSpan renders seconds as a short duration with units for the page language.
func formatSpan(sec int64, lang string) string {
	if sec < 0 {
		sec = 0
	}
	if lang == "ru" {
		switch {
		case sec < 60:
			return fmt.Sprintf("%d с", sec)
		case sec < 3600:
			if sec%60 == 0 {
				return fmt.Sprintf("%d мин", sec/60)
			}
			return fmt.Sprintf("%d мин %d с", sec/60, sec%60)
		default:
			if sec%3600 == 0 {
				return fmt.Sprintf("%d ч", sec/3600)
			}
			return fmt.Sprintf("%d ч %d мин", sec/3600, (sec%3600)/60)
		}
	}
	switch {
	case sec < 60:
		return fmt.Sprintf("%d s", sec)
	case sec < 3600:
		if sec%60 == 0 {
			return fmt.Sprintf("%d min", sec/60)
		}
		return fmt.Sprintf("%d min %d s", sec/60, sec%60)
	default:
		if sec%3600 == 0 {
			return fmt.Sprintf("%d h", sec/3600)
		}
		return fmt.Sprintf("%d h %d min", sec/3600, (sec%3600)/60)
	}
}

// formatMS renders a total of milliseconds over n samples as a rounded ms string.
func formatMS(sum, n int64) string {
	if n == 0 {
		return "—"
	}
	return fmt.Sprintf("%d", sum/n)
}

// formatMSFloat renders a millisecond value with one decimal, or "—" below zero.
func formatMSFloat(v float64, places int) string {
	if v <= 0 {
		return "—"
	}
	if places == 0 {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}
