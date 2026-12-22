package render

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
)

func report() *core.Report {
	return &core.Report{Schema: core.ReportSchema, Tool: core.ToolInfo{Version: "1.0.0"}, Findings: []core.Finding{
		{ID: "secret-02", Severity: core.Risky, Title: "Shell history holds 1 API key", Subject: "/home/u/.zsh_history", Evidence: []string{`<script>alert(1)</script>`}},
		{ID: "spill-01", Severity: core.Attention, Title: "Model runs 40% on the CPU", Next: []core.Next{{Label: "Smaller quant"}, {Label: "Run this on MindYard", URL: "https://mindyard.threeum.cloud/?ref=fineprint", Suggestion: true}}},
		{ID: "prov-ok", Severity: core.Working, Title: "Model files are well formed"},
	}}
}

func TestHTMLEscapesEvidence(t *testing.T) {
	var b bytes.Buffer
	if err := HTML(&b, report(), false); err != nil {
		t.Fatal(err)
	}
	h := b.String()
	if strings.Contains(h, "<script>alert") {
		t.Fatal("evidence was not escaped")
	}
	if !strings.Contains(h, "default-src 'none'") {
		t.Fatal("report must carry a CSP that blocks scripts and remote loads")
	}
	b.Reset()
	HTML(&b, report(), true)
	if strings.Contains(b.String(), "mindyard") {
		t.Fatal("--no-suggestions must remove hosted links")
	}
}

func TestSARIF(t *testing.T) {
	var b bytes.Buffer
	if err := SARIF(&b, report()); err != nil {
		t.Fatal(err)
	}
	var log struct {
		Version string `json:"version"`
		Runs    []struct {
			Results []struct {
				RuleID    string `json:"ruleId"`
				Level     string `json:"level"`
				Locations []struct {
					PhysicalLocation struct {
						ArtifactLocation struct{ URI string } `json:"artifactLocation"`
					} `json:"physicalLocation"`
				} `json:"locations"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(b.Bytes(), &log); err != nil {
		t.Fatal(err)
	}
	r := log.Runs[0].Results
	if log.Version != "2.1.0" || len(r) != 2 || r[0].Level != "error" || r[1].Level != "warning" {
		t.Fatalf("%+v", log)
	}
	if u := r[0].Locations[0].PhysicalLocation.ArtifactLocation.URI; u != "file:///home/u/.zsh_history" {
		t.Errorf("uri = %q", u)
	}
}

func TestTextHidesSuggestions(t *testing.T) {
	var b bytes.Buffer
	Text(&b, report(), Style{NoSuggestions: true})
	if strings.Contains(b.String(), "MindYard") {
		t.Fatal("suggestion shown with NoSuggestions")
	}
	b.Reset()
	Text(&b, report(), Style{})
	if !strings.Contains(b.String(), "Next: Smaller quant | Run this on MindYard") {
		t.Fatalf("next steps missing:\n%s", b.String())
	}
}

func long() *core.Report {
	auto := &core.Fix{Summary: "s", Changes: []core.Change{{}}}
	decide := &core.Fix{Summary: "s", Changes: []core.Change{{}}, Decide: true}
	return &core.Report{Schema: core.ReportSchema, StartedAt: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC),
		Since:   &core.Since{At: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC), New: 1, Gone: []core.Gone{{Key: "log-01", Title: "Ollama saves every prompt to disk"}}},
		Ignored: []core.Ignored{{Finding: core.Finding{ID: "cloud-01", Severity: core.Attention, Title: "A cloud model"}, Reason: "on purpose"}},
		Findings: []core.Finding{
			{ID: "adv-01", Severity: core.Risky, Title: "Update needed"},
			{ID: "exposure-02", Severity: core.Risky, Title: "Open", Fix: &core.Fix{Summary: "Restart it", Command: "rpc-server -H 127.0.0.1"}},
			{ID: "secret-02", Severity: core.Risky, Title: "Key", Fix: auto, New: true},
			{ID: "cloud-01", Severity: core.Attention, Title: "Cloud", Fix: decide},
			{ID: "trunc-01", Severity: core.Attention, Title: "Short", Fix: auto},
		}}
}

func TestFirst(t *testing.T) {
	var got []string
	for _, f := range First(long()) {
		got = append(got, f.ID)
	}
	if s := strings.Join(got, " "); s != "secret-02 adv-01 exposure-02" {
		t.Errorf("order = %s; risky first, and one command away before the rest", s)
	}
	if First(report()) != nil {
		t.Error("a short report needs no summary of itself")
	}
}

func TestTextShowsChangesSinceLastTime(t *testing.T) {
	var b bytes.Buffer
	Text(&b, long(), Style{})
	for _, want := range []string{"1 new, 1 gone", "✓ Ollama saves every prompt to disk", "DO THIS FIRST\n 1. Key\n    fineprint fix secret-02", "Key  new", "Run: rpc-server -H 127.0.0.1", "1 ignored by you"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in:\n%s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "\x1b") {
		t.Error("colors without a color terminal")
	}
}

func TestHTMLStandsAlone(t *testing.T) {
	var b bytes.Buffer
	if err := HTML(&b, long(), false); err != nil {
		t.Fatal(err)
	}
	h := b.String()
	for _, want := range []string{"three risks to fix", "Do this first", "Ignored by you", "on purpose", "What this means (secret-02)", "rpc-server -H 127.0.0.1", ">new<"} {
		if !strings.Contains(h, want) {
			t.Errorf("no %q", want)
		}
	}
	for _, never := range []string{"<script", "src=", "@import", "url(", "#3d6fd6"} {
		if strings.Contains(h, never) {
			t.Errorf("the report must stand alone, but has %q", never)
		}
	}
}

func TestRich(t *testing.T) {
	for in, want := range map[string]string{
		"run `a <b>` now": "run <code>a &lt;b&gt;</code> now",
		"<i>`":            "&lt;i&gt;`",
		"plain":           "plain",
	} {
		if got := string(rich(in)); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
