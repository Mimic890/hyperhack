package vault

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Mimic890/hyperhack/internal/content"
)

// tmpSeq keeps temp names unique within the process.
var tmpSeq atomic.Uint64

// Posts returns every parsed post from the last rebuild: published, drafts and
// posts dated in the future, newest first, posts without a date last.
// Ties are ordered by key. Callers must not change the slice.
func (v *Vault) Posts() []*content.Post {
	p := v.allPosts.Load()
	if p == nil {
		return nil
	}
	return *p
}

// Read returns the raw text of a post or home.md.
func (v *Vault) Read(key string) ([]byte, error) {
	kind, err := content.Classify(key)
	if err != nil {
		return nil, err
	}
	if kind != content.KindPost && kind != content.KindHome {
		return nil, errors.New("not a post or home.md")
	}
	return v.readFile(key, v.opts.MaxPostBytes)
}

// SavePost writes a post atomically and updates the index before returning.
func (v *Vault) SavePost(ctx context.Context, key string, src []byte) error {
	kind, err := content.Classify(key)
	if err != nil {
		return err
	}
	if kind != content.KindPost {
		return errors.New("not a post key")
	}
	if int64(len(src)) > v.opts.MaxPostBytes {
		return fmt.Errorf("larger than %d bytes", v.opts.MaxPostBytes)
	}
	root, err := os.OpenRoot(v.dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := writeAtomic(root, key, src); err != nil {
		return err
	}
	return v.Sync(ctx)
}

// DeletePost moves a post into .trash and updates the index before returning.
func (v *Vault) DeletePost(ctx context.Context, key string) (trashKey string, err error) {
	kind, err := content.Classify(key)
	if err != nil {
		return "", err
	}
	if kind != content.KindPost {
		return "", errors.New("not a post key")
	}
	root, err := os.OpenRoot(v.dir)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	fi, err := root.Lstat(key)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	if err := root.Mkdir(".trash", 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	stamp := time.Now().Format("20060102-150405")
	base := path.Base(key)
	var candidate string
	for n := 1; ; n++ {
		name := stamp + "-" + base
		if n > 1 {
			name = fmt.Sprintf("%s-%d", name, n)
		}
		candidate = path.Join(".trash", name)
		if _, err := root.Lstat(candidate); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	if err := root.Rename(key, candidate); err != nil {
		return "", err
	}
	return candidate, v.Sync(ctx)
}

// SaveAsset streams an upload into assets/ under a safe unique name.
func (v *Vault) SaveAsset(ctx context.Context, name string, r io.Reader) (key string, err error) {
	v.saveMu.Lock()
	files := v.Stats().Files + int64(v.uploading)
	if files >= int64(v.opts.MaxObjects) {
		v.saveMu.Unlock()
		return "", fmt.Errorf("vault is full: %d files, limit %d", v.Stats().Files, v.opts.MaxObjects)
	}
	v.uploading++
	v.saveMu.Unlock()
	defer func() {
		v.saveMu.Lock()
		v.uploading--
		v.saveMu.Unlock()
	}()
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	rawExt := path.Ext(base)
	ext := strings.ToLower(rawExt)
	stem := content.Slugify(strings.TrimSuffix(base, rawExt))
	if stem == "" {
		stem = "image"
	}
	fname := stem + ext
	if kind, err := content.Classify("assets/" + fname); err != nil || kind != content.KindAsset {
		return "", errors.New("unsupported asset type")
	}
	root, err := os.OpenRoot(v.dir)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	if err := root.Mkdir("assets", 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	tmp, f, err := createTemp(root, "assets", ".upload-")
	if err != nil {
		return "", err
	}
	renamed := false
	defer func() {
		if !renamed {
			_ = root.Remove(tmp)
		}
	}()
	n, err := io.Copy(f, io.LimitReader(r, v.opts.MaxAssetBytes+1))
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if n > v.opts.MaxAssetBytes {
		return "", fmt.Errorf("larger than %d bytes", v.opts.MaxAssetBytes)
	}
	for i := 1; i <= 100; i++ {
		final := fname
		if i > 1 {
			final = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		assetKey := "assets/" + final
		// O_EXCL reserves the name atomically, so parallel uploads never share one.
		f, err := root.OpenFile(assetKey, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if err := f.Close(); err != nil {
			return "", err
		}
		if err := root.Rename(tmp, assetKey); err != nil {
			_ = root.Remove(assetKey)
			return "", err
		}
		renamed = true
		return assetKey, v.Sync(ctx)
	}
	return "", errors.New("too many assets with the same name")
}

// writeAtomic writes data through a hidden temp file in the same folder and
// renames it over key. The parent folder must exist.
func writeAtomic(root *os.Root, key string, data []byte) error {
	tmp, f, err := createTemp(root, path.Dir(key), ".save-")
	if err != nil {
		return err
	}
	renamed := false
	defer func() {
		if !renamed {
			_ = root.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := root.Rename(tmp, key); err != nil {
		return err
	}
	renamed = true
	return nil
}

// createTemp makes a hidden temp file in dir and returns its key and handle.
func createTemp(root *os.Root, dir, prefix string) (string, *os.File, error) {
	for range 100 {
		name := path.Join(dir, fmt.Sprintf("%s%d-%d.tmp", prefix, os.Getpid(), tmpSeq.Add(1)))
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if !errors.Is(err, fs.ErrExist) {
			return name, f, err
		}
	}
	return "", nil, errors.New("cannot create a temp file")
}
