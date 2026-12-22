package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/demo"
	"github.com/threeum-cloud/fineprint/internal/track"
)

// bench runs commands against the demo's pretend computer.
type bench struct {
	*app
	t        *testing.T
	e        *demo.Env
	out, err bytes.Buffer
}

func newBench(t *testing.T, typed string) *bench {
	t.Helper()
	e, err := demo.New(core.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	recheckPause = 0
	b := &bench{t: t, e: e}
	b.app = &app{in: strings.NewReader(typed), out: &b.out, errOut: &b.err, isTTY: typed != "", stateDir: e.StateDir, eng: e.Engine(), format: "text"}
	return b
}

func (b *bench) check(ctx context.Context) (*core.Report, error) {
	rep := b.e.Check(ctx, core.ToolInfo{Version: "test"})
	rules, err := track.Rules(b.e.StateDir)
	track.Apply(rep, rules)
	return rep, err
}

func (b *bench) fix(all bool, ids ...string) error {
	b.t.Helper()
	b.out.Reset()
	rep, err := b.check(context.Background())
	if err != nil {
		b.t.Fatal(err)
	}
	return b.runFix(context.Background(), rep, ids, all, b.check)
}

// run executes a whole command line.
func (b *bench) run(args ...string) error {
	b.t.Helper()
	b.out.Reset()
	root := b.rootCmd() // sets every flag to its default
	root.SetArgs(append(args, "--state-dir", b.e.StateDir))
	return root.ExecuteContext(context.Background())
}

func (b *bench) says(want ...string) {
	b.t.Helper()
	for _, w := range want {
		if !strings.Contains(b.out.String(), w) {
			b.t.Errorf("output does not say %q:\n%s", w, b.out.String())
		}
	}
}

func fails(t *testing.T, err error, want ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want one that says %q", want)
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q does not say %q", err, w)
		}
	}
}

func TestFixAsksAndChecksAgain(t *testing.T) {
	b := newBench(t, "trunc-01, 1\ny\n")
	if err := b.fix(false); err != nil {
		t.Fatal(err)
	}
	b.says("Fixes available:", "Apply which?", "Long prompts", "These changes will be made:", "Checked again:", "✓ Solved: ", "fineprint undo")
	b = newBench(t, "1\nn\n")
	if err := b.fix(false); err != nil {
		t.Fatal(err)
	}
	b.says("Nothing applied.")
	if recs, _ := b.eng.List(); len(recs) != 0 {
		t.Error("a fix was applied without a yes")
	}
}

func TestFixWithoutTerminal(t *testing.T) {
	b := newBench(t, "")
	if err := b.fix(false); err != nil {
		t.Fatal(err)
	}
	b.says("Fixes available:", "fineprint fix <id> --yes")
	fails(t, b.fix(false, "trunc-01"), "add --yes")
	fails(t, b.fix(true), "add --yes")
	if recs, _ := b.eng.List(); len(recs) != 0 {
		t.Error("a fix was applied without a yes")
	}
	b.yes = true
	if err := b.fix(false, "trunc-01"); err != nil {
		t.Fatal(err)
	}
	b.says("✓ Solved: Long prompts are cut short (llama3.2:3b)")
}

func TestOneSettingForTwoFindingsIsChangedOnce(t *testing.T) {
	b := newBench(t, "")
	c := core.Change{Kind: core.WriteFile, Path: filepath.Join(b.e.Home, "x.conf"), Content: "x"}
	mk := func(s string) core.Finding {
		return core.Finding{ID: "trunc-01", Subject: s, Fix: &core.Fix{Changes: []core.Change{c}}}
	}
	out := applyFixes(b.eng, []core.Finding{mk("a"), mk("b")})
	if recs, _ := b.eng.List(); len(recs) != 1 || out[0].Backup == "" || out[0].Backup != out[1].Backup {
		t.Errorf("%d backups, outcomes %+v", len(recs), out)
	}
}

func TestAllAtThePromptLeavesDecisionsToYou(t *testing.T) {
	b := newBench(t, " All\ny\n")
	if err := b.fix(false); err != nil {
		t.Fatal(err)
	}
	b.says("only you can decide: cloud-01, mcp-01")
	rep, _ := b.check(context.Background())
	if _, there := rep.Find("mcp-01"); !there {
		t.Error("\"all\" approved a changed MCP server")
	}
	if _, there := rep.Find("trunc-01"); there {
		t.Error("\"all\" did not fix the rest")
	}
}

func TestFixAllLeavesDecisionsToYou(t *testing.T) {
	b := newBench(t, "")
	b.yes = true
	if err := b.fix(true); err != nil {
		t.Fatal(err)
	}
	b.says("only you can decide: cloud-01, mcp-01")
	rep, _ := b.check(context.Background())
	for _, id := range demo.Fixable {
		_, there := rep.Find(id)
		if want := id == "cloud-01" || id == "mcp-01"; there != want {
			t.Errorf("%s: still there = %v, want %v", id, there, want)
		}
	}
	b.says("still holds the old keys")
}

func TestFixExplainsWhenItCannot(t *testing.T) {
	b := newBench(t, "")
	b.yes = true
	fails(t, b.fix(false, "trunc01"), "did you mean trunc-01")
	fails(t, b.fix(false, "exposure-02"), "no automatic fix", "rpc-server -H 127.0.0.1")
	fails(t, b.fix(false, "banana"), "was not found on this computer")
	fails(t, b.fix(false, "fit-01"), "fineprint explain fit-01")
}

func TestFixJSON(t *testing.T) {
	b := newBench(t, "")
	b.format = "json"
	read := func() (r fixReport) {
		t.Helper()
		if err := json.Unmarshal(b.out.Bytes(), &r); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, b.out.String())
		}
		return r
	}
	if err := b.fix(false); err != nil {
		t.Fatal(err)
	}
	r := read()
	if r.Schema != "fineprint.fix/v1" || len(r.Applied) != 0 || len(r.Available) < 9 {
		t.Fatalf("%+v", r)
	}
	for _, o := range r.Available {
		if o.Key == "" || o.Summary == "" || len(o.Changes) == 0 {
			t.Errorf("incomplete offer %+v", o)
		}
	}
	b.yes = true
	if err := b.fix(false, "exposure-01"); err != nil {
		t.Fatal(err)
	}
	if r = read(); len(r.Applied) != 1 || r.Applied[0].Status != fixSolved || r.Applied[0].Backup == "" {
		t.Fatalf("%+v", r.Applied)
	}
	// The app can undo exactly that fix.
	if err := b.run("undo", r.Applied[0].Backup, "--yes", "--format", "json"); err != nil {
		t.Fatal(err)
	}
	b.says(`"fineprint.undo/v1"`, r.Applied[0].Backup)
	if rep, _ := b.check(context.Background()); true {
		if _, back := rep.Find("exposure-01"); !back {
			t.Error("undo did not put the setting back")
		}
	}
}

func TestOneFailedFixDoesNotStopTheOthers(t *testing.T) {
	b := newBench(t, "")
	b.yes = true
	b.eng.Exec = func(name string, args ...string) ([]byte, error) {
		return []byte("unit is masked"), errors.New("exit status 1")
	}
	err := b.fix(false, "exposure-01", "secret-02")
	var code exitError
	if !errors.As(err, &code) || code.code != 1 {
		t.Fatalf("err = %v, want exit code 1", err)
	}
	b.says("not changed: ", "unit is masked", "✓ Solved: Shell history")
}

func TestNeedsSudoSaysTheCommand(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a user without administrator rights")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	b := newBench(t, "")
	f := core.Finding{ID: "x-01", Title: "x", Fix: &core.Fix{RequiresAdmin: true, Changes: []core.Change{{Kind: core.WriteFile, Path: filepath.Join(dir, "sub", "f"), Content: "x"}}}}
	o := applyFixes(b.eng, []core.Finding{f})
	if o[0].Status != fixFailed || !strings.Contains(o[0].Error, `Run: sudo "$(command -v fineprint)" fix x-01`) {
		t.Errorf("%+v", o[0])
	}
}

func TestRecheckOutcomes(t *testing.T) {
	still := &core.Report{Findings: []core.Finding{{ID: "a", Severity: core.Risky}}}
	run := func(restart string, reports ...*core.Report) (string, int) {
		n := 0
		o := []fixOutcome{{Key: "a", finding: core.Finding{ID: "a", Fix: &core.Fix{Restart: restart, Changes: []core.Change{{Kind: core.RunCommand}}}}}}
		recheck(context.Background(), o, func(context.Context) (*core.Report, error) {
			r := reports[min(n, len(reports)-1)]
			n++
			return r, nil
		})
		return o[0].Status, n
	}
	recheckPause = 0
	if s, n := run("", still, &core.Report{}); s != fixSolved || n != 2 {
		t.Errorf("a slow restart: %s after %d checks", s, n)
	}
	if s, n := run("", still); s != fixStillThere || n != 3 {
		t.Errorf("not solved: %s after %d checks", s, n)
	}
	if s, _ := run("Ollama", still); s != fixAfterRestart {
		t.Errorf("needs a restart by the user: %s", s)
	}
}

func TestUndoAll(t *testing.T) {
	b := newBench(t, "")
	if err := b.run("undo"); err != nil {
		t.Fatal(err)
	}
	b.says("No fixes have been applied.")
	b.yes = true
	if err := b.fix(false, "secret-02", "trunc-01", "exposure-01"); err != nil {
		t.Fatal(err)
	}
	b.yes = false
	fails(t, b.run("undo", "--all"), "add --yes")
	if err := b.run("undo", "--all", "--yes"); err != nil {
		t.Fatal(err)
	}
	b.says("Everything is back")
	if err := b.run("undo", "--yes"); err != nil {
		t.Fatal(err)
	}
	b.says("already been undone")
	if err := b.run("undo", "--list"); err != nil {
		t.Fatal(err)
	}
	b.says("(undone)")
	if err := b.run("forget", "--keys"); err != nil {
		t.Fatal(err)
	}
	b.says("No backup holds old keys.") // undo deleted the extra copy
}

func TestForgetLeavesNoKeyBehind(t *testing.T) {
	b := newBench(t, "")
	history, err := os.ReadFile(filepath.Join(b.e.Home, ".zsh_history"))
	if err != nil {
		t.Fatal(err)
	}
	_, key, _ := strings.Cut(string(history), "sk-proj-")
	key = "sk-proj-" + key[:40]
	copies := func() (n int) {
		filepath.WalkDir(filepath.Join(b.e.StateDir, "backups"), func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if data, _ := os.ReadFile(p); bytes.Contains(data, []byte(key)) {
					n++
				}
			}
			return nil
		})
		return n
	}
	b.yes = true
	// Fixed, undone and fixed again: the first backup must not linger.
	for _, step := range []func() error{
		func() error { return b.fix(false, "secret-02") },
		func() error { return b.run("undo", "--yes") },
		func() error { b.yes = true; return b.fix(false, "secret-02") },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if n := copies(); n != 1 {
		t.Fatalf("%d copies of the key in the backups, want the one for undo", n)
	}
	b.yes = false
	fails(t, b.run("forget"), "--keys")
	fails(t, b.run("forget", "--keys"), "add --yes")
	fails(t, b.run("forget", "nope", "--yes"), "there is no backup")
	if err := b.run("forget", "--keys", "--yes"); err != nil {
		t.Fatal(err)
	}
	if n := copies(); n != 0 {
		t.Errorf("%d copies of the key left", n)
	}
}

func TestIgnore(t *testing.T) {
	b := newBench(t, "")
	fails(t, b.run("ignore", "trunc-1"), "did you mean trunc-01")
	if err := b.run("ignore", "cloud-01", "--reason", "on purpose"); err != nil {
		t.Fatal(err)
	}
	if err := b.run("ignore", "--list"); err != nil {
		t.Fatal(err)
	}
	b.says("cloud-01  on purpose")
	rep, _ := b.check(context.Background())
	if _, there := rep.Find("cloud-01"); there || len(rep.Ignored) != 1 {
		t.Errorf("an ignored finding still counts: %v %+v", there, rep.Ignored)
	}
	if err := b.run("ignore", "--remove", "cloud-01"); err != nil {
		t.Fatal(err)
	}
	fails(t, b.run("ignore", "--remove", "cloud-01"), "not on the ignore list")
}

func TestExplain(t *testing.T) {
	b := newBench(t, "")
	if err := b.run("explain", "trunc-01:qwen3:8b"); err != nil {
		t.Fatal(err)
	}
	b.says("trunc-01")
	if err := b.run("explain", "web-01", "--format", "json"); err != nil {
		t.Fatal(err)
	}
	var e explanation
	if err := json.Unmarshal(b.out.Bytes(), &e); err != nil || e.ID != "web-01" || e.Fix == "" {
		t.Errorf("%v %+v", err, e)
	}
	fails(t, b.run("explain", "web-1"), "did you mean web-01")
}

func TestDemoShowsTheStory(t *testing.T) {
	b := newBench(t, "")
	if err := b.run("demo", "--fix"); err != nil {
		t.Fatal(err)
	}
	b.says("Then Fineprint undid all of it", "Bind Ollama to 127.0.0.1")
	if s := b.out.String(); strings.Contains(s, "failed") || strings.Contains(s, "still there") || strings.Contains(s, os.TempDir()) {
		t.Errorf("the demo must be clean:\n%s", s)
	}
}
