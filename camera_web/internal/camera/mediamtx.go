package camera

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// MediaMTXClient talks to MediaMTX's local v3 Control API and WHEP WebRTC server.
type MediaMTXClient struct {
	APIURL     string // e.g. http://127.0.0.1:9997
	WebRTCURL  string // e.g. http://127.0.0.1:8889
	PathName   string // e.g. cam
	RecordPath string // e.g. /var/lib/rodentcam/recordings/%path_%Y-%m-%d_%H-%M-%S
	HTTP       *http.Client
}

// PathRuntime holds live path runtime state reported by MediaMTX.
type PathRuntime struct {
	Ready       bool   `json:"ready"`
	ReadyTime   string `json:"readyTime,omitempty"`
	ReaderCount int    `json:"readerCount"`
	BytesRx     uint64 `json:"bytesReceived"`
	Online      bool   `json:"online"`
	Error       string `json:"error,omitempty"`
}

func NewMediaMTXClient(apiURL, webrtcURL, pathName, recordPath string) *MediaMTXClient {
	return &MediaMTXClient{
		APIURL:     strings.TrimRight(apiURL, "/"),
		WebRTCURL:  strings.TrimRight(webrtcURL, "/"),
		PathName:   pathName,
		RecordPath: recordPath,
		HTTP: &http.Client{
			Timeout: 6 * time.Second,
		},
	}
}

// ApplyConfig patches (or adds if missing) the MediaMTX camera path configuration.
func (c *MediaMTXClient) ApplyConfig(ctx context.Context, enabled bool, settings Settings) error {
	payload := settings.ToMediaMTXPatch(enabled, c.RecordPath)
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	patchURL := fmt.Sprintf("%s/v3/config/paths/patch/%s", c.APIURL, c.PathName)
	status, respBody, err := c.doJSON(ctx, http.MethodPatch, patchURL, body)
	if err != nil {
		return fmt.Errorf("mediamtx API unreachable (%s): %w", c.APIURL, err)
	}
	if status == http.StatusNotFound {
		// Path doesn't exist yet in MediaMTX runtime config — create it via add
		addURL := fmt.Sprintf("%s/v3/config/paths/add/%s", c.APIURL, c.PathName)
		status, respBody, err = c.doJSON(ctx, http.MethodPost, addURL, body)
		if err != nil {
			return fmt.Errorf("mediamtx add path failed: %w", err)
		}
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("mediamtx rejected config (HTTP %d): %s", status, strings.TrimSpace(string(respBody)))
	}
	return nil
}

// GetPathRuntime queries MediaMTX for live camera stream readiness and viewer count.
func (c *MediaMTXClient) GetPathRuntime(ctx context.Context) PathRuntime {
	url := fmt.Sprintf("%s/v3/paths/get/%s", c.APIURL, c.PathName)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return PathRuntime{Error: err.Error()}
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return PathRuntime{Online: false, Error: "MediaMTX offline"}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return PathRuntime{Online: true, Ready: false}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return PathRuntime{Online: true, Error: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}

	var raw struct {
		Ready         bool            `json:"ready"`
		ReadyTime     string          `json:"readyTime"`
		BytesReceived uint64          `json:"bytesReceived"`
		Readers       json.RawMessage `json:"readers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return PathRuntime{Online: true, Error: err.Error()}
	}

	readers := 0
	if len(raw.Readers) > 0 {
		var list []json.RawMessage
		if err := json.Unmarshal(raw.Readers, &list); err == nil {
			readers = len(list)
		}
	}

	return PathRuntime{
		Online:      true,
		Ready:       raw.Ready,
		ReadyTime:   raw.ReadyTime,
		ReaderCount: readers,
		BytesRx:     raw.BytesReceived,
	}
}

// ProxyWHEP forwards WebRTC WHEP signaling (POST/PATCH/DELETE/OPTIONS) to MediaMTX on the same origin.
func (c *MediaMTXClient) ProxyWHEP(w http.ResponseWriter, r *http.Request, suffix string) {
	target := fmt.Sprintf("%s/%s/whep%s", c.WebRTCURL, c.PathName, suffix)
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "failed reading SDP body", http.StatusBadRequest)
		return
	}

	req, err := http.NewRequestWithContext(r.Context(), r.Method, target, bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	for _, h := range []string{"Content-Type", "Accept", "If-Match"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		http.Error(w, "MediaMTX WebRTC server unreachable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	for k, vals := range resp.Header {
		if strings.EqualFold(k, "Location") {
			// Rewrite `/cam/whep/<id>` -> `/api/whep/<id>` so session DELETE stays same-origin
			for _, v := range vals {
				rewritten := strings.Replace(v, fmt.Sprintf("/%s/whep", c.PathName), "/api/whep", 1)
				w.Header().Add("Location", rewritten)
			}
			continue
		}
		if strings.EqualFold(k, "Content-Length") || strings.EqualFold(k, "Transfer-Encoding") {
			continue
		}
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}

	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

func (c *MediaMTXClient) doJSON(ctx context.Context, method, url string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	return resp.StatusCode, b, nil
}
