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
	// GPUTotalMemoryBytes is the memory of all NVIDIA GPUs together, since
	// runtimes split a model across them.
	GPUTotalMemoryBytes uint64 `json:"gpu_total_memory_bytes,omitempty"`
	GPUDriver           string `json:"gpu_driver,omitempty"`
	// NVIDIANoDriver is true when Linux lists an NVIDIA display device but
	// nvidia-smi is missing or does not work.
	NVIDIANoDriver bool `json:"nvidia_no_driver,omitempty"`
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
		if g, ok := nvidiaSMI(ctx); ok {
			info.GPUVendor, info.GPUName, info.GPUMemoryBytes = VendorNVIDIA, g.name, g.memory
			info.GPUTotalMemoryBytes, info.GPUDriver = g.total, g.driver
		} else if runtime.GOOS == "linux" {
			info.GPUVendor, info.GPUMemoryBytes = linuxDRM("/sys/class/drm")
			info.NVIDIANoDriver = hasNVIDIADisplay("/sys/bus/pci/devices")
		}
	}
	return info
}

// nvidiaSMI queries the first NVIDIA GPU. nvidia-smi is a read-only query
// tool shipped with the driver.
func nvidiaSMI(ctx context.Context) (nvidiaGPU, bool) {
	path, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return nvidiaGPU{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--query-gpu=name,memory.total,driver_version", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return nvidiaGPU{}, false
	}
	return parseNvidiaSMI(string(out))
}

// nvidiaGPU is the first GPU's name and memory, the memory of all GPUs, and
// the driver version they share.
type nvidiaGPU struct {
	name   string
	memory uint64
	total  uint64
	driver string
}

func parseNvidiaSMI(out string) (nvidiaGPU, bool) {
	var g nvidiaGPU
	found := false
	for _, line := range strings.Split(out, "\n") {
		parts := strings.Split(line, ",")
		if len(parts) != 3 {
			continue
		}
		mib, err := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 32)
		if err != nil {
			continue
		}
		if !found {
			found = true
			g.name, g.memory, g.driver = strings.TrimSpace(parts[0]), mib<<20, strings.TrimSpace(parts[2])
		}
		g.total += mib << 20
	}
	return g, found
}

// hasNVIDIADisplay looks for an NVIDIA display-class device (PCI vendor
// 0x10de, class 0x03) under root.
func hasNVIDIADisplay(root string) bool {
	devs, _ := filepath.Glob(filepath.Join(root, "*"))
	for _, d := range devs {
		vendor, err := os.ReadFile(filepath.Join(d, "vendor"))
		if err != nil || vendorFromPCI(strings.TrimSpace(string(vendor))) != VendorNVIDIA {
			continue
		}
		// A GPU handed to a virtual machine is not meant to work here.
		if drv, err := os.Readlink(filepath.Join(d, "driver")); err == nil && filepath.Base(drv) == "vfio-pci" {
			continue
		}
		class, err := os.ReadFile(filepath.Join(d, "class"))
		if err == nil && strings.HasPrefix(strings.ToLower(strings.TrimSpace(string(class))), "0x03") {
			return true
		}
	}
	return false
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
