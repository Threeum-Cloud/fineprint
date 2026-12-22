package checks

import (
	"context"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/core"
)

// Exposure finds runtimes and the MCP Inspector listening on non-loopback
// addresses (IPv4 and IPv6).
type Exposure struct{}

// Name implements core.Check.
func (Exposure) Name() string { return "exposure" }

// Run implements core.Check.
func (Exposure) Run(ctx context.Context, env *core.Env) []core.Finding {
	var out []core.Finding
	var local []string
	for _, r := range env.Runtimes {
		if !r.Running() {
			continue
		}
		exposed := exposedListeners(r)
		if len(exposed) == 0 {
			local = append(local, core.RuntimeDisplayName(r.Kind))
			continue
		}
		id := "exposure-01"
		switch r.Kind {
		case core.KindLlamaRPC:
			id = "exposure-02"
		case core.KindMCPInspector:
			id = "exposure-03"
		}
		sev := core.Risky
		auth := hasAPIKey(r)
		f := finding(id, sev, r.Kind)
		name := core.RuntimeDisplayName(r.Kind)
		f.Title = name + " is reachable from your whole network"
		if !anyWildcard(exposed) {
			f.Title = name + " is reachable from other devices"
		}
		for _, l := range exposed {
			f.Evidence = append(f.Evidence, "listening on "+l.Addr()+describeProc(l))
		}
		if s, ok := core.SocketOnly[r.Kind]; ok && s.MayHaveAuth && !auth {
			f.Severity = core.Attention
			f.Evidence = append(f.Evidence, "Fineprint cannot see whether it asks for an API key")
		}
		if auth {
			f.Severity = core.Attention
			f.Title += " (protected by an API key)"
			f.Evidence = append(f.Evidence, "started with --api-key")
		}
		f.Fix = exposureFix(env, r)
		out = append(out, f)
	}
	if len(local) > 0 {
		f := finding("exposure-ok", core.Working, "")
		if len(out) > 0 {
			f.Title = "Other local AI servers only accept local connections"
		}
		f.Evidence = []string{strings.Join(local, ", ")}
		out = append(out, f)
	}
	return out
}

func exposedListeners(r *core.Runtime) []core.Listener {
	var out []core.Listener
	for _, l := range r.Listeners {
		if !l.Loopback() && net.ParseIP(l.IP) != nil {
			out = append(out, l)
		}
	}
	// A process started with --host 0.0.0.0 but whose socket we could not
	// read (another user's process) still counts.
	if len(out) == 0 && r.Process != nil {
		for _, flag := range []string{"--host", "-H", "--hostname"} {
			if h, ok := r.Process.Flag(flag); ok {
				if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil && !ip.IsLoopback() {
					port := 0
					if len(r.Listeners) > 0 {
						port = r.Listeners[0].Port
					}
					out = append(out, core.Listener{IP: ip.String(), Port: port})
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Addr() < out[j].Addr() })
	return out
}

func anyWildcard(ls []core.Listener) bool {
	for _, l := range ls {
		if l.Wildcard() {
			return true
		}
	}
	return false
}

func describeProc(l core.Listener) string {
	if l.Process == "" {
		return ""
	}
	return " (" + l.Process + ")"
}

func hasAPIKey(r *core.Runtime) bool {
	if r.Process == nil {
		return false
	}
	if _, ok := r.Process.Flag("--api-key"); ok {
		return true
	}
	_, ok := r.Process.Flag("--api-key-file")
	return ok
}

func exposureFix(env *core.Env, r *core.Runtime) *core.Fix {
	switch r.Kind {
	case core.KindOllama:
		port := "11434"
		for _, l := range r.Listeners {
			if l.Port != 0 {
				port = strconv.Itoa(l.Port)
				break
			}
		}
		return ollamaEnvFix(env, "Bind Ollama to 127.0.0.1", `turn off "Expose Ollama to the network"`, envVar{"OLLAMA_HOST", "127.0.0.1:" + port})
	case core.KindLlamaServer:
		return &core.Fix{Summary: "Restart llama-server with --host 127.0.0.1", Manual: []string{"Stop llama-server and start it again with `--host 127.0.0.1` (the default). Add `--api-key` if other machines must reach it."}, Command: restartCommand(env, r.Process, []string{"--host"}, "127.0.0.1")}
	case core.KindLlamaRPC:
		return &core.Fix{Summary: "Restart rpc-server on 127.0.0.1", Manual: []string{"Stop rpc-server and start it again without `-H` (it binds to 127.0.0.1 by default).", "Reach it from other machines through an SSH tunnel: `ssh -N -L 50052:127.0.0.1:50052 user@worker`."}, Command: restartCommand(env, r.Process, []string{"-H", "--host"}, "127.0.0.1")}
	case core.KindLMStudio:
		return &core.Fix{Summary: "Turn off serving on the local network", Manual: []string{"In LM Studio open the Developer tab, Server Settings, and turn off \"Serve on Local Network\"."}}
	case core.KindVLLM:
		return &core.Fix{Summary: "Restart vLLM with --host 127.0.0.1", Manual: []string{"Start vLLM with `--host 127.0.0.1`, and add `--api-key` if it must be reachable from other machines."}, Command: restartCommand(env, r.Process, []string{"--host"}, "127.0.0.1")}
	case core.KindMCPInspector:
		return &core.Fix{Summary: "Run the Inspector on localhost", Manual: []string{"Restart the MCP Inspector without HOST=0.0.0.0 and keep its session token on."}}
	}
	if s, ok := core.SocketOnly[r.Kind]; ok {
		return &core.Fix{Summary: "Keep " + s.Name + " on 127.0.0.1", Manual: []string{s.Loopback}}
	}
	return &core.Fix{Summary: "Bind the server to 127.0.0.1", Manual: []string{"Restart the server so it listens on 127.0.0.1 only."}}
}
