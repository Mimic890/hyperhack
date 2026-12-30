package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"golang.org/x/net/webdav"
)

// davTimeout replaces the server ReadTimeout and WriteTimeout: a large upload can take longer.
const davTimeout = 10 * time.Minute

// dav serves the vault over WebDAV with RATE_LIMIT_DAV, Basic auth and MAX_ASSET_BYTES.
func (p *pages) dav() http.Handler {
	want := []byte(p.cfg.WebDAVPassword)
	locks := webdav.NewMemLS()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.limit(p.lim.dav, "dav")(w, r) {
			return
		}
		// Off until a password exists: the shared env one or an admin's personal one.
		if len(want) == 0 && (p.auth == nil || !p.auth.WebDAVConfigured(r.Context())) {
			http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
			return
		}
		_, pass, ok := r.BasicAuth()
		// ConstantTimeCompare is constant-time on equal lengths only; the password length is not a secret.
		allowed := ok && len(want) > 0 && subtle.ConstantTimeCompare([]byte(pass), want) == 1
		if !allowed && ok && p.auth != nil {
			allowed = p.auth.CheckWebDAVPassword(r.Context(), pass)
		}
		if !allowed {
			w.Header().Set("WWW-Authenticate", `Basic realm="vault", charset="UTF-8"`)
			http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
			return
		}
		// webdav answers a failed body copy with 405; refuse a known oversized upload with 413.
		if r.ContentLength > p.cfg.MaxAssetBytes {
			http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
			return
		}
		root, err := os.OpenRoot(p.cfg.VaultDir)
		if err != nil {
			p.log.Error("open vault dir", "err", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		defer func() { _ = root.Close() }()
		rc := http.NewResponseController(w)
		deadline := time.Now().Add(davTimeout)
		_ = rc.SetReadDeadline(deadline)
		_ = rc.SetWriteDeadline(deadline)
		body := &maxBodyReader{ReadCloser: http.MaxBytesReader(w, r.Body, p.cfg.MaxAssetBytes)}
		r.Body = body
		fs := davFS{root: root}
		h := &webdav.Handler{
			Prefix:     "/dav",
			FileSystem: fs,
			LockSystem: locks,
			Logger: func(r *http.Request, err error) {
				p.log.Debug("dav", "method", r.Method, "path", r.URL.Path, "err", err)
			},
		}
		if r.Method == http.MethodPut && r.ContentLength < 0 {
			// webdav turns a failed body copy into 405; hold its small PUT reply
			// so an over-limit chunked upload can answer 413 instead.
			held := &heldResponse{ResponseWriter: w}
			h.ServeHTTP(held, r)
			if body.tooLarge {
				_ = fs.RemoveAll(r.Context(), strings.TrimPrefix(r.URL.Path, "/dav")) // drop the partial file
				http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
				return
			}
			status := held.status
			if status == 0 {
				status = http.StatusOK
			}
			w.WriteHeader(status)
			if status != http.StatusNoContent {
				_, _ = w.Write([]byte(webdav.StatusText(status)))
			}
			return
		}
		h.ServeHTTP(w, r)
	})
}

// maxBodyReader records when MaxBytesReader refused a read.
type maxBodyReader struct {
	io.ReadCloser
	tooLarge bool
}

func (b *maxBodyReader) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		b.tooLarge = true
	}
	return n, err
}

// heldResponse keeps the status of webdav's PUT reply until its body copy is known to fit.
type heldResponse struct {
	http.ResponseWriter
	status int
}

func (w *heldResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *heldResponse) Write([]byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return 0, nil // the PUT reply body is only the status text
}

// davFS maps WebDAV paths to the vault through an os.Root, which refuses escapes.
type davFS struct{ root *os.Root }

// name turns a WebDAV path like "/foo.md" into a name inside the root; "/" is ".".
func (f davFS) name(name string) string {
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	if name == "" {
		return "."
	}
	return name
}

func (f davFS) Mkdir(_ context.Context, name string, perm os.FileMode) error {
	return f.root.Mkdir(f.name(name), perm)
}

func (f davFS) OpenFile(_ context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	return f.root.OpenFile(f.name(name), flag, perm)
}

func (f davFS) RemoveAll(_ context.Context, name string) error {
	if name = f.name(name); name == "." {
		return os.ErrInvalid
	}
	return f.root.RemoveAll(name)
}

func (f davFS) Rename(_ context.Context, oldName, newName string) error {
	oldName, newName = f.name(oldName), f.name(newName)
	if oldName == "." || newName == "." {
		return os.ErrInvalid
	}
	return f.root.Rename(oldName, newName)
}

func (f davFS) Stat(_ context.Context, name string) (os.FileInfo, error) {
	return f.root.Stat(f.name(name))
}
