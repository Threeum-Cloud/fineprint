package checks

import (
	"context"
	"fmt"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/upnp"
)

// Router asks the home router over UPnP which ports it forwards from the
// internet to this computer, and reports forwards that reach a local AI
// server. It runs only with --router because it uses the local network.
type Router struct{}

// Name implements core.Check.
func (Router) Name() string { return "router" }

// RouterMappings returns the router's port mappings and this computer's
// addresses. Tests replace it.
var RouterMappings = func(ctx context.Context) ([]upnp.Mapping, map[string]bool, error) {
	locs, err := upnp.Discover(ctx, 3*time.Second)
	if err != nil {
		return nil, nil, err
	}
	if len(locs) == 0 {
		return nil, nil, errNoRouter
	}
	c := upnp.Client()
	var lastErr error
	for _, loc := range locs {
		ctrl, typ, err := upnp.Control(ctx, c, loc)
		if err != nil {
			lastErr = err
			continue
		}
		ms, err := upnp.Mappings(ctx, c, ctrl, typ)
		return ms, upnp.LocalIPs(), err
	}
	return nil, nil, lastErr
}

var errNoRouter = fmt.Errorf("no router answered UPnP discovery (UPnP may be off, which is good)")

// Run implements core.Check.
func (Router) Run(ctx context.Context, env *core.Env) []core.Finding {
	if !env.Options.Router || env.Options.Offline {
		return nil
	}
	mappings, mine, err := RouterMappings(ctx)
	if err != nil {
		f := finding("router-ok", core.NotChecked, "")
		f.Title = "Router port forwards were not checked"
		f.Evidence = []string{err.Error()}
		return []core.Finding{f}
	}
	// ports each running runtime listens on
	ports := map[int]string{}
	for _, r := range env.Runtimes {
		if !r.Running() {
			continue
		}
		for _, l := range r.Listeners {
			ports[l.Port] = core.RuntimeDisplayName(r.Kind)
		}
	}
	for kind, ps := range map[string][]int{core.KindOllama: {11434}, core.KindLlamaRPC: {50052}, core.KindLMStudio: {1234}, core.KindVLLM: {8000}} {
		for _, p := range ps {
			if _, ok := ports[p]; !ok {
				ports[p] = core.RuntimeDisplayName(kind) + " (default port)"
			}
		}
	}
	var out []core.Finding
	toMe := 0
	for _, m := range mappings {
		if !mine[m.InternalClient] || !m.Enabled {
			continue
		}
		toMe++
		name, ok := ports[m.InternalPort]
		if !ok {
			continue
		}
		f := finding("exposure-04", core.Risky, fmt.Sprintf("%s/%d", m.Protocol, m.ExternalPort))
		f.Title = fmt.Sprintf("Your router forwards internet port %d to %s", m.ExternalPort, name)
		f.Evidence = []string{fmt.Sprintf("%s %d on the router → port %d on this computer", m.Protocol, m.ExternalPort, m.InternalPort)}
		if m.Description != "" {
			f.Evidence = append(f.Evidence, "rule name: "+truncate(m.Description, 60))
		}
		f.Fix = &core.Fix{Summary: "Remove the port forward", Manual: []string{
			"Open your router's admin page and delete this port forward (it may be under Port Forwarding, NAT or UPnP).",
			"If an app created it through UPnP, turn UPnP off in the router or in that app.",
		}}
		out = append(out, f)
	}
	if len(out) == 0 {
		f := finding("router-ok", core.Working, "")
		f.Evidence = []string{fmt.Sprintf("%d %s on the router, %d to this computer, none to an AI server", len(mappings), plural(len(mappings), "forward", "forwards"), toMe)}
		out = append(out, f)
	}
	return out
}
