package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
)

// Uniques is the daily visitor counter: one per visitor per day across the site.
// It is not a per-post metric and lives only in daily_uniques.
const Uniques = "uniques"

// RUMBounds are the millisecond upper bounds of the RUM histogram buckets;
// the last bucket takes the overflow.
var RUMBounds = []int{100, 200, 300, 500, 800, 1200, 2000, 3000, 5000, 8000, 15000}

// RUMValue is one browser timing report of a post page, milliseconds; 0 = not reported.
type RUMValue struct {
	TTFB, LCP, Load int
}

// RUM metric names in the rum table.
const (
	RUMTTFB = "ttfb"
	RUMLCP  = "lcp"
	RUMLoad = "load"
)

// encodeBuckets joins bucket counts as a compact comma separated list.
func encodeBuckets(b []int64) string {
	parts := make([]string, len(b))
	for i, n := range b {
		parts[i] = strconv.FormatInt(n, 10)
	}
	return strings.Join(parts, ",")
}

// decodeBuckets parses a stored bucket list; a broken value reads as empty.
func decodeBuckets(s string) []int64 {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]int64, len(parts))
	for i, p := range parts {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return nil
		}
		out[i] = n
	}
	return out
}

// bucketFor returns the histogram index of v; the last index takes the overflow.
func bucketFor(v int, bounds []int) int {
	for i, b := range bounds {
		if v <= b {
			return i
		}
	}
	return len(bounds) - 1
}

// DayStat is one line of the daily chart: sums across all posts for one day.
type DayStat struct {
	Day      string
	Views    int64
	Reads    int64
	ReadSecs int64
	Finished int64
	Likes    int64
}

// DailyRange returns per-day totals for day in [from, to], oldest first.
func (s *Store) DailyRange(ctx context.Context, from, to string) ([]DayStat, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT day, SUM(views), SUM(reads), SUM(read_s), SUM(finished), SUM(likes)
		FROM daily_stats WHERE day >= ? AND day <= ? GROUP BY day ORDER BY day`, from, to)
	if err != nil {
		return nil, s.fail("read daily stats", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DayStat
	for rows.Next() {
		var d DayStat
		if err := rows.Scan(&d.Day, &d.Views, &d.Reads, &d.ReadSecs, &d.Finished, &d.Likes); err != nil {
			return nil, s.fail("read daily stats", err)
		}
		out = append(out, d)
	}
	return out, s.fail("read daily stats", rows.Err())
}

// UniquesRange returns the daily unique visitor counts in [from, to], keyed by day.
func (s *Store) UniquesRange(ctx context.Context, from, to string) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT day, n FROM daily_uniques WHERE day >= ? AND day <= ?`, from, to)
	if err != nil {
		return nil, s.fail("read uniques", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
	for rows.Next() {
		var day string
		var n int64
		if err := rows.Scan(&day, &n); err != nil {
			return nil, s.fail("read uniques", err)
		}
		out[day] = n
	}
	return out, s.fail("read uniques", rows.Err())
}

// PostStat is the window total of one post.
type PostStat struct {
	Slug     string
	Views    int64
	Reads    int64
	ReadSecs int64
	Finished int64
	Likes    int64
}

// PostStats returns window totals per post for day in [from, to], most viewed first.
func (s *Store) PostStats(ctx context.Context, from, to string) ([]PostStat, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT slug, SUM(views), SUM(reads), SUM(read_s), SUM(finished), SUM(likes)
		FROM daily_stats WHERE day >= ? AND day <= ? GROUP BY slug ORDER BY SUM(views) DESC, slug`, from, to)
	if err != nil {
		return nil, s.fail("read post stats", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PostStat
	for rows.Next() {
		var p PostStat
		if err := rows.Scan(&p.Slug, &p.Views, &p.Reads, &p.ReadSecs, &p.Finished, &p.Likes); err != nil {
			return nil, s.fail("read post stats", err)
		}
		out = append(out, p)
	}
	return out, s.fail("read post stats", rows.Err())
}

// LabelCount is one label total of a counter metric.
type LabelCount struct {
	Label string
	N     int64
}

// CounterByLabel sums one counter metric across all posts by label, biggest first.
func (s *Store) CounterByLabel(ctx context.Context, metric string) ([]LabelCount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT label, SUM(n) FROM counters WHERE metric = ? GROUP BY label ORDER BY SUM(n) DESC, label`, metric)
	if err != nil {
		return nil, s.fail("read counters by label", err)
	}
	defer func() { _ = rows.Close() }()
	var out []LabelCount
	for rows.Next() {
		var lc LabelCount
		if err := rows.Scan(&lc.Label, &lc.N); err != nil {
			return nil, s.fail("read counters by label", err)
		}
		out = append(out, lc)
	}
	return out, s.fail("read counters by label", rows.Err())
}

// AddRUM stores one page timing report as three metric rows in one transaction.
func (s *Store) AddRUM(ctx context.Context, day, slug string, v RUMValue) error {
	items := []struct {
		metric string
		ms     int
	}{{RUMTTFB, v.TTFB}, {RUMLCP, v.LCP}, {RUMLoad, v.Load}}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, it := range items {
			if it.ms <= 0 {
				continue
			}
			var n, sum int64
			buckets := make([]int64, len(RUMBounds))
			var old string
			err := tx.QueryRowContext(ctx, `SELECT n, sum, buckets FROM rum WHERE day = ? AND slug = ? AND metric = ?`,
				day, slug, it.metric).Scan(&n, &sum, &old)
			switch {
			case err == nil:
				if prev := decodeBuckets(old); len(prev) == len(RUMBounds) {
					buckets = prev
				}
				buckets[bucketFor(it.ms, RUMBounds)]++
				if _, err := tx.ExecContext(ctx, `UPDATE rum SET n = ?, sum = ?, buckets = ? WHERE day = ? AND slug = ? AND metric = ?`,
					n+1, sum+int64(it.ms), encodeBuckets(buckets), day, slug, it.metric); err != nil {
					return err
				}
			case err == sql.ErrNoRows:
				buckets[bucketFor(it.ms, RUMBounds)] = 1
				if _, err := tx.ExecContext(ctx, `INSERT INTO rum (day, slug, metric, n, sum, buckets) VALUES (?, ?, ?, 1, ?, ?)`,
					day, slug, it.metric, it.ms, encodeBuckets(buckets)); err != nil {
					return err
				}
			default:
				return err
			}
		}
		return nil
	})
	return s.fail("add rum", err)
}

// RUMRow is merged histogram data of one (slug, metric) over a window.
type RUMRow struct {
	Slug    string
	Metric  string
	N       int64
	Sum     int64
	Buckets []int64
}

// RUMRows returns histogram rows for day in [from, to], merged across days per slug and metric.
func (s *Store) RUMRows(ctx context.Context, from, to string) ([]RUMRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT slug, metric, n, sum, buckets FROM rum WHERE day >= ? AND day <= ?`, from, to)
	if err != nil {
		return nil, s.fail("read rum", err)
	}
	defer func() { _ = rows.Close() }()
	type key struct{ slug, metric string }
	byKey := map[key]*RUMRow{}
	var keys []key
	for rows.Next() {
		var slug, metric, buckets string
		var n, sum int64
		if err := rows.Scan(&slug, &metric, &n, &sum, &buckets); err != nil {
			return nil, s.fail("read rum", err)
		}
		k := key{slug, metric}
		cur := byKey[k]
		if cur == nil {
			cur = &RUMRow{Slug: slug, Metric: metric, Buckets: make([]int64, len(RUMBounds))}
			byKey[k] = cur
			keys = append(keys, k)
		}
		cur.N += n
		cur.Sum += sum
		bs := decodeBuckets(buckets)
		for i := 0; i < len(bs) && i < len(cur.Buckets); i++ {
			cur.Buckets[i] += bs[i]
		}
	}
	if err := rows.Err(); err != nil {
		return nil, s.fail("read rum", err)
	}
	out := make([]RUMRow, 0, len(keys))
	for _, k := range keys {
		out = append(out, *byKey[k])
	}
	return out, s.fail("read rum", nil)
}

// HTTPDelta is a batch of server request latencies for one route since the last flush.
type HTTPDelta struct {
	Route   string
	N       int64
	Sum     float64 // seconds
	Buckets []int64 // per bucket, the caller's histogram bounds
}

// HTTPRow is merged server latency data of one route over a window.
type HTTPRow struct {
	Route   string
	N       int64
	Sum     float64
	Buckets []int64
}

// AddHTTP merges per-route latency batches into the daily table for day.
func (s *Store) AddHTTP(ctx context.Context, day string, deltas []HTTPDelta) error {
	if len(deltas) == 0 {
		return nil
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, d := range deltas {
			if d.Route == "" || d.N == 0 {
				continue
			}
			var oldN int64
			var oldSum float64
			var oldBuckets string
			err := tx.QueryRowContext(ctx, `SELECT n, sum, buckets FROM http_daily WHERE day = ? AND route = ?`, day, d.Route).
				Scan(&oldN, &oldSum, &oldBuckets)
			switch {
			case err == nil:
				buckets := append([]int64(nil), d.Buckets...)
				if prev := decodeBuckets(oldBuckets); len(prev) == len(buckets) {
					for i := range buckets {
						buckets[i] += prev[i]
					}
				}
				if _, err := tx.ExecContext(ctx, `UPDATE http_daily SET n = ?, sum = ?, buckets = ? WHERE day = ? AND route = ?`,
					oldN+d.N, oldSum+d.Sum, encodeBuckets(buckets), day, d.Route); err != nil {
					return err
				}
			case err == sql.ErrNoRows:
				if _, err := tx.ExecContext(ctx, `INSERT INTO http_daily (day, route, n, sum, buckets) VALUES (?, ?, ?, ?, ?)`,
					day, d.Route, d.N, d.Sum, encodeBuckets(d.Buckets)); err != nil {
					return err
				}
			default:
				return err
			}
		}
		return nil
	})
	return s.fail("add http latency", err)
}

// HTTPRows returns per-route latency rows for day in [from, to], merged across days.
func (s *Store) HTTPRows(ctx context.Context, from, to string) ([]HTTPRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT route, n, sum, buckets FROM http_daily WHERE day >= ? AND day <= ?`, from, to)
	if err != nil {
		return nil, s.fail("read http latency", err)
	}
	defer func() { _ = rows.Close() }()
	byRoute := map[string]*HTTPRow{}
	var order []string
	for rows.Next() {
		var route, buckets string
		var n int64
		var sum float64
		if err := rows.Scan(&route, &n, &sum, &buckets); err != nil {
			return nil, s.fail("read http latency", err)
		}
		cur := byRoute[route]
		if cur == nil {
			cur = &HTTPRow{Route: route}
			byRoute[route] = cur
			order = append(order, route)
		}
		cur.N += n
		cur.Sum += sum
		bs := decodeBuckets(buckets)
		if len(bs) > len(cur.Buckets) {
			cur.Buckets = append(cur.Buckets, make([]int64, len(bs)-len(cur.Buckets))...)
		}
		for i, b := range bs {
			cur.Buckets[i] += b
		}
	}
	if err := rows.Err(); err != nil {
		return nil, s.fail("read http latency", err)
	}
	out := make([]HTTPRow, 0, len(order))
	for _, route := range order {
		out = append(out, *byRoute[route])
	}
	return out, s.fail("read http latency", nil)
}
