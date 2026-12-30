# hyperhack

Russian version: [README.ru.md](README.ru.md).

A light, fast blog for one author. It replaces Ghost when Ghost is too heavy.

You write posts in Obsidian or any Markdown editor. The blog reads them from a vault folder on disk and renders them. The whole service is one Go binary with SQLite. Optional accounts add PocketBase for user sign-in and a built-in post editor at `/admin` (see [Accounts](#accounts)).

- Posts are Markdown files with Obsidian properties (YAML frontmatter).
- Optional built-in WebDAV at `/dav/`, so Obsidian can write to the vault folder.
- Pages are rendered on the server and work without JS.
- Light and dark themes. The UI is in English and Russian.
- Search in English and Russian, with typo tolerance and search-as-you-type. `Ctrl K`, `Cmd K` or `/` open a palette on any page; `#tag` in a query filters by tag.
- Tags, RSS, sitemap, Open Graph, JSON-LD, `llms.txt` and IndexNow.
- Each post shows its reading time, view count and likes (a heart reaction). Likes are anonymous with an ALTCHA proof of work, or one per signed-in user when accounts are on.
- Optional accounts: sign-in, registration, password reset, second factor, an account page and the post editor at `/admin` (admin only). Auth forms need JavaScript for ALTCHA.
- Private per-post metrics on `/metrics` (Prometheus format), with a Grafana dashboard.
- Admin analytics at `/admin/stats` (accounts on, admin only): 7/30/90-day windows of views, unique visitors, per-post stats, browser timings and server latency, from SQLite. Post pages report their timings to `POST /api/rum`.

The design is in [SPEC.md](SPEC.md).

## Try the demo

You only need Docker with Docker Compose:

```sh
git clone https://github.com/Mimic890/hyperhack.git
cd hyperhack
docker compose -f demo/compose.yml up --build
```

The first start builds the image and can take a few minutes. Then open <http://127.0.0.1:8080>.

The pages come from the files in `demo/vault`. Edit or delete one and reload: the service picks up the change within a second, with a file watcher and no polling.

The demo is for your own computer. Its port is bound to loopback, its secrets are public, and its database is in memory, so views and votes reset on every start.

## Production

### How it fits together

```
Obsidian ──WebDAV /dav/ (or edit the folder)──▶ ./vault ──file watcher──▶ hyperhack ──▶ ./data (SQLite)
reader ──▶ Caddy ──▶ hyperhack :8080   (pages, /api/*, /assets/*, /thumb/*, /dav/*)
VictoriaMetrics ──scrape /metrics──▶ hyperhack ;  Grafana ──▶ VictoriaMetrics
```

The vault folder is the source of truth. `./vault` holds the posts, `assets/` and `home.md`. The service reads it with a file watcher and writes the index, counters and thumbnails to `./data`. It serves `/assets/*` and `/thumb/*` itself instead of Caddy. With accounts on it also talks to PocketBase (the `accounts` Compose profile), which keeps users in `./data/pb`.

### Requirements

- Docker with Docker Compose.
- A vault folder on disk, mounted at `/vault`. It holds the posts, `assets/` and `home.md`.
- A reverse proxy for TLS. Caddy with the `caddy-ratelimit` and CrowdSec bouncer plugins is recommended for a public site. [Caddyfile.minimal.example](Caddyfile.minimal.example) runs on the stock `caddy` image. See [Caddy](#caddy).
- Optional: VictoriaMetrics and Grafana for metrics.
- Optional: PocketBase for accounts (the `pocketbase` service in the `accounts` Compose profile).

### Quick start

1. Download the compose file and the env file:

   ```sh
   mkdir hyperhack && cd hyperhack
   curl -fsSLO https://raw.githubusercontent.com/Mimic890/hyperhack/main/docker-compose.yml
   curl -fsSL -o .env https://raw.githubusercontent.com/Mimic890/hyperhack/main/.env.example
   chmod 600 .env
   ```

   `docker-compose.yml` only pulls the released image from GHCR and pins the latest release, for example `ghcr.io/mimic890/hyperhack:0.2.4`. Version tags are the release version without the `v` and are never overwritten. `latest` always points to the newest pushed tag, and `stable` only moves on major releases (`x.0.0`, starting from `1.0.0`).

2. Create the data folders. The container runs as user `10001`:

   ```sh
   mkdir data vault
   sudo chown 10001:10001 data vault
   ```

   The service writes folders as `0700` and files as `0600`. The SQLite file is `0600`.

3. Fill `.env` (see [Configuration](#configuration)). The service refuses to start while a secret still contains the `change-me` sample. Generate each secret with:

   ```sh
   openssl rand -base64 48
   ```

4. Verify the image and start the service. Use the tag from `image:` in `docker-compose.yml`:

   ```sh
   gh attestation verify oci://ghcr.io/mimic890/hyperhack:<version> -R Mimic890/hyperhack
   docker compose up -d
   docker compose ps        # wait for "healthy"
   docker compose logs -f
   ```

   On the first start the service scans the vault folder. If the folder is missing or unreadable, it exits with code 1.

5. Set up Caddy (see [Caddy](#caddy)) and set `TRUSTED_PROXIES`.

The service listens on port `8080` inside the container. Compose publishes it on `127.0.0.1:8080` only. Do not expose it to the internet: Caddy is the only public entry.

## WebDAV: writing from Obsidian

The service can serve the vault over WebDAV, so Obsidian can write to `./vault`. Accounts must be on: sign in as the admin, open `/account` and create a personal WebDAV password under WebDAV (shown once; regenerate or remove it there). Without such a password `/dav/` answers `404` (and with accounts off it does not exist at all). In Obsidian, install **Remotely Save**, choose WebDAV, set the address to `https://example.com/dav/` and that password; any username works. Leave encryption off: the service cannot read encrypted files.

Every change lands in `./vault` and shows up on the site within about a second. Use HTTPS only: the password travels in the Basic auth header. Requests are rate limited (`RATE_LIMIT_DAV`), and one upload is capped at `MAX_ASSET_BYTES`. You can also edit `./vault` directly.

## Accounts

Accounts are optional and off by default: with `POCKETBASE_URL` unset or empty, the auth routes answer `404` and likes are anonymous with ALTCHA (like the demo). They add registration, sign-in, password reset, a second factor, an account page and the post editor at `/admin` for the `admin` role.

1. Start PocketBase from the compose file (profile `accounts`):

   ```sh
   docker compose --profile accounts up -d
   ```

   The image is `ghcr.io/muchobien/pocketbase:0.44.0`; its data lives in `./data/pb`, owned by `10001:10001`:

   ```sh
   mkdir -p data/pb
   sudo chown 10001:10001 data/pb
   ```

2. Set in `.env`:

   - `POCKETBASE_URL=http://pocketbase:8090`
   - `POCKETBASE_SUPERUSER_EMAIL`, `POCKETBASE_SUPERUSER_PASSWORD` — the PocketBase superuser. Compose also passes them to PocketBase as `PB_ADMIN_EMAIL` / `PB_ADMIN_PASSWORD`; the password must not contain `change-me`.
   - `AUTH_SECRET` — at least 32 bytes, HMAC key for sessions, email links and codes.
   - `SMTP_HOST`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` — transactional mail. `SMTP_FROM` is one address, a display name is allowed.

   Optional: `SMTP_PORT` (default `587`; `465` is implicit TLS, any other port requires STARTTLS), `SMTP_TLS_NAME` (certificate and EHLO name when the dial host differs from the public name), `SESSION_TTL_DAYS` (`7`), `SESSION_RENEW_DAYS` (`2`), `RATE_LIMIT_AUTH` (`30/15m`), `RATE_LIMIT_ADMIN` (`120/1m`).

3. Restart the service with `docker compose up -d`. On startup it provisions the `users` collection in PocketBase. The browser never talks to PocketBase; only the service calls its API.

4. Make yourself admin: register and confirm your email in the browser, then set `role` to `admin` on your user in the PocketBase panel. The panel is not served under the site: the site has no `/_/` route and Caddy never proxies PocketBase (its panel calls `/api` at its own origin root, which would collide with the site API). Reach the panel on its own hostname behind Authelia or another forward-auth proxy (double login: Authelia, then the PocketBase superuser), or over SSH: `ssh -L 8090:127.0.0.1:8090 host` (Compose publishes PocketBase on `127.0.0.1:8090` only). The browser never reaches PocketBase through the blog domain.

Signed in, your name on the top bar opens a small menu with Settings, Admin (admins only) and Sign out; the account page keeps only Sign out of all devices. Saved changes show as a short green toast in the bottom-right corner.

Mail is sent over STARTTLS (or TLS on port 465), never plain SMTP. Details of the flows, sessions, second factor and deletion are in [SPEC.md](SPEC.md) → Accounts.

### Post editor

Signed in as an admin, `/admin` lists every post in the vault, including drafts and scheduled ones, with a status badge (`published`, `draft` or `scheduled`), date and slug. From there `/admin/new` opens an empty form, `/admin/edit?key=<vault key>` edits a post and `/admin/home` edits `home.md` as raw YAML. The editor reads and writes the same vault files Obsidian sees.

- Fields: title, slug (the file name; a new post gets a slug from the title, editable, and changing it renames the file), description, tags (comma separated), cover (a file in `assets/`), lang, date, time, timezone, a draft checkbox and the Markdown body.
- **Preview** renders the body with the same Markdown pipeline as the site, without saving.
- **Image upload** stores the file in `assets/` under a safe name (clashes get `-2`, `-3`…, size limited by `MAX_ASSET_BYTES`) and, with JS, inserts `![](assets/<name>)` at the cursor; without JS a small page shows the link to copy.
- **Delete** moves the post file to `.trash/<YYYYMMDD-HHMMSS>-<name>` in the vault. `.trash` is ignored by the site and never cleaned; assets stay where they are.
- **Drafts** may have no date and stay hidden. A date/time in the future schedules the post: it and its assets stay hidden from the site, RSS and search until then, and the service checks every 30 seconds and publishes it without a restart. A published post with no date gets the current date and time in the chosen timezone. The timezone is an IANA zone like `Europe/Moscow` or an offset like `+03:00`; empty means UTC.
- Saving writes the post atomically and rescans at once, so it is searchable and in RSS immediately. `home.md` is saved as is. Admin POSTs share `RATE_LIMIT_ADMIN`.

### Analytics

Admins get `/admin/stats` (linked from `/admin`, same access rules as the rest of `/admin`; `404` with accounts off). It shows one window at a time: `?days=7`, `30` (default) or `90`; unknown values fall back to `30`.

- Summary cards: views in the window, unique visitors summed per day, finished reads, current likes and average reading time.
- A server-rendered inline SVG bar chart of views and unique visitors per day: no JS and no external libraries.
- Per-post table (title, views, current likes, finished %, average reading time, RUM full-load p95), top 5 by views, top 10 zero-result search queries, all-time traffic source and device shares, RUM summary (TTFB, LCP, full load: N, avg, p95, p99) and server latency per route (top 12 by requests: N, avg, p95, p99).

The numbers come from SQLite. Views, net likes, reading time and finished reads are aggregated per post and day in `daily_stats`, and site-wide unique visitors per day live in `daily_uniques`; both are kept forever. Browser timings come from `POST /api/rum`, which the post script calls once per page load with TTFB, LCP and full load time (same-origin JSON, ≤ 4 KiB, same rate limit as the beacon, `204`; a slug that is not a published post is `404`), and are stored in `rum`. Server latency uses the same per-route histograms as `/metrics`, written to `http_daily` every minute. `rum` and `http_daily` are kept `ANALYTICS_RETENTION_DAYS` days (default 90); stored search queries are kept `SEARCH_RETENTION_DAYS` days (default 90). Source and device shares are all-time from the counters table.

## Configuration

All settings come from environment variables in `.env`. [.env.example](.env.example) lists them all. The service checks every value at startup. If any value is invalid, it prints every problem and exits with code 1. Errors name the variable, never its value.

| Variable | Default | Purpose |
|---|---|---|
| `SITE_NAME` | required | Site name in the top bar, titles and RSS. |
| `SITE_URL` | required | Public URL, `https://example.com`. Used for canonical links, RSS, the sitemap and the `Origin` check. |
| `AUTHOR_NAME` | `SITE_NAME` | Author in JSON-LD and RSS. |
| `DEFAULT_LANG` | `en` | UI language and default post language: `en` or `ru`. |
| `GITHUB_URL` | empty | GitHub link in the top bar when `home.md` sets no social links. See [Social links](#social-links). |
| `DEV_MODE` | `false` | Dev site only: allows an `http` `SITE_URL`. Without it an `http` `SITE_URL` is a startup error. |
| `REINDEX_TOKEN` | required | Bearer token for `POST /reindex`. At least 32 bytes. |
| `ALTCHA_HMAC_KEY` | required | Signs ALTCHA challenges. At least 32 bytes. |
| `VISITOR_SECRET` | required | Key for the daily visitor hash. At least 32 bytes. |
| `POCKETBASE_URL` | empty | Enables accounts: PocketBase URL, e.g. `http://pocketbase:8090`. Empty turns accounts off. When set, the variables below marked required with accounts are required. In production plain `http://` is allowed only for loopback, private addresses or single-label Compose hostnames; public hosts must use `https://` (or `DEV_MODE=true`). |
| `POCKETBASE_SUPERUSER_EMAIL` | required with accounts | PocketBase superuser email. Compose passes it to PocketBase as `PB_ADMIN_EMAIL`. |
| `POCKETBASE_SUPERUSER_PASSWORD` | required with accounts | PocketBase superuser password; must not contain `change-me`. Compose passes it as `PB_ADMIN_PASSWORD`. |
| `AUTH_SECRET` | required with accounts | HMAC key for session tokens, email links and codes. At least 32 bytes. |
| `SESSION_TTL_DAYS` | `7` | Session lifetime in days, 1 to 365. |
| `SESSION_RENEW_DAYS` | `2` | Extend a session when less than this many days remain. 1 to 364 and smaller than `SESSION_TTL_DAYS`. |
| `SMTP_HOST` | required with accounts | SMTP server host. |
| `SMTP_PORT` | `587` | SMTP port, 1 to 65535. `465` is implicit TLS; any other port requires STARTTLS. |
| `SMTP_TLS_NAME` | empty | Certificate and EHLO name when the dial host differs from the public name; empty uses `SMTP_HOST`. |
| `SMTP_USER` | required with accounts | SMTP username. |
| `SMTP_PASSWORD` | required with accounts | SMTP password; must not contain `change-me`. |
| `SMTP_FROM` | required with accounts | One From address, display name allowed, e.g. `Example Blog <no-reply@example.com>`. |
| `RATE_LIMIT_AUTH` | `30/15m` | Per client, sign-in, registration, password reset and account forms. |
| `RATE_LIMIT_ADMIN` | `120/1m` | Per client, admin POSTs: save, preview, upload, delete and `home.md`. |
| `ALTCHA_EXPIRES` | `5m` | Challenge lifetime, 10s to 1h. |
| `ALTCHA_MAX_NUMBER` | `100000` | Challenge difficulty, 1 000 to 10 000 000. |
| `READING_WPM` | `200` | Words per minute for the reading time, 50 to 1000. |
| `POPULAR_DAYS` | `30` | "Popular": most views in the last N days. The list size is set in `home.md`. |
| `ANALYTICS_RETENTION_DAYS` | `90` | Days kept for browser timings (RUM) and server latency history. 1 to 3650. |
| `SEARCH_RETENTION_DAYS` | `90` | Days kept for stored search queries. 1 to 3650; at most 10 000 rows. |
| `PAGE_SIZE` | `10` | Posts per page on tag pages, and on the main page unless `home.md` sets `limit`. |
| `RSS_LIMIT` | `20` | Posts in `/rss.xml`. |
| `PREFETCH_AHEAD` | `3` | On touch screens, how many articles below the visible ones are loaded ahead. 0 turns it off. |
| `DEFAULT_OG_IMAGE` | empty | Link preview image for pages and posts without `cover`. A file inside `assets/`, e.g. `assets/og.png`. |
| `INDEXNOW_KEY` | empty | Turns on IndexNow pings (Bing, Yandex). 8 to 128 characters `a-z A-Z 0-9 -`. Served at `/<key>.txt`. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `LOG_FORMAT` | `json` | `json` for Docker and Loki, `text` for local runs. |
| `DATA_DIR` | `/data` | SQLite folder (`hyperhack.db`). |
| `VAULT_DIR` | `/vault` | Vault folder: posts, assets and `home.md`. |
| `RATE_LIMIT_VOTE` | `10/1m` | Per client, `/api/altcha` and `/api/vote` together. |
| `RATE_LIMIT_BEACON` | `30/1m` | Per client, `/api/beacon` and `/api/rum`. |
| `RATE_LIMIT_SEARCH` | `30/1m` | Per client, `/search`. |
| `RATE_LIMIT_REINDEX` | `5/1m` | Per client, `/reindex`. |
| `RATE_LIMIT_DAV` | `600/1m` | Per client, `/dav/*`. |
| `METRICS_ALLOW` | empty (nobody) | Comma-separated CIDRs allowed to read `/metrics`, e.g. `127.0.0.1/32` or the Prometheus container. |
| `REINDEX_ALLOW` | empty (nobody) | Comma-separated CIDRs allowed to call `/reindex`. |
| `TRUSTED_PROXIES` | `127.0.0.0/8,::1/128` | IPs or CIDRs allowed to set `X-Forwarded-For`; loopback covers Caddy on the same host. See [Caddy](#caddy). |
| `MAX_POST_BYTES` | `1048576` (1 MiB) | Vault content limit: larger `.md` files are skipped. |
| `MAX_ASSET_BYTES` | `52428800` (50 MiB) | Vault content limit: larger assets are skipped. |
| `MAX_OBJECTS` | `10000` | Vault content limit: maximum files read per scan. |

Rates are `count/period`, for example `10/1m`. Both allow lists are closed by default; add the scraping and reindexing addresses explicitly (the private ranges are `127.0.0.0/8`, `::1/128`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` and `fc00::/7`).

## Writing posts

Each `.md` file is one post, at any depth in the vault. Folders are only for you: the URL is always `/posts/<slug>`, so moving a file does not break links. The service skips files and folders whose name starts with `.` or `_`. Keep templates and helper notes in `_templates/` or another `_` folder.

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
| `description` | string | no | Short summary for the post list, RSS, meta tags and link previews. |
| `date` | date | yes, not for drafts | Publish date, `YYYY-MM-DD`. "Newest" is sorted by it. A draft may omit it. |
| `time` | time | no | Time of day, `HH:MM` or `HH:MM:SS`. Empty means `00:00`. |
| `timezone` | string | no | IANA zone like `Europe/Moscow` or offset `±HH:MM`. Empty means UTC. |
| `updated` | date | no | Last update. Shown on the post and in RSS; uses `time` and `timezone` too. |
| `tags` | list | no | Tags. A single string also works. |
| `cover` | string | no | Cover image, a file inside `assets/`. Shown as a full-width banner above the title, cropped to a wide strip around the center: keep the subject in the upper middle, the lower part fades into the page and the title sits on it. |
| `slug` | string | no | URL part. Default: made from the file name. |
| `lang` | string | no | Post language, two lower-case letters (`en`, `ru`). Default: `DEFAULT_LANG`. |
| `draft` | bool | no | `true` keeps the post unpublished. Default `false`. |
| `theme` | map | no | Colors of this post's page. Same format as in `home.md`, see [Colors](#colors). |

Rules:

- Dates: `date: 2026-11-03`, `time: 20:59` (`HH:MM` or `HH:MM:SS`, empty = `00:00`), `timezone: Europe/Moscow` or `+03:00` (empty = UTC). Legacy `2026-11-03T20:59` and RFC3339 still parse; an inline time without a timezone is UTC and logs a WARN. A draft may have no date at all; a published post with a future date stays hidden, and the service checks every 30 seconds to publish it. The editor never writes `slug`: the file name is the slug.
- Without `title`, a published post without `date`, or with invalid YAML, the post is skipped and a WARN is logged. An invalid `date`, `time`, `timezone`, `updated`, `slug`, `lang`, `cover` or `draft` also skips the post.
- Slug from the file name: lower case, Russian letters transliterated (`ж` → `zh`, `х` → `kh`, `щ` → `shch`, `ъ` and `ь` dropped), and any other run of characters becomes `-`. A slug in frontmatter must match `^[a-z0-9-]{1,100}$`.
- Tags are lower-cased and duplicates merged. A tag is 1 to 50 letters, digits, `-`, `_` or `/`. At most 20 tags per post.
- If two posts have the same slug, the first by file path wins. The second is skipped and an ERROR is logged.
- Unknown fields are ignored, so Obsidian can add its own.
- Images: standard Markdown, `![Alt text](assets/photo.webp)`. A path `assets/…` becomes `/assets/…` on the site. External images are blocked by the CSP.
- Allowed asset types: `png jpg jpeg webp avif gif svg mp4 webm`.
- Headings `##`, `###` and `####` make the table of contents. A post without them has none.
- Callouts use the Obsidian syntax: `> [!note]`, `> [!tip]` or `> [!warning]`, in any case, with an optional title after the type. Without a title the block gets the type's name, in Russian for `lang: ru` and in English otherwise. Any other type stays a plain quote.
- Math uses the Obsidian syntax: `$…$` inside a line, `$$…$$` as a block. The server turns it into MathML, so formulas need no script and also show in RSS. `$5 and $10` stays text; write `\$` for a literal dollar. A formula the converter cannot read is shown as its TeX.
- Diagrams use a ` ```mermaid ` code block, as in Obsidian. The browser draws them with Pele; without JavaScript, in RSS, or when the diagram has an error, the code block is shown.
- A code block shows the language from its fence, so write ` ```go `.
- `assets/logo.svg`, if present and `home.md` sets no `logo`, replaces the built-in logo in the top bar and the favicon. See [Logo](#logo).

## Main page

The main page is built from blocks listed in `home.md`, in the vault root. Without the file you get `tags`, `featured`, `posts` by year and `popular` in the side column. A `home.md` in a subfolder is an ordinary post.

```yaml
---
blocks:
  - type: intro
    title: {en: "Long posts about self-hosting and Go.", ru: "Длинные посты про self-hosting и Go."}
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
| `intro` | `title` up to 200 characters, `text` up to 500, both optional | Heading and subtitle. Plain text only. |
| `tags` | `limit` 1–20, default 6 | "All posts" and the most used tags with post counts. |
| `featured` | none | The latest post as a card. |
| `posts` | `group: year` or `none` (default), `limit` 1–100, default `PAGE_SIZE` | Post list with pagination, without the `featured` post. Only the first `posts` block is used. |
| `popular` | `limit` 1–10, default 4 | Most viewed posts of the last `POPULAR_DAYS` days, with views and likes. Hidden until there are views. |

- Blocks appear from top to bottom in file order. Pages 2 and on show only the `posts` block.
- `area: side` puts any block into a right column on screens from 860 px; below that it goes after the others.
- `title` and `text` are a string or a map by language. With no entry for the reader's language, the first one is used.
- An unknown or missing `type` skips the block. An unknown field or an invalid value skips only that field, so a block keeps the rest: an `intro` with a broken `text` still shows its title. An empty value, also for one language, means no text. With no `home.md`, invalid YAML or no valid blocks, the default blocks are used. Each case logs a WARN once, when the file changes or at startup.
- When upgrading: a `home.md` in the root that was a post stops being one, so rename it. `POPULAR_LIMIT` in `.env` no longer has any effect.

### Colors

`theme` in `home.md`, next to `blocks`, changes the site colors for the light and the dark theme:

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

| Name | What it colors | Light | Dark |
|---|---|---|---|
| `background` | page background | `#FFFFFF` | `#0A0A0A` |
| `surface` | cards, code, menus | `#F5F5F5` | `#171717` |
| `border` | borders, dividers | `#E5E5E5` | `#262626` |
| `text` | main text | `#171717` | `#EDEDED` |
| `muted` | dates, captions, descriptions | `#5C5C5C` | `#A3A3A3` |
| `accent` | links, `#`, active items | `#1D4ED8` | `#60A5FA` |
| `accent-2` | "New post", end of the progress bar | `#1D4ED8` | `#60A5FA` |
| `accent-soft` | background of active items and callouts | `#1D4ED81A` | `#60A5FA2E` |

- A value is a hex color: `#rgb`, `#rrggbb`, or with two more digits for opacity (`#rrggbbaa`). Put it in quotes: in YAML `#` without quotes starts a comment. `1b1930` without `#` also works.
- Leave out any color to keep the built-in one.
- The same `theme` field in a post's frontmatter changes only that post's page. Colors the post leaves out come from `home.md`, then the built-in ones.
- An unknown name or a bad value is ignored with a WARN in the log; the rest of the theme and the post still work.
- Contrast is up to you: the service does not check it. Code highlighting keeps its own colors.
- Readers can pick a site color in the theme menu (orange, blue, purple; blue by default). The `accent` cookie overrides `--uv`, `--ember` and `--uv-soft` for that reader and switches the footer backlight palette.

### Logo

`logo` in `home.md`, next to `blocks`, sets the top bar logo for each theme and a separate favicon:

```yaml
logo:
  light: assets/brand/logo-black.svg
  dark: assets/brand/logo-white.svg
  favicon: assets/brand/favicon.png
```

- Paths are files inside `assets/`: svg, png, jpg, webp, avif or gif. `logo: assets/logo.svg` with one path uses it everywhere.
- In the top bar a logo fits a 47×34 px box. Without `dark` the light logo is used in both themes, and the other way round.
- Without `favicon` the tab icon is the light logo. Without any `logo`, `assets/logo.svg` is used if it exists, else the built-in mark.
- A bad path or unknown key is ignored with a WARN in the log.

### Social links

`github`, `x` and `telegram` in `home.md`, next to `blocks`, add buttons with their logos to the top bar:

```yaml
github: https://github.com/example
x: https://x.com/example
telegram: https://t.me/example
```

- A link must be a full `https://` address. A field that is missing or empty has no button.
- Without any of the three, the GitHub button uses `GITHUB_URL` from `.env`, as before.
- A bad link is ignored with a WARN in the log.

## Publishing from Obsidian

Use a separate Obsidian vault for the blog, so personal notes never reach `./vault`.

Write to the blog in one of three ways:

- Edit the folder directly: the compose file mounts `./vault:/vault`.
- Or sync over WebDAV to `/dav/`, see [WebDAV: writing from Obsidian](#webdav-writing-from-obsidian).
- Or use the built-in post editor at `/admin` when accounts are on, see [Post editor](#post-editor).

Obsidian settings, **Files and links**:

| Setting | Value |
|---|---|
| Use [[Wikilinks]] | off |
| New link format | Absolute path in vault |
| Default location for new attachments | In the folder specified below → `assets` |

With these settings Obsidian inserts images as standard Markdown, `![](assets/abstract-5.jpg)`. Wikilinks (`![[…]]`) are not supported.

Changes appear within about a second by themselves. `/reindex` only forces a rescan, useful after restoring files:

```sh
curl -X POST -H "Authorization: Bearer $REINDEX_TOKEN" http://127.0.0.1:8080/reindex
```

It rescans the vault and returns `204` when done, `401` for a bad token, `403` for an address outside `REINDEX_ALLOW`, `429` when over the rate limit and `503` when the scan failed.

## Caddy

Caddy terminates TLS and adds the perimeter controls: per-client rate limit, CrowdSec, HSTS and the request body limit. It proxies everything except `/metrics` and `/reindex`, which it blocks.

For a public site, build Caddy with the two plugins:

```sh
xcaddy build v2.11.7 \
  --with github.com/mholt/caddy-ratelimit@v0.1.0 \
  --with github.com/hslatman/caddy-crowdsec-bouncer/http@v0.14.1
```

This is [Caddyfile.example](Caddyfile.example). Replace `example.com`:

```caddyfile
{
	admin off
	order crowdsec first
	order rate_limit after crowdsec
	crowdsec {
		api_url {$CROWDSEC_API_URL}
		api_key {$CROWDSEC_API_KEY}
	}
}

example.com {
	crowdsec

	# Per client IP. Static files and assets are not counted.
	@limited not path /static/* /assets/*
	rate_limit @limited {
		zone per_client {
			key {remote_host}
			events 1200
			window 1m
		}
	}

	header {
		Strict-Transport-Security "max-age=31536000"
		-Server
	}

	encode zstd gzip

	# Private endpoints. VictoriaMetrics and /reindex callers reach the service directly.
	# A handle block, because handle runs before a bare respond.
	@private path /metrics /metrics/* /reindex /reindex/*
	handle @private {
		respond 404
	}

	# PocketBase (accounts) is not proxied here: its panel calls /api at its own
	# origin root, which would collide with the site API. Reach the panel on its own
	# hostname behind forward auth, or over SSH: ssh -L 8090:127.0.0.1:8090 host.

	handle {
		request_body /api/* {
			max_size 16KB
		}
		reverse_proxy 127.0.0.1:8080
	}
}
```

- `CROWDSEC_API_URL` and `CROWDSEC_API_KEY` are read from Caddy's environment when the config loads. The CrowdSec LAPI also defaults to port `8080`, so move one of them if both run on the host.
- The service sets its own CSP and security headers. Caddy adds only HSTS and removes `Server`.
- The site-wide limit is 1200 requests per minute per client IP. It counts pages and API calls; `/static/*` and `/assets/*` are not counted, so images and fonts never use it up.
- The site has no `/_/` route (`404`), and the Caddy examples never proxy PocketBase: its panel calls `/api` at its own origin root, which would collide with the site API and expose PocketBase's API to the browser. Run the panel on its own hostname behind forward auth (for example Authelia; double login: Authelia, then the PocketBase superuser) or reach it over SSH: `ssh -L 8090:127.0.0.1:8090 host`.
- Without the plugins, use [Caddyfile.minimal.example](Caddyfile.minimal.example) on the stock `caddy` image. The service still rate-limits `/search` and its write endpoints, but pages have no per-client limit and CrowdSec blocks nobody.

### TRUSTED_PROXIES

Behind Caddy the service sees Caddy's address, not the reader's. `TRUSTED_PROXIES` defaults to loopback (`127.0.0.0/8`, `::1/128`), so a Caddy on the same host works out of the box; with it, the service reads the client IP from `X-Forwarded-For`. If Caddy runs in Docker, set this to the Compose gateway or Caddy's network subnet — otherwise every reader shares one rate limit and one visitor hash and the service logs one WARN when it sees `X-Forwarded-For` from an untrusted peer.

With Caddy on the host and the port published on `127.0.0.1:8080`, requests reach the container from the Docker network gateway. Find it with:

```sh
docker network inspect hyperhack_default -f '{{(index .IPAM.Config 0).Gateway}}'
```

Set `TRUSTED_PROXIES` to that address (for example `172.18.0.1`) and restart. If Caddy runs in the same Compose network, use Caddy's container address or the network's subnet.

## Monitoring

`/metrics` serves Prometheus text format on the main port. It answers only `METRICS_ALLOW` addresses, and Caddy blocks it on the public domain. Scrape it directly, not through Caddy.

VictoriaMetrics scrape config (`-promscrape.config`):

```yaml
scrape_configs:
  - job_name: hyperhack
    scrape_interval: 30s
    static_configs:
      - targets: ["127.0.0.1:8080"]
```

If VictoriaMetrics runs in Docker, use an address it can reach, e.g. put it in the same network and use `hyperhack:8080`.

### Grafana

[grafana/hyperhack.json](grafana/hyperhack.json) is the dashboard. In Grafana: **Dashboards → New → Import**, upload the file, then pick the data source. It needs a Prometheus-type data source pointed at VictoriaMetrics. Panels:

- Overview: posts, views, average time on page, likes, time since the last sync.
- Posts: views per day, a per-post table (views, time, read to end, code copies, votes), read depth, votes per day.
- Readers: traffic source, device, UI language, theme, outbound clicks.
- Search: queries and zero-result queries per hour, latency, top queries, top zero-result queries.
- HTTP: requests per route, 5xx and 429, p95 latency.
- Sync: files in the vault, failed scans, time since the last attempt.

The `Post` variable filters the post panels.

### Metrics

| Metric | Type | Labels |
|---|---|---|
| `hyperhack_post_views_total` | counter | `slug` |
| `hyperhack_post_read_seconds_total` | counter | `slug` |
| `hyperhack_post_read_views_total` | counter | `slug` |
| `hyperhack_post_read_depth_total` | counter | `slug`, `depth` (25, 50, 75, 100) |
| `hyperhack_post_source_total` | counter | `slug`, `source` |
| `hyperhack_post_device_total` | counter | `slug`, `device` |
| `hyperhack_post_ui_lang_total` | counter | `slug`, `lang` |
| `hyperhack_post_ui_theme_total` | counter | `slug`, `theme` |
| `hyperhack_post_outbound_clicks_total` | counter | `slug`, `host` |
| `hyperhack_post_code_copies_total` | counter | `slug` |
| `hyperhack_post_votes_total` | counter | `slug`, `vote` |
| `hyperhack_post_likes` | gauge | `slug` |
| `hyperhack_posts` | gauge | |
| `hyperhack_sync_last_attempt_timestamp_seconds`, `hyperhack_sync_last_success_timestamp_seconds` | gauge | |
| `hyperhack_sync_errors_total` | counter | |
| `hyperhack_sync_objects` | gauge | |
| `hyperhack_search_queries_total`, `hyperhack_search_zero_results_total` | counter | |
| `hyperhack_search_duration_seconds` | histogram | |
| `hyperhack_search_top_queries`, `hyperhack_search_top_zero_result_queries` | gauge | `query` (top 20) |
| `hyperhack_http_requests_total` | counter | `route`, `code` |
| `hyperhack_http_request_duration_seconds` | histogram | `route` |

The `hyperhack_sync_*` metrics describe vault scans: the start of the last scan, the end of the last successful one, failed scans and the number of files in the vault.

The post counters are stored in SQLite and survive restarts. The search and HTTP counters on `/metrics` are in memory and restart from zero. `increase()` and `rate()` handle both. The per-route HTTP histograms are also flushed to SQLite once a minute, so `/admin/stats` charts server latency across restarts (see [Analytics](#analytics)). Average time on page is `read_seconds / read_views`. The `vote="like"` counter and `hyperhack_post_likes` are the current like count: a new like adds one and removing a like takes one off.

Views and read depth count once per visitor per post per day. A visitor is a daily HMAC of the IP (IPv6 `/64`) and the user agent. It lives in memory only, and raw IPs are never stored or logged. Signed-in readers are counted once per post ever instead; readers without JS are not counted. Daily per-post totals and site-wide unique visitors (`daily_uniques`) are kept permanently in SQLite and shown at `/admin/stats`.

## Logs

JSON to stdout, one record per line, with `time`, `level`, `msg` and `component` (`main`, `sync`, `http`, `render`, `votes`, `metrics`, `store`, `auth`). `LOG_LEVEL=debug` adds sync details and every HTTP request. Secrets, raw IPs, visitor hashes, session cookies, email links and sign-in codes are never logged.

## Backups

- `vault/` is the content: posts, `assets/` and `home.md`. Back it up; it is your Obsidian vault, or keep it in git.
- `data/` holds the SQLite counters (views, votes, search stats, daily analytics, browser timings and server latency) and the thumbnail cache; with accounts on it also holds PocketBase's data in `data/pb`. Back up the database, and `data/pb` too when accounts are enabled. For a consistent SQLite copy, stop the container or copy `hyperhack.db` together with `hyperhack.db-wal` and `hyperhack.db-shm`.

## Rotating secrets

Change the value in `.env`, then `docker compose up -d` to restart.

- `REINDEX_TOKEN`: update every caller of `/reindex` at the same time.
- `ALTCHA_HMAC_KEY`: challenges issued before the restart fail, and readers click again. Votes are kept.
- `VISITOR_SECRET`: only affects view dedup, which is in memory and resets on restart anyway. A reader counted earlier that day can be counted once more.
- WebDAV password: regenerate it on `/account` (WebDAV → New WebDAV password) and update the password in the Obsidian plugin; the old one stops working at once.
- `AUTH_SECRET`: signs session cookies, email links and codes (accounts on). A change signs out every user and makes outstanding links and codes invalid.
- `SMTP_PASSWORD`: change it in `.env` and restart.
- `POCKETBASE_SUPERUSER_PASSWORD`: change it in the PocketBase panel and in `.env` (Compose passes it as `PB_ADMIN_PASSWORD`), then restart both services.

Vote cookies (`vid`) are random and do not depend on any secret.

## Upgrading

Versions are listed under [tags](https://github.com/Mimic890/hyperhack/tags). Release `v0.4.13` is image `ghcr.io/mimic890/hyperhack:0.4.13`.

1. Back up `data/` and `vault/` (see [Backups](#backups)).
2. In `docker-compose.yml`, set the new tag in `image:`. If you have not changed the file, you can download it again from `main` instead: it pins the latest release.
3. Verify the new image, pull it and restart:

   ```sh
   gh attestation verify oci://ghcr.io/mimic890/hyperhack:<version> -R Mimic890/hyperhack
   docker compose pull
   docker compose up -d
   docker compose ps        # wait for "healthy"
   ```

To roll back, set the old tag and run `docker compose up -d`. If the old version does not start, restore `data/` from the backup. Upgrading from a version before accounts keeps the like counters but drops the old anonymous vote rows; with accounts on, also keep `data/pb` when moving or restoring.

## Development

Go 1.27 (`toolchain go1.27.5`).

```sh
set -a; . ./.env; set +a
DATA_DIR=./data VAULT_DIR=./vault LOG_FORMAT=text go run .
# or, in Docker: docker compose -f compose.dev.yml up --build
```

`compose.dev.yml` builds the image from the checkout as `hyperhack:dev` and otherwise uses the settings of `docker-compose.yml`. Compose never loads it on its own, so production stays on the released image.

Checks, run before every commit and in CI:

```sh
gofmt -l .
go vet ./...
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...
go test -race ./...
```

The ALTCHA test runs the browser solver in Node when `node` is installed. With `CI` set, a missing `node` fails the test.

Contributions: one change per branch and PR, Conventional Commits, and every design decision in both SPEC files.

## Security

Report vulnerabilities privately, see [SECURITY.md](SECURITY.md).

## License

[AGPL-3.0](LICENSE).
