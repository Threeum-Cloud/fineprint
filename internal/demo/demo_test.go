package demo

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"runtime"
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
	e, err := New(core.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	var buf bytes.Buffer
	render.Text(&buf, e.Check(context.Background(), core.ToolInfo{Name: "fineprint", Version: "test"}), render.Style{})
	text := e.Tidy(buf.String())
	golden := filepath.Join("testdata", "demo.golden")
	if *update {
		os.WriteFile(golden, []byte(text), 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/demo -update)", err)
	}
	if got := text; got != string(want) {
		t.Errorf("report differs from %s (run with -update if the change is intended)\n--- got ---\n%s", golden, got)
	}
}

func TestEverySeededFaultIsFound(t *testing.T) {
	rep, err := Run(context.Background(), core.Options{}, core.ToolInfo{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"web-01", "cloud-01", "log-01", "secret-03", "secret-04", "exposure-01", "exposure-02", "adv-01", "adv-02", "trunc-01", "spill-01", "fit-01", "drv-01", "prov-01", "prov-02", "prov-05", "disk-01", "secret-01", "secret-02", "mcp-01"}
	for _, id := range want {
		if _, ok := rep.Find(id); !ok {
			t.Errorf("seeded fault %s not found", id)
		}
	}
	// The issue block built from this report must not carry anything from
	// the fake machine's paths, model names or keys.
	block := evidence.FromReport(rep, core.Env{}.Hardware, false, Now).Block()
	for _, s := range []string{"qwen3", "llama3", "gpt-oss", "Demo-Odd", "/home", "notes-mcp", "0.0.0.0", "11434", "ghp_", "sk-proj"} {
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
	root := e.Root
	e.Close()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("demo folder not removed")
	}
}

// snapshot reads every file of the pretend computer except Fineprint's own.
func snapshot(t *testing.T, e *Env) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(e.Root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == e.StateDir {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		st, err := d.Info()
		files[p] = st.Mode().String() + " " + st.ModTime().String() + " " + string(b)
		if strings.HasSuffix(p, "history") || filepath.Base(p) == ".env" {
			files[p] = st.Mode().String() + " " + string(b) // rewritten, so newer
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// TestTenFaultsAreFixedAndUndone is the promise of the tool in one test: ten
// planted faults are found, each is solved by its own fix, and undo puts the
// computer back exactly as it was.
func TestTenFaultsAreFixedAndUndone(t *testing.T) {
	e, err := New(core.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	ctx, tool := context.Background(), core.ToolInfo{Version: "test"}
	if len(Fixable) != 10 {
		t.Fatalf("%d planted faults, want 10", len(Fixable))
	}
	// Windows files have no permission bits.
	skip := func(id string) bool { return id == "secret-04" && runtime.GOOS == "windows" }
	before := snapshot(t, e)
	eng := e.Engine()
	for _, id := range Fixable {
		if skip(id) {
			continue
		}
		f, ok := e.Check(ctx, tool).Find(id)
		if !ok {
			t.Fatalf("%s not found", id)
		}
		if !f.Fix.Automatic() {
			t.Fatalf("%s has no automatic fix", id)
		}
		// On its own: fix, look again, undo, look again.
		rec, err := eng.Apply(f)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if _, still := e.Check(ctx, tool).Find(id); still {
			t.Errorf("%s is still there after its fix", id)
		}
		if err := eng.Undo(rec); err != nil {
			t.Fatalf("undo %s: %v", id, err)
		}
		if _, back := e.Check(ctx, tool).Find(id); !back {
			t.Errorf("%s did not come back after undo", id)
		}
	}
	same(t, before, snapshot(t, e))

	// All together, in one go.
	rep := e.Check(ctx, tool)
	for _, id := range Fixable {
		if f, ok := rep.Find(id); ok && !skip(id) {
			if _, err := eng.Apply(f); err != nil {
				t.Fatalf("%s: %v", id, err)
			}
		}
	}
	rep = e.Check(ctx, tool)
	for _, id := range Fixable {
		if _, still := rep.Find(id); still && !skip(id) {
			t.Errorf("%s is still there after fixing everything", id)
		}
	}
	recs, err := eng.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if !r.Undone {
			if err := eng.Undo(r); err != nil {
				t.Fatal(err)
			}
		}
	}
	same(t, before, snapshot(t, e))
}

func same(t *testing.T, want, got map[string]string) {
	t.Helper()
	for p, w := range want {
		if got[p] != w {
			t.Errorf("%s changed\n was: %.90q\n now: %.90q", p, w, got[p])
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			t.Errorf("%s was left behind", p)
		}
	}
}
