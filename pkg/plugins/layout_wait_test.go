package plugins

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// The kernel removes and adds the partition devices while it re-reads the
// partition table, which udev can ask for when a program closes a disk it
// wrote to. The device of a partition can therefore vanish for a moment after
// udev settled, and opening it fails with "no such file".
func TestRetryWhileMissingRepeatsUntilTheDeviceIsBack(t *testing.T) {
	calls := 0
	err := retryWhileMissing(2*time.Second, func() error {
		calls++
		if calls < 3 {
			return fmt.Errorf("open device: %w", os.ErrNotExist)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("retryWhileMissing() error = %v, want nil once the device is back", err)
	}
	if calls != 3 {
		t.Errorf("function called %d times, want 3", calls)
	}
}

func TestRetryWhileMissingGivesUpAtTheTimeout(t *testing.T) {
	start := time.Now()
	err := retryWhileMissing(200*time.Millisecond, func() error {
		return fmt.Errorf("open device: %w", os.ErrNotExist)
	})
	if err == nil {
		t.Fatal("retryWhileMissing() = nil, want the error of a device that never comes back")
	}
	if time.Since(start) < 200*time.Millisecond {
		t.Errorf("returned after %v, before the timeout", time.Since(start))
	}
}

func TestRetryWhileMissingDoesNotRetryOtherErrors(t *testing.T) {
	calls := 0
	err := retryWhileMissing(2*time.Second, func() error {
		calls++
		return fmt.Errorf("BLKGETSIZE64: boom")
	})
	if err == nil || calls != 1 {
		t.Errorf("error = %v after %d calls, want the error after exactly 1 call", err, calls)
	}
}
