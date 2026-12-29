# CLAUDE.md

## Source of truth

- `SPEC.md` is the source of truth for this project. Read it before every task.
- `SPEC.ru.md` is the Russian copy. Keep both files identical in content.
- A change to any decision goes into both SPEC files and their Decision log, in the same PR.
- If the SPEC is unclear or contradicts itself, stop and ask. Do not guess.
- Do not add features that are not in the SPEC. Propose them instead.

## Language

- Everything in English: code, comments, commit messages, PR text, docs, UI strings.
- Commits and docs never mention an AI or an assistant. Commits are authored and committed under the human author's name and email, never an agent or bot identity, and carry no co-author trailers.
- Every doc has a Russian copy: `README.md` + `README.ru.md`, `SPEC.md` + `SPEC.ru.md`, `CLAUDE.md` + `CLAUDE.ru.md`. A doc change updates both.
- Russian UI strings live in the i18n files next to the English ones.

## Stack

- Go 1.27 (`go 1.27`, `toolchain go1.27.5` in `go.mod`). Check go.dev/dl for a newer patch before starting.
- Standard library first. Add a dependency only when the SPEC names it or the stdlib cannot do the job in a reasonable amount of code.
- Pin every dependency version. Verify that a package exists and is maintained before adding it.

## CSS

- Sources live in `internal/server/web/static/css/*.css`; there is no `style.css` source file. `styleCSS()` in `internal/server/css.go` concatenates the files in `cssSources` order at startup and `minifyCSS` serves the result at `/static/style.css?v=<hash>`. Do not add a preprocessor, PostCSS, Tailwind, CSS-in-JS or a build step.
- Edit the narrowest owning file, never append a second override at the end of another file:
  - `theme.css` — @font-face, colour tokens, dark/system theme and accent palettes.
  - `base.css` — reset, typography, focus-visible, loading bar, dialogs, read-depth markers, theme wave, the `:where()` shared control reset.
  - `topbar.css` — top bar, search field, language menu, and the footer with its backlight.
  - `select.css` — GlideSelect (theme and site-colour menu).
  - `home.css` — home blocks, featured card, BorderGlow.
  - `lists.css` — post rows, tags, tag page and search results.
  - `palette.css` — search palette dialog.
  - `post.css` — post banner, header, post controls, wide reading.
  - `toc.css` — contents tree, desktop rail and phone sheet.
  - `prose.css` — Markdown prose, callouts, code blocks, math, diagrams.
  - `widgets.css` — like button, post cards, popular block, error page.
  - `auth.css` — sign-in, account and second factor pages, and the login window.
  - `mobile.css` — narrow-screen overrides (`@media (max-width: …)`).
  - `interactions.css` — desktop-only layout and hover/press feedback.
  - `specular.css` — SpecularButton canvas/clips and the `/* Interactions: … */` transition block.
  - `motion.css` — contents-tree and select motion exceptions, the one `@media (prefers-reduced-motion: no-preference)` block, page motion.
- Keep every CSS source between 100 and 400 lines (`TestStyleSources` enforces it). Split into a new semantic file before a file passes ~400 lines, add it to `cssSources` in the right cascade position and update this map plus both SPEC files.
- Concatenation order is cascade order. Do not reorder `cssSources` without running the whole suite and checking the rendered pages. No `@import`.
- Keep specificity low and shared: use `:where(...)` for shared resets/groups (zero specificity) instead of copying `button, summary, .specular-button, .tag…` lists into new rules. Use `:is()` only when its specificity is actually needed. No new `!important`; do not fight another rule with `!important` — fix the owner or the order.
- CSS nesting is not used. Do not introduce it unless `minifyCSS` and the tests are verified with it; keep plain selectors for now.
- Motion policy: every `transition`, `animation`, `@keyframes` and `scroll-behavior` must sit inside the one `@media (prefers-reduced-motion: no-preference)` block in `motion.css` or inside one of the marked always-on exception blocks (`/* Theme wave: … */`, `/* Interactions: … /* End interactions. */`, `/* Contents tree: … */`, `/* Page motion: … */`, `/* Border glow: … */`, `/* Select: … */`). Never add `prefers-reduced-motion` guards to interactions; desktop browsers report `reduce` and feedback must run. `TestMotionGated` enforces the markers and the single motion block.
- Colours: the eight colour tokens (`--bg`, `--raise`, `--line`, `--text`, `--muted`, `--uv`, `--ember`, `--uv-soft`) live only in `theme.css` (`:root`, dark/system blocks and accent palettes). `TestTokenContrast` requires exactly 8 in `:root` and dark and contrast ≥ 4.5:1. Component-local colours (heart pink `#ff4d6d`, shadows) stay next to the component; never add a token to `:root` without updating the token test and both SPEC files.
- Accessibility and touch: the global `:focus-visible` rule sets `outline` and `outline-offset` only — never `border-radius` (the outline must follow the element's own shape) and never remove focus feedback. Keep `-webkit-tap-highlight-color: transparent` in the universal `*` reset. Keep `user-select: none` in the shared `:where()` reset for controls/cards.
- Specular invariants: every button lights only while hovered or pressed (`idle: 0`, `proximity: 1`), fades at 10/s and the press boost decays at 4/s. `.row.specular-button > .specular-button__light` must keep explicit `left/right: -36px`, `width: calc(100% + 72px)`, `height: calc(100% + 48px)` — never `width/height: auto` (the canvas backing ratio would scale its CSS box on touch/hi-DPI). Do not bring back old accent hover/press borders or tints on specular buttons; resting borders stay CSS.
- CSP: no `style="…"` in templates or JS-built HTML; runtime values go through CSSOM (`el.style.setProperty`, `el.style.transform`). Keep existing breakpoints and layout widths; do not add a second media-query scale.
- Guard tests live in `internal/server/css_split_test.go`, `css_test.go`, `tokens_test.go`, `specular_test.go`, `glow_test.go`. After any CSS change run `go test ./internal/server -run 'TestStyle|TestToken|TestMotion|TestSpecular|TestGlow'` and then the full quality gate. If a guard fails, fix the CSS or update the guard intentionally together with both SPEC files.

## Work in stages

One stage = one branch = one PR. Do not start the next stage before the current PR is merged.

1. Skeleton: config from env, `log/slog` logging, HTTP server with timeouts, `/healthz`, Dockerfile, `docker-compose.yml`, `.env.example`, `.gitignore`, CI.
2. S3 sync: polling, `/reindex`, local mirror via `os.Root`, frontmatter parsing, Markdown render with sanitizing.
3. Pages: main page, post page, top bar, themes, languages, templates, styles.
4. Search, tags, RSS, SEO files.
5. Metrics: beacon, views, votes, ALTCHA, rate limits, `/metrics`.
6. Grafana dashboard, `Caddyfile.example`, full README in both languages.

## Git

- Branches: `feat/…`, `fix/…`, `refactor/…`, `docs/…`, `chore/…`. Never commit to `main` directly.
- Conventional Commits: `feat:`, `fix:`, `docs:`, `refactor:`, `chore:`, `test:`, `ci:`.
- Small commits, one logical change each.
- Never delete branches or commits. Use `git revert`. No rebase or force push on pushed branches.
- Never mention AI, Claude or any assistant in commits, PRs, docs or code comments.
- Versioning: `0.0.x` — small fixes and features; `0.x.0` — a big functionality change that alters the service's core logic or UX/UI; `x.0.0` (from `1.0.0` up) — the service is ready for other people with every known bug fixed. Before `1.0.0` the service is in alpha/beta development.
- Tags are created and moved only by the developer; an agent creates a tag only when told to. Not every change deserves a tag: a tested change still lands as a plain commit.
- Non-release tags may be moved when one was made by mistake. Release tags are never moved.
- After pushing a tag, wait for GitHub Actions and check the run has no errors.

## Security rules

- Follow SPEC → Security for every change.
- Never commit secrets, real domains, bucket names or keys. Real values live only in `.env`. Examples use `example.com`.
- Never log secrets, raw IPs or visitor hashes.
- Validate all input at trust boundaries: HTTP requests, bucket objects, frontmatter, cookies.
- New endpoint → add it to the SPEC endpoint table with its access and protection.

## Quality checks

Run before every commit. Do not say a task is done until all pass:

```
go vet ./...
staticcheck ./...
govulncheck ./...
go test -race ./...
```

- New non-trivial logic gets tests. Parsers and decoders also get Go fuzz tests.
- Security code (sanitizer, path checks, rate limits, ALTCHA, Origin check) always gets tests.

## Docker

- Bind mounts to subfolders only (`./data`, `./vault`). Never named volumes.
- Static binary, distroless or `scratch` runtime image, non-root user. See SPEC → Container.
- Published images carry `:x.y.z`, `latest` (the newest pushed tag, release or not) and `stable` (only major releases; moves on `x.0.0`, starting from `1.0.0`). See SPEC → Deployment.

## Communication

- Short, direct answers. No filler.
- When asked what you think of an idea or a component: give a short opinion with reasons first, implement only after an explicit go-ahead.
- Do not change components, layout or settings nobody asked about.
- Questions: plain words, 2–3 concrete options; no timed interactive prompt forms.
- When a task is done: what changed, what was not checked, any risk.
