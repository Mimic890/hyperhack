package server

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Mimic890/hyperhack/internal/auth"
	"github.com/Mimic890/hyperhack/internal/content"
	"github.com/Mimic890/hyperhack/internal/store"
	"github.com/Mimic890/hyperhack/internal/vault"
)

// adminPost is one row of the admin post list.
type adminPost struct {
	Title, Slug, When, StatusKey, EditURL string
}

// editorData is what the admin list, the post editor and the preview need.
type editorData struct {
	Key, Slug, Title, Description, Tags, Cover, Lang, Date, Time, Timezone string
	Draft                                                                  bool
	Body                                                                   string
	ErrorKey, ErrorText, Notice                                            string
	Posts                                                                  []adminPost
	Home, Markdown, Back                                                   string
}

var (
	editorSlugRe = regexp.MustCompile(`^[a-z0-9-]{1,100}$`)
	editorTagRe  = regexp.MustCompile(`^[\p{L}\p{N}_/-]{1,50}$`)
	editorLangRe = regexp.MustCompile(`^[a-z]{2}$`)
	editorDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	editorTimeRe = regexp.MustCompile(`^\d{2}:\d{2}(:\d{2})?$`)
	editorZoneRe = regexp.MustCompile(`^([+-])(\d{2}):(\d{2})$`)
)

var (
	editorNotices = map[string]string{"saved": "ed_ok_saved", "deleted": "ed_ok_deleted", "home": "ed_ok_home"}
	editorErrors  = map[string]string{"delete": "ed_err_save", "home": "ed_err_home"}
)

// editorRoutes registers the admin list, the post editor and the home.md editor.
func (p *pages) editorRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin", p.admin)
	mux.HandleFunc("GET /admin/{$}", p.admin)
	mux.HandleFunc("GET /admin/new", p.adminNew)
	mux.HandleFunc("GET /admin/edit", p.adminEdit)
	mux.HandleFunc("GET /admin/home", p.adminHome)
	mux.HandleFunc("GET /admin/stats", p.adminStats)
	mux.HandleFunc("POST /admin/save", p.adminSave)
	mux.HandleFunc("POST /admin/preview", p.adminPreview)
	mux.HandleFunc("POST /admin/delete", p.adminDelete)
	mux.HandleFunc("POST /admin/upload", p.adminUpload)
	mux.HandleFunc("POST /admin/home/save", p.adminHomeSave)
}

// freshAdmin refreshes the session user from PocketBase: a demoted or deleted
// admin must lose the admin area even while the local session is still alive.
func (p *pages) freshAdmin(w http.ResponseWriter, r *http.Request, a auth.Auth) (auth.Auth, bool) {
	u, err := p.auth.RefreshUser(r.Context(), a.User.ID)
	if errors.Is(err, auth.ErrUserGone) {
		p.clearCookie(w, cookieSession)
		p.adminDenied(w, r)
		return auth.Auth{}, false
	}
	if err != nil {
		p.log.Error("refresh admin user", "err", err)
		p.adminDenied(w, r)
		return auth.Auth{}, false
	}
	a.User = u
	if a.User.Role != store.RoleAdmin {
		p.adminDenied(w, r)
		return auth.Auth{}, false
	}
	return a, true
}

// adminPage guards a GET of the admin area: a signed-in admin, nobody else.
func (p *pages) adminPage(w http.ResponseWriter, r *http.Request) (auth.Auth, bool) {
	a, ok := p.authOf(r)
	if !ok {
		http.Redirect(w, r, "/login?next=/admin", http.StatusSeeOther)
		return auth.Auth{}, false
	}
	return p.freshAdmin(w, r, a)
}

// adminActor guards an admin POST before the body is read: rate limit, signed-in admin.
func (p *pages) adminActor(w http.ResponseWriter, r *http.Request) (auth.Auth, bool) {
	if p.limit(p.lim.admin, "admin")(w, r) {
		return auth.Auth{}, false
	}
	a, ok := p.authOf(r)
	if !ok {
		http.Redirect(w, r, "/login?next=/admin", http.StatusSeeOther)
		return auth.Auth{}, false
	}
	return p.freshAdmin(w, r, a)
}

// adminDenied renders the "not the admin" page.
func (p *pages) adminDenied(w http.ResponseWriter, r *http.Request) {
	d := p.data(r)
	d.Title, d.Text = "admin_denied_title", "admin_denied_text"
	p.accountPage(w, http.StatusForbidden, "message", d)
}

// adminAction guards a POST of the admin area: admin session, origin, body cap and
// the CSRF token of the session.
func (p *pages) adminAction(w http.ResponseWriter, r *http.Request, maxBytes int64) (auth.Auth, bool) {
	a, ok := p.adminActor(w, r)
	if !ok {
		return auth.Auth{}, false
	}
	if !p.formStartLimit(w, r, maxBytes) {
		return auth.Auth{}, false
	}
	if !csrfOK(r, a) {
		p.log.Warn("csrf check failed", "endpoint", r.URL.Path)
		p.errorPage(w, r, http.StatusForbidden)
		return auth.Auth{}, false
	}
	return a, true
}

// adminMultipart is adminAction for the image upload: ParseForm leaves multipart
// bodies unread, so the multipart form is parsed here and its csrf field checked.
func (p *pages) adminMultipart(w http.ResponseWriter, r *http.Request, maxBytes int64) (auth.Auth, bool) {
	a, ok := p.adminActor(w, r)
	if !ok {
		return auth.Auth{}, false
	}
	if !p.sameOrigin(r) {
		p.log.Warn("origin check failed", "endpoint", r.URL.Path)
		p.errorPage(w, r, http.StatusForbidden)
		return auth.Auth{}, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		p.errorPage(w, r, http.StatusBadRequest)
		return auth.Auth{}, false
	}
	csrf := ""
	if r.MultipartForm != nil && len(r.MultipartForm.Value["csrf"]) > 0 {
		csrf = r.MultipartForm.Value["csrf"][0]
	}
	if subtle.ConstantTimeCompare([]byte(csrf), []byte(a.CSRF)) != 1 {
		p.log.Warn("csrf check failed", "endpoint", r.URL.Path)
		p.errorPage(w, r, http.StatusForbidden)
		return auth.Auth{}, false
	}
	return a, true
}

// admin renders the post list: published, scheduled and draft posts.
func (p *pages) admin(w http.ResponseWriter, r *http.Request) {
	a, ok := p.adminPage(w, r)
	if !ok {
		return
	}
	d := p.adminList(r, a, r.URL.Query().Get("ok"), mapLookup(editorErrors, r.URL.Query().Get("err")))
	p.accountPage(w, http.StatusOK, "admin", d)
}

// adminList builds the list page data.
func (p *pages) adminList(r *http.Request, _ auth.Auth, ok, errKey string) pageData {
	d := p.data(r)
	d.Ed.Notice = mapLookup(editorNotices, ok)
	d.Ed.ErrorKey = errKey
	if p.vault == nil {
		return d
	}
	now := time.Now()
	for _, post := range p.vault.Posts() {
		status := "published"
		switch {
		case post.Draft:
			status = "draft"
		case post.Date.After(now):
			status = "scheduled"
		}
		when := ""
		if !post.Date.IsZero() {
			when = post.Date.Format("2006-01-02 15:04")
		}
		d.Ed.Posts = append(d.Ed.Posts, adminPost{
			Title: post.Title, Slug: post.Slug, When: when, StatusKey: "status_" + status,
			EditURL: "/admin/edit?key=" + url.QueryEscape(post.Key),
		})
	}
	return d
}

// adminNew renders the empty post editor.
func (p *pages) adminNew(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.adminPage(w, r); !ok {
		return
	}
	d := p.data(r)
	d.JS = append(d.JS, p.scripts["editor.js"].url)
	d.Ed.Slug = ""
	p.accountPage(w, http.StatusOK, "editor", d)
}

// adminEdit renders the editor for the post with this vault key.
func (p *pages) adminEdit(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.adminPage(w, r); !ok {
		return
	}
	post, raw, ok := p.findPost(r, r.URL.Query().Get("key"))
	if !ok {
		d := p.data(r)
		d.Title, d.Text = "ed_err_no_key", "ed_err_no_key_text"
		p.accountPage(w, http.StatusNotFound, "message", d)
		return
	}
	d := p.editorFromPost(r, post, raw)
	d.Ed.Notice = mapLookup(editorNotices, r.URL.Query().Get("ok"))
	d.Ed.ErrorKey = mapLookup(editorErrors, r.URL.Query().Get("err"))
	p.accountPage(w, http.StatusOK, "editor", d)
}

// findPost returns the parsed post and its raw file text for a vault key.
func (p *pages) findPost(_ *http.Request, key string) (*content.Post, []byte, bool) {
	if p.vault == nil || key == "" {
		return nil, nil, false
	}
	var post *content.Post
	for _, x := range p.vault.Posts() {
		if x.Key == key {
			post = x
			break
		}
	}
	if post == nil {
		return nil, nil, false
	}
	raw, err := p.vault.Read(key)
	if err != nil {
		return nil, nil, false
	}
	return post, raw, true
}

// editorFromPost fills the form from a parsed post.
func (p *pages) editorFromPost(r *http.Request, post *content.Post, raw []byte) pageData {
	d := p.data(r)
	d.JS = append(d.JS, p.scripts["editor.js"].url)
	e := &d.Ed
	e.Key, e.Slug, e.Title, e.Description = post.Key, post.Slug, post.Title, post.Description
	e.Tags = strings.Join(post.Tags, ", ")
	e.Cover = post.Cover
	if post.Lang != p.cfg.DefaultLang {
		e.Lang = post.Lang
	}
	e.Draft = post.Draft
	if !post.Date.IsZero() {
		e.Date = post.Date.Format("2006-01-02")
		if h, m, _ := post.Date.Clock(); h != 0 || m != 0 || post.Date.Second() != 0 {
			e.Time = post.Date.Format("15:04")
		}
		if name := post.Date.Location().String(); name != "UTC" {
			e.Timezone = name
		}
	}
	e.Body = bodyAfterFrontmatter(raw)
	return d
}

// bodyAfterFrontmatter returns the Markdown body of a post file.
func bodyAfterFrontmatter(src []byte) string {
	s := strings.TrimPrefix(string(src), "\ufeff")
	lines := strings.SplitAfter(s, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t\r\n") != "---" {
		return s
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t\r\n") == "---" {
			return strings.Join(lines[i+1:], "")
		}
	}
	return s
}

// adminHome renders the raw home.md editor.
func (p *pages) adminHome(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.adminPage(w, r); !ok {
		return
	}
	d := p.data(r)
	if p.vault != nil {
		if raw, err := p.vault.Read(vault.HomeKey); err == nil {
			d.Ed.Home = string(raw)
		}
	}
	d.Ed.Notice = mapLookup(editorNotices, r.URL.Query().Get("ok"))
	d.Ed.ErrorKey = mapLookup(editorErrors, r.URL.Query().Get("err"))
	p.accountPage(w, http.StatusOK, "homeedit", d)
}

// adminHomeSave writes home.md as is.
func (p *pages) adminHomeSave(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.adminAction(w, r, p.cfg.MaxPostBytes+editorOverhead); !ok {
		return
	}
	src := []byte(r.PostFormValue("content"))
	if int64(len(src)) > p.cfg.MaxPostBytes {
		http.Redirect(w, r, "/admin/home?err=home", http.StatusSeeOther)
		return
	}
	if err := p.vault.SaveHome(r.Context(), src); err != nil {
		p.log.Error("save home", "err", err)
		http.Redirect(w, r, "/admin/home?err=home", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/home?ok=home", http.StatusSeeOther)
}

// editorOverhead is the room for form fields around the post text.
const editorOverhead = 64 << 10

// editorValues reads the editor form fields.
func editorValuesFrom(r *http.Request) editorData {
	return editorData{
		Key: r.PostFormValue("orig"), Slug: r.PostFormValue("slug"), Title: r.PostFormValue("title"),
		Description: r.PostFormValue("description"), Tags: r.PostFormValue("tags"), Cover: r.PostFormValue("cover"),
		Lang: r.PostFormValue("lang"), Date: r.PostFormValue("date"), Time: r.PostFormValue("time"),
		Timezone: r.PostFormValue("timezone"), Draft: r.PostFormValue("draft") != "", Body: r.PostFormValue("body"),
	}
}

// editorLocation resolves the timezone form field: empty is UTC, "+03:00" is a fixed
// offset, anything else is an IANA zone name.
func editorLocation(tz string) (*time.Location, error) {
	switch tz {
	case "", "UTC":
		return time.UTC, nil
	}
	if m := editorZoneRe.FindStringSubmatch(tz); m != nil {
		hh, _ := strconv.Atoi(m[2])
		mm, _ := strconv.Atoi(m[3])
		if hh > 14 || mm > 59 || hh == 14 && mm != 0 {
			return nil, errors.New("offset out of range")
		}
		off := hh*3600 + mm*60
		if m[1] == "-" {
			off = -off
		}
		return time.FixedZone(tz, off), nil
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, err
	}
	return loc, nil
}

// parseEditorTags splits the comma separated tag field.
func parseEditorTags(s string) ([]string, bool) {
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		t := strings.ToLower(strings.TrimSpace(part))
		if t == "" || slices.Contains(out, t) {
			continue
		}
		if !editorTagRe.MatchString(t) {
			return nil, false
		}
		out = append(out, t)
	}
	return out, len(out) <= 20
}

// adminSave writes the post file: a new post, an update, or a rename when the slug changed.
func (p *pages) adminSave(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.adminAction(w, r, p.cfg.MaxPostBytes+editorOverhead); !ok {
		return
	}
	v := editorValuesFrom(r)
	orig := strings.TrimSpace(v.Key)
	fail := func(status int, key, text string) {
		d := p.data(r)
		d.JS = append(d.JS, p.scripts["editor.js"].url)
		d.Ed = v
		d.Ed.Key = orig
		d.Ed.ErrorKey, d.Ed.ErrorText = key, text
		p.accountPage(w, status, "editor", d)
	}
	slug := strings.ToLower(strings.TrimSpace(v.Slug))
	title := strings.TrimSpace(v.Title)
	switch {
	case !editorSlugRe.MatchString(slug):
		fail(http.StatusBadRequest, "ed_err_slug", "")
		return
	case title == "":
		fail(http.StatusBadRequest, "ed_err_title", "")
		return
	}
	cover := strings.TrimSpace(v.Cover)
	if cover != "" && !strings.HasPrefix(cover, "assets/") {
		cover = "assets/" + strings.TrimPrefix(cover, "/")
	}
	if cover != "" {
		if k, err := content.Classify(cover); err != nil || k != content.KindAsset {
			fail(http.StatusBadRequest, "ed_err_cover", "")
			return
		}
	}
	lang := strings.ToLower(strings.TrimSpace(v.Lang))
	if lang != "" && !editorLangRe.MatchString(lang) {
		fail(http.StatusBadRequest, "ed_err_lang", "")
		return
	}
	tags, okTags := parseEditorTags(v.Tags)
	if !okTags {
		fail(http.StatusBadRequest, "ed_err_tags", "")
		return
	}
	date, tm, tz := strings.TrimSpace(v.Date), strings.TrimSpace(v.Time), strings.TrimSpace(v.Timezone)
	loc, err := editorLocation(tz)
	if err != nil {
		fail(http.StatusBadRequest, "ed_err_tz", "")
		return
	}
	if date != "" && !editorDateRe.MatchString(date) {
		fail(http.StatusBadRequest, "ed_err_date", "")
		return
	}
	if tm != "" && !editorTimeRe.MatchString(tm) {
		fail(http.StatusBadRequest, "ed_err_time", "")
		return
	}
	// Check the wall time on its own first: an empty date is filled with "now" below.
	if tm != "" {
		layout := "2006-01-02T15:04"
		if len(tm) == 8 {
			layout = "2006-01-02T15:04:05"
		}
		if _, err := time.ParseInLocation(layout, "2000-01-01T"+tm, loc); err != nil {
			fail(http.StatusBadRequest, "ed_err_time", "")
			return
		}
	}
	if date != "" {
		layout, probe := "2006-01-02", date
		if tm != "" {
			layout, probe = "2006-01-02T15:04", date+"T"+tm
			if len(tm) == 8 {
				layout = "2006-01-02T15:04:05"
			}
		}
		if _, err := time.ParseInLocation(layout, probe, loc); err != nil {
			fail(http.StatusBadRequest, "ed_err_date", "")
			return
		}
	}
	// A published post with no date gets the current moment.
	if date == "" && !v.Draft {
		now := time.Now().In(loc)
		date, tm = now.Format("2006-01-02"), now.Format("15:04")
	}
	key := slug + ".md"
	if orig != "" {
		if dir := path.Dir(orig); dir != "." {
			key = dir + "/" + key
		}
	}
	if orig != key && p.postKeyExists(key) {
		fail(http.StatusBadRequest, "ed_err_exists", "")
		return
	}
	if p.vault != nil {
		for _, post := range p.vault.Posts() {
			if post.Slug == slug && post.Key != orig {
				fail(http.StatusBadRequest, "ed_err_exists", "")
				return
			}
		}
	}
	// Browsers post textarea line breaks as CRLF; the vault keeps LF files.
	body := strings.ReplaceAll(v.Body, "\r\n", "\n")
	src, err := content.Compose(content.Source{
		Title: title, Description: strings.TrimSpace(v.Description), Date: date, Time: tm, Timezone: tz,
		Tags: tags, Cover: cover, Lang: lang, Draft: v.Draft,
	}, body)
	if err != nil {
		p.log.Error("compose post", "err", err)
		fail(http.StatusInternalServerError, "ed_err_save", "")
		return
	}
	if int64(len(src)) > p.cfg.MaxPostBytes {
		fail(http.StatusBadRequest, "ed_err_big", "")
		return
	}
	if err := p.vault.Validate(key, src); err != nil {
		fail(http.StatusBadRequest, "ed_err_save", err.Error())
		return
	}
	if orig != "" && orig != key {
		err = p.vault.Rename(r.Context(), orig, key, src)
	} else {
		err = p.vault.SavePost(r.Context(), key, src)
	}
	if err != nil {
		p.log.Error("save post", "key", key, "err", err)
		fail(http.StatusInternalServerError, "ed_err_save", "")
		return
	}
	http.Redirect(w, r, "/admin/edit?key="+url.QueryEscape(key)+"&ok=saved", http.StatusSeeOther)
}

// postKeyExists reports whether a file already sits at this vault key.
func (p *pages) postKeyExists(key string) bool {
	if p.vault == nil {
		return false
	}
	_, err := p.vault.Read(key)
	return err == nil
}

// adminPreview renders the posted Markdown body and shows it on the preview page.
func (p *pages) adminPreview(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.adminAction(w, r, p.cfg.MaxPostBytes+editorOverhead); !ok {
		return
	}
	v := editorValuesFrom(r)
	lang := strings.ToLower(strings.TrimSpace(v.Lang))
	if lang == "" {
		lang = p.cfg.DefaultLang
	}
	d := p.data(r)
	d.Ed = v
	d.Ed.Back = "/admin/new"
	if v.Key != "" {
		d.Ed.Back = "/admin/edit?key=" + url.QueryEscape(v.Key)
	}
	if html, err := p.vault.Preview(v.Body, lang); err != nil {
		d.Ed.ErrorKey, d.Ed.ErrorText = "ed_err_save", err.Error()
	} else {
		d.Preview = html
	}
	p.accountPage(w, http.StatusOK, "preview", d)
}

// adminDelete moves the post file into .trash.
func (p *pages) adminDelete(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.adminAction(w, r, 16<<10); !ok {
		return
	}
	key := r.PostFormValue("key")
	if _, _, ok := p.findPost(r, key); !ok {
		http.Redirect(w, r, "/admin?err=delete", http.StatusSeeOther)
		return
	}
	if _, err := p.vault.DeletePost(r.Context(), key); err != nil {
		p.log.Error("delete post", "key", key, "err", err)
		http.Redirect(w, r, "/admin?err=delete", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin?ok=deleted", http.StatusSeeOther)
}

// adminUpload stores an image into assets/ and answers with its Markdown link:
// JSON for the editor script, a small page without JS.
func (p *pages) adminUpload(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.adminMultipart(w, r, p.cfg.MaxAssetBytes+editorOverhead); !ok {
		return
	}
	wantJSON := r.URL.Query().Get("json") == "1"
	fail := func(status int) {
		if wantJSON {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"upload"}`))
			return
		}
		p.errorPage(w, r, status)
	}
	f, hdr, err := r.FormFile("image")
	if err != nil {
		fail(http.StatusBadRequest)
		return
	}
	defer func() { _ = f.Close() }()
	if hdr.Size > p.cfg.MaxAssetBytes {
		fail(http.StatusRequestEntityTooLarge)
		return
	}
	key, err := p.vault.SaveAsset(r.Context(), hdr.Filename, f)
	if err != nil {
		p.log.Warn("save asset", "err", err)
		fail(http.StatusBadRequest)
		return
	}
	md := "![](" + key + ")"
	if wantJSON {
		writeJSON(w, struct {
			Markdown string `json:"markdown"`
			Key      string `json:"key"`
		}{md, key})
		return
	}
	d := p.data(r)
	d.Ed.Markdown = md
	p.accountPage(w, http.StatusOK, "uploaded", d)
}
