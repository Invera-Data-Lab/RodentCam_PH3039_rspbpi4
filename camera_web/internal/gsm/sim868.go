package gsm

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	DefaultDevice    = "/dev/ttyUSB0"
	DefaultBaud      = 115200
	MaxSMSWords      = 20
	MinSignalRSSI    = 10 // SENTINEL-RAT protocol minimum recommended CSQ (0-31)
	maxSMSHistoryLen = 15
)

// GPSInfo holds parsed GNSS data from SIM868 `AT+CGNSINF`.
type GPSInfo struct {
	Powered        bool     `json:"powered"`
	HasFix         bool     `json:"hasFix"`
	UTCTime        string   `json:"utcTime,omitempty"`
	Latitude       *float64 `json:"latitude,omitempty"`
	Longitude      *float64 `json:"longitude,omitempty"`
	AltitudeM      *float64 `json:"altitudeM,omitempty"`
	SpeedKmh       *float64 `json:"speedKmh,omitempty"`
	HDOP           *float64 `json:"hdop,omitempty"`
	SatsInView     int      `json:"satsInView"`
	SatsUsed       int      `json:"satsUsed"`
	RawLine        string   `json:"rawLine,omitempty"`
}

// SMSRecord tracks diagnostic SMS messages sent from the UI.
type SMSRecord struct {
	Timestamp string `json:"timestamp"`
	To        string `json:"to"`
	Message   string `json:"message"`
	Words     int    `json:"words"`
	Reference string `json:"reference,omitempty"`
	Success   bool   `json:"success"`
	Error     string `json:"error,omitempty"`
}

// Status represents complete SIM868 GSM + GPS diagnostics exposed to `/api/gsm`.
type Status struct {
	Connected       bool        `json:"connected"`
	Device          string      `json:"device"`
	Model           string      `json:"model,omitempty"`
	IMEI            string      `json:"imei,omitempty"`
	SIMNumber       string      `json:"simNumber,omitempty"`
	SIMStatus       string      `json:"simStatus,omitempty"`
	Operator        string      `json:"operator,omitempty"`
	Registration    string      `json:"registration,omitempty"`
	Registered      bool        `json:"registered"`
	SignalRSSI      int         `json:"signalRssi"`      // 0..31, or 99 = unknown/no signal
	SignalDBm       *int        `json:"signalDbm,omitempty"`
	SignalPercent   int         `json:"signalPercent"`   // 0..100
	SignalOK        bool        `json:"signalOk"`        // rssi >= 10 && rssi <= 31
	GPS             GPSInfo     `json:"gps"`
	UpdatedAt       string      `json:"updatedAt,omitempty"`
	Error           string      `json:"error,omitempty"`
	InUse           bool        `json:"inUse,omitempty"` // modem owned by another program; not polled
	RecentSMS       []SMSRecord `json:"recentSms,omitempty"`
}

// ValidateSMS enforces clean recipient numbers and the strict 20-word message limit.
func ValidateSMS(to, msg string) (cleanTo string, cleanMsg string, wordCount int, err error) {
	cleanTo = strings.TrimSpace(to)
	cleanTo = strings.ReplaceAll(cleanTo, " ", "")
	cleanTo = strings.ReplaceAll(cleanTo, "-", "")
	if len(cleanTo) < 7 || len(cleanTo) > 16 {
		return "", "", 0, fmt.Errorf("recipient phone number must be 7-16 digits (e.g. +94768728494)")
	}
	for i, r := range cleanTo {
		if i == 0 && r == '+' {
			continue
		}
		if r < '0' || r > '9' {
			return "", "", 0, fmt.Errorf("invalid character %q in phone number", r)
		}
	}

	// Collapse whitespace/newlines so no AT/Ctrl+Z control bytes can sneak in
	words := strings.Fields(msg)
	wordCount = len(words)
	if wordCount == 0 {
		return "", "", 0, fmt.Errorf("SMS message cannot be empty")
	}
	if wordCount > MaxSMSWords {
		return "", "", wordCount, fmt.Errorf("SMS message exceeds %d-word limit (%d words)", MaxSMSWords, wordCount)
	}
	cleanMsg = strings.Join(words, " ")
	for _, r := range cleanMsg {
		if r < 32 || r == 127 {
			return "", "", wordCount, fmt.Errorf("SMS message contains unsupported control characters")
		}
	}
	return cleanTo, cleanMsg, wordCount, nil
}

// ParseCSQ parses `+CSQ: <rssi>,<ber>` into RSSI (0..31 or 99), dBm, and percentage.
func ParseCSQ(resp string) (rssi int, dbm *int, pct int, ok bool) {
	rssi = 99
	for _, line := range strings.Split(resp, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "+CSQ:") {
			continue
		}
		val := strings.TrimSpace(strings.TrimPrefix(line, "+CSQ:"))
		parts := strings.Split(val, ",")
		if len(parts) < 1 {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil {
			continue
		}
		rssi = n
		if n >= 0 && n <= 31 {
			d := -113 + 2*n
			dbm = &d
			pct = int(float64(n) / 31.0 * 100.0)
			ok = n >= MinSignalRSSI
		}
		return rssi, dbm, pct, ok
	}
	return 99, nil, 0, false
}

// ParseCREG parses `+CREG: <n>,<stat>` into a human-readable registration status.
func ParseCREG(resp string) (label string, registered bool) {
	for _, line := range strings.Split(resp, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "+CREG:") {
			continue
		}
		val := strings.TrimSpace(strings.TrimPrefix(line, "+CREG:"))
		parts := strings.Split(val, ",")
		statStr := strings.TrimSpace(parts[0])
		if len(parts) >= 2 {
			statStr = strings.TrimSpace(parts[1])
		}
		switch statStr {
		case "0":
			return "Not searching", false
		case "1":
			return "Registered (Home)", true
		case "2":
			return "Searching...", false
		case "3":
			return "Registration denied", false
		case "5":
			return "Registered (Roaming)", true
		default:
			return "Unknown (" + statStr + ")", false
		}
	}
	return "Unknown", false
}

// ParseCPIN extracts SIM readiness from `+CPIN: READY`.
func ParseCPIN(resp string) string {
	for _, line := range strings.Split(resp, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "+CPIN:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "+CPIN:"))
		}
	}
	if strings.Contains(resp, "ERROR") {
		return "SIM not detected"
	}
	return "Unknown"
}

// ParseCOPS extracts the carrier name from `+COPS: 0,0,"Dialog"`.
func ParseCOPS(resp string) string {
	for _, line := range strings.Split(resp, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "+COPS:") {
			continue
		}
		first := strings.IndexByte(line, '"')
		last := strings.LastIndexByte(line, '"')
		if first >= 0 && last > first {
			return strings.TrimSpace(line[first+1 : last])
		}
	}
	return ""
}

// ParseCGNSINF parses a SIM868 `+CGNSINF:` response line.
func ParseCGNSINF(resp string) GPSInfo {
	info := GPSInfo{}
	for _, line := range strings.Split(resp, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "+CGNSINF:") {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(line, "+CGNSINF:"))
		info.RawLine = raw
		f := strings.Split(raw, ",")
		if len(f) < 2 {
			return info
		}
		info.Powered = strings.TrimSpace(f[0]) == "1"
		info.HasFix = strings.TrimSpace(f[1]) == "1"

		if len(f) > 2 && len(strings.TrimSpace(f[2])) >= 14 {
			t := strings.TrimSpace(f[2])
			info.UTCTime = fmt.Sprintf("%s-%s-%s %s:%s:%s UTC",
				t[0:4], t[4:6], t[6:8], t[8:10], t[10:12], t[12:14])
		}
		if len(f) > 4 {
			if lat, err := strconv.ParseFloat(strings.TrimSpace(f[3]), 64); err == nil && (lat != 0 || info.HasFix) {
				info.Latitude = &lat
			}
			if lon, err := strconv.ParseFloat(strings.TrimSpace(f[4]), 64); err == nil && (lon != 0 || info.HasFix) {
				info.Longitude = &lon
			}
		}
		if len(f) > 5 {
			if alt, err := strconv.ParseFloat(strings.TrimSpace(f[5]), 64); err == nil {
				info.AltitudeM = &alt
			}
		}
		if len(f) > 6 {
			if spd, err := strconv.ParseFloat(strings.TrimSpace(f[6]), 64); err == nil {
				info.SpeedKmh = &spd
			}
		}
		if len(f) > 10 {
			if hdop, err := strconv.ParseFloat(strings.TrimSpace(f[10]), 64); err == nil {
				info.HDOP = &hdop
			}
		}
		if len(f) > 14 {
			if n, err := strconv.Atoi(strings.TrimSpace(f[14])); err == nil {
				info.SatsInView = n
			}
		}
		if len(f) > 15 {
			gpsUsed, _ := strconv.Atoi(strings.TrimSpace(f[15]))
			gloUsed := 0
			if len(f) > 16 {
				gloUsed, _ = strconv.Atoi(strings.TrimSpace(f[16]))
			}
			info.SatsUsed = gpsUsed + gloUsed
		}
		return info
	}
	return info
}

func extractFirstDataLine(resp string) string {
	for _, line := range strings.Split(resp, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == "OK" || line == "ERROR" || strings.HasPrefix(line, "AT") {
			continue
		}
		return line
	}
	return ""
}

// Monitor manages serialized access to `/dev/ttyUSB0` for polling diagnostics and sending SMS.
type Monitor struct {
	device       string
	simNumber    string
	serialMu     sync.Mutex // guards physical serial port access
	stateMu      sync.RWMutex
	status       Status
	recentSMS    []SMSRecord
	gnssInitDone bool

	// busy, if set, reports that another program owns the modem (e.g. the
	// Rodent-client uploader). While busy, the monitor never opens the serial
	// port: two programs sending AT commands on one line corrupt each other.
	busy func() (bool, string)

	// lockPath, if set, is Rodent-client's modem lock file. Instead of staying away from
	// the modem altogether while the uploader runs, the monitor then takes the lock for
	// each short job (a poll, an SMS) and waits its turn between the uploader's jobs.
	lockPath string
}

// lockWait is how long a poll or SMS waits for the uploader to finish its current job.
// Short on purpose: an upload can last minutes, and the page should say "busy" rather
// than hang.
var lockWait = 4 * time.Second

// SetLockPath makes the monitor share the modem with Rodent-client through its lock
// file (flock), replacing the all-or-nothing busy check.
func (m *Monitor) SetLockPath(path string) { m.lockPath = path }

const modemBusyUploading = "Modem busy: Rodent-client is uploading. The values below are the last ones read; they refresh when the upload is done."


// SetBusyCheck installs a check that, while it returns true, keeps the
// monitor off the serial port. reason is shown to the user.
func (m *Monitor) SetBusyCheck(f func() (busy bool, reason string)) {
	m.busy = f
}

func (m *Monitor) isBusy() (bool, string) {
	if m.busy == nil {
		return false, ""
	}
	return m.busy()
}

func NewMonitor(device, simNumber string) *Monitor {
	if device == "" {
		device = DefaultDevice
	}
	return &Monitor{
		device:    device,
		simNumber: simNumber,
		status: Status{
			Device:     device,
			SIMNumber:  simNumber,
			SignalRSSI: 99,
		},
		recentSMS: make([]SMSRecord, 0, maxSMSHistoryLen),
	}
}

// Start begins periodic SIM868 diagnostics polling until stop is closed.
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

// Snapshot returns the most recent SIM868 diagnostics and sent SMS log.
func (m *Monitor) Snapshot() Status {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	st := m.status
	if len(m.recentSMS) > 0 {
		st.RecentSMS = make([]SMSRecord, len(m.recentSMS))
		copy(st.RecentSMS, m.recentSMS)
	}
	return st
}

// PollOnce queries the SIM868 over serial and updates cached diagnostics.
func (m *Monitor) PollOnce() {
	coordinated := false // holding the uploader's lock: the all-or-nothing check is not needed
	if m.lockPath != "" {
		release, st := acquireModemLock(m.lockPath, lockWait)
		if st == lockBusy {
			m.stateMu.Lock()
			m.status.InUse = true
			m.status.Error = modemBusyUploading
			m.stateMu.Unlock()
			return
		}
		defer release()
		coordinated = st == lockHeld
	}
	if busy, reason := m.isBusy(); busy && !coordinated {
		m.stateMu.Lock()
		m.status = Status{
			Device:     m.device,
			SIMNumber:  m.simNumber,
			SignalRSSI: 99,
			UpdatedAt:  time.Now().Format(time.RFC3339),
			Error:      reason,
			InUse:      true,
		}
		m.stateMu.Unlock()
		return
	}
	m.serialMu.Lock()
	st := m.pollLocked()
	m.serialMu.Unlock()
	st.InUse = false

	m.stateMu.Lock()
	m.status = st
	m.stateMu.Unlock()
}

// SendSMS sends a validated test SMS (max 20 words) through the SIM868 modem.
func (m *Monitor) SendSMS(to, msg string) (SMSRecord, error) {
	cleanTo, cleanMsg, words, err := ValidateSMS(to, msg)
	if err != nil {
		return SMSRecord{}, err
	}

	skipBusyCheck := false
	if m.lockPath != "" {
		release, st := acquireModemLock(m.lockPath, lockWait)
		if st == lockBusy {
			return SMSRecord{}, fmt.Errorf("modem busy: Rodent-client is uploading; try again in a minute")
		}
		defer release()
		skipBusyCheck = st == lockHeld
	}
	if busy, reason := m.isBusy(); busy && !skipBusyCheck {
		return SMSRecord{}, fmt.Errorf("%s", reason)
	}

	m.serialMu.Lock()
	ref, sendErr := m.sendSMSLocked(cleanTo, cleanMsg)
	m.serialMu.Unlock()

	rec := SMSRecord{
		Timestamp: time.Now().Format(time.RFC3339),
		To:        cleanTo,
		Message:   cleanMsg,
		Words:     words,
		Reference: ref,
		Success:   sendErr == nil,
	}
	if sendErr != nil {
		rec.Error = sendErr.Error()
	}

	m.stateMu.Lock()
	m.recentSMS = append([]SMSRecord{rec}, m.recentSMS...)
	if len(m.recentSMS) > maxSMSHistoryLen {
		m.recentSMS = m.recentSMS[:maxSMSHistoryLen]
	}
	m.stateMu.Unlock()

	return rec, sendErr
}
