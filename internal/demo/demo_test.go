package demo

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/evidence"
	"github.com/threeum-cloud/fineprint/internal/render"
)

var update = flag.Bool("update", false, "rewrite golden files")

// TestGoldenReport runs every check against the seeded-fault machine and
// compares the report with testdata/demo.golden. Each seeded fault must be
// found, and nothing else.
func TestGoldenReport(t *testing.T) {
	rep, err := Run(context.Background(), core.Options{}, core.ToolInfo{Name: "fineprint", Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	render.Text(&buf, rep, render.Style{})
	golden := filepath.Join("testdata", "demo.golden")
	if *update {
		os.WriteFile(golden, buf.Bytes(), 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/demo -update)", err)
	}
	if got := buf.String(); got != string(want) {
		t.Errorf("report differs from %s (run with -update if the change is intended)\n--- got ---\n%s", golden, got)
	}
}

func TestEverySeededFaultIsFound(t *testing.T) {
	rep, err := Run(context.Background(), core.Options{}, core.ToolInfo{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"exposure-01", "exposure-02", "adv-01", "adv-02", "trunc-01", "spill-01", "fit-01", "drv-01", "prov-01", "prov-02", "prov-05", "disk-01", "secret-01", "secret-02", "mcp-01"}
	for _, id := range want {
		if _, ok := rep.Find(id); !ok {
			t.Errorf("seeded fault %s not found", id)
		}
	}
	// The issue block built from this report must not carry anything from
	// the fake machine's paths, model names or keys.
	block := evidence.FromReport(rep, core.Env{}.Hardware, false, Now).Block()
	for _, s := range []string{"qwen3", "Demo-Odd", "/home", "notes-mcp", "0.0.0.0", "11434", "ghp_", "sk-proj"} {
		if strings.Contains(block, s) {
			t.Errorf("issue block contains %q", s)
		}
	}
}

func TestDemoLeavesNothingBehind(t *testing.T) {
	e, err := New(core.Options{})
	if err != nil {
		t.Fatal(err)
	}
	root := e.root
	e.Close()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("demo folder not removed")
	}
}
