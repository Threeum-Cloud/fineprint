package checks

import (
	"context"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

// Exposure finds runtimes and the MCP Inspector listening on non-loopback
// addresses (IPv4 and IPv6).
type Exposure struct{}

// Name implements doctor.Check.
func (Exposure) Name() string { return "exposure" }

// Run implements doctor.Check.
func (Exposure) Run(ctx context.Context, env *doctor.Env) []doctor.Finding {
	var out []doctor.Finding
	var local []string
	for _, r := range env.Runtimes {
		if !r.Running() {
			continue
		}
		exposed := exposedListeners(r)
		if len(exposed) == 0 {
			local = append(local, doctor.RuntimeDisplayName(r.Kind))
			continue
		}
		id := "exposure-01"
		switch r.Kind {
		case doctor.KindLlamaRPC:
			id = "exposure-02"
		case doctor.KindMCPInspector:
			id = "exposure-03"
		}
		sev := doctor.Risky
		auth := hasAPIKey(r)
		f := finding(id, sev, r.Kind)
		name := doctor.RuntimeDisplayName(r.Kind)
		f.Title = name + " is reachable from your whole network"
		if !anyWildcard(exposed) {
			f.Title = name + " is reachable from other devices"
		}
		for _, l := range exposed {
			f.Evidence = append(f.Evidence, "listening on "+l.Addr()+describeProc(l))
		}
		if auth {
			f.Severity = doctor.Attention
			f.Title += " (protected by an API key)"
			f.Evidence = append(f.Evidence, "started with --api-key")
		}
		f.Fix = exposureFix(env, r)
		out = append(out, f)
	}
	if len(local) > 0 {
		f := finding("exposure-ok", doctor.Working, "")
		if len(out) > 0 {
			f.Title = "Other local AI servers only accept local connections"
		}
		f.Evidence = []string{strings.Join(local, ", ")}
		out = append(out, f)
	}
	return out
}

func exposedListeners(r *doctor.Runtime) []doctor.Listener {
	var out []doctor.Listener
	for _, l := range r.Listeners {
		if !l.Loopback() && net.ParseIP(l.IP) != nil {
			out = append(out, l)
		}
	}
	// A process started with --host 0.0.0.0 but whose socket we could not
	// read (another user's process) still counts.
	if len(out) == 0 && r.Process != nil {
		for _, flag := range []string{"--host", "-H"} {
			if h, ok := r.Process.Flag(flag); ok {
				if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil && !ip.IsLoopback() {
					port := 0
					if len(r.Listeners) > 0 {
						port = r.Listeners[0].Port
					}
					out = append(out, doctor.Listener{IP: ip.String(), Port: port})
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Addr() < out[j].Addr() })
	return out
}

func anyWildcard(ls []doctor.Listener) bool {
	for _, l := range ls {
		if l.Wildcard() {
			return true
		}
	}
	return false
}

func describeProc(l doctor.Listener) string {
	if l.Process == "" {
		return ""
	}
	return " (" + l.Process + ")"
}

func hasAPIKey(r *doctor.Runtime) bool {
	if r.Process == nil {
		return false
	}
	if _, ok := r.Process.Flag("--api-key"); ok {
		return true
	}
	_, ok := r.Process.Flag("--api-key-file")
	return ok
}

func exposureFix(env *doctor.Env, r *doctor.Runtime) *doctor.Fix {
	switch r.Kind {
	case doctor.KindOllama:
		port := "11434"
		for _, l := range r.Listeners {
			if l.Port != 0 {
				port = strconv.Itoa(l.Port)
				break
			}
		}
		return ollamaEnvFix(env, "OLLAMA_HOST", "127.0.0.1:"+port, "Bind Ollama to 127.0.0.1", "aidoctor-host.conf")
	case doctor.KindLlamaServer:
		return &doctor.Fix{Summary: "Restart llama-server with --host 127.0.0.1", Manual: []string{"Stop llama-server and start it again with `--host 127.0.0.1` (the default). Add `--api-key` if other machines must reach it."}}
	case doctor.KindLlamaRPC:
		return &doctor.Fix{Summary: "Restart rpc-server on 127.0.0.1", Manual: []string{"Stop rpc-server and start it again without `-H` (it binds to 127.0.0.1 by default).", "Reach it from other machines through an SSH tunnel: `ssh -N -L 50052:127.0.0.1:50052 user@worker`."}}
	case doctor.KindLMStudio:
		return &doctor.Fix{Summary: "Turn off serving on the local network", Manual: []string{"In LM Studio open the Developer tab, Server Settings, and turn off \"Serve on Local Network\"."}}
	case doctor.KindVLLM:
		return &doctor.Fix{Summary: "Restart vLLM with --host 127.0.0.1", Manual: []string{"Start vLLM with `--host 127.0.0.1`, and add `--api-key` if it must be reachable from other machines."}}
	case doctor.KindMCPInspector:
		return &doctor.Fix{Summary: "Run the Inspector on localhost", Manual: []string{"Restart the MCP Inspector without HOST=0.0.0.0 and keep its session token on."}}
	}
	return &doctor.Fix{Summary: "Bind the server to 127.0.0.1", Manual: []string{"Restart the server so it listens on 127.0.0.1 only."}}
}
