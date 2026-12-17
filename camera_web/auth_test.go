package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// testAuth builds a sessionAuth with a fixed clock and a temp key file.
func testAuth(t *testing.T) (*sessionAuth, *time.Time) {
	t.Helper()
	a, err := newSessionAuth("admin", "s3cret", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	return a, &now
}

func testMux(a *sessionAuth) http.Handler {
	mux := http.NewServeMux()
	registerAuthRoutes(mux, a)
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }
	mux.HandleFunc("/diagnosis", ok)
	mux.HandleFunc("/api/status", ok)
	return a.wrap(mux)
}

func login(h http.Handler, user, pass string) *httptest.ResponseRecorder {
	body := `{"username":"` + user + `","password":"` + pass + `"}`
	r := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func get(h http.Handler, path string, ck *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if ck != nil {
		r.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func sessionFrom(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			return c
		}
	}
	t.Fatalf("no session cookie set (status %d, body %s)", w.Code, w.Body.String())
	return nil
}

func TestAuthDisabledWhenNoPassword(t *testing.T) {
	a, err := newSessionAuth("admin", "", t.TempDir())
	if err != nil || a != nil {
		t.Fatalf("empty password must disable auth, got %v, %v", a, err)
	}
	if got := get(testMux(nil), "/api/status", nil).Code; got != http.StatusOK {
		t.Fatalf("auth disabled: want 200, got %d", got)
	}
}

func TestUnauthenticatedPageRedirectsAndAPIGets401(t *testing.T) {
	a, _ := testAuth(t)
	h := testMux(a)

	w := get(h, "/diagnosis", nil)
	if w.Code != http.StatusFound || !strings.HasPrefix(w.Header().Get("Location"), "/login?next=%2Fdiagnosis") {
		t.Fatalf("page: want 302 to /login?next=/diagnosis, got %d %q", w.Code, w.Header().Get("Location"))
	}
	if got := get(h, "/api/status", nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("api: want 401, got %d", got)
	}
	if got := get(h, "/login", nil).Code; got != http.StatusOK {
		t.Fatalf("login page must be public, got %d", got)
	}
}

func TestLoginIssuesWorkingSessionCookie(t *testing.T) {
	a, _ := testAuth(t)
	h := testMux(a)

	if got := login(h, "admin", "wrong").Code; got != http.StatusUnauthorized {
		t.Fatalf("wrong password: want 401, got %d", got)
	}
	ck := sessionFrom(t, login(h, "admin", "s3cret"))
	if !ck.HttpOnly || ck.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie must be HttpOnly + SameSite=Strict: %+v", ck)
	}
	if parts := strings.Split(ck.Value, "."); len(parts) != 3 {
		t.Fatalf("token is not a JWT (header.payload.signature): %q", ck.Value)
	}
	if got := get(h, "/api/status", ck).Code; got != http.StatusOK {
		t.Fatalf("api with session: want 200, got %d", got)
	}
	if got := get(h, "/diagnosis", ck).Code; got != http.StatusOK {
		t.Fatalf("page with session: want 200, got %d", got)
	}
}

func TestTamperedAndExpiredTokensRejected(t *testing.T) {
	a, now := testAuth(t)
	h := testMux(a)
	ck := sessionFrom(t, login(h, "admin", "s3cret"))

	parts := strings.Split(ck.Value, ".")
	forged, _ := a.sign(jwtClaims{Sub: "admin", Exp: now.Add(time.Hour).Unix(), Jti: "x"})
	fparts := strings.Split(forged, ".")
	tampered := &http.Cookie{Name: sessionCookie, Value: parts[0] + "." + fparts[1] + "." + parts[2]}
	if got := get(h, "/api/status", tampered).Code; got != http.StatusUnauthorized {
		t.Fatalf("payload swapped under old signature: want 401, got %d", got)
	}

	other, _ := newSessionAuth("admin", "s3cret", t.TempDir()) // different key
	otherTok, _ := other.sign(jwtClaims{Sub: "admin", Exp: now.Add(time.Hour).Unix(), Jti: "y"})
	if got := get(h, "/api/status", &http.Cookie{Name: sessionCookie, Value: otherTok}).Code; got != http.StatusUnauthorized {
		t.Fatalf("token signed with another key: want 401, got %d", got)
	}

	*now = now.Add(sessionTTL + time.Second)
	if got := get(h, "/api/status", ck).Code; got != http.StatusUnauthorized {
		t.Fatalf("expired token: want 401, got %d", got)
	}
}

func TestLogoutRevokesToken(t *testing.T) {
	a, _ := testAuth(t)
	h := testMux(a)
	ck := sessionFrom(t, login(h, "admin", "s3cret"))

	r := httptest.NewRequest(http.MethodPost, "/api/logout", nil)
	r.AddCookie(ck)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("logout: want 200, got %d", w.Code)
	}
	// Even if a copy of the old cookie is replayed, it must no longer work.
	if got := get(h, "/api/status", ck).Code; got != http.StatusUnauthorized {
		t.Fatalf("token after logout: want 401, got %d", got)
	}
}

func TestLoginLockoutAfterRepeatedFailures(t *testing.T) {
	a, now := testAuth(t)
	h := testMux(a)
	for i := 0; i < maxFailures; i++ {
		login(h, "admin", "bad")
	}
	if got := login(h, "admin", "s3cret").Code; got != http.StatusTooManyRequests {
		t.Fatalf("locked: want 429 even with the right password, got %d", got)
	}
	*now = now.Add(lockoutFor + time.Second)
	if got := login(h, "admin", "s3cret").Code; got != http.StatusOK {
		t.Fatalf("after lockout: want 200, got %d", got)
	}
}

func TestSessionKeyPersistsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	a1, _ := newSessionAuth("admin", "s3cret", dir)
	tok, _ := a1.sign(jwtClaims{Sub: "admin", Exp: time.Now().Add(time.Hour).Unix(), Jti: "z"})
	a2, _ := newSessionAuth("admin", "s3cret", dir) // "restart"
	if _, err := a2.verify(tok); err != nil {
		t.Fatalf("session must survive restart: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, "session.key"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("session.key must exist with mode 600: %v %v", info, err)
	}
}

func TestSafeNextStaysOnSite(t *testing.T) {
	for in, want := range map[string]string{
		"/diagnosis":           "/diagnosis",
		"/diagnosis?x=1":       "/diagnosis?x=1",
		"https://evil.example": "/diagnosis",
		"//evil.example":       "/diagnosis",
		"/\\evil.example":      "/diagnosis",
		"":                     "/diagnosis",
	} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}
