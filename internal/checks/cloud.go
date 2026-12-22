package checks

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/core"
	rt "github.com/threeum-cloud/fineprint/internal/runtime"
)

// Cloud finds models that look local but run on someone else's computer.
// Ollama lists its cloud models next to the ones on disk.
type Cloud struct{}

// Name implements core.Check.
func (Cloud) Name() string { return "cloud" }

// Run implements core.Check.
func (Cloud) Run(ctx context.Context, env *core.Env) []core.Finding {
	var out []core.Finding
	for _, r := range env.RuntimesOf(core.KindOllama) {
		if !r.Reachable {
			continue
		}
		c := rt.New(r.Endpoint, env.HTTP)
		tags, err := c.OllamaTags(ctx)
		if err != nil || len(tags) == 0 {
			continue
		}
		var remote []string
		hosts := map[string]bool{}
		for _, t := range tags {
			if t.RemoteHost == "" && t.RemoteModel == "" {
				continue
			}
			remote = append(remote, t.Name)
			if u, err := url.Parse(t.RemoteHost); err == nil && u.Host != "" {
				hosts[strings.TrimSuffix(u.Host, ":443")] = true
			}
		}
		if len(remote) == 0 || ollamaCloudOff(ctx, env, c) {
			f := finding("cloud-ok", core.Working, "")
			f.Evidence = []string{commas(len(tags)-len(remote)) + " " + plural(len(tags)-len(remote), "model", "models")}
			if len(remote) > 0 {
				f.Evidence[0] += ", and Ollama's cloud features are turned off"
			}
			out = append(out, f)
			continue
		}
		f := finding("cloud-01", core.Attention, "ollama")
		n := len(remote)
		f.Title = commas(n) + " Ollama " + plural(n, "model does", "models do") + " not run on this computer"
		where := "another company's servers"
		if len(hosts) == 1 {
			for h := range hosts {
				where = h
			}
		}
		f.Evidence = []string{"your prompts to " + plural(n, "it", "them") + " are sent to " + where}
		for i, m := range remote {
			if i == maxListed {
				f.Evidence = append(f.Evidence, "and "+commas(n-maxListed)+" more")
				break
			}
			f.Evidence = append(f.Evidence, m)
		}
		f.Fix = ollamaEnvFix(env, "Turn off Ollama's cloud features, if everything should stay here", "turn off Cloud", envVar{"OLLAMA_NO_CLOUD", "1"})
		f.Fix.Decide = true
		f.Fix.Manual = append(f.Fix.Manual, "If you use these models on purpose, hide this with `fineprint ignore cloud-01`.")
		out = append(out, f)
	}
	return out
}

// ollamaCloudOff asks the server, and falls back to the two settings older
// versions read.
func ollamaCloudOff(ctx context.Context, env *core.Env, c *rt.Client) bool {
	if off, err := c.OllamaCloudOff(ctx); err == nil {
		return off
	}
	if v, _ := ollamaSetting(ctx, env, "OLLAMA_NO_CLOUD"); truthy(v) {
		return true
	}
	var cfg struct {
		Off bool `json:"disable_ollama_cloud"`
	}
	data, err := os.ReadFile(filepath.Join(env.Home, ".ollama", "server.json"))
	return err == nil && json.Unmarshal(data, &cfg) == nil && cfg.Off
}

// truthy reads a switch the way Ollama does: anything that is set and is not
// a form of "false" turns it on.
func truthy(v string) bool {
	v = strings.Trim(strings.TrimSpace(v), `"'`)
	if v == "" {
		return false
	}
	b, err := strconv.ParseBool(v)
	return err != nil || b
}

// PromptLog finds the Ollama debugging switch that writes every prompt to
// disk.
type PromptLog struct{}

// Name implements core.Check.
func (PromptLog) Name() string { return "promptlog" }

// Run implements core.Check.
func (PromptLog) Run(ctx context.Context, env *core.Env) []core.Finding {
	const name = "OLLAMA_DEBUG_LOG_REQUESTS"
	if len(env.RuntimesOf(core.KindOllama)) == 0 {
		return nil
	}
	value, source := ollamaSetting(ctx, env, name)
	if !truthy(value) {
		return nil
	}
	f := finding("log-01", core.Attention, "ollama")
	f.Evidence = []string{name + "=" + truncate(value, 20) + " (" + source + ")"}
	f.Fix = ollamaEnvFix(env, "Stop saving prompts", "", envVar{name, "0"})
	f.Fix.Manual = append(f.Fix.Manual, "Delete the folders named ollama-request-logs-* in your temporary folder. They hold the prompts saved so far.")
	return []core.Finding{f}
}
