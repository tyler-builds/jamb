//go:build !windows

package update

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// runSetup runs the app's Windows installer, which only Windows does.
func runSetup(setup, dir string) error { return errors.New("the installer runs on Windows only") }

// waitExit waits for the process to end, for at most timeout.
func waitExit(pid int, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		p, err := os.FindProcess(pid)
		if err != nil || p.Signal(syscall.Signal(0)) != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
