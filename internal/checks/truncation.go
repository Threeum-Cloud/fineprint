package checks

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
	rt "github.com/threeum-cloud/fineprint/internal/runtime"
	"github.com/threeum-cloud/fineprint/internal/state"
)

// Truncation finds servers whose context window is smaller than the
// model's trained context, so long prompts are silently cut. With --deep it
// confirms the fault end to end with a needle placed near the start of a
// long prompt.
type Truncation struct{}

// Name implements core.Check.
func (Truncation) Name() string { return "truncation" }

// smallContext is the size below which a mismatch is worth reporting: a
// server deliberately set to 32k for a 128k model is a choice, a server at
// 4k is almost always a default nobody chose.
const smallContext = 16384

// Run implements core.Check.
func (Truncation) Run(ctx context.Context, env *core.Env) []core.Finding {
	var out []core.Finding
	ok := 0
	for _, r := range env.Runtimes {
		if r.Kind == core.KindOllama && !ollamaHasLoadedModel(ctx, env, r) {
			out = append(out, ollamaContextSetting(ctx, env)...)
		}
		if !r.Reachable {
			continue
		}
		c := rt.New(r.Endpoint, env.HTTP)
		switch r.Kind {
		case core.KindOllama:
			fs, n := ollamaTruncation(ctx, env, c)
			out = append(out, fs...)
			ok += n
		case core.KindLlamaServer:
			fs, n := llamaTruncation(ctx, env, r, c)
			out = append(out, fs...)
			ok += n
		case core.KindLMStudio:
			fs, n := lmStudioTruncation(ctx, c)
			out = append(out, fs...)
			ok += n
		}
		if env.Options.Deep {
			out = append(out, needleTest(ctx, r, c)...)
		}
	}
	// Collapse: a confirmed finding replaces the settings-level one for the
	// same subject.
	out = dedupeTrunc(out)
	if ok > 0 && !hasID(out, "trunc-01", "trunc-02", "trunc-03") {
		f := finding("trunc-ok", core.Working, "")
		f.Evidence = []string{commas(ok) + " loaded " + plural(ok, "model", "models") + " checked"}
		out = append(out, f)
	}
	return out
}

func ollamaTruncation(ctx context.Context, env *core.Env, c *rt.Client) ([]core.Finding, int) {
	running, err := c.OllamaPS(ctx)
	if err != nil {
		return nil, 0
	}
	plans := newMemPlans(ctx, env, c, running)
	var out []core.Finding
	ok := 0
	for _, m := range running {
		show, err := c.OllamaShowModel(ctx, m.Name)
		if err != nil {
			continue
		}
		trained := show.TrainedContext()
		active := m.ContextLength
		source := "server reports"
		if active == 0 {
			active = show.NumCtx()
			source = "model sets num_ctx"
		}
		if active == 0 || trained == 0 {
			continue
		}
		if active >= trained || active >= smallContext {
			ok++
			continue
		}
		suggest := min(trained, smallContext)
		cache, _ := ollamaSetting(ctx, env, "OLLAMA_KV_CACHE_TYPE")
		plan := plans[m.Name]
		choice := memChoice{suggest, cache}
		fits := true
		if plan != nil {
			choice, fits = plan.forMore(suggest)
		}
		if !fits && active >= 2*minContext {
			ok++ // already about as long as this GPU allows
			continue
		}
		f := finding("trunc-01", core.Attention, m.Name)
		f.Title = "Long prompts are cut short (" + m.Name + ")"
		f.Evidence = []string{
			fmt.Sprintf("%s a context of %s tokens; the model was trained for %s", source, commas(active), commas(trained)),
			"prompts longer than " + commas(active) + " tokens lose their beginning without any error",
		}
		perModel := fmt.Sprintf("in `ollama run %s`, type `/set parameter num_ctx %d`, then `/save %s`", m.Name, choice.context, m.Name)
		var others []string
		if !fits {
			if _, ok := plan.alone().forMore(suggest); ok {
				others = plan.others()
			}
		}
		switch {
		case len(others) > 0:
			f.Evidence = append(f.Evidence, "a longer context fits on the GPU, but not together with "+strings.Join(others, ", "))
			f.Fix = &core.Fix{Summary: "Unload the other " + plural(len(others), "model", "models") + ", then check again", Manual: []string{"Run `ollama stop " + others[0] + "`, then run Fineprint again: it works out the context that fits."}}
		case !fits:
			// A longer context here would only push more of the model onto
			// the slow CPU, so say that instead of offering it.
			f.Title = "Long prompts are cut short, and a longer context does not fit (" + m.Name + ")"
			f.Evidence = append(f.Evidence, plan.noRoom(suggest))
			f.Fix = &core.Fix{Summary: "Use a smaller version of this model, then raise the context", Manual: []string{"On the model's page at ollama.com, open Tags and pick a smaller version. Then run Fineprint again: it works out the context that fits."}}
		case show.NumCtx() > 0:
			// num_ctx in the model wins over the server's setting.
			f.Fix = &core.Fix{Summary: "Raise num_ctx in the model to " + commas(choice.context), Manual: []string{"This model sets its own context. To change it, " + perModel + "."}}
		case plan != nil:
			f.Evidence = append(f.Evidence, plan.fits(env, choice))
			f.Fix = plan.fix(env, choice)
		default:
			f.Fix = ollamaEnvFix(env, "Set the context length to "+commas(suggest), "move Context length to "+commas(suggest), envVar{"OLLAMA_CONTEXT_LENGTH", fmt.Sprint(suggest)})
			f.Fix.Manual = append(f.Fix.Manual, "Or set it for this model only: "+perModel+".")
		}
		out = append(out, f)
	}
	return out, ok
}

// ollamaHasLoadedModel reports whether the server can say which context it
// really uses, which is better evidence than a setting.
func ollamaHasLoadedModel(ctx context.Context, env *core.Env, r *core.Runtime) bool {
	if !r.Reachable {
		return false
	}
	ps, err := rt.New(r.Endpoint, env.HTTP).OllamaPS(ctx)
	return err == nil && len(ps) > 0
}

// ollamaContextSetting reports an OLLAMA_CONTEXT_LENGTH that will cut long
// prompts once a model is loaded, or that Ollama cannot use.
func ollamaContextSetting(ctx context.Context, env *core.Env) []core.Finding {
	const name = "OLLAMA_CONTEXT_LENGTH"
	value, source := ollamaSetting(ctx, env, name)
	if value == "" {
		return nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err == nil && (n == 0 || n >= smallContext) {
		return nil // 0 is Ollama's own default
	}
	if err == nil && n > 0 && setByFineprint(env, name, value) {
		return nil // an earlier fix chose it, because no more fits on this GPU
	}
	f := finding("trunc-03", core.Attention, "ollama")
	if err != nil || n < 0 {
		f.Title = "Ollama's context length setting is not a valid number"
	} else {
		f.Title = "Ollama is set to cut prompts after " + commas(n) + " tokens"
	}
	f.Evidence = []string{name + "=" + truncate(value, 40) + " (" + source + ")"}
	f.Fix = ollamaEnvFix(env, "Set the context length to "+commas(smallContext), "move Context length to "+commas(smallContext), envVar{name, strconv.Itoa(smallContext)})
	return []core.Finding{f}
}

// setByFineprint reports whether a fix that was not undone gave the setting
// its current value.
func setByFineprint(env *core.Env, name, value string) bool {
	manifests, _ := filepath.Glob(filepath.Join(env.StateDir, "backups", "*", "manifest.json"))
	for _, m := range manifests {
		var rec struct {
			Undone bool `json:"undone"`
			Steps  []struct {
				Change core.Change `json:"change"`
			} `json:"steps"`
		}
		if err := state.ReadJSON(m, &rec); err != nil || rec.Undone {
			continue
		}
		for _, s := range rec.Steps {
			c := s.Change
			if c.Kind == core.SetUserEnv && c.Name == name && c.Value == value {
				return true
			}
			if c.Kind == core.WriteFile && strings.Contains(c.Content, name+"="+value+`"`) {
				return true
			}
		}
	}
	return false
}

func lmStudioTruncation(ctx context.Context, c *rt.Client) ([]core.Finding, int) {
	models, err := c.LMStudioModels(ctx)
	if err != nil {
		return nil, 0
	}
	var out []core.Finding
	ok := 0
	for _, m := range models {
		active, trained := m.LoadedContextLength, m.MaxContextLength
		if m.State != "loaded" || m.Type == "embeddings" || active == 0 || trained == 0 {
			continue
		}
		if active >= trained || active >= smallContext {
			ok++
			continue
		}
		f := finding("trunc-01", core.Attention, m.ID)
		f.Title = "Long prompts are cut short (" + m.ID + ")"
		f.Evidence = []string{fmt.Sprintf("LM Studio loaded it with a context of %s tokens; the model supports %s", commas(active), commas(trained))}
		f.Fix = &core.Fix{Summary: "Load the model with a larger context", Manual: []string{fmt.Sprintf("In LM Studio, open the model's load settings, set Context Length to %d, and load the model again.", min(trained, smallContext))}}
		out = append(out, f)
	}
	return out, ok
}

func llamaTruncation(ctx context.Context, env *core.Env, r *core.Runtime, c *rt.Client) ([]core.Finding, int) {
	props, err := c.LlamaProps(ctx)
	if err != nil {
		return nil, 0
	}
	trained, err := c.LlamaTrainedContext(ctx)
	active := props.Ctx()
	if err != nil || trained == 0 || active == 0 {
		return nil, 0
	}
	if active >= trained || active >= smallContext {
		return nil, 1
	}
	suggest := min(trained, smallContext)
	f := finding("trunc-01", core.Attention, "llama-server")
	f.Title = "Long prompts are cut short (llama-server)"
	f.Evidence = []string{
		fmt.Sprintf("each slot has a context of %s tokens; the model was trained for %s", commas(active), commas(trained)),
	}
	if props.TotalSlots > 1 {
		f.Evidence = append(f.Evidence, fmt.Sprintf("the total context is shared by %d parallel slots", props.TotalSlots))
	}
	f.Fix = &core.Fix{
		Summary: fmt.Sprintf("Restart llama-server with -c %d", suggest*max(props.TotalSlots, 1)),
		Manual: []string{
			fmt.Sprintf("Restart llama-server with `-c %d` (the total is divided between `--parallel` slots).", suggest*max(props.TotalSlots, 1)),
		},
	}
	f.Fix.Command = restartCommand(env, r.Process, []string{"-c", "--ctx-size"}, fmt.Sprint(suggest*max(props.TotalSlots, 1)))
	return []core.Finding{f}, 0
}

// needleTest sends one long prompt with a random code near the start and
// asks for it at the end. It is the end-to-end confirmation: what the
// server reports evaluating, and whether the model could see the start.
func needleTest(ctx context.Context, r *core.Runtime, c *rt.Client) []core.Finding {
	model := pickModel(ctx, r, c)
	if model == "" {
		return nil
	}
	code := randomCode()
	target := 12000 // tokens: above common 4k/8k defaults, below most trained sizes
	prompt := needlePrompt(code, target)
	sent := len(prompt) / 4 // rough: ~4 characters per token for English
	method := "estimated at ~4 characters per token"
	if r.Kind == core.KindLlamaServer {
		if n, err := c.LlamaTokenize(ctx, prompt); err == nil && n > 0 {
			sent, method = n, "counted with the model's tokenizer"
		}
	}
	dctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	resp, err := c.Chat(dctx, rt.ChatRequest{
		Model:       model,
		Messages:    []rt.ChatMessage{{Role: "user", Content: prompt}},
		MaxTokens:   24,
		Temperature: 0,
	})
	subject := model
	if err != nil {
		f := finding("trunc-02", core.NotChecked, subject)
		f.Title = "Long-prompt test did not complete (" + model + ")"
		f.Evidence = []string{err.Error()}
		return []core.Finding{f}
	}
	answer := ""
	if len(resp.Choices) > 0 {
		answer = resp.Choices[0].Message.Content
	}
	read := resp.Usage.PromptTokens
	found := strings.Contains(strings.ToUpper(answer), code)
	cut := read > 0 && float64(read) < 0.8*float64(sent)
	if found && !cut {
		f := finding("trunc-ok", core.Working, subject)
		f.Title = "Long prompts reach the model in full (" + model + ")"
		f.Evidence = []string{fmt.Sprintf("sent ~%s tokens (%s), server read %s, marker recalled", commas(sent), method, commas(read))}
		return []core.Finding{f}
	}
	if !found && !cut {
		// The model saw everything but did not answer; that is a model
		// limitation, not truncation.
		return nil
	}
	f := finding("trunc-02", core.Attention, subject)
	f.Title = "Long prompts are cut short (" + model + ", confirmed)"
	f.Evidence = []string{fmt.Sprintf("sent %s tokens (%s), model read %s", commas(sent), method, commas(read))}
	if !found {
		f.Evidence = append(f.Evidence, "the marker placed near the start of the prompt could not be recalled")
	}
	f.Fix = &core.Fix{Summary: "Raise the context size", Manual: []string{"See `fineprint explain trunc-01` for how to raise the context size for " + core.RuntimeDisplayName(r.Kind) + "."}}
	return []core.Finding{f}
}

func pickModel(ctx context.Context, r *core.Runtime, c *rt.Client) string {
	if r.Kind == core.KindOllama {
		if ps, err := c.OllamaPS(ctx); err == nil && len(ps) > 0 {
			return ps[0].Name
		}
		return ""
	}
	if r.Kind == core.KindLMStudio {
		if ms, err := c.LMStudioModels(ctx); err == nil {
			for _, m := range ms {
				if m.State == "loaded" && m.Type != "embeddings" {
					return m.ID
				}
			}
		}
		return ""
	}
	ids, err := c.Models(ctx)
	if err != nil || len(ids) == 0 {
		return ""
	}
	return ids[0]
}

const filler = "The committee reviewed the quarterly logistics schedule, noted the routine maintenance windows for each depot, and confirmed that no changes were needed for the coming period. "

func needlePrompt(code string, targetTokens int) string {
	var b strings.Builder
	b.WriteString("Remember this: the access code is " + code + ".\n\n")
	for b.Len() < targetTokens*4 {
		b.WriteString(filler)
	}
	b.WriteString("\n\nQuestion: what is the access code given at the very start? Reply with the code only.")
	return b.String()
}

func randomCode() string {
	words := []string{"ZEBRA", "ORCHID", "GRANITE", "COMET", "MAPLE", "HARBOR"}
	w, _ := rand.Int(rand.Reader, big.NewInt(int64(len(words))))
	n, _ := rand.Int(rand.Reader, big.NewInt(9000))
	return fmt.Sprintf("%s-%d", words[w.Int64()], 1000+n.Int64())
}

func dedupeTrunc(fs []core.Finding) []core.Finding {
	confirmed := map[string]bool{}
	for _, f := range fs {
		if f.ID == "trunc-02" && f.Severity == core.Attention {
			confirmed[f.Subject] = true
		}
	}
	var out []core.Finding
	for _, f := range fs {
		if f.ID == "trunc-01" && confirmed[f.Subject] {
			continue
		}
		out = append(out, f)
	}
	return out
}

func hasID(fs []core.Finding, ids ...string) bool {
	for _, f := range fs {
		for _, id := range ids {
			if f.ID == id {
				return true
			}
		}
	}
	return false
}
