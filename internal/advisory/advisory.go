// Package advisory matches local runtimes against published security
// advisories.
//
// Doctor consumes advisories; it does not curate a CVE list of its own
// opinions. Each entry carries the version range from the advisory, the
// preconditions that make it apply (for example "rpc-server is running" or
// "--sleep-idle-seconds is set") and the exposure that makes it Risky (for
// example "reachable from the network"). An advisory whose preconditions
// are absent is reported as not applying, which keeps "Risky" rare.
package advisory

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

//go:embed data/advisories.json
var embedded []byte

// Advisory is one entry.
type Advisory struct {
	ID            string   `json:"id"`
	Aliases       []string `json:"aliases"`
	Runtime       string   `json:"runtime"`
	Component     string   `json:"component"`
	Summary       string   `json:"summary"`
	CVSS          float64  `json:"cvss,omitempty"`
	Published     string   `json:"published"`
	Introduced    string   `json:"introduced"`
	Fixed         string   `json:"fixed"`
	FixNote       string   `json:"fix_note,omitempty"`
	Preconditions []string `json:"preconditions"`
	Exposure      []string `json:"exposure"`
	Mitigation    string   `json:"mitigation"`
	Sources       []string `json:"sources"`
}

// Snapshot is a set of advisories.
type Snapshot struct {
	Schema     string     `json:"schema"`
	Generated  string     `json:"generated"`
	Advisories []Advisory `json:"advisories"`
}

// SnapshotSchema is the expected schema name.
const SnapshotSchema = "aidoctor.advisories/v1"

// Load returns the newest snapshot: the cached one written by
// `aidoctor update` if it is valid and newer, otherwise the one built into
// the binary.
func Load(cachePath string) (*Snapshot, string, error) {
	base, err := Parse(embedded)
	if err != nil {
		return nil, "", fmt.Errorf("built-in advisories: %w", err)
	}
	if cachePath == "" {
		return base, "built-in", nil
	}
	data, err := os.ReadFile(cachePath)
	if err != nil {
		return base, "built-in", nil
	}
	cached, err := Parse(data)
	if err != nil || cached.Generated <= base.Generated {
		return base, "built-in", nil
	}
	return cached, "cache", nil
}

// Parse validates and decodes a snapshot.
func Parse(data []byte) (*Snapshot, error) {
	var s Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if s.Schema != SnapshotSchema {
		return nil, fmt.Errorf("unexpected schema %q", s.Schema)
	}
	for _, a := range s.Advisories {
		if a.ID == "" || a.Runtime == "" {
			return nil, fmt.Errorf("advisory without id or runtime")
		}
	}
	return &s, nil
}

// Status is the outcome of matching one advisory against one runtime.
type Status int

const (
	// NotAffected: the version is outside the affected range.
	NotAffected Status = iota
	// Affected: the version is inside the range.
	Affected
	// MaybeAffected: the version is unknown and could be in range.
	MaybeAffected
)

// VersionStatus reports whether version falls in [Introduced, Fixed).
// llama.cpp builds ("b13467") compare numerically; other versions compare
// as dotted numbers.
func (a Advisory) VersionStatus(version string) Status {
	if version == "" {
		return MaybeAffected
	}
	if a.Introduced != "" && Compare(version, a.Introduced) < 0 {
		return NotAffected
	}
	if a.Fixed != "" && Compare(version, a.Fixed) >= 0 {
		return NotAffected
	}
	return Affected
}

// HasFix reports whether a fixed version is published.
func (a Advisory) HasFix() bool { return a.Fixed != "" }

// Compare compares two versions: llama.cpp build numbers ("b123") or
// dotted versions ("0.12.3", "v0.12.3-rc1"). Pre-release suffixes sort
// before the release.
func Compare(a, b string) int {
	pa, pb := parts(a), parts(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	ra, rb := hasPre(a), hasPre(b)
	switch {
	case ra && !rb:
		return -1
	case !ra && rb:
		return 1
	}
	return 0
}

func parts(v string) []int {
	v = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(v), "v"), "b")
	if i := strings.IndexAny(v, "-+ "); i >= 0 {
		v = v[:i]
	}
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			break
		}
		out = append(out, n)
	}
	return out
}

func hasPre(v string) bool {
	v = strings.TrimPrefix(v, "v")
	return strings.Contains(v, "-")
}

// ForRuntime returns the advisories for one runtime kind.
func (s *Snapshot) ForRuntime(kind string) []Advisory {
	var out []Advisory
	for _, a := range s.Advisories {
		if a.Runtime == kind {
			out = append(out, a)
		}
	}
	return out
}
