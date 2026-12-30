package server

import (
	"bytes"
	"fmt"
)

// cssSources is the stylesheet build order. Every file lives in web/static/css and is
// kept small enough for one feature; the server concatenates them in this order and
// minifies the result into /static/style.css.
var cssSources = []string{
	"theme.css",
	"base.css",
	"topbar.css",
	"select.css",
	"home.css",
	"lists.css",
	"palette.css",
	"post.css",
	"toc.css",
	"prose.css",
	"widgets.css",
	"auth.css",
	"admin.css",
	"stats.css",
	"mobile.css",
	"interactions.css",
	"specular.css",
	"motion.css",
}

// styleCSS reads and concatenates the stylesheet sources in build order.
func styleCSS() ([]byte, error) {
	var out []byte
	for _, name := range cssSources {
		b, err := webFS.ReadFile("web/static/css/" + name)
		if err != nil {
			return nil, fmt.Errorf("css %s: %w", name, err)
		}
		out = append(out, b...)
		if len(out) == 0 || out[len(out)-1] != '\n' {
			out = append(out, '\n')
		}
	}
	return out, nil
}

// minifyCSS removes comments and redundant whitespace from the stylesheet served at
// /static/style.css. The files on disk stay readable; strings, url() contents and the
// spaces calc() and media queries need are kept.
func minifyCSS(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		c := b[i]
		if c == '/' && i+1 < len(b) && b[i+1] == '*' {
			end := bytes.Index(b[i+2:], []byte("*/"))
			if end < 0 {
				break
			}
			i += end + 3
			continue
		}
		if c == '"' || c == '\'' {
			out = append(out, c)
			for i++; i < len(b); i++ {
				out = append(out, b[i])
				if b[i] == '\\' && i+1 < len(b) {
					i++
					out = append(out, b[i])
				} else if b[i] == c {
					break
				}
			}
			continue
		}
		if c == ' ' || c == '\n' || c == '\r' || c == '\t' {
			if len(out) == 0 {
				continue
			}
			switch out[len(out)-1] {
			case ' ', '{', '}', ';', ',', '(':
				continue
			}
			j := i + 1
			for j < len(b) && (b[j] == ' ' || b[j] == '\n' || b[j] == '\r' || b[j] == '\t') {
				j++
			}
			if j >= len(b) {
				break
			}
			switch b[j] {
			case '{', '}', ';', ',', ')':
				i = j - 1
				continue
			}
			out = append(out, ' ')
			i = j - 1
			continue
		}
		if c == '}' && len(out) > 0 && out[len(out)-1] == ';' {
			out = out[:len(out)-1]
		}
		out = append(out, c)
	}
	return out
}
