//go:build !linux

package sensor

import "fmt"

func readSHT45(bus string, addr uint16) (Reading, error) {
	return Reading{}, fmt.Errorf("I2C (%s @ 0x%02X) is only supported on Linux/Raspberry Pi", bus, addr)
}
