// Package core holds the core types shared by every check: findings,
// severities, fixes and the report that a run produces.
//
// A check never prints anything and never changes the machine. It reads an
// Env (a snapshot of what discovery found) and returns findings. Fixes are
// described as data and only applied by the fix package after the user
// confirms them.
package core

import (
	"context"
	"sort"
	"time"
)

// Severity groups findings in the report.
type Severity string

const (
	// Working means the check ran and found nothing wrong.
	Working Severity = "working"
	// Attention means something degrades results (for example silent
	// truncation or CPU spill) but is not a security exposure.
	Attention Severity = "attention"
	// Risky is reserved for exposure plus a matching advisory, a server
	// reachable from the network with no authentication, or a confirmed
	// secret. Evidence is always shown.
	Risky Severity = "risky"
	// NotChecked means the check could not run (for example a runtime that
	// did not answer). It is never counted as a pass.
	NotChecked Severity = "not_checked"
)

// Rank orders severities from most to least urgent.
func (s Severity) Rank() int {
	switch s {
	case Risky:
		return 0
	case Attention:
		return 1
	case NotChecked:
		return 2
	default:
		return 3
	}
}

// Label is the plain heading used in reports.
func (s Severity) Label() string {
	switch s {
	case Risky:
		return "Risky"
	case Attention:
		return "Needs attention"
	case NotChecked:
		return "Not checked"
	default:
		return "Working"
	}
}

// Finding is one result of one check. Finding IDs are stable catalog IDs
// (for example "exposure-01"); Subject distinguishes several findings with
// the same ID on one machine.
type Finding struct {
	ID         string   `json:"id"`
	Check      string   `json:"check"`
	Severity   Severity `json:"severity"`
	Title      string   `json:"title"`
	Subject    string   `json:"subject,omitempty"`
	Evidence   []string `json:"evidence,omitempty"`
	Detail     string   `json:"detail,omitempty"`
	KnownIssue string   `json:"known_issue,omitempty"`
	Fix        *Fix     `json:"fix,omitempty"`
	Next       []Next   `json:"next,omitempty"`
	// Refs are advisory or documentation identifiers (CVE, GHSA, issue URLs).
	Refs []string `json:"refs,omitempty"`
	// New is true when the previous check did not have this finding.
	New bool `json:"new,omitempty"`
}

// Key identifies a finding uniquely within a report.
func (f Finding) Key() string {
	if f.Subject == "" {
		return f.ID
	}
	return f.ID + ":" + f.Subject
}

// Next is a suggested next step that Fineprint does not perform itself.
type Next struct {
	Label string `json:"label"`
	// Command is a command the user can run, if any.
	Command string `json:"command,omitempty"`
	// URL is opened only when the user chooses it. Suggestions that point
	// to a hosted service are marked Suggestion and hidden by
	// --no-suggestions.
	URL        string `json:"url,omitempty"`
	Suggestion bool   `json:"suggestion,omitempty"`
}

// Fix describes how to resolve a finding. Automatic fixes are a list of
// changes that the fix package applies with a backup; manual fixes are
// instructions only.
type Fix struct {
	Summary       string   `json:"summary"`
	Changes       []Change `json:"changes,omitempty"`
	Manual        []string `json:"manual,omitempty"`
	RequiresAdmin bool     `json:"requires_admin,omitempty"`
	// Restart lists what must be restarted for the change to take effect.
	Restart string `json:"restart,omitempty"`
	// Command is the exact command to run instead, built from the running
	// process with only the needed change. Keys in it are masked.
	Command string `json:"command,omitempty"`
	// Decide marks a fix that only the user can judge, such as accepting a
	// changed MCP server. `fineprint fix --all` leaves these out.
	Decide bool `json:"decide,omitempty"`
}

// Automatic reports whether `fineprint fix` can apply this fix.
func (f *Fix) Automatic() bool { return f != nil && len(f.Changes) > 0 }

// ChangeKind enumerates the kinds of change Fineprint knows how to back up and
// undo.
type ChangeKind string

const (
	// WriteFile replaces (or creates) a file. The previous content, or its
	// absence, is backed up.
	WriteFile ChangeKind = "write_file"
	// SetUserEnv sets a per-user environment variable for background
	// services (launchctl on macOS, the user environment on Windows).
	SetUserEnv ChangeKind = "set_user_env"
	// RedactSecrets replaces every secret in a text file with a marker,
	// computed when the fix is applied so lines added since the scan are
	// kept. The original file is backed up.
	RedactSecrets ChangeKind = "redact_secrets"
	// RunCommand runs a command after the other changes (for example a
	// service reload). Its undo is UndoArgs.
	RunCommand ChangeKind = "run_command"
	// SetMode changes the permissions of a file.
	SetMode ChangeKind = "set_mode"
	// ShareFile stores two identical files once on disk. Both names keep
	// working. The files are compared in full before anything changes.
	ShareFile ChangeKind = "share_file"
	// SetJSON sets one value in a JSON file and leaves the rest alone.
	SetJSON ChangeKind = "set_json"
)

// Change is one reversible step of a fix.
type Change struct {
	Kind ChangeKind `json:"kind"`
	// WriteFile, RedactSecrets, SetMode, ShareFile, SetJSON
	Path    string `json:"path,omitempty"`
	Content string `json:"content,omitempty"`
	Mode    uint32 `json:"mode,omitempty"`
	// SetUserEnv
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`
	// ShareFile: the file whose storage Path will use.
	From string `json:"from,omitempty"`
	// SetJSON: where Value (as JSON) goes.
	Keys []string `json:"keys,omitempty"`
	// RunCommand
	Args     []string `json:"args,omitempty"`
	UndoArgs []string `json:"undo_args,omitempty"`
	// Describe is shown to the user before they confirm.
	Describe string `json:"describe"`
}

// Report is the result of one run.
type Report struct {
	Schema    string        `json:"schema"`
	Tool      ToolInfo      `json:"tool"`
	StartedAt time.Time     `json:"started_at"`
	Duration  time.Duration `json:"duration_ns"`
	Inventory Inventory     `json:"inventory"`
	Findings  []Finding     `json:"findings"`
	// Ignored are findings the user chose to hide with `fineprint ignore`.
	// They are not counted.
	Ignored []Ignored `json:"ignored,omitempty"`
	// Since compares this run with the previous one, if there was one with
	// the same options.
	Since *Since `json:"since,omitempty"`
}

// Ignored is a hidden finding and why it is hidden.
type Ignored struct {
	Finding Finding `json:"finding"`
	Reason  string  `json:"reason,omitempty"`
}

// Since is what changed after the previous check.
type Since struct {
	At   time.Time `json:"at"`
	New  int       `json:"new"`
	Gone []Gone    `json:"gone"`
}

// Gone is a finding of the previous check that is no longer there.
type Gone struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

// ReportSchema is the versioned schema name of Report.
const ReportSchema = "fineprint.report/v1"

// ToolInfo identifies the build that produced a report.
type ToolInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Commit  string `json:"commit,omitempty"`
}

// Inventory summarizes what discovery found.
type Inventory struct {
	Runtimes   []RuntimeSummary `json:"runtimes"`
	Models     int              `json:"models"`
	MCPConfigs int              `json:"mcp_configs"`
	MCPServers int              `json:"mcp_servers"`
}

// RuntimeSummary is the inventory line for one runtime.
type RuntimeSummary struct {
	Kind     string `json:"kind"`
	Version  string `json:"version,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
	Running  bool   `json:"running"`
}

// Counts returns the number of findings per severity.
func (r *Report) Counts() map[Severity]int {
	c := map[Severity]int{}
	for _, f := range r.Findings {
		c[f.Severity]++
	}
	return c
}

// CheckOrder is the order checks appear in within a severity group. The
// checks package sets it from its list.
var CheckOrder []string

func checkRank(name string) int {
	for i, n := range CheckOrder {
		if n == name {
			return i
		}
	}
	return len(CheckOrder)
}

// Sort orders findings by severity, then check, then ID, then subject, so
// that reports are deterministic and golden tests are stable.
func (r *Report) Sort() {
	sort.SliceStable(r.Findings, func(i, j int) bool {
		a, b := r.Findings[i], r.Findings[j]
		if a.Severity.Rank() != b.Severity.Rank() {
			return a.Severity.Rank() < b.Severity.Rank()
		}
		if ca, cb := checkRank(a.Check), checkRank(b.Check); ca != cb {
			return ca < cb
		}
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		return a.Subject < b.Subject
	})
}

// Find returns the finding with the given key or ID.
func (r *Report) Find(key string) (Finding, bool) {
	for _, f := range r.Findings {
		if f.Key() == key {
			return f, true
		}
	}
	for _, f := range r.Findings {
		if f.ID == key {
			return f, true
		}
	}
	return Finding{}, false
}

// Check is implemented by every check.
type Check interface {
	// Name is a short stable name such as "exposure".
	Name() string
	// Run inspects env and returns findings. It must not modify the
	// machine and must respect ctx cancellation.
	Run(ctx context.Context, env *Env) []Finding
}
