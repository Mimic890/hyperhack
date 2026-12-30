package server

import (
	"strings"
	"testing"
)

func TestUserMenu(t *testing.T) {
	s, pb, ml := accountsSite(t)
	ann := registerAndVerify(t, s, ml, "Ann", "ann@example.com", "very-secret-password-1")
	body := s.get("/", ann).Body.String()
	mustContain(t, body, `popovertarget="user-menu"`, `id="user-menu"`, `href="/account"`, `action="/logout"`, `name="csrf"`)
	if strings.Contains(body, `href="/admin"`) {
		t.Error("a reader's menu links to the admin panel")
	}
	adm := adminLogin(t, s, pb, ml)
	abody := s.get("/", adm).Body.String()
	mustContain(t, abody, `popovertarget="user-menu"`, `href="/admin"`, `href="/account"`, `action="/logout"`)
	acc := s.get("/account", adm).Body.String()
	main := acc
	if i := strings.Index(acc, `<main id="main">`); i >= 0 {
		if j := strings.Index(acc[i:], "</main>"); j >= 0 {
			main = acc[i : i+j]
		}
	}
	if strings.Contains(main, `href="/admin"`) {
		t.Error("the account page still links to the admin panel")
	}
	if strings.Contains(main, `action="/logout"`) {
		t.Error("the account page still has a sign-out form")
	}
	mustContain(t, main, `action="/account/logout-all"`, `action="/account/webdav/new"`)
	// Saved notices are toast sources now.
	// The link to the page already open is marked current (grey background like the theme rows).
	mustContain(t, acc, `<a href="/account" aria-current="page">`)
	if strings.Contains(acc, `<a href="/admin" aria-current="page">`) {
		t.Error("the admin link is marked current on /account")
	}
	admPage := s.get("/admin", adm).Body.String()
	mustContain(t, admPage, `<a href="/admin" aria-current="page">`)
	if strings.Contains(admPage, `<a href="/account" aria-current="page">`) {
		t.Error("the account link is marked current on /admin")
	}
	notice := s.get("/account?ok=name", adm).Body.String()
	mustContain(t, notice, `class="auth-status toast-src"`, "Name saved")
}

func TestMenuGlideOptIn(t *testing.T) {
	home := sget(t, "web/templates/layout.html")
	mustContain(t, home,
		`class="glide-select__spill"`,
		`class="lang-menu" id="lang-menu" popover data-glide="button"`,
		`class="user-menu-pop" id="user-menu" popover data-glide="a, button"`)
	post := sget(t, "web/templates/post.html")
	mustContain(t, post, `data-glide=".branched-menu__head, .branched-menu__item"`)
	js := sget(t, "web/static/glide.js")
	mustContain(t, js, "pointerover", "pointerleave", "glide-pill")
	css := sget(t, "web/static/css/select.css")
	mustContain(t, css, ".glide-select__spill", ".glide-pill")
}

func sget(t *testing.T, name string) string {
	t.Helper()
	b, err := webFS.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func TestFooterRepoLink(t *testing.T) {
	s, _, _ := accountsSite(t)
	mustContain(t, s.get("/").Body.String(),
		`<a class="foot-name" href="https://github.com/Mimic890/hyperhack" rel="noopener noreferrer">`)
}
