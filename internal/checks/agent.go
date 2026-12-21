package checks

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
	rt "github.com/threeum-cloud/fineprint/internal/runtime"
)

// Agent asks each reachable endpoint's loaded model to make one simple
// tool call and checks that the reply is a well-formed call to that tool.
// It sends a prompt, so it runs only with --deep.
type Agent struct{}

// Name implements core.Check.
func (Agent) Name() string { return "agent" }

var weatherTool = map[string]any{
	"type": "function",
	"function": map[string]any{
		"name":        "get_weather",
		"description": "Get the current weather for a city.",
		"parameters": map[string]any{
			"type":       "object",
			"properties": map[string]any{"city": map[string]any{"type": "string"}},
			"required":   []string{"city"},
		},
	},
}

// Run implements core.Check.
func (Agent) Run(ctx context.Context, env *core.Env) []core.Finding {
	if !env.Options.Deep {
		return nil
	}
	var out []core.Finding
	for _, r := range env.Runtimes {
		if !r.Reachable || r.Kind == core.KindLlamaRPC || r.Kind == core.KindMCPInspector {
			continue
		}
		c := rt.New(r.Endpoint, env.HTTP)
		model := pickModel(ctx, r, c)
		if model == "" {
			continue
		}
		dctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		resp, err := c.Chat(dctx, rt.ChatRequest{
			Model:       model,
			Messages:    []rt.ChatMessage{{Role: "user", Content: "What is the weather in Paris right now? Use the tool."}},
			MaxTokens:   256,
			Temperature: 0,
			Tools:       []any{weatherTool},
		})
		cancel()
		subject := r.Kind + "/" + model
		if err != nil {
			f := finding("agent-01", core.NotChecked, subject)
			f.Title = "Tool-call test did not complete (" + model + ")"
			f.Evidence = []string{err.Error()}
			out = append(out, f)
			continue
		}
		if problem := toolCallProblem(resp); problem != "" {
			f := finding("agent-01", core.Attention, subject)
			f.Title = "Tool calls from " + core.RuntimeDisplayName(r.Kind) + " are unreliable (" + model + ")"
			f.Evidence = []string{problem}
			f.Fix = &core.Fix{Summary: "Check the runtime version and chat template", Manual: []string{"Update the runtime, then see `fineprint explain agent-01`."}}
			out = append(out, f)
			continue
		}
		f := finding("agent-ok", core.Working, subject)
		f.Title = "Agent ready: " + core.RuntimeDisplayName(r.Kind) + " (" + model + ")"
		f.Evidence = []string{"returned a valid get_weather call"}
		out = append(out, f)
	}
	return out
}

func toolCallProblem(resp rt.ChatResponse) string {
	if len(resp.Choices) == 0 {
		return "the reply had no choices"
	}
	msg := resp.Choices[0].Message
	if len(msg.ToolCalls) == 0 {
		if strings.Contains(msg.Content, "get_weather") {
			return "the model wrote the tool call as text instead of a structured call (usually a template or parser problem)"
		}
		return "the model answered without calling the tool"
	}
	call := msg.ToolCalls[0].Function
	if call.Name != "get_weather" {
		return "the model called an unknown tool: " + truncate(call.Name, 40)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return "the tool arguments are not valid JSON"
	}
	if _, ok := args["city"].(string); !ok {
		return "the tool arguments are missing the required \"city\" field"
	}
	return ""
}
