//go:build !windows

package gsm

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// holdLock takes the lock the way Rodent-client's uploader does (flock on an
// open file description) and returns a function that releases it.
func holdLock(t *testing.T, path string) func() {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }
}

func TestAcquireModemLockWaitsForTheUploader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "modem.lock")

	// No lock file: this Rodent-client does not use one. Say so (do not wait, do not claim
	// the lock); the caller then falls back to the uploader-active check.
	if release, st := acquireModemLock(path, 100*time.Millisecond); st != lockMissing {
		t.Fatalf("missing lock file must report lockMissing, got %v", st)
	} else {
		release()
	}

	unlock := holdLock(t, path)
	t0 := time.Now()
	if _, st := acquireModemLock(path, 300*time.Millisecond); st != lockBusy {
		t.Fatalf("must report busy while the uploader holds it, got %v", st)
	}
	if d := time.Since(t0); d < 250*time.Millisecond || d > 2*time.Second {
		t.Fatalf("should wait about 300 ms, waited %v", d)
	}

	// Released while we wait: we get in.
	go func() { time.Sleep(150 * time.Millisecond); unlock() }()
	release, st := acquireModemLock(path, 2*time.Second)
	if st != lockHeld {
		t.Fatalf("must get the lock once the uploader releases it, got %v", st)
	}
	// And now the uploader (or anyone) is excluded until we release.
	other, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		t.Fatal("while the console holds the lock the uploader must be excluded")
	}
	release()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("lock must be free after release: %v", err)
	}
}

func TestPollKeepsLastValuesWhileTheUploaderHoldsTheModem(t *testing.T) {
	old := lockWait
	lockWait = 200 * time.Millisecond
	defer func() { lockWait = old }()

	path := filepath.Join(t.TempDir(), "modem.lock")
	m := NewMonitor("/dev/does-not-exist-ttyUSB9", "+94700000000")
	m.SetLockPath(path)
	m.stateMu.Lock()
	m.status = Status{Connected: true, Operator: "DIALOG", SignalRSSI: 21, Registered: true}
	m.stateMu.Unlock()

	unlock := holdLock(t, path)
	defer unlock()
	m.PollOnce()
	st := m.Snapshot()
	if !st.InUse || st.Error != modemBusyUploading {
		t.Fatalf("expected an in-use notice, got %+v", st)
	}
	if st.SignalRSSI != 21 || st.Operator != "DIALOG" || !st.Connected {
		t.Fatalf("the last good reading must stay visible, got %+v", st)
	}
	if _, err := m.SendSMS("+94700000000", "hello"); err == nil {
		t.Fatal("SMS must be refused (not corrupt an upload) while the modem is busy")
	}
}

func TestMissingLockFileFallsBackToTheUploaderActiveCheck(t *testing.T) {
	// An unmodified Rodent-client never creates the lock file but its uploader still owns
	// the modem: "no file" must not be read as "modem free".
	m := NewMonitor("/dev/does-not-exist-ttyUSB9", "+94700000000")
	m.SetLockPath(filepath.Join(t.TempDir(), "absent.lock"))
	m.SetBusyCheck(func() (bool, string) { return true, "in use by uploader" })

	m.PollOnce()
	if st := m.Snapshot(); !st.InUse || st.Error != "in use by uploader" {
		t.Fatalf("must fall back to the busy check, got %+v", st)
	}
	if _, err := m.SendSMS("+94700000000", "hello"); err == nil {
		t.Fatal("SMS must be refused while the uploader is active and no lock exists")
	}

	// With the uploader stopped the same missing file is fine (the poll then fails only
	// because the test device does not exist, not because of the guard).
	m.SetBusyCheck(func() (bool, string) { return false, "" })
	m.PollOnce()
	if st := m.Snapshot(); st.InUse {
		t.Fatalf("uploader stopped: must not report in-use, got %+v", st)
	}
}
