package checks

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
	rt "github.com/threeum-cloud/local-ai-doctor/internal/runtime"
)

// Truncation finds servers whose context window is smaller than the
// model's trained context, so long prompts are silently cut. With --deep it
// confirms the fault end to end with a needle placed near the start of a
// long prompt.
type Truncation struct{}

// Name implements doctor.Check.
func (Truncation) Name() string { return "truncation" }

// smallContext is the size below which a mismatch is worth reporting: a
// server deliberately set to 32k for a 128k model is a choice, a server at
// 4k is almost always a default nobody chose.
const smallContext = 16384

// Run implements doctor.Check.
func (Truncation) Run(ctx context.Context, env *doctor.Env) []doctor.Finding {
	var out []doctor.Finding
	ok := 0
	for _, r := range env.Runtimes {
		if !r.Reachable {
			continue
		}
		c := rt.New(r.Endpoint, env.HTTP)
		switch r.Kind {
		case doctor.KindOllama:
			fs, n := ollamaTruncation(ctx, env, r, c)
			out = append(out, fs...)
			ok += n
		case doctor.KindLlamaServer:
			fs, n := llamaTruncation(ctx, env, r, c)
			out = append(out, fs...)
			ok += n
		}
		if env.Options.Deep {
			out = append(out, needleTest(ctx, env, r, c)...)
		}
	}
	// Collapse: a confirmed finding replaces the settings-level one for the
	// same subject.
	out = dedupeTrunc(out)
	if ok > 0 && !hasID(out, "trunc-01", "trunc-02") {
		f := finding("trunc-ok", doctor.Working, "")
		f.Evidence = []string{commas(ok) + " loaded " + plural(ok, "model", "models") + " checked"}
		out = append(out, f)
	}
	return out
}

func ollamaTruncation(ctx context.Context, env *doctor.Env, r *doctor.Runtime, c *rt.Client) ([]doctor.Finding, int) {
	running, err := c.OllamaPS(ctx)
	if err != nil {
		return nil, 0
	}
	var out []doctor.Finding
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
		f := finding("trunc-01", doctor.Attention, m.Name)
		f.Title = "Long prompts are cut short (" + m.Name + ")"
		f.Evidence = []string{
			fmt.Sprintf("%s a context of %s tokens; the model was trained for %s", source, commas(active), commas(trained)),
			"prompts longer than " + commas(active) + " tokens lose their beginning without any error",
		}
		f.Fix = ollamaEnvFix(env, "OLLAMA_CONTEXT_LENGTH", fmt.Sprint(suggest), fmt.Sprintf("Set the context length to %s", commas(suggest)), "aidoctor-context.conf")
		f.Fix.Manual = append(f.Fix.Manual, fmt.Sprintf("Or set it for this model only: `/set parameter num_ctx %d` in `ollama run`, or \"num_ctx\": %d in API options.", suggest, suggest))
		out = append(out, f)
	}
	return out, ok
}

func llamaTruncation(ctx context.Context, env *doctor.Env, r *doctor.Runtime, c *rt.Client) ([]doctor.Finding, int) {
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
	f := finding("trunc-01", doctor.Attention, "llama-server")
	f.Title = "Long prompts are cut short (llama-server)"
	f.Evidence = []string{
		fmt.Sprintf("each slot has a context of %s tokens; the model was trained for %s", commas(active), commas(trained)),
	}
	if props.TotalSlots > 1 {
		f.Evidence = append(f.Evidence, fmt.Sprintf("the total context is shared by %d parallel slots", props.TotalSlots))
	}
	f.Fix = &doctor.Fix{
		Summary: fmt.Sprintf("Restart llama-server with -c %d", suggest*max(props.TotalSlots, 1)),
		Manual: []string{
			fmt.Sprintf("Restart llama-server with `-c %d` (the total is divided between `--parallel` slots).", suggest*max(props.TotalSlots, 1)),
		},
	}
	return []doctor.Finding{f}, 0
}

// needleTest sends one long prompt with a random code near the start and
// asks for it at the end. It is the end-to-end confirmation: what the
// server reports evaluating, and whether the model could see the start.
func needleTest(ctx context.Context, env *doctor.Env, r *doctor.Runtime, c *rt.Client) []doctor.Finding {
	model := pickModel(ctx, r, c)
	if model == "" {
		return nil
	}
	code := randomCode()
	target := 12000 // tokens: above common 4k/8k defaults, below most trained sizes
	prompt := needlePrompt(code, target)
	sent := len(prompt) / 4 // rough: ~4 characters per token for English
	method := "estimated at ~4 characters per token"
	if r.Kind == doctor.KindLlamaServer {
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
		f := finding("trunc-02", doctor.NotChecked, subject)
		f.Title = "Long-prompt test did not complete (" + model + ")"
		f.Evidence = []string{err.Error()}
		return []doctor.Finding{f}
	}
	answer := ""
	if len(resp.Choices) > 0 {
		answer = resp.Choices[0].Message.Content
	}
	read := resp.Usage.PromptTokens
	found := strings.Contains(strings.ToUpper(answer), code)
	cut := read > 0 && float64(read) < 0.8*float64(sent)
	if found && !cut {
		f := finding("trunc-ok", doctor.Working, subject)
		f.Title = "Long prompts reach the model in full (" + model + ")"
		f.Evidence = []string{fmt.Sprintf("sent ~%s tokens (%s), server read %s, marker recalled", commas(sent), method, commas(read))}
		return []doctor.Finding{f}
	}
	if !found && !cut {
		// The model saw everything but did not answer; that is a model
		// limitation, not truncation.
		return nil
	}
	f := finding("trunc-02", doctor.Attention, subject)
	f.Title = "Long prompts are cut short (" + model + ", confirmed)"
	f.Evidence = []string{fmt.Sprintf("sent %s tokens (%s), model read %s", commas(sent), method, commas(read))}
	if !found {
		f.Evidence = append(f.Evidence, "the marker placed near the start of the prompt could not be recalled")
	}
	f.Fix = &doctor.Fix{Summary: "Raise the context size", Manual: []string{"See `aidoctor explain trunc-01` for how to raise the context size for " + doctor.RuntimeDisplayName(r.Kind) + "."}}
	return []doctor.Finding{f}
}

func pickModel(ctx context.Context, r *doctor.Runtime, c *rt.Client) string {
	if r.Kind == doctor.KindOllama {
		if ps, err := c.OllamaPS(ctx); err == nil && len(ps) > 0 {
			return ps[0].Name
		}
		return ""
	}
	if r.Kind == doctor.KindLMStudio {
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

func dedupeTrunc(fs []doctor.Finding) []doctor.Finding {
	confirmed := map[string]bool{}
	for _, f := range fs {
		if f.ID == "trunc-02" && f.Severity == doctor.Attention {
			confirmed[f.Subject] = true
		}
	}
	var out []doctor.Finding
	for _, f := range fs {
		if f.ID == "trunc-01" && confirmed[f.Subject] {
			continue
		}
		out = append(out, f)
	}
	return out
}

func hasID(fs []doctor.Finding, ids ...string) bool {
	for _, f := range fs {
		for _, id := range ids {
			if f.ID == id {
				return true
			}
		}
	}
	return false
}
