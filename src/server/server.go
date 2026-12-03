package server

import (
	"net/http"
)

// NewRouter builds the site's one router. passwordHash is the bcrypt hash of the
// owner's password; insecureCookie drops the cookie's Secure flag (local http
// development only).
func NewRouter(passwordHash string, insecureCookie bool) http.Handler {
	return newRouter(&app{
		passwordHash:   []byte(passwordHash),
		insecureCookie: insecureCookie,
		limiter:        newFailLimiter(),
	})
}

func newRouter(a *app) *http.ServeMux {
	router := http.NewServeMux()

	// Pages (HTML)
	router.HandleFunc("GET /{$}", a.showHome)
	router.HandleFunc("GET /projects", a.showProjects)
	router.HandleFunc("GET /thoughts", a.showThoughts)
	router.HandleFunc("GET /thoughts/{slug}", a.showPost)

	router.HandleFunc("GET /login", a.showLogin)
	router.HandleFunc("POST /login", guardWrite(a.doLogin))
	router.HandleFunc("POST /logout", guardWrite(a.doLogout))

	router.HandleFunc("GET /thoughts/new", a.requireAuth(a.showNewThought))
	router.HandleFunc("POST /thoughts/new", a.requireAuth(guardWrite(a.createThought)))

	// Stylesheet for the pages
	router.HandleFunc("GET /static/style.css", styleSheet)

	// 404 page
	router.HandleFunc("/", a.showNotFound)

	return router
}
