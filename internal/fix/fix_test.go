package fix

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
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
	newFile := filepath.Join(dir, "ollama.service.d", "aidoctor-host.conf")
	fe := &fakeExec{env: map[string]string{}}
	e := engine(t, "linux", fe)
	f := doctor.Finding{ID: "exposure-01", Subject: "ollama", Fix: &doctor.Fix{Changes: []doctor.Change{
		{Kind: doctor.WriteFile, Path: newFile, Content: "[Service]\n", Mode: 0o644},
		{Kind: doctor.RunCommand, Args: []string{"systemctl", "daemon-reload"}, UndoArgs: []string{"systemctl", "daemon-reload"}},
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
	_, err := e.Apply(doctor.Finding{ID: "secret-02", Subject: p, Fix: &doctor.Fix{Changes: []doctor.Change{{Kind: doctor.RedactSecrets, Path: p}}}})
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
	_, err := e.Apply(doctor.Finding{ID: "exposure-01", Fix: &doctor.Fix{Changes: []doctor.Change{{Kind: doctor.SetUserEnv, Name: "OLLAMA_HOST", Value: "127.0.0.1:11434"}}}})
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
	_, err := e.Apply(doctor.Finding{ID: "exposure-01", Fix: &doctor.Fix{Changes: []doctor.Change{
		{Kind: doctor.WriteFile, Path: p, Content: "x"},
		{Kind: doctor.RunCommand, Args: []string{"systemctl", "restart", "ollama"}},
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
