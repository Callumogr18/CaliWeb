# UI spec (v1)

Status: implemented on the server side and checked with `curl`; not yet reviewed in a browser. Companion to `docs/api.md` (routes) and `ai/knowledge/AGENT.md` (conventions).

## 1. Goals and non-goals

**Goals**
- A server-rendered UI for the website, in plain Go (`html/template`). Visitors only read; writing a post is a form behind the owner's login (section 14).
- The URLs the old JSON API used (`/`, `/projects`, `/thoughts`) now answer with HTML pages only. No content negotiation and no `/ui/` prefix.
- Keep it simple: no client-side JS, no build step, no new dependencies, no CORS.

**Non-goals for v1**
- Anything beyond the visual design in section 13: no imagery, no theme toggle (dark only), no animation. The old "UNIX man page" theme (`ai/knowledge/THEME.md`, in `Projects/personal/website.zip`) is superseded by section 13.
- Editing or deleting posts, and visitor accounts or comments. Writing is create-only, behind the login (section 14).
- Markdown or HTML in post bodies.
- `/music`, `/watchdog`, and a real projects page (no Project model exists).
- General automated tests (deferred by decision; see section 9). The auth security tests (`src/server/auth_test.go`) are the exception.
- A JSON API. There is none: every route answers with HTML, and the old JSON `POST /thoughts/new` was replaced by the login-protected form.

## 2. Responses

Every GET route answers with HTML, whatever the `Accept` header says. There is no negotiation: an earlier design returned HTML to browsers and JSON to everything else, and it was dropped because the UI replaces the JSON.

This is a breaking change for anything that consumed the old JSON from `/`, `/projects` or `/thoughts` (including `curl` scripts). `POST /thoughts/new` is no longer JSON either: it needs a login, takes the form fields and redirects to the new post (section 14).

## 3. Screens

All screens share `layout.html` (section 6). Navigation on every screen: Home (`/`), Thoughts (`/thoughts`), Projects (`/projects`).

| Screen | Path | Method | Data | Status |
|---|---|---|---|---|
| Home | `/` | GET | none | 200 |
| Thoughts list | `/thoughts` | GET | all posts, newest first (`created_at desc, id desc`) | 200, 500 on store error |
| Single post | `/thoughts/{slug}` | GET | one post by slug | 200, 404 if no such slug, 500 on store error |
| Projects | `/projects` | GET | none | 200 |
| Not found | any unmatched path | any | none | 404 |
| Log in | `/login` | GET, POST | password form | 200; POST: 303 to `/`, 401, 429 |
| New thought (logged in only) | `/thoughts/new` | GET, POST | the form | 404 logged out; 200; POST: 303 redirect, 422 (invalid), 413 (too large), 403 (not same-origin), 500 |

### Home (`/`)
A personal greeting and short intro, an "At a glance" fact list, the latest thought with a link to all thoughts, and a "Say hello" button to LinkedIn (copy and layout in section 13). Registered as `GET /{$}`.

### Thoughts list (`/thoughts`)
- Heading "Thoughts".
- One entry per post, newest first: the title as a link to `/thoughts/{slug}` and the creation date in `<time datetime="RFC3339">YYYY-MM-DD</time>`.
- Body text is not shown in the list.
- Empty state: the text "No posts yet".
- Logged in only: an outlined "+ New thought" button at the top right opens the form (section 14).

### Single post (`/thoughts/{slug}`)
- The title as `<h1>`, the creation date in `<time>` ("Posted ..."), and the body (section 5). The post ID is not shown.
- A link back to `/thoughts` at the top and again after the text.
- Unknown slug: the not-found screen with status 404.

### Projects (`/projects`)
A placeholder: heading "Projects" and the text "Coming soon".

### Not found
Heading "Not found", a short message, and a link to Home. Served with status 404 for any unmatched path, whatever the method.

## 4. Routes

| Route | Change |
|---|---|
| `GET /{$}` | HTML page (was the JSON stub `{"page":"home"}`) |
| `GET /projects` | HTML page (was the JSON stub `{"page":"projects"}`) |
| `GET /thoughts` | HTML page (was the JSON array of posts) |
| `GET /thoughts/{slug}` | **New.** HTML page for one post. Already planned in `docs/api.md` |
| `GET /thoughts/new` | **New, logged in only.** The "New thought" form. Logged out it returns the 404 page |
| `POST /thoughts/new` | **Changed, logged in only.** Was an unauthenticated JSON endpoint; now the form target (303 redirect to the new post). Logged out it returns the 404 page |
| `GET /login`, `POST /login`, `POST /logout` | **New.** See section 14 and `docs/auth-plan.md` |
| `/` catch-all | HTML 404 page (was `{"error":"not found"}`) |
| `GET /static/style.css` | **New.** Serves the embedded stylesheet (`text/css`). Added because section 13 introduces a stylesheet |

Notes:
- Method and wildcard patterns come from Go 1.22+ `ServeMux`. The literal `GET /thoughts/new` takes precedence over `GET /thoughts/{slug}`; logged out, it answers with the 404 page.
- Slugs are 44-character base64 URL strings ending in `=`; `=` is valid in a path segment and needs no special handling.
- `docs/api.md` records that GET routes return HTML and that `GET /thoughts/{slug}` exists.

## 5. Post bodies

`Post.Body` is stored raw (trimmed only), with no declared format and no sanitising. Treat it as untrusted.

- Render with `html/template` only, never `template.HTML`, so everything is escaped automatically.
- Split the body on blank lines (`\n\n`, after normalising `\r\n`) into paragraphs and render each in a `<p>`. Single newlines inside a paragraph are left as is (HTML collapses them to a space). Revisit if this proves too lossy.
- No markdown, no links auto-detected, no new dependency. If markdown is wanted later, `goldmark` in its default safe mode is the intended route.

## 6. Templates and file layout

```
src/server/
  server.go          # NewRouter: every route (write routes behind requireAuth and the same-origin check)
  render.go          # embed.FS, template parse at startup, render helper, paragraphs, style.css handler
  pages.go           # all handlers, as methods on app: the page handlers (showHome, showThoughts, showPost, showProjects, showNotFound, serverError) and showNewThought and createThought
  auth.go            # login/logout, sessions, rate limiter, requireAuth, same-origin check
  auth_test.go       # security tests (kept, unlike the rest of the deferred tests)
  templates/         # NEW: embedded with //go:embed templates/*.html
    layout.html      # <html> shell, <nav>, {{block "content" .}}
    home.html
    thoughts.html
    post.html
    projects.html
    notfound.html
    new.html         # the "New thought" form (logged in)
    error.html       # NEW: plain 500 page
  static/
    style.css        # NEW: the stylesheet (section 13), embedded with //go:embed static/style.css
src/store/db_helper.go   # add GetPostBySlug(slug string) (Post, error)
```

- Parse once at startup: `template.Must(template.ParseFS(...))`, one template set per page (layout plus that page) so blocks do not collide. A parse error stops the server at boot, not at request time.
- Render helper: `render(w, name, status, data)`. Execute into a `bytes.Buffer` first and only then write the status and body, so a template error returns a clean 500 instead of a half-written page.
- Response headers for HTML: `Content-Type: text/html; charset=utf-8`, `X-Content-Type-Options: nosniff`, and `Content-Security-Policy: default-src 'none'; style-src 'self'; base-uri 'none'; form-action 'self'`. The only thing a page loads is `/static/style.css`; there are no inline styles, scripts or images. Forms (login, new thought, the logout button) can post to this site only. The stylesheet is baked into the binary and changes on every deploy, so it is served with `Cache-Control: no-cache` and an `ETag` (a hash of its content): browsers revalidate on each load and get a cheap `304 Not Modified` when nothing changed. A long `max-age` was tried first and left browsers showing new markup with old styles.
- Markup: semantic only (`<main>`, `<nav>`, `<article>`, `<time>`, `<h1>`/`<h2>`), a `lang` attribute on `<html>`, a `<title>` per page, and `<meta name="viewport" content="width=device-width, initial-scale=1">`. No inline styles, no scripts.

### Template data contracts

Templates are drafted in `src/server/templates/`. Each page's data struct embeds a shared `Page`, and `layout.html` reads only the `Page` fields.

```go
type Page struct {
    Title  string // "" renders just "Cali Land"
    Active string // "home" | "thoughts" | "projects" | "" (nav highlight)
    Year   int
    LoggedIn bool // valid session: shows the "Admin view" chip, logout button and "New thought" button
}
type HomePage     struct { Page; Latest *store.Post }   // nil when there are no posts
type ThoughtsPage struct { Page; Posts  []store.Post; CanWrite bool } // CanWrite: logged in only
type PostPage     struct { Page; Post store.Post; Paragraphs []string }
type NewThoughtPage struct { Page; Form ThoughtForm }
type LoginPage struct { Page; Err string }
type ThoughtForm  struct { Title, Body, TitleErr, BodyErr, FormErr string }
// projects.html and notfound.html take Page alone.
```

Notes:
- Each page is parsed with the layout (`ParseFS(fs, "templates/layout.html", "templates/<page>.html")`) and executed as the `"layout"` template; the page file defines `"content"`.
- `Paragraphs` is `Post.Body` split on blank lines by the handler, so no template function is needed.
- Dates use `.CreatedAt.Format "2006-01-02"`. Links use `.Slug`, which `html/template` escapes in the URL context.

## 7. Errors and empty states

| Case | Behaviour |
|---|---|
| No posts | "No posts yet" on the list and on Home |
| Unknown slug | Not-found page, 404 |
| Unmatched path | Not-found page, 404 |
| Wrong method on a known path (for example `POST /projects`) | Not-found page, 404 (no 405, as before) |
| Store error | Plain 500 page ("Something went wrong"), error logged |
| Template execution error | Plain 500 text response, error logged |
| New thought form: empty or over-long title or body | Form shown again (422) with the typed text kept and a message next to the field |
| New thought form: too large (over 128 KB) | Form shown again (413) with a general message |
| New thought form: save fails | Form shown again (500) with "Could not save that. Try again." and the text kept |
| Admin request with a foreign Host, Origin or fetch metadata, or a missing or wrong CSRF token | Plain `403 Forbidden` text, nothing saved |

## 8. Existing behaviour to be aware of

- `ListPosts` used to **panic** on a store error. It now returns `([]Post, error)` and the page handlers serve the 500 page.
- No logging, recover or other middleware exists. Template errors and 500s are logged with `log`; `log/slog` would be the next step.
- Visitors are anonymous and read-only. The only write path is behind the owner's login (section 14). There is no CORS: everything is same-origin.

## 9. Testing (deferred)

General automated tests are out of scope for v1 by decision. The **security tests are kept** (`src/server/auth_test.go`, run with `go test ./src/server`, using a temporary database): logged out there is no write route or admin control; login is rate limited and sessions are hashed and revocable; writes reject a foreign Origin or fetch metadata; and the form validates and keeps typed text. When the rest is picked up later, the highest-value checks are:
1. HTML responses for each screen return the right status and markup.
2. A post body containing `<script>` is rendered escaped on every page that shows it.

Until then, verify manually: `go vet ./...`, `go build`, run the binary from another directory (confirms `embed` works), open each screen in a browser, and `curl` each route.

## 10. Later iterations

- Editing and deleting posts (logged in).
- Light theme or a theme toggle, if wanted (the stylesheet is dark only).
- Markdown bodies via `goldmark`.
- Visitor accounts (for example GitHub sign-in) if comments are ever wanted; the admin model would stay as it is.
- Real projects data, `/music`, `/watchdog`.

## 11. Build order

Status: steps 1 to 6 are implemented and checked with `curl` (every GET route returns HTML whatever the `Accept` header; headers, escaping, 404 and empty states verified; the write path moved behind the login, section 14). Still open: step 7's browser check.

1. `store.GetPostBySlug`, and make `ListPosts` return its error instead of panicking.
2. `render.go`: `embed.FS` (templates and `static/style.css`), template parsing, `render`, and the `GET /static/style.css` route. The templates and stylesheet themselves are already drafted.
3. Not-found: the catch-all handler serves `notfound.html`.
4. Home and Projects screens.
5. Thoughts list.
6. Single post: route, handler and `post.html`.
7. Manual verification (section 9).
8. Update `docs/api.md` and `ai/knowledge/AGENT.md` (done).

## 13. Visual design (side rail)

Chosen from three layouts, approved from full mockups, then refined in a review pass (grouped rail, sans reading text, more personal Home). `src/server/static/style.css` holds the exact values; this section records the intent so the CSS can be changed without losing the reasoning.

**Principles.** Professional with a personal edge: grey, flat, one teal accent, amber only for errors. Monospace is kept for the "chrome" (nav, labels, dates, headings) so the site keeps its character; reading text is a system sans. Interactive elements get a small 3px radius; everything else is square. No title blocks, brackets, grids or glow. Motion is limited to 150ms colour changes, switched off under `prefers-reduced-motion`.

**Palette** (contrast measured against `--bg` / `--surface`, WCAG AA needs 4.5:1 for small text):

| Token | Value | Use | Contrast |
|---|---|---|---|
| `--bg` | `#16181b` | page background | n/a |
| `--surface` | `#1d2024` | rail | n/a |
| `--line` | `#2c3036` | rules only, never text | n/a |
| `--hover` | `#22262a` | hover and active nav fill | n/a |
| `--text` | `#c9cdd2` | body text | 11.1 / 10.2 |
| `--heading` | `#e4e7ea` | titles, active nav | 14.3 / 13.2 |
| `--muted` | `#8a929b` | captions, dates, labels | 5.6 / 5.2 |
| `--accent` | `#5aa9b3` | links, active marker, focus ring | 6.6 / 6.0 |
| `--warn` | `#d9822b` | the 404 status only | 6.1 / 5.6 |

An earlier muted grey (`#7d858e`) failed AA on the rail (4.4:1) and was lightened.

**Type.** Two system families, no web fonts and so no extra requests:
- **Chrome (mono):** `ui-monospace, "SF Mono", "Cascadia Code", Menlo, Consolas, monospace` for navigation, labels, dates, headings and buttons.
- **Reading (sans):** `system-ui, -apple-system, "Segoe UI", Roboto, "Helvetica Neue", sans-serif` for the home text and post bodies (`.prose`).

Sizes are `rem` values; the px column is at the 15px laptop root.

| Role | Font | Size (px at 15px root) | Line-height | Style | Colour |
|---|---|---|---|---|---|
| Display title (Home, post) | mono 600 | 2.2rem (33) | 1.25 | normal case, balanced wrap | `--heading` |
| Page title (Thoughts, Projects) | mono 600 | 1.6rem (24) | 1.25 | normal case | `--heading` |
| Home lead sentence | sans | 1.3rem (19.5) | 1.55 | normal case | `--heading` |
| Reading text | sans | 1.1rem (16.5) | 1.7 | normal case, 62ch measure | `--text` |
| Caption under title | mono | .86rem (13) | 1.6 | normal case | `--muted` |
| Section label, rail group, detail labels | mono 600 | .72rem (11) | 1.6 | UPPERCASE, +0.14em | `--muted` |
| Rail nav item | mono | .93rem (14) | 1.6 | normal case | `--text`; external links `--muted` |
| Wordmark | mono 600 | 1.1rem (16.5) | n/a | +0.02em | `--heading` |
| Role line under wordmark | mono | .8rem (12) | n/a | normal case | `--muted` |
| Entry date, breadcrumb, footer | mono | .8rem (12) | 1.6 | +0.06em (dates) | `--muted` |
| Entry title in lists | mono | 1rem (15) | 1.6 | normal case | `--heading`; hover `--accent` |
| Status code (404) | mono 700 | 2.3rem (34) | 1 | normal | `--warn` |

**Scaling (laptops and monitors share one design).** All sizes, spacing and widths are in `rem`, and the root font size grows with the viewport: `clamp(.9375rem, .5rem + .547vw, 1.375rem)`, which is 15px at 1280px wide, about 18.5px at 1920px and 22px at 2560px and up. The whole design therefore scales proportionally instead of sitting at a fixed pixel size on big screens, and because it is rem-based the browser's own font-size setting still applies.

**Layout.** Spacing scale `.29 / .57 / 1.14 / 1.71 / 2.86rem`. The rail is 15rem wide and **sticky** (it stays in view on long pages). The content column is capped at 78rem and centred beside the rail. Rules, lists and the footer span it; reading text keeps a 62ch measure. Two-column layouts are chosen by **container queries**, not viewport width: when the content column is at least 60rem wide (a laptop-sized window and up):
- **Home:** the text on the left; on the right a 21rem column with "At a glance" and then "Latest thought".
- **Post:** the text on the left and a 16rem details column (Posted) on the right. Below 60rem the details sit above the text.
- **Thoughts:** each row is date (9rem), then title, with a teal arrow appearing on hover. Below 60rem the date sits above the title.

**Rail.** A brand block (wordmark and a muted role line, "Software engineer · Limerick"), then two small labelled groups with no dead space between them: "Pages" (Home, Thoughts, Projects) and "Elsewhere" (GitHub, LinkedIn). Items are at least 3rem tall (45px at the laptop root, so above the 44px touch-target minimum), with a hover fill and, for the current page, a fill plus a 2px teal marker on the left.

**Narrow screens (640px and below).** The rail stops being sticky and becomes a top bar: wordmark and the five links in one wrapping row, with the role line and group labels hidden, and the current page marked by a teal underline instead of the left marker. The two-column layouts are already single-column at this width.

**External links.** `GitHub ↗` and `LinkedIn ↗` are in the rail's "Elsewhere" group, muted, turning teal on hover. They open in a new tab with `rel="noopener noreferrer"`, and a visually hidden "(opens in a new tab)" tells screen readers. On Home an outlined "Say hello ↗" button also links to LinkedIn. The URLs (`https://github.com/Callumogr18`, `https://www.linkedin.com/in/callumogorman/`) are written directly into `layout.html` and `home.html`; the GitHub one was taken from the repo's git remote.

**Per-page vision and copy.**

| Page | Vision | Copy |
|---|---|---|
| Home | The front door, with a personal voice: who I am first, the newest thought one click away. | display title "Hi, I'm Callum." (written in `home.html`; confirm the name); lead sentence plus two paragraphs written by the site owner; button "Say hello ↗"; right column "At a glance" (Based, Role, Studied, Into, Team) and "Latest thought" with link "All thoughts" |
| Thoughts | A quiet archive: one row per post, date and title, no previews or tags. | h1 "Thoughts"; caption "N entries, newest first." (singular "1 entry"); empty: "0 entries." and "No posts yet"; logged in only: button "+ New thought" |
| New thought (admin) | A plain writing page: two fields and one button, nothing else. | breadcrumb "← Thoughts"; h1 "New thought"; caption "Plain text. A blank line starts a new paragraph."; labels "Title" and "Thought"; button "Publish"; link "Cancel"; messages "Add a title.", "Write something first.", "Keep the title under 200 characters." |
| Post | The reading page: a comfortable sans column, one detail on the side, a way back at both ends. | breadcrumb "← Thoughts"; display title; detail "Posted 2026-11-09" (the post ID is deliberately not shown); text; closing link "← All thoughts" |
| Projects | An honest placeholder. Consider hiding it from the nav until it has content. | h1 "Projects"; caption "Coming soon."; "Nothing is listed here yet."; link "Read the thoughts instead" |
| Not found | Plain and direct: the status in the warning colour, one sentence, one way out. | "404"; h1 "Not found"; caption "Nothing exists at this address."; link "Back to home" |

**Footer and head.** The footer is a hairline rule with "Hand-built in Go · Limerick" and the year. The page head carries a `description` and a `theme-color` meta. There is no favicon and no Open Graph tags yet, so shared links look bare; adding a favicon means allowing `img-src` in the CSP.

**Accessibility.** All text colours pass AA on both backgrounds. State never relies on colour alone: the current nav item has the marker plus brighter text, and 404 is written as text. The current item carries `aria-current="page"`. A "Skip to content" link is the first focusable element, the nav has `aria-label="Main"`, and `a:focus-visible` shows a 2px teal outline. Nav items and buttons are at least 3rem tall. Dates use `<time datetime>`. Transitions are off under `prefers-reduced-motion`.

## 14. Writing posts (login)

Replaced the earlier private-admin-port design. The full design, threat model and tests are in `docs/auth-plan.md`; this is the summary.

- One owner, one password. `GET`/`POST /login` on the public server; the password is checked against a bcrypt hash in `ADMIN_PASSWORD_HASH` (create it with `go run ./src/cmd hashpw`). The server will not start without it.
- A valid login sets a 7-day session cookie (`HttpOnly`, `Secure`, `SameSite=Strict`); only a hash of the token is stored. 3 failed attempts per IP per hour lock that IP out of logging in (429).
- `/login` is not linked anywhere. Logged out, `/thoughts/new` answers 404.
- Logged in: the rail shows an amber "Admin view" chip and a "Log out" button, and `/thoughts` shows "+ New thought".
- The form (`/thoughts/new`): title (max 200 characters), text (max 20,000), request cap 128 KB. Valid submit redirects 303 to `/thoughts/{slug}`; invalid returns 422 with the typed text kept; too large returns 413.
- Every POST must be same-origin (`Sec-Fetch-Site` / `Origin` check, plus the `SameSite=Strict` cookie). There are no CSRF tokens.

## 12. Doc follow-ups

- `ai/knowledge/AGENT.md`: updated already for the UI decisions. Still stale and unaddressed: the phase list and phase-1 steps, the `content/posts` markdown row, the `/about`, `/posts` and `/healthz` routes, and the `cmd/web/main.go` path (the real entry is `src/cmd/main.go`).
- `docs/api.md`: updated with a "Current behaviour" section. Its planned-routes list (`/home`, `/music`, `/watchdog`, `/post...`) is otherwise untouched.
