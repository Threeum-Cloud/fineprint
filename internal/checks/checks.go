// Package checks implements Doctor's checks. Each check reads the Env built
// by discovery and returns findings; none of them changes the machine.
// Checks that send prompts to a model run only with --deep.
package checks

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/threeum-cloud/local-ai-doctor/internal/catalog"
	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

func init() {
	for _, c := range All() {
		doctor.CheckOrder = append(doctor.CheckOrder, c.Name())
	}
}

// All returns every check in report order.
func All() []doctor.Check {
	return []doctor.Check{
		Runtimes{},
		Exposure{},
		Router{},
		Advisories{},
		Truncation{},
		Spill{},
		Provenance{},
		Secrets{},
		MCP{},
		Agent{},
		Packs{},
	}
}

// MindYardURL is the opt-in next step shown when local hardware cannot do
// the job. It is only opened if the user chooses it, and hidden by
// --no-suggestions.
const MindYardURL = "https://mindyard.threeum.cloud/?ref=aidoctor"

func finding(id string, sev doctor.Severity, subject string) doctor.Finding {
	e, _ := catalog.Get(id)
	return doctor.Finding{ID: id, Check: e.Check, Severity: sev, Title: e.Title, Subject: subject}
}

// tilde shortens a path under the home folder for display.
func tilde(env *doctor.Env, p string) string {
	if env.Home != "" {
		if rel, err := filepath.Rel(env.Home, p); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(filepath.Join("~", rel))
		}
	}
	return p
}

func commas(n int) string {
	s := fmt.Sprintf("%d", n)
	if n < 0 {
		return s
	}
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func ctxDone(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	default:
		return false
	}
}
