package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Invera-Data-Lab/RodentCam_PH3039_rspbpi4/camera_web/internal/audiomoth"
	"github.com/Invera-Data-Lab/RodentCam_PH3039_rspbpi4/camera_web/internal/camera"
	"github.com/Invera-Data-Lab/RodentCam_PH3039_rspbpi4/camera_web/internal/gsm"
	"github.com/Invera-Data-Lab/RodentCam_PH3039_rspbpi4/camera_web/internal/pipeline"
	"github.com/Invera-Data-Lab/RodentCam_PH3039_rspbpi4/camera_web/internal/sensor"
	"github.com/Invera-Data-Lab/RodentCam_PH3039_rspbpi4/camera_web/internal/sysinfo"
)

//go:embed web/*
var webFS embed.FS

type appServer struct {
	mu           sync.RWMutex
	cameraOn     bool
	settings     camera.Settings
	settingsFile string
	recordDir    string
	audioDir     string
	mtx          *camera.MediaMTXClient
	sensorMon    *sensor.Monitor
	gsmMon       *gsm.Monitor
	audioMon     *audiomoth.Monitor
	pipe         *pipeline.Client
	health       *sysinfo.Sampler

	consoleCfgFile string
	effective      map[string]any
}

type statusResponse struct {
	CameraEnabled bool               `json:"cameraEnabled"`
	Settings      camera.Settings    `json:"settings"`
	Stream        camera.PathRuntime `json:"stream"`
	System        sysinfo.Metrics    `json:"system"`
	Sensor        sensor.Status      `json:"sensor"`
	GSM           gsm.Status         `json:"gsm"`
	AudioMoth     audiomoth.Status   `json:"audiomoth"`
	// PipelinePreview: the recorder owns the camera and its latest frame is fresh, so the
	// page shows that frame instead of a WebRTC stream.
	PipelinePreview bool `json:"pipelinePreview"`
}

type recordingItem struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	ModTime   string `json:"modTime"`
}

func main() {
	addr := flag.String("addr", ":80", "HTTP listen address (e.g. :80 or :8080)")
	mtxAPI := flag.String("mediamtx-api", "http://127.0.0.1:9997", "MediaMTX v3 Control API URL")
	mtxWebRTC := flag.String("mediamtx-webrtc", "http://127.0.0.1:8889", "MediaMTX WebRTC WHEP URL")
	pathName := flag.String("path", "cam", "MediaMTX path name for the camera stream")
	dataDir := flag.String("data-dir", "/var/lib/rodentcam", "Directory for persisted settings and recordings")
	startOn := flag.Bool("start-on", true, "Enable camera stream automatically on server startup")
	i2cBus := flag.String("i2c-bus", sensor.DefaultSHT45Bus, "Linux I2C bus device for Adafruit SHT45")
	sht45Addr := flag.Uint("sht45-addr", sensor.DefaultSHT45Addr, "I2C 7-bit address for Adafruit SHT45 (default 0x44)")
	gsmDev := flag.String("gsm-dev", gsm.DefaultDevice, "Serial device for Waveshare SIM868 USB modem")
	simNumber := flag.String("sim-number", "+94768728494", "SIM card phone number installed in the SIM868 module")
	pipelineDir := flag.String("pipeline-dir", "/opt/Rodent-client", "Rodent-client install folder (read-only view)")
	modemLock := flag.String("modem-lock", "/run/rodent-client/modem.lock", "Rodent-client's modem lock file: share the SIM868 with its uploader between its jobs (empty = stay off the modem while it runs)")
	previewPath := flag.String("preview-path", "/run/rodent-client/preview.jpg", "Camera frame written by Rodent-client's recorder, shown as the live view while it owns the camera (empty = off)")
	pipelineURL := flag.String("pipeline-url", "http://127.0.0.1:8080", "Rodent-client dashboard URL (read-only view)")
	flag.Parse()

	// Options saved from the Config tab override the flags.
	consoleCfgFile := filepath.Join(*dataDir, "console.json")
	ccfg, err := loadConsoleConfig(consoleCfgFile)
	if err != nil {
		log.Printf("warning: ignoring %s: %v", consoleCfgFile, err)
		ccfg = consoleConfig{}
	}
	override := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	override(simNumber, ccfg.SIMNumber)
	override(gsmDev, ccfg.GSMDevice)
	override(i2cBus, ccfg.I2CBus)
	override(pipelineDir, ccfg.PipelineDir)
	override(pipelineURL, ccfg.PipelineURL)
	if ccfg.SHT45Addr != "" {
		if v, perr := strconv.ParseUint(ccfg.SHT45Addr[2:], 16, 8); perr == nil {
			*sht45Addr = uint(v)
		}
	}
	if ccfg.CameraAutoOn != nil {
		*startOn = *ccfg.CameraAutoOn
	}
	pipe := pipeline.New(*pipelineDir, *pipelineURL)
	pipe.PreviewPath = *previewPath

	settingsFile := filepath.Join(*dataDir, "settings.json")
	recordDir := filepath.Join(*dataDir, "recordings")
	audioDir := filepath.Join(*dataDir, "audiomoth")
	if err := os.MkdirAll(recordDir, 0o755); err != nil {
		log.Printf("warning: could not create recordings dir %s: %v", recordDir, err)
	}
	if err := os.MkdirAll(audioDir, 0o755); err != nil {
		log.Printf("warning: could not create audiomoth dir %s: %v", audioDir, err)
	}

	cfg, err := camera.LoadSettings(settingsFile)
	if err != nil {
		log.Printf("warning: loading settings failed, using defaults: %v", err)
		cfg = camera.DefaultSettings()
	}

	recordPattern := filepath.Join(recordDir, "%path_%Y-%m-%d_%H-%M-%S")
	mtxClient := camera.NewMediaMTXClient(*mtxAPI, *mtxWebRTC, *pathName, recordPattern)

	stopBg := make(chan struct{})
	defer close(stopBg)

	sensorMon := sensor.NewMonitor(*i2cBus, uint16(*sht45Addr), 90)
	sensorMon.Start(2*time.Second, stopBg)

	gsmMon := gsm.NewMonitor(*gsmDev, *simNumber)
	// Never touch the modem while Rodent-client's uploader owns it.
	// Fallback when there is no lock to take (an unmodified Rodent-client): stay off the
	// modem while its uploader runs.
	gsmMon.SetBusyCheck(pipe.ModemBusy)
	if *modemLock != "" {
		// Share with the uploader: take its lock for each short job.
		gsmMon.SetLockPath(*modemLock)
	}
	gsmMon.Start(6*time.Second, stopBg)

	audioMon := audiomoth.NewMonitor(audioDir)
	audioMon.Start(4*time.Second, stopBg)

	// Pi health for the System tab: every 5 s, 15 min of history.
	health := sysinfo.NewSampler(180, [2]string{"System (SD card)", "/"}, [2]string{"Console data", *dataDir}, [2]string{"Rodent-client", *pipelineDir})
	health.Start(5*time.Second, stopBg)

	srv := &appServer{
		cameraOn:       *startOn,
		settings:       cfg,
		settingsFile:   settingsFile,
		recordDir:      recordDir,
		audioDir:       audioDir,
		mtx:            mtxClient,
		sensorMon:      sensorMon,
		gsmMon:         gsmMon,
		audioMon:       audioMon,
		pipe:           pipe,
		health:         health,
		consoleCfgFile: consoleCfgFile,
		effective: map[string]any{
			"simNumber": *simNumber, "gsmDevice": *gsmDev, "i2cBus": *i2cBus,
			"sht45Addr": fmt.Sprintf("0x%02x", *sht45Addr), "pipelineDir": *pipelineDir,
			"pipelineUrl": *pipelineURL, "cameraAutoOn": *startOn,
		},
	}

	// Best-effort initial sync with MediaMTX (retries briefly in case MediaMTX is still booting)
	go srv.initialSync()

	mux := http.NewServeMux()
	srv.registerRoutes(mux)

	auth, err := newSessionAuth(os.Getenv("RODENTCAM_USER"), os.Getenv("RODENTCAM_PASSWORD"), *dataDir)
	if err != nil {
		log.Fatalf("login setup failed: %v", err)
	}
	registerAuthRoutes(mux, auth)
	if auth != nil {
		log.Printf("login enabled for user %q (sessions: %s)", auth.user, sessionTTL)
	} else {
		log.Printf("WARNING: RODENTCAM_PASSWORD not set; console is open without login")
	}

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           auth.wrap(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("RodentCam Diagnostics Console listening on http://%s/diagnosis (MediaMTX API: %s)", *addr, *mtxAPI)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
}

func (s *appServer) initialSync() {
	for i := 0; i < 10; i++ {
		s.mu.RLock()
		on := s.cameraOn
		cfg := s.settings
		s.mu.RUnlock()
		if on && s.pipe.RecorderActive() {
			log.Printf("camera left off: in use by Rodent-client recorder")
			on = false
		}

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := s.mtx.ApplyConfig(ctx, on, cfg)
		cancel()
		if err == nil {
			log.Printf("Synced initial camera config with MediaMTX (enabled=%v)", on)
			return
		}
		time.Sleep(2 * time.Second)
	}
	log.Printf("warning: MediaMTX did not respond during startup sync; UI will retry on demand")
}

func (s *appServer) registerRoutes(mux *http.ServeMux) {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatalf("embed web fs error: %v", err)
	}
	staticHandler := http.FileServer(http.FS(sub))

	// Home page and short routes. "/" is the home page (behind the login like everything else);
	// /console and /monitor are easy-to-remember entries to the two systems.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			s.serveHome(w, r)
		case "/dignosis", "/dignosis/", "/console", "/console/":
			http.Redirect(w, r, "/diagnosis", http.StatusFound)
		case "/monitor", "/monitor/":
			http.Redirect(w, r, monitorURL(r), http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	})

	// Serve index.html and static assets under /diagnosis
	mux.HandleFunc("/diagnosis", s.serveIndex)
	mux.HandleFunc("/diagnosis/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/diagnosis/" {
			s.serveIndex(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.StripPrefix("/diagnosis/", staticHandler).ServeHTTP(w, r)
	})

	// API endpoints
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/sensor", s.handleSensor)
	mux.HandleFunc("/api/gsm", s.handleGSM)
	mux.HandleFunc("/api/gsm/refresh", s.handleGSMRefresh)
	mux.HandleFunc("/api/gsm/sms", s.handleGSMSMS)
	mux.HandleFunc("/api/audiomoth", s.handleAudioMoth)
	mux.HandleFunc("/api/audiomoth/refresh", s.handleAudioMothRefresh)
	mux.HandleFunc("/api/audiomoth/sync-time", s.handleAudioMothSyncTime)
	mux.HandleFunc("/api/audiomoth/record", s.handleAudioMothRecord)
	mux.HandleFunc("/api/audiomoth/files/", s.handleAudioMothFile)
	mux.HandleFunc("/api/camera/power", s.handlePower)
	mux.HandleFunc("/api/system", s.handleSystem)
	mux.HandleFunc("/api/metrics", s.handleMetrics)
	mux.HandleFunc("/api/pipeline/captures/", s.handlePipelineCapture)
	mux.HandleFunc("/api/pipeline/preview.jpg", s.handlePipelinePreview)
	mux.HandleFunc("/api/logs", s.handleLogs)
	mux.HandleFunc("/api/mode", s.handleMode)
	mux.HandleFunc("/api/console-config", s.handleConsoleConfig)
	mux.HandleFunc("/api/settings", s.handleSettings)
	mux.HandleFunc("/api/settings/reset", s.handleResetSettings)
	mux.HandleFunc("/api/whep", s.handleWHEP)
	mux.HandleFunc("/api/whep/", s.handleWHEP)
	mux.HandleFunc("/api/photos", s.handlePhotoUpload)
	mux.HandleFunc("/api/recordings", s.handleRecordingsList)
	mux.HandleFunc("/api/recordings/", s.handleRecordingItem)
}

func (s *appServer) serveHome(w http.ResponseWriter, r *http.Request) {
	data, err := webFS.ReadFile("web/home.html")
	if err != nil {
		http.Error(w, "missing UI bundle", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

// monitorURL is where Rodent-client's dashboard lives, derived from the address the
// visitor used: through the public HTTPS link it is port 8443 of the same name (Funnel
// publishes it there); on the tailnet or LAN it is port 8080 over plain HTTP.
func monitorURL(r *http.Request) string {
	host := r.Host
	if h, _, err := net.SplitHostPort(r.Host); err == nil {
		host = h
	}
	if isHTTPS(r) {
		return "https://" + host + ":8443/"
	}
	return "http://" + host + ":8080/"
}

func (s *appServer) serveIndex(w http.ResponseWriter, r *http.Request) {
	data, err := webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "missing UI bundle", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Revalidate every time so a new deployment shows up without a hard refresh.
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

func (s *appServer) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.RLock()
	on := s.cameraOn
	cfg := s.settings
	s.mu.RUnlock()

	resp := statusResponse{
		CameraEnabled: on,
		Settings:      cfg,
		Stream:        s.mtx.GetPathRuntime(r.Context()),
		System:        sysinfo.Collect(s.recordDir),
		Sensor:        s.sensorMon.Snapshot(false),
		GSM:           s.gsmMon.Snapshot(),
		AudioMoth:     s.audioMon.Snapshot(),
	}
	_, resp.PipelinePreview = s.pipe.FreshPreview()
	writeJSON(w, http.StatusOK, resp)
}

func (s *appServer) handleSensor(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.sensorMon.Snapshot(true))
}

func (s *appServer) handleGSM(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.gsmMon.Snapshot())
}

func (s *appServer) handleGSMRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.gsmMon.PollOnce()
	writeJSON(w, http.StatusOK, s.gsmMon.Snapshot())
}

func (s *appServer) handleGSMSMS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		To      string `json:"to"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	rec, err := s.gsmMon.SendSMS(req.To, req.Message)
	if err != nil {
		code := http.StatusBadGateway
		if rec.Timestamp == "" {
			// Failed validation before talking to modem
			code = http.StatusBadRequest
		}
		writeJSON(w, code, map[string]any{
			"error":  err.Error(),
			"record": rec,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sent":   true,
		"record": rec,
	})
}

func (s *appServer) handleAudioMoth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.audioMon.Snapshot())
}

func (s *appServer) handleAudioMothRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.audioMon.PollOnce()
	writeJSON(w, http.StatusOK, s.audioMon.Snapshot())
}

func (s *appServer) handleAudioMothSyncTime(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	st, err := s.audioMon.SyncTime()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error":  err.Error(),
			"status": st,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"synced": true,
		"status": st,
	})
}

func (s *appServer) handleAudioMothRecord(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		DurationSec int `json:"durationSec"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.DurationSec <= 0 {
		req.DurationSec = 4
	}
	res, err := s.audioMon.RecordSample(req.DurationSec)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *appServer) handleAudioMothFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/api/audiomoth/files/")
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") {
		http.Error(w, "invalid audio filename", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeFile(w, r, filepath.Join(s.audioDir, name))
}

func (s *appServer) handlePower(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	if req.Enabled && s.pipe.RecorderActive() {
		writeJSONError(w, http.StatusConflict, "Camera in use by Rodent-client recorder (monitoring mode). Switch to demo mode on the System tab first.")
		return
	}

	s.mu.Lock()
	cfg := s.settings
	if !req.Enabled {
		cfg.Record = false
	}
	if err := s.mtx.ApplyConfig(r.Context(), req.Enabled, cfg); err != nil {
		s.mu.Unlock()
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.cameraOn = req.Enabled
	s.settings = cfg
	_ = camera.SaveSettings(s.settingsFile, cfg)
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"cameraEnabled": req.Enabled,
		"settings":      cfg,
	})
}

func (s *appServer) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.RLock()
		cfg := s.settings
		s.mu.RUnlock()
		writeJSON(w, http.StatusOK, cfg)

	case http.MethodPost, http.MethodPut:
		var incoming camera.Settings
		if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON settings")
			return
		}
		if err := incoming.Validate(); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}

		s.mu.Lock()
		if err := s.mtx.ApplyConfig(r.Context(), s.cameraOn, incoming); err != nil {
			s.mu.Unlock()
			writeJSONError(w, http.StatusBadGateway, err.Error())
			return
		}
		s.settings = incoming
		if err := camera.SaveSettings(s.settingsFile, incoming); err != nil {
			log.Printf("warning: failed saving settings: %v", err)
		}
		on := s.cameraOn
		s.mu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"cameraEnabled": on,
			"settings":      incoming,
		})

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *appServer) handleResetSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	defaults := camera.DefaultSettings()
	s.mu.Lock()
	if err := s.mtx.ApplyConfig(r.Context(), s.cameraOn, defaults); err != nil {
		s.mu.Unlock()
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.settings = defaults
	_ = camera.SaveSettings(s.settingsFile, defaults)
	on := s.cameraOn
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"cameraEnabled": on,
		"settings":      defaults,
	})
}

func (s *appServer) handleWHEP(w http.ResponseWriter, r *http.Request) {
	suffix := strings.TrimPrefix(r.URL.Path, "/api/whep")
	s.mtx.ProxyWHEP(w, r, suffix)
}

func (s *appServer) handleRecordingsList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	entries, err := os.ReadDir(s.recordDir)
	if err != nil {
		writeJSON(w, http.StatusOK, []recordingItem{})
		return
	}
	items := make([]recordingItem, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, recordingItem{
			Name:      e.Name(),
			SizeBytes: info.Size(),
			ModTime:   info.ModTime().Format(time.RFC3339),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].ModTime > items[j].ModTime
	})
	writeJSON(w, http.StatusOK, items)
}

func (s *appServer) handleRecordingItem(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/recordings/")
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") {
		http.Error(w, "invalid recording filename", http.StatusBadRequest)
		return
	}
	fullPath := filepath.Join(s.recordDir, name)

	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
		http.ServeFile(w, r, fullPath)
	case http.MethodDelete:
		if err := os.Remove(fullPath); err != nil {
			if os.IsNotExist(err) {
				writeJSONError(w, http.StatusNotFound, "recording not found")
				return
			}
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// registerAuthRoutes adds /login, /api/login, /api/logout and /api/me.
// With auth disabled, /login just goes to the console and /api/me says so.
func registerAuthRoutes(mux *http.ServeMux, auth *sessionAuth) {
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if auth == nil {
			http.Redirect(w, r, "/diagnosis", http.StatusFound)
			return
		}
		if _, ok := auth.currentClaims(r); ok {
			http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusFound)
			return
		}
		page, err := webFS.ReadFile("web/login.html")
		if err != nil {
			http.Error(w, "login page missing", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(page)
	})
	if auth == nil {
		mux.HandleFunc("/api/me", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"user": nil, "authEnabled": false})
		})
		return
	}
	mux.HandleFunc("/api/login", auth.handleLogin)
	mux.HandleFunc("/api/logout", auth.handleLogout)
	mux.HandleFunc("/api/me", auth.handleMe)
}

// maxPhotoBytes caps one uploaded snapshot (a 4K JPEG is ~2-4 MB).
const maxPhotoBytes = 15 << 20

// handlePhotoUpload stores a JPEG snapshot taken in the browser on the Pi,
// next to the video recordings, as photo_YYYY-MM-DD_HH-MM-SS.jpg, so photos
// and videos are kept in one place and listed together under Clips.
func (s *appServer) handlePhotoUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotoBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "photo too large or unreadable")
		return
	}
	// JPEG files start with FF D8 FF.
	if len(data) < 3 || data[0] != 0xFF || data[1] != 0xD8 || data[2] != 0xFF {
		writeJSONError(w, http.StatusUnsupportedMediaType, "body must be a JPEG image")
		return
	}
	if err := os.MkdirAll(s.recordDir, 0o755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	base := "photo_" + time.Now().Format("2006-01-02_15-04-05")
	name := base + ".jpg"
	for i := 2; ; i++ { // two shots in the same second must not overwrite
		f, err := os.OpenFile(filepath.Join(s.recordDir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			name = fmt.Sprintf("%s_%d.jpg", base, i)
			continue
		}
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, werr := f.Write(data)
		cerr := f.Close()
		if werr != nil || cerr != nil {
			_ = os.Remove(filepath.Join(s.recordDir, name))
			writeJSONError(w, http.StatusInternalServerError, "could not write photo")
			return
		}
		break
	}
	writeJSON(w, http.StatusCreated, recordingItem{
		Name:      name,
		SizeBytes: int64(len(data)),
		ModTime:   time.Now().Format(time.RFC3339),
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
