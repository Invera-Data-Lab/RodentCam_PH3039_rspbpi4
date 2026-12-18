//go:build windows

package gsm

import "time"

type lockState int

const (
	lockHeld lockState = iota
	lockBusy
	lockMissing
)

// acquireModemLock is a no-op on Windows (development machines only).
func acquireModemLock(path string, wait time.Duration) (release func(), st lockState) {
	return func() {}, lockMissing
}
