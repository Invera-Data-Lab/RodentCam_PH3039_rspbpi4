//go:build !linux

package audiomoth

import (
	"fmt"
	"time"
)

func (m *Monitor) pollLocked() Status {
	return Status{
		Mode:      "Offline",
		UpdatedAt: time.Now().Format(time.RFC3339),
		Error:     "AudioMoth USB HID/ALSA discovery is only supported on Linux/Raspberry Pi",
	}
}

func (m *Monitor) syncTimeLocked(_ time.Time) error {
	return fmt.Errorf("AudioMoth HID sync is only supported on Linux/Raspberry Pi")
}

func (m *Monitor) recordSampleLocked(_ int) (AudioSampleResult, error) {
	return AudioSampleResult{}, fmt.Errorf("AudioMoth ALSA capture is only supported on Linux/Raspberry Pi")
}
