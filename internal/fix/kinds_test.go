package fix

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/threeum-cloud/fineprint/internal/checks"
	"github.com/threeum-cloud/fineprint/internal/core"
)

func one(c core.Change) core.Finding {
	return core.Finding{ID: "x-01", Title: "x", Fix: &core.Fix{Changes: []core.Change{c}}}
}

func write(t *testing.T, p, s string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
}

func TestShareFile(t *testing.T) {
	t.Run("this disk's way", testShareFile)
	t.Run("hard link", func(t *testing.T) {
		old := clone
		clone = func(string, string) error { return errors.New("this disk cannot") }
		defer func() { clone = old }()
		testShareFile(t)
	})
}

func testShareFile(t *testing.T) {
	dir := t.TempDir()
	e := engine(t, "linux", &fakeExec{})
	a, b := filepath.Join(dir, "a.gguf"), filepath.Join(dir, "b.gguf")
	write(t, a, "the same model", 0o644)
	write(t, b, "the same model", 0o644)
	then := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	os.Chtimes(b, then, then)
	rec, err := e.Apply(one(core.Change{Kind: core.ShareFile, From: a, Path: b}))
	if err != nil {
		t.Fatal(err)
	}
	read := func(p string) string { x, _ := os.ReadFile(p); return string(x) }
	if read(a) != "the same model" || read(b) != "the same model" {
		t.Fatal("a file lost its content")
	}
	sa, _ := os.Stat(a)
	sb, _ := os.Stat(b)
	var list []checks.SharedFile
	if data, err := os.ReadFile(checks.SharedPath(filepath.Dir(e.BackupRoot))); err == nil {
		json.Unmarshal(data, &list)
	}
	if !os.SameFile(sa, sb) && len(list) != 1 {
		t.Fatal("neither linked nor remembered as shared")
	}
	if err := e.Undo(rec); err != nil {
		t.Fatal(err)
	}
	sa, _ = os.Stat(a)
	sb, _ = os.Stat(b)
	if os.SameFile(sa, sb) || read(b) != "the same model" {
		t.Fatal("undo must give b its own copy")
	}
	if !sb.ModTime().Equal(then) {
		t.Errorf("date after undo = %v, want %v", sb.ModTime(), then)
	}
	// Changing one file must not change the other.
	write(t, a, "a new version!", 0o644)
	if read(b) != "the same model" {
		t.Fatal("the files are still tied together after undo")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Errorf("temporary files left behind: %v", entries)
	}
}

func TestShareFileKeepsFilesThatDiffer(t *testing.T) {
	dir := t.TempDir()
	e := engine(t, "linux", &fakeExec{})
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, a, "one kind", 0o644)
	write(t, b, "two kind", 0o644)
	_, err := e.Apply(one(core.Change{Kind: core.ShareFile, From: a, Path: b}))
	if err == nil || !strings.Contains(err.Error(), "different") {
		t.Fatalf("err = %v", err)
	}
	if x, _ := os.ReadFile(b); string(x) != "two kind" {
		t.Fatal("a different file was replaced")
	}
	if recs, _ := e.List(); len(recs) != 0 {
		t.Error("a fix that changed nothing must leave no backup")
	}
}

func TestSetMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits")
	}
	p := filepath.Join(t.TempDir(), "keys")
	write(t, p, "k", 0o644)
	e := engine(t, "linux", &fakeExec{})
	rec, err := e.Apply(one(core.Change{Kind: core.SetMode, Path: p, Mode: 0o600}))
	if err != nil {
		t.Fatal(err)
	}
	mode := func() os.FileMode { st, _ := os.Stat(p); return st.Mode().Perm() }
	if mode() != 0o600 {
		t.Fatalf("mode = %o", mode())
	}
	if err := e.Undo(rec); err != nil || mode() != 0o644 {
		t.Fatalf("undo: %v, mode = %o", err, mode())
	}
}

func TestSetJSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pins.json")
	write(t, p, `{"version": 12345678901234567890, "servers": {"a": {"x": 1}, "b": 2}}`, 0o600)
	e := engine(t, "linux", &fakeExec{})
	apply := func(key, value string) *Record {
		t.Helper()
		rec, err := e.Apply(one(core.Change{Kind: core.SetJSON, Path: p, Keys: []string{"servers", key}, Value: value}))
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	get := func() string {
		x, _ := os.ReadFile(p)
		return strings.Join(strings.Fields(string(x)), "")
	}
	r1 := apply("a", `{"x":2}`)
	r2 := apply("new", `true`)
	if want := `{"servers":{"a":{"x":2},"b":2,"new":true},"version":12345678901234567890}`; get() != want {
		t.Fatalf("got %s", get())
	}
	// Each change is undone by itself, in any order.
	if err := e.Undo(r1); err != nil {
		t.Fatal(err)
	}
	if err := e.Undo(r2); err != nil {
		t.Fatal(err)
	}
	if want := `{"servers":{"a":{"x":1},"b":2},"version":12345678901234567890}`; get() != want {
		t.Fatalf("after undo: %s", get())
	}
	write(t, p, `not json`, 0o600)
	if _, err := e.Apply(one(core.Change{Kind: core.SetJSON, Path: p, Keys: []string{"a"}, Value: `1`})); err == nil {
		t.Error("a damaged file must not be overwritten")
	}
}

func TestForgetDeletesOnlyTheBackup(t *testing.T) {
	p := filepath.Join(t.TempDir(), "h")
	key := "ghp_" + strings.Repeat("aB3dE5fG7h", 4)[:36]
	write(t, p, "export T="+key+"\n", 0o600)
	e := engine(t, "linux", &fakeExec{})
	rec, err := e.Apply(one(core.Change{Kind: core.RedactSecrets, Path: p}))
	if err != nil {
		t.Fatal(err)
	}
	if !rec.HoldsKeys() {
		t.Fatal("the backup holds the key, and the user must be told")
	}
	if err := e.Forget(&Record{Dir: t.TempDir()}); err == nil {
		t.Fatal("only folders inside the backup folder may be deleted")
	}
	if err := e.Forget(&Record{Dir: e.BackupRoot}); err == nil {
		t.Fatal("the backup folder itself must stay")
	}
	if err := e.Forget(rec); err != nil {
		t.Fatal(err)
	}
	if recs, _ := e.List(); len(recs) != 0 {
		t.Error("backup still there")
	}
	if x, _ := os.ReadFile(p); strings.Contains(string(x), key) || len(x) == 0 {
		t.Errorf("the fixed file must stay fixed: %q", x)
	}
}

func TestSameFixTwiceInOneSecond(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	e := engine(t, "linux", &fakeExec{}) // its clock stands still
	f := one(core.Change{Kind: core.WriteFile, Path: p, Content: "x"})
	a, err := e.Apply(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Undo(a); err != nil {
		t.Fatal(err)
	}
	b, err := e.Apply(f)
	if err != nil || a.ID == b.ID {
		t.Fatalf("second backup %v reuses the first one's folder (%v)", b, err)
	}
}
