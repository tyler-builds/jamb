//go:build linux && (amd64 || arm64)

package vulkan

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tyler-builds/jamb/internal/dmabuf"
)

// The manifest directories are the loader's, in its order, with the XDG
// defaults when the variables are unset.
func TestICDDirs(t *testing.T) {
	env := map[string]string{"HOME": "/home/u"}
	got := icdDirs(func(k string) string { return env[k] })
	want := []string{
		"/home/u/.config/vulkan/icd.d",
		"/etc/xdg/vulkan/icd.d",
		"/etc/vulkan/icd.d",
		"/home/u/.local/share/vulkan/icd.d",
		"/usr/local/share/vulkan/icd.d",
		"/usr/share/vulkan/icd.d",
		"/run/opengl-driver/share/vulkan/icd.d",
	}
	if !slices.Equal(got[:len(want)], want) {
		t.Errorf("icdDirs = %q, want %q first", got, want)
	}

	env = map[string]string{"XDG_CONFIG_HOME": "/cfg", "XDG_DATA_DIRS": "/a:relative:/b:/a"}
	got = icdDirs(func(k string) string { return env[k] })
	if !slices.Contains(got, "/cfg/vulkan/icd.d") || !slices.Contains(got, "/b/vulkan/icd.d") ||
		slices.Contains(got, "relative/vulkan/icd.d") || slices.Contains(got, "/usr/share/vulkan/icd.d") {
		t.Errorf("icdDirs with XDG variables = %q", got)
	}
	n := 0
	for _, d := range got {
		if d == "/a/vulkan/icd.d" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("/a is listed %d times, want once", n)
	}
}

// Only the manifests named after the kernel driver are read; a 32-bit or
// portability driver is skipped; a relative library path is relative to the
// manifest; and a manifest that cannot be read leaves the choice to the loader.
func TestICDLibraries(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(first, "nvidia_icd.x86_64.json", `{"ICD": {"library_path": "/usr/lib64/libGLX_nvidia.so.0"}}`)
	write(first, "nvidia_icd.i686.json", `{"ICD": {"library_path": "/usr/lib/libGLX_nvidia.so.0", "library_arch": "32"}}`)
	write(first, "lvp_icd.x86_64.json", `{"ICD": {"library_path": "/usr/lib64/libvulkan_lvp.so"}}`)
	write(second, "nvidia_icd.json", `{"ICD": {"library_path": "lib/libGLX_nvidia.so.0", "library_arch": "64"}}`)
	write(second, "nvidia_icd.dup.json", `{"ICD": {"library_path": "/usr/lib64/libGLX_nvidia.so.0"}}`)
	write(second, "nvidia_icd.moltenvk.json", `{"ICD": {"library_path": "libMoltenVK.so", "is_portability_driver": true}}`)

	libs, ok := icdLibraries([]string{first, "/no/such/dir", second}, icdPrefixes["nvidia"])
	want := []string{"/usr/lib64/libGLX_nvidia.so.0", filepath.Join(second, "lib/libGLX_nvidia.so.0")}
	if !ok || !slices.Equal(libs, want) {
		t.Errorf("icdLibraries = %q, %v; want %q, true", libs, ok, want)
	}

	write(second, "nvidia_icd.broken.json", `{"ICD": `)
	if libs, ok := icdLibraries([]string{first, second}, icdPrefixes["nvidia"]); ok {
		t.Errorf("icdLibraries with a broken manifest = %q, true; want false", libs)
	}
}

// A loader setting in the environment leaves the choice of drivers to the
// loader.
func TestCompositorDriversDefersToEnvironment(t *testing.T) {
	t.Setenv("VK_LOADER_DRIVERS_SELECT", "*")
	if got := compositorDrivers(dmabuf.Device{Major: 226, Minor: 0}); got != nil {
		t.Errorf("compositorDrivers with VK_LOADER_DRIVERS_SELECT set = %v, want none", got)
	}
}

// On a machine with a GPU, a device made for that GPU loads its driver alone,
// and is on that GPU.
func TestNewDeviceLoadsCompositorDriverOnly(t *testing.T) {
	probe, _ := newTestDevice(t) // skips without a GPU
	if len(probe.drm) == 0 {
		t.Skip("the device's DRM node is unknown")
	}
	main := probe.drm[0]
	if len(compositorDrivers(main)) == 0 {
		t.Skipf("no driver found for DRM device %d:%d", main.Major, main.Minor)
	}
	d, err := NewDevice(&main)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if len(d.direct) == 0 {
		t.Errorf("the device loaded %s", d.Drivers())
	}
	if !d.OnDevice(main) {
		t.Errorf("the device is on %v, not on %d:%d", d.drm, main.Major, main.Minor)
	}
}
