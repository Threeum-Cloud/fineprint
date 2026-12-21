package checks

import (
	"context"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/catalog"
	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/packs"
)

// Packs runs the built-in check packs and any packs in the user's pack
// folders (see docs/check-packs.md).
type Packs struct{}

// Name implements core.Check.
func (Packs) Name() string { return "packs" }

// Run implements core.Check.
func (Packs) Run(ctx context.Context, env *core.Env) []core.Finding {
	ps, errs := LoadPacks(env.Options.PackDirs)
	var out []core.Finding
	for _, err := range errs {
		out = append(out, core.Finding{ID: "packs-error", Check: "packs", Severity: core.NotChecked,
			Title: "A check pack could not be loaded", Evidence: strings.Split(err.Error(), "\n")})
	}
	for _, p := range ps {
		out = append(out, packs.Evaluate(ctx, env, p)...)
	}
	return out
}

// LoadPacks loads packs and registers their checks so `fineprint explain`
// and the report can describe them.
func LoadPacks(dirs []string) ([]*packs.Pack, []error) {
	ps, errs := packs.Load(dirs...)
	for _, p := range ps {
		for _, c := range p.Checks {
			catalog.Register(catalog.Entry{
				ID: p.FindingID(c), Check: "packs", Title: c.Title,
				What: c.Explain.What, Why: c.Explain.Why, Limits: c.Explain.Limits,
				Fix: strings.TrimSpace(c.Fix.Summary + ". " + strings.Join(c.Fix.Steps, " ")),
			})
		}
	}
	return ps, errs
}
