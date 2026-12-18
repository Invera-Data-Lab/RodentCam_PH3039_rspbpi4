// Package pipeline gives the diagnosis console a read-only view of the
// Rodent-client monitoring pipeline (github.com/madham97/Rodent-client).
//
// Rodent-client owns the camera (recorder) and the SIM868 modem (uploader)
// while it runs. The console must then never open either device: only one
// program can hold the camera, and two programs sending AT commands on one
// serial line corrupt each other. Instead the console reads what Rodent-client
// already publishes:
//   - its dashboard's /api/status (services, queue sizes, GSM signal taken
//     from the uploader's log), using the login in config/webui.env;
//   - the capture files in its outbox/ and uploaded/ folders.
//
// Nothing here writes to Rodent-client's files or talks to the hardware.
package pipeline

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	RecorderService = "monitoring-pipeline-recorder"
	UploaderService = "monitoring-pipeline-uploader"
)

// Client reads Rodent-client state. Zero values are not usable; use New.
type Client struct {
	BaseDir  string // e.g. /opt/Rodent-client
	WebUIURL string // e.g. http://127.0.0.1:8080

	// PreviewPath is the newest camera frame written by Rodent-client's recorder
	// (recording.preview_path). It is how the console shows a live view while the
	// recorder, not the console, owns the camera.
	PreviewPath string
	// PreviewMaxAge is how old that file may be before it no longer counts as live.
	PreviewMaxAge time.Duration

	// serviceActive reports whether a systemd unit is active (replaceable in tests).
	serviceActive func(name string) bool
	http          *http.Client
}

func New(baseDir, webUIURL string) *Client {
	return &Client{
		BaseDir:       baseDir,
		WebUIURL:      strings.TrimRight(webUIURL, "/"),
		PreviewPath:   "/run/rodent-client/preview.jpg",
		PreviewMaxAge: 10 * time.Second,
		serviceActive: systemdActive,
		http:          &http.Client{Timeout: 5 * time.Second},
	}
}

func systemdActive(name string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "is-active", name).Output()
	return err == nil && strings.TrimSpace(string(out)) == "active"
}

// Installed reports whether Rodent-client is present on this Pi.
func (c *Client) Installed() bool {
	_, err := os.Stat(filepath.Join(c.BaseDir, "pi-client", "recorder.py"))
	return err == nil
}

// RecorderActive: the camera belongs to Rodent-client.
func (c *Client) RecorderActive() bool { return c.serviceActive(RecorderService) }

// UploaderActive: the SIM868 modem belongs to Rodent-client.
func (c *Client) UploaderActive() bool { return c.serviceActive(UploaderService) }

// ModemBusy is a gsm.Monitor busy check.
func (c *Client) ModemBusy() (bool, string) {
	if c.UploaderActive() {
		return true, "Modem in use by Rodent-client uploader — the console does not touch it while monitoring runs. Signal is shown on the Monitoring tab."
	}
	return false, ""
}

// webUILogin reads WEBUI_USERNAME / WEBUI_PASSWORD from config/webui.env.
func (c *Client) webUILogin() (user, pass string, err error) {
	f, err := os.Open(filepath.Join(c.BaseDir, "config", "webui.env"))
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok {
			continue
		}
		switch k {
		case "WEBUI_USERNAME":
			user = v
		case "WEBUI_PASSWORD":
			pass = v
		}
	}
	if user == "" {
		user = "admin"
	}
	return user, pass, sc.Err()
}

// Status is what the console shows on its Monitoring tab.
type Status struct {
	Installed      bool            `json:"installed"`
	RecorderActive bool            `json:"recorderActive"`
	UploaderActive bool            `json:"uploaderActive"`
	WebUI          json.RawMessage `json:"webui,omitempty"` // Rodent-client /api/status, as-is
	WebUIError     string          `json:"webuiError,omitempty"`
	CheckedAt      string          `json:"checkedAt"`
}

func (c *Client) Status(ctx context.Context) Status {
	st := Status{
		Installed: c.Installed(),
		CheckedAt: time.Now().Format(time.RFC3339),
	}
	if !st.Installed {
		return st
	}
	st.RecorderActive = c.RecorderActive()
	st.UploaderActive = c.UploaderActive()

	raw, err := c.fetchWebUIStatus(ctx)
	if err != nil {
		st.WebUIError = err.Error()
	} else {
		st.WebUI = raw
	}
	return st
}

func (c *Client) fetchWebUIStatus(ctx context.Context) (json.RawMessage, error) {
	user, pass, err := c.webUILogin()
	if err != nil {
		return nil, fmt.Errorf("cannot read Rodent-client dashboard login: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.WebUIURL+"/api/status", nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(user, pass)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Rodent-client dashboard not reachable: %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Rodent-client dashboard answered HTTP %d", res.StatusCode)
	}
	if !json.Valid(body) {
		return nil, errors.New("Rodent-client dashboard returned invalid JSON")
	}
	return body, nil
}

// Capture is one image in a Rodent-client queue folder.
type Capture struct {
	Queue     string          `json:"queue"` // outbox | uploaded | failed
	Name      string          `json:"name"`
	SizeBytes int64           `json:"sizeBytes"`
	ModTime   string          `json:"modTime"`
	Sidecar   json.RawMessage `json:"sidecar,omitempty"` // <stem>.json if present
}

// Queues are the folders the console may read.
var Queues = []string{"outbox", "uploaded", "failed"}

func isImage(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return true
	}
	return false
}

// QueueDir returns the folder for a queue name, or "" if the name is not allowed.
func (c *Client) QueueDir(queue string) string {
	for _, q := range Queues {
		if q == queue {
			return filepath.Join(c.BaseDir, "data", q)
		}
	}
	return ""
}

// Recent lists up to limit newest images across all queues.
func (c *Client) Recent(limit int) []Capture {
	var all []Capture
	for _, q := range Queues {
		dir := c.QueueDir(q)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !isImage(e.Name()) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			cp := Capture{
				Queue:     q,
				Name:      e.Name(),
				SizeBytes: info.Size(),
				ModTime:   info.ModTime().Format(time.RFC3339),
			}
			stem := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			if b, err := os.ReadFile(filepath.Join(dir, stem+".json")); err == nil && json.Valid(b) && len(b) < 64<<10 {
				cp.Sidecar = b
			}
			all = append(all, cp)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ModTime > all[j].ModTime })
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all
}

// ImagePath validates queue/name and returns the file path, or an error.
func (c *Client) ImagePath(queue, name string) (string, error) {
	dir := c.QueueDir(queue)
	if dir == "" {
		return "", errors.New("unknown queue")
	}
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") || !isImage(name) {
		return "", errors.New("invalid image name")
	}
	return filepath.Join(dir, name), nil
}

// FreshPreview returns the preview file when the recorder wrote it recently
// (so a stopped or hung recorder does not leave a frozen "live" picture).
func (c *Client) FreshPreview() (string, bool) {
	if c.PreviewPath == "" {
		return "", false
	}
	info, err := os.Stat(c.PreviewPath)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return "", false
	}
	if time.Since(info.ModTime()) > c.PreviewMaxAge {
		return "", false
	}
	return c.PreviewPath, true
}
