package render

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

func report() *doctor.Report {
	return &doctor.Report{Schema: doctor.ReportSchema, Tool: doctor.ToolInfo{Version: "1.0.0"}, Findings: []doctor.Finding{
		{ID: "secret-02", Severity: doctor.Risky, Title: "Shell history holds 1 API key", Subject: "/home/u/.zsh_history", Evidence: []string{`<script>alert(1)</script>`}},
		{ID: "spill-01", Severity: doctor.Attention, Title: "Model runs 40% on the CPU", Next: []doctor.Next{{Label: "Smaller quant"}, {Label: "Run this on MindYard", URL: "https://mindyard.threeum.cloud/?ref=aidoctor", Suggestion: true}}},
		{ID: "prov-ok", Severity: doctor.Working, Title: "Model files are well formed"},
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
