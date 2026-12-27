package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif" // decoders for source assets
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gen2brain/webp" // pure Go decoder and lossy encoder (libwebp compiled to Go)
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/Mimic890/hyperhack/internal/content"
	"github.com/Mimic890/hyperhack/internal/mirror"
)

// Thumbnail widths for covers and post images: "s" fits a phone card, "m" and "h"
// fill a phone screen, "l" the desktop banner.
var thumbSizes = content.ThumbSizes

// ThumbURL is the %-free URL for the /thumb handler: the versioned thumbnail address
// for an assets/ key, or "" when the key has no thumbnail sizes.
func ThumbURL(vault string, key, size string) string {
	t := &thumbs{vault: vault}
	if _, ok := thumbSizes[size]; !ok || !thumbable(key) {
		return ""
	}
	return t.URL(key, size)
}

// maxThumbPixels refuses covers too large to decode inside the container memory limit.
const maxThumbPixels = 40 << 20

// thumbs renders small WebP copies of image assets into DATA_DIR/thumbs and serves them.
// Files are named after the source key and its size+mtime, so a changed asset gets a new
// URL and old copies are removed.
type thumbs struct {
	vault string
	dir   string
	sem   chan struct{} // bounds parallel encodes
}

func newThumbs(vault, data string) *thumbs {
	return &thumbs{vault: vault, dir: filepath.Join(data, "thumbs"), sem: make(chan struct{}, 2)}
}

// thumbable lists the formats the decoder understands.
func thumbable(key string) bool {
	switch strings.ToLower(path.Ext(key)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	return false
}

// version changes when the source file is rewritten.
func (t *thumbs) version(key string) (string, error) {
	fi, err := os.Stat(filepath.Join(t.vault, filepath.FromSlash(key)))
	if err != nil || !fi.Mode().IsRegular() {
		return "", fs.ErrNotExist
	}
	return strconv.FormatInt(fi.ModTime().UnixNano(), 36) + "-" + strconv.FormatInt(fi.Size(), 36), nil
}

func thumbKeyHash(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:8])
}

// URL is the cache-busted /thumb/ address for an assets/ key, or the plain asset path
// when the file is missing or cannot be thumbnailed.
func (t *thumbs) URL(key, size string) string {
	if _, ok := thumbSizes[size]; !ok || !thumbable(key) {
		return assetPath(key)
	}
	ver, err := t.version(key)
	if err != nil {
		return assetPath(key)
	}
	return "/thumb/" + size + assetPath(key) + "?v=" + ver
}

// thumb serves GET /thumb/{size}/{path...}.
func (p *pages) thumb(w http.ResponseWriter, r *http.Request) {
	size := r.PathValue("size")
	px, ok := thumbSizes[size]
	if !ok {
		p.notFound(w, r)
		return
	}
	key := r.PathValue("path")
	if k, err := mirror.Classify(key); err != nil || k != mirror.Asset || !thumbable(key) {
		p.notFound(w, r)
		return
	}
	ver, err := p.thumbs.version(key)
	if err != nil {
		p.notFound(w, r)
		return
	}
	file := filepath.Join(p.thumbs.dir, size+"-"+thumbKeyHash(key)+"-"+ver+".webp")
	if _, err := os.Stat(file); err != nil {
		if err := p.thumbs.make(key, size, px, file); err != nil {
			p.log.Warn("thumb", "key", key, "size", size, "err", err)
			// The full image still works; let the browser take it.
			http.Redirect(w, r, assetPath(key), http.StatusFound)
			return
		}
	}
	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("ETag", `"`+ver+`"`)
	if r.URL.Query().Get("v") == ver {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=300")
	}
	f, err := os.Open(file)
	if err != nil {
		p.notFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()
	http.ServeContent(w, r, "", time.Time{}, f)
}

// make writes the WebP copy atomically and removes older copies of the same asset.
func (t *thumbs) make(key, size string, px int, out string) error {
	t.sem <- struct{}{}
	defer func() { <-t.sem }()
	root, err := os.OpenRoot(t.vault)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(key)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxThumbPixels {
		return errors.New("image too large to decode")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return err
	}
	dst := resizeCover(src, cfg.Width, cfg.Height, px)
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(out), ".thumb-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := webp.Encode(tmp, dst, webp.Options{Quality: 80, Method: 4}); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), out); err != nil {
		return err
	}
	t.prune(filepath.Dir(out), size+"-"+thumbKeyHash(key)+"-", filepath.Base(out))
	return nil
}

// resizeCover scales src to px wide (never up), keeping the aspect ratio. Huge covers
// get a cheap bilinear pass first, so the sharper filter stays fast.
func resizeCover(src image.Image, w, h, px int) image.Image {
	if w <= px {
		return src
	}
	outW, outH := px, max(1, h*px/w)
	if w > 2*px {
		midW, midH := 2*px, max(1, h*2*px/w)
		mid := image.NewRGBA(image.Rect(0, 0, midW, midH))
		draw.ApproxBiLinear.Scale(mid, mid.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = mid
	}
	dst := image.NewRGBA(image.Rect(0, 0, outW, outH))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	return dst
}

// prune removes copies of the same asset and size from earlier versions.
func (t *thumbs) prune(dir, prefix, keep string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), prefix) && e.Name() != keep {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
