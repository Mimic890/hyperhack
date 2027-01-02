// Package vault reads content from the vault folder and keeps the post index in step with it.
// The folder is the single source of truth: the service reads it, WebDAV writes it.
package vault

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/Mimic890/hyperhack/internal/content"
)

// LogoKey is the logo used when home.md sets none; served as /assets/logo.svg.
const LogoKey = "assets/logo.svg"

// HomeKey lists the main page blocks.
const HomeKey = "home.md"

const (
	// defaultDebounce waits for a burst of file events to settle before the folder is scanned again.
	defaultDebounce = 300 * time.Millisecond
	// safetyScan rescans the folder now and then, in case a file event was missed.
	// shortcut: the interval is fixed; make it a setting if vaults ever grow large.
	safetyScan = 10 * time.Minute
	// dueCheck publishes scheduled posts soon after their date.
	dueCheck = 30 * time.Second
)

// Options holds the limits from the config.
type Options struct {
	MaxPostBytes  int64
	MaxAssetBytes int64
	MaxObjects    int
	SiteURL       *url.URL
	IndexNowKey   string // empty: no IndexNow pings
	Debounce      time.Duration
}

// Stats is the scan status for /metrics.
type Stats struct {
	LastAttempt, LastSuccess int64 // unix seconds, 0 if never
	Errors                   int64 // failed scans
	Files                    int64 // files in the last scan
}

// Vault is the content folder and the index built from it.
type Vault struct {
	dir    string
	render *content.Renderer
	opts   Options
	log    *slog.Logger // component sync
	rlog   *slog.Logger // component render

	indexNowURL string

	mu        sync.Mutex
	state     map[string]string // key → version from the last scan
	cache     map[string]cached // post key → parse result at version
	home      homeCache
	warned    map[string]string // key → version already warned about
	maxWarned bool

	index    atomic.Pointer[content.Index]
	allPosts atomic.Pointer[[]*content.Post] // every parsed post, including drafts and future ones

	now   func() time.Time
	dueAt atomic.Int64 // unix nanoseconds of the earliest future post, 0 if none

	lastAttempt, lastSuccess atomic.Int64 // unix seconds
	errors, files            atomic.Int64

	saveMu    sync.Mutex // guards uploading next to the scanned file count
	uploading int        // SaveAsset calls between the limit check and the returned Sync
}

type cached struct {
	ver  string
	post *content.Post // nil: skipped
}

type homeCache struct {
	ver    string
	read   bool
	blocks []content.Block
	theme  content.Theme
	logo   content.Logo
	links  content.Links
}

// New returns a Vault over dir. log is the base logger; components are added here.
func New(dir string, r *content.Renderer, opts Options, log *slog.Logger) *Vault {
	if opts.Debounce <= 0 {
		opts.Debounce = defaultDebounce
	}
	return &Vault{
		dir: dir, render: r, opts: opts,
		log:         log.With("component", "sync"),
		rlog:        log.With("component", "render"),
		indexNowURL: indexNowURL,
		now:         time.Now,
		state:       map[string]string{},
		cache:       map[string]cached{},
		warned:      map[string]string{},
	}
}

// Index returns the current post index, or nil before the first scan.
func (v *Vault) Index() *content.Index { return v.index.Load() }

// Stats returns the scan counters.
func (v *Vault) Stats() Stats {
	return Stats{
		LastAttempt: v.lastAttempt.Load(), LastSuccess: v.lastSuccess.Load(),
		Errors: v.errors.Load(), Files: v.files.Load(),
	}
}

// Run loads the vault, sets ready and keeps the index in step with the folder until ctx ends.
// It returns an error only when the first scan fails: there is nothing to serve.
func (v *Vault) Run(ctx context.Context, ready *atomic.Bool) error {
	if err := v.Sync(ctx); err != nil {
		return fmt.Errorf("first scan: %w", err)
	}
	ready.Store(true)

	w, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("watch vault: %w", err)
	}
	defer func() { _ = w.Close() }()
	watched := map[string]bool{}
	v.watch(w, watched)

	timer := time.NewTimer(time.Hour)
	if !timer.Stop() {
		<-timer.C
	}
	defer timer.Stop()
	var pending <-chan time.Time

	rescan := func() {
		if err := v.Sync(ctx); err != nil && ctx.Err() == nil {
			v.log.Warn("vault rescan failed", "err", err)
		}
		v.watch(w, watched)
	}
	safety := time.NewTicker(safetyScan)
	defer safety.Stop()
	due := time.NewTicker(dueCheck)
	defer due.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-w.Events:
			if !ok {
				w.Events = nil
				continue
			}
			if ev.Op == fsnotify.Chmod || !v.inVault(ev.Name) {
				continue
			}
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(v.opts.Debounce)
			pending = timer.C
		case err, ok := <-w.Errors:
			if !ok {
				w.Errors = nil
				continue
			}
			v.log.Warn("vault watch error", "err", err)
			if errors.Is(err, fsnotify.ErrEventOverflow) {
				rescan()
			}
		case <-pending:
			pending = nil
			rescan()
		case <-safety.C:
			rescan()
		case <-due.C:
			if v.dueReached() {
				rescan()
			}
		}
	}
}

// dueReached reports whether the earliest future post is due now.
func (v *Vault) dueReached() bool {
	at := v.dueAt.Load()
	return at != 0 && !v.now().Before(time.Unix(0, at))
}

// inVault reports whether a fired event can touch content the service reads.
// Dot- and underscore-prefixed segments are skipped, as in Classify and scan.
func (v *Vault) inVault(name string) bool {
	rel, err := filepath.Rel(v.dir, name)
	if err != nil {
		return false
	}
	for seg := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
		if seg != "" && hidden(seg) {
			return false
		}
	}
	return true
}

// watch adds new folders to the watcher and drops gone ones. Caller owns watched.
func (v *Vault) watch(w *fsnotify.Watcher, watched map[string]bool) {
	dirs := map[string]bool{}
	_ = filepath.WalkDir(v.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if path != v.dir && hidden(d.Name()) {
			return fs.SkipDir
		}
		dirs[path] = true
		return nil
	})
	for dir := range watched {
		if !dirs[dir] {
			_ = w.Remove(dir)
			delete(watched, dir)
		}
	}
	for dir := range dirs {
		if watched[dir] {
			continue
		}
		if err := w.Add(dir); err != nil {
			v.log.Warn("watch vault folder", "dir", dir, "err", err)
			continue
		}
		watched[dir] = true
	}
}

// hidden reports whether vault tools skip the name: dot- and underscore-prefixed files and folders.
func hidden(name string) bool { return name[0] == '.' || name[0] == '_' }

// Sync scans the folder, re-parses what changed and swaps in a new index.
func (v *Vault) Sync(ctx context.Context) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.lastAttempt.Store(time.Now().Unix())
	err := v.sync(ctx)
	if err != nil && ctx.Err() == nil {
		v.errors.Add(1)
	} else if err == nil {
		v.lastSuccess.Store(time.Now().Unix())
	}
	return err
}

func (v *Vault) sync(ctx context.Context) error {
	warned := map[string]string{}
	warn := func(key, ver, msg string, args ...any) {
		if v.warned[key] != ver {
			v.log.Warn(msg, append([]any{"key", key}, args...)...)
		}
		warned[key] = ver
	}
	files, truncated, err := v.scan(ctx, warn)
	if err != nil {
		return err
	}
	v.warned = warned
	v.files.Store(int64(len(files)))
	if truncated && !v.maxWarned {
		v.log.Warn("vault has more files than MAX_OBJECTS, the rest are skipped", "max", v.opts.MaxObjects)
	}
	v.maxWarned = truncated

	var added, updated, removed int
	assets := false // an image changed: posts must re-render for new width/height and thumbnail versions
	for key, ver := range files {
		old, ok := v.state[key]
		if ok && old == ver {
			continue
		}
		if k, _ := content.Classify(key); k == content.KindAsset {
			assets = true
		}
		if ok {
			updated++
		} else {
			added++
		}
	}
	for key := range v.state {
		if _, ok := files[key]; ok {
			continue
		}
		removed++
		if k, _ := content.Classify(key); k == content.KindAsset {
			assets = true
		}
	}
	changed := added+updated+removed > 0
	v.state = files
	old := v.index.Load()
	due := v.dueReached()
	if !changed && !due && old != nil {
		v.log.Debug("vault scan done", "files", len(files))
		return ctx.Err()
	}
	if assets {
		clear(v.cache)
	}
	ix := v.rebuild(files)
	v.index.Store(ix)
	// No ping without an old index: the first load is not a change.
	if (changed || due) && old != nil && v.opts.IndexNowKey != "" {
		if urls := v.changedURLs(old, ix); len(urls) > 0 {
			go v.indexNow(urls)
		}
	}
	level := slog.LevelDebug
	if changed || due {
		level = slog.LevelInfo
	}
	v.log.Log(ctx, level, "vault scan done", "added", added, "updated", updated, "removed", removed, "files", len(files), "posts", len(ix.Posts()))
	return ctx.Err()
}

// scan walks the folder and returns key → version for every file the service reads.
// Folders and files starting with a dot or underscore are skipped: .obsidian, .trash, .git and the like.
func (v *Vault) scan(ctx context.Context, warn func(key, ver, msg string, args ...any)) (map[string]string, bool, error) {
	root, err := os.OpenRoot(v.dir)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = root.Close() }()

	files := map[string]string{}
	truncated := false
	err = fs.WalkDir(root.FS(), ".", func(key string, d fs.DirEntry, err error) error {
		if err != nil {
			if key != "." && errors.Is(err, fs.ErrNotExist) {
				return nil // deleted during the walk
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if key == "." {
			return nil
		}
		if hidden(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() { // symlinks are never followed
			return nil
		}
		fi, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		ver := version(fi)
		kind, err := content.Classify(key)
		if err != nil {
			warn(key, ver, "file skipped", "err", err)
			return nil
		}
		if kind == content.KindIgnore {
			return nil
		}
		limit := v.opts.MaxAssetBytes
		if kind == content.KindPost || kind == content.KindHome {
			limit = v.opts.MaxPostBytes
		}
		if fi.Size() > limit {
			warn(key, ver, "file skipped: too large", "size", fi.Size(), "max", limit)
			return nil
		}
		if len(files) >= v.opts.MaxObjects {
			truncated = true
			return fs.SkipAll
		}
		files[key] = ver
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return files, truncated, nil
}

// version changes when a file is rewritten.
func version(fi fs.FileInfo) string {
	return strconv.FormatInt(fi.Size(), 10) + "-" + strconv.FormatInt(fi.ModTime().UnixNano(), 10)
}

// rebuild parses new and changed posts and swaps in a new index. Caller holds mu.
func (v *Vault) rebuild(files map[string]string) *content.Index {
	next := map[string]cached{}
	var posts []*content.Post
	for key, ver := range files {
		if k, _ := content.Classify(key); k != content.KindPost {
			continue
		}
		c, ok := v.cache[key]
		if !ok || c.ver != ver {
			c = cached{ver: ver, post: v.parse(key)}
		}
		next[key] = c
		if c.post != nil {
			posts = append(posts, c.post)
		}
	}
	v.cache = next
	now := v.now()
	var due int64
	var visible []*content.Post
	for _, p := range posts {
		if !p.Draft && p.Date.After(now) {
			if d := p.Date.UnixNano(); due == 0 || d < due {
				due = d
			}
			continue
		}
		visible = append(visible, p)
	}
	v.dueAt.Store(due)
	slices.SortFunc(posts, func(a, b *content.Post) int {
		if c := b.Date.Compare(a.Date); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	v.allPosts.Store(&posts)
	ix := content.NewIndex(visible, v.rlog)
	ix.Home = v.loadHome(files[HomeKey])
	legacy := ""
	if _, ok := files[LogoKey]; ok {
		legacy = LogoKey
	}
	ix.Logo = v.home.logo.Or(legacy)
	ix.Links = v.home.links
	ix.SetTheme(v.home.theme)
	ix.AllowAssets(ix.Logo.Light, ix.Logo.Dark, ix.Logo.Favicon)
	return ix
}

// loadHome returns the main page blocks and sets the site theme, logos and links.
// It reads and warns only when home.md changed. Caller holds mu.
func (v *Vault) loadHome(ver string) []content.Block {
	h := &v.home
	if h.read && h.ver == ver {
		return h.blocks
	}
	h.read, h.ver = true, ver
	h.theme, h.logo, h.links = content.Theme{}, content.Logo{}, content.Links{}
	if ver == "" {
		v.rlog.Warn("no home.md, using the default blocks")
		h.blocks = content.DefaultHome()
		return h.blocks
	}
	src, err := v.readFile(HomeKey, v.opts.MaxPostBytes)
	if err != nil {
		v.rlog.Warn("home.md unreadable, using the default blocks", "err", err)
		h.blocks = content.DefaultHome()
		return h.blocks
	}
	var problems, themeProblems, logoProblems, linkProblems []string
	h.blocks, problems = content.ParseHome(src)
	h.theme, themeProblems = content.ParseSiteTheme(src)
	h.logo, logoProblems = content.ParseSiteLogo(src)
	h.links, linkProblems = content.ParseSiteLinks(src)
	for _, p := range slices.Concat(problems, themeProblems, logoProblems, linkProblems) {
		v.rlog.Warn("home.md: "+p, "key", HomeKey)
	}
	return h.blocks
}

// parse reads one post. Caller holds mu.
func (v *Vault) parse(key string) *content.Post {
	src, err := v.readFile(key, v.opts.MaxPostBytes)
	if err != nil {
		v.rlog.Warn("post skipped", "key", key, "err", err)
		return nil
	}
	p, err := v.render.Parse(key, src)
	if err != nil {
		v.rlog.Warn("post skipped", "key", key, "err", err)
		return nil
	}
	for _, w := range p.Warnings {
		v.rlog.Warn("post: "+w, "key", key)
	}
	v.rlog.Debug("post rendered", "key", key, "slug", p.Slug, "draft", p.Draft)
	return p
}

// readFile reads key from the vault, refusing files over limit bytes and anything
// that is not a regular file.
func (v *Vault) readFile(key string, limit int64) ([]byte, error) {
	root, err := os.OpenRoot(v.dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("larger than %d bytes", limit)
	}
	return b, nil
}
