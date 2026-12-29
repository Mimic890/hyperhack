// Package content parses posts (frontmatter + Markdown) and holds the post index.
package content

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // IANA zones in the distroless image

	"go.yaml.in/yaml/v3"
	"golang.org/x/net/html"
)

// TOCItem is one heading in the table of contents.
type TOCItem struct {
	Level     int // 2 to 4
	ID, Title string
}

// Post is one published or draft post.
type Post struct {
	Key         string // vault key of the .md file
	Slug        string
	Title       string
	Description string
	Date        time.Time
	Updated     time.Time // zero if not set
	Tags        []string  // lower case, unique
	Cover       string    // key inside assets/, empty if not set
	CoverW      int       // cover size in pixels, 0 if unknown
	CoverH      int
	Lang        string
	Draft       bool
	Words       int           // body word count, for reading time
	HTML        template.HTML // sanitized
	TOC         []TOCItem     // h2-h4 of HTML
	Text        string        // plain text of HTML, for search
	Diagrams    bool          // has ```mermaid blocks: the page loads the diagram scripts
	Source      []byte        // the raw .md file, served at /posts/<slug>.md
	Outbound    []string      // hosts of external links: the only allowed outbound-click labels
	Theme       Theme         // colors of this post over the site theme
	Warnings    []string      // ignored frontmatter fields, for WARN logs
}

const maxFrontmatter = 64 << 10

var (
	slugRe = regexp.MustCompile(`^[a-z0-9-]{1,100}$`)
	langRe = regexp.MustCompile(`^[a-z]{2}$`)
	// Obsidian tag characters: letters, digits, - _ /.
	tagRe = regexp.MustCompile(`^[\p{L}\p{N}_/-]{1,50}$`)
)

type frontmatter struct {
	Title       string     `yaml:"title"`
	Description string     `yaml:"description"`
	Date        string     `yaml:"date"`
	Time        string     `yaml:"time"`
	Timezone    string     `yaml:"timezone"`
	Updated     string     `yaml:"updated"`
	Tags        stringList `yaml:"tags"`
	Cover       string     `yaml:"cover"`
	Slug        string     `yaml:"slug"`
	Lang        string     `yaml:"lang"`
	Draft       bool       `yaml:"draft"`
	Theme       yaml.Node  `yaml:"theme"`
}

// stringList accepts a YAML list or a single string.
type stringList []string

func (l *stringList) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*l = []string{n.Value}
		return nil
	}
	var s []string
	if err := n.Decode(&s); err != nil {
		return err
	}
	*l = s
	return nil
}

// Parse reads frontmatter and renders the body. The error says why a post is skipped.
func (r *Renderer) Parse(key string, src []byte) (*Post, error) {
	fm, body, err := splitFrontmatter(src)
	if err != nil {
		return nil, err
	}
	var f frontmatter
	if err := yaml.Unmarshal(fm, &f); err != nil {
		return nil, fmt.Errorf("invalid YAML: %w", err)
	}
	p := &Post{
		Key:         key,
		Title:       strings.TrimSpace(f.Title),
		Description: strings.TrimSpace(f.Description),
		Lang:        r.defaultLang,
		Draft:       f.Draft,
	}
	if p.Title == "" {
		return nil, errors.New("missing title")
	}
	if f.Date == "" {
		if !p.Draft {
			return nil, errors.New("missing date")
		}
	} else {
		var warn string
		if p.Date, warn, err = resolveDate(f.Date, f.Time, f.Timezone); err != nil {
			return nil, fmt.Errorf("date: %w", err)
		}
		if warn != "" {
			p.Warnings = append(p.Warnings, warn)
		}
	}
	if f.Updated != "" {
		if p.Updated, _, err = resolveDate(f.Updated, f.Time, f.Timezone); err != nil {
			return nil, fmt.Errorf("updated: %w", err)
		}
	}
	if p.Tags, err = cleanTags(f.Tags); err != nil {
		return nil, err
	}
	if f.Cover != "" {
		c := strings.TrimPrefix(f.Cover, "/")
		if k, err := Classify(c); err != nil || k != KindAsset {
			return nil, errors.New("cover must be a file inside assets/")
		}
		p.Cover = c
		if r.ImageSize != nil {
			p.CoverW, p.CoverH = r.ImageSize(c)
		}
	}
	if f.Lang != "" {
		if !langRe.MatchString(f.Lang) {
			return nil, errors.New("lang must be a two-letter ISO 639-1 code")
		}
		p.Lang = f.Lang
	}
	switch {
	case f.Slug != "":
		if !slugRe.MatchString(f.Slug) {
			return nil, errors.New("slug must match ^[a-z0-9-]{1,100}$")
		}
		p.Slug = f.Slug
	default:
		base := path.Base(key)
		if p.Slug = Slugify(strings.TrimSuffix(base, path.Ext(base))); p.Slug == "" {
			return nil, errors.New("no slug: set slug in frontmatter")
		}
	}
	if f.Theme.Kind != 0 {
		var w []string
		p.Theme, w = parseTheme(&f.Theme)
		p.Warnings = append(p.Warnings, w...)
	}
	p.Words = len(bytes.Fields(body))
	if p.HTML, err = r.render(body, p.Lang); err != nil {
		return nil, fmt.Errorf("render: %w", err)
	}
	p.TOC = tableOfContents(string(p.HTML))
	p.Text = plainText(string(p.HTML))
	p.Outbound = outboundHosts(string(p.HTML))
	p.Diagrams = strings.Contains(string(p.HTML), `data-lang="mermaid"`)
	p.Source = src
	return p, nil
}

const maxTags = 20

// cleanTags lowercases tags and drops duplicates. A tag outside the Obsidian rules is an error.
func cleanTags(in []string) ([]string, error) {
	var out []string
	for _, t := range in {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || slices.Contains(out, t) {
			continue
		}
		if !tagRe.MatchString(t) {
			return nil, fmt.Errorf("tag %q: use 1-50 letters, digits, - _ or /", t)
		}
		out = append(out, t)
	}
	if len(out) > maxTags {
		return nil, fmt.Errorf("more than %d tags", maxTags)
	}
	return out, nil
}

// maxOutbound bounds the outbound-click labels per post.
const maxOutbound = 100

// outboundHosts lists the lower-case hosts of http(s) links in s, unique, in order.
func outboundHosts(s string) []string {
	var hosts []string
	z := html.NewTokenizer(strings.NewReader(s))
	for len(hosts) < maxOutbound {
		switch z.Next() {
		case html.ErrorToken:
			return hosts
		case html.StartTagToken:
			if name, attr := z.TagName(); string(name) != "a" || !attr {
				continue
			}
			for {
				k, v, more := z.TagAttr()
				if string(k) == "href" {
					if u, err := url.Parse(string(v)); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" {
						if h := strings.ToLower(u.Hostname()); !slices.Contains(hosts, h) {
							hosts = append(hosts, h)
						}
					}
				}
				if !more {
					break
				}
			}
		}
	}
	return hosts
}

// plainText returns the text nodes of s, separated by spaces.
func plainText(s string) string {
	var b strings.Builder
	// Inside a formula only its TeX source counts: the MathML is one tag per symbol.
	inMath, inTeX := false, false
	z := html.NewTokenizer(strings.NewReader(s))
	for {
		switch tt := z.Next(); tt {
		case html.ErrorToken:
			return strings.Join(strings.Fields(b.String()), " ")
		case html.TextToken:
			if !inMath || inTeX {
				b.Write(z.Text())
			}
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "math":
				inMath = tt == html.StartTagToken
			case "annotation":
				inTeX = tt == html.StartTagToken
			}
			if !inlineTags[string(name)] {
				b.WriteByte(' ') // block boundary: keep words apart
			}
		}
	}
}

// tableOfContents lists the h2-h4 of rendered post HTML. Headings without text are left out.
func tableOfContents(s string) []TOCItem {
	var toc []TOCItem
	var open string
	var item TOCItem
	var title strings.Builder
	z := html.NewTokenizer(strings.NewReader(s))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return toc
		case html.TextToken:
			if open != "" {
				title.Write(z.Text())
			}
		case html.StartTagToken:
			tok := z.Token()
			if tok.Data != "h2" && tok.Data != "h3" && tok.Data != "h4" {
				continue
			}
			open, item = tok.Data, TOCItem{Level: int(tok.Data[1] - '0')}
			title.Reset()
			for _, a := range tok.Attr {
				if a.Key == "id" {
					item.ID = a.Val
				}
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); open != "" && string(name) == open {
				open = ""
				item.Title = strings.Join(strings.Fields(title.String()), " ")
				if item.ID != "" && item.Title != "" {
					toc = append(toc, item)
				}
			}
		}
	}
}

// inlineTags do not split words: "<b>x</b>." stays "x.".
var inlineTags = map[string]bool{"a": true, "b": true, "code": true, "del": true, "em": true, "i": true, "mark": true, "s": true, "span": true, "strong": true, "sub": true, "sup": true}

// splitFrontmatter cuts the YAML block between the leading "---" lines.
func splitFrontmatter(src []byte) (fm, body []byte, err error) {
	src = bytes.TrimPrefix(src, []byte("\ufeff"))
	first, rest, _ := bytes.Cut(src, []byte("\n"))
	if !isFence(first) {
		return nil, nil, errors.New("no frontmatter")
	}
	for off := 0; off <= maxFrontmatter; {
		line, next, found := bytes.Cut(rest[off:], []byte("\n"))
		if isFence(line) {
			return rest[:off], next, nil
		}
		if !found {
			return nil, nil, errors.New("frontmatter not closed")
		}
		off += len(line) + 1
	}
	return nil, nil, fmt.Errorf("frontmatter larger than %d bytes", maxFrontmatter)
}

func isFence(line []byte) bool { return string(bytes.TrimRight(line, " \t\r")) == "---" }

// resolveDate parses date with optional time and timezone fields. A legacy
// inline time without timezone is UTC and returns a warning.
func resolveDate(date, clock, tz string) (time.Time, string, error) {
	if strings.Contains(date, "T") {
		if clock != "" {
			return time.Time{}, "", errors.New("date has an inline time and time is set")
		}
		if t, err := time.Parse(time.RFC3339, date); err == nil {
			return t, "", nil
		}
		loc, err := loadLocation(tz)
		if err != nil {
			return time.Time{}, "", err
		}
		for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05"} {
			if t, err := time.ParseInLocation(layout, date, loc); err == nil {
				warn := ""
				if tz == "" {
					warn = "date has an inline time without timezone, treated as UTC"
				}
				return t, warn, nil
			}
		}
		return time.Time{}, "", fmt.Errorf("bad date %q: want YYYY-MM-DDTHH:MM or RFC3339", date)
	}
	day, err := time.Parse("2006-01-02", date)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("bad date %q: want YYYY-MM-DD", date)
	}
	hour, min, sec := 0, 0, 0
	if clock != "" {
		for _, layout := range []string{"15:04", "15:04:05"} {
			if t, err := time.Parse(layout, clock); err == nil {
				hour, min, sec = t.Hour(), t.Minute(), t.Second()
				clock = ""
				break
			}
		}
		if clock != "" {
			return time.Time{}, "", fmt.Errorf("bad time %q: want HH:MM or HH:MM:SS", clock)
		}
	}
	loc, err := loadLocation(tz)
	if err != nil {
		return time.Time{}, "", err
	}
	return time.Date(day.Year(), day.Month(), day.Day(), hour, min, sec, 0, loc), "", nil
}

func loadLocation(tz string) (*time.Location, error) {
	if tz == "" {
		return time.UTC, nil
	}
	if t, err := time.Parse("-07:00", tz); err == nil {
		_, off := t.Zone()
		return time.FixedZone(tz, off), nil
	}
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc, nil
	}
	return nil, fmt.Errorf("unknown timezone %q", tz)
}

// translit maps Russian letters to Latin. An empty value drops the letter.
var translit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "yo", 'ж': "zh",
	'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o",
	'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts",
	'ч': "ch", 'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu",
	'я': "ya",
}

// Slugify lowercases and transliterates s; other characters become single dashes.
// The result matches ^[a-z0-9-]{0,100}$ and may be empty.
func Slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		var t string
		if 'a' <= r && r <= 'z' || '0' <= r && r <= '9' {
			t = string(r)
		} else if tr, ok := translit[r]; ok {
			t = tr
		} else {
			dash = b.Len() > 0
			continue
		}
		if t == "" {
			continue
		}
		if dash {
			b.WriteByte('-')
			dash = false
		}
		b.WriteString(t)
	}
	out := b.String()
	if len(out) > 100 {
		out = strings.TrimRight(out[:100], "-")
	}
	return out
}
