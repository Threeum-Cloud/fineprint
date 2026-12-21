package checks

import (
	"context"

	"github.com/threeum-cloud/fineprint/internal/advisory"
	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/hw"
)

// Drivers reports an NVIDIA driver that is too old for the CUDA 12 builds
// that local runtimes ship, and an NVIDIA GPU whose driver does not answer.
// In both cases runtimes fall back to the CPU without saying so.
type Drivers struct{}

// Name implements core.Check.
func (Drivers) Name() string { return "drivers" }

// cuda12Driver is the oldest NVIDIA driver CUDA 12 supports per operating
// system, from the CUDA Toolkit release notes.
var cuda12Driver = map[string]string{"linux": "525.60.13", "windows": "527.41"}

// Run implements core.Check.
func (Drivers) Run(_ context.Context, env *core.Env) []core.Finding {
	h := env.Hardware
	if h.NVIDIANoDriver {
		f := finding("drv-02", core.Attention, "")
		f.Evidence = []string{"Linux lists an NVIDIA display device, and nvidia-smi is missing or failed"}
		f.Fix = &core.Fix{Summary: "Install or repair the NVIDIA driver", Manual: []string{"Install the NVIDIA driver from your distribution, restart, and check that `nvidia-smi` lists the GPU."}}
		return []core.Finding{f}
	}
	least := cuda12Driver[env.OS]
	if h.GPUVendor != hw.VendorNVIDIA || h.GPUDriver == "" || h.GPUDriver[0] < '0' || h.GPUDriver[0] > '9' || least == "" {
		return nil
	}
	if advisory.Compare(h.GPUDriver, least) < 0 {
		f := finding("drv-01", core.Attention, "")
		f.Title = "NVIDIA driver " + h.GPUDriver + " is too old for current AI runtimes"
		f.Evidence = []string{"CUDA 12 needs driver " + least + " or newer"}
		f.Fix = &core.Fix{Summary: "Update the NVIDIA driver", Manual: []string{"Install the current driver for your GPU from NVIDIA or your operating system's package manager, then restart the computer."}}
		return []core.Finding{f}
	}
	f := finding("drv-ok", core.Working, "")
	f.Evidence = []string{"NVIDIA driver " + h.GPUDriver + "; CUDA 12 needs " + least + " or newer"}
	return []core.Finding{f}
}
