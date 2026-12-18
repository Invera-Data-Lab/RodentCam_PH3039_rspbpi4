package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMonitorURLFollowsHowTheVisitorArrived(t *testing.T) {
	cases := []struct {
		host, proto, want string
	}{
		{"sl-01.tail8d5caf.ts.net", "https", "https://sl-01.tail8d5caf.ts.net:8443/"}, // public Funnel link
		{"sl-01.tail8d5caf.ts.net:443", "https", "https://sl-01.tail8d5caf.ts.net:8443/"},
		{"100.126.83.40", "", "http://100.126.83.40:8080/"},  // tailnet, plain HTTP
		{"192.168.1.11:80", "", "http://192.168.1.11:8080/"}, // LAN
		{"sl-01.local", "", "http://sl-01.local:8080/"},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/monitor", nil)
		r.Host = c.host
		if c.proto != "" {
			r.Header.Set("X-Forwarded-Proto", c.proto)
		}
		if got := monitorURL(r); got != c.want {
			t.Errorf("host %q proto %q: got %q, want %q", c.host, c.proto, got, c.want)
		}
	}
}

func TestHomePageAndShortRoutes(t *testing.T) {
	a, _ := testAuth(t)
	s := &appServer{}
	mux := http.NewServeMux()
	registerAuthRoutes(mux, a)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			s.serveHome(w, r)
		case "/console":
			http.Redirect(w, r, "/diagnosis", http.StatusFound)
		case "/monitor":
			http.Redirect(w, r, monitorURL(r), http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	})
	h := a.wrap(mux)

	// Without a login the home page sends you to the login page and back to "/".
	w := get(h, "/", nil)
	if w.Code != http.StatusFound || !strings.HasPrefix(w.Header().Get("Location"), "/login?next=%2F") {
		t.Fatalf("home without login: got %d %q", w.Code, w.Header().Get("Location"))
	}

	ck := sessionFrom(t, login(h, "admin", "s3cret"))
	w = get(h, "/", ck)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `href="/console"`) || !strings.Contains(body, `href="/monitor"`) {
		t.Fatalf("home with login: got %d, cards missing", w.Code)
	}
	if w := get(h, "/console", ck); w.Code != http.StatusFound || w.Header().Get("Location") != "/diagnosis" {
		t.Fatalf("/console: got %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := get(h, "/monitor", ck); w.Code != http.StatusFound || !strings.HasSuffix(w.Header().Get("Location"), ":8080/") {
		t.Fatalf("/monitor: got %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := get(h, "/nothing-here", ck); w.Code != http.StatusNotFound {
		t.Fatalf("unknown path: want 404, got %d", w.Code)
	}
}
