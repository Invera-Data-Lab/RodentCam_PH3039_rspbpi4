package sysinfo

// Raspberry Pi health metrics for the System tab: CPU usage, temperature and
// clock speed, load, memory, swap, storage, uptime and the firmware's
// throttling / under-voltage flags, plus a short history for trend lines.
// Everything is read from /proc and /sys (no root needed).

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Health is one reading.
type Health struct {
	Time       string    `json:"time"`
	Cores      int       `json:"cores"`
	CPUPercent *float64  `json:"cpuPercent,omitempty"` // over the last sample interval
	CPUTempC   *float64  `json:"cpuTempC,omitempty"`
	CPUFreqMHz *float64  `json:"cpuFreqMHz,omitempty"`
	CPUMaxMHz  *float64  `json:"cpuMaxMHz,omitempty"`
	Load1      float64   `json:"load1"`
	Load5      float64   `json:"load5"`
	Load15     float64   `json:"load15"`
	MemTotal   uint64    `json:"memTotalBytes"`
	MemUsed    uint64    `json:"memUsedBytes"` // total - available
	SwapTotal  uint64    `json:"swapTotalBytes"`
	SwapUsed   uint64    `json:"swapUsedBytes"`
	Disks      []Disk    `json:"disks"`
	UptimeSec  float64   `json:"uptimeSec"`
	Throttled  *Throttle `json:"throttled,omitempty"`
}

// Disk is the usage of one filesystem.
type Disk struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	Total uint64 `json:"totalBytes"`
	Used  uint64 `json:"usedBytes"`
	Free  uint64 `json:"freeBytes"`
}

// Throttle decodes the firmware's get_throttled bit field.
type Throttle struct {
	Raw                 string `json:"raw"`
	UnderVoltageNow     bool   `json:"underVoltageNow"`
	FreqCappedNow       bool   `json:"freqCappedNow"`
	ThrottledNow        bool   `json:"throttledNow"`
	SoftTempLimitNow    bool   `json:"softTempLimitNow"`
	UnderVoltageOccured bool   `json:"underVoltageOccurred"`
	FreqCappedOccurred  bool   `json:"freqCappedOccurred"`
	ThrottledOccurred   bool   `json:"throttledOccurred"`
	SoftTempOccurred    bool   `json:"softTempLimitOccurred"`
}

// Point is one history sample for the trend lines.
type Point struct {
	T          int64    `json:"t"` // unix ms
	CPUPercent *float64 `json:"cpu,omitempty"`
	CPUTempC   *float64 `json:"temp,omitempty"`
	MemPercent float64  `json:"mem"`
}

// ---- parsers (pure, tested) ----------------------------------------------

// cpuTimes returns total and idle jiffies from the "cpu " line of /proc/stat.
func parseCPUStat(b []byte) (total, idle uint64, err error) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 5 || f[0] != "cpu" {
			continue
		}
		var vals []uint64
		for _, s := range f[1:] {
			v, perr := strconv.ParseUint(s, 10, 64)
			if perr != nil {
				return 0, 0, perr
			}
			vals = append(vals, v)
		}
		for i, v := range vals {
			if i == 8 || i == 9 { // guest, guest_nice are already in user/nice
				continue
			}
			total += v
		}
		idle = vals[3]
		if len(vals) > 4 {
			idle += vals[4] // iowait
		}
		return total, idle, nil
	}
	return 0, 0, fmt.Errorf("no cpu line in /proc/stat")
}

func cpuPercent(prevTotal, prevIdle, total, idle uint64) *float64 {
	if total <= prevTotal {
		return nil
	}
	dt := float64(total - prevTotal)
	di := float64(idle - prevIdle)
	p := (dt - di) / dt * 100
	if p < 0 {
		p = 0
	}
	if p > 100 {
		p = 100
	}
	return &p
}

// parseMeminfo returns MemTotal, MemAvailable, SwapTotal, SwapFree in bytes.
func parseMeminfo(b []byte) (memTotal, memAvail, swapTotal, swapFree uint64) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 {
			continue
		}
		v, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			continue
		}
		v *= 1024 // kB
		switch f[0] {
		case "MemTotal:":
			memTotal = v
		case "MemAvailable:":
			memAvail = v
		case "SwapTotal:":
			swapTotal = v
		case "SwapFree:":
			swapFree = v
		}
	}
	return
}

// parseUptime reads the first field of /proc/uptime ("12345.67 45678.90").
func parseUptime(b []byte) float64 {
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

func parseLoadavg(b []byte) (l1, l5, l15 float64) {
	f := strings.Fields(string(b))
	if len(f) >= 3 {
		l1, _ = strconv.ParseFloat(f[0], 64)
		l5, _ = strconv.ParseFloat(f[1], 64)
		l15, _ = strconv.ParseFloat(f[2], 64)
	}
	return
}

// decodeThrottled parses "throttled=0x50005" or a bare hex value.
func decodeThrottled(s string) (*Throttle, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "throttled=")
	v, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(s), "0x"), 16, 32)
	if err != nil {
		return nil, err
	}
	bit := func(n uint) bool { return v&(1<<n) != 0 }
	return &Throttle{
		Raw:                 fmt.Sprintf("0x%x", v),
		UnderVoltageNow:     bit(0),
		FreqCappedNow:       bit(1),
		ThrottledNow:        bit(2),
		SoftTempLimitNow:    bit(3),
		UnderVoltageOccured: bit(16),
		FreqCappedOccurred:  bit(17),
		ThrottledOccurred:   bit(18),
		SoftTempOccurred:    bit(19),
	}, nil
}

// ---- readers --------------------------------------------------------------

func readFloat(path string, scale float64) *float64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if err != nil {
		return nil
	}
	v *= scale
	return &v
}

func readThrottled() *Throttle {
	// Newer kernels expose it in sysfs (no special rights); fall back to vcgencmd.
	if b, err := os.ReadFile("/sys/devices/platform/soc/soc:firmware/get_throttled"); err == nil {
		if t, err := decodeThrottled(string(b)); err == nil {
			return t
		}
	}
	if out, err := exec.Command("vcgencmd", "get_throttled").Output(); err == nil {
		if t, err := decodeThrottled(string(out)); err == nil {
			return t
		}
	}
	return nil
}

func diskUsage(label, path string) (Disk, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Disk{}, false
	}
	total := st.Blocks * uint64(st.Bsize)
	free := st.Bavail * uint64(st.Bsize)
	used := total - st.Bfree*uint64(st.Bsize)
	return Disk{Label: label, Path: path, Total: total, Used: used, Free: free}, true
}

// ---- sampler --------------------------------------------------------------

// Sampler takes a reading every interval and keeps the last N points.
type Sampler struct {
	disks [][2]string // label, path
	keep  int

	mu        sync.RWMutex
	last      Health
	history   []Point
	prevTotal uint64
	prevIdle  uint64
}

// NewSampler watches the given filesystems (label, path pairs) and keeps
// `keep` history points.
func NewSampler(keep int, disks ...[2]string) *Sampler {
	if keep <= 0 {
		keep = 180
	}
	return &Sampler{disks: disks, keep: keep}
}

func (s *Sampler) sample() {
	h := Health{Time: time.Now().Format(time.RFC3339), Cores: runtime.NumCPU()}

	if b, err := os.ReadFile("/proc/stat"); err == nil {
		if total, idle, err := parseCPUStat(b); err == nil {
			s.mu.RLock()
			pt, pi := s.prevTotal, s.prevIdle
			s.mu.RUnlock()
			if pt > 0 {
				h.CPUPercent = cpuPercent(pt, pi, total, idle)
			}
			s.mu.Lock()
			s.prevTotal, s.prevIdle = total, idle
			s.mu.Unlock()
		}
	}
	h.CPUTempC = readFloat("/sys/class/thermal/thermal_zone0/temp", 1.0/1000)
	h.CPUFreqMHz = readFloat("/sys/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq", 1.0/1000)
	h.CPUMaxMHz = readFloat("/sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq", 1.0/1000)
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		h.Load1, h.Load5, h.Load15 = parseLoadavg(b)
	}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		mt, ma, st, sf := parseMeminfo(b)
		h.MemTotal, h.SwapTotal = mt, st
		if mt >= ma {
			h.MemUsed = mt - ma
		}
		if st >= sf {
			h.SwapUsed = st - sf
		}
	}
	if bu, err := os.ReadFile("/proc/uptime"); err == nil {
		h.UptimeSec = parseUptime(bu)
	}
	seen := map[uint64]bool{}
	for _, d := range s.disks {
		if du, ok := diskUsage(d[0], d[1]); ok && !seen[du.Total^du.Used] {
			seen[du.Total^du.Used] = true // same filesystem listed twice
			h.Disks = append(h.Disks, du)
		}
	}
	h.Throttled = readThrottled()

	p := Point{T: time.Now().UnixMilli(), CPUPercent: h.CPUPercent, CPUTempC: h.CPUTempC}
	if h.MemTotal > 0 {
		p.MemPercent = float64(h.MemUsed) / float64(h.MemTotal) * 100
	}
	s.mu.Lock()
	s.last = h
	s.history = append(s.history, p)
	if len(s.history) > s.keep {
		s.history = s.history[len(s.history)-s.keep:]
	}
	s.mu.Unlock()
}

// Start samples every interval until stop is closed.
func (s *Sampler) Start(interval time.Duration, stop <-chan struct{}) {
	go func() {
		s.sample()
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				s.sample()
			case <-stop:
				return
			}
		}
	}()
}

// Snapshot returns the latest reading and a copy of the history.
func (s *Sampler) Snapshot() (Health, []Point) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	h := make([]Point, len(s.history))
	copy(h, s.history)
	return s.last, h
}
