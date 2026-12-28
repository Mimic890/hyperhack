package server

import "bytes"

// minifyCSS removes comments and redundant whitespace from the stylesheet served at
// /static/style.css. The file on disk stays readable; strings, url() contents and the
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
