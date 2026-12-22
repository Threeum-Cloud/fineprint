package checks

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/hw"
	rt "github.com/threeum-cloud/fineprint/internal/runtime"
)

// Spill reports loaded models that do not fit in GPU memory and run partly
// on the CPU (Ollama's /api/ps reports size and size_vram), a llama-server
// started without the GPU, and, when no model is loaded, what Ollama logged
// about the last one.
type Spill struct{}

// Name implements core.Check.
func (Spill) Name() string { return "spill" }

// spillThreshold ignores small spills (a few percent is normal for
// buffers kept in system memory).
const spillThreshold = 0.05

// Run implements core.Check.
func (Spill) Run(ctx context.Context, env *core.Env) []core.Finding {
	var out []core.Finding
	ok := 0
	for _, r := range env.RuntimesOf(core.KindOllama) {
		if !r.Reachable {
			continue
		}
		c := rt.New(r.Endpoint, env.HTTP)
		ps, err := c.OllamaPS(ctx)
		if err != nil {
			continue
		}
		plans := newMemPlans(ctx, env, c, ps)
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
			f := finding("spill-01", core.Attention, m.Name)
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
			if plan := plans[m.Name]; plan != nil {
				show, _ := c.OllamaShowModel(ctx, m.Name)
				choice, ok := plan.toFit()
				var others []string
				for _, o := range ps {
					if o.Name != m.Name && o.SizeVRAM > 0 {
						others = append(others, o.Name)
					}
				}
				switch {
				case plan.crowded() && len(others) > 0 && (!ok || choice.context != plan.active):
					f.Evidence = append(f.Evidence, "it fits on the GPU by itself, but "+strings.Join(others, ", ")+" "+plural(len(others), "is", "are")+" loaded too")
					f.Fix = &core.Fix{Summary: "Unload the other " + plural(len(others), "model", "models") + ", then load this one again", Manual: []string{"Run `ollama stop " + others[0] + "`, and load this model again."}}
				case m.SizeVRAM == 0:
					// Ollama puts at least a part of a model on a GPU it uses.
					f.Evidence = append(f.Evidence, "no part of it is on the GPU, so Ollama is not using the GPU")
					f.Fix = &core.Fix{Summary: "Restart Ollama, so that it looks for the GPU again", Manual: []string{"Restart Ollama and load the model again. If it still runs on the CPU, update the GPU driver, or check that Ollama supports this GPU."}}
				case plan.crowded() && len(others) == 0:
					f.Evidence = append(f.Evidence, "it fits on the GPU by itself, so another program is using GPU memory")
					f.Fix = &core.Fix{Summary: "Close other programs that use the GPU, then load the model again", Manual: []string{"Games, video editors, browsers and other AI apps use GPU memory. Close them, run `ollama stop " + m.Name + "`, and load the model again."}}
				case !ok && len(others) > 0 && plan.alone().canFit():
					f.Evidence = append(f.Evidence, "there is no room for it on the GPU together with "+strings.Join(others, ", "))
					f.Fix = &core.Fix{Summary: "Unload the other " + plural(len(others), "model", "models") + ", then check again", Manual: []string{"Run `ollama stop " + others[0] + "`, load this model again, and run Fineprint again: it works out the context that fits."}}
				case !ok:
					f.Evidence = append(f.Evidence, plan.noRoom(smallContext))
					f.Fix = &core.Fix{Summary: "Use a smaller version of this model", Manual: []string{"On the model's page at ollama.com, open Tags and pick a smaller version."}}
				case choice.context != plan.active && show.NumCtx() > 0:
					f.Evidence = append(f.Evidence, plan.fits(env, choice))
					f.Fix = &core.Fix{Summary: "Lower num_ctx in the model to " + commas(choice.context), Manual: []string{fmt.Sprintf("This model sets its own context. To change it, in `ollama run %s`, type `/set parameter num_ctx %d`, then `/save %s`.", m.Name, choice.context, m.Name)}}
				default:
					f.Evidence = append(f.Evidence, plan.fits(env, choice))
					f.Fix = plan.fix(env, choice)
					f.Next = nil // the fix is enough
				}
			}
			out = append(out, f)
		}
	}
	if hasGPU(env.Hardware) {
		for _, r := range env.RuntimesOf(core.KindLlamaServer) {
			if flag := cpuOnlyFlag(r.Process); flag != "" {
				f := finding("spill-01", core.Attention, r.Kind)
				f.Title = "llama-server runs entirely on the CPU"
				f.Evidence = []string{"started with " + flag + ", and this computer has a GPU"}
				f.Fix = &core.Fix{Summary: "Restart llama-server with the GPU", Manual: []string{"Restart llama-server without `" + flag + "`. By default it puts as many layers on the GPU as fit."}}
				f.Fix.Command = restartCommand(env, r.Process, strings.Fields(flag)[:1], "")
				out = append(out, f)
			}
		}
		if len(out) == 0 && ok == 0 {
			out = append(out, loggedSpill(env)...)
		}
	}
	if len(out) == 0 && ok > 0 {
		f := finding("spill-ok", core.Working, "")
		f.Evidence = []string{commas(ok) + " loaded " + plural(ok, "model", "models") + " fully on the GPU"}
		out = append(out, f)
	}
	return out
}

func hasGPU(h hw.Info) bool {
	return h.GPUVendor == hw.VendorNVIDIA || h.GPUVendor == hw.VendorAMD || h.GPUVendor == hw.VendorApple
}

// cpuOnlyFlag returns the llama-server option that keeps every layer on the
// CPU ("" if there is none).
func cpuOnlyFlag(p *core.Process) string {
	for _, name := range []string{"-ngl", "--gpu-layers", "--n-gpu-layers"} {
		if v, ok := p.Flag(name); ok && v == "0" {
			return name + " 0"
		}
	}
	for _, name := range []string{"-dev", "--device"} {
		if v, ok := p.Flag(name); ok && v == "none" {
			return name + " none"
		}
	}
	return ""
}

var (
	reOffloaded = regexp.MustCompile(`(?i)offloaded (\d+)/(\d+) layers to GPU`)
	reCompute   = regexp.MustCompile(`(?i)inference compute.*\blibrary=(\w+)`)
)

const (
	logTail   = 2 << 20
	logMaxAge = 7 * 24 * time.Hour
)

// loggedSpill reads the end of the log the Ollama app keeps on macOS and
// Windows (the Linux service logs to the journal instead). Only the layer
// counts are used; no log text enters the report.
func loggedSpill(env *core.Env) []core.Finding {
	if len(env.RuntimesOf(core.KindOllama)) == 0 {
		return nil
	}
	path := filepath.Join(env.Home, ".ollama", "logs", "server.log")
	if env.OS == "windows" && env.Getenv != nil && env.Getenv("LOCALAPPDATA") != "" {
		path = filepath.Join(env.Getenv("LOCALAPPDATA"), "Ollama", "server.log")
	}
	data, at, err := readTail(path, logTail)
	if err != nil || env.Now().Sub(at) > logMaxAge {
		return nil
	}
	on, total, cpuOnly := lastOffload(string(data))
	if !cpuOnly && on >= total {
		return nil
	}
	f := finding("spill-02", core.Attention, "ollama")
	if cpuOnly {
		f.Title = "Ollama did not find a usable GPU when it last started"
		f.Evidence = []string{"its log says it computes on the CPU, and this computer has a GPU"}
	} else {
		f.Evidence = []string{fmt.Sprintf("its log says %d of %d layers went to the GPU", on, total)}
	}
	f.Evidence = append(f.Evidence, tilde(env, path)+", last written "+at.Format("2 Jan 2006"))
	f.Next = []core.Next{{Label: "Load the model and run fineprint again to confirm"}}
	return []core.Finding{f}
}

// lastOffload returns the layer counts of the last model load in an Ollama
// log, or cpuOnly if Ollama found no GPU at its last start and loaded
// nothing since. Without either it returns 0 of 0.
func lastOffload(log string) (on, total int, cpuOnly bool) {
	for _, line := range strings.Split(log, "\n") {
		if m := reCompute.FindStringSubmatch(line); m != nil {
			on, total, cpuOnly = 0, 0, strings.EqualFold(m[1], "cpu")
		} else if m := reOffloaded.FindStringSubmatch(line); m != nil {
			a, err1 := strconv.Atoi(m[1])
			b, err2 := strconv.Atoi(m[2])
			if err1 == nil && err2 == nil && a <= b && b > 0 {
				on, total, cpuOnly = a, b, false
			}
		}
	}
	return on, total, cpuOnly
}

func readTail(path string, n int64) ([]byte, time.Time, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, time.Time{}, err
	}
	data, err := io.ReadAll(io.NewSectionReader(f, max(0, st.Size()-n), n))
	return data, st.ModTime(), err
}

func spillNext(env *core.Env) []core.Next {
	next := []core.Next{
		{Label: "Try a smaller quantization"},
		{Label: "Lower the context size"},
	}
	if !env.Options.NoSuggestions {
		next = append(next, core.Next{Label: "Run this model on MindYard (opt-in)", URL: MindYardURL + "&next=spill", Suggestion: true})
	}
	return next
}

func gib(b int64) string { return humanBytes(b) }
