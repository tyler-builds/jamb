//go:build linux && (amd64 || arm64)

package vulkan

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/tyler-builds/jamb/internal/dmabuf"
)

// The Vulkan loader opens every installed driver (ICD) when an instance is
// created, and keeps each loaded for the instance's life, even one that drives
// no GPU here. Mesa's software driver, lavapipe, links LLVM: on a typical
// desktop it adds tens of megabytes to the process and tens of milliseconds
// to vkCreateInstance, and jamb never draws with it (see inspect).
//
// So jamb loads the driver of the compositor's GPU itself, and passes it to
// the loader with VK_LUNARG_direct_driver_loading in exclusive mode: the
// loader then opens no other driver. It finds the driver as the loader would:
// from the kernel driver of the compositor's DRM device, the ICD manifests
// named after it in the loader's search directories, and the library each
// names. On any doubt (a loader setting in the environment, an unknown kernel
// driver, no manifest, a manifest it cannot read), it leaves the choice to the
// loader, as NewDevice does when the direct instance has no usable device.

// driverEnv are the loader's environment variables that choose drivers. When
// one is set, the loader's own discovery is used, so that it takes effect.
var driverEnv = []string{
	"VK_ICD_FILENAMES",
	"VK_DRIVER_FILES",
	"VK_ADD_DRIVER_FILES",
	"VK_LOADER_DRIVERS_SELECT",
	"VK_LOADER_DRIVERS_DISABLE",
	"VK_LOADER_SETTINGS_OVERRIDE",
}

// icdPrefixes maps a DRM kernel driver to the file name prefixes of the ICD
// manifests of its Vulkan drivers.
var icdPrefixes = map[string][]string{
	"i915":       {"intel_icd", "intel_hasvk_icd"},
	"xe":         {"intel_icd"},
	"amdgpu":     {"radeon_icd", "amd_icd", "amd_pro_icd"},
	"nvidia":     {"nvidia_icd"},
	"nouveau":    {"nouveau_icd"},
	"msm":        {"freedreno_icd"},
	"panfrost":   {"panfrost_icd"},
	"panthor":    {"panfrost_icd"},
	"v3d":        {"broadcom_icd"},
	"asahi":      {"asahi_icd"},
	"powervr":    {"powervr_mesa_icd", "powervr_icd"},
	"virtio_gpu": {"virtio_icd"},
}

// VK_LUNARG_direct_driver_loading.
const (
	stDirectDriverLoadingInfo        = 1000459000
	stDirectDriverLoadingList        = 1000459001
	directDriverLoadingModeExclusive = 0
)

type directDriverLoadingInfo struct {
	sType                  uint32
	pNext                  unsafe.Pointer
	flags                  uint32
	pfnGetInstanceProcAddr uintptr
}

type directDriverLoadingList struct {
	sType       uint32
	pNext       unsafe.Pointer
	mode        uint32
	driverCount uint32
	pDrivers    *directDriverLoadingInfo
}

// directDriver is a driver loaded for direct driver loading.
type directDriver struct {
	path string
	// getInstanceProcAddr is the driver's vk_icdGetInstanceProcAddr.
	getInstanceProcAddr uintptr
}

// compositorDrivers loads the Vulkan drivers of the DRM device dev, or returns
// none when the loader should choose.
func compositorDrivers(dev dmabuf.Device) []directDriver {
	for _, name := range driverEnv {
		if os.Getenv(name) != "" {
			return nil
		}
	}
	link, err := os.Readlink(fmt.Sprintf("/sys/dev/char/%d:%d/device/driver", dev.Major, dev.Minor))
	if err != nil {
		return nil
	}
	prefixes := icdPrefixes[filepath.Base(link)]
	if prefixes == nil {
		return nil
	}
	libs, ok := icdLibraries(icdDirs(os.Getenv), prefixes)
	if !ok {
		return nil
	}
	var drivers []directDriver
	for _, lib := range libs {
		h, err := purego.Dlopen(lib, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			continue // another architecture's library, or a stale manifest
		}
		sym, err := purego.Dlsym(h, "vk_icdGetInstanceProcAddr")
		if err != nil || sym == 0 {
			continue // a driver too old for direct loading; the loader may still use it
		}
		drivers = append(drivers, directDriver{path: lib, getInstanceProcAddr: sym})
	}
	return drivers
}

// icdDirs returns the directories the Vulkan loader looks for ICD manifests
// in, in its order: the XDG configuration directories, /etc, the XDG data
// directories, and where NixOS and Flatpak keep their drivers.
func icdDirs(getenv func(string) string) []string {
	var dirs []string
	add := func(base string) {
		if !filepath.IsAbs(base) {
			return
		}
		if d := filepath.Join(base, "vulkan", "icd.d"); !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	home := getenv("HOME")
	list := func(name, def string) []string {
		if v := getenv(name); v != "" {
			return strings.Split(v, ":")
		}
		return strings.Split(def, ":")
	}
	if v := getenv("XDG_CONFIG_HOME"); v != "" {
		add(v)
	} else if home != "" {
		add(filepath.Join(home, ".config"))
	}
	for _, d := range list("XDG_CONFIG_DIRS", "/etc/xdg") {
		add(d)
	}
	add("/etc")
	if v := getenv("XDG_DATA_HOME"); v != "" {
		add(v)
	} else if home != "" {
		add(filepath.Join(home, ".local", "share"))
	}
	for _, d := range list("XDG_DATA_DIRS", "/usr/local/share:/usr/share") {
		add(d)
	}
	add("/run/opengl-driver/share")
	if triple := map[string]string{"amd64": "x86_64-linux-gnu", "arm64": "aarch64-linux-gnu"}[runtime.GOARCH]; triple != "" {
		add(filepath.Join("/usr/lib", triple, "GL"))
	}
	return dirs
}

// icdManifest is the part of an ICD manifest jamb reads.
type icdManifest struct {
	ICD struct {
		LibraryPath         string `json:"library_path"`
		LibraryArch         string `json:"library_arch"`
		IsPortabilityDriver bool   `json:"is_portability_driver"`
	} `json:"ICD"`
}

// icdLibraries returns the libraries the ICD manifests in dirs whose file
// names start with one of prefixes name, for this 64-bit process. It reports
// false when a matching manifest cannot be read, so that the loader chooses.
func icdLibraries(dirs, prefixes []string) ([]string, bool) {
	var libs []string
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir) // sorted by name
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if !strings.HasSuffix(name, ".json") || !slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) }) {
				continue
			}
			lib, ok := readManifest(filepath.Join(dir, name))
			if !ok {
				return nil, false
			}
			if lib != "" && !slices.Contains(libs, lib) {
				libs = append(libs, lib)
			}
		}
	}
	return libs, true
}

// readManifest returns the library an ICD manifest names, "" for a manifest
// of a driver for another architecture or a portability driver, and false for
// a manifest it cannot read.
func readManifest(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 64<<10+1))
	if err != nil || len(data) > 64<<10 {
		return "", false
	}
	var m icdManifest
	if err := json.Unmarshal(data, &m); err != nil || m.ICD.LibraryPath == "" {
		return "", false
	}
	if m.ICD.IsPortabilityDriver || m.ICD.LibraryArch != "" && m.ICD.LibraryArch != "64" {
		return "", true
	}
	lib := m.ICD.LibraryPath
	if !filepath.IsAbs(lib) && strings.Contains(lib, "/") {
		lib = filepath.Join(filepath.Dir(path), lib) // relative to the manifest; a bare name is searched for
	}
	return lib, true
}
