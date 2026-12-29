package content

import (
	"errors"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kind says what the service does with a vault key.
type Kind int

const (
	KindIgnore Kind = iota // not served
	KindPost               // .md file outside assets/
	KindAsset              // allowlisted file inside assets/
	KindHome               // home.md in the root: main page blocks, not a post
)

// assetExts lists the extensions served from assets/.
var assetExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".avif": true,
	".gif": true, ".svg": true, ".mp4": true, ".webm": true,
}

// Classify checks a vault key and says how to treat it.
// Unsafe keys (absolute, "\", NUL, control characters, empty segments) return an error.
func Classify(key string) (Kind, error) {
	if key == "" || len(key) > 1024 || !utf8.ValidString(key) {
		return KindIgnore, errors.New("invalid key")
	}
	if strings.HasPrefix(key, "/") {
		return KindIgnore, errors.New("absolute key")
	}
	for _, r := range key {
		if r == '\\' || unicode.IsControl(r) {
			return KindIgnore, errors.New("key has a backslash or control character")
		}
	}
	if strings.HasSuffix(key, "/") {
		return KindIgnore, nil // folder marker
	}
	segs := strings.Split(key, "/")
	for _, s := range segs {
		if s == "" {
			return KindIgnore, errors.New("key has an empty path segment")
		}
		if s[0] == '.' || s[0] == '_' { // also covers "." and ".."
			return KindIgnore, nil
		}
	}
	ext := strings.ToLower(path.Ext(key))
	if segs[0] == "assets" {
		if len(segs) > 1 && assetExts[ext] {
			return KindAsset, nil
		}
		return KindIgnore, nil
	}
	if key == "home.md" {
		return KindHome, nil
	}
	if ext == ".md" {
		return KindPost, nil
	}
	return KindIgnore, nil
}
