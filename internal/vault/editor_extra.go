package vault

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"os"

	"github.com/Mimic890/hyperhack/internal/content"
)

// Validate reports whether a post file parses at all; the editor checks before writing.
func (v *Vault) Validate(key string, src []byte) error {
	if k, err := content.Classify(key); err != nil || k != content.KindPost {
		return errors.New("not a post key")
	}
	_, err := v.render.Parse(key, src)
	return err
}

// Preview renders a Markdown body with the post pipeline, for the editor preview.
func (v *Vault) Preview(body, lang string) (template.HTML, error) {
	return v.render.Body(body, lang)
}

// SaveHome writes home.md atomically and rescans the vault.
func (v *Vault) SaveHome(ctx context.Context, src []byte) error {
	if int64(len(src)) > v.opts.MaxPostBytes {
		return fmt.Errorf("home.md larger than %d bytes", v.opts.MaxPostBytes)
	}
	root, err := os.OpenRoot(v.dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := writeAtomic(root, HomeKey, src); err != nil {
		return err
	}
	return v.Sync(ctx)
}

// Rename replaces oldKey with newKey holding src in one scan (the editor changed the slug).
func (v *Vault) Rename(ctx context.Context, oldKey, newKey string, src []byte) error {
	for _, key := range []string{oldKey, newKey} {
		if k, err := content.Classify(key); err != nil || k != content.KindPost {
			return errors.New("not a post key")
		}
	}
	if int64(len(src)) > v.opts.MaxPostBytes {
		return fmt.Errorf("post larger than %d bytes", v.opts.MaxPostBytes)
	}
	root, err := os.OpenRoot(v.dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if _, err := root.Lstat(oldKey); err != nil {
		return fmt.Errorf("old post: %w", err)
	}
	if err := writeAtomic(root, newKey, src); err != nil {
		return err
	}
	if err := root.Remove(oldKey); err != nil {
		v.log.Warn("rename: old post not removed", "key", oldKey, "err", err)
	}
	return v.Sync(ctx)
}
