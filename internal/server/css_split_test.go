package server

import (
	"regexp"
	"strings"
	"testing"
)

// TestStyleSources checks that the stylesheet is split into small files, each is
// structurally balanced, the old single style.css is gone, and the concatenation
// minifies to valid CSS.
func TestStyleSources(t *testing.T) {
	if _, err := webFS.ReadFile("web/static/style.css"); err == nil {
		t.Error("web/static/style.css is still embedded; the source is web/static/css/*.css")
	}
	css, err := styleCSS()
	if err != nil {
		t.Fatal(err)
	}
	if len(css) == 0 {
		t.Fatal("styleCSS returned no CSS")
	}
	for _, name := range cssSources {
		b, err := webFS.ReadFile("web/static/css/" + name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if n := strings.Count(string(b), "\n"); n < 100 || n > 400 {
			t.Errorf("%s: %d lines, want 100..400", name, n)
		}
		if err := balancedCSS(string(b)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := balancedCSS(string(css)); err != nil {
		t.Errorf("concatenated CSS: %v", err)
	}
	if err := balancedCSS(string(minifyCSS(append([]byte{}, css...)))); err != nil {
		t.Errorf("minified CSS: %v", err)
	}
}

// balancedCSS catches missing or extra braces, brackets and parentheses outside
// comments and quoted strings. It is a cheap guard against a broken edit.
func balancedCSS(css string) error {
	var stack []byte
	inComment, quote := false, byte(0)
	for i := 0; i < len(css); i++ {
		c := css[i]
		if inComment {
			if c == '*' && i+1 < len(css) && css[i+1] == '/' {
				inComment = false
				i++
			}
			continue
		}
		if quote != 0 {
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		if c == '/' && i+1 < len(css) && css[i+1] == '*' {
			inComment = true
			i++
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		switch c {
		case '{', '(', '[':
			stack = append(stack, c)
		case '}', ')', ']':
			want := map[byte]byte{'}': '{', ')': '(', ']': '['}[c]
			if len(stack) == 0 || stack[len(stack)-1] != want {
				return &cssBalanceError{pos: i, got: c}
			}
			stack = stack[:len(stack)-1]
		}
	}
	if inComment {
		return &cssBalanceError{pos: len(css), got: 'C'}
	}
	if len(stack) > 0 {
		return &cssBalanceError{pos: len(css), got: stack[len(stack)-1]}
	}
	return nil
}

type cssBalanceError struct {
	pos int
	got byte
}

func (e *cssBalanceError) Error() string {
	return "unbalanced CSS at byte " + itoa(e.pos) + ": unexpected " + string(e.got)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// TestStyleInvariants holds the CSS rules agents break most often: focus rings must
// follow the control's own radius, the tap highlight must be off globally, the row
// specular canvas must keep explicit sizes, and shared control resets stay zero-
// specificity through :where().
func TestStyleInvariants(t *testing.T) {
	css, err := styleCSS()
	if err != nil {
		t.Fatal(err)
	}
	s := string(css)

	if !regexp.MustCompile(`(?s)\*,\s*\*::before,\s*\*::after\s*\{[^}]*webkit-tap-highlight-color:\s*transparent`).MatchString(s) {
		t.Error("* reset must set -webkit-tap-highlight-color: transparent")
	}
	for _, m := range regexp.MustCompile(`(?m)^:focus-visible\s*\{([^}]*)\}`).FindAllStringSubmatch(s, -1) {
		if strings.Contains(m[1], "border-radius") {
			t.Error(":focus-visible must not set border-radius; the outline follows the element's own radius")
		}
	}
	if !regexp.MustCompile(`(?m)^:focus-visible\s*\{`).MatchString(s) {
		t.Error("global :focus-visible rule is missing")
	}
	m := regexp.MustCompile(`(?s)\.row\.specular-button > \.specular-button__light\s*\{([^}]*)\}`).FindStringSubmatch(s)
	if m == nil {
		t.Fatal("row specular canvas rule is missing")
	}
	row := m[1]
	if !strings.Contains(row, "width: calc(100% + 72px)") || !strings.Contains(row, "height: calc(100% + 48px)") {
		t.Errorf("row canvas needs explicit calc width/height, got:%s", row)
	}
	if strings.Contains(row, "width: auto") || strings.Contains(row, "height: auto") {
		t.Errorf("row canvas must not use auto sizes (backing ratio would scale the CSS box), got:%s", row)
	}
	if !strings.Contains(s, ":where(button, summary, .specular-button") {
		t.Error("shared clickable-control reset must use :where() to keep specificity zero")
	}
	if strings.Contains(s, "@import") {
		t.Error("@import is not allowed; add the file to cssSources instead")
	}
}
