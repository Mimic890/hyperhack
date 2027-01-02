# hyperhack — project spec

Russian version: [SPEC.ru.md](SPEC.ru.md). Keep both files in sync.

Name: `hyperhack`.
A lightweight replacement for Ghost. Ghost is too heavy for one author.

## Goal

A light, fast blog for one author.
Posts are Markdown files in the vault folder.
The author writes in Obsidian and publishes by syncing the vault over WebDAV or editing the folder directly.

## Scope

### In scope (MVP)

- Main page.
- Post pages rendered from Markdown.
- Search over posts.
- "Newest" and "Popular" lists.
- Per-post metrics: view count (public), time on page (metric only).
- Estimated reading time on each post.
- Likes (a heart reaction on each post): anonymous with ALTCHA when accounts are off, one per signed-in user when accounts are on.
- Optional accounts: registration, sign-in, password reset, second factor, account page and the admin post editor (see Accounts, Editor).
- RSS feed.
- UI in English and Russian. Default language from `.env`, visitor switch in the top bar.
- `/metrics` endpoint and a Grafana dashboard.
- Analytics: permanent daily per-post stats and site-wide unique visitors in SQLite, browser timings (RUM), server latency history and the admin page `/admin/stats`.
- Structured logging with levels.

### Out of scope

- More roles than `user` and `admin`, and a multi-author workflow.
- A rich-text (WYSIWYG) editor; the editor works on Markdown source.
- Traffic analytics beyond the daily aggregates in Analytics (per-request logs, referrer analytics). Reverse proxy logs and Grafana cover them.
- Migration of old Ghost posts.

## Decisions

| Area | Decision |
|---|---|
| Users | One author. Public side is read-only. Optional accounts (PocketBase) add reader sign-in and one `admin` role; with accounts off the public side is read-only and likes are anonymous. |
| Backend | Go 1.27, latest stable (go1.27.5 on 2026-12-23). `go.mod`: `go 1.27` + `toolchain go1.27.5`. Builder image: `golang:1.27`. Check go.dev/dl before starting; Dependabot keeps it current. |
| Frontend | Server-side rendering with `html/template`. No framework. Minimal vanilla JS: votes, ALTCHA, auth forms and login window, view and time beacon, search palette, table of contents, copy and share buttons, post transitions, Mermaid diagrams (Pele), admin editor (slug, upload, delete confirm). |
| Accounts | Optional: `POCKETBASE_URL` enables PocketBase-backed accounts, SMTP mail, HMAC-hashed sessions in SQLite and the `/admin` post editor (admins only). Unset: auth routes `404`, likes anonymous. See Accounts, Editor. |
| Themes | Light and dark plus system, and three site colors (orange, blue, purple; blue by default) picked in a GlideSelect-style menu in the top bar. System theme by default until the visitor picks one. Both choices are stored in cookies (`theme`, `accent`) and rendered on the server (no inline JS); the menu is a form that posts to `/prefs`, so it works without JS. |
| Design | See Design. Fonts: Onest (text) and JetBrains Mono (code and heading markers), OFL, self-hosted, Latin + Cyrillic subsets. |
| Languages | Code, docs, UI: English. UI also in Russian. Default: `DEFAULT_LANG` (`en` / `ru`) in `.env`. Visitor dropdown in the top bar; the choice is stored in a cookie (the server must know it to render the page). Post text is not translated. |
| Storage | Vault folder on disk (`VAULT_DIR`, default `/vault`), bind-mounted read-write. WebDAV writes it. |
| Post format | One `.md` = one post. Metadata: Obsidian properties (YAML frontmatter). |
| Metrics | Prometheus text format on `/metrics`, scraped by VictoriaMetrics, Grafana dashboard. |
| Analytics | Daily aggregates in SQLite: per-post `daily_stats` and site-wide `daily_uniques` are permanent; browser timings (RUM) and server latency keep `ANALYTICS_RETENTION_DAYS`; searches keep `SEARCH_RETENTION_DAYS`. `/admin/stats` (admin only) shows 7/30/90-day windows. |
| Logs | `log/slog`, levels DEBUG / INFO / WARN / ERROR. |
| Deployment | Docker + Docker Compose. Image built by GitHub Actions. |
| Repository | Public, GitHub. License AGPL-3.0 (the author adds it when creating the repo). |

## Design

Applies to every page. Pages work without JS; JS only improves them.

### Colors

CSS custom properties. The theme mechanism does not change: `prefers-color-scheme`, cookie, `data-theme`.

| Token | Dark | Light | Role |
|---|---|---|---|
| `--bg` | `#0A0A0A` | `#FFFFFF` | page background |
| `--raise` | `#171717` | `#F5F5F5` | cards, code, menus |
| `--line` | `#262626` | `#E5E5E5` | borders, dividers |
| `--text` | `#EDEDED` | `#171717` | main text |
| `--muted` | `#A3A3A3` | `#5C5C5C` | metadata, captions |
| `--uv` | `#60A5FA` | `#1D4ED8` | accent: links, `#`, active states |
| `--ember` | `#60A5FA` | `#1D4ED8` | second accent: "New post", gradient end; the same blue by default |
| `--uv-soft` | `rgba(96,165,250,.18)` | `rgba(29,78,216,.10)` | background of active elements |

- The `--uv` → `--ember` gradient appears only in the reading progress bar.
- Text contrast is at least 4.5:1, checked in a test.
- Callouts keep `--text` on `--uv-soft`. Links and the phone featured label use `--uv` there, so the accent is checked against `--uv-soft` over `--bg` too; Google's accessibility audit likes these pairs at 4.5:1 or more.
- `--ember` text also goes on `--uv-soft` (the featured label), covered by the same test.

Site color: the `accent` cookie (`data-accent` on `<html>`, blue by default) picks one of three accent sets. Each set replaces `--uv`, `--ember` (the same color in every set) and `--uv-soft`; the neutral tokens stay as they are.

| Site color | Light `--uv` / `--ember` | Light `--uv-soft` | Dark `--uv` / `--ember` | Dark `--uv-soft` |
|---|---|---|---|---|
| orange | `#BA3A0C` | `rgba(186,58,12,.10)` | `#FB923C` | `rgba(251,146,60,.18)` |
| blue (default) | `#1D4ED8` | `rgba(29,78,216,.10)` | `#60A5FA` | `rgba(96,165,250,.18)` |
| purple | `#7C3AED` | `rgba(124,58,237,.10)` | `#A78BFA` | `rgba(167,139,250,.18)` |

- Every accent set holds the same 4.5:1 pairs as the default tokens (`TestTokenContrast`).
- The footer backlight palette follows the site color (see Footer backlight).

#### Own colors

The owner can change every token, for each theme: `theme` in `home.md` for the whole site, `theme` in a post's frontmatter for that post's page.

```yaml
theme:
  light:
    background: "#F6F5FB"
    text: "#1B1930"
    accent: "#5B3DE6"
  dark:
    background: "#101119"
    accent-soft: "#8B6CFF24"
```

- Names: `background` (`--bg`), `surface` (`--raise`), `border` (`--line`), `text` (`--text`), `muted` (`--muted`), `accent` (`--uv`), `accent-2` (`--ember`), `accent-soft` (`--uv-soft`).
- Value: a hex color `#rgb`, `#rgba`, `#rrggbb` or `#rrggbbaa`; the last two digits are opacity, as `accent-soft` needs. The `#` may be left out. A color with `#` goes in quotes: in YAML an unquoted `#` starts a comment, and the service warns about that case.
- Any color may be left out, and an empty value is no color. A post color wins over the `home.md` one, which wins over the built-in one.
- An unknown name, a bad value or a key other than `light` / `dark` → only that entry is ignored, WARN; a post stays published. Nothing but a validated hex color reaches the CSS.
- The service builds one stylesheet per color set, named by its content hash, and links it after `style.css`: `/static/theme/<hash>.css`. No inline styles, so the CSP stays as it is.
- Contrast of own colors is the owner's choice and is not checked. Code highlighting keeps its palette.

### Typography

- Text: Onest (OFL, Latin + Cyrillic), variable `woff2`, normal style, self-hosted in `static/fonts/` with `OFL-Onest.txt`.
- JetBrains Mono only for code and heading markers.
- Body 17px / 1.65, post text 18px / 1.72.
- Post title 54px / 1.05 / 800, letter-spacing −0.04em; 34px at ≤ 640px.
- Post h2 29px / 750, h3 22px / 700.
- No all-caps captions. Metadata is separated with `gap`, not with `·`.

### Shape and size

- Radius: cards 20px, code and callouts 14px, buttons 12px, chips `999px`.
- Minimum touch target 44px.
- Container `max-width: 1180px`, side padding 32px (16px at ≤ 640px).

### Motion

Everything is inside `@media (prefers-reduced-motion: no-preference)`. New CSS features go through `@supports`; without them the page still looks right.

1. Navigation is a normal browser page load: there is no `@view-transition` and no cross-document page transition. `transition.js` is the only blocking script in `<head>` (it runs before the first frame); CSP forbids inline styles, so stagger delays go through the CSSOM. Without JS nothing is hidden.
2. Reading progress on post pages: a 2px bar at the bottom of the top bar, gradient `--uv` → `--ember`, `animation-timeline: scroll(root)`.
3. Search palette: backdrop 120ms, window from `scale(.98)` and `opacity: 0` in 160ms.
4. Like: `scale(.94)` on press, the number moves from bottom to top when it changes.
5. Language menu: appears in 120ms.
6. Post title in the top bar: fades in and out in 160ms.
7. Mobile contents sheet: slides in from the right in 280ms `--ease-out` (`@starting-style`); with reduced motion it opens in place.
8. Press: buttons, icon buttons, tags, post cards and pager links dip to `scale(.96)` (pager 1px down) and come back. Colour and border changes on hover ease over 160ms with `--ease-out` `cubic-bezier(0.23, 1, 0.32, 1)`; durations are `--press` 120ms, `--fast` 160ms, `--enter` 280ms. Hover rules sit in `@media (hover: hover) and (pointer: fine)`.
9. Post cards (`.featured`, `.row`, `.card`) lean away from the pointer and grow to `scale(1.014)` with a 560ms `cubic-bezier(0.22, 0.61, 0.36, 1)` transform transition, so the card drags behind the pointer and settles slowly. The deferred `hover.js` (all pages) sets the transform through the CSSOM on `pointermove`: the shift is proportional to the pointer's offset from the card centre (up to 6px sideways and 3px vertically at the edge) and points away from it. It does not test the pointer media queries, because they are false in some desktop browsers: a touch pointer is skipped by its `pointerType`, and without the transition (reduced motion) the card snaps instead of gliding. The pointer leaving the card or the window clears the transform.

On load the page content enters in an always-on block (the content reveal below): the first screen starts 100px lower and fades in over 500ms with `page-in` as one sheet, with no stagger; blocks below the fold follow on scroll in waves 50ms apart. It runs under reduced motion, like the theme wave.

### Prefetch and loading bar

- Every HTML page sends `Speculation-Rules: "/speculation-rules.json"`; the file is fetched by the browser. Inline `<script type="speculationrules">` is not possible, the CSP forbids it. The rules prefetch same-origin pages on hover (`eagerness: moderate`) and skip `/prefs`, `/search*`, `/metrics*`, `/reindex*` and `/rss.xml`. The response is `application/speculationrules+json`, cached for an hour.
- `nav.js` (deferred, all pages) shows a 2px `--uv` bar at the very top of the viewport only when a same-origin link click is still waiting after 160ms; the bar creeps to 90% over 8s and disappears with the next page or on `pageshow`. External links, links with a target or download, `Ctrl`/`Cmd`/Shift/Alt clicks, `/prefs`, `/api/*` and `/rss.xml` (browsers download the feed, so no page change clears the bar) do nothing. With reduced motion the bar is a plain line without the creep. Most clicks never show it: the page is already prefetched.
- On touch screens (`pointer: coarse`) a deferred `prefetch.js` warms the cache for visible post links and `PREFETCH_AHEAD` links below after `requestIdleCallback`, one request at a time. It does nothing when `navigator.connection.saveData` is set, and cancels its queue and in-flight request on form interaction or `pagehide`.
- `prefs.js` intercepts the language form: the language button shows a busy state at once, the form posts to `/prefs` with the same Origin check, then fetches the same page in the new language and swaps the content in place, without a reload. Only text nodes whose value differs change; the post body (`.prose`) and script-built lists are skipped. Translated attributes (`title`, `aria-label`, `placeholder`, `lang`, `data-*` labels) are set directly. Changed text is replaced with one span per word that blurs in from above like BlurText (10px blur and opacity 0 → 1 over 380ms linear, 50px rise over 380ms with a slight overshoot, 60ms per word capped at 120ms) and then restored to plain text. Labels scripts built from the article data attributes (copy, back-to-top, wide toggle) and the language menu `aria-current` follow. Without JS the form still posts and redirects.
- HTML pages are `Cache-Control: private, no-cache` with `Vary: Cookie`, because the HTML carries the reader's language, theme and site color cookies.

### Responsive layout and accessibility

- Checked at widths 375, 768, 1280 and 1440.
- Visible `:focus-visible` on all interactive elements.
- Icons without text have `aria-label`.
- `aria-current`, `aria-expanded` and `aria-pressed` wherever there is state.

## Pages

### Top bar

- On all pages. Height 60px, `position: sticky`, background `--bg` at 82% with `backdrop-filter: blur(12px)`, bottom border `--line`.
- Left: logo in a 47×34px box (`object-fit: contain`), then site name 21px / 750. At ≤ 640px post pages hide the name (`body:has(article.post) .brand span`) and it stays in the link's `aria-label`, so the bar fits one row there; other pages keep the name.
- Logos come from `logo` in `home.md`: one path for all, or a map `light` / `dark` (top bar, per effective theme) and `favicon`. Each is an image inside `assets/` (svg, png, jpg, jpeg, webp, avif, gif); a leading `/` is dropped. A bad value or unknown key → only that entry is ignored, WARN. Fallbacks: a missing top bar logo takes the other one; the favicon takes `light`, then `dark`; then `assets/logo.svg` if the vault has it; then the built-in mark. With two top bar logos both `<img>` are in the page and CSS shows the one of the current theme, like the theme buttons. Files are compared by content: two keys that hold the same bytes are one picture, so the light and dark logos share one `<img>`, and a favicon that is one of the top bar logos goes into the page as a `data:` URL (SVG percent-encoded, other images base64, up to 8 KB) instead of a second request; a separate favicon, a missing file or a bigger one stays an `/assets/` link.
- On post pages at ≥ 1000px: the post title in the middle of the bar, 13px `--muted`, centered, at most two lines (`line-clamp: 2`), up to 36rem wide. It appears (160 ms fade) only after the page title has scrolled under the bar, so the two titles are never seen together; `post.js` watches the `h1` with an `IntersectionObserver`. Without JS it stays hidden. Below 1000px the bar has no title.
- Right, left to right: search button, theme and site color select, RSS link, Telegram, X and GitHub links, language dropdown (`en` / `ru`) last. With accounts on, an account button follows the language dropdown: an icon linking to `/login`, or a link to `/account` with the reader's name when signed in.
- Social links come from `telegram`, `x` and `github` in `home.md`. A missing or empty field → no button. Each value is an absolute `https` URL with a host and no credentials, at most 500 characters; anything else is ignored with WARN. The buttons have `rel="noopener noreferrer me"`. Without any of the three in `home.md`, GitHub falls back to `GITHUB_URL`. At ≤ 30rem the icon buttons narrow from 44px to 36px, so the bar with all links still fits 375px.
- Search button: on the main page a field-like button "Search posts" with the hint `Ctrl K`, width ≥ 220px, height 36px like the other top bar controls on a desktop (search field, theme chip, language and contents are all 36px tall, 44px at ≤ 640px). On other pages and at ≤ 640px: icon only. Without JS it is a link to `/search`. The deferred `topbar.js` (all pages) keeps the field open only while at least 32px separates it from the site name: it measures the name and the tools with the field at full width and adds `.compact-search` to the top bar otherwise, which gives the field the phone look (icon button, 44px).
- Language dropdown: a borderless button `RU ▾`, menu on `--raise`, radius 14px, shadow, active language in `--uv`.
- Theme and site color select: a GlideSelect chip (`glide-select`, the React Bits GlideSelect component ported to plain HTML, CSS and JS): 36px tall on a desktop like the other top bar buttons (44px at ≤ 640px), transparent with muted ink (hover and open take `--uv-soft` and `--text`), radius 12px, the current theme's icon (monitor / sun / moon) and a chevron in the same ink that turns 180° when open. Row labels keep `line-height` 1.35 so Cyrillic ascenders and descenders are not clipped in the 34px rows. Its native `popover` menu (right edge anchored to the chip, 6px gap, flips above when there is no room below) is 208px wide with 4px padding, radius 12px and pops out of the top-right corner (scale .95, opacity 0 → 1 in 180ms, leaves in 120ms). On the left a listbox holds the three theme rows — System, Light, Dark — 34px high, radius 8px, each with a check in `--uv` on the selected row; a highlight pill (9% `--text` over `--raise`) glides between rows with `translateY` over 220ms `var(--ease-out)` on hover, jumps on keyboard focus, rests at 60% tint on the selected row until the pointer enters the list and fades in on open. Right of a 1px `--line` divider, a column of three 34px swatch buttons aligned with the theme rows (20px dots: orange `#BA3A0C`, blue `#1D4ED8`, purple `#7C3AED`; the dark tokens in the dark theme via `light-dark()`); hovering the swatches glides a second pill (`.glide-select__spill`) down the column with the same 220ms motion and the picked cell's tint steps aside while it is live (`data-live`); the picked swatch gets the highlight cell and a 2px ring in its color around the dot (`aria-pressed`). Phones (≤ 640px) take the component's large size: 44px chip, 40px rows and swatches, 22px dots, 224px menu. A theme pick plays the 160ms label blur swap (`gs-swap`); both a theme pick and a color pick keep the menu open to preview the choices, with the open popover left in the View Transition snapshot. Keyboard: arrow keys and Home/End move focus and the pill, Enter/Space picks, Esc and a click outside close the popover. The select controls do not take `hover.js`'s lean.
- The select is a `POST /prefs` form: without JS the native popover still opens and the buttons send `theme` / `accent`; with JS `theme.js` intercepts the click, writes the cookies and applies the choice in place. With JS the popover is switched to manual mode and dismissed by `theme.js` itself (pointerdown outside or Escape) so a theme wave cannot close it: the document view transition puts its overlay over the page and native light dismiss would take the next rapid press on a row as an outside click. While a wave runs, outside presses are ignored and presses over the menu are hit-tested through the overlay to the option under the pointer, so rapid theme switching keeps working and the menu stays open. `theme.js` (blocking in `<head>`) also syncs both `theme` and `accent` cookies on `pagereveal`, `pageshow` and `DOMContentLoaded`. System is the absence of the `theme` cookie and of `data-theme` (`meta[name=color-scheme]` = `light dark`); picking System clears the cookie (`Max-Age=0`) even when the system shows the same scheme. A theme change whose effective scheme differs plays the existing wave from the picked row; a change that keeps the effective scheme (system ↔ the matching light or dark) applies at once. `prefs.js` keeps the select's translated `data-aria-theme`, `aria-label` and `title` in sync when the language switches in place.
- All other menu lists share that hover motion through `glide.js` (loaded on every page before `post.js`): menus opt in with `data-glide="<row selector>"` — the language menu (`button`), the account menu (`a, button`) and every contents tree (`.branched-menu__head, .branched-menu__item`). A `.glide-pill` (same 9% `--text` tint, radius 10px, 8px in contents, 220ms `transform`/`width`/`height` and 150ms fade) sits behind the hovered row, glides between rows, fades in on the first hover, hides on leave, close, scroll away or a fold, and follows the row when the menu resizes; static hover and current tints step aside while it is live (`data-glide-live`) and stay as the no-JS fallback under `@media (scripting: none)`. Contents head and top-level rows gain 8px horizontal padding offset by a negative margin so the pill has breathing room.

### Small buttons

All small buttons carry the React Bits SpecularButton effect: the like heart, share, code copy, back-to-top, wide toggle, pager links, search submit, error back link, palette and contents close, the top bar controls (search field/icon, theme chip, language, contents), the footer links, tag chips and the post cards (`.row` list entries on home/tag pages, `.card` search results, `.post-card` previous post; the home `.featured` block keeps its own BorderGlow). Every SpecularButton on every page (top bar, tags, rows, cards, post footer share, code copy, back-to-top, wide toggle, previous-post card) shares one rule: no idle light and no proximity glow — the rim lights only while the pointer is on the button or it is pressed. Tag pills, rows, search cards and the previous-post card clip their canvas to their own rounded shape so the rim and glow never spill past the pill/card; the row canvas is 12px wider on each side, matching the hover plate of `.row::before` (inset `0 -12px`, radius 12px), so its rim sits exactly on that plate, and the light is clipped to it. The row canvas uses explicit sizes (`left/right: -36px`, `width: calc(100% + 72px)`, `top/bottom: -24px`, `height: calc(100% + 48px)`) instead of auto: a replaced canvas with an auto axis takes its intrinsic size or aspect ratio, and its width/height attributes are multiplied by the backing ratio (1.5x on touch, 2x or more on desktop), so on a phone the canvas grew 1.5x and its clipped light stuck out far below the row. Tags and the top bar search field no longer carry their old hover/active accent border or tint (removed from the Interactions block): only the specular light marks hover and press there. Proximity uses the distance to the rounded box, not its bounding rectangle, so a pointer passing near the empty corners of a pill does not count as on the tag; after the pointer leaves, the light eases out at 10/s (about half a second), and a press adds 0.8 intensity that decays at 4/s. Each keeps its markup and CSS plus `.specular-button` and a `<canvas class="specular-button__light" aria-hidden="true">` (48px larger on every side, `z-index: -1` inside the button's own isolation, so the light sits above the button surface and under its text and icons). The deferred `specular.js` runs last on every page (it also finds the copy, back-to-top and wide toggle buttons `post.js` builds at run time) and ports the component's WebGL2 fragment shader and math unchanged (radius from computed `border-radius`, thickness 1.2, glow 1, shineSize 10, shineFade 34), except the base hairline: resting borders stay CSS. One shared WebGL2 context renders each button into its own small 2D canvas, so a post with many copy buttons never hits the browser's GL context limit. The line color is `--uv`, so the rim follows the theme and site color (`MutationObserver` on `data-theme` and `data-accent`).

There is no idle light and no proximity glow: resting borders stay CSS only and no longer change the light, and every button — bordered or not, on the home page or on a post page — behaves the same. It stays dark until the pointer is on its rounded shape (or a finger is on it); a press adds 0.8 intensity and widens the lobe (decaying at 4/s), and once the pointer leaves the light eases out at 10/s (about half a second) so it lingers a little without following a passing cursor. Clickable controls, tags and cards take `user-select: none`, so a long press or drag does not select their labels. On touch (coarse pointers) the backing canvas is capped at 1.5x device ratio, touch moves do not drive the light, and lifting the finger clears `press` and eases the level of the lit button out at 10/s (~half a second); only that button's canvas is marked dirty, so a tap never redraws every other button's canvas. Post rows and search cards (`.row`, `.card`) ignore touch presses completely — they are scroll containers, not controls, so dragging a finger across them never flashes their light. A touch drag of more than 8px cancels the light on any button immediately (the pointer is forgotten instead of waiting for `pointercancel`), and `press.js` removes its `.press` dip on the same 8px move so scrolling never twitches links or buttons. The global `*` reset sets `-webkit-tap-highlight-color: transparent` (Chrome's rectangular tap flash was showing over rounded buttons), and `:focus-visible` no longer forces `border-radius: 4px`, so the focus outline follows each button's own radius instead of squaring pills and cards. No React and no inline styles (CSP).

### Site color walk

Picking a site color walks the accent tokens from the current color to the picked one instead of jumping: the two colors are points on the color wheel and the 600ms run follows the straight chord between them in Oklab (smoothstep easing), so the page passes through the colors between. `theme.js` sets `data-accent` and the `accent` cookie at once, writes `--uv`, `--ember` and `--uv-soft` inline on `<html>` each animation frame (CSSOM, no inline styles in HTML; a `.accent-mixing` root class switches off the per-element colour transitions so they do not chase the tokens), and removes the inline tokens when it lands. `footfx.js` mixes its three footer palette colors along the same Oklab chord over the same 600ms; `specular.js` follows `accentmix` events and repaints the rims with the animated `--uv` (once at the end on touch). Picking the current color only rewrites the cookie.

### Main page

Built from blocks listed in `home.md`, a file in the vault root. The name is reserved: this file is not a post and stays out of the index, search, RSS, sitemap, `/llms.txt` and `/posts/<slug>.md`. A `home.md` in a subfolder is an ordinary post candidate. The name has no `_` because Remotely Save does not sync such files.

The file holds only YAML frontmatter with a `blocks` list and optional `theme` (see Design → Colors → Own colors), `logo`, `github`, `x` and `telegram` (see Top bar); its body is ignored. Blocks appear from top to bottom in file order. The file is read again on sync, like posts.

```yaml
---
blocks:
  - type: intro
    title: Long posts about self-hosting and Go.
    text: Notes from running my own infrastructure.
  - type: tags
    limit: 6
  - type: featured
  - type: posts
    group: year
  - type: popular
    limit: 4
    area: side
---
```

| `type` | Fields | Shows |
|---|---|---|
| `intro` | `title`, `text` (both optional) | Heading 46px / 800 and `--muted` subtitle, width ≤ 720px. Without both fields it renders nothing. |
| `tags` | `limit` (1–20, default 6) | Chip "All posts" and the most used tags: by number of published posts, ties by name. Each chip: `#` in `--uv`, name, post count in `--muted`. |
| `featured` | none | The latest post. Card on `--raise` with a `--line` border and a 20px radius. The cover fills the right side from edge to edge: 45% of the width, full card height, `object-fit: cover`. The text sits on the left, vertically centered, with 28/32px padding: "New post" in `--ember`, title 38px (30px on a phone; always below the 46px intro heading), description, date, reading time, tags. The date and the reading time sit on the right of the title while the row has room for both (`.featured-head.both`); when only the reading time fits, it stays on the right and the date returns under the title (`.featured-head.time`); otherwise both stay under the title. The deferred `featured.js` measures the title, the date and the reading time and picks the mode. No cover: text at full width. On a phone (≤ 640px) there is no cover at all: CSS hides it and the `<picture>` source for that width is a 1x1 transparent GIF, so the cover file is never fetched; the post page still shows its banner. |
| `posts` | `group: year \| none` (default `none`), `limit` (1–100, default `PAGE_SIZE`) | Post list with pagination. Row: date on the left (92px), title 21px / 650 with `--muted` description, reading time on the right. With `year`: year headings 40px / 800 with the year's post count in this list as words ("5 posts"; Russian "1 пост / 2 поста / 5 постов"), and dates without the year. |
| `popular` | `limit` (1–10, default 4) | Numbered list (1, 2, 3…). Under each title: an eye icon with views in the `POPULAR_DAYS` window, then a pink filled heart icon with the current like count, icons at text size, a wider gap between views and likes. Each icon has a visually hidden label. No RSS link: the top bar has one. |

- `area: main | side` on any block, default `main`. `side` is a right column of 300px at ≥ 860px; below that, side blocks go after the main ones.
- Text fields are a string or a map by language: `title: {ru: "…", en: "…"}`. Language keys are two lower-case letters. No entry for the UI language: the first one in the file.
- Plain text only, escaped by the template. `title` ≤ 200 characters, `text` ≤ 500. At most 20 blocks; the rest are ignored with WARN.
- No `home.md`, invalid YAML, no `blocks` or none of them valid → default set: the example above without `intro` text, and WARN.
- Unknown or missing `type` → the block is skipped, WARN. An invalid or unknown field → only that field is ignored, WARN; the block keeps its other fields and the defaults, so an `intro` keeps its title when its `text` is broken. An empty value, also for one language in a map, is no text. A number or `true`/`false` is taken as its text.
- WARNs repeat only when the file changes, not on every scan.
- Only the first `posts` block is used, since a page has one pagination; others are skipped with WARN.
- The `featured` post does not repeat in `posts`, on any page.
- Page 2+ shows only the `posts` block and pagination. Without a `posts` block, `/?page=2` is `404`.
- One `h1` per page: the `intro` title, else the site name, visually hidden.
- Footer backlight on every page with the footer (home, post, tag, search, error): `layout.html` always renders `<canvas class="foot-fx" aria-hidden="true">` and the deferred `footfx.js` is in the base script list; it runs the React Bits GradientASCII component ported to plain JavaScript — the four WebGL2 shaders (field, glyphs, halo blur, composite) and the settings from its usage example: shape `rise`, colors `["#ff5d00","#ffffff","#ffffff"]` for the orange site color (the palette follows the site color and the theme: blue dark `["#3b82f6","#ffffff","#ffffff"]` / light `["#60a5fa","#2563eb","#1e3a8a"]`, purple `["#a855f7","#ffffff","#ffffff"]` / `["#c084fc","#9333ea","#581c87"]`, orange light `["#ff9a5c","#e2570a","#8a2c02"]`; with `lightMode: true` in the light theme so the glyphs draw as dark-gray ink `#2b2b2e` at 1.7× alpha, readable on white), characters ` =+xX0S8#@`, cellSize 20, density 0.55, glyphOpacity 0.6, glow 0, softness 1, scale 1.05, flow 0, speed 1, gradientOpacity 0.8, grain 0.06, mouse scramble, clickEffect none, intro, lightMode false; no React and no inline styles (CSP). The canvas is not tied to the content column or the footer width: it is viewport-wide on every screen (`100vw`, with `html { overflow-x: clip }` so the scrollbar does not add a horizontal scroll). The side fade lives in the field shader, because a CSS mask on the WebGL canvas blanked it in some desktop browsers: 10% per edge above 900px for a smooth falloff to the screen edge, and off (`uFade = 0`) up to 900px so the dome reaches the edges there. `.foot` sets `--foot-space: clamp(56px, 12.6vw, 18vh)` and uses it as its bottom padding, so the smaller the screen the smaller the gap under the footer row; on desktop (`min-width: 901px`) it halves to `clamp(56px, 6.3vw, 9vh)`; the canvas height is `2.5 × --foot-space`, so the crown of the ASCII dome reaches the footer row and peeks up in the empty gap between the site name and the links, and the footer elements never overlap the effect. It renders only while on screen (`IntersectionObserver`) and pauses in a hidden tab (`document.hidden`), as the original does; unlike the original it ignores `prefers-reduced-motion` and always runs the intro, flow, grain and mouse scramble, so the effect works in every desktop browser (readers' desktop browsers report `reduce`). On a theme or site color change the palette swaps and the frame is repainted (`MutationObserver` on `data-theme` and `data-accent`). The asset is ~29 KB (~9 KB gzipped) and cached like the rest of `/static`; without JS or WebGL2 `.foot-fx` shows a radial gradient in `--uv` as a fallback. The footer name itself is a link to the project repository (`https://github.com/Mimic890/hyperhack`, `rel="noopener noreferrer"`), muted like before and underlined in `--text` on hover and focus.

### Post page

- Markdown from the vault folder rendered to HTML.
- Banner: the cover (`cover`) above the title at full window width, height `min(48vh, 460px)`, 260px at ≤ 640px, `object-fit: cover`, no rounded corners. Its lower part fades into `--bg`: a gradient `transparent 30%` → `--bg 100%` over the image, and `backdrop-filter: blur(14px)` under the mask `linear-gradient(to bottom, transparent, #000 70%)` in the lower 45%. The `<img>` keeps `width`/`height`, `fetchpriority="high"` and `decoding="async"`; `media.js` fades it in on load (opacity from 0 over 160ms, no fade with reduced motion). No cover: no banner.
- Post header: aligned to the centered text column, overlaps the banner by 150px (100px at < 1000px); no overlap without a banner. Order: tags, title, metadata (date, `updated` if set, reading time, views). Over a banner the metadata is `--text` and the title has a `--bg` halo (`text-shadow`), so both stay readable on any cover.
- Column: the text column and post header sit in a centered 760px reading column (760px = `calc(100vw - 64px)` down to 824px, then full width minus gutters); there is no side table of contents column any more.
- Wide reading: from 1000px `post.js` adds a `.wide-toggle` button in the bottom-right corner (44px, expands/shrinks icon, `aria-pressed`; the back-to-top button appears above it); it toggles `.wide` on the article, which drops the 760px cap and stretches the head and body to 90vw (5vw margins from the screen edges); the button is hidden below 1000px. It also switches prose `img` `sizes` to `90vw` and back to the 760px set.
- Table of contents: built on the server from h2–h4, which already have ids. A tree: h3 indented 30px, h4 46px with a smaller font. Each item has a 2px `--line` line on its left. Active item: `--text`, `--uv` line, weight 600; its parent h2 is `--text` too.
- Desktop contents (from 1000px): a `.toc-rail` fixed at the right edge, vertically centered: one 1.5px horizontal tick per heading, 8px pitch, right-aligned and sized by level (h2 14px, h3 10px, h4 7px; muted at 55% opacity). The hovered tick grows 8px wider and 1px thicker in `--uv`; its nearest neighbours grow half and the next pair a quarter (`--grow` through the CSSOM), easing over 240ms `--ease-out`. Hovering or keyboard-focusing opens the `.toc-pop` card to the left (inherits the tree above; `--raise`, 1px `--line`, radius 14px, shadow, max-height `min(68vh, 520px)` with scroll, 220–300px wide), anchored to the hovered tick within the viewport with a triangular pointer at that tick (`.toc-pop::after`, arrow position in `--arrow-y`); the 12px padding bridges the gap so the pointer can move into the card from any tick.
- Phone contents (below 1000px): the top bar gets an outline button (`.toc-toggle`, only on posts with headings, hidden without JS) that opens the `<dialog class="toc-sheet">` outline: a right-anchored side sheet 82vw wide (max 460px), full height, rounded left corners, header "Contents" with a 44px close button, tree with 44px touch targets. The button sits last in the top bar (rightmost). A link, the close button, Esc, the backdrop or a right swipe past a third of the sheet closes it; the sheet follows the finger while dragging. Without JS the `<details>` "Contents" above the text remains as the fallback and is hidden when scripting is enabled.
- Active state: `post.js` marks the active tick and every tree copy (details, popup, sheet): the last heading that has reached the top bar (+32px), where a contents link puts it; at the end of the page the last visible heading. A clicked item stays active until the reader scrolls (wheel, touch, key), so a short section does not hand it to the next heading. No headings: no contents, no button.
- Heading markers: `##` hangs in the margin left of h2 and `###` left of h3. CSS `::before`, not text; JetBrains Mono, `--uv`, opacity 0.6 and 0.45. Brighter on hover; a click copies the link to the section (JS). None below 1000px.
- Code blocks and callouts: see Content features.
- Post footer: "Was this post helpful?", then the like button — the same box as the other footer controls (`vote`: 44px high, 12px radius, `--line` border, `--raise` background, `--muted` icon, 18px heart outline that fills pink `#ff4d6d` when liked, count in `--text`) with `.specular-button` and its light canvas, so hover and press use exactly the same rim animation as every other button on the site. `aria-pressed` reflects the state, the accessible label is "Like, N", and the count is formatted. The button is disabled without JS. With accounts off, one like per visitor behind ALTCHA, clicking again removes it, a failed vote leaves the state unchanged and shows the error status. With accounts on, only a signed-in user can like (one like per user per post, clicking the pressed heart removes it) and ALTCHA is not used for votes; a guest sees the same button inside a form that opens `/login` (a `<dialog>` login window when JS runs), and `POST /api/vote` without a session answers `401` JSON. Dislikes are gone. On the right, "Share" as a 44px icon button (three linked dots, the label in `aria-label` and `title`): `navigator.share()` with title and URL when available, otherwise copies the URL, and the icon turns into a check mark in `--text` for 1.5 s; "Link copied" goes only to a visually hidden `role="status"`. No button without JS. Below, a "Previous post" card (the next older one, if any) capped at 420px wide (full width on phones); the logo in the top bar already returns to all posts. Card: min height 64px, padding 12px 18px, radius 16px, title at most two lines. At ≤ 640px the question takes its own row, the buttons and "Share" the next.

## Configuration

All settings and secrets come from environment variables (`.env`).
The repo has `.env.example` only. Real values never go into the repo.

Proposed variables (final names set during implementation):

| Variable | Purpose |
|---|---|
| `SITE_NAME`, `SITE_URL` | Site name and public URL. |
| `AUTHOR_NAME` | Optional. Author in JSON-LD and RSS. Default: `SITE_NAME`. |
| `DEFAULT_LANG` | UI language and default post language: `en` or `ru`. Default `en`. |
| `GITHUB_URL` | GitHub link in the top bar when `home.md` sets no social links. |
| `DEV_MODE` | Optional, `true` / `false`, default `false`. Dev site only: allows an `http` `SITE_URL` and drops `upgrade-insecure-requests` from the CSP there. Without it an `http` `SITE_URL` is a startup error, so production is always https. |
| `REINDEX_TOKEN` | Token for `POST /reindex`. |
| `ALTCHA_HMAC_KEY` | ALTCHA secret. |
| `POCKETBASE_URL` | Optional. Enables accounts: URL of the PocketBase service, e.g. `http://pocketbase:8090`. Empty or unset turns accounts off. When set, the variables below are required. |
| `POCKETBASE_SUPERUSER_EMAIL`, `POCKETBASE_SUPERUSER_PASSWORD` | PocketBase superuser; required with accounts. The password must not contain `change-me`. |
| `AUTH_SECRET` | HMAC key for session tokens, email links and codes; required with accounts, at least 32 bytes, the placeholder is rejected. |
| `SESSION_TTL_DAYS`, `SESSION_RENEW_DAYS` | Optional. Session lifetime and renewal window in days. Defaults: `7`, `2`. `SESSION_TTL_DAYS` 1–365; `SESSION_RENEW_DAYS` 1–364 and smaller than the TTL. |
| `SMTP_HOST`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` | Required with accounts. SMTP server, username, password (the placeholder is rejected) and From address: one address, optional display name. |
| `SMTP_PORT`, `SMTP_TLS_NAME` | Optional. `SMTP_PORT` default `587`, 1–65535; `465` is implicit TLS, any other port requires STARTTLS. `SMTP_TLS_NAME` is the certificate and EHLO name when the dial host differs from the public name; default `SMTP_HOST`. |
| `RATE_LIMIT_AUTH` | Per-client limit on sign-in, registration, password reset and account forms. Default: `30/15m`. |
| `RATE_LIMIT_ADMIN` | Per-client limit on admin POSTs (save, preview, upload, delete, `home.md`). Default: `120/1m`. |
| `READING_WPM` | Words per minute for estimated reading time. Default: `200`. |
| `LOG_LEVEL`, `LOG_FORMAT` | Log level and format (`json` / `text`). Defaults: `info`, `json`. |
| `DATA_DIR` | Directory for SQLite (`hyperhack.db`). Default: `/data`. |
| `VAULT_DIR` | Vault folder: posts, assets and `home.md`. Default: `/vault`. |
| `RATE_LIMIT_VOTE`, `RATE_LIMIT_BEACON`, `RATE_LIMIT_REINDEX` | Per-client limits on write endpoints. Defaults: `10/1m`, `30/1m`, `5/1m`. `/api/rum` shares `RATE_LIMIT_BEACON`. |
| `RATE_LIMIT_DAV` | Per-client limit on `/dav/`. Default: `600/1m`. |
| `POPULAR_DAYS` | "Popular" window. Default: `30`. The list size is the `limit` of the `popular` block. |
| `ANALYTICS_RETENTION_DAYS` | Days kept for browser timings (`rum`) and server latency (`http_daily`). Default: `90`, 1–3650. |
| `SEARCH_RETENTION_DAYS` | Days kept for stored search queries. Default: `90`, 1–3650. At most 10 000 rows. |
| `PAGE_SIZE` | Posts per page in the `posts` block (unless its `limit` is set) and tag pages. Default: `10`. |
| `RSS_LIMIT` | Posts in the RSS feed. Default: `20`. |
| `DEFAULT_OG_IMAGE` | Optional. Preview image for pages and posts without `cover`: a file inside `assets/`, same rules as `cover`. |
| `INDEXNOW_KEY` | Optional. Enables IndexNow pings. 8–128 characters `a-z A-Z 0-9 -`. Served at `/<INDEXNOW_KEY>.txt`. |
| `RATE_LIMIT_SEARCH` | Search limit per client. Default: `30/1m`. |
| `VISITOR_SECRET` | HMAC key for the daily visitor hash, ≥ 32 bytes. |
| `ALTCHA_EXPIRES`, `ALTCHA_MAX_NUMBER` | Challenge lifetime and difficulty. Defaults: `5m`, `100000`. |
| `METRICS_ALLOW`, `REINDEX_ALLOW` | CIDRs allowed to call `/metrics` and `/reindex`. Default: empty (deny everyone); list the scraper or operator addresses explicitly. |
| `MAX_POST_BYTES`, `MAX_ASSET_BYTES`, `MAX_OBJECTS` | Vault content limits: file sizes, and `MAX_OBJECTS` = files read per scan. Defaults: 1 MiB, 50 MiB, 10 000. |
| `TRUSTED_PROXIES` | Proxy IPs/CIDRs allowed to set `X-Forwarded-For`. Default: loopback (`127.0.0.0/8`, `::1/128`), so a Caddy on the same host works out of the box; set the Compose gateway or network subnet when Caddy runs in Docker. |

## Deployment

- The service runs in Docker and starts with Docker Compose.
- GitHub Actions builds the image and pushes it to GHCR (`ghcr.io`). Every tag pushes `:x.y.z`; `:latest` always follows the newest tag; `:stable` moves only on major releases (`x.0.0`, starting from `1.0.0`).
- `docker-compose.yml` is for production: it only pulls the released image from GHCR, with no `build:`, and pins the latest release. Local builds use `compose.dev.yml` (extends the production service, adds `build: .`, image `hyperhack:dev`), run only with `docker compose -f compose.dev.yml`. No `docker-compose.override.yml`: Compose loads it automatically, so it would reach production.
- Compose uses bind mounts to subfolders (`./data`, `./vault`). No named volumes. `./vault` is mounted read-write and owned by `10001:10001`, so WebDAV can write to it.
- Optional accounts add a `pocketbase` service under the Compose profile `accounts` (`docker compose --profile accounts up -d`): image `ghcr.io/muchobien/pocketbase:0.44.0`, data in `./data/pb` owned by `10001:10001`, published on `127.0.0.1:8090` only. The image creates the PocketBase superuser from `PB_ADMIN_EMAIL` / `PB_ADMIN_PASSWORD`, which Compose sets from `POCKETBASE_SUPERUSER_EMAIL` / `POCKETBASE_SUPERUSER_PASSWORD`. The service reaches PocketBase on the Compose network; the browser never talks to it.
- The service port is not published to the internet: localhost, Docker network or mesh IP only. The reverse proxy (Caddy) handles TLS.
- The agent writes `.gitignore` (at least: `.env`, `data/`, build output).
- Domain: from `SITE_URL`.
- `demo/compose.yml` is a local demo: built from the checkout, port on `127.0.0.1:8080` only, `./vault` mounted read-only at `/vault`, SQLite on tmpfs owned by the container user, public demo secrets. Never for production.
- `Caddyfile.minimal.example` runs on the stock `caddy` image: same routes and blocks as `Caddyfile.example`, without the plugins.
- The repo has `Caddyfile.example` for this service with domain `example.com`: reverse proxy to the service, `/metrics` and `/reindex` blocked. No `/assets/*` handler: assets are served by the service through `reverse_proxy`. README shows the same block.
- The site has no `/_/` route (`404`). Both Caddy examples never proxy PocketBase: its panel calls `/api` at its own origin root, which would collide with the site API and expose PocketBase's API to the browser. Reach the panel on its own hostname behind Authelia or another forward-auth proxy (double login: Authelia, then the PocketBase superuser), or over SSH with `ssh -L 8090:127.0.0.1:8090 host`, since Compose publishes PocketBase on `127.0.0.1:8090` only. The browser never reaches PocketBase through the blog domain.

## Vault layout

- The vault folder `VAULT_DIR` (default `/vault`) is the single content source, bind-mounted read-write.
- `assets/` — all assets: covers, images in posts, with the extension allowlist `png jpg jpeg webp avif gif svg mp4 webm`. Decided.
- `assets/logo.svg` — site logo in the top bar and favicon when `home.md` sets no `logo` (see Pages → Top bar). Without both the service shows a built-in mark.
- `home.md` — optional main page blocks, in the root only (see Pages → Main page).
- Posts are `.md` files anywhere except `assets/`; `home.md` counts only in the root (see Posts).
- Files and folders whose name starts with `.` or `_` are ignored (same rule as Remotely Save). Symlinks are not followed.
- `.trash/` holds posts deleted in the editor, named `<YYYYMMDD-HHMMSS>-<name>` (`-2`, `-3`… on a clash). It is never scanned and never cleaned.

### Posts

- Every `.md` file in the vault is a post candidate, at any depth, except `assets/`, ignored paths (`.` / `_`) and `home.md` in the root.
- Folders are for the author only. They do not affect the URL.
- URL: `/posts/<slug>`. The slug comes from frontmatter or the file name, so moving a file does not break links.
- No numbering. Order comes from `date`.
- A file without valid frontmatter (`title` + `date`) is skipped with WARN. Templates and helper notes go to `_templates/` or another `_` folder, so they are not synced.

### Vault folder and assets

- The service reads `VAULT_DIR` directly and WebDAV writes it; nothing is copied.
- Compose layout (bind mounts only, no Docker volumes):
  ```
  hyperhack/
  ├── docker-compose.yml
  ├── .env
  ├── data/    # DATA_DIR: SQLite
  └── vault/   # VAULT_DIR: content, owned by 10001:10001, writable
  ```
- `/assets/*` is served by the service itself and only for files referenced by published content (see Assets); Caddy does not serve assets, `.md` files or other vault paths.
- WebDAV at `/dav/` exposes the whole vault when accounts are on and the admin has created a personal WebDAV password on `/account` (see WebDAV).
- A missing or unreadable vault folder fails the first scan: `ERROR` log and exit code 1. An empty vault serves an empty site.

Rejected: Redis. One instance, few posts: in-memory index, Go maps for rate limits, SQLite for counters, disk + OS page cache for files are enough.

## Post format

Metadata: Obsidian properties — a YAML block between `---` at the top of the file.

```markdown
---
title: Leaving Ghost
description: Why Ghost is heavy and what I wrote instead
date: 2026-11-03
time: 09:00
timezone: Europe/Moscow
updated: 2026-11-05
tags:
  - go
  - selfhost
cover: assets/covers/ghost.webp
slug: leaving-ghost
lang: en
draft: false
---

Post text…
```

| Field | Type | Required | Purpose |
|---|---|---|---|
| `title` | string | yes | Post title. |
| `description` | string | no | Short summary: post list, RSS, meta tags, link previews in Telegram and search engines. |
| `date` | date | yes, not for drafts | Publish date, `YYYY-MM-DD`. Sort key for "Newest". A draft may omit it. |
| `time` | time | no | Time of day, `HH:MM` or `HH:MM:SS`. Empty means `00:00`. |
| `timezone` | string | no | IANA zone such as `Europe/Moscow` or offset `±HH:MM`. Empty means UTC. |
| `updated` | date | no | Last update date. Shown on the post and in RSS; uses `time` and `timezone` too. |
| `tags` | list | no | Tags. |
| `cover` | string | no | Cover path inside `assets/`. |
| `slug` | string | no | URL part. Default: from the file name. |
| `lang` | string | no | Post language, ISO 639-1 (`en`, `ru`). Default: `DEFAULT_LANG`. Used in `<html lang>`, RSS, meta tags. |
| `draft` | bool | no | `true` — not published. Default `false`. |
| `theme` | map | no | Colors of this post page over the site ones. See Design → Colors → Own colors. |

Rules:

- `date` is `YYYY-MM-DD`, `time` is `HH:MM` or `HH:MM:SS` (empty = `00:00`) and `timezone` is an IANA zone such as `Europe/Moscow` or an offset like `+03:00` (empty = UTC). `updated` uses the same `time` and `timezone`.
- Legacy `date: 2026-11-03T20:59` and RFC3339 values still parse. An inline time without a timezone keeps working as UTC and logs a WARN when the post is indexed; old posts are not rewritten. An inline time together with a `time` field is an error.
- The post page renders the moment as `<time datetime="YYYY-MM-DDTHH:MM:SS±HH:MM">` with the author's date and `HH:MM` when `time` is not empty; `post.js` rewrites the text in the reader's browser timezone (`Intl.DateTimeFormat`, the author string stays in `title`). Without JS the author's time stays. Date-only posts keep the plain `<time datetime="YYYY-MM-DD">` date as before.
- A draft may have no `date` at all (zero date; it stays hidden). A published post without a date is skipped.
- A `date`/`time` in the future hides the post and its assets from the site, RSS and search until that moment. The vault checks for due posts every 30 seconds and publishes them without a restart.
- No `title`, a published post without `date`, or invalid YAML → post skipped, WARN log.
- Invalid `date`, `time`, `timezone`, `updated`, `slug`, `lang` (not two lower-case letters), `cover` (not an allowed file in `assets/`) or `draft` → post skipped, WARN log.
- Slug from the file name: lower case, Russian letters transliterated (`ж` → `zh`, `х` → `kh`, `щ` → `shch`, `ъ` and `ь` dropped), any other character run → `-`. Heading anchors use the same rule. The editor never writes a `slug` field: the file name is the slug.
- `tags`: lower-cased (`Go` → `go`), duplicates merged. Letters of any script, digits, `-`, `_`, `/`; 1–50 characters each; at most 20 per post. Anything else → post skipped, WARN log.
- Two posts with one `slug` → the first by vault path wins, the second is skipped, ERROR log.
- Unknown fields are ignored. Obsidian can add its own.
- README describes every field in this table.

## Publishing from Obsidian

- The blog has its own Obsidian vault. Personal notes never reach the blog vault.
- Obsidian syncs the vault over WebDAV with the Remotely Save plugin (WebDAV target: URL `https://<site>/dav/`, any username, password = the personal WebDAV password from `/account`), or the author edits the vault folder directly.
- The Remotely Save remote prefix stays empty: `/dav/` is the vault root.
- Remotely Save encryption is off for this vault. Otherwise the service cannot read the files.
- Remotely Save does not sync files and folders whose name starts with `.` or `_`.
- Changes appear within about a second; `/reindex` is not needed.

### Obsidian settings ("Files and links")

| Setting | Value |
|---|---|
| Use [[Wikilinks]] | off |
| New link format | absolute path in vault |
| Default location for new attachments | folder specified below → `assets` |

With these settings an image is inserted as standard Markdown: `![](assets/abstract-5.jpg)`.
The renderer supports standard Markdown links only. Wikilinks (`![[…]]`) are not supported.
A path `assets/…` in a post maps to `/assets/…` on the site.
README describes these settings.

Proposed: if a post contains `![[`, log WARN so the author sees the wrong link.

## Content sync

The vault folder is the single content source.

- The `fsnotify` watcher covers every vault folder except names starting with `.` or `_`; new folders are watched as they appear.
- File events are debounced for 300 ms, then the whole folder is scanned. A safety full scan runs every 10 minutes.
- `POST /reindex` forces an immediate scan: `204` done, `401` bad token, `403` address not in `REINDEX_ALLOW`, `503` scan failed. It is called over the private network (blocked on the public domain), so a post appears at once.
- A file's version is its size + modification time in nanoseconds. Only changed files are re-parsed; an asset change re-parses all posts.
- IndexNow pings on new, changed and removed posts, only when `INDEXNOW_KEY` is set and not on the first load.
- The first scan must succeed: a missing or unreadable vault folder → `ERROR` log, exit code 1. An empty vault serves an empty site. `/healthz` is `503` until the first scan finishes.
- Reads go through `os.Root`; `..` and symlinks cannot escape the vault.
- `MAX_POST_BYTES` and `MAX_ASSET_BYTES` skip oversize files with WARN. `MAX_OBJECTS` bounds how many files are read per scan, with one WARN when truncated.
- The vault also checks every 30 seconds for scheduled posts whose date has arrived and rescans when one is due, so the post appears without a restart.

## WebDAV

- `golang.org/x/net/webdav` serves the whole vault at `/dav/` (subtree). The route is mounted only when accounts are on; while the admin has no personal WebDAV password it answers `404` (with accounts off `/dav/` is `404` too). There is no shared password in the environment.
- The admin manages the personal WebDAV password on `/account` (`POST /account/webdav/new`, `POST /account/webdav/clear`): the server generates 32 random bytes (43-char base64url token), shows it once, and stores only HMAC-SHA256(AUTH_SECRET, `webdav` + password) in SQLite `webdav_passwords`; deleting the account drops it. A reader gets `403` and never sees the section.
- Basic auth: the username is ignored; the password is accepted if it matches a stored admin WebDAV password, compared in constant time. Failure → `401` with `WWW-Authenticate: Basic realm="vault", charset="UTF-8"`.
- Every `/dav/` request is rate limited with `RATE_LIMIT_DAV` (default `600/1m`): over limit → `429` + `Retry-After`.
- Request bodies are capped at `MAX_ASSET_BYTES`: over limit → `413`. Every PUT writes to a hidden temp file next to the target and renames it over only once the body fits, so a failed or over-limit upload (chunked included) leaves the existing file untouched.
- Read and write deadlines for `/dav/` requests are raised to 10 minutes (the server timeouts are 10 s / 30 s).
- Locks are in memory and lost on restart.
- Access goes through `os.Root` on the vault folder, so `..` and symlinks cannot escape it.
- WebDAV exposes the whole vault, including `.obsidian/` and `.trash/`; the service itself still reads only posts and assets, and does not clean `.trash`.
- Log: `DEBUG` only (method, path, error), never credentials.

## Accounts

Accounts are optional. When `POCKETBASE_URL` is empty or unset they are off: every `/account`, `/login`, `/register`, `/forgot`, `/reset`, `/verify`, `/logout` and `/admin` route answers `404`, likes stay anonymous with ALTCHA (the demo behaviour) and nothing else changes. When it is set, readers can register and sign in, the `admin` role opens the post editor at `/admin`, and the service starts the auth runtime: PocketBase client, mailer and the auth sweeper.

### PocketBase

- Compose service `pocketbase` (profile `accounts`, `docker compose --profile accounts up -d`): image `ghcr.io/muchobien/pocketbase:0.44.0`, data in `./data/pb` owned by `10001:10001`, published on `127.0.0.1:8090` only (see Deployment).
- The browser never talks to PocketBase. The service calls its API (package `internal/pocketbase`) with the superuser from `POCKETBASE_SUPERUSER_EMAIL` / `POCKETBASE_SUPERUSER_PASSWORD`. The image creates the superuser from `PB_ADMIN_EMAIL` / `PB_ADMIN_PASSWORD`, which Compose sets from the same values.
- On startup, with a retry every 15 s until it succeeds, the service provisions the `users` auth collection: adds the `role` select field (`user` | `admin`), sets `listRule`, `viewRule`, `createRule`, `updateRule` and `deleteRule` to `null` (superuser only) and leaves `authRule` empty. New accounts get `role` = `user`.
- The superuser is for the service and the panel only. An admin is a normal user whose `role` field was set to `admin` in the PocketBase panel. No separate admin account. Admin pages and WebDAV re-read the user from PocketBase on every request (`RefreshUser`): a demoted or deleted admin loses `/admin` (`403`) and `/dav/` (`401`) at once, and a deleted user's sessions are dropped on the next admin request. The 2FA challenge is claimed atomically (`DELETE ... WHERE attempts < 5`) before a session is created, and an unused recovery code is removed with a compare-and-swap on its stored JSON, so parallel submits cannot issue two sessions or spend a recovery code twice.
- The panel is not served under the site: the site answers `404` on `/_/`, and the site Caddyfile never proxies PocketBase because the panel calls `/api` at its own origin root (it would collide with the site API and expose PocketBase's API to the browser). Reach the panel on its own hostname behind Authelia or another forward-auth proxy (double login: Authelia, then the PocketBase superuser), or over SSH with `ssh -L 8090:127.0.0.1:8090 host` (Compose publishes PocketBase on `127.0.0.1:8090` only). The browser never reaches PocketBase through the blog domain.

### Flows

- Register (`GET+POST /register`): name 1–40 runes, email, password 8–71 bytes repeated (PocketBase/bcrypt limit), ALTCHA required. Creates an unverified user in PocketBase and the `users` mirror, then mails a confirmation link valid for 15 minutes. Existing addresses never replace or delete an account: the answer is the same "check your email" success (no account enumeration), a verified address gets no mail, a pending one gets the link mailed again to its owner. `GET /verify?token=…` only shows a password confirm form and consumes nothing; `POST /verify` with the token and the password chosen at registration marks the account verified and redirects to `/login?ok=verified` without a session. An account registered by someone else for this address cannot be confirmed without that password, and a password reset confirms the address too. Failed attempts use the same per-account throttle (10 misses per 15 minutes → `429`).
- A sweeper runs every minute: unverified accounts whose link expired are deleted from PocketBase and locally, together with expired sessions, tokens and challenges and unfinished 2FA setup.
- Sign-in (`GET+POST /login`): email and password, ALTCHA required. An unverified account answers `403` with a message to confirm the email; a wrong password `401`. With a second factor the password step creates a 10-minute challenge (cookie `mfa`, browser-session lifetime) and redirects to `/login/2fa`; without it a session is created. `next` accepts a local path only.
- Password reset (`GET+POST /forgot`, `GET+POST /reset`): `/forgot` with ALTCHA always gives the same "if the account exists" answer and mails a link valid for 30 minutes; the link is single use. A new password ends every session of the user.
- Account page (`GET /account`, signed-in only; guest → `/login?next=/account`): change name, change password (current password required; other sessions end, the current one stays), sign out, sign out on all devices, enable or disable the second factor, delete the account.
- `/admin` and `/admin/`: guest → `/login?next=/admin`, non-admin → `403` message page, admin → the post list (every post in the vault, drafts and scheduled included, each with a status badge, date, slug and an edit link; buttons for a new post and `home.md`; see Editor). No link to the PocketBase panel.
- Every auth POST form checks the same-origin `Origin` / `Sec-Fetch-Site` and caps the body at 8 KiB. Signed-in auth forms also carry the session's CSRF token in a hidden `csrf` field; a mismatch answers `403`. `GET` on a POST-only auth route answers `405`. Admin POSTs use the same checks with their own body caps and `RATE_LIMIT_ADMIN` (see Editor).

### Sessions and second factor

- Sessions are the service's own: a random 256-bit cookie value in cookie `sid` (`HttpOnly; Secure; SameSite=Lax; Path=/`); only its HMAC-SHA256 keyed with `AUTH_SECRET` is stored in SQLite table `sessions`. `Max-Age` = `SESSION_TTL_DAYS` only when "remember me" is checked; otherwise a browser-session cookie.
- Sliding renewal: when less than `SESSION_RENEW_DAYS` remain, the session expiry extends; the cookie is refreshed when "remember me" was set. "Sign out" deletes one session row; "sign out on all devices" deletes all rows of the user. Password change ends the user's other sessions, password reset and account deletion end all of them.
- Second factor is optional per user, one method at a time. TOTP: RFC 6238, 6 digits, 30 s step, ±1 step window; a matched step is stored in `user_2fa.totp_last_step` (`ClaimTOTPStep` compare-and-swap) and a code at or below it is refused, so a code cannot be replayed; 8 single-use recovery codes shown once, only their hashes stored. Email code: 6 digits, valid 10 minutes, resend throttled to once a minute. TOTP secret or email setup code stays pending for 10 minutes. Wrong login passwords and wrong codes are also counted per account in memory (10 per 15 minutes → `429`), which slows distributed guessing from many IPs.
- A wrong code counts against the challenge; 5 wrong codes drop it; a challenge lives 10 minutes. Disabling the second factor and deleting the account require the current password.

### Pages, safety and deletion

- Every top-bar button that opens a menu (theme, language, account, contents on phones and search palette) stays lit with `--uv-soft` and `--text` while its menu is open: the theme chip by `aria-expanded`, the language and account triggers through `:has(...:popover-open)`, contents by `aria-expanded`, and search through `body:has(.palette[open])`. Signed in, the top-bar name opens a popover menu (like the theme menu) with Settings, Admin (admins only) and Sign out (a POST `/logout` form with the session CSRF token); the link to the page already open is marked `aria-current="page"` with the grey row highlight of the theme menu, and clicking it only closes the menu without a reload. Action buttons in `.account-actions` wrap with a gap, so rows of buttons never touch. The account page has no admin shortcut and no plain sign-out form, only sign out of all devices. Success notices on account, login and editor pages render in the markup for no-JS and `auth.js` turns them into a short green toast in the bottom-right corner (hidden inline once shown).
- Auth pages are `noindex` and `Cache-Control: no-store`. Forms render without JS, but the hidden ALTCHA field is filled by `auth.js`; without JS the POST answers `400`. CSP is not changed. `auth.js` also opens the login window from the guest like button and provides the copy/download helpers for the second factor setup; `auth.css` styles these pages and the login window. Auth, account, notice and login-window boxes set `user-select: none` and allow selection only inside inputs, textareas and `code` (recovery codes, TOTP secret, WebDAV password); empty status and error boxes are hidden (`:empty`). A verification mail that cannot be delivered (for example `550 mailbox does not exist` for a local address) answers `503` with its own message instead of the generic unavailable one; the pending account can be registered again. Admin pages are also `noindex` and `no-store`; `admin.css` styles the post list, editor, preview and `home.md` pages, `stats.css` the analytics page (its container is `.analytics`; the home popular block already uses `.stats`), and `editor.js` adds the slug helper, the upload insert and the delete confirmation.
- Likes with accounts on: only a signed-in user can like, one like per user per post, clicking the pressed heart removes it. A guest sees the like button in a form that opens `/login` (a `<dialog>` login window with JS); `POST /api/vote` without a session answers `401` JSON; ALTCHA is not used for votes in this mode. With accounts off the anonymous ALTCHA and `vid` cookie path stays (see Likes).
- Deleting an account removes the PocketBase user and the local rows (sessions, tokens, second-factor settings, view marks, like rows); like counters and view counters stay, so a deleted account's likes remain in the counter.
- Second factor recovery codes are never logged or shown twice; the account page shows how many are left.

## Editor

The post editor lives at `/admin`; it is available only when accounts are on and the signed-in user has `role = admin` (an admin is a normal user whose role was set in the PocketBase panel). It reads and writes the same vault files Obsidian sees. Admin pages are `noindex` and `Cache-Control: no-store`: a guest is redirected `303` to `/login?next=/admin`, a non-admin gets the `403` message page, and every admin route answers `404` when accounts are off.

### Post list

- `/admin` and `/admin/` list every post from the vault, including drafts and scheduled posts: title with an edit link (`/admin/edit?key=<vault key>`), status badge (`published` / `draft` / `scheduled`), date and time when set, and the slug. Header links go to `/admin/stats`, `/admin/new` and `/admin/home`. Every admin page has a back arrow left of its title (`.admin-back`, 36px ghost button): it returns to the previous page (`history.back()` when the referrer is this site, `/admin` or `/` otherwise) and replaces the old "Back to admin" buttons. Admin, account, editor, preview and analytics containers start with the same `main` padding as the home page (`margin: 0 auto`, width `min(100%, …rem)`).
- Status: `draft` for a draft, `scheduled` for a non-draft whose date is in the future, `published` otherwise.
- Posts are listed newest first, posts without a date last.

### Post form

- `/admin/new` (empty form) and `/admin/edit?key=<vault key>` (existing post; unknown key → `404`). Fields: `title`, `slug` (the file name without `.md`; a new post starts empty and `editor.js` fills it from the title with the slug transliteration until the slug is edited by hand), `description`, `tags` (comma separated), `cover` (a file in `assets/`; a bare name gets `assets/` prefixed), `lang` (two letters; empty = `DEFAULT_LANG`), `date` (`YYYY-MM-DD`), `time` (`HH:MM` or `HH:MM:SS`), `timezone` (IANA zone like `Europe/Moscow` or offset `+03:00`; empty = UTC), `draft` checkbox and a Markdown `body` textarea.
- Server validation: `slug` matches `^[a-z0-9-]{1,100}$`; `title` is required; tags are 1–50 letters of any script, digits, `-`, `_` or `/`, at most 20, lower-cased and deduplicated; `lang` matches `^[a-z]{2}$` or is empty; `cover` must be an allowed file inside `assets/`; `date`, `time` and `timezone` as below. A bad field re-renders the form with an error (`400`).
- `editor.js` (deferred) fills the slug from the title for a new post, inserts uploaded images into the body and asks for confirmation before delete. Forms work without JS.
- Preview (`POST /admin/preview`) renders the posted body with the same goldmark + bluemonday pipeline as published posts and shows it with a link back to the editor; nothing is saved. There is no preview for `home.md`.

### Saving

- Before writing, the composed file is validated by the site parser. Frontmatter is written in a fixed field order: `title`, `description`, `date`, `time`, `timezone`, `tags`, `cover`, `lang`, `draft`; empty fields are omitted and `draft` is written only when `true`. Then a blank line and the body verbatim (a trailing newline is added if missing).
- The editor never writes a `slug` frontmatter field: the file name is the slug. A new post is written to the vault root as `<slug>.md`; editing a post in a subfolder keeps its folder; a changed slug writes the new file and removes the old one. A save is refused (`400`) when the target file name or slug already exists among any posts, drafts included.
- The composed file is capped by `MAX_POST_BYTES`, written atomically (a hidden temp file in the same folder, then rename; mode `0600`, new folders `0700`), and the vault rescans at once, so the post is in the search index, RSS and feeds immediately and the file is the same one Obsidian sees.
- `home.md` is edited as raw text at `/admin/home` (`POST /admin/home/save`): saved as is, capped by `MAX_POST_BYTES`, written atomically and rescanned. No preview.
- Drafts may omit `date`; publishing a draft or saving a non-draft with an empty `date` fills the current date and time in the chosen timezone (UTC when empty). A future date/time hides the post and its assets until then; the vault checks due posts every 30 seconds (see Post format).

### Images

- `POST /admin/upload` takes a multipart form with field `image` (a separate form in the editor). The file is stored in `assets/` with a slugified base name (transliterated to Latin, empty → `image`) and the original extension lower-cased; only asset extensions are accepted. A name clash gets `-2`, `-3`…; the size is capped by `MAX_ASSET_BYTES` and the vault refuses the upload when `MAX_OBJECTS` files are present.
- With JS the returned Markdown link `![](assets/<name>)` is inserted into the textarea at the cursor. Without JS a small page shows the link to copy. `?json=1` answers `{markdown, key}`.

### Delete

- Delete in the editor (`POST /admin/delete`, JS confirm) moves the post file to `.trash/<YYYYMMDD-HHMMSS>-<name>` inside the vault; name clashes get `-2`, `-3`…. `.trash` is never scanned and never cleaned.
- Assets are not touched: they stay on disk and stop being public when nothing published references them.

### Date, time and timezone

- `date` is `YYYY-MM-DD`, `time` is `HH:MM` or `HH:MM:SS` (empty = `00:00`), `timezone` is an IANA zone or a `±HH:MM` offset (empty = UTC). `time` and `timezone` also apply to `updated`. Invalid values fail the post parse.
- A draft may have no date (zero date). A non-draft without a date fails validation.
- A date/time in the future hides the post and its assets from the site, RSS and search; the vault checks every 30 seconds and rescans when a post becomes due, so it appears without a restart.
- Legacy inline `date: …T…` and RFC3339 still parse; an inline time without a timezone is UTC and logs a WARN when indexed. Old posts are not rewritten.
- The binary embeds the IANA time zone database (`time/tzdata`) because the distroless image has no zoneinfo, so zones like `Europe/Moscow` resolve there.
- Admin POSTs are rate limited with `RATE_LIMIT_ADMIN` (default `120/1m`).

## SQLite schema

`DATA_DIR/hyperhack.db` (`0600`, WAL, `busy_timeout`) holds these tables (`PRAGMA user_version = 4`):

| Table | Key | Holds |
|---|---|---|
| `counters` | `(slug, metric, label)` | all-time counters per post; metric `vote` with label `like` is the current like count |
| `daily_views` | `(day, slug)` | daily views for "Popular", pruned after `POPULAR_DAYS` |
| `daily_stats` | `(day, slug)` | permanent daily per-post aggregates: `views`, `likes` (net like casts), `reads` (views reporting reading time), `read_s` (reading seconds), `finished` (depth-100 reached) |
| `daily_uniques` | `day` | permanent site-wide unique visitors per day (first beacon of a visitor) |
| `rum` | `(day, slug, metric)` | browser timings `ttfb` / `lcp` / `load`: `n`, `sum`, histogram bucket counts; pruned after `ANALYTICS_RETENTION_DAYS` |
| `http_daily` | `(day, route)` | server latency per route pattern: `n`, `sum`, histogram bucket counts; pruned after `ANALYTICS_RETENTION_DAYS` |
| `votes` | `(user_id, slug)` | likes, one per user per post; with accounts off `user_id` is the SHA-256 of the `vid` cookie |
| `searches` | `query` | search counts with TTL (`SEARCH_RETENTION_DAYS`) and cap |
| `users` | `id` | mirror of the PocketBase user: `email`, `name`, `role`, `created` |
| `sessions` | `token_hash` | `user_id`, `csrf`, `created`, `expires`, `remember`; `token_hash` is the HMAC of the cookie value |
| `user_tokens` | `token_hash` | email links: `user_id`, `kind` (`verify` / `reset`), `expires` |
| `user_2fa` | `user_id` | `method`, TOTP secret, `totp_last_step`, recovery code hashes, pending setup fields |
| `mfa_challenges` | `token_hash` | pending second-factor sign-ins: `method`, code hash, attempts, remember flag, `next`, `expires` |
| `user_views` | `(user_id, slug)` | posts a signed-in reader has already viewed |

- A new database gets `user_version = 4`. Opening an older database: the anonymous `votes` table (with the `vid` column) is dropped and recreated for `(user_id, slug)`; like counters stay; `vote` counter labels other than `like` are deleted. Missing new tables are created by `CREATE TABLE IF NOT EXISTS`; a missing `user_2fa.totp_last_step` column is added (`ALTER TABLE`). Opening a database older than version 3 seeds `daily_stats.views` once from `daily_views`.
- `users` is only a mirror so pages know the signed-in user without asking PocketBase on every request; PocketBase stays the source of truth.

## Assets

- `/assets/*` is served by the service itself; Caddy no longer serves assets.
- Public only: a file is served when a published post references it (cover, image `src`/`srcset`, or a link in its rendered HTML), or it is a `home.md` logo key (`logo` light/dark/favicon, including the legacy `assets/logo.svg` fallback), or `DEFAULT_OG_IMAGE`. Draft-only, scheduled and unreferenced files → `404`.
- The same allowlist applies to `/thumb/<size>/assets/...`.
- Extension allowlist: `png jpg jpeg webp avif gif svg mp4 webm`.
- Headers: `Content-Security-Policy: default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox`, `Cache-Control: public, max-age=300`; `http.ServeContent` gives `ETag`, `304` and ranges.
- Files are opened through `os.OpenRoot` on the vault folder.

## Post metrics

Site-wide traffic is in reverse proxy logs and Grafana; the service keeps only the daily aggregates described in Analytics. Storage: SQLite.

### View count

- Counted by the client script, not on page render. The same script sends time on page.
- Clients without JS (most bots) are not counted. Readers with JS off are not counted either. Accepted.
- Public: shown on the post.
- Feeds the "Popular" list.
- Repeat views from one visitor are not counted: daily visitor hash (see Security → Votes and visitor identity); raw IP is not stored. A signed-in reader is counted once per post ever (`user_views`); guests keep the daily rule.

### Time on page

- The server cannot measure it alone. It needs the client script.
- The script sends active reading time when the page is hidden or closed (`visibilitychange` / `pagehide`, `fetch` with `keepalive`).
- Only time with the tab visible counts.
- Every delta carries a random per-page-view id. The server sums the deltas of a view and clamps the sum to 4 h, then adds it to the post aggregate: average time = total seconds / views with reading time.
- Private. Not shown on the site. Metric only (see Monitoring).

### Estimated reading time

- Public: shown on the post (e.g. "5 min read").
- Computed from the post text at render time: word count / `READING_WPM`, rounded up, at least 1 minute.
- Proposed: code blocks and images are counted separately.
- Not related to measured time on page.

### Likes

- Only likes exist; dislikes were removed from the store, API, metrics and UI.
- With accounts off: anonymous, no account. One like per `vid` cookie per post (see Security → Votes and visitor identity); a visitor can remove the like. Each like and unlike passes ALTCHA (see Security → ALTCHA). `POST /api/vote` accepts `like` or `none`; `dislike` is `400`, and the response is `{"likes":N,"vote":"like"|"none"}`.
- With accounts on: only a signed-in user can like, one like per user per post; clicking the pressed heart removes it. ALTCHA is not used for votes. A guest's like button is a form that opens `/login` (a `<dialog>` login window with JS); `POST /api/vote` without a session answers `401` JSON and the same `like` / `none` body applies to a session.
- Counters: metric `vote` with label `like` is the current like count — a new like adds one, removing a like takes one off (`hyperhack_post_votes_total{…,vote="like"}` and the `hyperhack_post_likes` gauge mean current likes). The post footer shows the count, the popular block shows views and a pink heart like count. Views and likes are the two counters kept.
- Votes are stored as `(user_id, slug)` rows in SQLite (`user_id` = PocketBase id when accounts are on, the SHA-256 of the `vid` cookie when off). Older databases keep their like counters while the anonymous vote rows are dropped at startup (`PRAGMA user_version = 2`, see SQLite schema).
- Older databases also lose their dislike rows and dislike vote counters on open (`vote` counter labels other than `like` are deleted); `/metrics` exports likes (`hyperhack_post_likes`) but no dislikes gauge.

## Analytics

Daily aggregates in SQLite and the admin page on top of them. Views keep their meaning (see View count): one per visitor per post per day, one per signed-in reader per post ever.

### Tables and retention

- `daily_stats` `(day, slug)`: permanent per-post daily aggregates — `views`, `likes` (net like casts), `reads` (views reporting reading time), `read_s` (reading seconds), `finished` (depth-100 reached). They are fed by the same `Add()` increments as the counters: a view adds to `views`, a like adds one and an unlike takes one off, time-on-page deltas add to `read_s` and `reads`, and a first depth-100 hit adds to `finished`.
- `daily_uniques` `(day)`: permanent site-wide unique visitors per day. The first beacon of a visitor per UTC day adds one. Uniqueness uses the same in-memory daily visitor hash as view dedup (HMAC of the IP prefix and User-Agent, daily key, raw IP never stored, maps capped, dropped at midnight). It is not a per-post metric and is not exported on `/metrics`.
- `rum` `(day, slug, metric)`: browser timings for `ttfb`, `lcp` and `load`: `n`, `sum` and histogram bucket counts (bounds 100, 200, 300, 500, 800, 1200, 2000, 3000, 5000, 8000, 15000 ms; the last bucket holds the overflow).
- `http_daily` `(day, route)`: server latency per route pattern: `n`, `sum` (seconds) and bucket counts with the same bounds as `/metrics` (5 ms to 10 s).
- `daily_stats` and `daily_uniques` are never pruned. `daily_views` is still pruned after `POPULAR_DAYS`; searches after `SEARCH_RETENTION_DAYS` (default 90, at most 10 000 rows); `rum` and `http_daily` after `ANALYTICS_RETENTION_DAYS` (default 90). Both limits accept 1–3650 days and are listed in `.env.example`.

### RUM

- `POST /api/rum` takes a JSON body `{"slug":"…","ttfb":ms,"lcp":ms,"load":ms}`: same-origin check, JSON content type, body ≤ 4 KiB, unknown fields rejected; the slug must be a published post (`404` otherwise); `ttfb` and `lcp` 0–60000, `load` 1–60000, `0` meaning not reported; same rate limiter as the metrics beacon (`RATE_LIMIT_BEACON`); `204` on success; `GET` → `405`.
- `post.js` sends one report per page load, 1.5 s after the load event or on `pagehide`; prerendered pages are skipped. TTFB comes from the navigation entry, LCP from a `PerformanceObserver` on `largest-contentful-paint` (buffered) and full load from `loadEventEnd`. Only post pages send RUM.

### Server latency

- The in-memory per-route histograms behind `/metrics` stay as they are. Every minute (`server.Deps.FlushEvery`, a minute in `main.go`) the accumulated deltas are drained and merged into `http_daily` under the current day, so p95/p99 by route can be charted across restarts; a crash loses at most one minute.

### /admin/stats

- `GET /admin/stats`, admin only like the rest of `/admin`: guest → `303 /login?next=/admin`, non-admin `403`, `noindex`, `Cache-Control: no-store`, `404` when accounts are off. `?days=7|30|90`, default `30`; unknown values fall back to `30`. The admin post list at `/admin` links to it.
- Summary cards: views in the window, unique visitors summed per day, finished reads, likes cast in the window and average reading time with units in the page language (`45 s`, `2 min`, `2 min 5 s` / `45 с`, `2 мин`, `2 мин 5 с`, hours too). Inline SVG bar chart of views and unique visitors per day, server-rendered; `static/stats.js` makes it interactive — hovering, tapping or keyboard-focusing a day column highlights it, dims the others and shows a tooltip with the date, views and unique visitors (touch columns are full-height transparent hit rects, the bars stay readable without JS).
- Per-post table: title link, views in the window, likes cast in the window, finished %, average reading time (same unit format) and RUM full-load p95. Top 5 by views, top 10 zero-result search queries, all-time traffic source and device shares (from the counters table), RUM summary (TTFB, LCP, full load: N, avg, p95, p99), server latency per route (top 12 by requests: N, avg, p95, p99; percentiles estimated from buckets). Everything except the source and device shares is windowed from the daily tables. Tables sit in `.stats-scroll` boxes (`overflow-x: auto`, `min-width: 34rem`) so they scroll inside on phones instead of pushing the page sideways (`.stats-two` columns get `min-width: 0`).

## Content features

### Markdown

- GFM from goldmark: tables (column alignment kept as a restricted `text-align` style on `th`/`td`), task lists (the disabled checkbox survives the sanitizer and replaces the bullet), strikethrough, autolinks; ordered lists keep their `start` number. Footnotes use the goldmark Footnote extension: `[^1]` references and `[^1]: …` definitions render as a `.footnotes` block after the text with back links, instead of becoming a plain link.
- Raw HTML stays dropped by the no-unsafe goldmark setting and the bluemonday policy.

### Code highlighting

- Server-side at render time: `github.com/yuin/goldmark` + `github.com/yuin/goldmark-highlighting/v2` (chroma v2). No JS.
- CSS classes, not inline styles (`chromahtml.WithClasses`). The light (`github`) and dark (`github-dark`) palettes are merged into one rule set with `light-dark()`, which follows the `color-scheme` that style.css sets for each theme; font-style/weight differences stay as tiny theme-scoped rules. The served stylesheet is minified in memory at startup (comments and layout whitespace dropped), while the source files in `web/static/css/` stay readable. The stylesheet is split by feature into 18 files (100–400 lines each: theme, base, topbar, select, home, lists, palette, post, toc, prose, widgets, auth, admin, stats, mobile, interactions, specular, motion); `styleCSS()` concatenates them in `cssSources` order before `minifyCSS`, and shared control resets use `:where()` to keep specificity at zero.
- Header 44px above each block, indented ones too: language on the left in `--muted` (empty if not set), "Copy" button on the right. After a click: a check mark and "Copied" for 1.5 s. The button appears only with JS. The language is an attribute shown by CSS, so it stays out of search text and RSS.

### Callouts

- Obsidian syntax: `> [!note]`, `> [!tip]`, `> [!warning]`, case-insensitive, with an optional title after the type. Parsed by the renderer. Any other type stays a plain blockquote.
- Block on `--uv-soft`, radius 14px, icon and type title, no colored left stripe. Icons come from CSS.
- Default titles follow the post `lang`, since post HTML is rendered once: Russian for `ru`, English otherwise.

### Math

- Obsidian syntax: `$…$` inline, `$$…$$` display (on its own lines or on one line). As in Obsidian, the opening `$` is not followed by a space and the closing `$` is not preceded by a space or followed by a digit, so `$5 and $10` stays text. `\$` is a literal dollar. Code spans and code blocks are not parsed. A display block closes on a line that ends with `$$`; text after `$$` stays in the TeX instead of being dropped, and a lone `$` inside inline `$$…$$` is part of the formula.
- Server-side: TeX → MathML with `github.com/wyatt915/treeblood` `v0.1.16` (pure Go, MIT). Browsers show MathML natively: no JS, no CSP change, formulas also work in RSS.
- A formula over 4096 bytes, or one the converter rejects, is shown as its TeX in `<code class="math-error">`.
- MathML passes `bluemonday` with an allowlist: presentation elements and plain attributes with strict values; no `style`, `href`, `annotation-xml`, `mglyph` or `maction`. The TeX source stays in `<annotation>`; search text takes the TeX, not the MathML.
- A wide display formula scrolls sideways inside its own box.

### Diagrams

- Obsidian syntax: a ` ```mermaid ` code block. Drawn in the browser by Pele (Mermaid → SVG, MIT), vendored as `static/pele.js` (1.13.0, `dist/pele.global.js` checked against the npm integrity hash, license in `static/pele-LICENSE.txt`).
- `pele.js` and `diagram.js` load only on posts with a ` ```mermaid ` block. Without JS, in RSS, and when a diagram has an error, the code block stays.
- Pele writes `style="…"` attributes, which the CSP blocks. `diagram.js` renames them before parsing and sets the same styles through CSSOM, which the CSP allows. Pele zoom is off: its buttons set style attributes.
- Frame like a code block; colors from the theme tokens through the `--pele-*` variables. The layout adapts to the column width.

### Thumbnails

- The service serves `/thumb/{s|m|h|b|l}/{assets path}?v=<version>`: WebP copies of image assets made on first request and cached in `DATA_DIR/thumbs` (`<size>-<hash of key>-<version>.webp`). `s` = 480px, `m` = 720px, `h` = 1080px, `b` = 1200px, `l` = 1600px wide; an image is never upscaled. The version is the source file's mtime and size, so a changed asset gets a new URL and the old copies are removed. With `?v=` equal to the current version the answer is `Cache-Control: public, max-age=31536000, immutable` with an `ETag`; without it, 300s. `If-None-Match` → `304`.
- Encoding: `github.com/gen2brain/webp` (libwebp compiled to Go, no cgo) built with `-tags nodynamic`, otherwise on unix it dlopens the system libwebp and the binary stops being static; quality 80, method 4; scaling with `golang.org/x/image/draw` (bilinear pass first for covers wider than twice the target, then CatmullRom). Sources: PNG, JPEG, GIF, WebP. AVIF, SVG, files above 40 megapixels or a failed encode → `302` to the original `/assets/` file. Unknown size, non-image, a path outside `assets/` or a file not referenced by published content → `404`. At most two encodes run at once.
- Templates: the featured card and the post banner both use `src` = `l` and `srcset` 480w/720w/1080w/1200w/1600w, with `sizes="100vw"` for the banner and `sizes="45vw"` for the card. The card wraps the cover in `<picture>` with a `<source media="(max-width: 640px)">` holding a 1x1 transparent GIF, so a phone downloads no cover at all. Without a vault (tests) the `thumb` template func falls back to the plain asset path.
- Post images (`assets/…` in Markdown): the renderer sets `width`/`height` from the vault file, `src` to the largest thumbnail narrower than the source, `srcset` over the thumbnail sizes below the source width (480w/720w/1080w/1200w/1600w) and `sizes="(max-width: 640px) calc(100vw - 32px), (max-width: 824px) calc(100vw - 64px), 760px"`, so a phone never downloads the 4K original. The renderer gets `content.Renderer.Thumb` from `server.ThumbURL`; the widths live in `content.ThumbSizes`. The sanitizer allows those `srcset`/`sizes` forms.

### Search

Goal: the best search possible without an extra service.

- Embedded full-text index: Bleve v2 (`github.com/blevesearch/bleve/v2`), in memory, rebuilt on vault changes.
- Language-aware analysis by post `lang`: English and Russian analyzers (Russian: Snowball stemmer + stop words, package `analysis/lang/ru`). "Постов" finds "пост".
- Fields and weight: `title` > `tags` > `description` > body.
- Typo tolerance (fuzzy match), prefix match for search-as-you-type.
- Result snippets with highlighted matches.
- Works without JS: `GET /search?q=…` renders results.
- With JS: `Ctrl K`, `Cmd K` and `/` open a palette, a `<dialog>` of 660px, centered, 110px from the top, with a dimmed backdrop. Results update while typing, from `/search`.
- Tag filter inside the query: `#self-host go`. The server takes `#tag` tokens from `q` and filters by them, several tags mean AND. A query of tags only lists their posts by date. A token with invalid tag syntax is ignored. The `tag` parameter stays for old links: it becomes a `#tag` token in the query. The search form has no tag dropdown.
- While a `#` token is being typed, the palette shows tag suggestions with post counts instead of results. Suggestions match the start of the tag, most used first. A click or `Enter` completes the tag and adds a space. Chosen tags appear as chips under the field.
- Tags with counts come as `<script type="application/json">` in the page; no new endpoint.
- Palette footer: `#tag` filters by tag, `↑ ↓` select, `Enter` opens, `Esc` closes. The first result is selected; going past either end selects nothing, and `Enter` then opens the results page.
- A match in a title is underlined and colored `--uv`; on a selected row it is `--text`. A title too long for the highlighter stays plain.
- No results: "Nothing found for “…”. Check the word or remove #tag from the query."
- The results page has `noindex`.

Rejected: Meilisearch and similar. Better typo handling, but a separate service.

### Popular and Newest

- "Popular": most views in the last `POPULAR_DAYS` days, top `limit` of the `popular` block.
- "Newest": by `date`, the `posts` block, with pagination.

### Tags

- Page `/tags/<tag>`: posts with this tag, paginated.
- Tag pages use the same post rows as the `posts` block.
- All tags look the same: `#` in `--uv`, then the name. No per-tag colors.

### RSS

- RSS 2.0 at `/rss.xml`, latest `RSS_LIMIT` posts.
- Full post HTML in `content:encoded`, `description` as summary. All URLs absolute.
- Auto-discovery `<link rel="alternate">` on every page.

### SEO and discoverability

- Server-rendered semantic HTML. Fast pages: no render-blocking JS, image `width`/`height`, `loading="lazy"`, `decoding="async"`, `alt` from Markdown. The featured card and the post cover load eagerly with `fetchpriority="high"`; `media.js` fades images in once loaded, the box already holds its size.
- `<title>`, meta description from `description`, canonical URL from `SITE_URL`, `<html lang>` from post `lang`.
- Open Graph and Twitter Card (`summary_large_image`): image from `cover`, else `DEFAULT_OG_IMAGE`.
- JSON-LD `BlogPosting`: headline, dates, author, image, language, keywords.
- `sitemap.xml` with `lastmod` from `updated` or `date`.
- `robots.txt`: allow all crawlers, including AI crawlers; link to the sitemap.
- Raw Markdown for agents: `/posts/<slug>.md`.
- IndexNow ping on new, changed or removed posts, only if `INDEXNOW_KEY` is set and not on the first load (Bing, Yandex; Google does not use IndexNow).
- `/llms.txt`: generated, because it is cheap. Real use by AI assistants is near zero today.
- Real `404` status for missing pages.

### Healthcheck

- `GET /healthz`: `200` once the first vault scan has finished, `503` until then.
- The image has no curl, so the binary has a `healthcheck` subcommand for the Compose healthcheck.

### Additional post metrics

All private: metrics only, not shown on the site. Collected by the same client script and the server. No tracking cookies, no fingerprinting beyond the daily visitor hash.

| Metric | Source | Purpose |
|---|---|---|
| Views per day per post | script | Trends; base for "Popular". |
| Browser timings per post page: TTFB, LCP, full load (RUM) | script (`performance` navigation entry, `PerformanceObserver`) | Real reader experience. |
| Read depth: share of readers who reach 25 / 50 / 75 / 100 % of the text | script (`IntersectionObserver` on markers) | Do readers finish the post? |
| Traffic source per post: `telegram`, `google`, `yandex`, `bing`, `github`, `direct`, `internal` (from this site), `other` | script (`document.referrer` domain, mapped to a fixed list) | Where readers come from. |
| Outbound link clicks per post (target domain) | script | Which links readers use. |
| Code copies per post | script (`copy` event inside code blocks, "Copy" button) | Which code is useful. |
| Device class: `mobile` / `tablet` / `desktop` | script (viewport width range) | Layout priorities. |
| UI language and theme chosen | script | Which language and theme readers use. |
| Likes per day per post | server | Net change of the current like counter. |
| Search: query count, zero-result count, top queries, top zero-result queries | server | What readers look for and do not find. |

Rules:

- Prometheus labels must have bounded values: post slug, fixed source list, fixed device list. Never raw URLs, referrers or queries as labels.
- Search queries are stored in SQLite (normalized, lower case), kept `SEARCH_RETENTION_DAYS` days (default 90) and capped at 10 000 rows. `/metrics` exposes only the top `N` as a gauge, refreshed periodically.
- RUM reports go to `POST /api/rum` and are stored in `rum` (see Analytics).
- The script sends one beacon request per hide (`visibilitychange` / `pagehide`) with what changed since its last send, tagged with the page-view id. The view is counted once. Rate-limited by `RATE_LIMIT_BEACON`. Signed-in views count once per post ever in `user_views`; guests keep the daily visitor rule.
- In-memory state is capped: open page views at 100 000 (when full, the oldest view is dropped, so new views still count) and daily visitor hashes at 200 000 (past it new visitors are not counted).

## Monitoring

- The service exposes Prometheus text format on `/metrics`, on the main port.
- The reverse proxy blocks `/metrics` on the public domain.
- VictoriaMetrics scrapes the service directly, not through the proxy. No Prometheus server.
- A Grafana dashboard (JSON) is in the repo: `grafana/hyperhack.json`.
- Metrics: all post metrics (see Post metrics); vault scan status (`hyperhack_sync_last_attempt_timestamp_seconds`, `hyperhack_sync_last_success_timestamp_seconds`, `hyperhack_sync_errors_total`, `hyperhack_sync_objects` = files in the vault); search latency; HTTP requests, errors, latency.
- `/metrics` stays in memory and unchanged; the HTTP latency histograms are also drained to `http_daily` every minute for `/admin/stats` (see Analytics).

## Logging

- Library: `log/slog` from the Go standard library.
- Levels: `DEBUG`, `INFO`, `WARN`, `ERROR`. Set by `LOG_LEVEL`.
- Format: JSON to stdout (for Docker and Loki). Text for local development. Set by `LOG_FORMAT`.
- Fields in every record: `time`, `level`, `msg`, `component` (`main`, `sync`, `http`, `render`, `votes`, `metrics`, `store`, `auth`). `main`: startup, config and shutdown; `sync`: vault scan and watcher; `render`: post parse.
- HTTP records: `request_id`, method, path, status, duration.
- Startup failure (invalid config, SQLite, `vault unavailable`) → `ERROR` log and exit code 1.

| Level | What is logged |
|---|---|
| `DEBUG` | Vault scan details (each file, version compare), WebDAV requests (method, path, error), post render, SQLite queries, each HTTP request. |
| `INFO` | Startup and config summary (no secrets), `vault scan done` (added / updated / removed / files / posts), `/reindex` call, shutdown. |
| `WARN` | Post skipped (no `title` or `date`, invalid YAML), post date with an inline time and no timezone (treated as UTC), `file skipped: too large`, `vault has more files than MAX_OBJECTS, the rest are skipped`, `vault rescan failed`, `vault watch error`, `watch vault folder`, rate limit hit, ALTCHA failed. |
| `ERROR` | `slug` conflict, `vault unavailable` (first scan), SQLite write error, recovered panic in a handler. |

Never log: `/reindex` token, personal WebDAV passwords, `ALTCHA_HMAC_KEY`, `AUTH_SECRET`, `POCKETBASE_SUPERUSER_PASSWORD`, `SMTP_PASSWORD`, session or CSRF cookies, email links, sign-in codes and recovery codes, raw IP, visitor hash.

Proposed: each HTTP request on `DEBUG` only. The reverse proxy already logs requests.

## Security

### Threat model

| Asset | Threat | Main control |
|---|---|---|
| Pages and readers | XSS, defacement, clickjacking | Escaping, sanitizer, strict CSP, security headers |
| Votes, views and accounts | Bots, vote stuffing, credential stuffing, CSRF | ALTCHA, rate limits, vote cookie, sessions with CSRF token, Origin check |
| Host and service | DoS, resource exhaustion, container escape | Limits, timeouts, hardened container |
| Vault content | The author's device or a WebDAV client writes bad files | Size limits, sanitizer, path checks via `os.Root`, WebDAV password + rate limit |
| Secrets | Leak via repo, logs, image | `.env` only, never logged, secret scanning |
| Supply chain | Malicious dependency or action, image tampering | Pinned actions, Dependabot, `govulncheck`, attestations |
| Reader privacy | Tracking, IP leaks | No raw IP, daily HMAC hash, no third-party requests |

Trust boundaries: internet → Caddy → service; vault → service (semi-trusted: only the author or a WebDAV client writes, but the author's devices can be compromised); CI → GHCR → host.

### Perimeter (Caddy, outside the service)

- Recommended for a public site: `caddy-ratelimit` + CrowdSec bouncer. Without them (`Caddyfile.minimal.example`) pages have no per-client limit and nobody is blocked by CrowdSec: accepted by the operator who chooses it. Rate limit: 1200 requests per minute per client IP; `/static/*` and `/assets/*` are not counted.
- Blocked on the public domain: `/metrics`, `/reindex`. The site has no `/_/` route (`404`), and PocketBase is not proxied by the site Caddyfile at all (see Accounts).
- Request body limit for `/api/*`: 16 KB.
- `Strict-Transport-Security: max-age=31536000` (no `includeSubDomains`, no preload by default).
- `Server` header removed.
- No Cloudflare: it is throttled in Russia since June 2025, and most readers are in Russia. No upstream DDoS protection: accepted risk.
- Rejected: a challenge on site entry (e.g. Anubis). It can block search engines and link-preview bots.

### Endpoints

| Endpoint | Method | Access | Protection |
|---|---|---|---|
| Pages, `/search`, `/tags/*`, `/rss.xml`, `/sitemap.xml`, `/robots.txt`, `/llms.txt`, `/posts/<slug>.md` | GET | public | `RATE_LIMIT_SEARCH` on `/search` |
| `/api/altcha` | GET | public | `RATE_LIMIT_VOTE`; challenges for anonymous votes (accounts off) and auth forms (accounts on) |
| `/api/vote` | POST | public | accounts off: ALTCHA, `vid` cookie, `RATE_LIMIT_VOTE`, Origin check; accounts on: signed-in session only (`401` otherwise), `RATE_LIMIT_VOTE`, Origin check |
| `/api/beacon` | POST | public | `RATE_LIMIT_BEACON`, Origin check, strict schema |
| `/api/rum` | POST | public | `RATE_LIMIT_BEACON`, same-origin `Origin` / `Sec-Fetch-Site`, JSON body ≤ 4 KiB, strict schema (`slug`, `ttfb`, `lcp`, `load`), slug must be a published post else `404`; `204` on success; `GET` → `405` |
| `/reindex` | POST | private network | Caddy block, `REINDEX_ALLOW`, `REINDEX_TOKEN` |
| `/metrics` | GET | private network | Caddy block, `METRICS_ALLOW` |
| `/healthz` | GET | public | constant body, no data |
| `/prefs` | POST | public | same-origin `Origin` / `Sec-Fetch-Site`, form body ≤ 4 KB, enum check for `theme` (`system` / `light` / `dark`) / `accent` / `lang`, redirect only to a local path |
| `/login`, `/login/2fa`, `/register`, `/forgot`, `/reset` | GET+POST | public | `RATE_LIMIT_AUTH`, same-origin `Origin` / `Sec-Fetch-Site`, form body ≤ 8 KiB, ALTCHA on `/login`, `/register`, `/forgot`, local `next` only; `404` when accounts off |
| `/verify` | GET | public | single-use link token (15 min); verifies, redirects to `/login?ok=verified` without a session; `404` when accounts off |
| `/login/2fa/resend` | POST | pending sign-in (`mfa` cookie) | `RATE_LIMIT_AUTH`, same-origin check, form body ≤ 8 KiB, resend throttled to 1 minute |
| `/account` | GET | signed-in | guest → `/login?next=/account`; `noindex`, `Cache-Control: no-store` |
| `/account/2fa/totp`, `/account/2fa/email` | GET | signed-in | guest → `/login?next=/account`; renders the password confirm form only, no side effects (safe to prerender) |
| `/account/2fa/totp`, `/account/2fa/email` | POST | signed-in | CSRF, `RATE_LIMIT_AUTH`, account password required; starts setup pending 10 minutes; second factor must be off |
| `/logout`, `/account/name`, `/account/password`, `/account/logout-all`, `/account/delete`, `/account/2fa/totp/activate`, `/account/2fa/email/activate`, `/account/2fa/disable` | POST | signed-in | per-session CSRF token, same-origin check, form body ≤ 8 KiB, `RATE_LIMIT_AUTH`; current password on password change, deletion and 2FA disable; guest → `/login?next=/account` |
| `/admin`, `/admin/` | GET | admin | guest → `/login?next=/admin`, non-admin `403`, post list (published, draft and scheduled posts); `noindex`, `Cache-Control: no-store`; `404` when accounts off |
| `/admin/stats` | GET | admin | guest → `/login?next=/admin`, non-admin `403`; analytics for `?days=7\|30\|90` (default `30`, unknown values fall back); `noindex`, `Cache-Control: no-store`; `404` when accounts off |
| `/admin/new`, `/admin/edit`, `/admin/home` | GET | admin | guest → `/login?next=/admin`, non-admin `403`; post editor, preview or raw `home.md` editor; `noindex`, `Cache-Control: no-store`; `404` when accounts off |
| `/admin/save`, `/admin/preview`, `/admin/delete`, `/admin/upload`, `/admin/home/save` | POST | admin | `RATE_LIMIT_ADMIN`, same-origin `Origin` / `Sec-Fetch-Site`, session CSRF token, `noindex`, `Cache-Control: no-store`; body ≤ `MAX_POST_BYTES` + 64 KiB (editor), `MAX_ASSET_BYTES` + 64 KiB (upload), 16 KiB (delete); `404` when accounts off; `GET` → `405` |
| `/favicon.ico` | GET | public | built-in SVG mark, or `302` to the favicon from `home.md` / `/assets/logo.svg`; never `404` |
| `/static/*` | GET | public | embedded CSS, JS and fonts, and `/static/theme/<hash>.css` built from validated colors (unknown hash → `404`); no directory listing |
| `/assets/*` | GET | public | served by the service; only files referenced by a published post (cover, image `src`/`srcset`, links in rendered HTML), `home.md` logo keys or `DEFAULT_OG_IMAGE`; extension allowlist, sandbox CSP, `Cache-Control: public, max-age=300`, `os.Root`; other files → `404` |
| `/dav/*` | `*` | Basic auth | WebDAV subtree; an admin's personal WebDAV password (any username), `RATE_LIMIT_DAV`, body ≤ `MAX_ASSET_BYTES`, `os.Root`; `404` with accounts off or when no password exists |
| `/account/webdav/new`, `/account/webdav/clear` | POST | signed-in admin | per-session CSRF token, same-origin check, form body ≤ 8 KiB, `RATE_LIMIT_AUTH`; reader → `403`; `new` shows the password once; `GET` → `405` |
| `/<INDEXNOW_KEY>.txt` | GET | public | only if `INDEXNOW_KEY` is set; body is the key |
| `/speculation-rules.json` | GET | public | static JSON with the prefetch rules that the `Speculation-Rules` header points to; unknown paths still `404` |
| `/thumb/{s\|m\|h\|b\|l}/{path}` | GET | public | WebP copy of an `assets/` image from `DATA_DIR/thumbs`, made on demand; the same published-content allowlist as `/assets/*`, `assets/` only, image extensions only, 40 MP source cap, 2 encodes at once; failures `302` to the original, bad or unreferenced paths `404` |

Other methods → `405`. Unknown paths → `404`. GET on a POST-only auth, admin or API route answers `405`; all auth and admin routes answer `404` when accounts are off.

### Input validation

- Body size: `http.MaxBytesReader`, 4 KB for `/api/*`, 8 KiB for auth and account forms, `MAX_POST_BYTES` + 64 KiB for editor POSTs (save, preview, `home.md`), `MAX_ASSET_BYTES` + 64 KiB for uploads, 16 KiB for delete.
- Auth forms: name 1–40 runes, email with a valid address, password 8–71 bytes repeated; `next` is a local path starting with one slash (no backslash, scheme or second slash); codes are normalized before comparison.
- Editor forms: `slug` `^[a-z0-9-]{1,100}$`, `title` required, tags comma-separated (lower case, 1–50 letters/digits/`-`/`_`/`/`, at most 20), `lang` two letters or empty, `cover` inside `assets/`, `date` `YYYY-MM-DD`, `time` `HH:MM` / `HH:MM:SS`, `timezone` an IANA zone or `±HH:MM` offset; uploads keep the asset allowlist.
- JSON: `Content-Type: application/json` required, `DisallowUnknownFields`, one object only.
- Slug must exist in the current index. Unknown slug → `404`, nothing stored. This also bounds metric labels.
- Numbers are clamped: time on page 0–4 h; read depth only 0 / 25 / 50 / 75 / 100; RUM `ttfb` and `lcp` 0–60000 ms (0 = not reported), `load` 1–60000 ms.
- Enums only: vote (`like` / `none`), source, device, theme, lang. Other values (including `dislike`) → `400`.
- Search query: max 200 chars, max 10 terms, `#tag` tokens included. The query is built in code (match + fuzzy + prefix), never from Bleve query-string syntax: this blocks regex and wildcard DoS. Fuzziness ≤ 2, prefix min 2 chars. Page number bounded.
- Cookies `lang`, `theme` and `accent`: enum check; invalid → default. A `theme` cookie is only `light` or `dark`; absent = system.
- Theme colors from `home.md` and posts: known names only, values only hex colors. Anything else is ignored.

### Output and XSS

- All HTML through `html/template` (context-aware escaping). Templates parsed at startup.
- Markdown: goldmark with GFM (tables, strikethrough, autolinks), without `WithUnsafe`. By default goldmark does not render raw HTML or dangerous URLs.
- Defense in depth: post HTML passes `bluemonday` (UGC policy + chroma classes + heading ids + callout and code block classes + code language attribute + MathML allowlist).
- External links get `rel="noopener noreferrer"`.
- Images only from `assets/`. External images are blocked by CSP (also keeps reader IPs private).
- JSON-LD from `json.Marshal` (escapes `<`, `>`, `&`).
- RSS and sitemap via `encoding/xml`.
- `/posts/<slug>.md`: `Content-Type: text/markdown; charset=utf-8`, `nosniff`.
- Error pages show no internals.

### Security headers (set by the service)

- `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; worker-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; upgrade-insecure-requests`. Add `blob:` to `worker-src` only if the ALTCHA build needs it.
- With `DEV_MODE=true` and an `http` `SITE_URL`, the CSP drops `upgrade-insecure-requests`: browsers upgrade requests to https there and lose all CSS, JS and images. Production (`DEV_MODE=false`) requires an `https` `SITE_URL` at startup and always sends the directive.
- No inline scripts or styles. Theme and language come from cookies and are rendered on the server, so no inline script is needed against a theme flash. `<script type="application/json">` is a data block that does not run, so the CSP does not change.
- `X-Content-Type-Options: nosniff`, `Referrer-Policy: strict-origin-when-cross-origin`, `Cross-Origin-Opener-Policy: same-origin`, `X-Frame-Options: DENY`, `Permissions-Policy: camera=(), microphone=(), geolocation=(), browsing-topics=()`.
- All JS, CSS, fonts and the ALTCHA solver are self-hosted. No CDN, no third-party requests.

### CSRF and CORS

- No CORS headers.
- `/api/*` requires `Content-Type: application/json` (a cross-site form cannot send it without a preflight) and same-origin `Origin` / `Sec-Fetch-Site`. A present `Origin` must match the scheme and host the request actually reached (`Host`, or `X-Forwarded-Host`/`X-Forwarded-Proto` only from `TRUSTED_PROXIES`), not `SITE_URL`. `Sec-Fetch-Site: same-origin` with a missing or `null` `Origin` is accepted; with neither header a same-origin `Referer` is required. Cross-site/same-site metadata, a foreign `Origin` and `Origin: null` without same-origin metadata are refused.
- The `/prefs` form uses the same same-origin `Origin` / `Sec-Fetch-Site` check: a cross-site form must not change a visitor's theme, site color or language. Refused with `403` and a rendered error page.
- Auth POST forms check the same-origin `Origin` / `Sec-Fetch-Site` and cap the body at 8 KiB. Signed-in forms (`/logout`, `/account/*`) also send the per-session CSRF token from the `sessions` row in a hidden `csrf` field; a mismatch is `403`. Login, register and forgot also require ALTCHA; reset and the second-factor forms are protected by the single-use token / `mfa` challenge cookie and the rate limit.
- Admin POSTs check the same-origin `Origin` / `Sec-Fetch-Site`, the session CSRF token and `RATE_LIMIT_ADMIN`; the body caps are listed in the endpoint table. Admin pages are `noindex` and `Cache-Control: no-store`.

### Votes and visitor identity

- With accounts off: vote identity is an anonymous random cookie `vid` (128 bit, `HttpOnly; Secure; SameSite=Lax; Max-Age=1 year`). No personal data in it. One vote per `vid` per post. Clearing the cookie allows a new vote, but each vote costs an ALTCHA solution and hits `RATE_LIMIT_VOTE`. Why not an IP hash: many readers share one IP (mobile CGNAT), and a daily hash would allow one vote per day.
- With accounts on: vote identity is the signed-in `user_id`; one like per user per post. No `vid` cookie is set and no ALTCHA is needed; a request without a session answers `401`.
- View dedup: `HMAC-SHA256(daily_key, ip_prefix + user_agent)`, `daily_key = HMAC(VISITOR_SECRET, date)`. `ip_prefix`: the IPv4 address or the IPv6 `/64`. Today's hashes live in memory only; old daily keys are not stored, so days cannot be linked. Raw IPs are never stored or logged. Signed-in views are marked once per post ever in `user_views` instead (the id is stored, never an IP).
- Daily unique visitors use the same hash with no cookie: the first beacon of a visitor per UTC day adds one to `daily_uniques` (site-wide, not per post, never exported on `/metrics`).

### ALTCHA

- Library: `github.com/altcha-org/altcha-lib-go/v2` (v2 challenges). Invisible: the post script solves the challenge on click with its own small solver (`static/altcha.js`), no widget.
- Uses: anonymous likes when accounts are off; `/register`, `/login` and `/forgot` when accounts are on. With accounts on, votes do not use ALTCHA (the session is required).
- `ALTCHA_HMAC_KEY` ≥ 32 random bytes.
- Challenge expiry `ALTCHA_EXPIRES` (default 5 min). Expired → reject.
- Replay protection in the service: used challenges stay in memory until expiry; reuse → reject. The library does not track this. The map is capped at 100 000; when full, expired entries are dropped first and then the entries that expire soonest, so a flood of challenges cannot refuse every new solution.
- Difficulty: `ALTCHA_MAX_NUMBER`.

### Rate limiting (service)

- Key: client IP via `TRUSTED_PROXIES`; IPv6 grouped by `/64`.
- Rate limiter in memory with a hard cap on tracked clients (oldest evicted), so a flood of IPs cannot exhaust RAM.
- Limits: `RATE_LIMIT_VOTE`, `RATE_LIMIT_BEACON`, `RATE_LIMIT_SEARCH`, `RATE_LIMIT_REINDEX`, `RATE_LIMIT_DAV`, `RATE_LIMIT_AUTH`, `RATE_LIMIT_ADMIN`. Over limit → `429` + `Retry-After`, WARN log.

### Private endpoints

- `/metrics` and `/reindex`: blocked in Caddy, and accepted only from `METRICS_ALLOW` / `REINDEX_ALLOW` CIDRs (default: empty, nobody). Two independent layers.
- `REINDEX_TOKEN` ≥ 32 bytes, sent as `Authorization: Bearer`, compared with `crypto/subtle.ConstantTimeCompare`.
- Only one reindex runs at a time. Extra calls wait for the running one.

### Vault folder and WebDAV

- All vault access goes through `os.Root` (Go ≥ 1.24): no escape via `..` or symlinks; symlinks are not followed.
- Size limits: `MAX_POST_BYTES` (default 1 MiB), `MAX_ASSET_BYTES` (50 MiB), `MAX_OBJECTS` (10 000 files read per scan). Over limit → skip + WARN.
- Paths that are absolute, contain `\` or control characters, or have an empty segment are rejected.
- Assets: extension allowlist `png jpg jpeg webp avif gif svg mp4 webm`.
- `.env.example` placeholders: a secret containing `change-me` is a config error, because the samples are public.
- Frontmatter size is checked before YAML parsing. `cover` must resolve inside `assets/`.
- Slug: `^[a-z0-9-]{1,100}$`. A file name with other characters (e.g. Cyrillic) is transliterated. If the result is empty and there is no `slug` → skip + WARN.

### HTTP server

- `ReadHeaderTimeout` 5 s, `ReadTimeout` 10 s, `WriteTimeout` 30 s, `IdleTimeout` 120 s, `MaxHeaderBytes` 16 KB.
- Vault scans carry context timeouts; `/dav/` requests raise the read and write deadlines to 10 minutes.
- Panic recovery middleware → `500` + ERROR log.
- Graceful shutdown on SIGTERM.
- No pprof or debug endpoints in release builds.

### Data

- SQLite: parameterized queries only; WAL; `busy_timeout`.
- Bounded growth: per-day aggregates, not raw events; `daily_stats` and `daily_uniques` are permanent, `daily_views`, `rum` and `http_daily` are pruned, and the search query table is capped with a TTL.
- `data/` is backed up by the host (outside the service); with accounts on this includes `data/pb` (PocketBase).

### Container

- Static binary (`CGO_ENABLED=0`, `-trimpath`), pure-Go SQLite driver `modernc.org/sqlite`.
- Runtime image: distroless static non-root, or `scratch`. No shell, no package manager.
- Compose example:
  ```yaml
  services:
    hyperhack:
      image: ghcr.io/<owner>/hyperhack:<version>
      user: "10001:10001"
      read_only: true
      cap_drop: [ALL]
      security_opt: [no-new-privileges:true]
      tmpfs: [/tmp]
      ports: ["127.0.0.1:8080:8080"]
      volumes:
        - ./data:/data
        - ./vault:/vault
      env_file: .env
      mem_limit: 512m
      pids_limit: 128
      logging:
        options: { max-size: "10m", max-file: "3" }
      healthcheck:
        test: ["CMD", "/hyperhack", "healthcheck"]
      restart: unless-stopped
  ```
- `.env` mode `0600`.

### Secrets

- Only in `.env`. `.env.example` has placeholders.
- Startup check: required secrets present and long enough, else exit 1.
- Never logged, never in error messages, never in the image.
- README documents rotation: `REINDEX_TOKEN`, `ALTCHA_HMAC_KEY`, `VISITOR_SECRET`, `AUTH_SECRET`, `SMTP_PASSWORD`, `POCKETBASE_SUPERUSER_PASSWORD`.

### Supply chain and CI

- GitHub Actions pinned to a full commit SHA.
- Minimal `permissions:` per job: `contents: read` by default; `packages: write`, `id-token: write`, `attestations: write` only in the release job.
- No `pull_request_target` with checkout of PR code. Fork PRs get no secrets.
- Dependabot: `gomod`, `github-actions`, `docker`.
- CI checks: `go vet`, `staticcheck`, `govulncheck`, tests with `-race`, CodeQL (Go).
- Release: build image, push to GHCR, attest with `actions/attest` (`push-to-registry: true`). Verify on the host: `gh attestation verify oci://ghcr.io/<owner>/hyperhack:<version> -R <owner>/hyperhack`.
- Image tags: semver without the `v` (git tag `v0.1.0` → image `0.1.0`), never overwritten. Compose pins a version, not `latest`. After a release, a PR moves the tag in `docker-compose.yml` to the new version.
- Repo settings: branch protection on `main` (PR and checks required, no force push), secret scanning + push protection, private vulnerability reporting. `SECURITY.md` explains how to report.

### Security tests

- XSS payload corpus through the Markdown → HTML pipeline.
- Path traversal keys for the vault and WebDAV.
- Go fuzz tests: frontmatter parser, Markdown render, TeX math, beacon decoder.
- Rate limiter, ALTCHA replay, Origin check, private endpoint CIDR checks.

## Proposed (not confirmed)

## Open questions


## Development rules

- Everything in English: code, comments, commits, docs, UI.
- Docs have a Russian copy: `README.md` + `README.ru.md`, `SPEC.md` + `SPEC.ru.md`. Every doc change updates both.
- Commits: Conventional Commits (`feat:`, `fix:`, `docs:`, `refactor:`, `chore:`).
- Never push to `main`. Branches (`feat/…`, `fix/…`, `refactor/…`, `dev`) and PRs.
- Never delete branches or commits. Revert instead. No rebase or force-push on published branches.
- No author-specific values in code or docs (domains, vault paths, keys). They go to `.env`.
- Confirm the path for service data before using it.
- Every decision change goes into this file and the Decision log.

## Decision log

- 2026-11-03 — One author, no registration.
- 2026-11-03 — S3 (Garage) only; WebDAV dropped.
- 2026-11-03 — Sync: `ListObjectsV2` polling + `POST /reindex` with token.
- 2026-11-03 — No site-wide analytics in the service. Per-post metrics only.
- 2026-11-03 — Anonymous likes and dislikes with a bot check.
- 2026-11-03 — Security: Caddy rate limit + CrowdSec, service write limits, ALTCHA on vote. No upstream DDoS protection. No challenge on entry.
- 2026-11-03 — Frontend: `html/template`, no framework. Light and dark themes.
- 2026-11-03 — Top bar: logo + name left, empty center, theme + RSS + GitHub right. RSS in MVP.
- 2026-11-03 — Views counted by the client script.
- 2026-11-03 — Public estimated reading time. Measured time on page is metric only. `/metrics` for VictoriaMetrics + Grafana dashboard.
- 2026-11-03 — `/metrics` on the main port, blocked in the reverse proxy.
- 2026-11-03 — Logs: `log/slog`, DEBUG / INFO / WARN / ERROR, JSON to stdout.
- 2026-11-03 — Post format: Obsidian properties `title`, `description`, `date`, `updated`, `tags`, `cover`, `slug`, `lang`, `draft`. Assets in `assets/`.
- 2026-11-03 — Separate Obsidian vault for the blog, synced by Remotely Save, no encryption.
- 2026-11-03 — Images: standard Markdown links; Obsidian wikilinks off, absolute paths, attachments in `assets`.
- 2026-11-03 — Project name: `hyperhack`.
- 2026-11-03 — Docker + Compose. Settings and secrets in `.env`.
- 2026-11-03 — Open source on GitHub, AGPL-3.0, GitHub Actions. Everything in English, Russian copy of docs, Russian UI via `DEFAULT_LANG`.
- 2026-11-03 — `DATA_DIR`, domain (`SITE_URL`) and rate limits in `.env`. `Caddyfile.example` with `example.com`. Visitor language switch next to the theme toggle. Ghost migration out of scope.
- 2026-11-03 — Posts: any `.md` at any depth except `assets/`, `.` and `_`; URL `/posts/<slug>`. Service mirrors the bucket to `./vault`; Caddy serves `/assets/*` from it. No Redis.
- 2026-11-03 — Server-side code highlighting (chroma). Bleve search (ru/en, fuzzy, prefix, boosts). Popular over `POPULAR_DAYS`. Pagination. Tag pages with hash colors. Full-text RSS. Full SEO set. `/healthz`. Limits and sizes in `.env`.
- 2026-11-03 — Extra private post metrics: daily views, read depth, traffic source, outbound clicks, code copies, device class, language/theme, daily votes, search stats.
- 2026-11-03 — Everything is one Go binary. External: Garage, Caddy, VictoriaMetrics, Grafana (already running).
- 2026-11-03 — Full security design (see Security). Votes keyed by anonymous `vid` cookie, not IP. `/reindex` private like `/metrics`. Theme in a cookie, no inline JS. Images only from `assets/`.
- 2026-11-03 — Go 1.27 (go1.27.3).
- 2026-11-03 — Config defaults: `POLL_INTERVAL` 60s, `READING_WPM` 200, `LOG_LEVEL` info, `LOG_FORMAT` json, `DATA_DIR` /data, `VAULT_DIR` /vault, `ALTCHA_MAX_NUMBER` 100000, `S3_REGION` garage. Log component `main`. The service listens on fixed port 8080.
- 2026-11-03 — Sync: S3 client `minio-go/v7`, frontmatter via `go.yaml.in/yaml/v3`, GFM. Mirror state in `VAULT_DIR/.hyperhack.json`. S3 down at startup: serve from the mirror; exit 1 only with no mirror. No Remotely Save prefix. Keys with a `.` or `_` segment are ignored (was proposed). `MAX_OBJECTS` counts all keys. An invalid frontmatter field skips the post. 3 S3 attempts per poll. `/reindex` waits for the sync and returns `204`.
- 2026-11-04 — Pages: theme and language switch via a no-JS form `POST /prefs`; cookies `theme` / `lang` (`HttpOnly; SameSite=Lax; Max-Age=1 year`, `Secure` on https). Logo from `assets/logo.svg`, built-in mark otherwise. Fonts Inter + JetBrains Mono, self-hosted. Pagination `/?page=N`: page 1 is `/`, other out-of-range values → `404`. `<html lang>` from the post; the top bar keeps the UI language. CSS and fonts at `/static/*`.
- 2026-11-04 — Search, tags, RSS, SEO: Bleve `v2.6.1`, in-memory index, one document mapping per language (`en`, `ru`). Fuzziness by word length: ≤ 3 letters 0, ≤ 6 letters 1, longer 2; prefix on the last word. Snippets keep only `<mark>`. Search works without JS; `search.js` swaps the results while typing (debounced). Results page `noindex`. Tags lower case, Obsidian characters, `/tags/<tag>` paginated like the main page. 24 tag hue buckets (FNV-1a hash), contrast checked in tests. RSS: `dc:creator` from `AUTHOR_NAME`, `atom:updated` from `updated`. Image `width`/`height` read from the mirror (`golang.org/x/image` for WebP); an asset change re-renders all posts. IndexNow: one ping per sync with new, changed and removed post URLs, not on the first index load. New `AUTHOR_NAME`; `DEFAULT_OG_IMAGE` is a path inside `assets/`.
- 2026-11-04 — Metrics, votes, limits: SQLite `DATA_DIR/hyperhack.db` (`modernc.org/sqlite` `v1.61.0`, `0600`, WAL). All-time counters per post and label (Grafana gets daily trends with `increase()`), daily views only for "Popular" (pruned after `POPULAR_DAYS`). Search queries: live requests from `search.js` (`X-Search: live`) are not stored, the settled query is; TTL 90 days, at most 10 000 rows, top 20 in `/metrics`, refreshed every 5 min. ALTCHA: `altcha-lib-go/v2` `v2.4.1`, v2 challenge with SHA-256, cost 1, `uint32` counter up to `ALTCHA_MAX_NUMBER`, key signature; own small solver `static/altcha.js` instead of the widget; signing keys derived from `ALTCHA_HMAC_KEY`; replay map capped at 100 000. Beacon: a delta on every hide and `pagehide`, sent with `fetch(…, {keepalive: true})` (JSON body), each with a random per-page-view id; the server sums time per view and clamps the sum to 4 h; time on page = average over views with reading time. Views and read depth: once per visitor per post per day; daily hashes in memory only (cap 200 000), `ip_prefix` = IPv4 address or IPv6 `/64`. Source `internal` for referrers from the site itself. Outbound hosts limited to links in the post. `/api/altcha` and `/api/vote` share `RATE_LIMIT_VOTE`; limiter tracks at most 10 000 clients. Vote cookie stored as SHA-256. "Popular" after "Newest" on page 1. `/metrics` in Prometheus text format written with the standard library.
- 2026-11-04 — Grafana, Caddy, README: dashboard `grafana/hyperhack.json` for a Prometheus-type data source on VictoriaMetrics (uses the VictoriaMetrics function `sort_by_label_numeric`); daily bars cover the day that starts at the bar, so today is shown. `Caddyfile.example` for Caddy `v2.11.7` with `caddy-ratelimit` `v0.1.0` (1200 requests per minute per client IP; `/static/*` and `/assets/*` are not counted) and `caddy-crowdsec-bouncer` `v0.14.1`; `/metrics` and `/reindex` (and their subpaths) answer `404` on the public domain; compression `zstd`/`gzip`. README: behind Caddy on the host, `TRUSTED_PROXIES` is the gateway of the Compose network. Full README in English and Russian.
- 2026-11-04 — Production Compose: image registry GHCR (confirmed). `docker-compose.yml` only pulls the released image, no `build:`, pinned to the latest release (`0.1.0`; image tags are the git tag without `v`). Local builds in `compose.dev.yml`, used only with `-f`; no `docker-compose.override.yml`. README Quick start uses the downloaded `docker-compose.yml` as is, and README documents upgrades and rollback.
- 2026-11-04 — Post cover as a full-width banner between the top bar and the text column: height `min(30vh, 320px)` (`min(25vh, 200px)` on screens up to 30rem), `object-fit: cover` centered, no rounded corners, `width`/`height` kept. Rendered from a `banner` block in the layout, outside `<main>`. Posts without cover unchanged.
- 2026-11-04 — Favicon: every page has `<link rel="icon" type="image/svg+xml">` pointing to `/assets/logo.svg` when the bucket has it, else to `/favicon.ico`. `GET /favicon.ico` serves the built-in mark as SVG (accent background, white mark, fixed colors), or answers `302` to `/assets/logo.svg` when the logo exists; `Cache-Control: max-age=3600`, since the logo can change with any sync. Never `404`.
- 2026-11-06 — Language switch as a dropdown: the top bar shows the current language, its menu lists English and Русский. A native `popover`, placed with CSS anchor positioning, so it opens and closes without JS; the menu buttons still post the `/prefs` form. Without `popover` support the buttons show inline.
- 2026-11-06 — Redesign. New tokens (`--uv`, `--ember`, `--uv-soft`…), font Onest instead of Inter, sticky 72px top bar; at ≤ 640px the site name is hidden so the bar fits one row. Text on `--uv-soft` is `--text`, because `--uv` text stays below 4.5:1 there in the dark theme. Hash colors for tags removed. Main page built from blocks in `home.md`, a reserved name in the vault root; default set without author text; `POPULAR_LIMIT` removed in favor of the `limit` of the `popular` block; only the first `posts` block is used. Post page: banner `min(48vh, 460px)`, server-built table of contents, heading markers, code block header, Obsidian callouts (`note`, `tip`, `warning`), "Share", "Previous post". Code copies also count the "Copy" button. Search palette on `Ctrl K`, `Cmd K` and `/`; `#tag` tokens in `q` (AND), counted in the 10-term limit; tag dropdown removed, the `tag` parameter stays. Motion only under `prefers-reduced-motion: no-preference`; CSP forbids inline styles, so a script sets `view-transition-name` through the CSSOM. No new endpoints.
- 2026-11-06 — `home.md` with no valid block falls back to the default set, so a typo cannot leave the main page empty. An unknown field in a block counts as invalid, so a typo in a field name is reported.
- 2026-11-06 — Post page details: over a banner the metadata is `--text` and the title has a `--bg` halo, because measured on a white cover in the dark theme `--muted` metadata and the bare title fall below the contrast minimum. The code language is an attribute shown by CSS, so it stays out of search text and RSS. Indented code gets the same header as fenced code.
- 2026-11-06 — Search palette details: `search.js` loads on every page and also serves the live results on `/search`, so the palette needs no new endpoint. `#tag` tokens stay out of the stored search queries: only words are stored, so typed tags cannot fill the table. Past either end of the list nothing is selected, and `Enter` opens the results page, the only way from the palette to results beyond the first page.
- 2026-11-07 — Motion details: `transition.js` is the only blocking script, because a deferred one misses `pagereveal`. The cover name goes on the whole banner, so the fade stays during the transition, and the post header gets its own name, so the cover does not paint over tags and metadata. Names go on block boxes only, since a wrapped inline link would skip the transition. `scale(.94)` and the number animation apply to like and dislike.
- 2026-11-07 — Math and diagrams in Obsidian syntax. Math: `$…$` / `$$…$$` turned into MathML on the server with `treeblood` `v0.1.16` and an own goldmark parser (the `goldmark-treeblood` wrapper treats any `$` as math); MathML allowlist in `bluemonday`. Diagrams: ` ```mermaid ` drawn in the browser by Pele 1.13.0, vendored and loaded only on posts that have one; Pele style attributes move to CSSOM, so the CSP stays as it is; zoom off. Fallback in both: the source stays visible.
- 2026-11-07 — Top bar and featured card: the language dropdown moves to the right end of the top bar (its own `/prefs` form). The main page search button is 36px high instead of 44px. The featured card gets a `--uv` tint so it stands out from the page; its "New post" label mixes `--ember` with 20% `--text`, because plain `--ember` on the light tint measured 4.24:1 (now 5.57:1 light, 8.01:1 dark). The top bar is 60px instead of 72px; on post pages the title sits in the middle of the bar, centered, up to two lines. "Share" becomes an icon button. The cards below the votes are lower: min height 64px instead of 88px, title at most two lines.
- 2026-11-07 — Main page: the `popular` block loses its "Subscribe via RSS" link, since the top bar already has RSS. A bad or unknown field in a `home.md` block no longer skips the whole block: only that field is ignored with WARN (the typo is still reported). An empty language entry is no text instead of an error, and a number is text, because clearing one language of `text` in the vault dropped the whole `intro` with its title.
- 2026-11-07 — Table of contents: the active `--uv` line in the side column becomes one bar that slides between items and stretches on the way (leading edge first, trailing edge 90ms later, 320ms). Position through the CSSOM, so the CSP stays; no animation with reduced motion. The fade of the top bar title is now listed in Motion too.
- 2026-11-07 — Year headings say "5 posts" instead of a bare number. Plural forms come from `key_one`, `key_few`, `key_many` in the i18n files; a language with a `_few` form uses the Russian rule, others the English one.
- 2026-11-07 — Own colors: `theme` with `light` and `dark` maps in `home.md` sets any color token of the site, and the same field in a post sets its page; missing colors fall back to `home.md`, then the built-in ones. Only hex values pass, and the colors go out as a separate content-hashed stylesheet under `/static/theme/`, so the CSP needs no inline styles. A bad entry is ignored with WARN, as in `home.md` blocks.
- 2026-11-07 — The `popular` block shows likes and dislikes next to views, and an eye icon instead of the word "Views". The votes come from one query for all posts, made only when the block has posts.
- 2026-11-07 — Built-in palette: plain neutral dark (`#0A0A0A`) and white (`#FFFFFF`) with gray surfaces, borders and secondary text; the only color is a plain blue accent (`#2563EB` light, `#3B82F6` dark), also used for `--ember`, `--uv-soft` and the favicon. The featured card loses its tint and sits on `--raise`. Code highlighting keeps its palette. Own colors in `home.md` work as before.
- 2026-11-07 — Top bar logo box grows from 40×29px to 47×34px (about 17%), same aspect ratio: the mark looked too small next to the 21px site name.
- 2026-11-07 — Logos in `home.md`: `logo` sets the top bar logo for the light and the dark theme and a separate favicon, as paths inside `assets/`. `assets/logo.svg` stays as the fallback, so existing sites do not change. The icon link loses `type="image/svg+xml"`, since the favicon can now be a PNG.
- 2026-11-07 — Social links in `home.md`: `github`, `x` and `telegram` add Telegram and X buttons with their marks and move the GitHub link out of `.env`; a missing field hides its button. `GITHUB_URL` stays as the fallback when `home.md` sets none of the three. Icon buttons narrow to 36px at ≤ 30rem so the bar keeps one row.
- 2026-11-08 — Local folder as a second content source, in explicit mode only: `LOCAL_VAULT_DIR`, never inferred from an empty `S3_ENDPOINT`; set with S3 values it is a config error. It is another `Bucket` copied into the mirror, polled by the same ticker with `ETag` = size + mtime. An empty or missing folder is an error and keeps the mirror. In this mode the service serves `/assets/*`, and over plain `http` drops `upgrade-insecure-requests`. S3 behavior is unchanged. One-command demo in `demo/`. Caddy plugins are recommended, not required, with `Caddyfile.minimal.example` for the stock image. Secrets and S3 keys containing `change-me` are rejected at startup.
- 2026-12-20 — Typography: heading weights drop from 800 to 700 (featured 650, row and card titles 600, prose h3 650) so the pages read calmer; `text-wrap: balance` on the intro, featured and post titles; tabular figures in the year counter.
- 2026-12-20 — SEO and loading: the home page gets a meta description from its intro (text, else title, capped at 160 characters) and a tag page `#tag — site name`; the two Onest fonts are preloaded in `<head>`; `/assets/*` served by Caddy carry `Cache-Control: public, max-age=2592000`.
- 2026-12-20 — Search palette on touch: a visible Close button sits in the search row (hidden on fine pointers, where Esc works) and the keyboard hints row is hidden; the palette fills the screen, so the backdrop is out of reach.
- 2026-12-20 — Phones: the featured card stacks, cover on top at full width in 16:9; the search palette becomes a full-screen sheet (`100vw × 100dvh`, no border or radius) at ≤ 640px.
- 2026-12-20 — Touch devices: press colour and press scale live inside `@media (hover: hover) and (pointer: fine)`, so a tap leaves no sticky blue tint on buttons or tags; touch keeps the browser's own tap highlight.
- 2026-12-20 — Post heading markers (`##`, `###` in the left margin on desktop) grow from 14px to 16px so they hold their own next to the post title.
- 2026-12-20 — Featured card: no blue border on hover; the cover gets a 1px `--line` ring (box-shadow, so nothing shifts).
- 2026-12-20 — Home and lists: the current tag filter gets a `--uv-soft` fill; a hovered row and the featured card highlight (the row plate sits on a pseudo-element and bleeds into the gutter, so nothing shifts); pager links turn `--uv` on hover.
- 2026-12-20 — Dark theme: `--uv-soft` rises to 18% in dark so pressed and active states read; `::selection` is tinted with the accent through `color-mix`; native scrollbars follow the theme (`scrollbar-color`).
- 2026-12-20 — Post page: `post.js` adds a back-to-top button in the corner once the reader is 1.5 screens in; it scrolls smoothly (instantly with reduced motion) and moves focus to the title. Its label comes from the new i18n key `to_top`. Heading markers already copy the anchor link.
- 2026-12-20 — Empty states and errors: the 404/503/429 page becomes a text block with a button-like link back home (same hover and press as other buttons); `.empty` gets breathing room.
- 2026-12-20 — Thumbnails: covers get WebP copies at `/thumb/{s|l}/assets/...?v=<mtime-size>`, made on first request and cached in `DATA_DIR/thumbs`; `s` 480px for the featured card and the phone banner, `l` 1600px for the desktop banner, never upscaled. Encoder `github.com/gen2brain/webp` (pure Go, no cgo), quality 80; scaling `x/image/draw`. Failed or oversized (over 40 MP) encodes `302` to the original asset. The old copies of an asset are pruned when it changes. `mem_limit` in the Compose example goes from 256m to 512m: decoding a 33 MP cover takes about 130 MB.
- 2026-12-20 — Images: the post cover and the featured card carry `fetchpriority="high"` and `decoding="async"`; a new deferred `media.js` sets `.media` on images that are not loaded yet and adds `.in` on load, and the CSS fades opacity over 160ms (no fade with reduced motion). Image boxes use `--raise` as background. Sizes already come from the attributes.
- 2026-12-20 — Prefetch and loading bar: HTML pages send `Speculation-Rules: "/speculation-rules.json"` (inline rules are blocked by the CSP); the rules prefetch same-origin documents on hover, skipping `/prefs`, `/search*`, `/metrics*`, `/reindex*` and `/rss.xml`. A new deferred `nav.js` shows a 2px top bar only when a link click waits more than 160ms; it never shows for external links, modified clicks, `/prefs` or `/api/*`. New endpoint `/speculation-rules.json`, everything else unchanged.
- 2026-12-20 — Motion pass: shared `--ease-out` `cubic-bezier(0.23, 1, 0.32, 1)` and duration tokens (`--press` 120ms, `--fast` 160ms, `--enter` 280ms) inside the reduced-motion block; press states dip buttons, icon buttons, tags, post cards and pager links to `scale(0.96)` (pager moves 1px); colour and border hover changes ease over 160ms; every `:hover` rule sits in `@media (hover: hover) and (pointer: fine)` so a tap on a phone leaves no sticky state; the frosted banner layer is hidden below 640px where the blur is costly.
- 2026-12-20 — `DEV_MODE` (default `false`): two modes. Production requires an `https` `SITE_URL` at startup and always sends `upgrade-insecure-requests`. `DEV_MODE=true` allows a plain `http` `SITE_URL` (local or VPN dev site) and drops the directive for it. The old rule dropped it for any `http` `SITE_URL` with `LOCAL_VAULT_DIR`.
- 2026-12-19 — Security hardening: `POST /prefs` checks same-origin `Origin` / `Sec-Fetch-Site` like `/api/*` (`403` otherwise). When an in-memory cap is reached the service drops the oldest entry instead of refusing input: ALTCHA replay entries expiring first at 100 000, and the oldest open page view at 100 000. Without `TRUSTED_PROXIES` set to the proxy address (the Compose network gateway with Caddy on the host), every client shares one address and all service limits are global. No new endpoints or settings.
- 2026-12-22 — Logo assets are compared by content hash: two logo keys with the same bytes are one picture, so the top bar renders a single `<img>` instead of the light and dark pair, and a favicon that is one of the top bar logos is written into the page as a `data:` URL (SVG percent-encoded, other images base64, up to 8 KB) and is no longer requested a second time. A separate favicon, a missing file or one over 8 KB keeps the `/assets/` link; `/favicon.ico` is unchanged.
- 2026-12-22 — Featured card: the cover moves to the right edge of the card, 45% wide and as tall as the card (`object-fit: cover`, clipped by the card radius), and the text sits on the left, vertically centered with 28/32px padding, instead of a small 1/4-width `4/3` thumbnail on the left. On a phone the card still stacks with the cover on top at 100% width in 16:9 and the 14px radius with its 1px ring. The cover now loads the `l` (1600px) thumbnail with a 480w/1600w `srcset`, like the post banner.
- 2026-12-22 — Featured title grows from 30px to 38px to hold its own next to the full-height cover, still under the 46px intro heading (30px on a phone). Post cards (`.featured`, `.row`, `.card`) answer the pointer: a new deferred `hover.js` leans them up to 6px away from the cursor (3px vertically) and scales them to 1.014, with a 560ms `cubic-bezier(0.22, 0.61, 0.36, 1)` transform transition for a slow, viscous follow. Fine pointers only; nothing with reduced motion; the transform is cleared when the pointer leaves.
- 2026-12-22 — Phones: the main page shows no covers. The featured card there is text only (the picture is hidden and its `<source media="(max-width: 640px)">` is a 1x1 transparent GIF, so the cover file is never requested); a post page still loads its banner cover when it is opened. `sizes` of the featured cover drops to `45vw`.
- 2026-12-22 — `hover.js` no longer checks `(hover: hover) and (pointer: fine)` or `prefers-reduced-motion` in JS: those queries came back false on desktop browsers and the cards stayed still. A touch pointer is skipped through `pointerType` instead, and reduced motion is left to the CSS transition (the card snaps). New `topbar.js`: the search field turns into the phone icon button (`.topbar.compact-search`) as soon as the gap to the site name would drop below 32px; the width of the open field is measured once, so the switch does not flicker.
- 2026-12-22 — Featured card: the date and the reading time move to the right of the title while both fit on its row (`.featured-head.both`); when only the reading time fits, the time stays right and the date goes under the title (`.featured-head.time`), otherwise both stay under the title. New deferred `featured.js` measures the single-line title (the link in a `nowrap` `h2`), the date, the time and the gaps; the reading time is preferred on the right because the date matters less to a reader. Head markup is `<div class="featured-head">` around `h2` and `.meta`.
- 2026-12-23 — Build and docs on go1.27.5: go.mod already required `toolchain go1.27.5`, while the Dockerfile built on `golang:1.27.3` (auto-downloading the newer toolchain) and CLAUDE.md, README.md, README.ru.md and SPEC.md still named 1.27.3. The builder image is now `golang:1.27.5` with its digest. No behaviour change.
- 2026-12-23 — Without `TRUSTED_PROXIES` the first request carrying `X-Forwarded-For` logs one WARN: all readers share one address, the rate limits and the visitor hash, and nothing said so. No behaviour change.
- 2026-12-23 — Dependencies: `golang.org/x/net` v0.65.0, `x/crypto` v0.62.0, `x/sys` v0.51.0, `x/text` v0.45.0, `klauspost/compress` v1.20.2, `altcha-lib-go/v2` v2.5.0, `bleve/v2` v2.6.4, `goldmark` v1.8.8, `x/image` v0.49.0, `modernc.org/sqlite` v1.64.0; `github/codeql-action` v4.39.7. No code change.
- 2026-12-23 — Theme on the next page: a page taken from the HTTP cache or a prerender made before the switch showed the old theme. `theme.js` is now blocking in `<head>` (like `transition.js`), reads the `theme` cookie on `pagereveal` and `pageshow` and fixes `data-theme` and `meta[name=color-scheme]` before the first frame, even when the HTML had no `data-theme` at all; its form wiring waits for `DOMContentLoaded`.
- 2026-12-26 — Preferences on mobile: `POST /prefs` compared `Origin` with `SITE_URL`, so LAN addresses, localhost and alternate hosts got `403`; it now matches the scheme and host the request reached, accepting missing/`null` `Origin` with `Sec-Fetch-Site: same-origin` and requiring a same-origin `Referer` when both headers are absent. The `403` is a rendered error page. HTML responses send `Vary: Cookie` and `Cache-Control: private, no-cache` so a language or theme change is visible on the next load. The language form shows a busy state and posts via `fetch` before reloading; touch prefetch waits for idle, sends one request at a time, respects `Save-Data` and cancels on form interaction or `pagehide`.
- 2026-12-27 — Accessibility: Google PageSpeed Insights scored the site 96/100; the failing nodes were `--uv`/`--ember` text on the `--uv-soft` tint (10% light, 18% dark), where the contrast came out at 4.45–4.49:1 (phone featured card, callouts). The accent moves from `#2563EB` to `#1D4ED8` in light and from `#3B82F6` to `#60A5FA` in dark, with `--uv-soft` following, and `TestTokenContrast` now also checks `--uv`/`--ember` on `--uv-soft` over `--bg`. README default-color tables updated.
- 2026-12-27 — Markdown and math: the sanitizer now keeps GFM task list checkboxes, table cell `text-align`, ordered list `start`, and the goldmark Footnote markup (extension enabled, `.footnotes` block with back links), so these no longer lose their meaning. Task lists replace the bullet with the checkbox and footnotes get a plain block style. Display math closes only on a line that ends with `$$` (trailing text stays in the TeX) and a lone `$` inside inline `$$…$$` no longer aborts the formula.
- 2026-12-27 — Adaptive post images: `/thumb/` gains `m` (720px), `h` (1080px) and `b` (1200px); the cover template offers 480w/720w/1080w/1200w/1600w. The 1200 copy keeps phones off the 1600 one: Chrome wants a little headroom over the CSS width times DPR. Markdown images under `assets/` get `src` = largest thumbnail below the source, `srcset` of thumbnails below the source width and `sizes="(max-width: 712px) calc(100vw - 32px), 680px"`, so a phone no longer downloads the 4K original. Widths live in `content.ThumbSizes`; the renderer gets URLs through `content.Renderer.Thumb` fed by `server.ThumbURL`.
- 2026-12-27 — Wide reading: on screens from 1000px `post.js` adds a `.wide-toggle` button (fixed above back-to-top, `aria-pressed`) that toggles `.wide` on the article: the side contents column folds away and the header and body take the full 1180px main column; prose image `sizes` follow the toggle. Below 1000px the button is hidden.
- 2026-12-27 — Post contents UX: the 250px side column is gone and the text column is centered. From 1000px the contents are an edge rail of one tick per heading (length by level, `--uv` and wider when active) with a hover/focus outline card opening to the left; below 1000px a top bar outline button opens a right-side `<dialog>` sheet 82vw wide (full height, rounded left corners, 44px rows). The old sliding `--uv` bar and its CSSOM code are removed; the `<details>` outline stays only as a no-JS fallback. Active heading logic is unchanged and now also marks the ticks.
- 2026-12-27 — Post column width: the base post column and header fill the same up to 1180px content width as the top bar; wide mode stretches the article to 90vw (5vw margins from the screen edges) and prose image `sizes` follow (1180px base, 90vw wide).
- 2026-12-27 — Theme wave direction: the View Transition snapshots stay as before and start at the click point. To dark, the new dark snapshot grows out of the click point (`theme-in`); to light, the old dark snapshot sits above the new one and shrinks back into the click point (`theme-out`). The no-View-Transitions sheet follows the same direction from the click point. Runs under reduced motion too.
- 2026-12-27 — Post footer and small UI: the "All posts" button is gone (the top bar logo returns to the list); the previous-post card is capped at 420px and the footer spacing is tighter; date and reading time are vertically centred in list rows; the code copy button is icon-only (two sheets, check on copy); page titles, the brand label and the tag description use a plain hyphen instead of an em dash; like and dislike stay neutral until hovered or selected; the top bar post title is one muted 16px line with ellipsis.
- 2026-12-28 — Image tags: every pushed tag publishes its version tag plus `:latest`; `:stable` moves only on major releases (`x.0.0`, starting from `1.0.0`). Non-release tags may be moved when created by mistake; release tags are never moved.
- 2026-12-27 — Page transitions: every cross-document navigation uses one always-on transition (outside the reduced-motion block): the old viewport is wiped away top to bottom in 14 stepped bands while the new page brightens out of a dark blur; the top bar stays pinned, the title and cover of a list <-> post morph as before. The scroll reveal and the separate post slide-down direction were removed. The page-motion block is a `TestMotionGated` exception like the theme wave.
- 2026-12-28 — Modal dialogs and the page behind them: `dialog:modal` gets `overscroll-behavior: contain` and `dialog::backdrop` gets `overflow: hidden` with `overscroll-behavior: contain`, so a scroll gesture over the backdrop or inside the search palette or the contents sheet no longer scrolls the page. The `overflow: hidden` lock on `html` for the open contents sheet is removed (it shifted the scrollbar and broke sticky elements).
- 2026-12-28 — Light dismissal of the palette and the contents sheet is native: both `<dialog>` elements carry `closedby="any"`, so a backdrop click closes them (and `Esc` keeps working). `search.js` and `post.js` keep a coordinate-checked click fallback only when `closedBy` is missing from `HTMLDialogElement.prototype`; the sheet also resets its drag transform and `aria-expanded` on `close`.
- 2026-12-28 — The search palette's Close button is declarative: `commandfor="palette" command="close"` (Invoker Commands), no click listener where the API exists; `search.js` wires a fallback only when `commandForElement` is missing from `HTMLButtonElement.prototype`.
- 2026-12-28 — Top-layer motion: the search palette, its backdrop and the language popover animate with `transition` on `opacity`/`transform` plus `@starting-style`, `transition-behavior: allow-discrete` and `overlay`, instead of `animation` on the open state; both entry and exit are animated (160ms palette, 120ms backdrop and menu). All of it stays inside the reduced-motion block.
- 2026-12-28 — Theme toggle returns to the system: `theme.js` compares the picked scheme with `prefers-color-scheme`; picking the one the system already shows clears the `theme` cookie (`Max-Age=0`), removes `data-theme` and sets `meta[name=color-scheme]` back to `light dark`, so the page follows later system changes. Any other pick stores the theme as before. Without JS the `/prefs` form still pins the theme.
- 2026-12-28 — Post contents: the outline is a branched tree (BranchedMenu-style) instead of flat lists. Headings nest recursively (`h2` → `h3` → `h4`): a heading with children is a section with a chevron that folds it; leaves are links. Every section draws a vertical trunk and curved branches as SVG (path geometry computed on the server in `server.tocTree`, `pathLength="1"` reach paths animated by `stroke-dashoffset`); the active heading draws the accent line through its parent sections and slides a marker on the left rail. Rows are 44px for touch, long titles truncate with an ellipsis, no icons; without JS all sections stay open and every heading stays a link. `post.js` keeps only the active-item logic and fold toggles; the tree motion lives in an always-on `Contents tree` block like Interactions.
- 2026-12-28 — Contents tree matched to the BranchedMenu reference: class names and values follow the component (`branched-menu`, `__section/__head/__body/__fold/__tree/__lines/__base/__reach/__item/__chev/__marker`, row 36px, indent 40, trunk 14, radius 10, font 14, pad 6, marker 16px, draw 400ms, fold 300ms, `--bm-*` variables mapped to `--text`, `--uv`, `--muted`). Headings nest recursively; sections fold with the chevron, leaf rows are links; hover uses `.has-hover` instead of the `hover` media query, and the tree's motion stays always-on (outside `prefers-reduced-motion`) like Interactions so it runs on the author's reduced-motion desktop. The server still computes the SVG paths.
- 2026-12-28 — Contents tree details: branch lines are 2px wide, the marker is 24px tall and also marks a top-level heading that has no children (a top-level leaf or an active section head), not only a child inside an open section.
- 2026-12-28 — Contents tree polish: rows are 30px apart (less empty space), and the left rail carries a glow segment that follows the pointer and fades out with a gradient whose length is 35% of the menu height (set through the CSSOM on `pointermove`, hidden on `pointerleave`).
- 2026-12-28 — Content reveal instead of the page wipe: the cross-document view transition (wipe, blur glow, title/cover morph, `vt-nav` names) is removed. `transition.js` still runs blocking in `<head>`: it adds `.rv` to `<html>` and an `IntersectionObserver` marks each content block (home blocks, post header/votes/nav, every prose child, main blocks of search/tag/error pages) with `.in` as it scrolls into view; the block starts 100px lower, fades in over 500ms with `cubic-bezier(0.215, 0.61, 0.355, 1)` (power3.out), and blocks entering in the same batch are staggered by 50ms through the CSSOM. Runs under reduced motion like the other page motion; without JS nothing is hidden. The observer's top root margin reaches 100000px above the viewport, so a jump down the page (hash link, back-to-top, find) still reveals skipped blocks.
- 2026-12-28 — Footer backlight is the original GradientASCII itself: the React Bits component ported to plain JavaScript (same four WebGL2 shaders and the settings from its usage example: `rise`, colors `#ff5d00`/`#ffffff`/`#ffffff`, `cellSize` 20, density 0.55, glyphOpacity 0.6, glow 0, softness 1, scale 1.05, gradientOpacity 0.8, grain 0.06, mouse scramble, intro). The canvas is a 760px centered box with a side mask so the rise reads as a dome clear of the footer links; the light theme swaps the palette to `#ff9a5c`/`#e2570a`/`#8a2c02`. It renders only while visible and stops after the last frame under reduced motion; the earlier hand-drawn Canvas 2D versions and the `--fx-*` tokens are gone.
- 2026-12-28 — Footer backlight geometry: it is no longer a 760px box tied to the content column or the footer's width. The canvas is `80vw × 15vh`, centered on the screen, pinned to the bottom edge of the page, side mask kept; `.foot` loses its min-height and gets `padding-bottom: 18vh` so the links sit 18% of the screen height above the bottom edge (the old ≤640px rule with 168px is gone).
- 2026-12-28 — Contents rail glow is white and quieter: `--text` instead of `--bm-accent` in the gradient, resting opacity 0.35 instead of 0.9, and the segment is 15% of the menu height capped at 64px (was 35%) so it reads as a short highlight rather than a long blue stripe.
- 2026-12-28 — Contents rail follows the active heading: the left rail is a dim white line that fades to nothing at both ends, bright around the current item (its centre comes from `--bm-active`, set in `post.js` from the active link's row); the accent reach lines and the short marker stay.
- 2026-12-28 — Contents tree matches the BranchedMenu customize preset: width 256px, row 30px, indent 45px, trunk 17px, radius 8px, line width 2, font 14px, draw 350ms, fold 250ms, and section heads take the component's 9px vertical padding. Inactive branch strokes are opaque gray (`color-mix(--text 23%, --bg)`, close to `#3f3f46` in dark) instead of translucent white, so overlapping strokes no longer grow brighter at junctions; hover and active states stay as they were. `tocTree` constants and the SVG width (45) mirror the numbers.
- 2026-12-28 — Page reveal runs one wave at a time: the reader's first scroll ends the intro wave and any new batch ends the previous wave (`.settled` → `animation: none`), so a scroll never plays in parallel with the intro; the 50ms stagger is capped at 6 steps (300ms) so adjacent headings do not queue for seconds. `transition.js` keeps the current wave and `TestRevealScript` covers the settle swap.
- 2026-12-28 — Contents links glide to their heading with an ease-in-out curve (360–800ms by distance) instead of teleporting; jumps longer than four viewport heights (long articles) still go instantly. `post.js` sets the hash through `history.pushState`, stops a glide on wheel/touch/key/pointer input, and leaves modified clicks alone.
- 2026-12-28 — Language switch happens in place: `prefs.js` posts `/prefs` (the cookie), fetches the page once more in the new language and walks the live DOM beside the fetched one, swapping only text that differs (`.prose`, `.palette-list`, `.palette-chips` skipped; script-made controls skipped by selector). Translatable attributes and the article `data-*` labels are updated there too; script-built labels (copy, back-to-top, wide toggle) and the language menu `aria-current` are synced. Changed text is replaced by one span per word that blurs in from above like BlurText (10px blur and opacity 0 → 1 over 380ms linear, 50px rise over 380ms cubic-bezier(0.34, 1.3, 0.64, 1), 60ms per word step capped at 120ms; the whole swap settles within 500ms) and is restored to a plain text node afterwards; the reveal runs under reduced motion too, like the other page motion. Error pages swap as well (the page fetch accepts any `text/html` response). No reload: scroll position and runtime state stay.
- 2026-12-28 — Wide reading width change is animated: clicking `.wide-toggle` eases the article between the two column widths (420ms, cubic-bezier(0.22, 0.61, 0.36, 1)); `post.js` reads the computed width and margins in pixels before and after the class toggle and runs a WAAPI animation from old to new, because `width: auto` cannot transition; a click during the motion cancels the running animation and starts from the current width. Text reflows live during the motion; the `sizes` swap stays in the same click.
- 2026-12-28 — The navigation bar no longer starts for `/rss.xml` links: browsers download the feed instead of navigating, so `pagehide` never fires and the 2px bar stayed above the top bar. `TestNavScript` covers the exclusion.
- 2026-12-28 — Theme wave on phones and WebKit: clipping the View Transition snapshots runs on the main thread (WebKit caps it at 60Hz; Gecko has no composited clip-path) or too slowly for a phone GPU, so phones (`pointer: coarse`) and WebKit take the click-point disc instead: a circle of the new (or old) theme colour scaled by `transform` from the click point, which runs on the compositor at the display refresh rate, same 480ms easing. Desktop Chromium and Gecko keep the snapshots. `TestThemeWaveDisc` covers all three paths.
- 2026-12-28 — Footer backlight on every desktop browser: the canvas grows to `45vh` tall (was `15vh`) and stays `80vw` wide (10% margins, in the requested 10–15% range), so the ASCII dome's crown reaches the footer row and peeks up in the empty gap between the site name and the links (footer `padding-bottom` remains `18vh`). The side fade moved from a CSS `mask-image` into the field shader, because masking a WebGL canvas blanked it in some desktop browsers. The effect ignores `prefers-reduced-motion` and always runs the intro, time, grain and mouse scramble — the original's `reduce` stop left it frozen on readers' desktops, which report `reduce`.
- 2026-12-28 — Footer backlight is responsive: side margins stay on wide screens (`80vw`), while up to 900px the canvas is full width (no side margin). `.foot` uses `--foot-space: clamp(56px, 12.6vw, 18vh)` as its bottom padding (it shrinks with the screen), and the canvas height is `2.5 × --foot-space`, so the dome's crown stays flush under the footer row on every size and the footer name/links never overlap the effect.
- 2026-12-28 — Stylesheet size: the served CSS drops from ~77 KB to ~49 KB. Chroma palettes are no longer written four times (explicit light/dark plus system-preference fallback): one rule set uses `light-dark()` over the `color-scheme` token, leaving four tiny theme-scoped rules for the bold/italic differences. `minifyCSS` strips comments and redundant whitespace when `style.css` (plus the chroma rules) is loaded into memory; the source file on disk stays readable. `TestMinifyCSS` and `TestStatic` cover the minifier, the preserved `calc()` spacing and the `light-dark()` palette.
- 2026-12-28 — Footer backlight side margins really gone on narrow screens: the canvas was already 100% wide there, but the shader still faded the outer 10% on each side and read as margins. `footfx.js` now passes `uFade` (0 when the canvas spans the viewport, 0.1 on the 80vw desktop layout), so the dome runs edge to edge on phones and keeps the side fade on desktop.
- 2026-12-28 — Footer backlight is full-bleed on wide screens too: the canvas is `100vw` (not the footer column's `80vw`), `html` gets `overflow-x: clip` so the extra viewport width adds no scrollbar, and the field shader fades the outer 10% per edge above 900px — a smooth falloff to the screen edge instead of a margin with a visible cut-off; below 900px `uFade` stays 0.
- 2026-12-28 — Footer backlight on every page: the canvas is unconditional in `layout.html` and `footfx.js` moved from the home-only append into the base JS list (`FooterFX` and the per-page guard are gone), so posts, tag pages, search and error pages get the same footer effect.
- 2026-12-28 — Footer backlight in the light theme: the effect switches to `lightMode: true` (normal blending over the orange glow) and the glyph ink is dark gray `#2b2b2e` with 1.7× alpha instead of the pale additive glyphs that washed out to white on white.
- 2026-12-28 — Footer on desktop is half as tall: above 900px `--foot-space` halves to `clamp(56px, 6.3vw, 9vh)` (1280×900: 161px → 81px), and the backlight height follows at `2.5 × --foot-space` (403px → 202px), so both the footer row and the effect sit twice as low while the dome's crown still lands just under the row.
- 2026-12-28 — Error page number: the 404, 403, 429 and 503 pages show their status as a large canvas number above the title, drawn by the deferred `errorfx.js` (error pages only) — the React Bits FuzzyText component ported to Canvas 2D with the props from its example: `colorSplit` 0.7, `trigger` click, horizontal direction, `baseIntensity` 0.05, `hoverIntensity` 0.7, `fuzzRange` 30, `sliceSize` 6, 60 fps, `transitionDuration` 25, intro over 1100ms, `glitchMode` every 2000ms for 240ms and a burst on click. No React and no inline styles (CSP); the number is the canvas fallback text and its `aria-label`, the size comes from CSS `font-size: clamp(4rem, 18vw, 11rem)` and `margin-left: -74px` cancels the canvas side padding so the digits start at the title's edge. It runs under reduced motion too (no gating), the ink colour follows the theme by sampling the computed colour every 250ms, and the split copies blend light on dark and multiply dark on light. `TestErrorPageCode` covers the four statuses and that other pages do not load the script.
- 2026-12-28 — Blocks already on screen at load no longer animate: `transition.js` marks every block whose top is above the fold as `.in` and `.settled` before it adds `.rv`, then observes only the rest, so the first screen paints as is (a post no longer assembles from separately moving headings, paragraphs and photos) and the 100px rise with the 50ms stagger stays for blocks scrolled into view. `.rv` is added at `DOMContentLoaded` instead of before parsing, so a slow deferred script cannot leave the first screen hidden; the intro wave and its first-scroll settle are gone because the intro no longer plays, and `TestRevealScript` covers the static first screen and the remaining wave swap.
- 2026-12-29 — Theme wave on phones: phones take the View Transition snapshots again, like desktop Chromium and Gecko, so the circle growing from the click point reveals the page itself instead of a flat sheet of the theme colour covering the interface. Only WebKit (clips snapshots on the main thread, capped at 60Hz) and browsers without `startViewTransition` keep the transform disc.
- 2026-12-29 — Featured post card: the React Bits BorderGlow component ported to the home featured block — `.featured` keeps the card markup and gains `border-glow-card`, an `.edge-light` span and a `.border-glow-inner` wrapper; the CSS carries the mesh-gradient border, the edge fill, the outer glow and the intro sweep from the component with the example props (edgeSensitivity 30, glowColor `40 80 80`, borderRadius 28, glowRadius 40, coneSpread 25, glowIntensity 1.0, colors `#c084fc`/`#f472b6`/`#38bdf8`, fillOpacity 0.5). `glow.js` (base JS list, like `featured.js`) tracks the pointer with `pointermove`, writing `--edge-proximity` and `--cursor-angle` through CSSOM (no inline styles under CSP) and plays the one-shot mount sweep; the card background stays the `--raise` token with the light/dark border, shadow and blend variants switched by the theme selectors, and the glow block sits in a new always-on `/* Border glow: … */` exception of `TestMotionGated` so it runs under reduced motion too.
- 2026-12-29 — Border glow stays on the frame: the component's `::after` mesh-gradient fill inside the card is removed (with its `--fill-opacity` and `--glow-fill-blend` vars), leaving only the gradient border ring `::before` and the outer `.edge-light` glow; the card surface under the pointer is untouched.
- 2026-12-29 — Theme wave on phones stays smooth: the View Transition snapshots are laid out at 200% and scaled back with `transform: scale(0.5)` (origin 0 0), so the browser rasterises the clipped layer at half resolution and repaints a quarter of the pixels per frame while the `clip-path` circle animates; the keyframes use the doubled `calc(var(--vt-x) * 2)` coordinates to match, and the animated snapshot carries `will-change: clip-path`. Same circle from the click point and same directions, no change in `theme.js`.

- 2026-12-29 — Home page horizontal drift on phones: `.edge-light` of the BorderGlow featured card is inset `calc(var(--glow-padding) * -1)` (40px) and poked 24px past a 360px screen, so mobile browsers widened the layout viewport and let the whole page pan sideways leaving an empty band. `body` now carries `overflow-x: clip`, which clips the glow at the viewport (the wide post mode at 90vw is inside `body`, so it is not cut) without creating a scroll container, so the sticky top bar and the fixed controls keep working.
- 2026-12-29 — Featured card on phones and desktop: the BorderGlow intro sweep plays on every device (no shortened touch variant). A mouse drives the border through CSS hover as before; a finger lights it at the touch point while it rests on the card (`pointerdown`/`pointermove` of that pointer) and after `pointerup`/`pointercancel` the glow fades to zero and `sweep-active` comes off within a second. A finger `pointermove` that is not pressing the card is ignored, so scrolling does not repaint the glow; CSS keeps the border off on touch without a sweep via `:root:not(.has-hover) .border-glow-card:not(.sweep-active)`, while hover stays gated by `.has-hover`, so a sticky tap hover cannot leave it lit. The card background is the `--uv-soft` blue tint on every screen (it was `--raise` on desktop and inside the glow ring, which made the card black during and after the glow in the dark theme); the ring's inner cover is the opaque `color-mix(in srgb, var(--uv) 10%, var(--bg))` (18% in the dark theme) so the surface under the glow matches the card. `TestGlowScript` covers the touch and mouse paths.
- 2026-12-29 — Theme and site color select: the two theme buttons are replaced by a GlideSelect chip (the React Bits GlideSelect component ported to the site stack: `.glide-select` classes, 38px chip, 34px rows, radius 12px, 220ms pill glide, 180ms pop and 120ms out, 160ms label `gs-swap` blur) inside a `POST /prefs` form. Its native `popover` menu holds the three theme rows — System, Light, Dark — in a listbox with the gliding pill and check, and right of a 1px divider a column of three site color swatches (orange, blue, purple); phones (≤ 640px) take the component's large size (44px chip, 40px rows and swatches, 224px menu). `theme.js` picks the theme and the color in place, writes the `theme` and `accent` cookies (both readable from JS), syncs both on `pagereveal`/`pageshow`, and keeps the menu open on both a theme pick and a color pick (no close on pick, so the open popover is in the View Transition snapshot and the menu is not refocused). System is the absence of the `theme` cookie and of `data-theme`; the `/prefs` form clears the cookie on `theme=system`. This replaces the 2026-12-28 rule that picking the scheme the system already shows returns to the system: picking Light or Dark now pins it, and System is its own choice. A theme change whose effective scheme differs plays the existing wave from the picked row; a change that keeps the effective scheme applies at once. The `accent` cookie (`data-accent` on `<html>`, default blue) selects one of three accent token sets (`--uv`, `--ember`, `--uv-soft`) and the GradientASCII footer palette that follows it; the no-JS footer fallback gradient uses `--uv`. `hover.js` skips the select controls, `prefs.js` syncs `data-aria-theme`, and the Select motion block joins the `TestMotionGated` exceptions; `TestTokenContrast` covers every accent set, `TestThemeSelect` the markup and the server state, and the node tests in `theme_test.go` cover the cookie rules, the swatches and the pill.
- 2026-12-29 — Page open animation: the first screen animates again, but as one sheet. `transition.js` adds `.rv` before the first frame again and marks every block above the fold `.in` at load with no stagger (all share the same `page-in` 500ms / 100px animation, so headings, text and cover move together instead of tearing apart), then queues them as the opening wave so the first scroll wave settles them; blocks below the fold keep the 50ms-staggered reveal on scroll. The opening wave waits for `pagereveal` when the document was prerendered, so a prerendered page plays the entrance when the reader lands on it; on a normal load it starts at `DOMContentLoaded`. `TestRevealScript` covers both paths.
- 2026-12-29 — Featured glow above the cover: `.border-glow-card > .edge-light` is `z-index: 2` instead of 1, so the BorderGlow glow paints over `.border-glow-inner` (the cover image and the card background alike) instead of being hidden behind the cover that reaches the card edge; the layer stays `pointer-events: none`. `TestGlowScript` holds the rule.
- 2026-12-29 — Theme select chip in the closed state: its `--raise` fill, ring and shadow made it lighter than the other top bar buttons; closed it is now transparent with `--muted` ink and a same-ink chevron like the icon buttons, hover and open tint with `--uv-soft`/`--text` (the menu surface stays `--raise`).
- 2026-12-29 — Specular buttons: the React Bits SpecularButton is ported to the site stack (vanilla JS + CSS, WebGL2 shader and math from the component, no React and no inline styles) and applied to every small button: votes, share, code copy, back-to-top, wide toggle, pager, search submit, error back link, palette and contents close, the top bar controls (search field or icon, theme chip, language, contents) and footer links. Each button gets `.specular-button` and a `.specular-button__light` canvas under its content; `specular.js` is rendered last so it also sees the buttons `post.js` creates, paints through one shared WebGL2 context blitted into each button's 2D canvas (no GL context limit on long posts) and drops the base hairline the component draws (existing CSS borders stay). The resting border decides the idle light: bordered buttons idle at `idleIntensity` 0.35 with `proximity` 250px; borderless buttons, the top bar and the footer stay dark until hover or press (`idleIntensity` 0, `proximity` 1px). The light is `--uv`, following the theme and site color. `TestSpecularScript` covers the shared context, idle, hover, press, theme recolor and resize.
- 2026-12-29 — Specular buttons on touch: the per-frame WebGL-to-2D `drawImage` blit is the expensive step (the 2D canvas copies from the WebGL canvas), and after a tap the ghost light used to keep settling for over a second (press decay 1.2s plus level 7/s) while the next control was already tapped, so switching between the theme chip and the language toggle on the top bar dropped frames. Touch now uses a 1.5x backing ratio instead of up to 3x, ignores touch `pointermove`, clears `press` on `pointerup` and fades the level at 24/s, the 2D copy uses `globalCompositeOperation: copy` without a separate clear, and `measure` skips unchanged boxes instead of redrawing on every observer/fonts call. `TestSpecularScript` covers the touch path (1.5x canvas, ignored touch move, fast release).
- 2026-12-29 — Specular buttons across tags and posts, plus top bar and menu polish: `.tag`, `.row`, `.card` and `.post-card` now carry the SpecularButton canvas too (the home `.featured` keeps BorderGlow only); a resting border counts only when all four sides have one, so bordered chips idle and follow the pointer while list rows/cards with a top separator stay hover/press-only. All top bar controls (search field, theme chip, language, contents) are 44px tall; theme row labels use `line-height: 1.35` so Cyrillic descenders are not clipped; clickable controls, tags and cards take `user-select: none`. The theme select switches its popover to manual mode in `theme.js` and dismisses it itself (outside pointerdown or Escape); while a theme wave runs, outside presses are ignored and menu presses are hit-tested through the view transition overlay to the row under the pointer, so rapid theme switching neither closes the menu nor loses the pick (`§ Small buttons`, `§ Top bar`). A site color pick walks `--uv`/`--ember`/`--uv-soft` inline from the old to the new color along the Oklab chord over 600ms (smoothstep, `.accent-mixing` mutes per-element transitions), the footer palette mixes along the same chord, specular rims follow `accentmix` events, and a new `§ Site color walk` documents it. `TestAccentMix` covers the walk, `TestSpecularScript` the border rule.
- 2026-12-29 — Specular follow-up: top bar controls are the low 36px on desktop again (search, theme chip, language, contents all equal; 44px at ≤ 640px); tag chips play the ghost rule (no idle light, no 250px proximity — light only while hovered or pressed); tag pills, search cards, previous-post card and row canvases clip to their own rounded shape, and the row canvas is 12px wider per side to match the `.row::before` plate (radii 12/16/999), so the rim sits flush on the plate and the halo no longer bleeds past it. `TestSpecularScript` still covers ghost vs bordered classification; no markup change.
- 2026-12-29 — Row rim and old highlights: the row canvas had `width: auto` but kept its `calc(100% + 48px)` height, so as a replaced element it used its intrinsic width×height ratio (1243px instead of 1252px) and the rim sat 12px inside the plate again; both width and height are now `auto` with left/right -36px and top/bottom -24px, and the rim lines up with `.row::before`. The tag hover rule (accent border + `--uv-soft` fill), the tag press border/tint and the search field hover accent border + press tint are gone from Interactions — tags and the top search button show only the SpecularButton light on hover/press.
- 2026-12-29 — PulseHeart like reaction and dislikes removed: dislikes are gone from the store, API, metrics, templates, i18n, README and Grafana (the `votes` table only allows `vote = 1`, opening an older database deletes `vote <> 1` rows and `vote` counter labels other than `like`; the API accepts `like`/`none` and answers `{likes, vote}`; `/metrics` keeps `hyperhack_post_likes`, drops `hyperhack_post_dislikes`; the popular block shows eye views plus a pink `#ff4d6d` filled heart with likes). The post reaction is the React Bits PulseHeart ported to vanilla JS (`static/pulse-heart.js`) and CSS: server-rendered outline heart + count in a pill, 560ms press (shrink to 0.3 at 40% with overshoot 1.7, pill beat 3%, pink filled flip and 8% pink pill, 350ms digit roll, count at half glyph size, 28px glyph), pointer press runs it, keyboard swaps instantly, the vote runs optimistically through ALTCHA and a rejection rolls state and animation back, `aria-pressed` and a visually hidden "Like, N" label, disabled without JS. `TestPulseHeartScript` covers enable, animation, flip and roll, keyboard, rollback and server truth. `SPEC §Likes` and the post footer describe it.
- 2026-12-29 — Tag specular proximity fix: the specular hit test measures distance to the rounded box (signed distance), not to the bounding rectangle, so hovering the empty corners around a pill no longer lights tags; hover-only buttons fade at 24/s when the pointer leaves so passing by does not leave a glow trailing.
- 2026-12-29 — One specular rule for every button: the resting border no longer adds an idle light or a 250px proximity glow (`idleIntensity` 0, `proximity` 1px everywhere; `specular.js` drops the border/ghost classification). The post footer share button, previous-post card, code copy, back-to-top and wide toggle now light only while hovered or pressed, exactly like the top bar, tags and post rows on the home page; leaving the button fades the light at 24/s. `TestSpecularScript` now asserts zero idle light for a bordered button and no light from a nearby pointer.
- 2026-12-29 — Like button matches the other buttons and old hover frames go: the separate PulseHeart component (`pulse-heart.js`, pill shape, swell/flip/roll animation, its test) is removed; the like is now a regular `.vote.like.specular-button` (44px, 12px radius, `--line` border, `--raise` background, 18px heart outline filled `#ff4d6d` when liked, count in `--text`) with the same SpecularButton hover/press rim as share and all other controls, toggled through the same ALTCHA vote handler in `post.js`. Old accent hover/press borders and tints are removed from every SpecularButton (`vote`, `post-card`, `copy`, `to-top`, `wide-toggle`, `pager`, `error`, top bar and footer controls): only the specular light plus the shared press dip remains. `TestSpecularScript` covers the hover-only rule; the post tests expect the new vote button.
- 2026-12-29 — Touch and Chrome focus polish: `-webkit-tap-highlight-color: transparent` moves into the `*` reset (no new CSS file, no library), removing Chrome's blue rectangular tap flash around rounded buttons; the global `:focus-visible` rule no longer sets `border-radius: 4px`, which had squared pills and cards while focused and let the outline spill past their shape. On touch, lifting a finger now marks dirty and fades only the lit button's canvas (thresholded by the same press/level values the tick uses); before, every specular canvas on the page redrew once per tap, which lagged pages with many buttons. `TestSpecularScript` checks that inactive canvases are not redrawn on touch lift.
- 2026-12-29 — Longer specular tail: the light now fades at 10/s (was 24/s) after the pointer leaves or a finger lifts, and the press boost decays at 4/s (was 5/s), on both mouse and touch; `quicken` is gone and every device shares the same easing. `TestSpecularScript` checks the touch fade is still visible at ~160ms and gone by ~800ms.
- 2026-12-29 — Row light on touch: `.row.specular-button > .specular-button__light` had `width: auto; height: auto`, so the replaced canvas took its intrinsic `width`/`height` attributes (already multiplied by the backing ratio — 1.5x on touch) as CSS pixels; on a phone the canvas grew 1.5x and the clipped light extended far below the pressed post row. The canvas now gets explicit `width: calc(100% + 72px)` and `height: calc(100% + 48px)` with `left/right: -36px`, matching the row plate at every pixel ratio.
- 2026-12-29 — Touch scrolling no longer twitches post blocks: `.row` and `.card` skip pointerdown for non-mouse pointers in `specular.js`, so touching the post list to scroll does not light a row; a touch drag over 8px calls the same clear path as pointerup (light fades from that point instead of waiting for `pointercancel`), and `press.js` tracks the pointerdown position and removes `.press` once the finger moves 8px. `TestSpecularScript` covers the drag-cancel path (light drops after a touch move, the button still lights before the drag).
- 2026-12-29 — Stylesheet split for agents: `web/static/style.css` is gone; the source lives in `web/static/css/` in 15 files of 100–400 lines (theme, base, topbar incl. footer, select, home, lists, palette, post, toc, prose, widgets, mobile, interactions, specular incl. the Interactions block, motion). `cssSources` in `internal/server/css.go` fixes the concatenation order and `styleCSS()` reads them at startup before the usual `minifyCSS`; `/static/style.css` and its hashed URL are unchanged, no preprocessor or dependency is added. The clickable-control `user-select: none` group moved to `base.css` as a `:where(...)` reset (zero specificity). Guard tests: `TestStyleSources` checks each file is 100–400 lines, brace/paren/bracket balance per file and after concatenation/minification, the old `style.css` is gone; `TestStyleInvariants` checks `-webkit-tap-highlight-color: transparent` in the `*` reset, no `border-radius` in global `:focus-visible`, explicit `width/height: calc()` on the row specular canvas (no auto), the `:where()` reset and no `@import`. Agent rules in `CLAUDE.md`/`CLAUDE.ru.md` now carry a full CSS section (file map, cascade order, motion, tokens, focus/touch, specular invariants).
- 2026-12-29 — Page transitions back with the reveal: the old cross-document View Transition (found in history from `93c21fd`, removed by `929d43a` in favour of scroll reveal) is restored in `css/motion.css` and `transition.js` alongside the scroll reveal. Every same-site navigation gets `vt-nav`, the old page is wiped away in 14 steps (420ms), the new page brightens from blur (520ms), the top bar stays pinned and the title/cover morph between the list and the post. The merged `transition.js` sets the names on `pageswap`/`pagereveal`, marks the first screen `.in.settled` on a same-site navigation so the transition snapshot has its content and no page-in runs under the wipe, keeps the opening `page-in` wave for a direct load, and leaves the 50ms below-fold scroll reveal working. `TestRevealScript` adds a `nav` mode (vt-nav + settled first screen); `TestMotionGated` expects `@view-transition` and the wipe/glow rules again.
- 2026-12-29 — Ready-page transitions: a same-site navigation no longer adds `.rv` before the first frame; the new page is fully rendered when the view transition snapshots it, and the scroll reveal starts only after `vt.finished` (900ms fallback) with the first screen settled. `vt-nav` is also added in `pagereveal` when a view transition exists, so prerendered pages (whose script ran before `pageswap` wrote `vt-from`) get the same wipe and glow instead of the unstyled root switch. `hover.js` no longer snaps `.featured`, `.row`, `.card` or `.post-card` back on pointerdown: removing the lean moved the stretched link out from under the click and made the first click miss. `TestRevealScript`'s `nav` mode checks `vt-nav` without `rv` before reveal, then the post-transition reveal.
- 2026-12-29 — Cross-document page transitions removed again: the restored `@view-transition` wipe/glow still read as ragged in Chrome, so `@view-transition`, the wipe/glow rules, `vt-nav`/view-transition names and the `pageswap`/`pagereveal` handover are gone; navigation is a plain page load. `transition.js` is back to the content reveal only (opening `page-in` wave for the first screen as one sheet, 50ms scroll reveal below the fold) and `TestRevealScript`/`TestMotionGated` guard the reveal-only state again. The `hover.js` fix stays: `.featured`, `.row`, `.card` and `.post-card` keep their lean on pointerdown so the stretched link does not move out from under the first click.
- 2026-12-29 — The vault folder is the single content source: S3/Garage, the minio-go client, the syncer, the mirror, the mirror state file `.hyperhack.json`, `LOCAL_VAULT_DIR` and `POLL_INTERVAL` are removed. `VAULT_DIR` (`/vault`) is bind-mounted read-write; the fsnotify watcher covers the vault (all folders except `.`/`_` prefixed names, new folders watched as they appear), rescans after a 300 ms debounce, and a safety full scan runs every 10 minutes; `POST /reindex` forces an immediate scan. A file's version is size + mtime in nanoseconds, only changed files are re-parsed, an asset change re-parses all posts, and IndexNow pings only on new/changed/removed posts, not on the first load. The first scan must succeed (`vault unavailable`, exit 1); an empty vault serves an empty site; `/healthz` is `503` until the first scan finishes. All reads go through `os.Root`; `MAX_POST_BYTES`/`MAX_ASSET_BYTES` skip oversize files with WARN and `MAX_OBJECTS` bounds files read per scan. Sync metrics now describe vault scans (`hyperhack_sync_last_attempt_timestamp_seconds`, `hyperhack_sync_last_success_timestamp_seconds`, `hyperhack_sync_errors_total`, `hyperhack_sync_objects` = files in the vault) and `hyperhack_sync_fetch_failures_total` is removed.
- 2026-12-29 — WebDAV at `/dav/` (`golang.org/x/net/webdav`, subtree) exposes the whole vault when the optional `WEBDAV_PASSWORD` (≥ 16 bytes, placeholder rejected) is set; unset answers `404`. Basic auth ignores the username and compares the password in constant time (`401` with `WWW-Authenticate: Basic realm="vault", charset="UTF-8"`). Access is jailed by `os.Root`, locks are in memory, every request is rate limited with `RATE_LIMIT_DAV` (default `600/1m`, `429` + `Retry-After`), request bodies are capped at `MAX_ASSET_BYTES` (`413`; an over-limit chunked upload also answers `413` and its partial file is removed) and DAV read/write deadlines rise to 10 minutes. WebDAV exposes the whole vault including `.obsidian` and `.trash`; the service still reads only posts and assets and does not clean `.trash`. DAV logs are debug only (method, path, error), never credentials.
- 2026-12-29 — `/assets/*` and `/thumb/*` are served by the service and expose only files referenced by published posts (cover, image `src`/`srcset`, links in rendered HTML), `home.md` logo keys (including the `assets/logo.svg` fallback) and `DEFAULT_OG_IMAGE`; draft-only and unreferenced files answer `404`. Caddy no longer serves `/assets` (Caddyfile examples drop their `/assets/*` handlers, so assets go through `reverse_proxy`); the service sets the sandbox CSP and `Cache-Control: public, max-age=300`, enforces the extension allowlist and serves through `http.ServeContent` and `os.OpenRoot`.
- 2026-12-29 — Accounts (optional): PocketBase (`ghcr.io/muchobien/pocketbase:0.44.0`, Compose profile `accounts`, data `./data/pb`) holds users; the service calls its API server-side only and provisions the `users` auth collection (`role` select `user`/`admin`, all record rules `null`, `authRule` empty). `POCKETBASE_URL` empty turns accounts off: all auth routes `404`, likes stay anonymous with ALTCHA; with accounts on only a signed-in user likes, one per user per post, and ALTCHA is used only on register/login/forgot. Sessions are random 256-bit cookies; only the HMAC-SHA256 with `AUTH_SECRET` is stored in SQLite `sessions`; sliding renewal, per-session CSRF token, 8 KiB form cap, same-origin check. Second factor: TOTP (±1 30 s step, 8 hashed single-use recovery codes) or a 6-digit email code (10 min, resend 1 min); 5 wrong codes drop the 10-minute challenge; setup pending 10 min; disable and delete need the current password. Mail goes over STARTTLS on any port except 465 (implicit TLS), `SMTP_TLS_NAME` sets the certificate/EHLO name, plain SMTP is refused. A minute sweeper deletes expired sessions/tokens/challenges, pending 2FA setup and unverified accounts whose 15-minute link expired; registering an existing unverified email replaces it. `/admin` is a placeholder (guest → `/login?next=/admin`, non-admin `403` message page, admin sees a page with a link back to `/account` only); an admin is a normal user with `role = admin` set in the PocketBase panel. The site has no `/_/` route and never proxies PocketBase; the panel is reached on its own hostname behind forward auth (e.g. Authelia, double login) or over an SSH tunnel to `127.0.0.1:8090`. Vote counters mean the current like count (new like +1, unlike −1); `votes` is keyed `(user_id, slug)`, older databases drop anonymous vote rows and keep like counters (`PRAGMA user_version = 2`); signed-in views count once per post ever in `user_views`, guests keep the daily hash; deleting an account removes its rows but leaves like and view counters. New SQLite tables: `users`, `sessions`, `user_tokens`, `user_2fa`, `mfa_challenges`, `user_views`; new packages `internal/auth`, `internal/mail`, `internal/pocketbase`; new files `auth.css` and `auth.js`. Auth pages are `noindex` and `no-store`; CSP unchanged.
- 2026-12-29 — Post editor (stage 3, accounts on, admin only): `/admin` becomes the post list (published, draft and scheduled badges; date, slug; links to `/admin/new`, `/admin/home`, `/admin/edit?key=<vault key>`). Form fields: title, slug (the file name; new posts get `^[a-z0-9-]{1,100}$` from the title via client-side transliteration, editable), description, comma-separated tags (lower case, letters/digits/`-`/`_`/`/`, max 20), cover (inside `assets/`, a bare name gets `assets/` prefixed), lang (two letters, empty = default), date (`YYYY-MM-DD`), time (`HH:MM` / `HH:MM:SS`), timezone (IANA or `±HH:MM`, empty = UTC), draft, Markdown body. The editor never writes a `slug` frontmatter field: the file name is the slug; changing the slug writes the new file and removes the old one, refused when the target name or slug already exists among any posts, drafts included; empty frontmatter fields are omitted and `draft` is written only when true. Frontmatter is written in the order `title, description, date, time, timezone, tags, cover, lang, draft` plus a blank line and the body verbatim. Saving validates with the site parser first, caps at `MAX_POST_BYTES`, writes atomically (temp file in the same folder, rename, `0644`) and rescans at once so search, RSS and feeds see the post immediately; the file is the same one Obsidian sees. Preview renders the body through the same goldmark + bluemonday pipeline without saving. Images upload to `assets/` with a slugified base name (transliterated, empty → `image`) and the lower-case extension, allowlisted types only, `-2`, `-3`… on a clash, capped by `MAX_ASSET_BYTES` and `MAX_OBJECTS`; with JS the Markdown link is inserted at the cursor, without JS a page shows it; `?json=1` answers `{markdown, key}`. Delete moves the file to `.trash/<YYYYMMDD-HHMMSS>-<name>` (`-2`… on a clash); `.trash` is never scanned or cleaned, assets stay and stop being public once nothing published references them. `home.md` is edited raw at `/admin/home` and saved as is under `MAX_POST_BYTES`, atomic, rescan; no preview. Dates split into `date`/`time`/`timezone`; `time`/`timezone` also apply to `updated`; a draft may omit the date; publishing a draft or saving a non-draft with an empty date fills the current moment in the chosen timezone; a future date hides the post and its assets from the site, RSS and search until then and the vault checks due posts every 30 seconds without a restart; legacy inline `date: …T…` and RFC3339 still parse, an inline time without a timezone is UTC and logs a WARN on index, old posts are not rewritten. New endpoints (accounts on, signed-in admin; guest → `303 /login?next=/admin`, non-admin `403`; POSTs also need same-origin and the session CSRF token; `noindex`, `Cache-Control: no-store`): GET `/admin`, `/admin/`, `/admin/new`, `/admin/edit`, `/admin/home`; POST `/admin/save`, `/admin/preview`, `/admin/delete` (16 KiB), `/admin/upload` (multipart field `image`, `?json=1`, `MAX_ASSET_BYTES` + 64 KiB), `/admin/home/save`; editor POSTs `MAX_POST_BYTES` + 64 KiB; GET on POST-only paths `405`; `404` when accounts are off. New `RATE_LIMIT_ADMIN` (default `120/1m`) on admin POSTs. `time/tzdata` is embedded in `main.go` for the distroless image. New files: `internal/server/editor.go` (+ `editor_test.go`), templates `editor.html`, `preview.html`, `homeedit.html`, `uploaded.html` (`admin.html` is the list), `static/editor.js`, `css/admin.css` (between `auth.css` and `mobile.css`), `internal/content/compose.go`, `internal/content/editor.go`, `internal/vault/write.go`, `internal/vault/editor_extra.go`, `internal/content/date_test.go` and vault tests; CSS split now 17 files.
- 2026-12-29 — Analytics (stage 4): analytics in SQLite. New tables (`PRAGMA user_version = 3`): `daily_stats` `(day, slug)` with views, net like casts, views reporting reading time, reading seconds and depth-100 reads — permanent, fed by the same `Add()` increments as the counters and seeded once from `daily_views` when opening an older database; `daily_uniques` `(day)` — permanent site-wide unique visitors, one per visitor per UTC day from the first beacon, same in-memory daily HMAC of IP prefix and User-Agent, no cookie, not on `/metrics`; `rum` `(day, slug, metric)` for ttfb/lcp/load with bucket counts (100, 200, 300, 500, 800, 1200, 2000, 3000, 5000, 8000, 15000 ms) and `http_daily` `(day, route)` for server latency with the `/metrics` buckets (5 ms to 10 s), both kept `ANALYTICS_RETENTION_DAYS` (default 90, 1–3650). `daily_views` is still pruned after `POPULAR_DAYS`; searches keep `SEARCH_RETENTION_DAYS` (default 90, 1–3650, was hardcoded 90; cap 10 000 rows unchanged). Views unchanged (one per visitor per post per day, one per signed-in reader per post ever). New `POST /api/rum`: JSON `{slug, ttfb, lcp, load}`, same-origin, JSON type, ≤ 4 KiB, unknown fields rejected, slug must be a published post else `404`, ttfb/lcp 0–60000, load 1–60000, `RATE_LIMIT_BEACON`, `204`, `GET` → `405`; `post.js` sends one report per page load 1.5 s after load or on `pagehide` (prerendered pages are skipped), TTFB from the navigation entry, LCP via `PerformanceObserver` (buffered), load from `loadEventEnd`; only post pages. The in-memory per-route histograms behind `/metrics` stay; every minute (`server.Deps.FlushEvery`, a minute in `main.go`) the deltas are drained and merged into `http_daily` for the current day, so a crash loses at most a minute. New `GET /admin/stats` (admin only like `/admin`: guest → `303 /login?next=/admin`, non-admin `403`, `noindex`, `Cache-Control: no-store`, `404` with accounts off), linked from `/admin`, `?days=7|30|90` (default and fallback 30): summary cards, server-rendered inline SVG bar chart of views and unique visitors per day (no JS or external libraries), per-post table, top 5 by views, top 10 zero-result search queries, all-time source and device shares from the counters, RUM summary, server latency per route (top 12 by requests, percentiles from buckets). New `ANALYTICS_RETENTION_DAYS` and `SEARCH_RETENTION_DAYS`; `main.go` prune takes both. New files: `internal/store/analytics.go` (+ `analytics_test.go`), `internal/server/stats.go` (+ `stats_test.go`), templates `stats.html`, `css/stats.css` (after `admin.css`), RUM block in `static/post.js`; CSS split now 18 files.
- 2026-12-29 — Reader-facing post time: the post header renders `<time datetime="…T…±HH:MM">` with the author's date and `HH:MM` when `time` is set; `post.js` rewrites it in the reader's browser timezone (`Intl.DateTimeFormat`, the author string stays in `title`), without JS the author's time stays; date-only posts keep the plain `<time datetime="YYYY-MM-DD">`.
- 2026-12-29 — Personal WebDAV password on `/account` for the admin: with accounts on the admin creates, regenerates or removes it (`POST /account/webdav/new`, `POST /account/webdav/clear`); the server makes a 43-char random base64url token, shows it once and stores only HMAC-SHA256(AUTH_SECRET, `webdav` + password) in the new SQLite table `webdav_passwords` (dropped with the account). `/dav/` is mounted when `WEBDAV_PASSWORD` is set or accounts are on, and answers `404` while neither the shared env password nor an admin password exists; Basic auth accepts either, any username. Readers get `403` on the POST routes.
- 2026-12-29 — WebDAV password leaves the environment: `WEBDAV_PASSWORD` is removed; `/dav/` exists only with accounts on and answers `404` until the admin creates a personal password on `/account`. The top-bar account button opens a popover menu (Settings, Admin for admins, Sign out with a CSRF POST form) styled like the language menu; the account page drops its Admin button and plain Sign out form (sign out of all devices stays). Saved notices become a bottom-right green toast via `auth.js` (still inline without JS).
- 2026-12-29 — Unified hover glide in menus: `static/glide.js` puts one `.glide-pill` behind the hovered row of every opt-in menu (`data-glide`): language menu, account menu and every contents tree (desktop popover, phone sheet and the no-JS details), with the theme select's 220ms transform/size glide and 150ms fade; the theme swatches get their own `.glide-select__spill` driven by `theme.js`. Static hover/current tints step aside while the pill is live (`data-glide-live`; `theme-swatches[data-live]`) and remain under `@media (scripting: none)`. Contents head and top-level rows take 8px horizontal padding (negative margin) for the pill. `glide.js` loads first on every page; `TestMenuGlideOptIn` checks the markup and assets, browser checks covered alignment on all menus and the phone sheet.
- 2026-12-29 — Menu labels stay still on hover and mobile post pages drop the site name: `hover.js` skips the language menu and the account menu (`.lang-menu, .user-menu-pop`), so hovering a row only moves the glide pill and the text no longer leans or scales; the logout button in the account menu is red (`#b91c1c`, dark `#fca5a5`). At ≤ 640px post pages hide `.brand span` (`body:has(article.post)`), leaving just the logo; other pages and desktop keep the name.
- 2026-12-29 — Open top-bar menus keep their trigger lit: language and account triggers get `--uv-soft`/`--text` via `:has(:popover-open)`, the phone contents button via `aria-expanded="true"`, and the search field while the palette dialog is open (`body:has(.palette[open])`), matching the theme chip; the highlight fades in and out over 400ms.
- 2026-12-29 — Footer name links to the project repository: `.foot-name` is now an `<a href="https://github.com/Mimic890/hyperhack" rel="noopener noreferrer">` with the same muted text style and an underline with `--text` on hover and keyboard focus (`TestFooterRepoLink`).
- 2026-12-30 — Admin, account and analytics layout: `.admin`, `.account`, `.editor`, `.preview`, `.analytics` and the auth/notice boxes drop the extra `clamp(2rem, 6vw, 4.5rem)` margins and double gutter (`width: min(100%, Nrem); margin: 0 auto`), so they start at the same `main` padding as the home page. Admin subpages get a back arrow left of the title (`.admin-back`; `history.back()` from same-site referrers, otherwise `/admin`, admin root `/`) instead of the "Back to admin" / "Back to editor" buttons. `/admin/stats` shows average reading time with units via `formatSpan` (`45 s` / `2 min 5 s`, `45 с` / `2 мин 5 с`, hours), labels likes as likes cast in the period and builds both the card and the per-post column from `daily_stats` (`ps.Likes`, no all-time `VoteCounts` query), makes the chart interactive with `static/stats.js` (hover/tap/focus column highlight, dim others, date/views/uniques tooltip, full-height hit rects) and wraps the tables in `.stats-scroll` (`overflow-x: auto`, `min-width: 34rem`) so phones scroll them locally. `TestFormatSpan` and `TestAdminStats` cover it.
- 2026-12-30 — Security audit fixes: `LocalNext` rejects every control byte and DEL (tab open redirect); MFA challenges are claimed atomically (`ClaimChallenge` `DELETE ... AND attempts < max`, wrong codes via `BumpChallenge`) and recovery codes are single-use through a `TakeRecovery` compare-and-swap, so parallel `/login/2fa` posts cannot mint two sessions or spend a recovery code twice; admin pages and `/admin` POSTs call `RefreshUser` (PocketBase role/existence re-read, `ErrUserGone` drops sessions) and WebDAV re-reads the hash owner's PocketBase role on every match (`WebDAVHashes` + `WebDAVOwner`); `/account/2fa/totp` and `/account/2fa/email` GET render a password confirm page only and POST starts setup after `CheckPassword`, `/account/2fa*` is excluded from speculation rules; `/verify` no longer signs the reader in, it redirects to `/login?ok=verified`; `METRICS_ALLOW`/`REINDEX_ALLOW` default to empty (deny all) and `TRUSTED_PROXIES` defaults to loopback; `maxThumbPixels` drops to 16M; both Caddyfile examples set `admin off`. Tests: `TestLocalNext` control bytes, `TestAdminRoleRevoked`, `TestDavRevokedAdmin`, updated 2FA/verify flows.
- 2026-12-30 — Security audit, second pass: registration never deletes or replaces an existing account and answers the same "check your email" for new, pending and verified addresses (verified gets no mail, pending gets a fresh link); `/verify` is a two-step form — GET only shows the password confirm page and consumes nothing, POST with the token and the registration password verifies and redirects to `/login?ok=verified` without a session, and a password reset also confirms the address, so a pre-registered pending account cannot be taken over; TOTP codes are single-use through `user_2fa.totp_last_step` (`PRAGMA user_version = 4`, `ALTER TABLE` migration, `ValidTOTPStep` + `ClaimTOTPStep`); login passwords and 2FA codes are throttled per account in memory (10 misses / 15 min → `429`); `POCKETBASE_URL` with plain `http://` is allowed only in `DEV_MODE`, loopback, private addresses or single-label Compose hostnames; the beacon `seen`/`uniq` maps evict the oldest tenth instead of ignoring new visitors at the cap; vault writes use mode `0600` and new folders `0700` (WebDAV too); tests: `TestRegisterPreHijack`, `TestLoginPerAccountThrottle`, `TestBeaconEvictsOldest`, updated `TestTOTPFlow` (replay refused), `TestSavePostAndOverwrite` (0600).
- 2026-12-30 — Style audit fixes: `/speculation-rules.json` is served as `application/speculationrules+json` so Chrome accepts the rules; the mobile `.palette-foot` hide rule comes after the base rule and `.palette-close` is 44px; on a 404 the canvas `-74px` offset applies only with `.is-live` (no-JS fallback shows the whole number); TOC ticks are 24px high with `tabindex="-1"`, `.toc-pop` takes focus as the single rail tab stop, chevrons are 28px (44px in the sheet) and sheet rows 44px, and the TOC focus ring is the global 2px `--uv`; a new `--line-control` token (`#8A8A8A` light, `#6E6E6E` dark, held to 3:1 against both `--bg` and `--raise` by `TestTokenContrast`) outlines inputs, buttons, tags, palette and error links; print styles hide top bar, tools, TOC, votes, palette and banner, flatten reveals and remove the post width cap; list dates and reading times never wrap, `h1.section-title` is 1.75rem, long tokens wrap (`overflow-wrap: anywhere`, `min-width: 0`); the post-head meta carries the UI language and `to-top`/`wide-toggle` set `lang`; search, language switch and unavailable voting report failures in a live status region (`#site-status` / `data-*` labels); `blur-rise` uses a non-overshoot easing. Tests: `TestSpeculationRules`, token count/contrast, `TestPostLayout` tabindex.
- 2026-12-30 — Reading column: the post header and body sit in a centered 760px column (`width: min(100%, 760px); margin-inline: auto`), matching the 680–760 reading measure the style audit asked for; prose image `sizes` follow (`760px` from 824px up). Wide reading lifts the cap: `.post.wide` keeps its 90vw width and its head/grid lose the 760px cap; the toggle animation now eases `.post-head` and `.post-grid` instead of the article box, and the button is always useful because 90vw > 760px on every screen where it shows (≥ 1000px).
- 2026-12-30 — Account forms save in place: `auth.js` intercepts POST forms inside `section.account` (except logout-all and delete-account, which must navigate), sends them with `fetch` as urlencoded data, parses the returned page and replaces the `section.account` subtree, hides `.toast-src` and shows the same bottom toast; the topbar `.account-name` follows the new name, the URL is normalized to `/account`, errors render inline; a non-HTML or section-less response falls back to a normal submit.
- 2026-12-30 — Password limit matches PocketBase: bcrypt refuses passwords over 71 bytes (72 is the first failing length, Cyrillic counts as two bytes), so `ValidPassword` and every password input now cap at 71 bytes and the rules text says so; previously an 80-character password passed local validation, PocketBase refused `SetPassword`, and the handler reported that generic failure as `err=password` — "Wrong password." even when the current password was right. Change-password failures keep the distinct rules message.
- 2026-12-30 — Account pages use the same back arrow as the admin area: `/account` (fallback `/`, history back when the referrer is the site), the password confirm pages, TOTP/email setup pages and the recovery-codes page (fallback `/account`) put `.admin-back` left of the heading; the old text links and the recovery "I saved the codes" button are gone.
- 2026-12-30 — WebDAV password copy button: icon-only `.webdav-copy` beside `.webdav-pass` (no hover/press states, no specular light); the copy icon cross-fades to a green check for 1.5 s (`opacity` 160ms in the motion block), click handled by delegation (`data-copy-from`) so it keeps working after the account section is swapped in place; `TestTOTPFlow`/WebDAV tests unchanged.
- 2026-12-30 — Sensitive account actions require password + 2FA code when 2FA is on: WebDAV password create/regenerate/remove, logout-all and account deletion call `CheckAccountAction` (password, then a fresh TOTP step or a single-use recovery code via `TakeRecovery`; email 2FA now also issues recovery codes on activation and asks for one). The four actions open in dialogs with password and (if 2FA is on) a code field; failures show `err=password`, `err=2fa` or `err=throttled` at the top after the in-place swap. Tests: email activation expects the recovery page, logout-all/WebDAV posts send the password, TOTPFlow checks logout-all without a code is refused.
- 2026-12-30 — TOC ticks back to the compact 8px pitch: the 24px target height from the style audit spread the rail into 24px gaps and broke the compact tick animation the author wants; the `tabindex="-1"` ticks and focusable `.toc-pop` stay.
- 2027-01-02 — Security audit, third pass: WebDAV PUT is staged — `davFS.OpenFile` writes the body to a hidden `.dav-*.tmp` next to the target and the handler renames it over the target only on a successful `201`, so an over-limit chunked upload (or any failed copy) answers `413`/the error and leaves the existing file untouched instead of truncating and removing it; the per-account failure map (`maxFailureEntries = 10_000`) drops expired entries and, when all are fresh, evicts the oldest tenth (same policy as the beacon maps), so a flood of distinct keys cannot grow it without bound; `SaveAsset` reserves asset names atomically with an `O_CREATE|O_EXCL` placeholder before the rename (parallel uploads no longer overwrite each other) and counts in-flight uploads under a mutex against `MAX_OBJECTS`. Tests: `TestDavMaxAssetBytes` (existing file survives an over-limit PUT), `TestFailureMapBounded`, `TestSaveAssetConcurrent`, `TestSaveAssetMaxObjectsConcurrent`.
