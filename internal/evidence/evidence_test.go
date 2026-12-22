package evidence

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/hw"
)

// hostileReport is a report whose free-text fields are full of things that
// must never reach an issue block.
func hostileReport() *core.Report {
	return &core.Report{
		Tool: core.ToolInfo{Name: "fineprint", Version: "0.1.0"},
		Inventory: core.Inventory{Runtimes: []core.RuntimeSummary{
			{Kind: core.KindOllama, Version: "0.13.1", Endpoint: "http://192.168.1.44:11434", Running: true},
			{Kind: core.KindLlamaServer, Version: "/home/alice/llama.cpp/build/bin/llama-server", Running: true},
			{Kind: "custom-thing-on-alices-laptop", Version: "1", Running: true},
		}},
		Findings: []core.Finding{
			{ID: "exposure-01", Severity: core.Risky, Subject: "ollama", Title: "Ollama on alice-macbook.local", Evidence: []string{"listening on 0.0.0.0:11434", "user alice"}},
			{ID: "secret-02", Severity: core.Risky, Subject: "/home/alice/.zsh_history", Evidence: []string{"line 3: ghp_****"}},
			{ID: "trunc-01", Severity: core.Attention, Subject: "secret-project-model:latest"},
			{ID: "trunc-01", Severity: core.Attention, Subject: "another-model"},
			{ID: "not-in-catalog", Severity: core.Risky, Subject: "x"},
			{ID: "prov-ok", Severity: core.Working},
		},
	}
}

var forbidden = []*regexp.Regexp{
	regexp.MustCompile(`alice`),
	regexp.MustCompile(`/home/|/Users/|C:\\`),
	regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`),
	regexp.MustCompile(`:\d{2,5}\b`),
	regexp.MustCompile(`\.local\b`),
	regexp.MustCompile(`ghp_|sk-|hf_`),
	regexp.MustCompile(`secret-project|another-model`),
	regexp.MustCompile(`not-in-catalog|custom-thing`),
}

func TestBlockContainsOnlyAllowlistedData(t *testing.T) {
	h := hw.Info{OS: "linux", Arch: "amd64", GPUVendor: "nvidia", GPUName: "NVIDIA GeForce RTX 4090 alice", GPUMemoryBytes: 24 << 30, RAMBytes: 64 << 30}
	rec := FromReport(hostileReport(), h, false, time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC))
	block := rec.Block()
	for _, re := range forbidden {
		if loc := re.FindStringIndex(block); loc != nil {
			t.Errorf("block contains forbidden %q: %q", re, block[loc[0]:loc[1]])
		}
	}
	if rec.Hardware.GPUMemory != "16-24GB" || rec.Hardware.RAM != "48-96GB" {
		t.Errorf("buckets: %+v", rec.Hardware)
	}
	if len(rec.Findings) != 3 {
		t.Errorf("findings = %+v", rec.Findings)
	}
	for _, rt := range rec.Runtimes {
		if rt.Kind == core.KindLlamaServer && rt.Version != "unknown" {
			t.Errorf("path-like version kept: %q", rt.Version)
		}
	}
}

func TestRoundTripAndEditDetection(t *testing.T) {
	rec := FromReport(hostileReport(), hw.Info{OS: "darwin", Arch: "arm64", GPUVendor: "apple"}, true, time.Now())
	body := "I see this bug.\n\n" + rec.Block() + "\nthanks"
	recs, errs := ParseBlocks(body)
	if len(recs) != 1 || errs[0] != nil {
		t.Fatalf("recs=%d errs=%v", len(recs), errs)
	}
	if recs[0].Hash() != rec.Hash() {
		t.Fatal("hash changed in round trip")
	}
	edited := strings.Replace(body, `"risky"`, `"attention"`, 1)
	_, errs = ParseBlocks(edited)
	if len(errs) != 1 || !errors.Is(errs[0], ErrEdited) {
		t.Fatalf("edit not detected: %v", errs)
	}
	extra := strings.Replace(body, `"schema"`, `"hostname": "x", "schema"`, 1)
	if recs, _ := ParseBlocks(extra); len(recs) != 0 {
		t.Fatal("unknown field accepted")
	}
}

func TestConfirm(t *testing.T) {
	h := hw.Info{OS: "linux", Arch: "amd64", GPUVendor: "amd"}
	orig := FromReport(hostileReport(), h, false, time.Now())
	after := hostileReport()
	after.Findings = after.Findings[2:3] // only trunc-01 remains
	c := Confirm(orig, after, h, time.Now())
	if c.Kind != "confirm" || c.RefersTo != orig.Hash() {
		t.Fatalf("%+v", c)
	}
	if c.Result != "2 of 3 resolved" {
		t.Errorf("result = %q", c.Result)
	}
}

func TestHiddenIsNotSolved(t *testing.T) {
	f := core.Finding{ID: "cloud-01", Severity: core.Attention}
	orig := FromReport(&core.Report{Findings: []core.Finding{f}}, hw.Info{}, false, time.Now())
	rec := Confirm(orig, &core.Report{Ignored: []core.Ignored{{Finding: f}}}, hw.Info{}, time.Now())
	if len(rec.Findings) != 1 || rec.Findings[0].Status != "present" {
		t.Errorf("an ignored finding counts as %+v", rec.Findings)
	}
}
