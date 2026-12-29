package content

import (
	"strings"
	"testing"
	"time"
)

func TestResolveDate(t *testing.T) {
	tests := []struct {
		name, date, clock, tz string
		want                  time.Time
		warn                  bool
	}{
		{"date only", "2026-11-02", "", "", time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), false},
		{"date and time", "2026-11-02", "12:30", "", time.Date(2026, 11, 2, 12, 30, 0, 0, time.UTC), false},
		{"seconds", "2026-11-02", "12:30:45", "", time.Date(2026, 11, 2, 12, 30, 45, 0, time.UTC), false},
		{"iana zone", "2026-11-02", "12:00", "Europe/Moscow", time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC), false},
		{"offset zone", "2026-11-02", "12:00", "+03:00", time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC), false},
		{"rfc3339", "2026-11-02T12:00:00+03:00", "", "", time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC), false},
		{"legacy inline", "2026-11-03T20:59", "", "", time.Date(2026, 11, 3, 20, 59, 0, 0, time.UTC), true},
		{"legacy inline with zone", "2026-11-03T20:59", "", "Europe/Moscow", time.Date(2026, 11, 3, 17, 59, 0, 0, time.UTC), false},
	}
	for _, c := range tests {
		got, warn, err := resolveDate(c.date, c.clock, c.tz)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if !got.Equal(c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
		if (warn != "") != c.warn {
			t.Errorf("%s: warning = %q, want warning %v", c.name, warn, c.warn)
		}
	}
}

func TestResolveDateErrors(t *testing.T) {
	tests := []struct {
		name, date, clock, tz, want string
	}{
		{"bad date", "2026-02-31", "", "", "bad date"},
		{"bad time", "2026-11-02", "25:00", "", "bad time"},
		{"unknown timezone", "2026-11-02", "12:00", "Europe/Nowhere", "timezone"},
		{"inline time and time", "2026-11-02T12:00", "12:00", "", "inline time"},
	}
	for _, c := range tests {
		_, _, err := resolveDate(c.date, c.clock, c.tz)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}

func TestParseDateTime(t *testing.T) {
	r := NewRenderer("en")
	p, err := r.Parse("p.md", []byte("---\ntitle: T\ndate: 2026-11-02\ntime: 12:00\ntimezone: Europe/Moscow\nupdated: 2026-11-05\n---\nbody\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	if !p.Date.Equal(want) {
		t.Errorf("date = %v, want %v", p.Date, want)
	}
	if wantUpd := time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC); !p.Updated.Equal(wantUpd) {
		t.Errorf("updated = %v, want %v", p.Updated, wantUpd)
	}
	if len(p.Warnings) != 0 {
		t.Errorf("warnings = %q", p.Warnings)
	}

	// Legacy inline dates keep their UTC instant and warn once; updated does not warn.
	p, err = r.Parse("p.md", []byte("---\ntitle: T\ndate: 2026-11-03T20:59\nupdated: 2026-11-05T20:59\n---\nbody\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 11, 3, 20, 59, 0, 0, time.UTC); !p.Date.Equal(want) {
		t.Errorf("legacy date = %v, want %v", p.Date, want)
	}
	if want := time.Date(2026, 11, 5, 20, 59, 0, 0, time.UTC); !p.Updated.Equal(want) {
		t.Errorf("legacy updated = %v, want %v", p.Updated, want)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "UTC") {
		t.Errorf("warnings = %q", p.Warnings)
	}

	// Future dates are valid.
	if _, err := r.Parse("p.md", []byte("---\ntitle: T\ndate: 2999-01-01\n---\nbody\n")); err != nil {
		t.Errorf("future date: %v", err)
	}

	// Draft without date parses with a zero Date; a post without date fails.
	p, err = r.Parse("d.md", []byte("---\ntitle: T\ndraft: true\n---\nbody\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !p.Date.IsZero() || !p.Draft {
		t.Errorf("draft = %+v", p)
	}
	if _, err := r.Parse("p.md", []byte("---\ntitle: T\n---\nbody\n")); err == nil || err.Error() != "missing date" {
		t.Errorf("missing date err = %v", err)
	}
	for name, src := range map[string]string{
		"bad date":         "---\ntitle: T\ndate: 2026-02-31\n---\n",
		"bad time":         "---\ntitle: T\ndate: 2026-11-02\ntime: 25:00\n---\n",
		"unknown timezone": "---\ntitle: T\ndate: 2026-11-02\ntimezone: Europe/Nowhere\n---\n",
		"inline and time":  "---\ntitle: T\ndate: 2026-11-02T12:00\ntime: 12:00\n---\n",
	} {
		if _, err := r.Parse("p.md", []byte(src)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestCompose(t *testing.T) {
	r := NewRenderer("en")
	src := Source{
		Title: "Leaving Ghost", Description: "Why", Date: "2026-11-02", Time: "12:00",
		Timezone: "Europe/Moscow", Tags: []string{"go", "selfhost"},
		Cover: "assets/covers/ghost.webp", Lang: "ru",
	}
	body := "Hello **world**\n\n---\ntitle: not frontmatter\ndate: 1999-01-01\n"
	out, err := Compose(src, body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(out), "---\n") {
		t.Errorf("first line is not ---:\n%s", out)
	}
	order := []string{"title:", "description:", "date:", "time:", "timezone:", "tags:", "cover:", "lang:"}
	last := -1
	for _, key := range order {
		i := strings.Index(string(out), "\n"+key)
		if i <= last {
			t.Errorf("field %s missing or out of order:\n%s", key, out)
		}
		last = i
	}
	if strings.Contains(string(out), "draft:") {
		t.Errorf("draft: false must be omitted:\n%s", out)
	}
	if !strings.HasSuffix(string(out), "---\n\n"+body) {
		t.Errorf("body changed:\n%s", out)
	}
	p, err := r.Parse("p.md", out)
	if err != nil {
		t.Fatal(err)
	}
	wantDate := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	if p.Title != src.Title || p.Description != src.Description || !p.Date.Equal(wantDate) ||
		strings.Join(p.Tags, ",") != "go,selfhost" || p.Cover != src.Cover || p.Lang != src.Lang || p.Draft {
		t.Errorf("round trip = %+v", p)
	}
	if len(p.Warnings) != 0 {
		t.Errorf("warnings = %q", p.Warnings)
	}
	if !strings.Contains(string(p.HTML), "<strong>world</strong>") || !strings.Contains(p.Text, "title: not frontmatter") {
		t.Errorf("body rendered wrong: %s", p.HTML)
	}

	// Draft with an empty date round trips, with no date field written.
	draft := Source{Title: "Draft", Draft: true}
	out, err = Compose(draft, "no newline")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "date:") || !strings.Contains(string(out), "draft: true") {
		t.Errorf("draft frontmatter:\n%s", out)
	}
	if !strings.HasSuffix(string(out), "no newline\n") {
		t.Errorf("body trailing newline:\n%s", out)
	}
	p, err = r.Parse("d.md", out)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Draft" || !p.Draft || !p.Date.IsZero() {
		t.Errorf("draft round trip = %+v", p)
	}
	if p.Text != "no newline" {
		t.Errorf("draft text = %q", p.Text)
	}
}
