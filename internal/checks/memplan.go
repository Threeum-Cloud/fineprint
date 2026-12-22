package checks

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/gguf"
	rt "github.com/threeum-cloud/fineprint/internal/runtime"
)

// Context lengths Fineprint proposes are multiples of contextStep, and never
// below minContext, where models stop being useful for documents and agents.
const (
	contextStep = 1024
	minContext  = 4096
)

// cacheShare is the size of Ollama's context cache compared with 16-bit
// values, by OLLAMA_KV_CACHE_TYPE. Quantized blocks hold 32 values and a
// 2-byte scale: q8_0 needs 34 bytes where f16 needs 64.
var cacheShare = map[string]float64{"": 1, "f16": 1, "q8_0": 34.0 / 64, "q4_0": 18.0 / 64}

// memPlan answers one question for a loaded model: which context length fits
// in the GPU's memory? The truncation and spill checks both use it, so their
// advice for one model never pulls in opposite directions.
type memPlan struct {
	limit    float64 // bytes the models may use
	fixed    float64 // weights and buffers, which do not grow with context
	perToken float64 // 16-bit cache bytes per token of context
	active   int     // tokens now
	trained  int     // tokens the model supports
	own      bool    // the model sets its own context, so the setting does not change it
	onGPU    bool    // the whole model is in the GPU's memory now
	vram     float64 // GPU memory it uses now
	cache    string  // OLLAMA_KV_CACHE_TYPE now
	name     string
	gpu      *gpuUse
}

// gpuUse is every model on the GPU. Ollama's settings apply to all of them,
// and they share the memory.
type gpuUse struct {
	plans   []*memPlan
	unknown float64  // memory of the models without a plan
	others  []string // their names
}

// newMemPlans plans every loaded model.
func newMemPlans(ctx context.Context, env *core.Env, c *rt.Client, running []rt.OllamaRunning) map[string]*memPlan {
	cache, _ := ollamaSetting(ctx, env, "OLLAMA_KV_CACHE_TYPE")
	parallel, _ := ollamaSetting(ctx, env, "OLLAMA_NUM_PARALLEL")
	all := &gpuUse{}
	plans := map[string]*memPlan{}
	for _, m := range running {
		show, err := c.OllamaShowModel(ctx, m.Name)
		active := m.ContextLength
		if active == 0 {
			active = show.NumCtx()
		}
		var p *memPlan
		if err == nil {
			p = newMemPlan(env, m, show, active, cache, parallel)
		}
		if p == nil {
			if m.SizeVRAM > 0 {
				all.unknown += float64(m.SizeVRAM)
				all.others = append(all.others, m.Name)
			}
			continue
		}
		p.gpu = all
		all.plans = append(all.plans, p)
		plans[m.Name] = p
	}
	return plans
}

// newMemPlan returns nil when there is too little information to plan: no
// GPU, an unknown amount of GPU memory, or a model without the usual
// attention sizes.
func newMemPlan(env *core.Env, m rt.OllamaRunning, show rt.OllamaShow, active int, cache, parallel string) *memPlan {
	share, known := cacheShare[cache]
	budget, what := memoryBudget(env.Hardware)
	perToken, ok := gguf.FromInfo(show.ModelInfo).KVCacheBytes(1)
	if !known || !ok || budget == 0 || what == systemMemory || !hasGPU(env.Hardware) || active <= 0 || m.Size <= 0 {
		return nil
	}
	p := &memPlan{limit: fitLimit * float64(budget), perToken: float64(perToken), active: active, trained: show.TrainedContext(),
		own: show.NumCtx() > 0, onGPU: float64(m.Size-m.SizeVRAM) < spillThreshold*float64(m.Size), vram: float64(m.SizeVRAM), cache: cache, name: m.Name}
	// Ollama reserves the whole context once for each parallel request.
	if n, err := strconv.Atoi(strings.TrimSpace(parallel)); err == nil && n > 1 {
		p.perToken *= float64(n)
	}
	p.fixed = float64(m.Size) - p.perToken*share*float64(active)
	if p.fixed <= 0 {
		return nil // the numbers do not add up, for example with sliding-window attention
	}
	return p
}

// needs is the memory the model takes with a context of n tokens.
func (p *memPlan) needs(n int, cache string) float64 {
	return p.fixed + p.perToken*cacheShare[cache]*float64(n)
}

// memChoice is one setting of context length and cache type.
type memChoice struct {
	context int
	cache   string
}

// beside is the memory another loaded model takes when p's settings change to
// c.
func (p *memPlan) beside(o *memPlan, c memChoice) float64 {
	n := o.active
	if c.context != p.active && !p.own && !o.own {
		n = c.context
		if o.trained > 0 {
			n = min(n, o.trained)
		}
		if o.trained <= 0 || o.active != min(p.active, o.trained) {
			// An app asked for a context of its own, so a lower setting
			// may not change it.
			n = max(n, o.active)
		}
	}
	return o.needs(n, c.cache)
}

// roomFor reports whether every loaded model still fits with the settings c,
// each by itself and all of them together.
func (p *memPlan) roomFor(c memChoice) bool {
	sum := p.gpu.unknown + p.needs(c.context, c.cache)
	for _, o := range p.gpu.plans {
		if o == p {
			continue
		}
		need := p.beside(o, c)
		if need > p.limit {
			return false
		}
		if !o.onGPU {
			need = min(need, o.vram) // at least keep the part that is there
		}
		sum += need
	}
	return sum <= p.limit
}

// forMore picks the best way to get closer to want tokens of context, or
// false when nothing noticeably longer than today's context fits.
func (p *memPlan) forMore(want int) (memChoice, bool) {
	small := p.smallerCache()
	for _, cache := range []string{p.cache, small} {
		if c := (memChoice{want, cache}); p.roomFor(c) {
			return c, true
		}
	}
	for n := want; n >= p.active+2*contextStep; n = (n - 1) / contextStep * contextStep {
		if c := (memChoice{n, small}); p.roomFor(c) {
			return c, true
		}
	}
	return memChoice{}, false
}

// alone is the plan for when the other models are unloaded.
func (p *memPlan) alone() *memPlan {
	a := *p
	a.gpu = &gpuUse{plans: []*memPlan{&a}}
	return &a
}

// others names the other loaded models.
func (p *memPlan) others() []string {
	names := slices.Clone(p.gpu.others)
	for _, o := range p.gpu.plans {
		if o != p {
			names = append(names, o.name)
		}
	}
	return names
}

// toFit picks the smallest sacrifice that puts the whole model on the GPU:
// first a more compact cache at the same context, then a shorter context.
func (p *memPlan) toFit() (memChoice, bool) {
	small := p.smallerCache()
	if c := (memChoice{p.active, small}); small != p.cache && p.roomFor(c) {
		return c, true
	}
	for _, try := range []struct {
		cache string
		least int
	}{{p.cache, 2 * minContext}, {small, minContext}} {
		for n := (p.active - 1) / contextStep * contextStep; n >= try.least; n -= contextStep {
			if c := (memChoice{n, try.cache}); p.roomFor(c) {
				return c, true
			}
		}
	}
	return memChoice{}, false
}

func (p *memPlan) canFit() bool {
	_, ok := p.toFit()
	return ok
}

// smallerCache is the most compact cache Fineprint proposes. A model with its
// own context gets advice about that alone, so its cache stays as it is.
func (p *memPlan) smallerCache() string {
	if p.own {
		return p.cache
	}
	if p.cache == "" || p.cache == "f16" {
		return "q8_0"
	}
	return p.cache
}

// crowded reports that the model would fit by itself, so something else is
// using the GPU's memory.
func (p *memPlan) crowded() bool { return p.needs(p.active, p.cache) <= p.limit }

// fix turns a choice into settings for Ollama.
func (p *memPlan) fix(env *core.Env, c memChoice) *core.Fix {
	var vars []envVar
	var parts []string
	if c.context != p.active {
		vars = append(vars, envVar{"OLLAMA_CONTEXT_LENGTH", fmt.Sprint(c.context)})
		parts = append(parts, "set the context length to "+commas(c.context))
	}
	if c.cache != p.cache {
		vars = append(vars, envVar{"OLLAMA_KV_CACHE_TYPE", c.cache})
		parts = append(parts, "store the context in 8 bits, which takes about half the memory")
	}
	s := strings.Join(parts, ", and ")
	inApp := ""
	if c.context != p.active {
		inApp = "move Context length to " + commas(c.context)
	}
	f := ollamaEnvFix(env, strings.ToUpper(s[:1])+s[1:], inApp, vars...)
	f.Manual = append(f.Manual, "Ollama uses these settings for every model it loads.")
	return f
}

// fits describes how a choice uses the memory.
func (p *memPlan) fits(env *core.Env, c memChoice) string {
	budget, what := memoryBudget(env.Hardware)
	with := ""
	if c.cache != p.cache {
		with = " stored in 8 bits"
	}
	return fmt.Sprintf("with a context of %s tokens%s, the model would use about %s of the %s of %s", commas(c.context), with, gib(int64(p.needs(c.context, c.cache))), gib(int64(budget)), what) //nolint:gosec // no computer has 8 exabytes
}

// noRoom says how small the model itself must be for want tokens to fit.
func (p *memPlan) noRoom(want int) string {
	left := p.limit - p.perToken*cacheShare[p.smallerCache()]*float64(want)
	now := fmt.Sprintf("the model itself takes about %s before any context", gib(int64(p.fixed)))
	if left < 5e8 {
		return now
	}
	return fmt.Sprintf("%s; a version of about %s or less leaves room for %s tokens", now, gib(int64(left)), commas(want))
}
