package sensor

import (
	"fmt"
	"math"
	"sync"
	"time"
)

const (
	// DefaultSHT45Bus is the primary Raspberry Pi 4 I2C bus (GPIO 2 SDA / GPIO 3 SCL).
	DefaultSHT45Bus = "/dev/i2c-1"
	// DefaultSHT45Addr is the default 7-bit I2C address of the Adafruit SHT45 breakout.
	DefaultSHT45Addr = 0x44

	// cmdMeasureHighPrecision triggers a high-repeatability T+RH measurement (max ~8.3 ms).
	cmdMeasureHighPrecision = 0xFD
)

// Reading is a single validated temperature & humidity sample from the SHT45.
type Reading struct {
	Timestamp    string  `json:"timestamp"`
	TemperatureC float64 `json:"temperatureC"`
	HumidityPct  float64 `json:"humidityPct"`
	DewPointC    float64 `json:"dewPointC"`
}

// Status represents the live state and rolling history exposed to the web UI.
type Status struct {
	Connected    bool      `json:"connected"`
	Sensor       string    `json:"sensor"`
	Bus          string    `json:"bus"`
	Address      string    `json:"address"`
	TemperatureC *float64  `json:"temperatureC,omitempty"`
	HumidityPct  *float64  `json:"humidityPct,omitempty"`
	DewPointC    *float64  `json:"dewPointC,omitempty"`
	UpdatedAt    string    `json:"updatedAt,omitempty"`
	Error        string    `json:"error,omitempty"`
	History      []Reading `json:"history,omitempty"`
}

// CRC8 computes the Sensirion SHT4x CRC-8 checksum (polynomial 0x31, init 0xFF).
func CRC8(data []byte) byte {
	crc := byte(0xFF)
	for _, b := range data {
		crc ^= b
		for i := 0; i < 8; i++ {
			if crc&0x80 != 0 {
				crc = (crc << 1) ^ 0x31
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// DecodeSHT45Frame parses a 6-byte SHT45 measurement response and verifies both CRC-8 bytes.
func DecodeSHT45Frame(buf []byte, now time.Time) (Reading, error) {
	if len(buf) != 6 {
		return Reading{}, fmt.Errorf("expected 6 bytes from SHT45, got %d", len(buf))
	}
	if got, want := CRC8(buf[0:2]), buf[2]; got != want {
		return Reading{}, fmt.Errorf("SHT45 temperature CRC mismatch (got 0x%02X, want 0x%02X)", got, want)
	}
	if got, want := CRC8(buf[3:5]), buf[5]; got != want {
		return Reading{}, fmt.Errorf("SHT45 humidity CRC mismatch (got 0x%02X, want 0x%02X)", got, want)
	}

	rawT := uint16(buf[0])<<8 | uint16(buf[1])
	rawRH := uint16(buf[3])<<8 | uint16(buf[4])

	tempC := -45.0 + 175.0*(float64(rawT)/65535.0)
	rh := -6.0 + 125.0*(float64(rawRH)/65535.0)
	if rh < 0 {
		rh = 0
	} else if rh > 100 {
		rh = 100
	}

	dewC := calcDewPointC(tempC, rh)

	return Reading{
		Timestamp:    now.Format(time.RFC3339),
		TemperatureC: round2(tempC),
		HumidityPct:  round2(rh),
		DewPointC:    round2(dewC),
	}, nil
}

// calcDewPointC computes dew point via the Magnus-Tetens approximation.
func calcDewPointC(tempC, rh float64) float64 {
	if rh <= 0.1 {
		return tempC
	}
	const a = 17.625
	const b = 243.04
	gamma := math.Log(rh/100.0) + (a*tempC)/(b+tempC)
	return (b * gamma) / (a - gamma)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// Monitor polls an SHT45 sensor periodically and retains a rolling history for live charts.
type Monitor struct {
	bus        string
	addr       uint16
	maxHistory int

	mu      sync.RWMutex
	latest  *Reading
	lastErr string
	history []Reading
}

func NewMonitor(bus string, addr uint16, maxHistory int) *Monitor {
	if bus == "" {
		bus = DefaultSHT45Bus
	}
	if addr == 0 {
		addr = DefaultSHT45Addr
	}
	if maxHistory <= 0 {
		maxHistory = 90
	}
	return &Monitor{
		bus:        bus,
		addr:       addr,
		maxHistory: maxHistory,
		history:    make([]Reading, 0, maxHistory),
	}
}

// Start launches background polling every interval until stop is closed.
func (m *Monitor) Start(interval time.Duration, stop <-chan struct{}) {
	m.PollOnce()
	go func() {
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

// PollOnce performs a single SHT45 I2C measurement and updates the stored state.
func (m *Monitor) PollOnce() {
	reading, err := readSHT45(m.bus, m.addr)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		m.lastErr = err.Error()
		m.latest = nil
		return
	}
	m.lastErr = ""
	r := reading
	m.latest = &r
	if len(m.history) >= m.maxHistory {
		copy(m.history, m.history[1:])
		m.history[len(m.history)-1] = r
	} else {
		m.history = append(m.history, r)
	}
}

// Snapshot returns current sensor telemetry (optionally including rolling history).
func (m *Monitor) Snapshot(includeHistory bool) Status {
	m.mu.RLock()
	defer m.mu.RUnlock()

	st := Status{
		Sensor:  "Adafruit SHT45",
		Bus:     m.bus,
		Address: fmt.Sprintf("0x%02X", m.addr),
		Error:   m.lastErr,
	}
	if m.latest != nil {
		st.Connected = true
		t := m.latest.TemperatureC
		h := m.latest.HumidityPct
		d := m.latest.DewPointC
		st.TemperatureC = &t
		st.HumidityPct = &h
		st.DewPointC = &d
		st.UpdatedAt = m.latest.Timestamp
	}
	if includeHistory && len(m.history) > 0 {
		st.History = make([]Reading, len(m.history))
		copy(st.History, m.history)
	}
	return st
}
