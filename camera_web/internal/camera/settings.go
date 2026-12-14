package camera

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Settings represents all configurable Raspberry Pi Camera Module 3 (IMX708)
// and MediaMTX stream/recording options.
type Settings struct {
	// Stream
	Width   int `json:"width"`
	Height  int `json:"height"`
	FPS     int `json:"fps"`
	Bitrate int `json:"bitrate"` // bits per second (e.g. 2500000 = 2.5 Mbps)

	// Focus & Optics (Camera Module 3 IMX708)
	AfMode       string  `json:"afMode"`       // continuous | auto | manual
	AfRange      string  `json:"afRange"`      // normal | macro | full
	AfSpeed      string  `json:"afSpeed"`      // normal | fast
	LensPosition float64 `json:"lensPosition"` // diopters: 0.0 (infinity) .. 10.0 (~10 cm)
	HDR          bool    `json:"hdr"`
	HFlip        bool    `json:"hFlip"`
	VFlip        bool    `json:"vFlip"`

	// Exposure & Color
	Exposure   string  `json:"exposure"`   // normal | short | long
	Shutter    int     `json:"shutter"`    // microseconds (0 = auto)
	Gain       float64 `json:"gain"`       // analogue gain (0 = auto)
	AWB        string  `json:"awb"`        // auto | incandescent | tungsten | fluorescent | indoor | daylight | cloudy
	Brightness float64 `json:"brightness"` // -1.0 .. 1.0
	Contrast   float64 `json:"contrast"`   // 0.0 .. 2.0
	Saturation float64 `json:"saturation"` // 0.0 .. 2.0
	Sharpness  float64 `json:"sharpness"`  // 0.0 .. 4.0

	// Recording
	Record bool `json:"record"`
}

// DefaultSettings returns balanced defaults for Raspberry Pi 4 + Camera Module 3.
func DefaultSettings() Settings {
	return Settings{
		Width:        1280,
		Height:       720,
		FPS:          30,
		Bitrate:      2_500_000,
		AfMode:       "continuous",
		AfRange:      "normal",
		AfSpeed:      "normal",
		LensPosition: 0.0,
		HDR:          false,
		HFlip:        false,
		VFlip:        false,
		Exposure:     "normal",
		Shutter:      0,
		Gain:         0.0,
		AWB:          "auto",
		Brightness:   0.0,
		Contrast:     1.0,
		Saturation:   1.0,
		Sharpness:    1.0,
		Record:       false,
	}
}

// Validate checks bounds and enum values before applying settings to MediaMTX.
func (s *Settings) Validate() error {
	if s.Width < 320 || s.Width > 2304 || s.Height < 240 || s.Height > 1296 {
		return fmt.Errorf("resolution %dx%d out of supported Pi 4 hardware H.264 range (320x240..2304x1296)", s.Width, s.Height)
	}
	if s.FPS < 1 || s.FPS > 60 {
		return fmt.Errorf("fps %d out of range (1..60)", s.FPS)
	}
	if s.Bitrate < 250_000 || s.Bitrate > 15_000_000 {
		return fmt.Errorf("bitrate %d out of range (250000..15000000 bps)", s.Bitrate)
	}
	switch s.AfMode {
	case "continuous", "auto", "manual":
	default:
		return fmt.Errorf("invalid afMode %q (expected continuous, auto, or manual)", s.AfMode)
	}
	switch s.AfRange {
	case "normal", "macro", "full":
	default:
		return fmt.Errorf("invalid afRange %q", s.AfRange)
	}
	switch s.AfSpeed {
	case "normal", "fast":
	default:
		return fmt.Errorf("invalid afSpeed %q", s.AfSpeed)
	}
	if s.LensPosition < 0.0 || s.LensPosition > 15.0 {
		return fmt.Errorf("lensPosition %.2f out of range (0.0..15.0)", s.LensPosition)
	}
	switch s.Exposure {
	case "normal", "short", "long":
	default:
		return fmt.Errorf("invalid exposure %q", s.Exposure)
	}
	if s.Shutter < 0 || s.Shutter > 1_000_000 {
		return fmt.Errorf("shutter %d out of range (0..1000000 us)", s.Shutter)
	}
	if s.Gain < 0.0 || s.Gain > 16.0 {
		return fmt.Errorf("gain %.2f out of range (0.0..16.0)", s.Gain)
	}
	switch s.AWB {
	case "auto", "incandescent", "tungsten", "fluorescent", "indoor", "daylight", "cloudy":
	default:
		return fmt.Errorf("invalid awb %q", s.AWB)
	}
	if s.Brightness < -1.0 || s.Brightness > 1.0 {
		return fmt.Errorf("brightness %.2f out of range (-1.0..1.0)", s.Brightness)
	}
	if s.Contrast < 0.0 || s.Contrast > 2.0 {
		return fmt.Errorf("contrast %.2f out of range (0.0..2.0)", s.Contrast)
	}
	if s.Saturation < 0.0 || s.Saturation > 2.0 {
		return fmt.Errorf("saturation %.2f out of range (0.0..2.0)", s.Saturation)
	}
	if s.Sharpness < 0.0 || s.Sharpness > 4.0 {
		return fmt.Errorf("sharpness %.2f out of range (0.0..4.0)", s.Sharpness)
	}
	return nil
}

// ToMediaMTXPatch builds the JSON patch body for MediaMTX v3 `/v3/config/paths/patch/{name}`.
func (s Settings) ToMediaMTXPatch(enabled bool, recordPath string) map[string]any {
	if !enabled {
		return map[string]any{
			"source": "publisher",
			"record": false,
		}
	}

	patch := map[string]any{
		"source":                "rpiCamera",
		"rpiCameraWidth":        s.Width,
		"rpiCameraHeight":       s.Height,
		"rpiCameraFPS":          s.FPS,
		"rpiCameraBitrate":      s.Bitrate,
		"rpiCameraAfMode":       s.AfMode,
		"rpiCameraAfRange":      s.AfRange,
		"rpiCameraAfSpeed":      s.AfSpeed,
		"rpiCameraLensPosition": s.LensPosition,
		"rpiCameraHDR":          s.HDR,
		"rpiCameraHFlip":        s.HFlip,
		"rpiCameraVFlip":        s.VFlip,
		"rpiCameraExposure":     s.Exposure,
		"rpiCameraShutter":      s.Shutter,
		"rpiCameraGain":         s.Gain,
		"rpiCameraAWB":          s.AWB,
		"rpiCameraBrightness":   s.Brightness,
		"rpiCameraContrast":     s.Contrast,
		"rpiCameraSaturation":   s.Saturation,
		"rpiCameraSharpness":    s.Sharpness,
		"record":                s.Record,
		"recordFormat":          "fmp4",
	}
	if recordPath != "" {
		patch["recordPath"] = recordPath
	}
	return patch
}

// LoadSettings loads persisted JSON settings or returns DefaultSettings if missing.
func LoadSettings(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultSettings(), nil
		}
		return DefaultSettings(), err
	}
	cfg := DefaultSettings()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultSettings(), err
	}
	if err := cfg.Validate(); err != nil {
		return DefaultSettings(), err
	}
	return cfg, nil
}

// SaveSettings atomically persists settings JSON to disk.
func SaveSettings(path string, cfg Settings) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
