package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Password protection for the whole console (pages, API and the WebRTC
// stream), using HTTP Basic auth so it works for fetch() and WebRTC requests
// without extra client code. Meant to be used behind HTTPS (e.g. Tailscale
// Funnel); over plain HTTP the password is only base64-encoded.
//
// The password comes from the RODENTCAM_PASSWORD environment variable (set in
// a systemd drop-in, never in the repo). If it is empty, auth is off.
//
// Brute force: after maxFailures wrong passwords within failureWindow, all
// logins are refused for lockoutFor. The lock is global rather than per IP
// because behind Funnel every request arrives from the local tailscaled.

const (
	authUser      = "admin"
	maxFailures   = 5
	failureWindow = 5 * time.Minute
	lockoutFor    = 2 * time.Minute
)

type basicAuth struct {
	wantHash [32]byte
	now      func() time.Time

	mu          sync.Mutex
	failures    []time.Time
	lockedUntil time.Time
}

func newBasicAuth(password string) *basicAuth {
	if password == "" {
		return nil
	}
	return &basicAuth{wantHash: sha256.Sum256([]byte(password)), now: time.Now}
}

// wrap returns next unchanged when a is nil (auth disabled).
func (a *basicAuth) wrap(next http.Handler) http.Handler {
	if a == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if retry, locked := a.lockedFor(); locked {
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			http.Error(w, "too many failed logins, try again later", http.StatusTooManyRequests)
			return
		}
		user, pass, ok := r.BasicAuth()
		if ok && a.check(user, pass) {
			next.ServeHTTP(w, r)
			return
		}
		if ok { // a wrong password was actually tried (not just a first visit)
			a.recordFailure()
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="RodentCam console", charset="UTF-8"`)
		http.Error(w, "login required", http.StatusUnauthorized)
	})
}

func (a *basicAuth) check(user, pass string) bool {
	got := sha256.Sum256([]byte(pass))
	userOK := subtle.ConstantTimeCompare([]byte(user), []byte(authUser)) == 1
	passOK := subtle.ConstantTimeCompare(got[:], a.wantHash[:]) == 1
	return userOK && passOK
}

func (a *basicAuth) lockedFor() (time.Duration, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if d := a.lockedUntil.Sub(a.now()); d > 0 {
		return d, true
	}
	return 0, false
}

func (a *basicAuth) recordFailure() {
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
