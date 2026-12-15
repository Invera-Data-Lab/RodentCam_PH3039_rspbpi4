//go:build !linux

package gsm

import (
	"fmt"
	"time"
)

func (m *Monitor) pollLocked() Status {
	return Status{
		Device:     m.device,
		SIMNumber:  m.simNumber,
		SignalRSSI: 99,
		UpdatedAt:  time.Now().Format(time.RFC3339),
		Error:      fmt.Sprintf("SIM868 serial (%s) is only supported on Linux/Raspberry Pi", m.device),
	}
}

func (m *Monitor) sendSMSLocked(to, msg string) (string, error) {
	return "", fmt.Errorf("SIM868 SMS sending is only supported on Linux/Raspberry Pi")
}
