//go:build unix

package fix

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/state"
)

// With sudo, everything in the user's folder must stay the user's.
func TestSudoKeepsTheOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	const user = 1234
	home := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	history := filepath.Join(home, ".zsh_history")
	write(t, history, "export A="+keyOne+"\n", 0o600)
	for _, p := range []string{home, history} {
		if err := os.Chown(p, user, user); err != nil {
			t.Fatal(err)
		}
	}
	stateDir := state.Dir(func(string) string { return "" }, home)
	e := engine(t, "linux", &fakeExec{})
	e.BackupRoot = filepath.Join(stateDir, "backups")
	mine := func(when string) {
		t.Helper()
		err := filepath.WalkDir(home, func(p string, _ fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			st, err := os.Lstat(p)
			if err != nil {
				return err
			}
			if s := st.Sys().(*syscall.Stat_t); s.Uid != user || s.Gid != user {
				t.Errorf("%s: %s belongs to %d:%d", when, p, s.Uid, s.Gid)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	redacted := apply(t, e, core.Change{Kind: core.RedactSecrets, Path: history})
	unit := apply(t, e, core.Change{Kind: core.WriteFile, Path: filepath.Join(home, ".config", "systemd", "user", "ollama.service.d", "x.conf"), Content: "x"})
	mine("after the fix")
	for _, r := range []*Record{unit, redacted} {
		if err := e.Undo(r); err != nil {
			t.Fatal(err)
		}
	}
	mine("after undo")
}
