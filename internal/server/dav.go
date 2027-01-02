package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/net/webdav"
)

// davSeq keeps staged upload names unique within the process.
var davSeq atomic.Uint64

// davTimeout replaces the server ReadTimeout and WriteTimeout: a large upload can take longer.
const davTimeout = 10 * time.Minute

// dav serves the vault over WebDAV with RATE_LIMIT_DAV, Basic auth and MAX_ASSET_BYTES.
func (p *pages) dav() http.Handler {
	locks := webdav.NewMemLS()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.limit(p.lim.dav, "dav")(w, r) {
			return
		}
		// Off until the admin has created a personal WebDAV password on /account.
		if p.auth == nil || !p.auth.WebDAVConfigured(r.Context()) {
			http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
			return
		}
		_, pass, ok := r.BasicAuth()
		if !ok || !p.auth.CheckWebDAVPassword(r.Context(), pass) {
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
		fs := &davFS{root: root}
		h := &webdav.Handler{
			Prefix:     "/dav",
			FileSystem: fs,
			LockSystem: locks,
			Logger: func(r *http.Request, err error) {
				p.log.Debug("dav", "method", r.Method, "path", r.URL.Path, "err", err)
			},
		}
		if r.Method == http.MethodPut {
			// A PUT writes to a temp file and replaces the target only once the body
			// fits, so a failed or over-limit upload never destroys the old file.
			fs.stage = true
			held := &heldResponse{ResponseWriter: w}
			h.ServeHTTP(held, r)
			status := held.status
			if status == 0 {
				status = http.StatusOK
			}
			switch {
			case body.tooLarge:
				status = http.StatusRequestEntityTooLarge
			case status == http.StatusCreated && fs.pending != "":
				if err := root.Rename(fs.pending, fs.target); err != nil {
					p.log.Error("dav rename", "err", err)
					status = http.StatusInternalServerError
				} else {
					fs.pending = ""
				}
			}
			if fs.pending != "" {
				_ = root.Remove(fs.pending)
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
type davFS struct {
	root    *os.Root
	stage   bool   // a PUT is being served: writes go to a temp file
	pending string // temp file holding the PUT body
	target  string // vault path the staged body replaces
}

// name turns a WebDAV path like "/foo.md" into a name inside the root; "/" is ".".
func (f davFS) name(name string) string {
	name = strings.TrimPrefix(path.Clean("/"+name), "/")
	if name == "" {
		return "."
	}
	return name
}

func (f *davFS) Mkdir(_ context.Context, name string, _ os.FileMode) error {
	return f.root.Mkdir(f.name(name), 0o700)
}

func (f *davFS) OpenFile(_ context.Context, name string, flag int, _ os.FileMode) (webdav.File, error) {
	key := f.name(name)
	if !f.stage || flag&(os.O_WRONLY|os.O_RDWR) == 0 {
		return f.root.OpenFile(key, flag, 0o600)
	}
	tmp, file, err := davTemp(f.root, path.Dir(key))
	if err != nil {
		return nil, err
	}
	f.pending, f.target = tmp, key
	return file, nil
}

func (f *davFS) RemoveAll(_ context.Context, name string) error {
	if name = f.name(name); name == "." {
		return os.ErrInvalid
	}
	return f.root.RemoveAll(name)
}

func (f *davFS) Rename(_ context.Context, oldName, newName string) error {
	oldName, newName = f.name(oldName), f.name(newName)
	if oldName == "." || newName == "." {
		return os.ErrInvalid
	}
	return f.root.Rename(oldName, newName)
}

func (f *davFS) Stat(_ context.Context, name string) (os.FileInfo, error) {
	return f.root.Stat(f.name(name))
}

// davTemp creates a hidden temp file next to the target; the vault scanner skips dotfiles.
func davTemp(root *os.Root, dir string) (string, *os.File, error) {
	for range 100 {
		name := path.Join(dir, fmt.Sprintf(".dav-%d-%d.tmp", os.Getpid(), davSeq.Add(1)))
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if !errors.Is(err, fs.ErrExist) {
			return name, f, err
		}
	}
	return "", nil, errors.New("cannot create a temp file")
}
