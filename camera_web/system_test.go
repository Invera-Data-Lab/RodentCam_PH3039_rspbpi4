package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
