//go:build !windows

package gsm

import (
	"os"
	"syscall"
	"time"
)

// lockState is the outcome of trying to take the uploader's lock.
type lockState int

const (
	lockHeld    lockState = iota // we hold it: release() when done
	lockBusy                     // the uploader has it for longer than we may wait
	lockMissing                  // no lock file: this Rodent-client does not use one
)

// acquireModemLock takes the advisory flock that Rodent-client's uploader holds
// while it uses the modem (see ModemLock in its uploader.py), so the two never
// send AT commands at the same time.
//
// lockMissing means the file does not exist. That is NOT proof the modem is free:
// an unmodified Rodent-client never creates it, yet its uploader still owns the
// modem. The caller then falls back to "stay off while the uploader runs".
func acquireModemLock(path string, wait time.Duration) (release func(), st lockState) {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		return func() {}, lockMissing
	}
	deadline := time.Now().Add(wait)
	for {
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			return func() {
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				_ = f.Close()
			}, lockHeld
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return func() {}, lockBusy
		}
		time.Sleep(100 * time.Millisecond)
	}
}
