package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Invera-Data-Lab/RodentCam_PH3039_rspbpi4/camera_web/internal/pipeline"
)

func TestConsoleConfigValidation(t *testing.T) {
	good := consoleConfig{SIMNumber: "+94768728494", GSMDevice: "/dev/ttyUSB0", I2CBus: "/dev/i2c-1",
		SHT45Addr: "0x44", PipelineDir: "/opt/Rodent-client", PipelineURL: "http://127.0.0.1:8080"}
	if err := good.validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if err := (consoleConfig{}).validate(); err != nil {
		t.Fatalf("empty config (use flags) rejected: %v", err)
	}
	bad := []consoleConfig{
		{SIMNumber: "call me"},
		{GSMDevice: "/etc/passwd; rm -rf /"},
		{GSMDevice: "ttyUSB0"},
		{SHT45Addr: "68"},
		{SHT45Addr: "0x99"},
		{PipelineURL: "file:///etc/shadow"},
		{PipelineDir: "relative/path"},
	}
	for _, c := range bad {
		if c.validate() == nil {
			t.Errorf("should be rejected: %+v", c)
		}
	}
}

func TestConsoleConfigSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "console.json")
	if c, err := loadConsoleConfig(p); err != nil || c != (consoleConfig{}) {
		t.Fatalf("missing file must give empty config, got %+v %v", c, err)
	}
	want := consoleConfig{SIMNumber: "+94768728494", SHT45Addr: "0x45"}
	if err := saveConsoleConfig(p, want); err != nil {
		t.Fatal(err)
	}
	got, err := loadConsoleConfig(p)
	if err != nil || got.SIMNumber != want.SIMNumber || got.SHT45Addr != want.SHT45Addr {
		t.Fatalf("round trip: got %+v %v", got, err)
	}
}

func TestConsoleConfigPutRejectsBadAndUnknownFields(t *testing.T) {
	restarted := false
	restartSelf = func() { restarted = true }
	s := &appServer{consoleCfgFile: filepath.Join(t.TempDir(), "console.json")}

	for _, body := range []string{`{"gsmDevice":"nope"}`, `{"evil":true}`} {
		w := httptest.NewRecorder()
		s.handleConsoleConfig(w, httptest.NewRequest(http.MethodPut, "/api/console-config", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: want 400, got %d", body, w.Code)
		}
	}
	if restarted {
		t.Fatal("rejected config must not restart the console")
	}

	w := httptest.NewRecorder()
	s.handleConsoleConfig(w, httptest.NewRequest(http.MethodPut, "/api/console-config", strings.NewReader(`{"simNumber":"+94700000000"}`)))
	if w.Code != http.StatusOK || !restarted {
		t.Fatalf("valid config: want 200 + restart, got %d restart=%v", w.Code, restarted)
	}
}

func TestTailFileReturnsLastLines(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log")
	if err := os.WriteFile(p, []byte("1\n2\n3\n4\n5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := tailFile(p, 2)
	if err != nil || strings.Join(got, ",") != "4,5" {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestLogsRejectUnknownSource(t *testing.T) {
	s := &appServer{}
	for _, src := range []string{"", "sshd", "../../etc/shadow", "-f"} {
		w := httptest.NewRecorder()
		s.handleLogs(w, httptest.NewRequest(http.MethodGet, "/api/logs?source="+src, nil))
		if w.Code != http.StatusBadRequest {
			t.Errorf("source %q: want 400, got %d", src, w.Code)
		}
	}
}

func TestModeSwitchValidation(t *testing.T) {
	s := &appServer{}
	for _, body := range []string{`{"mode":"rm -rf"}`, `{"mode":"monitoring"}`, `not json`} {
		w := httptest.NewRecorder()
		s.handleMode(w, httptest.NewRequest(http.MethodPost, "/api/mode", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d", body, w.Code)
		}
	}
}

func TestPipelineCaptureRouteRejectsTraversal(t *testing.T) {
	s := &appServer{pipe: pipeline.New(t.TempDir(), "")}
	for _, path := range []string{
		"/api/pipeline/captures/outbox/..%2F..%2Fconfig%2Fwebui.env",
		"/api/pipeline/captures/config/webui.env",
		"/api/pipeline/captures/outbox",
	} {
		w := httptest.NewRecorder()
		s.handlePipelineCapture(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code == http.StatusOK {
			t.Errorf("%s must not be served", path)
		}
	}
}

func TestRequestModeWaitsForMatchingResult(t *testing.T) {
	dir := t.TempDir()
	modeRequestFile = filepath.Join(dir, "mode-request")
	modeResultFile = filepath.Join(dir, "mode-result")
	modeWait = 5 * time.Second

	// Fake root helper: wait for the request, answer with an old id first,
	// then with the right one.
	go func() {
		for i := 0; i < 100; i++ {
			b, err := os.ReadFile(modeRequestFile)
			if err == nil {
				f := strings.Fields(string(b))
				_ = os.WriteFile(modeResultFile, []byte("ok stale\nold output\n"), 0o644)
				time.Sleep(200 * time.Millisecond)
				_ = os.WriteFile(modeResultFile, []byte("ok "+f[1]+"\nSwitched to "+f[0]+"\n"), 0o644)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	out, err := requestMode(context.Background(), "demo")
	if err != nil || !strings.Contains(out, "Switched to demo") {
		t.Fatalf("got %q, %v", out, err)
	}
}

func TestRequestModeReportsHelperError(t *testing.T) {
	dir := t.TempDir()
	modeRequestFile = filepath.Join(dir, "mode-request")
	modeResultFile = filepath.Join(dir, "mode-result")
	modeWait = 5 * time.Second
	go func() {
		for i := 0; i < 100; i++ {
			if b, err := os.ReadFile(modeRequestFile); err == nil {
				id := strings.Fields(string(b))[1]
				_ = os.WriteFile(modeResultFile, []byte("error "+id+"\nunit failed\n"), 0o644)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	if _, err := requestMode(context.Background(), "monitoring"); err == nil || !strings.Contains(err.Error(), "unit failed") {
		t.Fatalf("want helper error, got %v", err)
	}
}

func TestRequestModeTimesOutWithoutHelper(t *testing.T) {
	dir := t.TempDir()
	modeRequestFile = filepath.Join(dir, "mode-request")
	modeResultFile = filepath.Join(dir, "mode-result")
	modeWait = 1 * time.Second
	if _, err := requestMode(context.Background(), "demo"); err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Fatalf("want timeout error, got %v", err)
	}
}

func TestReadUpdateInfo(t *testing.T) {
	dir := t.TempDir()
	versionFile = filepath.Join(dir, "version")
	updateStatusFile = filepath.Join(dir, "update-status.json")

	if u := readUpdateInfo(context.Background()); u.Installed != "none" || u.Status != nil {
		t.Fatalf("nothing installed yet: %+v", u)
	}
	_ = os.WriteFile(versionFile, []byte("abc123\n"), 0o644)
	_ = os.WriteFile(updateStatusFile, []byte(`{"result":"up-to-date","latest":"abc123","critical":false}`), 0o644)
	u := readUpdateInfo(context.Background())
	if u.Installed != "abc123" || !strings.Contains(string(u.Status), "up-to-date") || !u.Configured {
		t.Fatalf("got %+v", u)
	}
	_ = os.WriteFile(updateStatusFile, []byte(`not json`), 0o644)
	if u := readUpdateInfo(context.Background()); u.Status != nil {
		t.Fatal("invalid status JSON must be ignored")
	}
}

func TestPipelinePreviewEndpoint(t *testing.T) {
	dir := t.TempDir()
	pc := pipeline.New(dir, "")
	pc.PreviewPath = filepath.Join(dir, "preview.jpg")
	s := &appServer{pipe: pc}

	w := httptest.NewRecorder()
	s.handlePipelinePreview(w, httptest.NewRequest(http.MethodGet, "/api/pipeline/preview.jpg", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("no frame yet: want 404, got %d", w.Code)
	}

	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'}
	if err := os.WriteFile(pc.PreviewPath, jpeg, 0o644); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	s.handlePipelinePreview(w, httptest.NewRequest(http.MethodGet, "/api/pipeline/preview.jpg", nil))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/jpeg" ||
		w.Header().Get("Cache-Control") != "no-store" || w.Body.Len() != len(jpeg) {
		t.Fatalf("fresh frame: got %d %q %q len=%d", w.Code, w.Header().Get("Content-Type"), w.Header().Get("Cache-Control"), w.Body.Len())
	}

	w = httptest.NewRecorder()
	s.handlePipelinePreview(w, httptest.NewRequest(http.MethodPost, "/api/pipeline/preview.jpg", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: want 405, got %d", w.Code)
	}
}
