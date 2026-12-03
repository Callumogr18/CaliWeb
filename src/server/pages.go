package server

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"unicode/utf8"

	"mysite/src/store"
)

// HTTP handlers. Every route answers with an HTML page. Writing is only possible
// with a valid session (see auth.go and docs/auth-plan.md).

// app holds what the handlers share.
type app struct {
	passwordHash   []byte // bcrypt hash of the owner's password
	insecureCookie bool   // local dev over http only: drops the Secure flag
	limiter        *failLimiter
}

// page builds the shared page data; LoggedIn drives the owner-only controls.
func (a *app) page(r *http.Request, title, active string) Page {
	p := newPage(title, active)
	p.LoggedIn = loggedIn(r)
	return p
}

// serverError logs err and serves the plain 500 page.
func (a *app) serverError(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("server error: %v", err)
	render(w, http.StatusInternalServerError, "error", a.page(r, "Error", ""))
}

// showHome serves GET /.
func (a *app) showHome(w http.ResponseWriter, r *http.Request) {
	posts, err := store.ListPosts()
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	data := HomePage{Page: a.page(r, "Home", "home")}
	if len(posts) > 0 {
		data.Latest = &posts[0]
	}
	render(w, http.StatusOK, "home", data)
}

// showProjects serves GET /projects.
func (a *app) showProjects(w http.ResponseWriter, r *http.Request) {
	render(w, http.StatusOK, "projects", a.page(r, "Projects", "projects"))
}

// showThoughts serves GET /thoughts with the stored posts, newest first. The
// "New thought" button only appears when logged in.
func (a *app) showThoughts(w http.ResponseWriter, r *http.Request) {
	posts, err := store.ListPosts()
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	pg := a.page(r, "Thoughts", "thoughts")
	render(w, http.StatusOK, "thoughts", ThoughtsPage{Page: pg, Posts: posts, CanWrite: pg.LoggedIn})
}

// showPost serves GET /thoughts/{slug}.
func (a *app) showPost(w http.ResponseWriter, r *http.Request) {
	post, err := store.GetPostBySlug(r.PathValue("slug"))
	switch {
	case errors.Is(err, store.ErrNotFound):
		a.showNotFound(w, r)
		return
	case err != nil:
		a.serverError(w, r, err)
		return
	}
	render(w, http.StatusOK, "post", PostPage{
		Page:       a.page(r, post.Title, "thoughts"),
		Post:       post,
		Paragraphs: paragraphs(post.Body),
	})
}

// showNotFound is the catch-all "/" handler and the unknown-slug response.
func (a *app) showNotFound(w http.ResponseWriter, r *http.Request) {
	render(w, http.StatusNotFound, "notfound", a.page(r, "Not found", ""))
}

const (
	maxTitleLen  = 200
	maxBodyLen   = 20000
	maxFormBytes = 128 << 10 // title and body at their limits, even in multi-byte text
)

// showNewThought serves GET /thoughts/new (logged in only).
func (a *app) showNewThought(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	render(w, http.StatusOK, "new", NewThoughtPage{Page: a.page(r, "New thought", "thoughts")})
}

// createThought handles POST /thoughts/new (logged in, same-origin only).
func (a *app) createThought(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	page := a.page(r, "New thought", "thoughts")

	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		var tooBig *http.MaxBytesError
		status := http.StatusBadRequest
		msg := "The form could not be read."
		if errors.As(err, &tooBig) {
			status, msg = http.StatusRequestEntityTooLarge, "That is too large to post."
		}
		render(w, status, "new", NewThoughtPage{Page: page, Form: ThoughtForm{FormErr: msg}})
		return
	}

	f := ThoughtForm{
		Title: strings.TrimSpace(r.PostForm.Get("title")),
		Body:  strings.TrimSpace(r.PostForm.Get("body")),
	}
	switch {
	case f.Title == "":
		f.TitleErr = "Add a title."
	case utf8.RuneCountInString(f.Title) > maxTitleLen:
		f.TitleErr = "Keep the title to 200 characters."
	case strings.ContainsAny(f.Title, "\r\n"):
		f.TitleErr = "The title must be one line."
	}
	switch {
	case f.Body == "":
		f.BodyErr = "Write something."
	case utf8.RuneCountInString(f.Body) > maxBodyLen:
		f.BodyErr = "Keep the text to 20,000 characters."
	}
	if f.TitleErr != "" || f.BodyErr != "" {
		render(w, http.StatusUnprocessableEntity, "new", NewThoughtPage{Page: page, Form: f})
		return
	}

	post, err := store.CreatePost(f.Title, f.Body)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/thoughts/"+post.Slug, http.StatusSeeOther)
}
