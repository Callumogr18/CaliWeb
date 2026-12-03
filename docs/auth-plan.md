# Auth plan and new-thought form (v1)

Status: implemented. Differences from the proposal: `hashpw` requires a password of at least 12 bytes; a `store.DB()` accessor exists for tests; the CSP allows `form-action 'self'` on every page (the logout button is on all of them when logged in), not just `/login` and `/thoughts/new`. The same-origin check compares `Origin` with the request `Host`, so the Cloudflare tunnel must forward the original Host header (its default). Supersedes `docs/ui-spec.md` section 14 ("Writing posts (admin server)") and the "Deployment and security" section of `ai/knowledge/AGENT.md`, which describe a private admin port with no login.

## 1. Decision

One owner, one password, one login page on the public (tunnelled) server. Writing a post is possible from any browser once logged in. The private admin server (`ADMIN_ADDR`, host port 9433) is removed.

Why this changed: the old design (no login, private port) only lets you post from the machine running Docker. The goal is now to post from anywhere, so the write route has to be on the public server and protected by authentication.

Non-goals: multiple users, registration, password reset, "remember me" variants, OAuth/passkeys, 2FA, editing or deleting posts (separate follow-up).

## 2. Threat model

| Threat | Mitigation |
|---|---|
| Password guessing | bcrypt cost 12; 3 failed attempts per IP per hour; constant-time compare |
| Stolen database or `.env` | Only a bcrypt hash of the password is stored; sessions store only a SHA-256 hash of the token |
| Session theft by script | `HttpOnly` cookie; no JS on the site; strict CSP (`default-src 'none'`) |
| Session sniffing | `Secure` cookie (Cloudflare terminates TLS) |
| CSRF | `SameSite=Strict` cookie plus a server-side Origin / Sec-Fetch-Site check on every write |
| Session fixation | A fresh random token is issued on every successful login |
| Route discovery | No public link to `/login`; logged-out `/thoughts/new` returns 404 |
| Open redirect | No `next` parameter; login always redirects to `/` |
| Oversized or hostile input | Title 200 chars, body 20,000, request 128 KB; bodies are rendered as escaped plain text (unchanged) |
| Misconfiguration | Server refuses to start if `ADMIN_PASSWORD_HASH` is missing or not a valid bcrypt hash |

Out of scope: an attacker who controls the host machine or the Cloudflare account.

## 3. Routes

All on the one public router.

| Method | Path | Logged out | Logged in |
|---|---|---|---|
| GET | `/login` | login form (200) | redirect 303 to `/` |
| POST | `/login` | check password: success 303 to `/` and set cookie; failure 401 with the form and a generic message; locked out 429 | redirect 303 to `/` |
| POST | `/logout` | 303 to `/` | delete session row, clear cookie, 303 to `/` |
| GET | `/thoughts/new` | 404 | the form (200, `Cache-Control: no-store`) |
| POST | `/thoughts/new` | 404 | create post: 303 to `/thoughts/{slug}`; 422 invalid (form re-rendered with typed text); 413 too large; 403 failed origin check |

`/thoughts/new` is a literal pattern, so Go's mux prefers it over `/thoughts/{slug}`. A post can never have the slug `new` because slugs are random tokens.

Existing public GET routes are unchanged but now read the session (if a cookie is present) to decide whether to show the "+ New thought" button, the amber "Admin view" chip and the logout button.

## 4. Password and login check

- Config: `ADMIN_PASSWORD_HASH`, a bcrypt hash (cost 12) from `golang.org/x/crypto/bcrypt`. This adds one dependency, overriding the "no new dependencies" line in ui-spec section 1.
- Login steps:
  1. Work out the client IP: `CF-Connecting-IP` if present, else the connection's remote address. This is safe because the public port is bound to `127.0.0.1` and reachable only through the tunnel.
  2. If the IP is over its limit, return 429 without hashing.
  3. `bcrypt.CompareHashAndPassword` (constant time). Match or no match gives a single yes/no result; there is no "wrong user" versus "wrong password" distinction because there is no username.
  4. On no match: record a failed attempt for the IP, and return 401 with the same generic message every time ("Incorrect password").
  5. On match: create a session (section 5). A success does not reset the counters.
- Limit: 3 failures per IP per hour, in memory (no global cap: bots spreading attempts across IPs must not be able to lock the owner out; a restart resets the counters, an accepted trade-off for one owner). Attempts use a sliding one-hour window.
- Password limits: bcrypt reads at most 72 bytes; the login form caps the password field at 72 bytes and the server rejects longer input.

## 5. Sessions

New table, added to `AutoMigrate`:

```go
type Session struct {
    ID        uint      `gorm:"primaryKey"`
    TokenHash string    `gorm:"uniqueIndex"` // hex SHA-256 of the cookie token
    CreatedAt time.Time
    ExpiresAt time.Time `gorm:"index"`
}
```

- Token: 32 bytes from `crypto/rand`, base64url. Only its SHA-256 is stored, so a leaked database cannot be used to log in.
- Lifetime: 7 days, fixed (not sliding). Expired rows are ignored on lookup and deleted at startup and on each login.
- Cookie: name `session`, `HttpOnly`, `Secure`, `SameSite=Strict`, `Path=/`, `Max-Age` of 7 days. `COOKIE_INSECURE=1` drops `Secure` for local `http://localhost` development only (Safari rejects `Secure` cookies on localhost).
- Logout deletes the row and clears the cookie. Because sessions are in the database, revoking all of them is `DELETE FROM sessions`.
- Lookup cost: one indexed query, run only when a `session` cookie is present.

## 6. Write protection

A small middleware, `requireAuth`, wraps `/thoughts/new` (GET and POST) and returns the 404 page when there is no valid session.

Every POST (login, logout, new thought) also passes `sameOrigin`:
1. `Sec-Fetch-Site` must be `same-origin` or `none`; a missing header falls through to step 2.
2. `Origin` must be present and its host must equal the request's `Host`. A request with neither header is rejected.

There are no CSRF tokens. `SameSite=Strict` stops the browser sending the cookie on cross-site requests, and the origin check is the second layer. Both would have to fail for CSRF to work.

## 7. New-thought form

Page: `GET /thoughts/new`, template `new.html`, shared layout.

- Title: single-line input, maximum 200 characters, required.
- Body: textarea, maximum 20,000 characters, required. Plain text only; blank lines become paragraphs, as for existing posts.
- Request body capped at 128 KB with `http.MaxBytesReader` (413 over the cap).
- Valid submit: `store.CreatePost`, then 303 to `/thoughts/{slug}`.
- Invalid submit: 422, the form re-rendered with the typed text kept and an inline error.
- The page is `Cache-Control: no-store`. Its CSP allows `form-action 'self'`; every other page keeps `form-action 'none'`, except `/login` which also needs `'self'`.
- Entry point: an outlined "+ New thought" button at the top right of `/thoughts`, shown only when logged in. The same condition shows the amber "Admin view" chip and a "Log out" button (a one-field POST form) in the side rail.
- Not included: preview, drafts, markdown, editing, deleting.

## 8. Login page

`GET /login`, template `login.html`: one password field (`autocomplete="current-password"`, `maxlength` 72) and a "Log in" button. The error message is always the same text. The page is not linked from anywhere; you go to `/login` directly.

## 9. Configuration and secrets

- `ADMIN_PASSWORD_HASH`: required. The server exits with a clear error if it is missing or does not parse as a bcrypt hash.
- `COOKIE_INSECURE`: optional, local development only.
- `ADMIN_ADDR`: removed, along with the second listener and the Host allowlist.
- Secrets file: `src/.env` (next to `docker-compose.yml`), git-ignored and already excluded from the Docker build context by `.dockerignore`. Verify `.gitignore` also lists `.env` before first use.
- `docker-compose.yml`: add `env_file: .env`, remove the `127.0.0.1:9433:4000` port and `ADMIN_ADDR`. The public port mapping stays `127.0.0.1:9432:3000`.
- bcrypt hashes contain `$`, which compose treats as interpolation. In `.env`, wrap the value in single quotes: `ADMIN_PASSWORD_HASH='$2a$12$...'`.

Generating the hash: a `hashpw` subcommand of the existing binary, run once (and again only if the password changes):

```
go run ./src/cmd hashpw
```

It reads the password from stdin (so it never lands in shell history or the process list), prints the bcrypt hash and exits without starting the server. Paste the output into `.env`. The plaintext password is never written to disk or the environment.

## 10. File changes

| File | Change |
|---|---|
| `src/cmd/main.go` | `hashpw` subcommand; validate `ADMIN_PASSWORD_HASH`; remove the admin listener |
| `src/server/server.go` | one router; register login, logout and new-thought routes; wrap with `requireAuth` and `sameOrigin` |
| `src/server/auth.go` (new) | login, logout and session handlers, rate limiter, cookie helpers, `requireAuth`, `sameOrigin` |
| `src/server/pages.go` | `showNewThought`, `createThought`; add `LoggedIn` to the page data (replaces `Admin`) |
| `src/server/render.go` | per-page CSP: `form-action 'self'` for `new` and `login` |
| `src/server/templates/` | add `login.html` and `new.html`; layout shows chip, button and logout only when `LoggedIn` |
| `src/store/db_helper.go` | `Session` model in `AutoMigrate`; `CreateSession`, `FindSession`, `DeleteSession`, `PruneSessions` |
| `src/docker-compose.yml` | `env_file`, drop the admin port and `ADMIN_ADDR` |
| `docs/ui-spec.md` | replace section 14; adjust the screens table and goals |
| `ai/knowledge/AGENT.md` | rewrite "Deployment and security"; update the Auth row and layout block |

## 11. Build order

1. `Session` model and store helpers.
2. `hashpw` subcommand and startup validation of the hash.
3. Rate limiter and login/logout handlers with cookie handling.
4. `requireAuth` and `sameOrigin` middleware.
5. `login.html`, `new.html` and the logged-in layout changes.
6. `showNewThought` and `createThought`.
7. Remove the admin listener and its compose port; update docs.
8. Security tests (section 12), then a manual check in a browser.

## 12. Security tests

Written with `httptest`, in `src/server/auth_test.go`. The earlier decision to defer general tests does not apply to these.

- Logged-out `GET` and `POST /thoughts/new` return 404 and create no row.
- Wrong password returns 401 with the generic message and records an attempt.
- The 4th failed attempt from one IP within the hour returns 429 and does not run bcrypt.
- Correct password sets a cookie with `HttpOnly`, `Secure` and `SameSite=Strict`; the stored value differs from the cookie token.
- A tampered, unknown or expired cookie is treated as logged out.
- Logout removes the session row, and the old cookie no longer works.
- A POST with a foreign `Origin`, or with neither `Origin` nor `Sec-Fetch-Site`, returns 403.
- Oversized body returns 413; empty title or body, or an over-long one, returns 422 with the typed text kept.
- The server fails to start when `ADMIN_PASSWORD_HASH` is empty or malformed.
- No page links to `/login`; the "+ New thought" button, admin chip and logout button are absent when logged out.

## 13. Operational notes

- Do not put `Set-Cookie`-stripping or caching rules in Cloudflare for `/login` or `/thoughts/new`; both responses are `no-store`.
- Rotate the password by running `hashpw`, replacing the value in `.env`, restarting the container and deleting all session rows.
- Logging: log failed attempts (IP and time only, never the password) so lockouts can be seen.
