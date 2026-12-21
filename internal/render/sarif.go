package render

import (
	"encoding/json"
	"io"
	"path/filepath"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/catalog"
	"github.com/threeum-cloud/fineprint/internal/core"
)

// InformationURI is the project home used in SARIF output.
const InformationURI = "https://github.com/threeum-cloud/fineprint"

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool    sarifTool     `json:"tool"`
	Results []sarifResult `json:"results"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name           string      `json:"name"`
	Version        string      `json:"version"`
	InformationURI string      `json:"informationUri"`
	Rules          []sarifRule `json:"rules"`
}

type sarifRule struct {
	ID               string       `json:"id"`
	Name             string       `json:"name"`
	ShortDescription sarifText    `json:"shortDescription"`
	FullDescription  sarifText    `json:"fullDescription"`
	Help             sarifText    `json:"help"`
	Properties       sarifRuleExt `json:"properties"`
}

type sarifRuleExt struct {
	Tags []string `json:"tags"`
}

type sarifText struct {
	Text string `json:"text"`
}

type sarifResult struct {
	RuleID    string          `json:"ruleId"`
	Level     string          `json:"level"`
	Message   sarifText       `json:"message"`
	Locations []sarifLocation `json:"locations,omitempty"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysical `json:"physicalLocation"`
}

type sarifPhysical struct {
	ArtifactLocation sarifArtifact `json:"artifactLocation"`
}

type sarifArtifact struct {
	URI string `json:"uri"`
}

// SARIF writes a SARIF 2.1.0 log. Working findings are omitted.
func SARIF(w io.Writer, rep *core.Report) error {
	log := sarifLog{
		Schema:  "https://json.schemastore.org/sarif-2.1.0.json",
		Version: "2.1.0",
	}
	run := sarifRun{Tool: sarifTool{Driver: sarifDriver{Name: "Fineprint", Version: rep.Tool.Version, InformationURI: InformationURI}}}
	for _, e := range catalog.All() {
		run.Tool.Driver.Rules = append(run.Tool.Driver.Rules, sarifRule{
			ID: e.ID, Name: ruleName(e.ID), ShortDescription: sarifText{e.Title},
			FullDescription: sarifText{strings.TrimSpace(e.What + " " + e.Why)},
			Help:            sarifText{strings.TrimSpace(e.Fix)},
			Properties:      sarifRuleExt{Tags: []string{"local-ai", e.Check}},
		})
	}
	run.Results = []sarifResult{}
	for _, f := range rep.Findings {
		level := ""
		switch f.Severity {
		case core.Risky:
			level = "error"
		case core.Attention:
			level = "warning"
		case core.NotChecked:
			level = "note"
		default:
			continue
		}
		msg := f.Title
		if len(f.Evidence) > 0 {
			msg += ": " + strings.Join(f.Evidence, "; ")
		}
		r := sarifResult{RuleID: f.ID, Level: level, Message: sarifText{msg}}
		// The demo report has Unix paths on every OS.
		if filepath.IsAbs(f.Subject) || strings.HasPrefix(f.Subject, "/") {
			r.Locations = []sarifLocation{{sarifPhysical{sarifArtifact{URI: fileURI(f.Subject)}}}}
		}
		run.Results = append(run.Results, r)
	}
	log.Runs = []sarifRun{run}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(log)
}

func ruleName(id string) string {
	parts := strings.Split(id, "-")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, "")
}

// fileURI builds a file URI that is valid on every OS (file:///C:/x on
// Windows, file:///home/x elsewhere).
func fileURI(p string) string {
	p = filepath.ToSlash(p)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return "file://" + p
}
