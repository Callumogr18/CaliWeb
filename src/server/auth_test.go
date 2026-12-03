package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"mysite/src/store"
)

const testPassword = "correct horse battery"

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "authtest")
	os.Setenv("DB_PATH", filepath.Join(dir, "t.db"))
	store.Migrate()
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func newTestApp(t *testing.T) http.Handler {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return NewRouter(string(h), false)
}

func post(h http.Handler, path string, form url.Values, hdr map[string]string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "http://site.test"+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://site.test")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func get(h http.Handler, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "http://site.test"+path, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func login(t *testing.T, h http.Handler, ip string) *http.Cookie {
	t.Helper()
	rec := post(h, "/login", url.Values{"password": {testPassword}}, map[string]string{"CF-Connecting-IP": ip}, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("login: got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func postCount(t *testing.T) int {
	t.Helper()
	p, err := store.ListPosts()
	if err != nil {
		t.Fatal(err)
	}
	return len(p)
}

func TestLoggedOutWriteRoutes404(t *testing.T) {
	h := newTestApp(t)
	before := postCount(t)
	if rec := get(h, "/thoughts/new", nil); rec.Code != 404 {
		t.Errorf("GET /thoughts/new = %d", rec.Code)
	}
	rec := post(h, "/thoughts/new", url.Values{"title": {"x"}, "body": {"y"}}, nil, nil)
	if rec.Code != 404 {
		t.Errorf("POST /thoughts/new = %d", rec.Code)
	}
	if postCount(t) != before {
		t.Error("a post was created while logged out")
	}
}

func TestLoginCookieFlagsAndHashedStorage(t *testing.T) {
	h := newTestApp(t)
	c := login(t, h, "1.1.1.1")
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie flags: %+v", c)
	}
	if store.SessionValid(c.Value) == false {
		t.Error("session should be valid")
	}
	// The raw token is not what is stored.
	var n int64
	store.DB().Model(&store.Session{}).Where("token_hash = ?", c.Value).Count(&n)
	if n != 0 {
		t.Error("raw token stored in the database")
	}
}

func TestWrongPasswordAndLockout(t *testing.T) {
	h := newTestApp(t)
	ip := map[string]string{"CF-Connecting-IP": "2.2.2.2"}
	for i := 0; i < maxFailsPerIP; i++ {
		rec := post(h, "/login", url.Values{"password": {"nope-nope-nope"}}, ip, nil)
		if rec.Code != 401 || !strings.Contains(rec.Body.String(), "Incorrect password") {
			t.Fatalf("attempt %d: %d", i, rec.Code)
		}
	}
	// Locked out: even the right password is refused, without a hash check.
	rec := post(h, "/login", url.Values{"password": {testPassword}}, ip, nil)
	if rec.Code != 429 {
		t.Errorf("locked out IP got %d", rec.Code)
	}
	// Another IP is unaffected.
	if c := login(t, h, "3.3.3.3"); c == nil {
		t.Error("other IP should log in")
	}
}

func TestBadCookiesAreLoggedOut(t *testing.T) {
	h := newTestApp(t)
	for _, v := range []string{"", "garbage", strings.Repeat("a", 500)} {
		if rec := get(h, "/thoughts/new", &http.Cookie{Name: sessionCookie, Value: v}); rec.Code != 404 {
			t.Errorf("cookie %q: %d", v[:min(len(v), 10)], rec.Code)
		}
	}
}

func TestLogoutRevokes(t *testing.T) {
	h := newTestApp(t)
	c := login(t, h, "4.4.4.4")
	if rec := get(h, "/thoughts/new", c); rec.Code != 200 {
		t.Fatalf("logged in GET = %d", rec.Code)
	}
	if rec := post(h, "/logout", url.Values{}, nil, c); rec.Code != 303 {
		t.Fatalf("logout = %d", rec.Code)
	}
	if rec := get(h, "/thoughts/new", c); rec.Code != 404 {
		t.Errorf("old cookie still works: %d", rec.Code)
	}
}

func TestOriginCheck(t *testing.T) {
	h := newTestApp(t)
	c := login(t, h, "5.5.5.5")
	form := url.Values{"title": {"t"}, "body": {"b"}}
	cases := map[string]map[string]string{
		"foreign origin":      {"Origin": "http://evil.test"},
		"cross-site fetch":    {"Sec-Fetch-Site": "cross-site"},
		"no origin, no sfs":   {"Origin": "", "Sec-Fetch-Site": ""},
		"origin not matching": {"Origin": "http://site.test.evil.test"},
	}
	before := postCount(t)
	for name, hdr := range cases {
		if rec := post(h, "/thoughts/new", form, hdr, c); rec.Code != 403 {
			t.Errorf("%s: got %d", name, rec.Code)
		}
	}
	if postCount(t) != before {
		t.Error("post created despite failed origin check")
	}
}

func TestCreateThoughtValidation(t *testing.T) {
	h := newTestApp(t)
	c := login(t, h, "6.6.6.6")

	rec := post(h, "/thoughts/new", url.Values{"title": {"Hello"}, "body": {"World"}}, nil, c)
	if rec.Code != 303 || !strings.HasPrefix(rec.Header().Get("Location"), "/thoughts/") {
		t.Fatalf("valid post: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	for name, f := range map[string]url.Values{
		"empty title": {"title": {""}, "body": {"b"}},
		"empty body":  {"title": {"t"}, "body": {" "}},
		"long title":  {"title": {strings.Repeat("a", 201)}, "body": {"b"}},
		"long body":   {"title": {"t"}, "body": {strings.Repeat("a", 20001)}},
	} {
		rec := post(h, "/thoughts/new", f, nil, c)
		if rec.Code != 422 {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	rec = post(h, "/thoughts/new", url.Values{"title": {"keep me"}, "body": {""}}, nil, c)
	if !strings.Contains(rec.Body.String(), "keep me") {
		t.Error("typed text not kept")
	}

	big := url.Values{"title": {"t"}, "body": {strings.Repeat("a", maxFormBytes+10)}}
	if rec := post(h, "/thoughts/new", big, nil, c); rec.Code != 413 {
		t.Errorf("oversized: %d", rec.Code)
	}
}

func TestLoginLinksAndControlsHidden(t *testing.T) {
	h := newTestApp(t)
	for _, p := range []string{"/", "/thoughts", "/projects"} {
		body := get(h, p, nil).Body.String()
		for _, bad := range []string{"/login", "New thought", "Admin view", "Log out"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s shows %q while logged out", p, bad)
			}
		}
	}
	c := login(t, h, "7.7.7.7")
	body := get(h, "/thoughts", c).Body.String()
	for _, want := range []string{"New thought", "Admin view", "Log out"} {
		if !strings.Contains(body, want) {
			t.Errorf("/thoughts missing %q when logged in", want)
		}
	}
}
