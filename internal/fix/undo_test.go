package fix

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/threeum-cloud/fineprint/internal/core"
)

const (
	keyOne = "ghp_aB3dE5fG7haB3dE5fG7haB3dE5fG7haB3dE5"
	keyTwo = "ghp_Zz9yX8wV7uZz9yX8wV7uZz9yX8wV7uZz9yX8"
)

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func apply(t *testing.T, e *Engine, c ...core.Change) *Record {
	t.Helper()
	rec, err := e.Apply(core.Finding{ID: "x-01", Fix: &core.Fix{Changes: c}})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// The service must restart with the old settings, so systemd reads the
// restored files first, also when a fix fails half way.
func TestCommandsRunAfterTheFilesAreBack(t *testing.T) {
	for _, fail := range []bool{false, true} {
		p := filepath.Join(t.TempDir(), "drop-in.conf")
		var calls []string
		undoing := false
		e := engine(t, "linux", &fakeExec{})
		e.Exec = func(name string, args ...string) ([]byte, error) {
			_, err := os.Stat(p)
			calls = append(calls, args[0]+map[bool]string{true: " with fix", false: " without fix"}[err == nil])
			if fail && args[0] == "restart" && !undoing {
				undoing = true
				return nil, os.ErrInvalid
			}
			return nil, nil
		}
		reload, restart := []string{"systemctl", "daemon-reload"}, []string{"systemctl", "restart", "ollama"}
		rec, err := e.Apply(core.Finding{ID: "x-01", Fix: &core.Fix{Changes: []core.Change{
			{Kind: core.WriteFile, Path: p, Content: "x"},
			{Kind: core.RunCommand, Args: reload, UndoArgs: reload},
			{Kind: core.RunCommand, Args: restart, UndoArgs: restart},
		}}})
		if (err != nil) != fail {
			t.Fatal(err)
		}
		if !fail {
			if err := e.Undo(rec); err != nil {
				t.Fatal(err)
			}
		}
		want := []string{"daemon-reload with fix", "restart with fix", "daemon-reload without fix", "restart without fix"}
		if !slices.Equal(calls, want) {
			t.Errorf("fail=%v: got %q", fail, calls)
		}
	}
}

func TestFailedRestartOnUndoIsReported(t *testing.T) {
	p := filepath.Join(t.TempDir(), "drop-in.conf")
	fe := &fakeExec{}
	e := engine(t, "linux", fe)
	rec := apply(t, e, core.Change{Kind: core.WriteFile, Path: p, Content: "x"},
		core.Change{Kind: core.RunCommand, Args: []string{"systemctl", "restart", "ollama"}, UndoArgs: []string{"systemctl", "restart", "ollama"}})
	fe.fail = "systemctl"
	if err := e.Undo(rec); err == nil || !strings.Contains(err.Error(), "every setting is back") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(p); err == nil || !rec.Undone {
		t.Error("the file is back, so the fix counts as undone")
	}
}

func TestUndoKeepsNewHistory(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".zsh_history")
	write(t, p, "ls\nexport A="+keyOne+"\n", 0o644)
	e := engine(t, "linux", &fakeExec{})
	redact := core.Change{Kind: core.RedactSecrets, Path: p}
	add := func(s string) {
		f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	first := apply(t, e, redact)
	add("export B=" + keyTwo + "\n")
	second := apply(t, e, redact)
	add("make\n")
	if runtime.GOOS != "windows" {
		if err := os.Chmod(p, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Both keys and every new line come back.
	if err := e.Undo(second); err != nil {
		t.Fatal(err)
	}
	add("pwd\n")
	if err := e.Undo(first); err != nil {
		t.Fatal(err)
	}
	if want := "ls\nexport A=" + keyOne + "\nexport B=" + keyTwo + "\nmake\npwd\n"; read(t, p) != want {
		t.Errorf("got %q", read(t, p))
	}
	if st, _ := os.Stat(p); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("undo made the file readable for others again: %o", st.Mode().Perm())
	}
}

func TestUndoNeverLosesAKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".zsh_history")
	write(t, p, "export A="+keyOne+"\n", 0o600)
	e := engine(t, "linux", &fakeExec{})
	redact := core.Change{Kind: core.RedactSecrets, Path: p}
	first := apply(t, e, redact)
	write(t, p, read(t, p)+"export B="+keyTwo+"\n", 0o600)
	second := apply(t, e, redact)
	if err := e.Undo(first); err == nil || !strings.Contains(err.Error(), second.ID) {
		t.Fatalf("the newer fix of the same file comes first: %v", err)
	}
	if !strings.Contains(read(t, first.Steps[0].Backup), keyOne) || !strings.Contains(read(t, second.Steps[0].Backup), keyTwo) {
		t.Error("a key was lost")
	}
	write(t, p, "trimmed by the shell\n", 0o600)
	if err := e.Undo(second); err == nil || !strings.Contains(err.Error(), second.Steps[0].Backup) {
		t.Errorf("the error must say where the earlier version is: %v", err)
	}
}

func TestUndoRefusesWhenTheSettingChangedSince(t *testing.T) {
	fe := &fakeExec{env: map[string]string{}}
	e := engine(t, "darwin", fe)
	set := func(v string) *Record {
		return apply(t, e, core.Change{Kind: core.SetUserEnv, Name: "OLLAMA_CONTEXT_LENGTH", Value: v})
	}
	first, second := set("16384"), set("8192")
	if err := e.Undo(first); err == nil {
		t.Fatal("the second fix came later, so it must be undone first")
	}
	for _, r := range []*Record{second, first} {
		if err := e.Undo(r); err != nil {
			t.Fatal(err)
		}
	}
	if v, set := fe.env["OLLAMA_CONTEXT_LENGTH"]; set {
		t.Errorf("left at %q, and it was not set before", v)
	}
	third := set("16384")
	fe.env["OLLAMA_CONTEXT_LENGTH"] = "32768"
	if err := e.Undo(third); err == nil || fe.env["OLLAMA_CONTEXT_LENGTH"] != "32768" {
		t.Errorf("undo must keep the user's own value: %v", err)
	}

	p := filepath.Join(t.TempDir(), "pins.json")
	write(t, p, `{"a": 1}`, 0o600)
	rec := apply(t, e, core.Change{Kind: core.SetJSON, Path: p, Keys: []string{"a"}, Value: "2"})
	write(t, p, `{"a": 3}`, 0o600)
	if err := e.Undo(rec); err == nil || read(t, p) != `{"a": 3}` {
		t.Errorf("undo must keep the later value: %v", err)
	}
}

func TestTwoFixesWithTheSameValue(t *testing.T) {
	fe := &fakeExec{env: map[string]string{}}
	e := engine(t, "darwin", fe)
	p := filepath.Join(t.TempDir(), "x.conf")
	for _, c := range []core.Change{{Kind: core.SetUserEnv, Name: "N", Value: "1"}, {Kind: core.WriteFile, Path: p, Content: "x"}} {
		first, second := apply(t, e, c), apply(t, e, c)
		if err := e.Undo(first); err == nil {
			t.Fatalf("%s: the older fix was undone while the newer one is in place", c.Kind)
		}
		for _, r := range []*Record{second, first} {
			if err := e.Undo(r); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := os.Stat(p); err == nil || len(fe.env) != 0 {
		t.Error("something is left after both were undone")
	}
}

func TestOldRecordsCanBeUndone(t *testing.T) {
	p := filepath.Join(t.TempDir(), "h")
	write(t, p, "export A="+keyOne+"\n", 0o600)
	e := engine(t, "linux", &fakeExec{})
	rec := apply(t, e, core.Change{Kind: core.RedactSecrets, Path: p})
	rec.Steps[0].WrittenSize = 0
	if err := e.Undo(rec); err != nil || !strings.Contains(read(t, p), keyOne) {
		t.Errorf("undo: %v", err)
	}
}

func TestListSaysWhenItCannotRead(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs permission bits and a normal user")
	}
	p := filepath.Join(t.TempDir(), "x")
	e := engine(t, "linux", &fakeExec{})
	rec := apply(t, e, core.Change{Kind: core.WriteFile, Path: p, Content: "x"})
	if err := os.Chmod(filepath.Join(rec.Dir, "manifest.json"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := e.List(); err == nil || !strings.Contains(err.Error(), "sudo") {
		t.Errorf("got %v, want advice to use sudo", err)
	}
}
