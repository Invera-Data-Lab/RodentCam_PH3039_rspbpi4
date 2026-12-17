package gsm

import "testing"

func TestBusyMonitorNeverTouchesSerial(t *testing.T) {
	m := NewMonitor("/dev/does-not-exist-ttyUSB9", "+94700000000")
	m.SetBusyCheck(func() (bool, string) { return true, "in use by uploader" })

	m.PollOnce()
	st := m.Snapshot()
	if !st.InUse || st.Error != "in use by uploader" || st.Connected {
		t.Fatalf("busy poll should report in-use without connecting, got %+v", st)
	}
	if _, err := m.SendSMS("+94700000000", "hello"); err == nil {
		t.Fatal("SendSMS must refuse while the modem is busy")
	}
}
