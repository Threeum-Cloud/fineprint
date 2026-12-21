package advisory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// OSVBase is the OSV API endpoint (tests replace it).
var OSVBase = "https://api.osv.dev"

// OSVPackages maps runtime kinds to the package each runtime is published
// as in OSV. llama.cpp is not listed: its advisories are repository-level
// GitHub advisories without a package, so they are curated in the built-in
// snapshot instead.
var OSVPackages = []struct {
	Kind      string
	Ecosystem string
	Name      string
}{
	{"ollama", "Go", "github.com/ollama/ollama"},
	{"vllm", "PyPI", "vllm"},
	{"mlx", "PyPI", "mlx-lm"},
}

type osvVuln struct {
	ID        string   `json:"id"`
	Aliases   []string `json:"aliases"`
	Summary   string   `json:"summary"`
	Details   string   `json:"details"`
	Published string   `json:"published"`
	Withdrawn string   `json:"withdrawn"`
	Affected  []struct {
		Package struct {
			Ecosystem string `json:"ecosystem"`
			Name      string `json:"name"`
		} `json:"package"`
		Ranges []struct {
			Type   string `json:"type"`
			Events []struct {
				Introduced   string `json:"introduced"`
				Fixed        string `json:"fixed"`
				LastAffected string `json:"last_affected"`
			} `json:"events"`
		} `json:"ranges"`
	} `json:"affected"`
}

// FetchOSV queries OSV for every runtime package and converts the results
// into advisories. Each advisory applies when the runtime is running with
// an affected version (needs attention) and is Risky when the runtime is
// also reachable from the network.
func FetchOSV(ctx context.Context, c *http.Client, now time.Time) (*Snapshot, error) {
	snap := &Snapshot{Schema: SnapshotSchema, Generated: now.UTC().Format("2006-01-02")}
	for _, p := range OSVPackages {
		vulns, err := queryOSV(ctx, c, p.Ecosystem, p.Name)
		if err != nil {
			return nil, fmt.Errorf("OSV %s: %w", p.Name, err)
		}
		for _, v := range vulns {
			if v.Withdrawn != "" {
				continue
			}
			if a, ok := fromOSV(v, p.Kind, p.Ecosystem, p.Name); ok {
				snap.Advisories = append(snap.Advisories, a)
			}
		}
	}
	sort.Slice(snap.Advisories, func(i, j int) bool { return snap.Advisories[i].ID < snap.Advisories[j].ID })
	return snap, nil
}

func queryOSV(ctx context.Context, c *http.Client, ecosystem, name string) ([]osvVuln, error) {
	var all []osvVuln
	token := ""
	for page := 0; page < 20; page++ {
		q := map[string]any{"package": map[string]string{"ecosystem": ecosystem, "name": name}}
		if token != "" {
			q["page_token"] = token
		}
		body, _ := json.Marshal(q)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, OSVBase+"/v1/query", bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "local-ai-doctor")
		resp, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		var r struct {
			Vulns         []osvVuln `json:"vulns"`
			NextPageToken string    `json:"next_page_token"`
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		_ = resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, err
		}
		all = append(all, r.Vulns...)
		if r.NextPageToken == "" {
			break
		}
		token = r.NextPageToken
	}
	return all, nil
}

func fromOSV(v osvVuln, kind, ecosystem, name string) (Advisory, bool) {
	a := Advisory{
		ID: v.ID, Aliases: v.Aliases, Runtime: kind, Component: name,
		Summary: summarize(v.Summary, v.Details), NeedsVersion: true,
		Preconditions: []string{"runtime_running"},
		Exposure:      []string{"server_reachable_from_network"},
		Sources:       []string{"https://osv.dev/vulnerability/" + v.ID},
	}
	if len(v.Published) >= 10 {
		a.Published = v.Published[:10]
	}
	for _, aff := range v.Affected {
		if aff.Package.Ecosystem != ecosystem || aff.Package.Name != name {
			continue
		}
		for _, r := range aff.Ranges {
			if r.Type != "SEMVER" && r.Type != "ECOSYSTEM" {
				continue
			}
			var cur *Range
			for _, e := range r.Events {
				switch {
				case e.Introduced != "":
					a.Ranges = append(a.Ranges, Range{Introduced: e.Introduced})
					cur = &a.Ranges[len(a.Ranges)-1]
				case cur != nil && e.Fixed != "":
					cur.Fixed = e.Fixed
					if a.Fixed == "" || Compare(e.Fixed, a.Fixed) > 0 {
						a.Fixed = e.Fixed
					}
				case cur != nil && e.LastAffected != "":
					cur.LastAffected = e.LastAffected
				}
			}
		}
	}
	if len(a.Ranges) == 0 {
		return a, false
	}
	// An open range (no fixed version) means no release is known to be
	// safe from every range, so there is no upgrade target to suggest.
	for _, r := range a.Ranges {
		if r.Fixed == "" {
			a.Fixed = ""
			break
		}
	}
	if a.Fixed != "" {
		a.Mitigation = "Upgrade to " + a.Fixed + " or later."
	} else {
		a.Mitigation = "No fixed version is listed yet. Keep the server on 127.0.0.1 and watch the advisory."
		a.FixNote = "OSV lists no fixed version."
	}
	return a, true
}

func summarize(summary, details string) string {
	s := strings.TrimSpace(summary)
	if s == "" {
		s = strings.TrimSpace(details)
		if i := strings.Index(s, ". "); i > 0 {
			s = s[:i+1]
		}
	}
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}
