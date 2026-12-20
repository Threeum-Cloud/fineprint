package checks

import (
	"context"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

// Runtimes reports runtimes that are running but did not answer, so the
// report never counts a silent server as a pass.
type Runtimes struct{}

// Name implements doctor.Check.
func (Runtimes) Name() string { return "runtimes" }

// Run implements doctor.Check.
func (Runtimes) Run(ctx context.Context, env *doctor.Env) []doctor.Finding {
	var out []doctor.Finding
	for _, r := range env.Runtimes {
		if r.Kind == doctor.KindLlamaRPC || r.Kind == doctor.KindMCPInspector {
			continue // no HTTP API; checked through sockets and flags
		}
		if r.Running() && !r.Reachable {
			f := finding("rt-01", doctor.NotChecked, r.Kind)
			f.Title = doctor.RuntimeDisplayName(r.Kind) + " is running but did not answer"
			if r.Error != "" {
				f.Evidence = []string{r.Error}
			}
			for _, l := range r.Listeners {
				f.Evidence = append(f.Evidence, "listening on "+l.Addr())
			}
			f.Fix = &doctor.Fix{Summary: "Point Doctor at its port", Manual: []string{"Run `aidoctor --endpoint http://127.0.0.1:PORT` with the port the runtime uses."}}
			out = append(out, f)
		}
	}
	return out
}
