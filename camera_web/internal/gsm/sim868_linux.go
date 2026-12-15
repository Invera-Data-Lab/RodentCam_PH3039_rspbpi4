//go:build linux

package gsm

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	ioctlTCGETS = 0x5401
	ioctlTCSETS = 0x5402
)

// linuxTermios matches Linux struct termios (x86_64 & arm64).
type linuxTermios struct {
	Iflag  uint32
	Oflag  uint32
	Cflag  uint32
	Lflag  uint32
	Line   uint8
	Cc     [19]uint8
	Ispeed uint32
	Ospeed uint32
}

const (
	csizeCS8 = 0x00000030
	cflagCREAD = 0x00000080
	cflagCLOCAL = 0x00000800
	baudB115200 = 0x00001002
	vminIdx = 6
	vtimeIdx = 5
)

func openSerial115200(dev string) (*os.File, error) {
	fd, err := syscall.Open(dev, syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", dev, err)
	}

	var t linuxTermios
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), ioctlTCGETS, uintptr(unsafe.Pointer(&t))); errno != 0 {
		_ = syscall.Close(fd)
		return nil, fmt.Errorf("tcgets %s: %w", dev, errno)
	}

	t.Iflag = 0
	t.Oflag = 0
	t.Lflag = 0
	t.Cflag = csizeCS8 | cflagCREAD | cflagCLOCAL | baudB115200
	t.Ispeed = baudB115200
	t.Ospeed = baudB115200
	t.Cc[vminIdx] = 0
	t.Cc[vtimeIdx] = 1

	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), ioctlTCSETS, uintptr(unsafe.Pointer(&t))); errno != 0 {
		_ = syscall.Close(fd)
		return nil, fmt.Errorf("tcsets %s: %w", dev, errno)
	}

	// Switch back to blocking mode with VTIME=1 (100ms read timeout)
	if err := syscall.SetNonblock(fd, false); err != nil {
		_ = syscall.Close(fd)
		return nil, err
	}

	return os.NewFile(uintptr(fd), dev), nil
}

func drainSerial(f *os.File) {
	buf := make([]byte, 512)
	deadline := time.Now().Add(80 * time.Millisecond)
	for time.Now().Before(deadline) {
		n, err := f.Read(buf)
		if err != nil || n == 0 {
			break
		}
	}
}

func sendAT(f *os.File, cmd string, timeout time.Duration) (string, error) {
	drainSerial(f)
	if _, err := f.Write([]byte(cmd + "\r\n")); err != nil {
		return "", err
	}
	return readUntil(f, timeout, []string{"\nOK\r", "\nOK\n", "\r\nOK", "ERROR", "+CME ERROR", "+CMS ERROR"})
}

func readUntil(f *os.File, timeout time.Duration, markers []string) (string, error) {
	var out bytes.Buffer
	buf := make([]byte, 256)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		n, err := f.Read(buf)
		if n > 0 {
			out.Write(buf[:n])
			s := out.String()
			for _, m := range markers {
				if strings.Contains(s, m) {
					return s, nil
				}
			}
		}
		if err != nil {
			// With termios VMIN=0, VTIME=1 (100ms), Go's os.File.Read translates a 0-byte
			// kernel read timeout into io.EOF. Keep waiting until the command deadline expires.
			if errors.Is(err, io.EOF) || errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EINTR) {
				continue
			}
			if out.Len() > 0 {
				return out.String(), nil
			}
			return "", err
		}
	}
	return out.String(), nil
}

func (m *Monitor) pollLocked() Status {
	st := Status{
		Device:     m.device,
		SIMNumber:  m.simNumber,
		SignalRSSI: 99,
		UpdatedAt:  time.Now().Format(time.RFC3339),
	}

	f, err := openSerial115200(m.device)
	if err != nil {
		st.Error = fmt.Sprintf("Modem not reachable on %s (%v). Check USB 3.0 cable, Jumper A & PWRKEY.", m.device, err)
		return st
	}
	defer f.Close()

	// Disable command echo quietly & verify link
	_, _ = sendAT(f, "ATE0", 600*time.Millisecond)
	resp, err := sendAT(f, "AT", 1200*time.Millisecond)
	if err != nil || !strings.Contains(resp, "OK") {
		st.Error = fmt.Sprintf("No AT response on %s — press the SIM868 PWRKEY button for 2 seconds.", m.device)
		return st
	}
	st.Connected = true

	if r, err := sendAT(f, "ATI", 800*time.Millisecond); err == nil {
		st.Model = extractFirstDataLine(r)
	}
	if r, err := sendAT(f, "AT+GSN", 800*time.Millisecond); err == nil {
		st.IMEI = extractFirstDataLine(r)
	}
	if r, err := sendAT(f, "AT+CPIN?", 800*time.Millisecond); err == nil {
		st.SIMStatus = ParseCPIN(r)
	}
	if r, err := sendAT(f, "AT+CSQ", 800*time.Millisecond); err == nil {
		st.SignalRSSI, st.SignalDBm, st.SignalPercent, st.SignalOK = ParseCSQ(r)
	}
	if r, err := sendAT(f, "AT+CREG?", 800*time.Millisecond); err == nil {
		st.Registration, st.Registered = ParseCREG(r)
	}
	if r, err := sendAT(f, "AT+COPS?", 1000*time.Millisecond); err == nil {
		st.Operator = ParseCOPS(r)
	}

	// Ensure GNSS power is turned ON once
	if !m.gnssInitDone {
		if r, err := sendAT(f, "AT+CGNSPWR=1", 1000*time.Millisecond); err == nil && strings.Contains(r, "OK") {
			m.gnssInitDone = true
		}
	}
	if r, err := sendAT(f, "AT+CGNSINF", 1000*time.Millisecond); err == nil {
		st.GPS = ParseCGNSINF(r)
		if !st.GPS.Powered {
			_, _ = sendAT(f, "AT+CGNSPWR=1", 1000*time.Millisecond)
		}
	}

	return st
}

func (m *Monitor) sendSMSLocked(to, msg string) (string, error) {
	f, err := openSerial115200(m.device)
	if err != nil {
		return "", fmt.Errorf("failed opening %s: %w", m.device, err)
	}
	defer f.Close()

	_, _ = sendAT(f, "ATE0", 600*time.Millisecond)
	_, _ = sendAT(f, "AT+CMEE=2", 600*time.Millisecond)
	if r, err := sendAT(f, "AT+CMGF=1", 1500*time.Millisecond); err != nil || !strings.Contains(r, "OK") {
		return "", fmt.Errorf("failed setting SMS text mode (AT+CMGF=1): %s", strings.TrimSpace(r))
	}
	_, _ = sendAT(f, `AT+CSCS="GSM"`, 800*time.Millisecond)

	drainSerial(f)
	if _, err := f.Write([]byte(fmt.Sprintf("AT+CMGS=\"%s\"\r", to))); err != nil {
		return "", err
	}
	prompt, err := readUntil(f, 4*time.Second, []string{">", "ERROR", "+CMS ERROR"})
	if err != nil || !strings.Contains(prompt, ">") {
		// Abort any stuck prompt with ESC
		_, _ = f.Write([]byte{0x1B})
		return "", fmt.Errorf("modem did not return SMS prompt '>': %s", strings.TrimSpace(prompt))
	}

	// Write message + Ctrl+Z (0x1A)
	payload := append([]byte(msg), 0x1A)
	if _, err := f.Write(payload); err != nil {
		return "", err
	}

	resp, err := readUntil(f, 25*time.Second, []string{"+CMGS:", "ERROR", "+CMS ERROR"})
	if err != nil {
		return "", fmt.Errorf("SMS send timeout/error: %w", err)
	}
	if strings.Contains(resp, "ERROR") {
		return "", fmt.Errorf("modem rejected SMS: %s", strings.TrimSpace(resp))
	}
	if !strings.Contains(resp, "+CMGS:") {
		return "", fmt.Errorf("no SMS confirmation (+CMGS) received: %s", strings.TrimSpace(resp))
	}

	// Extract reference number from `+CMGS: <mr>`
	ref := ""
	for _, line := range strings.Split(resp, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "+CMGS:") {
			ref = strings.TrimSpace(strings.TrimPrefix(line, "+CMGS:"))
			break
		}
	}
	return ref, nil
}
