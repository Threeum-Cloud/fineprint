package checks

import (
	"context"
	"fmt"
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
	limit    float64 // bytes one model may use
	fixed    float64 // weights and buffers, which do not grow with context
	perToken float64 // 16-bit cache bytes per token of context
	active   int     // tokens now
	trained  int     // tokens the model supports
	cache    string  // OLLAMA_KV_CACHE_TYPE now
	name     string
}

// newMemPlans plans every loaded model. They are looked at together because
// Ollama's settings apply to all of them.
func newMemPlans(ctx context.Context, env *core.Env, c *rt.Client, running []rt.OllamaRunning) map[string]*memPlan {
	cache, _ := ollamaSetting(ctx, env, "OLLAMA_KV_CACHE_TYPE")
	plans := map[string]*memPlan{}
	for _, m := range running {
		show, err := c.OllamaShowModel(ctx, m.Name)
		if err != nil {
			continue
		}
		active := m.ContextLength
		if active == 0 {
			active = show.NumCtx()
		}
		if p := newMemPlan(env, m, show, active, cache); p != nil {
			plans[m.Name] = p
		}
	}
	return plans
}

// newMemPlan returns nil when there is too little information to plan: no
// GPU, an unknown amount of GPU memory, or a model without the usual
// attention sizes.
func newMemPlan(env *core.Env, m rt.OllamaRunning, show rt.OllamaShow, active int, cache string) *memPlan {
	share, known := cacheShare[cache]
	budget, _ := memoryBudget(env.Hardware)
	perToken, ok := gguf.FromInfo(show.ModelInfo).KVCacheBytes(1)
	if !known || !ok || budget == 0 || !hasGPU(env.Hardware) || active <= 0 || m.Size <= 0 {
		return nil
	}
	p := &memPlan{limit: fitLimit * float64(budget), perToken: float64(perToken), active: active, trained: show.TrainedContext(), cache: cache, name: m.Name}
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

// largest is the longest context that fits, rounded down to a step.
func (p *memPlan) largest(cache string) int {
	n := int((p.limit - p.fixed) / (p.perToken * cacheShare[cache]))
	if p.trained > 0 {
		n = min(n, p.trained)
	}
	if n < contextStep {
		return 0
	}
	if p.trained > 0 && n == p.trained {
		return n
	}
	return n / contextStep * contextStep
}

// memChoice is one setting of context length and cache type.
type memChoice struct {
	context int
	cache   string
}

// forMore picks the best way to get closer to want tokens of context, or
// false when nothing noticeably longer than today's context fits. The
// setting is shared, so it must not push another loaded model off the GPU.
func (p *memPlan) forMore(want int, all map[string]*memPlan) (memChoice, bool) {
	c, ok := p.alone(want)
	if !ok {
		return c, false
	}
	for _, o := range all {
		if o != p && o.needs(c.context, c.cache) > o.limit {
			if n := o.largest(c.cache); n >= p.active+2*contextStep {
				c.context = min(c.context, n)
			}
		}
	}
	return c, true
}

func (p *memPlan) alone(want int) (memChoice, bool) {
	if p.needs(want, p.cache) <= p.limit {
		return memChoice{want, p.cache}, true
	}
	small := p.smallerCache()
	if p.needs(want, small) <= p.limit {
		return memChoice{want, small}, true
	}
	if n := min(want, p.largest(small)); n >= p.active+2*contextStep {
		return memChoice{n, small}, true
	}
	return memChoice{}, false
}

// toFit picks the smallest sacrifice that puts the whole model on the GPU:
// first a more compact cache at the same context, then a shorter context.
func (p *memPlan) toFit() (memChoice, bool) {
	small := p.smallerCache()
	if small != p.cache && p.needs(p.active, small) <= p.limit {
		return memChoice{p.active, small}, true
	}
	if n := p.largest(p.cache); n >= 2*minContext && n < p.active {
		return memChoice{n, p.cache}, true
	}
	if n := p.largest(small); n >= minContext && n < p.active {
		return memChoice{n, small}, true
	}
	return memChoice{}, false
}

func (p *memPlan) smallerCache() string {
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
