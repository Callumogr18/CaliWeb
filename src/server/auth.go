package server

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"mysite/src/store"
)

const (
	sessionCookie = "session"
	sessionTTL    = 7 * 24 * time.Hour

	maxPasswordBytes = 72
	maxLoginBytes    = 2 << 10

	failWindow    = time.Hour
	maxFailsPerIP = 3
)

type failLimiter struct {
	mu    sync.Mutex
	perIP map[string][]time.Time
}

func newFailLimiter() *failLimiter {
	return &failLimiter{perIP: map[string][]time.Time{}}
}

func recent(ts []time.Time, now time.Time) []time.Time {
	cut := now.Add(-failWindow)
	i := 0
	for i < len(ts) && ts[i].Before(cut) {
		i++
	}
	return ts[i:]
}

// blocked reports whether ip is locked out right now.
func (l *failLimiter) blocked(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.perIP[ip] = recent(l.perIP[ip], now)
	return len(l.perIP[ip]) >= maxFailsPerIP
}

func (l *failLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.perIP[ip] = append(recent(l.perIP[ip], now), now)
	if len(l.perIP) > 10000 { // keep the map from growing without bound
		for k, v := range l.perIP {
			if len(recent(v, now)) == 0 {
				delete(l.perIP, k)
			}
		}
	}
}

// clientIP prefers Cloudflare's header. That is safe because the public port is
// only reachable through the tunnel (host side bound to 127.0.0.1).
func clientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// loggedIn reports whether the request carries a valid session cookie.
func loggedIn(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	return err == nil && store.SessionValid(c.Value)
}

func (a *app) setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   !a.insecureCookie,
		SameSite: http.SameSiteStrictMode,
	})
}

// sameOrigin is the CSRF defence (with the SameSite=Strict cookie): every write
// must come from this site. A request that proves nothing is rejected.
func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "":
		// Older browser: fall back to Origin alone, which must be present.
		if r.Header.Get("Origin") == "" {
			return false
		}
	case "same-origin", "none":
	default:
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		if err != nil || u.Host == "" || u.Host != r.Host {
			return false
		}
	}
	return true
}

// guardWrite wraps a POST handler with the same-origin check.
func guardWrite(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

// requireAuth answers 404 when there is no valid session, so the write routes
// look like they do not exist.
func (a *app) requireAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !loggedIn(r) {
			a.showNotFound(w, r)
			return
		}
		h(w, r)
	}
}

// showLogin serves GET /login.
func (a *app) showLogin(w http.ResponseWriter, r *http.Request) {
	if loggedIn(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	render(w, http.StatusOK, "login", LoginPage{Page: a.page(r, "Log in", "")})
}

// doLogin handles POST /login.
func (a *app) doLogin(w http.ResponseWriter, r *http.Request) {
	if loggedIn(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ip := clientIP(r)

	if a.limiter.blocked(ip) {
		render(w, http.StatusTooManyRequests, "login", LoginPage{Page: a.page(r, "Log in", ""), Err: "Too many attempts. Try again later."})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBytes)
	if err := r.ParseForm(); err != nil {
		a.limiter.fail(ip)
		render(w, http.StatusBadRequest, "login", LoginPage{Page: a.page(r, "Log in", ""), Err: "Incorrect password"})
		return
	}
	pw := r.PostForm.Get("password")

	ok := len(pw) > 0 && len(pw) <= maxPasswordBytes &&
		bcrypt.CompareHashAndPassword(a.passwordHash, []byte(pw)) == nil
	if !ok {
		a.limiter.fail(ip)
		render(w, http.StatusUnauthorized, "login", LoginPage{Page: a.page(r, "Log in", ""), Err: "Incorrect password"})
		return
	}

	_ = store.PruneSessions()
	token, err := store.CreateSession(sessionTTL)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	a.setSessionCookie(w, token, int(sessionTTL.Seconds()))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// doLogout handles POST /logout.
func (a *app) doLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = store.DeleteSession(c.Value)
	}
	a.setSessionCookie(w, "", -1)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
