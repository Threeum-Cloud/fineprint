// Package advisory matches local runtimes against published security
// advisories.
//
// Fineprint consumes advisories; it does not curate a CVE list of its own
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
	// Ranges, when present, replace Introduced/Fixed: the version is
	// affected if it falls in any range (OSV style).
	Ranges []Range `json:"ranges,omitempty"`
	// NeedsVersion skips the advisory when the runtime's version is
	// unknown (used for feeds with many entries, to avoid guessing).
	NeedsVersion bool `json:"needs_version,omitempty"`
}

// Range is one affected version range: [Introduced, Fixed), or up to and
// including LastAffected.
type Range struct {
	Introduced   string `json:"introduced,omitempty"`
	Fixed        string `json:"fixed,omitempty"`
	LastAffected string `json:"last_affected,omitempty"`
}

func (r Range) contains(v string) bool {
	if r.Introduced != "" && r.Introduced != "0" && Compare(v, r.Introduced) < 0 {
		return false
	}
	if r.Fixed != "" && Compare(v, r.Fixed) >= 0 {
		return false
	}
	if r.LastAffected != "" && Compare(v, r.LastAffected) > 0 {
		return false
	}
	return true
}

// Snapshot is a set of advisories.
type Snapshot struct {
	Schema     string     `json:"schema"`
	Generated  string     `json:"generated"`
	Advisories []Advisory `json:"advisories"`
}

// SnapshotSchema is the expected schema name.
const SnapshotSchema = "fineprint.advisories/v1"

// Load returns the advisories built into the binary merged with the cache
// written by `fineprint update`. When both hold the same advisory, the newer
// snapshot's entry wins. An invalid or missing cache is ignored.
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
	if err != nil {
		return base, "built-in", nil
	}
	return Merge(base, cached), "built-in + update " + cached.Generated, nil
}

// Merge combines two snapshots. The snapshot generated later wins for an ID
// present in both. The same vulnerability can also appear under different IDs
// (CVE, GHSA, GO) that name each other as aliases. Those become one entry:
// the later one, unless it knows less about which version is fixed.
func Merge(a, b *Snapshot) *Snapshot {
	older, newer := a, b
	if b.Generated < a.Generated {
		older, newer = b, a
	}
	out := &Snapshot{Schema: SnapshotSchema, Generated: newer.Generated}
	idx := map[string]int{}
	for _, s := range []*Snapshot{older, newer} {
		for _, adv := range s.Advisories {
			i, ok := idx[adv.Runtime+" "+adv.ID]
			if !ok {
				for _, alias := range adv.Aliases {
					if i, ok = idx[adv.Runtime+" "+alias]; ok {
						break
					}
				}
			}
			if !ok {
				i = len(out.Advisories)
				out.Advisories = append(out.Advisories, adv)
			} else if old := out.Advisories[i]; old.ID == adv.ID || adv.fixKnowledge() >= old.fixKnowledge() {
				adv.Aliases = joinIDs(adv, old)
				out.Advisories[i] = adv
			} else {
				old.Aliases = joinIDs(old, adv)
				out.Advisories[i] = old
			}
			for _, id := range append([]string{adv.ID}, out.Advisories[i].Aliases...) {
				idx[adv.Runtime+" "+id] = i
			}
		}
	}
	return out
}

// fixKnowledge ranks what an advisory says about the way out: a fixed
// version (2), only the last affected version (1), or nothing (0).
func (a Advisory) fixKnowledge() int {
	switch {
	case a.Fixed != "":
		return 2
	case a.LastAffected() != "":
		return 1
	}
	return 0
}

// joinIDs returns a's aliases plus the IDs of b that a does not have.
func joinIDs(a, b Advisory) []string {
	seen := map[string]bool{a.ID: true}
	var out []string
	for _, id := range append(append(append([]string{}, a.Aliases...), b.ID), b.Aliases...) {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// Parse validates and decodes a snapshot.
func Parse(data []byte) (*Snapshot, error) {
	var s Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

// Validate checks the schema tag and that every advisory has an ID and a
// runtime.
func (s *Snapshot) Validate() error {
	if s.Schema != SnapshotSchema {
		return fmt.Errorf("unexpected schema %q", s.Schema)
	}
	for _, a := range s.Advisories {
		if a.ID == "" || a.Runtime == "" {
			return fmt.Errorf("advisory without id or runtime")
		}
	}
	return nil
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
		if a.NeedsVersion {
			return NotAffected
		}
		return MaybeAffected
	}
	if len(a.Ranges) > 0 {
		for _, r := range a.Ranges {
			if r.contains(version) {
				return Affected
			}
		}
		return NotAffected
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

// LastAffected returns the newest version an advisory without a fixed
// version lists as affected, or "" if it lists no upper limit.
func (a Advisory) LastAffected() string {
	last := ""
	if a.Fixed != "" {
		return ""
	}
	for _, r := range a.Ranges {
		end := r.LastAffected
		if end == "" {
			end = r.Fixed
		}
		if end == "" {
			return ""
		}
		if last == "" || Compare(end, last) > 0 {
			last = end
		}
	}
	return last
}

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
