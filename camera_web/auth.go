package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Login for the console: a login page, a logout button and a session cookie
// holding a JWT (HS256, standard header.payload.signature format).
//
//   - Enabled when RODENTCAM_PASSWORD is set (systemd drop-in, never in the
//     repo); username from RODENTCAM_USER, default "admin". Unset = open
//     console, as before.
//   - The signing key is random, stored in <data-dir>/session.key (0600), so
//     sessions survive a restart. Deleting that file logs everyone out.
//   - Cookie: HttpOnly, SameSite=Strict, Secure when served over HTTPS
//     (Tailscale Funnel sets X-Forwarded-Proto), 12 h lifetime.
//   - Logout clears the cookie and revokes the token's ID until it expires.
//   - Brute force: 5 wrong passwords within 5 min lock all logins for
//     2 min (global: behind Funnel every request comes from local tailscaled).

const (
	sessionCookie = "rodentcam_session"
	sessionTTL    = 12 * time.Hour
	maxFailures   = 5
	failureWindow = 5 * time.Minute
	lockoutFor    = 2 * time.Minute
)

type jwtClaims struct {
	Sub string `json:"sub"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
	Jti string `json:"jti"`
}

type sessionAuth struct {
	user     string
	passHash [32]byte
	key      []byte
	now      func() time.Time

	mu          sync.Mutex
	failures    []time.Time
	lockedUntil time.Time
	revoked     map[string]int64 // jti -> exp (unix)
}

// newSessionAuth returns nil (auth disabled) when password is empty.
func newSessionAuth(user, password, dataDir string) (*sessionAuth, error) {
	if password == "" {
		return nil, nil
	}
	if user == "" {
		user = "admin"
	}
	key, err := loadOrCreateKey(filepath.Join(dataDir, "session.key"))
	if err != nil {
		return nil, err
	}
	return &sessionAuth{
		user:     user,
		passHash: sha256.Sum256([]byte(password)),
		key:      key,
		now:      time.Now,
		revoked:  map[string]int64{},
	}, nil
}

func loadOrCreateKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil {
		if k, err := hex.DecodeString(strings.TrimSpace(string(b))); err == nil && len(k) >= 32 {
			return k, nil
		}
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(k)), 0o600); err != nil {
		return nil, fmt.Errorf("write session key: %w", err)
	}
	return k, nil
}

// ---- JWT ----------------------------------------------------------------

var b64 = base64.RawURLEncoding

const jwtHeader = `{"alg":"HS256","typ":"JWT"}`

func (a *sessionAuth) sign(c jwtClaims) (string, error) {
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	unsigned := b64.EncodeToString([]byte(jwtHeader)) + "." + b64.EncodeToString(payload)
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte(unsigned))
	return unsigned + "." + b64.EncodeToString(mac.Sum(nil)), nil
}

func (a *sessionAuth) verify(token string) (jwtClaims, error) {
	var c jwtClaims
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return c, errors.New("malformed token")
	}
	hdr, err := b64.DecodeString(parts[0])
	if err != nil || string(hdr) != jwtHeader { // only accept our exact HS256 header
		return c, errors.New("bad header")
	}
	sig, err := b64.DecodeString(parts[2])
	if err != nil {
		return c, errors.New("bad signature encoding")
	}
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return c, errors.New("bad signature")
	}
	payload, err := b64.DecodeString(parts[1])
	if err != nil || json.Unmarshal(payload, &c) != nil {
		return c, errors.New("bad payload")
	}
	now := a.now().Unix()
	if c.Exp <= now {
		return c, errors.New("expired")
	}
	if c.Sub != a.user {
		return c, errors.New("unknown subject")
	}
	a.mu.Lock()
	_, isRevoked := a.revoked[c.Jti]
	a.mu.Unlock()
	if isRevoked {
		return c, errors.New("revoked")
	}
	return c, nil
}

func newJTI() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---- password check & brute force --------------------------------------

func (a *sessionAuth) checkCredentials(user, pass string) bool {
	got := sha256.Sum256([]byte(pass))
	userOK := subtle.ConstantTimeCompare([]byte(user), []byte(a.user)) == 1
	passOK := subtle.ConstantTimeCompare(got[:], a.passHash[:]) == 1
	return userOK && passOK
}

func (a *sessionAuth) lockedFor() (time.Duration, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if d := a.lockedUntil.Sub(a.now()); d > 0 {
		return d, true
	}
	return 0, false
}

func (a *sessionAuth) recordFailure() {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	kept := a.failures[:0]
	for _, t := range a.failures {
		if now.Sub(t) < failureWindow {
			kept = append(kept, t)
		}
	}
	a.failures = append(kept, now)
	if len(a.failures) >= maxFailures {
		a.lockedUntil = now.Add(lockoutFor)
		a.failures = a.failures[:0]
	}
}

func (a *sessionAuth) revoke(c jwtClaims) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now().Unix()
	for id, exp := range a.revoked { // drop entries that expired anyway
		if exp <= now {
			delete(a.revoked, id)
		}
	}
	a.revoked[c.Jti] = c.Exp
}

// ---- HTTP ---------------------------------------------------------------

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (a *sessionAuth) setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
}

func (a *sessionAuth) currentClaims(r *http.Request) (jwtClaims, bool) {
	ck, err := r.Cookie(sessionCookie)
	if err != nil {
		return jwtClaims{}, false
	}
	c, err := a.verify(ck.Value)
	return c, err == nil
}

// handleLogin: POST {"username","password"} -> sets the session cookie.
func (a *sessionAuth) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if retry, locked := a.lockedFor(); locked {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		writeJSONError(w, http.StatusTooManyRequests,
			fmt.Sprintf("Too many failed logins. Try again in %d s.", int(retry.Seconds())+1))
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if !a.checkCredentials(body.Username, body.Password) {
		a.recordFailure()
		writeJSONError(w, http.StatusUnauthorized, "Wrong username or password.")
		return
	}
	now := a.now()
	token, err := a.sign(jwtClaims{Sub: a.user, Iat: now.Unix(), Exp: now.Add(sessionTTL).Unix(), Jti: newJTI()})
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not create session")
		return
	}
	a.setCookie(w, r, token, int(sessionTTL.Seconds()))
	writeJSON(w, http.StatusOK, map[string]any{"user": a.user, "expiresAt": now.Add(sessionTTL).Format(time.RFC3339)})
}

// handleLogout: revokes the current token and clears the cookie.
func (a *sessionAuth) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if c, ok := a.currentClaims(r); ok {
		a.revoke(c)
	}
	a.setCookie(w, r, "", -1)
	writeJSON(w, http.StatusOK, map[string]bool{"loggedOut": true})
}

// handleMe reports the logged-in user (used by the page header).
func (a *sessionAuth) handleMe(w http.ResponseWriter, r *http.Request) {
	c, ok := a.currentClaims(r)
	if !ok {
		writeJSONError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": c.Sub, "expiresAt": time.Unix(c.Exp, 0).Format(time.RFC3339)})
}

// Paths reachable without a session.
func isPublicPath(p string) bool {
	return p == "/login" || p == "/api/login" || p == "/api/logout"
}

// wrap protects next. Pages redirect to /login; API calls get 401 JSON.
// With a nil *sessionAuth it returns next unchanged (auth disabled).
func (a *sessionAuth) wrap(next http.Handler) http.Handler {
	if a == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if _, ok := a.currentClaims(r); ok {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSONError(w, http.StatusUnauthorized, "login required")
			return
		}
		target := "/login?next=" + url.QueryEscape(r.URL.RequestURI())
		http.Redirect(w, r, target, http.StatusFound)
	})
}

// safeNext keeps redirects after login on this site.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, "\\") {
		return "/diagnosis"
	}
	return next
}
