package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/Mimic890/hyperhack/internal/content"
	"github.com/Mimic890/hyperhack/internal/mirror"
)

// inlineAssetMax is the largest favicon that still rides inside the page as a data:
// URL. A logo favicon is a few hundred bytes; a big picture is cheaper to fetch.
const inlineAssetMax = 8 << 10

// assetMIME maps the asset extensions to the types a data: URL needs.
var assetMIME = map[string]string{
	".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".webp": "image/webp", ".avif": "image/avif", ".gif": "image/gif",
}

// assetFile describes one file under assets/ in the vault.
type assetFile struct {
	mod  time.Time
	size int64
	hash string // sha256 of the content
	mime string
	data []byte // content, kept only up to inlineAssetMax
}

// assetFiles reads assets/ of the vault by content, so two keys that hold the same
// bytes are one file for the page. A result stays until the file changes on disk.
type assetFiles struct {
	vault string
	mu    sync.RWMutex
	seen  map[string]assetFile
}

func newAssetFiles(vault string) *assetFiles {
	return &assetFiles{vault: vault, seen: map[string]assetFile{}}
}

// siteLogo prepares the logos for a page. Two keys that hold the same bytes are one
// picture: the light and dark top bar logos share one <img>, and a favicon that is one
// of them rides in the page as a data: URL instead of a second request for the file.
func (p *pages) siteLogo(l content.Logo) (content.Logo, template.URL) {
	href := template.URL("/favicon.ico")
	if l.Favicon != "" {
		href = template.URL(assetPath(l.Favicon))
	}
	light, okLight := p.assets.get(l.Light)
	dark, okDark := p.assets.get(l.Dark)
	if okLight && okDark && light.hash == dark.hash {
		l.Dark, dark, okDark = l.Light, light, okLight
	}
	if fav, ok := p.assets.get(l.Favicon); ok && fav.data != nil {
		if okLight && fav.hash == light.hash || okDark && fav.hash == dark.hash {
			href = template.URL(dataURL(fav.mime, fav.data))
		}
	}
	return l, href
}

// dataURL puts a small file into a URL. SVG is percent-encoded, so the link has no
// characters the HTML escaper would turn into entities; binary images use base64.
func dataURL(mime string, data []byte) string {
	if mime == "image/svg+xml" {
		var b strings.Builder
		b.WriteString("data:image/svg+xml,")
		for _, c := range data {
			if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' {
				b.WriteByte(c)
			} else {
				fmt.Fprintf(&b, "%%%02X", c)
			}
		}
		return b.String()
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// get returns the description of the assets/ key, or false when the file is missing
// or is not an image.
func (a *assetFiles) get(key string) (assetFile, bool) {
	if k, err := mirror.Classify(key); err != nil || k != mirror.Asset {
		return assetFile{}, false
	}
	mime := assetMIME[strings.ToLower(path.Ext(key))]
	if a.vault == "" || mime == "" {
		return assetFile{}, false
	}
	root, err := os.OpenRoot(a.vault)
	if err != nil {
		return assetFile{}, false
	}
	defer func() { _ = root.Close() }()
	fi, err := root.Stat(key)
	if err != nil || !fi.Mode().IsRegular() {
		return assetFile{}, false
	}
	a.mu.RLock()
	f, ok := a.seen[key]
	a.mu.RUnlock()
	if ok && f.size == fi.Size() && f.mod.Equal(fi.ModTime()) {
		return f, true
	}
	fd, err := root.Open(key)
	if err != nil {
		return assetFile{}, false
	}
	defer func() { _ = fd.Close() }()
	data, err := io.ReadAll(fd)
	if err != nil {
		return assetFile{}, false
	}
	sum := sha256.Sum256(data)
	f = assetFile{mod: fi.ModTime(), size: fi.Size(), hash: hex.EncodeToString(sum[:]), mime: mime}
	if len(data) <= inlineAssetMax {
		f.data = data
	}
	a.mu.Lock()
	a.seen[key] = f
	a.mu.Unlock()
	return f, true
}
