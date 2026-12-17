package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
}

func doReq(h http.Handler, user, pass string, withAuth bool) int {
	r := httptest.NewRequest(http.MethodGet, "/diagnosis", nil)
	if withAuth {
		r.SetBasicAuth(user, pass)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func TestAuthDisabledWhenNoPassword(t *testing.T) {
	h := newBasicAuth("").wrap(okHandler())
	if got := doReq(h, "", "", false); got != http.StatusOK {
		t.Fatalf("no password configured: want 200, got %d", got)
	}
}

func TestAuthAcceptsRightPasswordRejectsWrong(t *testing.T) {
	h := newBasicAuth("s3cret").wrap(okHandler())
	if got := doReq(h, "", "", false); got != http.StatusUnauthorized {
		t.Fatalf("no credentials: want 401, got %d", got)
	}
	if got := doReq(h, "admin", "wrong", true); got != http.StatusUnauthorized {
		t.Fatalf("wrong password: want 401, got %d", got)
	}
	if got := doReq(h, "someone", "s3cret", true); got != http.StatusUnauthorized {
		t.Fatalf("wrong user: want 401, got %d", got)
	}
	if got := doReq(h, "admin", "s3cret", true); got != http.StatusOK {
		t.Fatalf("right password: want 200, got %d", got)
	}
}

func TestAuthLocksOutAfterRepeatedFailures(t *testing.T) {
	a := newBasicAuth("s3cret")
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	h := a.wrap(okHandler())

	// First visits without credentials must not count as failures.
	for i := 0; i < 10; i++ {
		doReq(h, "", "", false)
	}
	if got := doReq(h, "admin", "s3cret", true); got != http.StatusOK {
		t.Fatalf("plain visits must not lock out: got %d", got)
	}

	for i := 0; i < maxFailures; i++ {
		doReq(h, "admin", "bad", true)
	}
	if got := doReq(h, "admin", "s3cret", true); got != http.StatusTooManyRequests {
		t.Fatalf("after %d failures even the right password must be refused: got %d", maxFailures, got)
	}

	now = now.Add(lockoutFor + time.Second)
	if got := doReq(h, "admin", "s3cret", true); got != http.StatusOK {
		t.Fatalf("after the lockout the right password must work again: got %d", got)
	}
}
