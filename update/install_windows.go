package update

import (
	"fmt"
	"os"
	"time"

	"github.com/tyler-builds/jamb/proc"
)

// runSetup runs the app's installer silently into dir and waits for it. NSIS takes the folder as the
// command line's last argument, unquoted even with spaces in it, so the line is written as is.
func runSetup(setup, dir string) error {
	cmd := proc.Command(setup)
	cmd.SysProcAttr.CmdLine = fmt.Sprintf(`"%s" /S /D=%s`, setup, dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("the installer failed: %w %s", err, out)
	}
	return nil
}

// waitExit waits for the process to end, for at most timeout.
func waitExit(pid int, timeout time.Duration) {
	p, err := os.FindProcess(pid) // opens the process, which Wait then waits on
	if err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		p.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
	}
}
