package server

import "testing"

// TestMinifyCSS: comments and layout whitespace go, while strings, calc spaces and the
// space before a media query's parenthesis stay.
func TestMinifyCSS(t *testing.T) {
	in := `/* comment */
@media (prefers-color-scheme: dark) {
  :root:not([data-theme="light"]) {
    width: calc(100% - 32px);
  }
}
.a,
.b { color: red; font-family: "Onest", sans-serif; }
`
	want := `@media (prefers-color-scheme: dark){:root:not([data-theme="light"]){width: calc(100% - 32px)}}.a,.b{color: red;font-family: "Onest",sans-serif}`
	if got := string(minifyCSS([]byte(in))); got != want {
		t.Errorf("minifyCSS = %q\nwant       %q", got, want)
	}
}
