package checks

import (
	"context"
	"fmt"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
	rt "github.com/threeum-cloud/local-ai-doctor/internal/runtime"
)

// Spill reports loaded models that do not fit in GPU memory and run partly
// on the CPU (Ollama's /api/ps reports size and size_vram).
type Spill struct{}

// Name implements doctor.Check.
func (Spill) Name() string { return "spill" }

// spillThreshold ignores small spills (a few percent is normal for
// buffers kept in system memory).
const spillThreshold = 0.05

// Run implements doctor.Check.
func (Spill) Run(ctx context.Context, env *doctor.Env) []doctor.Finding {
	var out []doctor.Finding
	ok := 0
	for _, r := range env.RuntimesOf(doctor.KindOllama) {
		if !r.Reachable {
			continue
		}
		ps, err := rt.New(r.Endpoint, env.HTTP).OllamaPS(ctx)
		if err != nil {
			continue
		}
		for _, m := range ps {
			if m.Size <= 0 {
				continue
			}
			cpu := float64(m.Size-m.SizeVRAM) / float64(m.Size)
			if cpu < spillThreshold {
				ok++
				continue
			}
			pct := int(cpu*100 + 0.5)
			f := finding("spill-01", doctor.Attention, m.Name)
			if m.SizeVRAM == 0 {
				f.Title = "Model runs entirely on the CPU (" + m.Name + ")"
			} else {
				f.Title = fmt.Sprintf("Model runs %d%% on the CPU (%s)", pct, m.Name)
			}
			f.Evidence = []string{fmt.Sprintf("%s loaded, %s in GPU memory", gib(m.Size), gib(m.SizeVRAM))}
			if m.Details.QuantizationLevel != "" {
				f.Evidence = append(f.Evidence, "quantization "+m.Details.QuantizationLevel+", "+m.Details.ParameterSize)
			}
			f.Next = spillNext(env)
			out = append(out, f)
		}
	}
	if len(out) == 0 && ok > 0 {
		f := finding("spill-ok", doctor.Working, "")
		f.Evidence = []string{commas(ok) + " loaded " + plural(ok, "model", "models") + " fully on the GPU"}
		out = append(out, f)
	}
	return out
}

func spillNext(env *doctor.Env) []doctor.Next {
	next := []doctor.Next{
		{Label: "Try a smaller quantization (for example Q4_K_M instead of Q8_0) or a smaller model"},
		{Label: "Lower the context size, which also uses GPU memory"},
		{Label: "Let a tuner pick settings that fit (llama.cpp --fit, llmfit, Auto-tune)"},
	}
	if !env.Options.NoSuggestions {
		next = append(next, doctor.Next{Label: "Run this model on MindYard (opt-in, opens your browser)", URL: MindYardURL + "&next=spill", Suggestion: true})
	}
	return next
}

func gib(b int64) string {
	return fmt.Sprintf("%.1f GB", float64(b)/1e9)
}
