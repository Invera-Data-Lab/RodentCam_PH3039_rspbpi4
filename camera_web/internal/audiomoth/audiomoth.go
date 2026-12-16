package audiomoth

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

const (
	// Open Acoustic Devices AudioMoth USB identifiers
	VendorIDOpenAcoustic  = "16d0"
	ProductIDAudioMoth    = "06f3"
	VendorIDSiLabs        = "10c4"
	ProductIDBootloader   = "0002"

	hidPacketSize = 64

	// Official Open Acoustic Devices HID opcodes (from AudioMoth-Project/src/audiomoth.c)
	msgGetTime                = 0x01
	msgSetTime                = 0x02
	msgGetUID                 = 0x03
	msgGetBattery             = 0x04
	msgGetAppPacket           = 0x05
	msgGetFirmwareVersion     = 0x07
	msgGetFirmwareDescription = 0x08
)

// Status represents live AudioMoth 1.2.0 diagnostics exposed at `/api/audiomoth`.
type Status struct {
	Connected       bool   `json:"connected"`
	Mode            string `json:"mode"` // "USB HID" | "USB Microphone" | "USB HID + Microphone" | "Offline"
	HidDevice       string `json:"hidDevice,omitempty"`
	USBID           string `json:"usbId,omitempty"`
	Product         string `json:"product,omitempty"`
	UID             string `json:"uid,omitempty"`
	FirmwareVersion string `json:"firmwareVersion,omitempty"`
	FirmwareDesc    string `json:"firmwareDesc,omitempty"`
	BatteryState    string `json:"batteryState,omitempty"`
	BatteryCode     *int   `json:"batteryCode,omitempty"`
	DeviceTimeUTC   string `json:"deviceTimeUtc,omitempty"`
	DeviceUnix      uint32 `json:"deviceUnix,omitempty"`
	ClockDriftSec   *int64 `json:"clockDriftSec,omitempty"`
	ALSACard        string `json:"alsaCard,omitempty"`
	ALSAAvailable   bool   `json:"alsaAvailable"`
	UpdatedAt       string `json:"updatedAt,omitempty"`
	Error           string `json:"error,omitempty"`
}

// AudioSampleResult summarizes a short test capture taken in USB Microphone mode.
type AudioSampleResult struct {
	FileName   string    `json:"fileName"`
	DurationS  int       `json:"durationSec"`
	SampleRate int       `json:"sampleRate"`
	PeakDBFS   float64   `json:"peakDbfs"`
	RMSDBFS    float64   `json:"rmsDbfs"`
	Waveform   []float64 `json:"waveform"` // 80 normalized bars (0.0..1.0)
	CapturedAt string    `json:"capturedAt"`
}

// ParseUID formats the 8-byte AudioMoth UID response (`[0x03, b0..b7]`) as uppercase hex (MSB first).
func ParseUID(pkt []byte) (string, error) {
	if len(pkt) < 9 || pkt[0] != msgGetUID {
		return "", fmt.Errorf("invalid AudioMoth UID packet")
	}
	var b strings.Builder
	for i := 8; i >= 1; i-- {
		fmt.Fprintf(&b, "%02X", pkt[i])
	}
	return b.String(), nil
}

// ParseTime extracts the uint32 LE Unix timestamp from a GET_TIME or SET_TIME reply.
func ParseTime(pkt []byte) (uint32, error) {
	if len(pkt) < 5 || (pkt[0] != msgGetTime && pkt[0] != msgSetTime) {
		return 0, fmt.Errorf("invalid AudioMoth time packet")
	}
	return binary.LittleEndian.Uint32(pkt[1:5]), nil
}

// ParseBattery decodes AM_batteryState_t (`0` = <3.6V, `1..14` = 3.6V..4.9V, `15` = >4.9V).
func ParseBattery(pkt []byte) (code int, label string, err error) {
	if len(pkt) < 2 || pkt[0] != msgGetBattery {
		return 0, "", fmt.Errorf("invalid AudioMoth battery packet")
	}
	code = int(pkt[1])
	switch {
	case code == 0:
		return code, "< 3.6 V (Low)", nil
	case code >= 1 && code <= 14:
		volts := 3.5 + float64(code)*0.1
		return code, fmt.Sprintf("%.1f V", volts), nil
	case code >= 15:
		return code, "> 4.9 V (USB / Full)", nil
	default:
		return code, "Unknown", nil
	}
}

// ParseFirmwareVersion decodes `[0x07, major, minor, patch]`.
func ParseFirmwareVersion(pkt []byte) (string, error) {
	if len(pkt) < 4 || pkt[0] != msgGetFirmwareVersion {
		return "", fmt.Errorf("invalid AudioMoth firmware version packet")
	}
	return fmt.Sprintf("%d.%d.%d", pkt[1], pkt[2], pkt[3]), nil
}

// ParseFirmwareDescription decodes the null-terminated ASCII firmware name from `[0x08, ...]`.
func ParseFirmwareDescription(pkt []byte) (string, error) {
	if len(pkt) < 2 || pkt[0] != msgGetFirmwareDescription {
		return "", fmt.Errorf("invalid AudioMoth firmware description packet")
	}
	raw := pkt[1:]
	if len(raw) > 32 {
		raw = raw[:32]
	}
	end := len(raw)
	for i, c := range raw {
		if c == 0 {
			end = i
			break
		}
	}
	return strings.TrimSpace(string(raw[:end])), nil
}

// AnalyzeWAV16PCM computes RMS dBFS, Peak dBFS, and an 80-bin waveform summary from 16-bit mono PCM WAV bytes.
func AnalyzeWAV16PCM(wav []byte) (peakDB, rmsDB float64, bars []float64, sampleRate int, err error) {
	if len(wav) < 44 || string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return -96, -96, nil, 0, fmt.Errorf("invalid WAV header")
	}
	sampleRate = int(binary.LittleEndian.Uint32(wav[24:28]))
	// Locate "data" chunk
	pos := 12
	var pcm []byte
	for pos+8 <= len(wav) {
		chunkID := string(wav[pos : pos+4])
		chunkLen := int(binary.LittleEndian.Uint32(wav[pos+4 : pos+8]))
		pos += 8
		if chunkID == "data" {
			end := pos + chunkLen
			if end > len(wav) {
				end = len(wav)
			}
			pcm = wav[pos:end]
			break
		}
		pos += chunkLen
		if chunkLen%2 == 1 {
			pos++
		}
	}
	if len(pcm) < 2 {
		return -96, -96, nil, sampleRate, fmt.Errorf("no PCM samples in WAV")
	}

	numSamples := len(pcm) / 2
	const numBars = 80
	bars = make([]float64, numBars)
	samplesPerBar := numSamples / numBars
	if samplesPerBar < 1 {
		samplesPerBar = 1
	}

	var sumSq float64
	var maxAbs float64
	for i := 0; i < numSamples; i++ {
		s := int16(binary.LittleEndian.Uint16(pcm[i*2 : i*2+2]))
		v := math.Abs(float64(s)) / 32768.0
		sumSq += v * v
		if v > maxAbs {
			maxAbs = v
		}
		bIdx := i / samplesPerBar
		if bIdx >= numBars {
			bIdx = numBars - 1
		}
		if v > bars[bIdx] {
			bars[bIdx] = v
		}
	}

	rms := math.Sqrt(sumSq / float64(numSamples))
	toDB := func(v float64) float64 {
		if v < 1e-6 {
			return -96.0
		}
		return math.Round(20.0*math.Log10(v)*10.0) / 10.0
	}
	return toDB(maxAbs), toDB(rms), bars, sampleRate, nil
}

// Monitor polls for a USB-connected AudioMoth (HID and/or ALSA USB Microphone mode).
type Monitor struct {
	audioDir string
	ioMu     sync.Mutex
	stateMu  sync.RWMutex
	status   Status
}

func NewMonitor(audioDir string) *Monitor {
	return &Monitor{
		audioDir: audioDir,
		status: Status{
			Mode: "Offline",
		},
	}
}

func (m *Monitor) Start(interval time.Duration, stop <-chan struct{}) {
	go func() {
		m.PollOnce()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				m.PollOnce()
			case <-stop:
				return
			}
		}
	}()
}

func (m *Monitor) Snapshot() Status {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	return m.status
}

func (m *Monitor) PollOnce() {
	m.ioMu.Lock()
	st := m.pollLocked()
	m.ioMu.Unlock()

	m.stateMu.Lock()
	m.status = st
	m.stateMu.Unlock()
}

// SyncTime sets the AudioMoth's internal RTC to the Pi's current UTC clock (and blinks its LED).
func (m *Monitor) SyncTime() (Status, error) {
	m.ioMu.Lock()
	err := m.syncTimeLocked(time.Now().UTC())
	st := m.pollLocked()
	m.ioMu.Unlock()

	m.stateMu.Lock()
	m.status = st
	m.stateMu.Unlock()

	return st, err
}

// RecordSample captures a short WAV test clip when AudioMoth is in USB Microphone (ALSA) mode.
func (m *Monitor) RecordSample(durationSec int) (AudioSampleResult, error) {
	if durationSec < 1 {
		durationSec = 3
	}
	if durationSec > 15 {
		durationSec = 15
	}
	m.ioMu.Lock()
	defer m.ioMu.Unlock()
	return m.recordSampleLocked(durationSec)
}
