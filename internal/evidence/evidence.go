// Package evidence builds evidence-record/v1 blocks: the redacted, fixed
// format a user pastes into a runtime's GitHub issue.
//
// Privacy is enforced by construction. The record is a Go struct whose
// fields are the allowlist; nothing else can be serialized. Every string
// field is drawn from a closed set (runtime kinds, finding IDs, buckets) or
// sanitized to a short token, so paths, host names, user names, IP
// addresses, ports and secrets cannot enter it. A test over the fixture
// corpus fails the build if one does.
package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/threeum-cloud/fineprint/internal/catalog"
	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/hw"
)

// Schema is the record format name.
const Schema = "evidence-record/v1"

// Markers delimit the block in an issue body.
const (
	BeginMarker = "<!-- fineprint:evidence-record/v1 -->"
	EndPrefix   = "<!-- /fineprint:evidence-record/v1 sha256:"
)

// Record is the allowlist. Do not add a field without updating
// docs/evidence-record-v1.md, the JSON schema and the privacy test.
type Record struct {
	Schema   string           `json:"schema"`
	Tool     Tool             `json:"tool"`
	Created  string           `json:"created"`
	Kind     string           `json:"kind"`
	Method   string           `json:"method"`
	Hardware Hardware         `json:"hardware"`
	Runtimes []RuntimeVersion `json:"runtimes"`
	Findings []FindingRef     `json:"findings"`
	Result   string           `json:"result"`
	// RefersTo is the hash of the issue record a confirm record answers.
	RefersTo string `json:"refers_to,omitempty"`
}

// Tool identifies the build.
type Tool struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Hardware is the hardware class in buckets.
type Hardware struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	GPUVendor string `json:"gpu_vendor"`
	GPUMemory string `json:"gpu_memory"`
	RAM       string `json:"ram"`
}

// RuntimeVersion is one runtime and its version.
type RuntimeVersion struct {
	Kind    string `json:"kind"`
	Version string `json:"version"`
}

// FindingRef is one finding by catalog ID and severity.
type FindingRef struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	Status   string `json:"status,omitempty"` // confirm records: resolved or present
}

var (
	reVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_-]{0,31}$`)
	knownOS   = map[string]bool{"linux": true, "darwin": true, "windows": true, "freebsd": true}
	knownArch = map[string]bool{"amd64": true, "arm64": true, "386": true, "arm": true}
	knownGPU  = map[string]bool{hw.VendorNVIDIA: true, hw.VendorAMD: true, hw.VendorApple: true, hw.VendorIntel: true, hw.VendorNone: true, hw.VendorUnknown: true}
	knownKind = map[string]bool{core.KindOllama: true, core.KindLlamaServer: true, core.KindLlamaRPC: true, core.KindLMStudio: true, core.KindVLLM: true, core.KindMLX: true, core.KindMCPInspector: true}
)

func cleanVersion(v string) string {
	v = strings.TrimSpace(v)
	if reVersion.MatchString(v) {
		return v
	}
	return "unknown"
}

func pick(set map[string]bool, v string) string {
	if set[v] {
		return v
	}
	return "unknown"
}

// FromReport builds an issue record.
func FromReport(rep *core.Report, h hw.Info, deep bool, now time.Time) Record {
	r := Record{
		Schema:  Schema,
		Tool:    Tool{Name: "fineprint", Version: cleanVersion(rep.Tool.Version)},
		Created: now.UTC().Format("2006-01-02"),
		Kind:    "issue",
		Method:  "fineprint check",
		Hardware: Hardware{
			OS: pick(knownOS, h.OS), Arch: pick(knownArch, h.Arch), GPUVendor: pick(knownGPU, h.GPUVendor),
			GPUMemory: hw.MemoryBucket(h.GPUMemoryBytes), RAM: hw.MemoryBucket(h.RAMBytes),
		},
		Runtimes: []RuntimeVersion{},
		Findings: []FindingRef{},
	}
	if deep {
		r.Method = "fineprint check --deep"
	}
	seenRT := map[string]bool{}
	for _, rt := range rep.Inventory.Runtimes {
		if !rt.Running || !knownKind[rt.Kind] {
			continue
		}
		v := cleanVersion(rt.Version)
		if seenRT[rt.Kind+v] {
			continue
		}
		seenRT[rt.Kind+v] = true
		r.Runtimes = append(r.Runtimes, RuntimeVersion{Kind: rt.Kind, Version: v})
	}
	sort.Slice(r.Runtimes, func(i, j int) bool { return r.Runtimes[i].Kind < r.Runtimes[j].Kind })
	r.Findings = findingRefs(rep)
	r.Result = summarize(r.Findings)
	return r
}

// findingRefs keeps non-working findings with catalog IDs, de-duplicated by
// ID and severity (subjects are dropped: they can contain model names and
// paths).
func findingRefs(rep *core.Report) []FindingRef {
	seen := map[string]bool{}
	out := []FindingRef{}
	for _, f := range rep.Findings {
		if f.Severity == core.Working || f.Severity == core.NotChecked {
			continue
		}
		if !catalog.IsBuiltin(f.ID) {
			continue // pack findings are named by third parties; keep them out
		}
		key := f.ID + "/" + string(f.Severity)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, FindingRef{ID: f.ID, Severity: string(f.Severity)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Severity < out[j].Severity
	})
	return out
}

func summarize(fs []FindingRef) string {
	risky, att := 0, 0
	for _, f := range fs {
		switch f.Severity {
		case string(core.Risky):
			risky++
		case string(core.Attention):
			att++
		}
	}
	if risky == 0 && att == 0 {
		return "no findings"
	}
	return fmt.Sprintf("%d risky, %d need attention", risky, att)
}

// Confirm builds the re-run record that answers an earlier issue record:
// each original finding is marked resolved or present.
func Confirm(orig Record, rep *core.Report, h hw.Info, now time.Time) Record {
	cur := FromReport(rep, h, orig.Method == "fineprint check --deep", now)
	present := map[string]bool{}
	for _, f := range cur.Findings {
		present[f.ID] = true
	}
	for _, i := range rep.Ignored { // hidden is not solved
		present[i.Finding.ID] = true
	}
	cur.Kind = "confirm"
	cur.RefersTo = orig.Hash()
	cur.Findings = []FindingRef{}
	resolved := 0
	for _, f := range orig.Findings {
		st := "resolved"
		if present[f.ID] {
			st = "present"
		} else {
			resolved++
		}
		cur.Findings = append(cur.Findings, FindingRef{ID: f.ID, Severity: f.Severity, Status: st})
	}
	cur.Result = fmt.Sprintf("%d of %d resolved", resolved, len(orig.Findings))
	return cur
}

// Canonical is the JSON the hash covers.
func (r Record) Canonical() []byte {
	b, _ := json.Marshal(r)
	return b
}

// Hash is the SHA-256 of the canonical JSON.
func (r Record) Hash() string {
	s := sha256.Sum256(r.Canonical())
	return hex.EncodeToString(s[:])
}

// Block renders the record as the fenced, marked block for an issue body.
func (r Record) Block() string {
	pretty, _ := json.MarshalIndent(r, "", "  ")
	var b strings.Builder
	b.WriteString(BeginMarker + "\n")
	b.WriteString("```json\n")
	b.Write(pretty)
	b.WriteString("\n```\n")
	b.WriteString(EndPrefix + r.Hash() + " -->\n")
	return b.String()
}

var reBlock = regexp.MustCompile("(?s)" + regexp.QuoteMeta(BeginMarker) + "\\s*```json\\s*(.*?)\\s*```\\s*" + regexp.QuoteMeta(EndPrefix) + "([0-9a-f]{64}) -->")

// ErrEdited means the block's content no longer matches its hash.
var ErrEdited = errors.New("record was edited after it was generated")

// ParseBlocks extracts every record from an issue body and verifies its
// hash. Records whose hash does not match are returned with ErrEdited so
// that indexers can label them instead of trusting them.
func ParseBlocks(body string) ([]Record, []error) {
	var recs []Record
	var errs []error
	for _, m := range reBlock.FindAllStringSubmatch(body, -1) {
		var r Record
		dec := json.NewDecoder(bytes.NewReader([]byte(m[1])))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&r); err != nil {
			errs = append(errs, fmt.Errorf("invalid record: %w", err))
			continue
		}
		if r.Schema != Schema {
			errs = append(errs, fmt.Errorf("unknown schema %q", r.Schema))
			continue
		}
		recs = append(recs, r)
		if r.Hash() != m[2] {
			errs = append(errs, ErrEdited)
		} else {
			errs = append(errs, nil)
		}
	}
	return recs, errs
}
