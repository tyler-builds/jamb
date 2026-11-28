//go:build linux

package linux

import (
	"fmt"
	"os"
	"testing"
)

// The compositor names the device it composites with, which has a DRM node.
func TestCompositorDeviceLive(t *testing.T) {
	if os.Getenv("JAMB_LIVE_TESTS") == "" {
		t.Skip("set JAMB_LIVE_TESTS=1 to ask the running compositor")
	}
	dev, ok := CompositorDevice()
	if !ok {
		t.Skip("the compositor names no main device (zwp_linux_dmabuf_v1 version 4)")
	}
	if _, err := os.Stat(fmt.Sprintf("/sys/dev/char/%d:%d", dev.Major, dev.Minor)); err != nil {
		t.Errorf("the compositor's device %d:%d has no DRM node: %v", dev.Major, dev.Minor, err)
	}
}
