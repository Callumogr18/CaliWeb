# Personal site: Go + net/http

## Context
Empty project, Go 1.26 installed. Goal: a personal site that starts as a simple server-rendered site and can grow into a blog, then possibly a community space. Keep dependencies near zero; Go 1.22+ `ServeMux` supports method and path-wildcard routing, so no router library is needed.

## The stack
| Layer | Choice | Why |
|---|---|---|
| Server | `net/http` + stdlib `ServeMux` (`GET /posts/{slug}`) | No framework needed |
| Content (phase 1) | Markdown files with front matter in `content/posts/`, parsed at startup with `goldmark` + `yaml` | Write posts in an editor, git is the CMS |
| Responses | Server-rendered HTML via `html/template` everywhere (no JSON) | The UI replaced the JSON responses, including the old JSON POST |
| Storage (phase 2+) | SQLite (`modernc.org/sqlite`, pure Go) + `sqlc` or plain `database/sql` | Zero ops, one file, enough for a community |
| Auth | **One owner, one password: bcrypt hash in `ADMIN_PASSWORD_HASH`, DB-backed cookie sessions, login at `/login` on the public server; visitors are anonymous readers.** See `docs/auth-plan.md` | Post from any browser; no accounts, no OAuth |
| Middleware | Hand-written: logging, recover, gzip, security headers | Small `func(http.Handler) http.Handler` chain |
| Config / logging | Env vars, `log/slog` | Stdlib |
| Deploy | Docker image (`src/docker-compose.yml`), published through a **Cloudflare Tunnel** that points at the public port only. Cloudflare terminates TLS, so there is no Caddy/nginx and no certificate handling in the app | Cheap, no open inbound ports, simple |

## Layout
```
website/
  src/
    cmd/main.go            # entry point: the server (PORT) and the `hashpw` subcommand
    server/
      server.go            # NewRouter: every route
      pages.go             # all page handlers (showNotFound is the catch-all "/") and the new-thought handlers
      auth.go              # login/logout, sessions, rate limiter, requireAuth and the same-origin check
      auth_test.go         # security tests
      render.go            # embedded templates and the render helper
      templates/           # html/template files (layout + one per page)
      static/style.css     # the stylesheet, served at /static/style.css
    store/db_helper.go     # gorm/SQLite models and helpers
  docs/api.md              # endpoint list (source of truth for routes)
  ai/knowledge/            # AGENT.md (this file)
  go.mod                   # module "mysite"
```

Conventions:
- The old frontend (HTML, CSS, JS, htmx, node packages) was removed. No JS, no node packages, no build step: the new UI is server-rendered Go HTML only.
- Every route responds with an HTML page; there is no JSON API. Writing a post is a form behind the owner's login (it redirects to the new post).
- `docs/api.md` lists the routes and `server.go` registers them.
- The SQLite database lives in `src/store/data/sqlite.db`. The path is relative to the working directory, so run from the repo root; `DB_PATH` overrides it (Docker sets `/app/data/sqlite.db` with `src/store/data` mounted there). The server logs the resolved path at startup.

## Deployment and security
The site runs in Docker and reaches the internet through a **Cloudflare Tunnel** pointed at the one public port (`127.0.0.1:9432`, container port 3000). There is one server. Full design: `docs/auth-plan.md`.

- **Login:** `/login` (not linked anywhere). Password checked with bcrypt against `ADMIN_PASSWORD_HASH`; the server refuses to start if it is missing or invalid. Create the hash with `go run ./src/cmd hashpw` (reads stdin) and put it in `src/.env` (git-ignored; wrap the value in single quotes because it contains `$`). `docker-compose.yml` loads it with `env_file`.
- **Sessions:** random 32-byte token in an `HttpOnly`, `Secure`, `SameSite=Strict` cookie, 7 days; the `sessions` table stores only its SHA-256. Revoke everything with `DELETE FROM sessions`. `COOKIE_INSECURE=1` drops `Secure` for local `http://localhost` development only.
- **Rate limit:** 3 failed logins per IP per hour (IP from `CF-Connecting-IP`), in memory. No global cap, so bots cannot lock the owner out.
- **Write routes:** `GET`/`POST /thoughts/new` answer 404 unless logged in. Every POST needs a same-origin `Sec-Fetch-Site`/`Origin`. No CSRF tokens. Limits: title 200 characters, body 20,000, form 128 KB.
- **Rules:** keep the host side of the Docker port on `127.0.0.1` (the client-IP header is only trustworthy because only the tunnel can reach it). Tests: `src/server/auth_test.go`.
- Editing and deleting posts are not built.
- Environment: `PORT`, `DB_PATH`, `ADMIN_PASSWORD_HASH` (required), `COOKIE_INSECURE` (dev only).

## UI (implemented server-side; see docs/ui-spec.md)
Spec to live in `docs/ui-spec.md`. Decisions so far:
- **Rendering:** the Go server renders HTML with stdlib `html/template`; templates are embedded with `embed.FS`. No client-side JS, no CORS, no vendored libraries. One static route, `GET /static/style.css`, serves the embedded stylesheet. Visual design (sticky side rail, grey palette, mono chrome with sans reading text) is in `docs/ui-spec.md` section 13; templates are in `src/server/templates/` and the CSS in `src/server/static/style.css`.
- **Same routes, HTML only:** no `/ui/` prefix and no content negotiation. `/`, `/projects` and `/thoughts` used to return JSON and now return HTML pages regardless of the `Accept` header.
- **Screens (v1, read-only):** home (`/`), thoughts list (`/thoughts`), single post (`/thoughts/{slug}`), not-found, and a "coming soon" placeholder at `/projects` (no Project model yet). `/music` and `/watchdog` are out of v1.
- **New route:** `GET /thoughts/{slug}` (already planned in `docs/api.md`) looks the post up by slug in the store and renders it as HTML.
- **Post bodies:** stored raw and untrusted. Rendered as escaped plain text split into paragraphs by `html/template`. No markdown and no new dependencies for now.
- **Write UI:** a "New thought" button on `/thoughts` (logged in only) opens a form (`/thoughts/new`); see "Deployment and security". Editing, deleting, markdown and visitor accounts are not built.

## Phases
1. **Static-ish site (start here):** `/`, `/about`, `/posts`, `/posts/{slug}`; templates and static files embedded; posts read from markdown at startup; `/healthz`; graceful shutdown with timeouts set on `http.Server`.
2. **Blog polish:** RSS/Atom feed, tags, syntax highlighting (`goldmark-highlighting`), sitemap, OpenGraph tags, draft flag, optional hot reload in dev (`air`).
3. **Dynamic data:** SQLite, migrations (`goose`), admin-only post editor or comments.
4. **Community:** accounts, sessions, CSRF protection, rate limiting, moderation, email (SMTP/Resend) for verification.

## Phase 1 implementation steps
1. `go mod init` (module path to be chosen, e.g. `github.com/<user>/personal`).
2. `cmd/web/main.go`: `http.Server` with Read/Write/Idle timeouts, `ServeMux`, signal-based shutdown.
3. `web/` embed package exposing `embed.FS`; template cache built at startup (base layout + per-page).
4. `internal/posts`: parse front matter (title, date, slug, draft), render markdown to `template.HTML`, sort by date.
5. Handlers + routes; 404 page; logging/recover middleware.
6. Minimal CSS, one sample post.

## Verification
- `go run ./src/cmd` from the repo root, then browse `/`, `/thoughts`, an unknown path (404).
- `go vet ./... && go test ./src/server` (the security tests use a temporary database).
- `go build` produces one binary that runs from another directory (confirms embed works).
