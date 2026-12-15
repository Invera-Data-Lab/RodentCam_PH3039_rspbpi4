package sensor

import (
	"math"
	"testing"
	"time"
)

func TestCRC8DatasheetVector(t *testing.T) {
	// Official Sensirion SHT4x datasheet check value: CRC8([0xBE, 0xEF]) == 0x92
	if got := CRC8([]byte{0xBE, 0xEF}); got != 0x92 {
		t.Fatalf("CRC8([0xBE, 0xEF]) = 0x%02X, want 0x92", got)
	}
}

func TestDecodeSHT45FrameValid(t *testing.T) {
	// Choose rawT = 26214 (~25.00°C), rawRH = 34603 (~60.00% RH)
	rawT := uint16(26214)
	rawRH := uint16(34603)
	tBytes := []byte{byte(rawT >> 8), byte(rawT & 0xFF)}
	hBytes := []byte{byte(rawRH >> 8), byte(rawRH & 0xFF)}
	frame := []byte{tBytes[0], tBytes[1], CRC8(tBytes), hBytes[0], hBytes[1], CRC8(hBytes)}

	r, err := DecodeSHT45Frame(frame, time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("DecodeSHT45Frame failed: %v", err)
	}
	if math.Abs(r.TemperatureC-25.0) > 0.05 {
		t.Fatalf("unexpected temperature: %.2f", r.TemperatureC)
	}
	if math.Abs(r.HumidityPct-60.0) > 0.1 {
		t.Fatalf("unexpected humidity: %.2f", r.HumidityPct)
	}
	if r.DewPointC < 15.0 || r.DewPointC > 18.0 {
		t.Fatalf("unexpected dew point: %.2f", r.DewPointC)
	}
}

func TestDecodeSHT45FrameRejectsBadCRC(t *testing.T) {
	frame := []byte{0x66, 0x66, 0x00, 0x87, 0x2B, 0x00}
	if _, err := DecodeSHT45Frame(frame, time.Now()); err == nil {
		t.Fatal("expected CRC error for corrupted frame")
	}
}
