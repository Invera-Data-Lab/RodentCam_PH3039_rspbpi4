//go:build linux

package sensor

import (
	"fmt"
	"os"
	"syscall"
	"time"
)

const ioctlI2CSlave = 0x0703

func readSHT45(bus string, addr uint16) (Reading, error) {
	f, err := os.OpenFile(bus, os.O_RDWR, 0)
	if err != nil {
		return Reading{}, fmt.Errorf("open %s: %w", bus, err)
	}
	defer f.Close()

	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(ioctlI2CSlave), uintptr(addr))
	if errno != 0 {
		return Reading{}, fmt.Errorf("I2C_SLAVE 0x%02X failed: %w", addr, errno)
	}

	if _, err := f.Write([]byte{cmdMeasureHighPrecision}); err != nil {
		return Reading{}, fmt.Errorf("write measure cmd (check SHT45 wiring/0x%02X): %w", addr, err)
	}

	// SHT45 datasheet max high-precision measurement duration is 8.3 ms
	time.Sleep(12 * time.Millisecond)

	buf := make([]byte, 6)
	n, err := f.Read(buf)
	if err != nil {
		return Reading{}, fmt.Errorf("read SHT45 data: %w", err)
	}
	if n != 6 {
		return Reading{}, fmt.Errorf("short I2C read: got %d bytes", n)
	}

	return DecodeSHT45Frame(buf, time.Now())
}
