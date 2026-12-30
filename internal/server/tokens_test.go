package server

import (
	"fmt"
	"io/fs"
	"maps"
	"math"
	"regexp"
	"strings"
	"testing"
)

type rgba struct{ r, g, b, a float64 }

func parseColor(t *testing.T, s string) rgba {
	t.Helper()
	var c rgba
	if strings.HasPrefix(s, "rgba(") {
		if _, err := fmt.Sscanf(s, "rgba(%f,%f,%f,%f)", &c.r, &c.g, &c.b, &c.a); err != nil {
			t.Fatalf("color %q: %v", s, err)
		}
		return c
	}
	var r, g, b int
	if _, err := fmt.Sscanf(s, "#%02x%02x%02x", &r, &g, &b); err != nil {
		t.Fatalf("color %q: %v", s, err)
	}
	return rgba{float64(r), float64(g), float64(b), 1}
}

// over composes c on an opaque background.
func (c rgba) over(bg rgba) rgba {
	mix := func(f, b float64) float64 { return f*c.a + b*(1-c.a) }
	return rgba{mix(c.r, bg.r), mix(c.g, bg.g), mix(c.b, bg.b), 1}
}

// contrast is the WCAG 2 contrast ratio.
func contrast(a, b rgba) float64 {
	lum := func(c rgba) float64 {
		ch := func(x float64) float64 {
			x /= 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*ch(c.r) + 0.7152*ch(c.g) + 0.0722*ch(c.b)
	}
	la, lb := lum(a), lum(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// themeTokens reads the color tokens of one CSS block in style.css.
func themeTokens(t *testing.T, css, selector string) map[string]string {
	t.Helper()
	_, rest, ok := strings.Cut(css, selector+" {")
	if !ok {
		t.Fatalf("no block %q", selector)
	}
	block, _, _ := strings.Cut(rest, "}")
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`(--[a-z-]+):\s*((?:#|rgba)[^;]+);`).FindAllStringSubmatch(block, -1) {
		out[m[1]] = m[2]
	}
	return out
}

// checkTokens holds the accent pairs of a token block to 4.5:1.
func checkTokens(t *testing.T, name string, tok map[string]string) {
	t.Helper()
	col := func(k string) rgba { return parseColor(t, tok[k]) }
	soft := col("--uv-soft")
	pairs := []struct {
		fg, bg string
		on     rgba
	}{
		{"--text", "--bg", col("--bg")},
		{"--text", "--raise", col("--raise")},
		{"--muted", "--bg", col("--bg")},
		{"--muted", "--raise", col("--raise")},
		{"--uv", "--bg", col("--bg")},
		{"--uv", "--raise", col("--raise")},
		{"--ember", "--bg", col("--bg")},
		{"--ember", "--raise", col("--raise")},
		{"--text", "--uv-soft on --bg", soft.over(col("--bg"))},
		{"--text", "--uv-soft on --raise", soft.over(col("--raise"))},
		// The phone featured card and callouts put --uv text on --uv-soft.
		{"--uv", "--uv-soft on --bg", soft.over(col("--bg"))},
		{"--ember", "--uv-soft on --bg", soft.over(col("--bg"))},
	}
	for _, p := range pairs {
		if r := contrast(col(p.fg), p.on); r < 4.5 {
			t.Errorf("%s: %s on %s = %.2f, want at least 4.5", name, p.fg, p.bg, r)
		}
	}
}

func TestTokenContrast(t *testing.T) {
	b, err := styleCSS()
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	base := map[string]map[string]string{"light": themeTokens(t, css, ":root"), "dark": themeTokens(t, css, `:root[data-theme="dark"]`)}
	// The dark theme is written twice: for the cookie and for the system setting.
	if sys := themeTokens(t, css, `:root:not([data-theme="light"])`); !maps.Equal(base["dark"], sys) {
		t.Errorf("dark tokens differ: %v and %v", base["dark"], sys)
	}
	for name, tok := range base {
		if len(tok) != 9 {
			t.Errorf("%s: %d color tokens, want 9: %v", name, len(tok), tok)
		}
		checkTokens(t, name, tok)
		for _, on := range []string{"--bg", "--raise"} {
			if r := contrast(parseColor(t, tok["--line-control"]), parseColor(t, tok[on])); r < 3 {
				t.Errorf("%s: --line-control on %s = %.2f, want at least 3", name, on, r)
			}
		}
	}
	// Every site color is a full accent set in both themes and holds the same pairs.
	for _, accent := range []string{"orange", "blue", "purple"} {
		light := themeTokens(t, css, `:root[data-accent="`+accent+`"]`)
		dark := themeTokens(t, css, `:root[data-accent="`+accent+`"][data-theme="dark"]`)
		if sys := themeTokens(t, css, `:root[data-accent="`+accent+`"]:not([data-theme="light"])`); !maps.Equal(dark, sys) {
			t.Errorf("%s: dark accent tokens differ: %v and %v", accent, dark, sys)
		}
		for name, tok := range map[string]map[string]string{"light": light, "dark": dark} {
			if len(tok) != 3 {
				t.Errorf("%s/%s: %d accent tokens, want 3: %v", accent, name, len(tok), tok)
				continue
			}
			merged := maps.Clone(base[name])
			for k, v := range tok {
				merged[k] = v
			}
			checkTokens(t, accent+"/"+name, merged)
		}
	}
	if r := contrast(rgba{0, 0, 0, 1}, rgba{255, 255, 255, 1}); math.Abs(r-21) > 0.01 {
		t.Errorf("black on white = %.2f, want 21", r)
	}
}

func TestModalScrollContained(t *testing.T) {
	b, err := styleCSS()
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	for _, want := range []string{
		"dialog:modal { overscroll-behavior: contain; }",
		"dialog::backdrop { overflow: hidden; overscroll-behavior: contain; }",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(css, "html:has(.toc-sheet[open])") {
		t.Error("the page is locked through html overflow instead of dialog scroll containment")
	}
}

func TestCSSFontsExist(t *testing.T) {
	b, err := styleCSS()
	if err != nil {
		t.Fatal(err)
	}
	urls := regexp.MustCompile(`url\((fonts/[^)]+)\)`).FindAllSubmatch(b, -1)
	if len(urls) != 4 {
		t.Errorf("%d font files in style.css, want 4", len(urls))
	}
	for _, u := range urls {
		if _, err := fs.Stat(webFS, "web/static/"+string(u[1])); err != nil {
			t.Errorf("style.css refers to a missing file: %v", err)
		}
	}
}

// SPEC → Motion: everything is inside the reduced-motion query.
func TestMotionGated(t *testing.T) {
	b, err := styleCSS()
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	const open = "@media (prefers-reduced-motion: no-preference) {"
	if strings.Count(css, open) != 1 {
		t.Fatalf("want one motion block, got %d", strings.Count(css, open))
	}
	start := strings.Index(css, open)
	end, depth := start+len(open), 1
	for ; depth > 0; end++ {
		switch css[end] {
		case '{':
			depth++
		case '}':
			depth--
		}
	}
	block, rest := css[start:end], css[:start]+css[end:]
	// Three exceptions that must also run under reduced motion: the theme wave, the
	// hover/press feedback on controls, and page transitions with the scroll reveal.
	for _, pair := range [][2]string{
		{"/* Theme wave:", "/* End theme wave. */"},
		{"/* Interactions:", "/* End interactions. */"},
		{"/* Contents tree:", "/* End contents tree. */"},
		{"/* Page motion:", "/* End page motion. */"},
		{"/* Border glow:", "/* End border glow. */"},
		{"/* Select:", "/* End select. */"},
	} {
		if a := strings.Index(rest, pair[0]); a >= 0 {
			if b := strings.Index(rest[a:], pair[1]); b >= 0 {
				rest = rest[:a] + rest[a+b+len(pair[1]):]
			}
		}
	}
	for _, word := range []string{"animation", "transition", "@keyframes", " scroll-behavior:"} {
		if strings.Contains(rest, word) {
			t.Errorf("%s outside the motion block", word)
		}
		if !strings.Contains(block, word) {
			t.Errorf("%s missing from the motion block", word)
		}
	}
	// Timings from the SPEC.
	for _, want := range []string{"160ms var(--ease-out)", "120ms var(--ease-out)", "scale(0.98)", "transition-behavior: allow-discrete", "animation-timeline: scroll(root)", "@supports (animation-timeline: scroll())"} {
		if !strings.Contains(block, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, want := range []string{"page-in 500ms cubic-bezier(0.215, 0.61, 0.355, 1)", "translateY(100px)", ".rv .in", ".rv .home-main > *"} {
		if !strings.Contains(css, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(css, "@view-transition") {
		t.Error("the cross-document view transition is gone; content reveal replaced it")
	}
}
