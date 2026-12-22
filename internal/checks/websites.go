package checks

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/core"
	rt "github.com/threeum-cloud/fineprint/internal/runtime"
)

// Websites finds servers that let a page from any website read their
// answers. It asks each server for its version or model list the way such a
// page would, and looks at what the server tells the browser.
type Websites struct{}

// Name implements core.Check.
func (Websites) Name() string { return "websites" }

// strangeOrigin stands for "some website". The .invalid ending can never be
// a real address.
const strangeOrigin = "https://fineprint.invalid"

// llamaCORSBuild is a llama.cpp build that has --cors-origins, which was
// added in the middle of July 2026.
const llamaCORSBuild = 10050

// Run implements core.Check.
func (Websites) Run(ctx context.Context, env *core.Env) []core.Finding {
	var out []core.Finding
	var closed []string
	for _, r := range env.Runtimes {
		path := "/v1/models"
		switch r.Kind {
		case core.KindOllama:
			path = "/api/version"
		case core.KindLlamaServer, core.KindLMStudio, core.KindVLLM, core.KindMLX:
		default:
			continue
		}
		if !r.Reachable || hasAPIKey(r) {
			continue
		}
		name := core.RuntimeDisplayName(r.Kind)
		open, err := rt.New(r.Endpoint, env.HTTP).AllowsOrigin(ctx, path, strangeOrigin)
		if err != nil {
			continue // the runtimes check reports servers that do not answer
		}
		if !open {
			closed = append(closed, name)
			continue
		}
		f := finding("web-01", core.Attention, r.Kind)
		f.Title = "Any website you open can use " + name
		f.Evidence = []string{"it allowed a page on a made-up website (" + strangeOrigin + ") to read its answers"}
		f.Fix = websiteFix(ctx, env, r)
		out = append(out, f)
	}
	if len(closed) > 0 {
		f := finding("web-ok", core.Working, "")
		f.Evidence = []string{strings.Join(closed, ", ")}
		out = append(out, f)
	}
	return out
}

func websiteFix(ctx context.Context, env *core.Env, r *core.Runtime) *core.Fix {
	switch r.Kind {
	case core.KindOllama:
		// Keep the addresses the user allowed on purpose. Pages on this
		// computer are always allowed by Ollama.
		var keep []string
		value, _ := ollamaSetting(ctx, env, "OLLAMA_ORIGINS")
		for _, o := range strings.Split(value, ",") {
			switch o = strings.TrimSpace(o); o {
			case "", "*", "http://*", "https://*", "*://*":
			default:
				keep = append(keep, o)
			}
		}
		if len(keep) == 0 {
			keep = []string{"http://localhost"}
		}
		return ollamaEnvFix(env, "Allow only pages on this computer", "", envVar{"OLLAMA_ORIGINS", strings.Join(keep, ",")})
	case core.KindLlamaServer:
		if n, err := strconv.Atoi(strings.TrimPrefix(r.Version, "b")); err == nil && n < llamaCORSBuild {
			return &core.Fix{Summary: "Update llama.cpp, then add --cors-origins localhost", Manual: []string{fmt.Sprintf("%s always allows every website. Update to a build from August 2026 or later, and start it with `--cors-origins localhost`. Until then, start it with `--api-key`.", r.Version)}}
		}
		return &core.Fix{Summary: "Restart llama-server with --cors-origins localhost", Manual: []string{"Only pages that llama-server itself serves can use it then. If one web app needs access, give its address instead of localhost."},
			Command: restartCommand(env, r.Process, []string{"--cors-origins"}, "localhost")}
	case core.KindLMStudio:
		return &core.Fix{Summary: "Turn off CORS in LM Studio", Manual: []string{"In LM Studio open the Developer tab, Server Settings, and turn off \"Enable CORS\"."}}
	case core.KindVLLM:
		return &core.Fix{Summary: "Restart vLLM so that it allows no other websites", Manual: []string{"Remove `--allowed-origins` from the command. In older versions, which allow every website by default, add `--allowed-origins '[\"http://localhost\"]'`."}}
	}
	return &core.Fix{Summary: "Put the server behind a key", Manual: []string{"This server has no setting for it. Stop it when you do not use it, or put a reverse proxy that asks for a key in front of it."}}
}
