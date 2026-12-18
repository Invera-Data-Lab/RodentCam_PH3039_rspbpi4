package pipeline

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeInstall creates a minimal Rodent-client layout.
func fakeInstall(t *testing.T, webuiEnv string) string {
	t.Helper()
	base := t.TempDir()
	for _, d := range []string{"pi-client", "config", "data/outbox", "data/uploaded", "data/failed"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	must(t, os.WriteFile(filepath.Join(base, "pi-client", "recorder.py"), []byte("#"), 0o644))
	must(t, os.WriteFile(filepath.Join(base, "config", "webui.env"), []byte(webuiEnv), 0o640))
	return base
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestStatusReadsDashboardWithItsLogin(t *testing.T) {
	var gotUser, gotPass string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPass, _ = r.BasicAuth()
		if r.URL.Path != "/api/status" || gotPass != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"outbox":{"count":2},"gsm":{"signal":17}}`))
	}))
	defer srv.Close()

	base := fakeInstall(t, "WEBUI_USERNAME=admin\nWEBUI_PASSWORD=pw\nWEBUI_PORT=8080\n")
	c := New(base, srv.URL)
	c.serviceActive = func(name string) bool { return name == RecorderService }

	st := c.Status(context.Background())
	if !st.Installed || !st.RecorderActive || st.UploaderActive {
		t.Fatalf("unexpected flags: %+v", st)
	}
	if gotUser != "admin" || gotPass != "pw" {
		t.Fatalf("dashboard login not used: %q/%q", gotUser, gotPass)
	}
	var w struct {
		GSM struct{ Signal int } `json:"gsm"`
	}
	if err := json.Unmarshal(st.WebUI, &w); err != nil || w.GSM.Signal != 17 {
		t.Fatalf("dashboard status not passed through: %s (%v)", st.WebUI, err)
	}
}

func TestStatusReportsDashboardErrors(t *testing.T) {
	base := fakeInstall(t, "WEBUI_PASSWORD=wrong\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := New(base, srv.URL)
	c.serviceActive = func(string) bool { return false }
	if st := c.Status(context.Background()); st.WebUIError == "" || st.WebUI != nil {
		t.Fatalf("expected a dashboard error, got %+v", st)
	}
}

func TestNotInstalled(t *testing.T) {
	c := New(t.TempDir(), "http://127.0.0.1:1")
	c.serviceActive = func(string) bool { t.Fatal("must not query services"); return false }
	if st := c.Status(context.Background()); st.Installed {
		t.Fatalf("empty dir must not count as installed")
	}
}

func TestModemBusyFollowsUploader(t *testing.T) {
	c := New(t.TempDir(), "")
	active := false
	c.serviceActive = func(name string) bool { return name == UploaderService && active }
	if busy, _ := c.ModemBusy(); busy {
		t.Fatal("uploader stopped: modem must be free")
	}
	active = true
	if busy, reason := c.ModemBusy(); !busy || reason == "" {
		t.Fatal("uploader running: modem must be busy with a reason")
	}
}

func TestRecentListsNewestImagesWithSidecars(t *testing.T) {
	base := fakeInstall(t, "")
	write := func(rel string, age time.Duration, body string) {
		p := filepath.Join(base, "data", rel)
		must(t, os.WriteFile(p, []byte(body), 0o644))
		ts := time.Now().Add(-age)
		must(t, os.Chtimes(p, ts, ts))
	}
	write("uploaded/image_old.jpg", 3*time.Hour, "x")
	write("outbox/image_new.png", time.Minute, "x")
	write("outbox/image_new.json", time.Minute, `{"motion_score":0.2}`)
	write("outbox/notes.txt", 0, "ignore me")

	got := New(base, "").Recent(10)
	if len(got) != 2 {
		t.Fatalf("want 2 images, got %d: %+v", len(got), got)
	}
	if got[0].Name != "image_new.png" || got[0].Queue != "outbox" || got[0].Sidecar == nil {
		t.Fatalf("newest first with sidecar expected, got %+v", got[0])
	}
	if got[1].Name != "image_old.jpg" || got[1].Queue != "uploaded" {
		t.Fatalf("second should be the uploaded one, got %+v", got[1])
	}
	if one := New(base, "").Recent(1); len(one) != 1 {
		t.Fatalf("limit not applied")
	}
}

func TestImagePathRejectsTraversal(t *testing.T) {
	c := New("/opt/Rodent-client", "")
	if _, err := c.ImagePath("outbox", "image_1.jpg"); err != nil {
		t.Fatalf("valid name rejected: %v", err)
	}
	for _, tc := range [][2]string{
		{"outbox", "../config/webui.env"},
		{"outbox", "sub/x.jpg"},
		{"outbox", "client.json"},
		{"outbox", ".hidden.jpg"},
		{"config", "x.jpg"},
		{"../config", "x.jpg"},
	} {
		if _, err := c.ImagePath(tc[0], tc[1]); err == nil {
			t.Errorf("ImagePath(%q, %q) should be rejected", tc[0], tc[1])
		}
	}
}

func TestFreshPreviewOnlyWhenRecent(t *testing.T) {
	dir := t.TempDir()
	c := New(dir, "")
	c.PreviewPath = filepath.Join(dir, "preview.jpg")
	c.PreviewMaxAge = 5 * time.Second

	if _, ok := c.FreshPreview(); ok {
		t.Fatal("no file: no preview")
	}
	must(t, os.WriteFile(c.PreviewPath, []byte("\xff\xd8\xff"), 0o644))
	if p, ok := c.FreshPreview(); !ok || p != c.PreviewPath {
		t.Fatal("a just-written preview must count as live")
	}
	old := time.Now().Add(-time.Minute)
	must(t, os.Chtimes(c.PreviewPath, old, old))
	if _, ok := c.FreshPreview(); ok {
		t.Fatal("a stale preview (recorder stopped) must not be shown as live")
	}
	c.PreviewPath = ""
	if _, ok := c.FreshPreview(); ok {
		t.Fatal("empty path disables the preview")
	}
}
