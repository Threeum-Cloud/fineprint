// Package render turns a report into terminal text, JSON, HTML and SARIF.
package render

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

// Style controls terminal output.
type Style struct {
	Color   bool
	Verbose bool // show every working finding's evidence
	// NoSuggestions hides next steps that point at hosted services.
	NoSuggestions bool
}

type palette struct{ red, yellow, green, gray, bold, reset string }

func (s Style) pal() palette {
	if !s.Color {
		return palette{}
	}
	return palette{"\x1b[31m", "\x1b[33m", "\x1b[32m", "\x1b[90m", "\x1b[1m", "\x1b[0m"}
}

// Text writes the human report.
func Text(w io.Writer, rep *doctor.Report, st Style) {
	p := st.pal()
	inv := rep.Inventory
	running := 0
	for _, r := range inv.Runtimes {
		if r.Running {
			running++
		}
	}
	fmt.Fprintf(w, "%sLocal AI Doctor %s%s · %d %s, %d %s, %d MCP %s\n", p.bold, rep.Tool.Version, p.reset,
		running, plural(running, "runtime", "runtimes"), inv.Models, plural(inv.Models, "model", "models"),
		inv.MCPConfigs, plural(inv.MCPConfigs, "config", "configs"))
	c := rep.Counts()
	parts := []string{fmt.Sprintf("%d working", c[doctor.Working]), fmt.Sprintf("%d need attention", c[doctor.Attention]), fmt.Sprintf("%d risky", c[doctor.Risky])}
	if n := c[doctor.NotChecked]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d not checked", n))
	}
	fmt.Fprintf(w, "Summary: %s\n", strings.Join(parts, ", "))
	if running == 0 && inv.Models == 0 && inv.MCPConfigs == 0 && len(rep.Findings) == 0 {
		fmt.Fprintf(w, "\nNo local AI runtimes, models or MCP configs found.\n")
		fmt.Fprintf(w, "If your runtime uses a custom port: aidoctor --endpoint http://127.0.0.1:PORT\n")
		fmt.Fprintf(w, "To see what a report looks like: aidoctor demo\n")
		return
	}
	if running == 0 {
		fmt.Fprintf(w, "No running local AI runtime found (custom port? aidoctor --endpoint http://127.0.0.1:PORT)\n")
	}
	groups := []struct {
		sev   doctor.Severity
		mark  string
		color string
	}{
		{doctor.Risky, "[!]", p.red},
		{doctor.Attention, "[~]", p.yellow},
		{doctor.NotChecked, "[?]", p.gray},
		{doctor.Working, "[✓]", p.green},
	}
	for _, g := range groups {
		var fs []doctor.Finding
		for _, f := range rep.Findings {
			if f.Severity == g.sev {
				fs = append(fs, f)
			}
		}
		if len(fs) == 0 {
			continue
		}
		fmt.Fprintf(w, "\n%s%s%s\n", g.color+p.bold, strings.ToUpper(g.sev.Label()), p.reset)
		for _, f := range fs {
			fmt.Fprintf(w, " %s%s%s %s\n", g.color, g.mark, p.reset, f.Title)
			if g.sev == doctor.Working && !st.Verbose {
				if len(f.Evidence) > 0 {
					fmt.Fprintf(w, "     %s%s%s\n", p.gray, f.Evidence[0], p.reset)
				}
				continue
			}
			for _, e := range f.Evidence {
				fmt.Fprintf(w, "     %s\n", e)
			}
			if f.KnownIssue != "" {
				fmt.Fprintf(w, "     Known issue: %s\n", f.KnownIssue)
			}
			if f.Fix != nil && f.Fix.Summary != "" {
				auto := ""
				if f.Fix.Automatic() {
					auto = " (aidoctor fix)"
				}
				fmt.Fprintf(w, "     Fix: %s%s   %sWhy: aidoctor explain %s%s\n", f.Fix.Summary, auto, p.gray, f.ID, p.reset)
			} else if g.sev != doctor.NotChecked {
				fmt.Fprintf(w, "     %sWhy: aidoctor explain %s%s\n", p.gray, f.ID, p.reset)
			}
			if next := visibleNext(f.Next, st.NoSuggestions); len(next) > 0 {
				labels := make([]string, len(next))
				for i, n := range next {
					labels[i] = n.Label
				}
				fmt.Fprintf(w, "     Next: %s\n", strings.Join(labels, " | "))
			}
		}
	}
	fmt.Fprintln(w)
	var next []string
	if hasAutoFix(rep) {
		next = append(next, "aidoctor fix")
	}
	if c[doctor.Risky]+c[doctor.Attention] > 0 {
		next = append(next, "aidoctor report --for-issue")
	}
	if len(next) > 0 {
		fmt.Fprintf(w, "Next: %s\n", strings.Join(next, " | "))
	}
}

func visibleNext(ns []doctor.Next, noSuggestions bool) []doctor.Next {
	var out []doctor.Next
	for _, n := range ns {
		if n.Suggestion && noSuggestions {
			continue
		}
		out = append(out, n)
	}
	return out
}

func hasAutoFix(rep *doctor.Report) bool {
	for _, f := range rep.Findings {
		if f.Fix.Automatic() && f.Severity != doctor.Working {
			return true
		}
	}
	return false
}

// JSON writes the report as indented JSON (schema aidoctor.report/v1).
func JSON(w io.Writer, rep *doctor.Report, noSuggestions bool) error {
	if noSuggestions {
		cp := *rep
		cp.Findings = make([]doctor.Finding, len(rep.Findings))
		for i, f := range rep.Findings {
			f.Next = visibleNext(f.Next, true)
			cp.Findings[i] = f
		}
		rep = &cp
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Fixable returns the findings that have automatic fixes, most urgent
// first.
func Fixable(rep *doctor.Report) []doctor.Finding {
	var out []doctor.Finding
	for _, f := range rep.Findings {
		if f.Fix.Automatic() && f.Severity != doctor.Working {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Severity.Rank() < out[j].Severity.Rank() })
	return out
}
