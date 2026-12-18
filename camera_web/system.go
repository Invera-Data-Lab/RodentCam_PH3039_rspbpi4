package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Invera-Data-Lab/RodentCam_PH3039_rspbpi4/camera_web/internal/pipeline"
)

// System tab: Dashboard (both systems at a glance), Logs and Config, plus the
// switch between demo mode (this console owns camera + modem) and monitoring
// mode (Rodent-client owns them; this console only reads its status).

// modeFile is written by /usr/local/bin/rodentcam-mode.
const modeFile = "/etc/rodentcam/mode"

// Mode switch requests: the console has no root rights (its unit keeps only
// CAP_NET_BIND_SERVICE), so it writes the wanted mode to modeRequestFile. The
// root-run rodentcam-mode-request.path/.service units watch that file, run
// /usr/local/bin/rodentcam-mode and write the outcome to modeResultFile.
var (
	modeRequestFile = "/var/lib/rodentcam/mode-request"
	modeResultFile  = "/var/lib/rodentcam/mode-result"
	modeWait        = 90 * time.Second
)

// Services shown on the dashboard and selectable in Logs.
var systemUnits = []struct{ Unit, Label, Group string }{
	{"rodentcam-web", "Diagnosis console", "console"},
	{"mediamtx", "Camera stream (MediaMTX)", "console"},
	{"caddy", "HTTPS proxy (Caddy)", "console"},
	{pipeline.RecorderService, "Rodent-client recorder", "pipeline"},
	{pipeline.UploaderService, "Rodent-client uploader", "pipeline"},
	{"monitoring-pipeline-webui", "Rodent-client dashboard", "pipeline"},
	{"tailscaled", "Tailscale", "system"},
}

func knownUnit(u string) bool {
	for _, s := range systemUnits {
		if s.Unit == u {
			return true
		}
	}
	return false
}

func readMode() string {
	b, err := os.ReadFile(modeFile)
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(b))
}

func unitState(ctx context.Context, verb, unit string) string {
	out, _ := exec.CommandContext(ctx, "systemctl", verb, unit).Output()
	s := strings.TrimSpace(string(out))
	if s == "" {
		return "unknown"
	}
	return s
}

type unitStatus struct {
	Unit    string `json:"unit"`
	Label   string `json:"label"`
	Group   string `json:"group"`
	Active  string `json:"active"`
	Enabled string `json:"enabled"`
}

func tailscaleIP(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "tailscale", "ip", "-4").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
}

// GET /api/system
func (s *appServer) handleSystem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	units := make([]unitStatus, 0, len(systemUnits))
	for _, u := range systemUnits {
		units = append(units, unitStatus{
			Unit: u.Unit, Label: u.Label, Group: u.Group,
			Active: unitState(ctx, "is-active", u.Unit), Enabled: unitState(ctx, "is-enabled", u.Unit),
		})
	}
	host, _ := os.Hostname()
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":        readMode(),
		"hostname":    host,
		"tailscaleIp": tailscaleIP(ctx),
		"units":       units,
		"pipeline":    s.pipe.Status(ctx),
		"captures":    s.pipe.Recent(12),
		"update":      readUpdateInfo(ctx),
		"camera":      map[string]any{"inUseByPipeline": s.pipe.RecorderActive()},
		"modem":       map[string]any{"inUseByPipeline": s.pipe.UploaderActive()},
	})
}

// GET /api/pipeline/captures/{queue}/{name}
func (s *appServer) handlePipelineCapture(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/pipeline/captures/")
	queue, name, ok := strings.Cut(rest, "/")
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	p, err := s.pipe.ImagePath(queue, name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeFile(w, r, p)
}

// GET /api/logs?source=<unit|pipeline-log>&n=100
const pipelineLogPath = "/var/log/monitoring-pipeline.log"

func (s *appServer) handleLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	source := r.URL.Query().Get("source")
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	if n <= 0 || n > 2000 {
		n = 100
	}
	var lines []string
	var err error
	switch {
	case source == "pipeline-log":
		lines, err = tailFile(pipelineLogPath, n)
	case knownUnit(source):
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		out, cerr := exec.CommandContext(ctx, "journalctl", "-u", source, "-n", strconv.Itoa(n),
			"--no-pager", "-o", "short-iso").Output()
		err = cerr
		lines = strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	default:
		writeJSONError(w, http.StatusBadRequest, "unknown log source")
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not read log: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"source": source, "lines": lines})
}

// tailFile returns the last n lines of path.
func tailFile(path string, n int) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ring := make([]string, 0, n)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		if len(ring) == n {
			ring = ring[1:]
		}
		ring = append(ring, sc.Text())
	}
	return ring, sc.Err()
}

// POST /api/mode {"mode":"demo"|"monitoring","confirm":true}
func (s *appServer) handleMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Mode    string `json:"mode"`
		Confirm bool   `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if req.Mode != "demo" && req.Mode != "monitoring" {
		writeJSONError(w, http.StatusBadRequest, "mode must be demo or monitoring")
		return
	}
	if req.Mode == "monitoring" && !req.Confirm {
		writeJSONError(w, http.StatusBadRequest, "monitoring mode uploads to the project server; confirm first")
		return
	}
	if req.Mode == "demo" {
		// Give the camera back to MediaMTX only after Rodent-client released it.
		s.mu.Lock()
		s.cameraOn = true
		s.mu.Unlock()
	}
	out, err := requestMode(r.Context(), req.Mode)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.Mode == "demo" {
		go s.initialSync()
	}
	writeJSON(w, http.StatusOK, map[string]any{"mode": readMode(), "output": out})
}

// requestMode asks the root helper to switch and waits for its result.
func requestMode(ctx context.Context, mode string) (string, error) {
	id := strconv.FormatInt(time.Now().UnixNano(), 36)
	_ = os.Remove(modeResultFile)
	tmp := modeRequestFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(mode+" "+id+"\n"), 0o644); err != nil {
		return "", fmt.Errorf("cannot write mode request: %w", err)
	}
	if err := os.Rename(tmp, modeRequestFile); err != nil {
		return "", fmt.Errorf("cannot write mode request: %w", err)
	}
	deadline := time.Now().Add(modeWait)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		b, err := os.ReadFile(modeResultFile)
		if err != nil {
			continue
		}
		status, rest, _ := strings.Cut(string(b), "\n")
		fields := strings.Fields(status)
		if len(fields) < 2 || fields[1] != id {
			continue // result of an older request
		}
		if fields[0] != "ok" {
			return "", fmt.Errorf("switch failed: %s", strings.TrimSpace(rest))
		}
		return rest, nil
	}
	return "", fmt.Errorf("no answer from the mode switch helper within %s (is rodentcam-mode-request.path installed and active?)", modeWait)
}

// ---- Console config (Config sub-tab) ------------------------------------

// consoleConfig holds console options editable from the UI. Empty fields fall
// back to the command-line flags. Saved to <data-dir>/console.json; the
// console restarts itself (systemd Restart=always) to apply them.
type consoleConfig struct {
	SIMNumber    string `json:"simNumber"`
	GSMDevice    string `json:"gsmDevice"`
	I2CBus       string `json:"i2cBus"`
	SHT45Addr    string `json:"sht45Addr"` // hex, e.g. 0x44
	PipelineDir  string `json:"pipelineDir"`
	PipelineURL  string `json:"pipelineUrl"`
	CameraAutoOn *bool  `json:"cameraAutoOn,omitempty"`
}

var (
	phoneRe  = regexp.MustCompile(`^\+?[0-9]{7,15}$`)
	devRe    = regexp.MustCompile(`^/dev/[A-Za-z0-9._/-]+$`)
	hexRe    = regexp.MustCompile(`^0x[0-7][0-9a-fA-F]$`)
	urlRe    = regexp.MustCompile(`^https?://[A-Za-z0-9.:\[\]-]+(/.*)?$`)
	absDirRe = regexp.MustCompile(`^/[A-Za-z0-9._/-]+$`)
)

func (c consoleConfig) validate() error {
	switch {
	case c.SIMNumber != "" && !phoneRe.MatchString(c.SIMNumber):
		return errors.New("SIM number must be digits, optionally starting with +")
	case c.GSMDevice != "" && !devRe.MatchString(c.GSMDevice):
		return errors.New("modem device must look like /dev/ttyUSB0")
	case c.I2CBus != "" && !devRe.MatchString(c.I2CBus):
		return errors.New("I2C bus must look like /dev/i2c-1")
	case c.SHT45Addr != "" && !hexRe.MatchString(c.SHT45Addr):
		return errors.New("SHT45 address must be hex like 0x44")
	case c.PipelineURL != "" && !urlRe.MatchString(c.PipelineURL):
		return errors.New("Rodent-client dashboard URL must be http(s)://host:port")
	case c.PipelineDir != "" && !absDirRe.MatchString(c.PipelineDir):
		return errors.New("Rodent-client folder must be an absolute path")
	}
	return nil
}

func loadConsoleConfig(path string) (consoleConfig, error) {
	var c consoleConfig
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	return c, c.validate()
}

func saveConsoleConfig(path string, c consoleConfig) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// restartSelf exits after the response is sent; systemd restarts the service
// and the new config is read at startup.
var restartSelf = func() {
	go func() {
		time.Sleep(700 * time.Millisecond)
		log.Printf("config saved: restarting to apply")
		os.Exit(0)
	}()
}

// GET/PUT /api/console-config
func (s *appServer) handleConsoleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		c, err := loadConsoleConfig(s.consoleCfgFile)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"config": c, "effective": s.effective, "file": s.consoleCfgFile})
	case http.MethodPut:
		var c consoleConfig
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid config: "+err.Error())
			return
		}
		if err := c.validate(); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := os.MkdirAll(filepath.Dir(s.consoleCfgFile), 0o755); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := saveConsoleConfig(s.consoleCfgFile, c); err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"saved": true, "restarting": true})
		restartSelf()
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// GET /api/metrics: latest Pi health reading + 15 min of history.
func (s *appServer) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.health == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "metrics not available")
		return
	}
	cur, hist := s.health.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{"current": cur, "history": hist, "intervalSec": 5})
}

// ---- Automatic updates (rodentcam-update) ---------------------------------

var (
	versionFile      = "/etc/rodentcam/version"
	updateStatusFile = "/var/lib/rodentcam/update-status.json"
)

type updateInfo struct {
	Installed  string          `json:"installed"`
	Status     json.RawMessage `json:"status,omitempty"` // written by rodentcam-update
	TimerOn    bool            `json:"timerActive"`
	NextCheck  string          `json:"nextCheck,omitempty"`
	LastCheck  string          `json:"lastCheck,omitempty"`
	Configured bool            `json:"configured"`
}

func readUpdateInfo(ctx context.Context) updateInfo {
	u := updateInfo{Installed: "none"}
	if b, err := os.ReadFile(versionFile); err == nil {
		u.Installed = strings.TrimSpace(string(b))
	}
	if b, err := os.ReadFile(updateStatusFile); err == nil && json.Valid(b) {
		u.Status = b
	}
	u.TimerOn = unitState(ctx, "is-active", "rodentcam-update.timer") == "active"
	u.Configured = u.TimerOn || u.Installed != "none"
	if out, err := exec.CommandContext(ctx, "systemctl", "show", "rodentcam-update.timer",
		"-p", "NextElapseUSecRealtime", "-p", "LastTriggerUSec").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
			if !ok || v == "" || v == "n/a" {
				continue
			}
			switch k {
			case "NextElapseUSecRealtime":
				u.NextCheck = v
			case "LastTriggerUSec":
				u.LastCheck = v
			}
		}
	}
	return u
}

// GET /api/pipeline/preview.jpg: the recorder's newest camera frame (live view
// while Rodent-client owns the camera). 404 when it is not running.
func (s *appServer) handlePipelinePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p, ok := s.pipe.FreshPreview()
	if !ok {
		writeJSONError(w, http.StatusNotFound, "no recent frame from the Rodent-client recorder")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeFile(w, r, p)
}
