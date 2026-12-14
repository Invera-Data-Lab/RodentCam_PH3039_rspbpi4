package sysinfo

import (
	"os"
	"strconv"
	"strings"
	"syscall"
)

type Metrics struct {
	CPUTempC      *float64 `json:"cpuTempC,omitempty"`
	DiskFreeBytes uint64   `json:"diskFreeBytes"`
	DiskTotal     uint64   `json:"diskTotalBytes"`
	Hostname      string   `json:"hostname"`
}

// Collect reads Raspberry Pi CPU temperature and SD card free space.
func Collect(diskPath string) Metrics {
	m := Metrics{}
	if h, err := os.Hostname(); err == nil {
		m.Hostname = h
	}
	if raw, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
		if milli, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64); err == nil {
			c := milli / 1000.0
			m.CPUTempC = &c
		}
	}
	if diskPath == "" {
		diskPath = "/"
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(diskPath, &st); err == nil {
		m.DiskFreeBytes = st.Bavail * uint64(st.Bsize)
		m.DiskTotal = st.Blocks * uint64(st.Bsize)
	}
	return m
}
