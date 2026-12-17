package sysinfo

import (
	"math"
	"testing"
)

func TestParseCPUStatAndPercent(t *testing.T) {
	a := []byte("cpu  100 0 100 700 100 0 0 0 0 0\ncpu0 1 2 3 4\n")
	b := []byte("cpu  150 0 150 750 150 0 0 0 0 0\n")
	t1, i1, err := parseCPUStat(a)
	if err != nil || t1 != 1000 || i1 != 800 {
		t.Fatalf("first sample: total=%d idle=%d err=%v", t1, i1, err)
	}
	t2, i2, _ := parseCPUStat(b)
	p := cpuPercent(t1, i1, t2, i2)
	// delta total 200, delta idle 100 -> 50 %
	if p == nil || math.Abs(*p-50) > 1e-9 {
		t.Fatalf("want 50%%, got %v", p)
	}
	if cpuPercent(t2, i2, t2, i2) != nil {
		t.Fatal("no elapsed time must give no reading")
	}
	if _, _, err := parseCPUStat([]byte("intr 1 2 3\n")); err == nil {
		t.Fatal("missing cpu line must error")
	}
}

func TestParseMeminfo(t *testing.T) {
	mt, ma, st, sf := parseMeminfo([]byte("MemTotal:  3884000 kB\nMemFree: 1 kB\nMemAvailable:  2884000 kB\nSwapTotal: 1024 kB\nSwapFree: 512 kB\n"))
	if mt != 3884000*1024 || ma != 2884000*1024 || st != 1024*1024 || sf != 512*1024 {
		t.Fatalf("got %d %d %d %d", mt, ma, st, sf)
	}
}

func TestParseLoadavg(t *testing.T) {
	l1, l5, l15 := parseLoadavg([]byte("0.52 0.31 0.20 1/234 5678\n"))
	if l1 != 0.52 || l5 != 0.31 || l15 != 0.20 {
		t.Fatalf("got %v %v %v", l1, l5, l15)
	}
}

func TestDecodeThrottled(t *testing.T) {
	ok, err := decodeThrottled("throttled=0x0\n")
	if err != nil || ok.UnderVoltageNow || ok.UnderVoltageOccured || ok.Raw != "0x0" {
		t.Fatalf("0x0 must be all clear: %+v %v", ok, err)
	}
	// 0x50005: under-voltage now (bit 0) + throttled now (bit 2) + both occurred (16, 18)
	bad, err := decodeThrottled("0x50005")
	if err != nil || !bad.UnderVoltageNow || !bad.ThrottledNow || bad.FreqCappedNow ||
		!bad.UnderVoltageOccured || !bad.ThrottledOccurred || bad.SoftTempOccurred {
		t.Fatalf("0x50005 decoded wrong: %+v %v", bad, err)
	}
	if _, err := decodeThrottled("nonsense"); err == nil {
		t.Fatal("garbage must error")
	}
}

func TestSamplerKeepsBoundedHistory(t *testing.T) {
	s := NewSampler(3, [2]string{"root", "/"})
	for i := 0; i < 5; i++ {
		s.sample()
	}
	h, hist := s.Snapshot()
	if len(hist) != 3 {
		t.Fatalf("history must be capped at 3, got %d", len(hist))
	}
	if h.Cores <= 0 || len(h.Disks) == 0 {
		t.Fatalf("expected cores and a disk reading: %+v", h)
	}
}

func TestParseUptimeUsesFirstField(t *testing.T) {
	if got := parseUptime([]byte("1834.52 7011.30\n")); got != 1834.52 {
		t.Fatalf("want 1834.52, got %v", got)
	}
	if parseUptime([]byte("")) != 0 {
		t.Fatal("empty input must give 0")
	}
}
