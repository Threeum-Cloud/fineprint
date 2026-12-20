// Package hw detects the hardware class of the machine: memory, GPU vendor
// and GPU memory. It reports classes and buckets, never serial numbers or
// device names that could identify one machine.
package hw

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/mem"
)

// GPU vendors.
const (
	VendorNVIDIA  = "nvidia"
	VendorAMD     = "amd"
	VendorApple   = "apple"
	VendorIntel   = "intel"
	VendorNone    = "none"
	VendorUnknown = "unknown"
)

// Info is the detected hardware class.
type Info struct {
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	RAMBytes       uint64 `json:"ram_bytes"`
	GPUVendor      string `json:"gpu_vendor"`
	GPUName        string `json:"gpu_name,omitempty"`
	GPUMemoryBytes uint64 `json:"gpu_memory_bytes,omitempty"`
	// UnifiedMemory is true on Apple Silicon, where the GPU shares RAM.
	UnifiedMemory bool `json:"unified_memory,omitempty"`
}

// Detect inspects the current machine. It never fails: unknown values are
// reported as unknown.
func Detect(ctx context.Context) Info {
	info := Info{OS: runtime.GOOS, Arch: runtime.GOARCH, GPUVendor: VendorUnknown}
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		info.RAMBytes = vm.Total
	}
	switch {
	case runtime.GOOS == "darwin" && runtime.GOARCH == "arm64":
		info.GPUVendor = VendorApple
		info.UnifiedMemory = true
		info.GPUMemoryBytes = info.RAMBytes
	default:
		if name, memBytes, ok := nvidiaSMI(ctx); ok {
			info.GPUVendor, info.GPUName, info.GPUMemoryBytes = VendorNVIDIA, name, memBytes
		} else if runtime.GOOS == "linux" {
			info.GPUVendor, info.GPUMemoryBytes = linuxDRM("/sys/class/drm")
		}
	}
	return info
}

// nvidiaSMI queries the first NVIDIA GPU. nvidia-smi is a read-only query
// tool shipped with the driver.
func nvidiaSMI(ctx context.Context) (string, uint64, bool) {
	path, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return "", 0, false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--query-gpu=name,memory.total", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return "", 0, false
	}
	return parseNvidiaSMI(string(out))
}

func parseNvidiaSMI(out string) (string, uint64, bool) {
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0])
	parts := strings.Split(line, ",")
	if len(parts) != 2 {
		return "", 0, false
	}
	mib, err := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 64)
	if err != nil {
		return "", 0, false
	}
	return strings.TrimSpace(parts[0]), mib << 20, true
}

// linuxDRM reads PCI vendor IDs from /sys/class/drm. It returns the vendor
// of the first discrete-looking card and its VRAM when the driver exposes
// it (amdgpu does).
func linuxDRM(root string) (string, uint64) {
	cards, _ := filepath.Glob(filepath.Join(root, "card[0-9]*"))
	vendor := VendorNone
	var vram uint64
	for _, c := range cards {
		if strings.Contains(filepath.Base(c), "-") {
			continue // connectors such as card0-DP-1
		}
		b, err := os.ReadFile(filepath.Join(c, "device", "vendor"))
		if err != nil {
			continue
		}
		v := vendorFromPCI(strings.TrimSpace(string(b)))
		if v == VendorUnknown {
			continue
		}
		if v == VendorIntel && vendor != VendorNone {
			continue // prefer a discrete card over an integrated one
		}
		vendor = v
		if b, err := os.ReadFile(filepath.Join(c, "device", "mem_info_vram_total")); err == nil {
			if n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64); err == nil {
				vram = n
			}
		}
		if v != VendorIntel {
			break
		}
	}
	return vendor, vram
}

func vendorFromPCI(id string) string {
	switch strings.ToLower(id) {
	case "0x10de":
		return VendorNVIDIA
	case "0x1002":
		return VendorAMD
	case "0x8086":
		return VendorIntel
	}
	return VendorUnknown
}

// MemoryBucket turns a byte count into the coarse bucket used in reports
// and evidence records, so that exact memory sizes never identify a
// machine.
func MemoryBucket(b uint64) string {
	gib := float64(b) / (1 << 30)
	switch {
	case b == 0:
		return "unknown"
	case gib < 8.5:
		return "0-8GB"
	case gib < 16.5:
		return "8-16GB"
	case gib < 24.5:
		return "16-24GB"
	case gib < 48.5:
		return "24-48GB"
	case gib < 96.5:
		return "48-96GB"
	case gib < 192.5:
		return "96-192GB"
	default:
		return "192GB+"
	}
}

// Class is the short hardware class used for known-issue matching, such
// as "linux-nvidia" or "macos-apple".
func (i Info) Class() string {
	osName := i.OS
	if osName == "darwin" {
		osName = "macos"
	}
	return osName + "-" + i.GPUVendor
}
