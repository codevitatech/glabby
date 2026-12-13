//go:build unix

package cli

import (
	"os"
	"syscall"
	"testing"
	"time"
)

func TestPlayerClosedOnSIGTERM(t *testing.T) {
	spy := &spyCloser{}
	stop := closeOnSignal(spy, realSigHook(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Skipf("cannot signal ourselves: %v", err)
	}
	deadline := time.After(5 * time.Second)
	for spy.closed.Load() == 0 {
		select {
		case <-deadline:
			t.Fatal("SIGTERM did not close the player")
		case <-time.After(5 * time.Millisecond):
		}
	}
}
