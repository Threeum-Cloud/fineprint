package checks

import (
	"context"

	"github.com/threeum-cloud/fineprint/internal/core"
)

// Runtimes reports runtimes that are running but did not answer, so the
// report never counts a silent server as a pass.
type Runtimes struct{}

// Name implements core.Check.
func (Runtimes) Name() string { return "runtimes" }

// Run implements core.Check.
func (Runtimes) Run(ctx context.Context, env *core.Env) []core.Finding {
	var out []core.Finding
	for _, r := range env.Runtimes {
		if _, socketOnly := core.SocketOnly[r.Kind]; socketOnly || r.Kind == core.KindLlamaRPC || r.Kind == core.KindMCPInspector {
			continue // no HTTP API; checked through sockets and flags
		}
		if r.Running() && !r.Reachable {
			f := finding("rt-01", core.NotChecked, r.Kind)
			f.Title = core.RuntimeDisplayName(r.Kind) + " is running but did not answer"
			if r.Error != "" {
				f.Evidence = []string{r.Error}
			}
			for _, l := range r.Listeners {
				f.Evidence = append(f.Evidence, "listening on "+l.Addr())
			}
			f.Fix = &core.Fix{Summary: "Point Fineprint at its port", Manual: []string{"Run `fineprint --endpoint http://127.0.0.1:PORT` with the port the runtime uses."}}
			out = append(out, f)
		}
	}
	return out
}
