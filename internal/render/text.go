// Package render turns a report into terminal text, JSON, HTML and SARIF.
package render

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/core"
)

// Style controls terminal output.
type Style struct {
	Color   bool
	Verbose bool // show every working finding's evidence
	// NoSuggestions hides next steps that point at hosted services.
	NoSuggestions bool
}

type palette struct{ red, yellow, green, gray, accent, bold, reset string }

func (s Style) pal() palette {
	if !s.Color {
		return palette{}
	}
	return palette{"\x1b[31m", "\x1b[33m", "\x1b[32m", "\x1b[90m", "\x1b[38;5;111m", "\x1b[1m", "\x1b[0m"}
}

// Text writes the human report.
func Text(w io.Writer, rep *core.Report, st Style) {
	p := st.pal()
	inv := rep.Inventory
	running := 0
	for _, r := range inv.Runtimes {
		if r.Running {
			running++
		}
	}
	// Thin and bold, like the logo.
	fmt.Fprintf(w, "Fine%sprint %s%s · %d %s, %d %s, %d MCP %s\n", p.bold, rep.Tool.Version, p.reset,
		running, plural(running, "runtime", "runtimes"), inv.Models, plural(inv.Models, "model", "models"),
		inv.MCPConfigs, plural(inv.MCPConfigs, "config", "configs"))
	c := rep.Counts()
	parts := []string{fmt.Sprintf("%d working", c[core.Working]), fmt.Sprintf("%d need attention", c[core.Attention]), fmt.Sprintf("%d risky", c[core.Risky])}
	if n := c[core.NotChecked]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d not checked", n))
	}
	fmt.Fprintf(w, "Summary: %s\n", strings.Join(parts, ", "))
	if running == 0 && inv.Models == 0 && inv.MCPConfigs == 0 && len(rep.Findings) == 0 {
		fmt.Fprintf(w, "\nNo local AI runtimes, models or MCP configs found.\n")
		fmt.Fprintf(w, "If your runtime uses a custom port: fineprint --endpoint http://127.0.0.1:PORT\n")
		fmt.Fprintf(w, "To see what a report looks like: fineprint demo\n")
		return
	}
	if running == 0 {
		fmt.Fprintf(w, "No running local AI runtime found (custom port? fineprint --endpoint http://127.0.0.1:PORT)\n")
	}
	if s := rep.Since; s != nil && (s.New > 0 || len(s.Gone) > 0) {
		fmt.Fprintf(w, "Since %s: %d new, %d gone\n", s.At.Local().Format("2 Jan 15:04"), s.New, len(s.Gone))
		for i, g := range s.Gone {
			if i == 3 {
				fmt.Fprintf(w, "  %sand %d more%s\n", p.gray, len(s.Gone)-3, p.reset)
				break
			}
			fmt.Fprintf(w, "  %s✓%s %s\n", p.green, p.reset, g.Title)
		}
	}
	if first := First(rep); len(first) > 0 {
		fmt.Fprintf(w, "\n%sDO THIS FIRST%s\n", p.accent+p.bold, p.reset)
		for i, f := range first {
			fmt.Fprintf(w, " %d. %s\n    %s%s%s\n", i+1, f.Title, p.accent, firstStep(f), p.reset)
		}
	}
	groups := []struct {
		sev   core.Severity
		mark  string
		color string
	}{
		{core.Risky, "[!]", p.red},
		{core.Attention, "[~]", p.yellow},
		{core.NotChecked, "[?]", p.gray},
		{core.Working, "[✓]", p.green},
	}
	for _, g := range groups {
		var fs []core.Finding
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
			tag := ""
			if f.New {
				tag = p.accent + "  new" + p.reset
			}
			fmt.Fprintf(w, " %s%s%s %s%s\n", g.color, g.mark, p.reset, f.Title, tag)
			if g.sev == core.Working && !st.Verbose {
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
					auto = " (fineprint fix " + f.ID + ")"
				}
				fmt.Fprintf(w, "     Fix: %s%s   %sWhy: fineprint explain %s%s\n", f.Fix.Summary, auto, p.gray, f.ID, p.reset)
				if f.Fix.Command != "" {
					fmt.Fprintf(w, "     Run: %s\n", f.Fix.Command)
				}
			} else if g.sev != core.NotChecked {
				fmt.Fprintf(w, "     %sWhy: fineprint explain %s%s\n", p.gray, f.ID, p.reset)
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
	if n := len(rep.Ignored); n > 0 {
		fmt.Fprintf(w, "\n%s%d ignored by you (fineprint ignore --list)%s\n", p.gray, n, p.reset)
	}
	fmt.Fprintln(w)
	var next []string
	if hasAutoFix(rep) {
		next = append(next, "fineprint fix")
	}
	if c[core.Risky]+c[core.Attention] > 0 {
		next = append(next, "fineprint report --for-issue")
	}
	if len(next) > 0 {
		fmt.Fprintf(w, "Next: %s\n", strings.Join(next, " | "))
	}
}

// First returns up to three findings to deal with first: the risky ones, and
// among equals those Fineprint can fix itself.
func First(rep *core.Report) []core.Finding {
	var out []core.Finding
	for _, f := range rep.Findings {
		if f.Severity == core.Risky || f.Severity == core.Attention {
			out = append(out, f)
		}
	}
	if len(out) < 4 {
		return nil // short enough to read as it is
	}
	auto := func(f core.Finding) bool { return f.Fix.Automatic() && !f.Fix.Decide }
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := out[i].Severity.Rank(), out[j].Severity.Rank(); a != b {
			return a < b
		}
		return auto(out[i]) && !auto(out[j])
	})
	return out[:3]
}

// firstStep is the command that gets the user going with a finding.
func firstStep(f core.Finding) string {
	if f.Fix.Automatic() {
		return "fineprint fix " + f.ID
	}
	if f.Fix != nil && f.Fix.Command != "" {
		return f.Fix.Command
	}
	return "fineprint explain " + f.ID
}

func visibleNext(ns []core.Next, noSuggestions bool) []core.Next {
	var out []core.Next
	for _, n := range ns {
		if n.Suggestion && noSuggestions {
			continue
		}
		out = append(out, n)
	}
	return out
}

func hasAutoFix(rep *core.Report) bool {
	for _, f := range rep.Findings {
		if f.Fix.Automatic() && f.Severity != core.Working {
			return true
		}
	}
	return false
}

// JSON writes the report as indented JSON (schema fineprint.report/v1).
func JSON(w io.Writer, rep *core.Report, noSuggestions bool) error {
	if noSuggestions {
		cp := *rep
		cp.Findings = make([]core.Finding, len(rep.Findings))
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
func Fixable(rep *core.Report) []core.Finding {
	var out []core.Finding
	for _, f := range rep.Findings {
		if f.Fix.Automatic() && f.Severity != core.Working {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Severity.Rank() < out[j].Severity.Rank() })
	return out
}
