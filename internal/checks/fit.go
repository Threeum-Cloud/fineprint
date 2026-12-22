package checks

import (
	"context"
	"fmt"
	"sort"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/gguf"
	"github.com/threeum-cloud/fineprint/internal/hw"
)

// Fit estimates, before a model is loaded, whether it fits in this
// computer's memory: the model file, a 16-bit context cache and a fixed
// overhead, compared with GPU memory (or RAM without a usable GPU).
type Fit struct{}

// Name implements core.Check.
func (Fit) Name() string { return "fit" }

const (
	// fitOverhead covers compute buffers and the runtime itself.
	fitOverhead = 768 << 20
	// fitLimit is the share of the budget a model may use before it is
	// reported: the driver and the desktop need the rest.
	fitLimit = 0.95
	// maxListed bounds the evidence of findings that list files.
	maxListed = 10
)

// memoryBudget returns the memory a model should fit in and what it is.
func memoryBudget(h hw.Info) (uint64, string) {
	switch {
	case h.UnifiedMemory && h.RAMBytes > 0:
		// macOS lets the GPU use about three quarters of unified memory.
		return h.RAMBytes / 4 * 3, "memory the GPU can use (75% of unified memory)"
	case h.GPUVendor == hw.VendorNVIDIA && max(h.GPUTotalMemoryBytes, h.GPUMemoryBytes) > 0:
		return max(h.GPUTotalMemoryBytes, h.GPUMemoryBytes), "GPU memory"
	case h.GPUVendor == hw.VendorAMD && h.GPUMemoryBytes >= 2<<30:
		// Below 2 GB it is an integrated GPU that borrows system memory.
		return h.GPUMemoryBytes, "GPU memory"
	}
	return h.RAMBytes, systemMemory
}

// systemMemory is what memoryBudget calls the memory of the CPU.
const systemMemory = "system memory"

// Run implements core.Check.
func (Fit) Run(ctx context.Context, env *core.Env) []core.Finding {
	if len(env.Models) == 0 {
		return nil
	}
	budget, what := memoryBudget(env.Hardware)
	if budget == 0 {
		f := finding("fit-ok", core.NotChecked, "")
		f.Title = "Could not tell how much memory models may use"
		return []core.Finding{f}
	}
	type estimate struct {
		name  string
		need  uint64
		at    uint64
		known bool
	}
	var over []estimate
	fits := 0
	for _, m := range env.Models {
		if ctxDone(ctx) {
			break
		}
		f, err := gguf.Open(m.Path)
		if err != nil || !standaloneModel(m, f) {
			continue // unreadable files are reported by the provenance check
		}
		size, ok := modelBytes(m.Path)
		if !ok {
			continue
		}
		tokens := uint64(env.Options.WantedContext())
		if trained, ok := f.ContextLength(); ok && trained > 0 {
			tokens = min(tokens, trained)
		}
		cache, known := f.KVCacheBytes(tokens)
		e := estimate{name: m.Name, need: uint64(size) + cache + fitOverhead, at: tokens, known: known}
		switch {
		case float64(e.need) > fitLimit*float64(budget):
			over = append(over, e) // without the cache this is a lower bound
		case known:
			fits++
		}
	}
	if len(over) > 0 {
		sort.SliceStable(over, func(i, j int) bool { return over[i].need > over[j].need })
		f := finding("fit-01", core.Attention, "")
		n := len(over)
		f.Title = fmt.Sprintf("%s %s not fit in this computer's %s", commas(n), plural(n, "model does", "models do"), shortBudget(env.Hardware))
		f.Evidence = []string{humanBytes(int64(budget)) + " of " + what + "; estimates count the model file, the context cache and 0.8 GB of overhead"}
		for i, e := range over {
			if i == maxListed {
				f.Evidence = append(f.Evidence, "and "+commas(n-maxListed)+" more")
				break
			}
			line := fmt.Sprintf("%s needs about %s with a context of %s tokens", e.name, humanBytes(int64(e.need)), commas(int(e.at)))
			if !e.known {
				line = fmt.Sprintf("%s needs more than %s", e.name, humanBytes(int64(e.need)))
			}
			f.Evidence = append(f.Evidence, line)
		}
		f.Next = []core.Next{
			{Label: "Try a smaller quantization"},
			{Label: "Check another context size with `fineprint --context 4096`"},
			{Label: "Tune with llama.cpp --fit or llmfit"},
		}
		return []core.Finding{f}
	}
	if fits > 0 {
		f := finding("fit-ok", core.Working, "")
		f.Evidence = []string{fmt.Sprintf("%s %s estimated against %s of %s", commas(fits), plural(fits, "model", "models"), humanBytes(int64(budget)), what)}
		return []core.Finding{f}
	}
	return nil
}

func shortBudget(h hw.Info) string {
	if _, what := memoryBudget(h); what == "GPU memory" {
		return what
	}
	return "memory"
}
