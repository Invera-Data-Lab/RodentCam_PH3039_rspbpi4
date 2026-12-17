//go:build linux

package audiomoth

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type hidMatch struct {
	devPath string
	vid     string
	pid     string
	product string
}

// findAudioMothHID scans `/sys/class/hidraw/hidraw*` for Open Acoustic Devices AudioMoth.
func findAudioMothHID() *hidMatch {
	entries, err := os.ReadDir("/sys/class/hidraw")
	if err != nil {
		return nil
	}
	for _, e := range entries {
		name := e.Name()
		ueventPath := filepath.Join("/sys/class/hidraw", name, "device", "uevent")
		raw, err := os.ReadFile(ueventPath)
		if err != nil {
			continue
		}
		text := string(raw)
		lower := strings.ToLower(text)

		var product string
		var vid, pid string
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(line, "HID_NAME=") {
				product = strings.TrimSpace(strings.TrimPrefix(line, "HID_NAME="))
			} else if strings.HasPrefix(line, "HID_ID=") {
				// Format: 0003:000016D0:000006F3
				parts := strings.Split(strings.TrimPrefix(line, "HID_ID="), ":")
				if len(parts) == 3 {
					vid = strings.ToLower(strings.TrimLeft(parts[1], "0"))
					pid = strings.ToLower(strings.TrimLeft(parts[2], "0"))
					if len(vid) < 4 {
						vid = strings.Repeat("0", 4-len(vid)) + vid
					}
					if len(pid) < 4 {
						pid = strings.Repeat("0", 4-len(pid)) + pid
					}
				}
			}
		}

		isMatch := (vid == VendorIDOpenAcoustic && pid == ProductIDAudioMoth) ||
			strings.Contains(lower, "audiomoth")
		if isMatch {
			return &hidMatch{
				devPath: filepath.Join("/dev", name),
				vid:     vid,
				pid:     pid,
				product: product,
			}
		}
	}
	return nil
}

// findAudioMothALSA checks `/proc/asound/cards` for AudioMoth in USB Microphone firmware mode.
func findAudioMothALSA() (cardSpec string, cardLabel string) {
	raw, err := os.ReadFile("/proc/asound/cards")
	if err != nil {
		return "", ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.Contains(strings.ToLower(line), "audiomoth") {
			fields := strings.Fields(line)
			if len(fields) > 0 {
				num := fields[0]
				return fmt.Sprintf("plughw:%s,0", num), strings.TrimSpace(line)
			}
		}
	}
	return "", ""
}

// hidExchange sends one 64-byte AudioMoth HID command (prefixed with report ID 0x00) and reads the 64-byte reply.
func hidExchange(devPath string, payload []byte, timeout time.Duration) ([]byte, error) {
	fd, err := syscall.Open(devPath, syscall.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", devPath, err)
	}
	defer syscall.Close(fd)

	// Drain any stale unread HID packets
	drain := make([]byte, 64)
	for i := 0; i < 4; i++ {
		n, _ := syscall.Read(fd, drain)
		if n <= 0 {
			break
		}
	}

	// Report ID 0x00 + 64-byte HID payload
	out := make([]byte, hidPacketSize+1)
	copy(out[1:], payload)
	if _, err := syscall.Write(fd, out); err != nil {
		return nil, fmt.Errorf("hid write failed: %w", err)
	}

	resp := make([]byte, hidPacketSize)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		n, err := syscall.Read(fd, resp)
		if n > 0 {
			return resp[:n], nil
		}
		if err != nil && err != syscall.EAGAIN && err != syscall.EINTR {
			return nil, fmt.Errorf("hid read failed: %w", err)
		}
		time.Sleep(15 * time.Millisecond)
	}
	return nil, fmt.Errorf("timeout waiting for AudioMoth HID response")
}

func (m *Monitor) pollLocked() Status {
	st := Status{
		Mode:      "Offline",
		UpdatedAt: time.Now().Format(time.RFC3339),
	}

	hid := findAudioMothHID()
	alsaDev, alsaLabel := findAudioMothALSA()
	if alsaDev != "" {
		st.ALSAAvailable = true
		st.ALSACard = alsaLabel
	}

	if hid == nil && !st.ALSAAvailable {
		st.Error = "AudioMoth not detected on USB. Set side switch to USB/OFF and use a micro-USB data cable."
		return st
	}

	st.Connected = true
	if hid != nil && st.ALSAAvailable {
		st.Mode = "USB HID + Microphone"
	} else if hid != nil {
		st.Mode = "USB HID"
	} else {
		st.Mode = "USB Microphone"
	}

	if hid != nil {
		st.HidDevice = hid.devPath
		st.USBID = fmt.Sprintf("%s:%s", hid.vid, hid.pid)
		st.Product = hid.product

		if pkt, err := hidExchange(hid.devPath, []byte{msgGetUID}, 800*time.Millisecond); err == nil {
			if uid, err := ParseUID(pkt); err == nil {
				st.UID = uid
			}
		} else {
			st.Error = fmt.Sprintf("Detected %s (%s) but could not open HID: %v (check udev/plugdev permissions)", hid.devPath, st.USBID, err)
			return st
		}

		if pkt, err := hidExchange(hid.devPath, []byte{msgGetFirmwareVersion}, 800*time.Millisecond); err == nil {
			if v, err := ParseFirmwareVersion(pkt); err == nil {
				st.FirmwareVersion = v
			}
		}
		if pkt, err := hidExchange(hid.devPath, []byte{msgGetFirmwareDescription}, 800*time.Millisecond); err == nil {
			if desc, err := ParseFirmwareDescription(pkt); err == nil {
				st.FirmwareDesc = desc
			}
		}
		if pkt, err := hidExchange(hid.devPath, []byte{msgGetBattery}, 800*time.Millisecond); err == nil {
			if code, label, err := ParseBattery(pkt); err == nil {
				st.BatteryCode = &code
				st.BatteryState = label
			}
		}
		if pkt, err := hidExchange(hid.devPath, []byte{msgGetTime}, 800*time.Millisecond); err == nil {
			if unixSec, err := ParseTime(pkt); err == nil {
				st.DeviceUnix = unixSec
				if unixSec > 0 {
					t := time.Unix(int64(unixSec), 0).UTC()
					st.DeviceTimeUTC = t.Format("2006-01-02 15:04:05 UTC")
					drift := int64(unixSec) - time.Now().UTC().Unix()
					st.ClockDriftSec = &drift
				} else {
					st.DeviceTimeUTC = "Not set (1970)"
				}
			}
		}
	}

	return st
}

func (m *Monitor) syncTimeLocked(nowUTC time.Time) error {
	hid := findAudioMothHID()
	if hid == nil {
		return fmt.Errorf("AudioMoth HID device not found (set switch to USB/OFF)")
	}
	payload := make([]byte, 5)
	payload[0] = msgSetTime
	binary.LittleEndian.PutUint32(payload[1:5], uint32(nowUTC.Unix()))
	pkt, err := hidExchange(hid.devPath, payload, 1200*time.Millisecond)
	if err != nil {
		return err
	}
	if _, err := ParseTime(pkt); err != nil {
		return fmt.Errorf("unexpected AudioMoth SET_TIME reply: %w", err)
	}
	return nil
}

func (m *Monitor) recordSampleLocked(durationSec int) (AudioSampleResult, error) {
	alsaDev, _ := findAudioMothALSA()
	if alsaDev == "" {
		return AudioSampleResult{}, fmt.Errorf("AudioMoth is not in USB Microphone (ALSA) mode — standard AudioMoth firmware uses USB HID for configuration/time sync and records directly to its own microSD card")
	}
	if err := os.MkdirAll(m.audioDir, 0o755); err != nil {
		return AudioSampleResult{}, err
	}

	fileName := fmt.Sprintf("audiomoth_%s.wav", time.Now().Format("2006-01-02_15-04-05"))
	fullPath := filepath.Join(m.audioDir, fileName)

	cmd := exec.Command(
		"arecord",
		"-D", alsaDev,
		"-f", "S16_LE",
		"-c", "1",
		"-r", "48000",
		"-d", fmt.Sprintf("%d", durationSec),
		fullPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return AudioSampleResult{}, fmt.Errorf("arecord failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	raw, err := os.ReadFile(fullPath)
	if err != nil {
		return AudioSampleResult{}, err
	}
	peak, rms, bars, sr, err := AnalyzeWAV16PCM(raw)
	if err != nil {
		return AudioSampleResult{}, err
	}

	return AudioSampleResult{
		FileName:   fileName,
		DurationS:  durationSec,
		SampleRate: sr,
		PeakDBFS:   peak,
		RMSDBFS:    rms,
		Waveform:   bars,
		CapturedAt: time.Now().Format(time.RFC3339),
	}, nil
}
