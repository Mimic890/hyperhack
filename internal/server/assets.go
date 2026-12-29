package server

import (
	"net/http"
	"os"

	"github.com/Mimic890/hyperhack/internal/content"
)

// assetCSP keeps a script inside an SVG from running.
const assetCSP = "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox"

// assetAllowed reports whether the published site references this asset key.
// Drafts and unreferenced files stay private.
func (p *pages) assetAllowed(key string) bool {
	ix := p.index()
	if ix == nil {
		return false
	}
	return key == p.cfg.DefaultOGImage || ix.HasAsset(key)
}

// asset serves /assets/* from the vault. It opens its own os.Root per request.
func (p *pages) asset(w http.ResponseWriter, r *http.Request) {
	key := "assets/" + r.PathValue("path")
	if k, err := content.Classify(key); err != nil || k != content.KindAsset {
		p.notFound(w, r)
		return
	}
	if !p.assetAllowed(key) {
		p.notFound(w, r)
		return
	}
	root, err := os.OpenRoot(p.cfg.VaultDir)
	if err != nil {
		p.log.Error("open vault dir", "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(key)
	if err != nil {
		p.notFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		p.notFound(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", assetCSP)
	w.Header().Set("Cache-Control", "public, max-age=300") // dev: the vault changes under the same name
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}
