// Package track remembers two small things between runs: which findings the
// user chose to ignore, and what the previous check found, so a report can
// say what is new and what is gone. Both are files in the state folder.
package track

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/state"
)

// Rule hides one finding. Finding is a finding key (trunc-01:qwen3:8b) or an
// ID (trunc-01), which hides every finding with that ID.
type Rule struct {
	Finding string    `json:"finding"`
	Reason  string    `json:"reason,omitempty"`
	Added   time.Time `json:"added"`
}

func ignorePath(dir string) string { return filepath.Join(dir, "ignored.json") }

// Rules returns the ignore list.
func Rules(dir string) ([]Rule, error) {
	var rs []Rule
	err := state.ReadJSON(ignorePath(dir), &rs)
	return rs, err
}

// Ignore adds a rule, or updates the reason of an existing one.
func Ignore(dir string, r Rule) error {
	rs, err := Rules(dir)
	if err != nil {
		return err
	}
	for i := range rs {
		if rs[i].Finding == r.Finding {
			rs[i] = r
			return state.WriteJSON(ignorePath(dir), rs)
		}
	}
	return state.WriteJSON(ignorePath(dir), append(rs, r))
}

// Show removes a rule. It reports whether there was one.
func Show(dir, finding string) (bool, error) {
	rs, err := Rules(dir)
	if err != nil {
		return false, err
	}
	keep := []Rule{}
	for _, r := range rs {
		if r.Finding != finding {
			keep = append(keep, r)
		}
	}
	if len(keep) == len(rs) {
		return false, nil
	}
	return true, state.WriteJSON(ignorePath(dir), keep)
}

// Apply moves ignored findings out of the counted ones. Working findings
// are never hidden.
func Apply(rep *core.Report, rules []Rule) {
	if len(rules) == 0 {
		return
	}
	reason := map[string]string{}
	for _, r := range rules {
		reason[r.Finding] = r.Reason
	}
	keep := []core.Finding{}
	for _, f := range rep.Findings {
		why, ok := reason[f.Key()]
		if !ok {
			why, ok = reason[f.ID]
		}
		if ok && f.Severity != core.Working {
			rep.Ignored = append(rep.Ignored, core.Ignored{Finding: f, Reason: why})
			continue
		}
		keep = append(keep, f)
	}
	rep.Findings = keep
}

type last struct {
	At      time.Time   `json:"at"`
	Options string      `json:"options"`
	Found   []core.Gone `json:"found"`
}

// Compare notes what is new and what is gone after the previous check, and
// remembers this one. Runs with other options look at other things, so they
// are not compared.
func Compare(dir, options string, rep *core.Report) error {
	path := filepath.Join(dir, "last-check.json")
	var prev last
	readErr := state.ReadJSON(path, &prev)
	cur := last{At: rep.StartedAt, Options: options, Found: []core.Gone{}}
	now := map[string]bool{}
	note := func(f core.Finding) {
		if f.Severity == core.Risky || f.Severity == core.Attention {
			cur.Found = append(cur.Found, core.Gone{Key: f.Key(), Title: f.Title})
			now[f.Key()] = true
		}
	}
	for _, f := range rep.Findings {
		note(f)
	}
	for _, i := range rep.Ignored {
		note(i.Finding)
	}
	if readErr == nil && !prev.At.IsZero() && prev.Options == options {
		before := map[string]bool{}
		s := &core.Since{At: prev.At, Gone: []core.Gone{}}
		for _, g := range prev.Found {
			before[g.Key] = true
			if !now[g.Key] {
				s.Gone = append(s.Gone, g)
			}
		}
		for i, f := range rep.Findings {
			if now[f.Key()] && !before[f.Key()] {
				rep.Findings[i].New = true
				s.New++
			}
		}
		rep.Since = s
	}
	return state.WriteJSON(path, cur)
}

// Nearest returns the option most like what the user typed, or "" if none
// is close.
func Nearest(typed string, options []string) string {
	typed = strings.ToLower(strings.TrimSpace(typed))
	best, bestD := "", 3
	for _, o := range options {
		if d := distance(typed, strings.ToLower(o)); d < bestD {
			best, bestD = o, d
		}
	}
	return best
}

// distance is the Levenshtein distance.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		diag := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			diag, row[j] = row[j], min(row[j]+1, row[j-1]+1, diag+cost)
		}
	}
	return row[len(b)]
}
