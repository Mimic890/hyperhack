package content

import (
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/blevesearch/bleve/v2"
	"golang.org/x/net/html"
)

// Index is an immutable set of published posts.
type Index struct {
	posts  []*Post // newest first
	bySlug map[string]*Post
	byTag  map[string][]*Post // newest first
	tags   []string           // sorted
	counts []TagCount         // most posts first, ties by name
	search bleve.Index
	Logo   Logo    // asset keys with fallbacks applied; empty: the built-in mark
	Links  Links   // top bar social links from home.md
	Home   []Block // main page blocks

	assets    map[string]bool   // asset keys the pages may serve publicly
	themes    map[string][]byte // theme stylesheet ID → CSS
	siteTheme string            // ID, empty when home.md sets no colors
	postTheme map[*Post]string  // posts with colors of their own
}

// TagCount is a tag with its number of published posts.
type TagCount struct {
	Name  string
	Posts int
}

// NewIndex builds an index. Drafts are left out.
// On a slug conflict the first post by object key wins and the other is logged as ERROR.
func NewIndex(posts []*Post, log *slog.Logger) *Index {
	posts = slices.Clone(posts)
	slices.SortFunc(posts, func(a, b *Post) int { return strings.Compare(a.Key, b.Key) })
	ix := &Index{bySlug: map[string]*Post{}, assets: map[string]bool{}, Home: DefaultHome()}
	for _, p := range posts {
		if p.Draft {
			continue
		}
		if first, ok := ix.bySlug[p.Slug]; ok {
			log.Error("slug conflict, post skipped", "slug", p.Slug, "key", p.Key, "kept", first.Key)
			continue
		}
		ix.bySlug[p.Slug] = p
		ix.posts = append(ix.posts, p)
	}
	slices.SortStableFunc(ix.posts, func(a, b *Post) int { return b.Date.Compare(a.Date) })
	for _, p := range ix.posts {
		for _, k := range postAssets(p) {
			ix.assets[k] = true
		}
	}
	ix.byTag = map[string][]*Post{}
	for _, p := range ix.posts {
		for _, t := range p.Tags {
			ix.byTag[t] = append(ix.byTag[t], p)
		}
	}
	ix.tags = slices.Sorted(maps.Keys(ix.byTag))
	for _, t := range ix.tags {
		ix.counts = append(ix.counts, TagCount{t, len(ix.byTag[t])})
	}
	slices.SortStableFunc(ix.counts, func(a, b TagCount) int { return b.Posts - a.Posts })
	var err error
	if ix.search, err = newSearchIndex(ix.posts); err != nil {
		panic(err) // the mapping is static, so this is a bug, not bad input
	}
	return ix
}

// AllowAssets lets the pages serve these asset keys too: logos and the default
// preview image live outside post bodies, so NewIndex cannot find them.
func (ix *Index) AllowAssets(keys ...string) {
	for _, k := range keys {
		if k != "" {
			ix.assets[k] = true
		}
	}
}

// HasAsset reports whether the key may be served publicly: a published post
// or a logo names it. Drafts do not count, so their files stay private.
func (ix *Index) HasAsset(key string) bool { return ix.assets[key] }

// postAssets lists the assets/ keys a post page points at: its cover, images
// and links from the body.
func postAssets(p *Post) []string {
	var keys []string
	if p.Cover != "" {
		keys = append(keys, p.Cover)
	}
	z := html.NewTokenizer(strings.NewReader(string(p.HTML)))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		for {
			name, val, more := z.TagAttr()
			switch string(name) {
			case "src", "href":
				keys = appendAssetKey(keys, string(val))
			case "srcset":
				for cand := range strings.SplitSeq(string(val), ",") {
					if u, _, _ := strings.Cut(strings.TrimSpace(cand), " "); u != "" {
						keys = appendAssetKey(keys, u)
					}
				}
			}
			if !more {
				break
			}
		}
	}
	return keys
}

// appendAssetKey adds the vault key of an /assets/… or /thumb/<size>/assets/… URL.
func appendAssetKey(keys []string, raw string) []string {
	u, err := url.PathUnescape(raw)
	if err != nil {
		return keys
	}
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	u = strings.TrimPrefix(u, "/")
	if rest, ok := strings.CutPrefix(u, "thumb/"); ok {
		_, after, ok := strings.Cut(rest, "/")
		if !ok {
			return keys
		}
		u = after
	}
	if !strings.HasPrefix(u, "assets/") {
		return keys
	}
	if k, err := Classify(u); err != nil || k != KindAsset {
		return keys
	}
	return append(keys, u)
}

// SetTheme builds the stylesheets for the site theme and for each post that sets
// its own colors. Call it once, before the index is shared.
func (ix *Index) SetTheme(site Theme) {
	ix.themes, ix.postTheme, ix.siteTheme = map[string][]byte{}, map[*Post]string{}, ""
	add := func(t Theme) string {
		css := t.CSS()
		if css == nil {
			return ""
		}
		id := themeID(css)
		ix.themes[id] = css
		return id
	}
	ix.siteTheme = add(site)
	for _, p := range ix.posts {
		if p.Theme.Light != nil || p.Theme.Dark != nil {
			ix.postTheme[p] = add(p.Theme.Over(site))
		}
	}
}

// ThemeID returns the theme stylesheet ID for a post page, or for other pages
// when p is nil. Empty means the built-in colors.
func (ix *Index) ThemeID(p *Post) string {
	if id, ok := ix.postTheme[p]; ok {
		return id
	}
	return ix.siteTheme
}

// ThemeCSS returns the theme stylesheet with this ID.
func (ix *Index) ThemeCSS(id string) ([]byte, bool) {
	css, ok := ix.themes[id]
	return css, ok
}

// Tag returns published posts with this tag, newest first.
func (ix *Index) Tag(tag string) []*Post { return ix.byTag[tag] }

// Tags returns all tags, sorted.
func (ix *Index) Tags() []string { return ix.tags }

// TopTags returns the n most used tags. Callers must not change the slice.
func (ix *Index) TopTags(n int) []TagCount { return ix.counts[:min(n, len(ix.counts))] }

// Get returns the post with this slug, or nil.
func (ix *Index) Get(slug string) *Post { return ix.bySlug[slug] }

// Older returns the next older published post, or nil.
func (ix *Index) Older(p *Post) *Post {
	if i := slices.Index(ix.posts, p); i >= 0 && i+1 < len(ix.posts) {
		return ix.posts[i+1]
	}
	return nil
}

// Posts returns published posts, newest first. Callers must not change the slice.
func (ix *Index) Posts() []*Post { return ix.posts }
