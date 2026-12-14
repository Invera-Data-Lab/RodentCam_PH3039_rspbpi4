package camera

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultSettingsValidAndRoundTrip(t *testing.T) {
	cfg := DefaultSettings()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default settings should be valid: %v", err)
	}

	tmp := filepath.Join(t.TempDir(), "settings.json")
	cfg.HDR = true
	cfg.AfMode = "manual"
	cfg.LensPosition = 2.5
	if err := SaveSettings(tmp, cfg); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}

	loaded, err := LoadSettings(tmp)
	if err != nil {
		t.Fatalf("LoadSettings failed: %v", err)
	}
	if !loaded.HDR || loaded.AfMode != "manual" || loaded.LensPosition != 2.5 {
		t.Fatalf("unexpected loaded settings: %+v", loaded)
	}
}

func TestSettingsValidationRejectsOutOfRange(t *testing.T) {
	cfg := DefaultSettings()
	cfg.AfMode = "invalid"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for invalid afMode")
	}

	cfg = DefaultSettings()
	cfg.Brightness = 5.0
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for out-of-range brightness")
	}
}

func TestMediaMTXClientApplyAndStatus(t *testing.T) {
	var lastMethod, lastPath string
	var lastBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod = r.Method
		lastPath = r.URL.Path
		if r.Method == http.MethodPatch {
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.URL.Path == "/v3/paths/get/cam" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ready":         true,
				"readyTime":     "2026-12-15T04:00:00Z",
				"bytesReceived": 123456,
				"readers":       []map[string]string{{"type": "webRTCSession"}},
			})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/cam/whep") {
			w.Header().Set("Location", "/cam/whep/session-123")
			w.Header().Set("Content-Type", "application/sdp")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte("v=0\r\n"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	client := NewMediaMTXClient(srv.URL, srv.URL, "cam", "/tmp/rec/%path")
	cfg := DefaultSettings()
	cfg.HDR = true

	// Enable camera
	if err := client.ApplyConfig(context.Background(), true, cfg); err != nil {
		t.Fatalf("ApplyConfig(on) failed: %v", err)
	}
	if lastMethod != http.MethodPatch || lastPath != "/v3/config/paths/patch/cam" {
		t.Fatalf("unexpected request: %s %s", lastMethod, lastPath)
	}
	if lastBody["source"] != "rpiCamera" || lastBody["rpiCameraHDR"] != true {
		t.Fatalf("unexpected patch payload: %+v", lastBody)
	}

	// Disable camera
	if err := client.ApplyConfig(context.Background(), false, cfg); err != nil {
		t.Fatalf("ApplyConfig(off) failed: %v", err)
	}
	if lastBody["source"] != "publisher" || lastBody["record"] != false {
		t.Fatalf("expected camera off patch, got %+v", lastBody)
	}

	// Check runtime status
	rt := client.GetPathRuntime(context.Background())
	if !rt.Online || !rt.Ready || rt.ReaderCount != 1 {
		t.Fatalf("unexpected runtime: %+v", rt)
	}

	// Check WHEP proxy Location rewrite
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/whep", strings.NewReader("v=0\r\n"))
	req.Header.Set("Content-Type", "application/sdp")
	client.ProxyWHEP(rec, req, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 from WHEP proxy, got %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/api/whep/session-123" {
		t.Fatalf("expected rewritten Location /api/whep/session-123, got %q", loc)
	}
}
