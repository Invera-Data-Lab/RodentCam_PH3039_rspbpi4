package audiomoth

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestParseAudioMothHIDPackets(t *testing.T) {
	// UID packet: 0x03 followed by 8 bytes little-endian
	uidPkt := []byte{msgGetUID, 0xF2, 0xA1, 0x37, 0x60, 0x05, 0x44, 0xE1, 0x24}
	uid, err := ParseUID(uidPkt)
	if err != nil || uid != "24E144056037A1F2" {
		t.Fatalf("unexpected UID: %q err=%v", uid, err)
	}

	// Time packet
	timePkt := make([]byte, 5)
	timePkt[0] = msgGetTime
	binary.LittleEndian.PutUint32(timePkt[1:5], 1797400000)
	ts, err := ParseTime(timePkt)
	if err != nil || ts != 1797400000 {
		t.Fatalf("unexpected time: %d err=%v", ts, err)
	}

	// Battery packet: code 9 -> 4.4 V, code 15 -> > 4.9 V
	if code, label, err := ParseBattery([]byte{msgGetBattery, 9}); err != nil || code != 9 || label != "4.4 V" {
		t.Fatalf("unexpected battery(9): %d %q %v", code, label, err)
	}
	if _, label, err := ParseBattery([]byte{msgGetBattery, 15}); err != nil || label != "> 4.9 V (USB / Full)" {
		t.Fatalf("unexpected battery(15): %q %v", label, err)
	}

	// Firmware version & description
	if ver, err := ParseFirmwareVersion([]byte{msgGetFirmwareVersion, 1, 8, 1}); err != nil || ver != "1.8.1" {
		t.Fatalf("unexpected version: %q %v", ver, err)
	}
	descPkt := append([]byte{msgGetFirmwareDescription}, []byte("AudioMoth-Firmware-Basic\x00\x00\x00")...)
	if desc, err := ParseFirmwareDescription(descPkt); err != nil || desc != "AudioMoth-Firmware-Basic" {
		t.Fatalf("unexpected desc: %q %v", desc, err)
	}
}

func TestAnalyzeWAV16PCM(t *testing.T) {
	// Synthesize a tiny 48kHz mono 16-bit WAV containing a 1kHz sine at 0.5 amplitude
	const sr = 48000
	const n = 480
	dataSize := n * 2
	wav := make([]byte, 44+dataSize)
	copy(wav[0:4], "RIFF")
	binary.LittleEndian.PutUint32(wav[4:8], uint32(36+dataSize))
	copy(wav[8:12], "WAVE")
	copy(wav[12:16], "fmt ")
	binary.LittleEndian.PutUint32(wav[16:20], 16)
	binary.LittleEndian.PutUint16(wav[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(wav[22:24], 1) // mono
	binary.LittleEndian.PutUint32(wav[24:28], sr)
	binary.LittleEndian.PutUint32(wav[28:32], sr*2)
	binary.LittleEndian.PutUint16(wav[32:34], 2)
	binary.LittleEndian.PutUint16(wav[34:36], 16)
	copy(wav[36:40], "data")
	binary.LittleEndian.PutUint32(wav[40:44], uint32(dataSize))
	for i := 0; i < n; i++ {
		val := int16(0.5 * 32767.0 * math.Sin(2*math.Pi*1000.0*float64(i)/float64(sr)))
		binary.LittleEndian.PutUint16(wav[44+i*2:44+i*2+2], uint16(val))
	}

	peak, rms, bars, gotSR, err := AnalyzeWAV16PCM(wav)
	if err != nil {
		t.Fatalf("AnalyzeWAV16PCM failed: %v", err)
	}
	if gotSR != sr || len(bars) != 80 {
		t.Fatalf("unexpected sr=%d bars=%d", gotSR, len(bars))
	}
	if peak < -7.0 || peak > -5.5 || rms < -10.0 || rms > -8.0 {
		t.Fatalf("unexpected dBFS: peak=%.1f rms=%.1f", peak, rms)
	}
}
