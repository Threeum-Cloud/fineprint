package checks

import (
	"context"
	"strings"

	"github.com/threeum-cloud/local-ai-doctor/internal/catalog"
	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
	"github.com/threeum-cloud/local-ai-doctor/internal/packs"
)

// Packs runs the built-in check packs and any packs in the user's pack
// folders (see docs/check-packs.md).
type Packs struct{}

// Name implements doctor.Check.
func (Packs) Name() string { return "packs" }

// Run implements doctor.Check.
func (Packs) Run(ctx context.Context, env *doctor.Env) []doctor.Finding {
	ps, errs := LoadPacks(env.Options.PackDirs)
	var out []doctor.Finding
	for _, err := range errs {
		out = append(out, doctor.Finding{ID: "packs-error", Check: "packs", Severity: doctor.NotChecked,
			Title: "A check pack could not be loaded", Evidence: strings.Split(err.Error(), "\n")})
	}
	for _, p := range ps {
		out = append(out, packs.Evaluate(ctx, env, p)...)
	}
	return out
}

// LoadPacks loads packs and registers their checks so `aidoctor explain`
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
