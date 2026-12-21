package fix

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
)

type fakeExec struct {
	calls []string
	env   map[string]string
	fail  string
}

func (f *fakeExec) run(name string, args ...string) ([]byte, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	f.calls = append(f.calls, line)
	if f.fail != "" && strings.HasPrefix(line, f.fail) {
		return []byte("boom"), os.ErrInvalid
	}
	switch {
	case name == "launchctl" && args[0] == "getenv":
		return []byte(f.env[args[1]] + "\n"), nil
	case name == "launchctl" && args[0] == "setenv":
		f.env[args[1]] = args[2]
	case name == "launchctl" && args[0] == "unsetenv":
		delete(f.env, args[1])
	}
	return nil, nil
}

func engine(t *testing.T, osName string, fe *fakeExec) *Engine {
	return &Engine{BackupRoot: filepath.Join(t.TempDir(), "backups"), OS: osName, Exec: fe.run,
		Now: func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) }}
}

func TestWriteFileFixAndUndo(t *testing.T) {
	dir := t.TempDir()
	newFile := filepath.Join(dir, "ollama.service.d", "fineprint-host.conf")
	fe := &fakeExec{env: map[string]string{}}
	e := engine(t, "linux", fe)
	f := core.Finding{ID: "exposure-01", Subject: "ollama", Fix: &core.Fix{Changes: []core.Change{
		{Kind: core.WriteFile, Path: newFile, Content: "[Service]\n", Mode: 0o644},
		{Kind: core.RunCommand, Args: []string{"systemctl", "daemon-reload"}, UndoArgs: []string{"systemctl", "daemon-reload"}},
	}}}
	rec, err := e.Apply(f)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(newFile); string(b) != "[Service]\n" {
		t.Fatalf("content = %q", b)
	}
	recs, _ := e.List()
	if len(recs) != 1 || recs[0].ID != rec.ID {
		t.Fatalf("list = %+v", recs)
	}
	if err := e.Undo(recs[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(newFile); !os.IsNotExist(err) {
		t.Fatal("file created by the fix was not removed by undo")
	}
	if len(fe.calls) != 2 {
		t.Errorf("calls = %v", fe.calls)
	}
}

func TestRedactFixRestoresExactBytes(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".zsh_history")
	key := "ghp_" + strings.Repeat("aB3dE5fG7h", 4)[:36]
	orig := "ls\nexport GITHUB_TOKEN=" + key + "\ncd ~\n"
	os.WriteFile(p, []byte(orig), 0o600)
	e := engine(t, "linux", &fakeExec{env: map[string]string{}})
	_, err := e.Apply(core.Finding{ID: "secret-02", Subject: p, Fix: &core.Fix{Changes: []core.Change{{Kind: core.RedactSecrets, Path: p}}}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), key) || !strings.Contains(string(b), RedactMarker) {
		t.Fatalf("not redacted: %q", b)
	}
	if st, _ := os.Stat(p); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("mode changed to %o", st.Mode().Perm())
	}
	recs, _ := e.List()
	if err := e.Undo(recs[0]); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != orig {
		t.Fatalf("undo did not restore: %q", b)
	}
	if err := e.Undo(recs[0]); err == nil {
		t.Fatal("second undo should fail")
	}
}

func TestUserEnvRestoresPreviousValue(t *testing.T) {
	fe := &fakeExec{env: map[string]string{"OLLAMA_HOST": "0.0.0.0"}}
	e := engine(t, "darwin", fe)
	_, err := e.Apply(core.Finding{ID: "exposure-01", Fix: &core.Fix{Changes: []core.Change{{Kind: core.SetUserEnv, Name: "OLLAMA_HOST", Value: "127.0.0.1:11434"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if fe.env["OLLAMA_HOST"] != "127.0.0.1:11434" {
		t.Fatal("not set")
	}
	recs, _ := e.List()
	e.Undo(recs[0])
	if fe.env["OLLAMA_HOST"] != "0.0.0.0" {
		t.Fatalf("not restored: %q", fe.env["OLLAMA_HOST"])
	}
}

func TestFailedStepRollsBack(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.conf")
	fe := &fakeExec{env: map[string]string{}, fail: "systemctl restart"}
	e := engine(t, "linux", fe)
	_, err := e.Apply(core.Finding{ID: "exposure-01", Fix: &core.Fix{Changes: []core.Change{
		{Kind: core.WriteFile, Path: p, Content: "x"},
		{Kind: core.RunCommand, Args: []string{"systemctl", "restart", "ollama"}},
	}}})
	if err == nil {
		t.Fatal("expected failure")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("first change was not rolled back")
	}
	if recs, _ := e.List(); len(recs) != 0 {
		t.Fatal("failed fix left a record")
	}
}

func TestParseRegQuery(t *testing.T) {
	out := "\r\nHKEY_CURRENT_USER\\Environment\r\n    OLLAMA_HOST    REG_SZ    0.0.0.0:11434\r\n\r\n"
	v, ok, _ := parseRegQuery(out, "OLLAMA_HOST")
	if !ok || v != "0.0.0.0:11434" {
		t.Fatalf("%q %v", v, ok)
	}
}

func writeFix(p, content string) core.Finding {
	return core.Finding{ID: "exposure-01", Fix: &core.Fix{Changes: []core.Change{{Kind: core.WriteFile, Path: p, Content: content, Mode: 0o644}}}}
}

func TestUndoRefusesToLoseLaterEdits(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.conf")
	os.WriteFile(p, []byte("old\n"), 0o644)
	e := engine(t, "linux", &fakeExec{env: map[string]string{}})
	rec, err := e.Apply(writeFix(p, "new\n"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(p, []byte("new\nmine\n"), 0o644)
	if err := e.Undo(rec); err == nil || !strings.Contains(err.Error(), "edited after the fix") {
		t.Fatalf("err = %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new\nmine\n" {
		t.Fatalf("edit lost: %q", b)
	}
	os.WriteFile(p, []byte("new\n"), 0o644)
	if err := e.Undo(rec); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "old\n" {
		t.Fatalf("not restored: %q", b)
	}
}

func TestUndoRefusesDamagedBackup(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.conf")
	os.WriteFile(p, []byte("old\n"), 0o644)
	e := engine(t, "linux", &fakeExec{env: map[string]string{}})
	rec, err := e.Apply(writeFix(p, "new\n"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(rec.Steps[0].Backup, []byte("ol"), 0o600)
	if err := e.Undo(rec); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("err = %v", err)
	}
}

func TestLinksAreNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	key := "ghp_" + strings.Repeat("aB3dE5fG7h", 4)[:36]
	orig := "export T=" + key + "\n"
	os.WriteFile(real, []byte(orig), 0o600)
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symbolic links here")
	}
	e := engine(t, "linux", &fakeExec{env: map[string]string{}})
	if _, err := e.Apply(writeFix(link, "x")); err == nil {
		t.Fatal("wrote through a link")
	}
	// A linked history file is redacted where it really is.
	rec, err := e.Apply(core.Finding{ID: "secret-02", Fix: &core.Fix{Changes: []core.Change{{Kind: core.RedactSecrets, Path: link}}}})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(real); strings.Contains(string(b), key) {
		t.Fatal("key still in the real file")
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link was replaced by a file")
	}
	if err := e.Undo(rec); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(real); string(b) != orig {
		t.Fatalf("not restored: %q", b)
	}
}

func TestPreview(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.conf")
	c := core.Change{Kind: core.WriteFile, Path: p, Content: "[Service]\nA=2\nend\n"}
	if got := strings.Join(Preview(c), "|"); got != "+ [Service]|+ A=2|+ end" {
		t.Errorf("new file: %q", got)
	}
	os.WriteFile(p, []byte("[Service]\nA=1\nend\n"), 0o644)
	if got := strings.Join(Preview(c), "|"); got != "- A=1|+ A=2" {
		t.Errorf("changed file: %q", got)
	}
}
