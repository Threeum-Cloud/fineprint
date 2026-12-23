// Package fix applies the automatic fixes that checks describe, with a
// backup of everything it changes, and undoes them.
//
// Nothing here runs without the user's confirmation; the CLI shows each
// change first. Every change kind has an undo that CI exercises on Linux,
// macOS and Windows.
package fix

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/sanitize"
	"github.com/threeum-cloud/fineprint/internal/secrets"
	"github.com/threeum-cloud/fineprint/internal/state"
)

// RedactMarker replaces secrets in files.
const RedactMarker = "[removed by fineprint]"

const noSecretsLeft = "no secrets left to remove"

// Exec runs a command and returns its combined output. Tests replace it.
type Exec func(name string, args ...string) ([]byte, error)

// RealExec runs commands for real.
func RealExec(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}

// Engine applies and undoes fixes.
type Engine struct {
	BackupRoot string // <state>/backups
	OS         string
	Exec       Exec
	Now        func() time.Time
	// Progress is told about steps that can take a while, such as reading
	// a large model file. It may be nil.
	Progress func(string)
	// Chmod changes the permissions of a file. If it is nil, os.Chmod does.
	// The demo replaces it on Windows, where files do not have them.
	Chmod func(string, os.FileMode) error
}

func (e *Engine) chmod(path string, mode os.FileMode) error {
	if e.Chmod != nil {
		return e.Chmod(path, mode)
	}
	return os.Chmod(path, mode)
}

func (e *Engine) progress(s string) {
	if e.Progress != nil {
		e.Progress(s)
	}
}

// Record is the manifest of one applied fix, stored next to its backups.
type Record struct {
	ID        string    `json:"id"`
	Finding   string    `json:"finding"`
	Title     string    `json:"title"`
	AppliedAt time.Time `json:"applied_at"`
	Steps     []Step    `json:"steps"`
	Undone    bool      `json:"undone"`
	Dir       string    `json:"-"`
}

// Step records what one change did and how to reverse it.
type Step struct {
	Change core.Change `json:"change"`
	// Files: whether the file existed, its mode, and the backup copy.
	Existed bool   `json:"existed,omitempty"`
	Mode    uint32 `json:"mode,omitempty"`
	Backup  string `json:"backup,omitempty"`
	// BackupSHA256 and WrittenSHA256 are the hashes of the backup and of what
	// the fix wrote, so undo can tell whether either changed since.
	BackupSHA256  string `json:"backup_sha256,omitempty"`
	WrittenSHA256 string `json:"written_sha256,omitempty"`
	// WrittenSize is how long the redacted text was. A shell adds new
	// commands after it, and undo keeps them.
	WrittenSize int `json:"written_size,omitempty"`
	// Target is the real file when Change.Path is a link to it.
	Target string `json:"target,omitempty"`
	// DateBefore and DateAfter are the file's dates (Unix nanoseconds) around
	// a hard link, which gives the file the date of the other name.
	DateBefore int64 `json:"date_before,omitempty"`
	DateAfter  int64 `json:"date_after,omitempty"`
	// Env: the previous value.
	PrevSet   bool   `json:"prev_set,omitempty"`
	PrevValue string `json:"prev_value,omitempty"`
	Note      string `json:"note,omitempty"`
	// Skipped means the step changed nothing; Note says why.
	Skipped bool `json:"skipped,omitempty"`
}

// HoldsKeys reports whether the backup contains the API keys that the fix
// removed.
func (r *Record) HoldsKeys() bool {
	for _, s := range r.Steps {
		if s.Change.Kind == core.RedactSecrets && s.Backup != "" {
			return true
		}
	}
	return false
}

// path is the file the step changed.
func (s Step) path() string {
	if s.Target != "" {
		return s.Target
	}
	return s.Change.Path
}

// ErrNeedsAdmin is returned when a fix writes a file the user cannot write.
var ErrNeedsAdmin = errors.New("this fix needs administrator rights: run it again with sudo")

// Apply applies every change of f for finding, after backing up. If a
// change fails, the changes already made are undone.
func (e *Engine) Apply(finding core.Finding) (*Record, error) {
	f := finding.Fix
	if !f.Automatic() {
		return nil, errors.New("this finding has no automatic fix")
	}
	now := time.Now
	if e.Now != nil {
		now = e.Now
	}
	id := now().UTC().Format("20060102T150405Z") + "-" + slug(finding.Key())
	dir := filepath.Join(e.BackupRoot, id)
	for n := 2; ; n++ { // the same fix can be applied twice in one second
		if _, err := os.Stat(dir); err != nil {
			break
		}
		dir = filepath.Join(e.BackupRoot, fmt.Sprintf("%s-%d", id, n))
	}
	id = filepath.Base(dir)
	if err := state.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	rec := &Record{ID: id, Finding: finding.Key(), Title: finding.Title, AppliedAt: now().UTC(), Dir: dir}
	for i, c := range f.Changes {
		step, err := e.apply(dir, i, c)
		if err != nil {
			if c.Kind == core.RunCommand {
				// A restart that failed can leave the service stopped, so
				// it is started again with the old files.
				rec.Steps = append(rec.Steps, step)
			}
			return nil, e.rollBack(rec, fmt.Errorf("%s: %w", c.Describe, err))
		}
		rec.Steps = append(rec.Steps, step)
		if err := state.WriteJSON(filepath.Join(dir, "manifest.json"), rec); err != nil {
			return nil, e.rollBack(rec, err)
		}
	}
	var why []string
	for _, s := range rec.Steps {
		if !s.Skipped {
			return rec, nil
		}
		why = append(why, s.Note)
	}
	_ = os.RemoveAll(dir)
	return nil, fmt.Errorf("nothing was changed: %s", why[0])
}

// rollBack undoes a fix that failed half way. The backup is deleted only when
// every file is back.
func (e *Engine) rollBack(rec *Record, why error) error {
	if err := e.undoFiles(rec.Steps); err != nil {
		_ = state.WriteJSON(filepath.Join(rec.Dir, "manifest.json"), rec)
		return fmt.Errorf("%w; and the earlier changes could not all be put back (%w). Try `fineprint undo %s`", why, err, rec.ID)
	}
	_ = os.RemoveAll(rec.Dir)
	if err := e.undoCommands(rec.Steps); err != nil {
		return fmt.Errorf("%w; every file is back, but this did not work: %w", why, err)
	}
	return why
}

func (e *Engine) apply(dir string, i int, c core.Change) (Step, error) {
	step := Step{Change: c}
	switch c.Kind {
	case core.WriteFile, core.RedactSecrets:
		if err := step.resolve(); err != nil {
			return step, err
		}
		old, err := os.ReadFile(step.path())
		switch {
		case err == nil:
			step.Existed = true
			if st, err := os.Stat(step.path()); err == nil {
				step.Mode = uint32(st.Mode().Perm())
			}
			step.Backup = filepath.Join(dir, fmt.Sprintf("file-%d.bak", i))
			step.BackupSHA256 = sum(old)
			if err := state.WriteFileAtomic(step.Backup, old, 0o600); err != nil {
				return step, err
			}
		case errors.Is(err, os.ErrNotExist):
			if c.Kind == core.RedactSecrets {
				return step, err
			}
		case errors.Is(err, os.ErrPermission):
			return step, ErrNeedsAdmin
		default:
			return step, err
		}
		var content []byte
		mode := os.FileMode(c.Mode)
		if c.Kind == core.RedactSecrets {
			red, n := secrets.Redact(string(old), RedactMarker)
			if n == 0 {
				step.Note = noSecretsLeft
				return step, nil
			}
			content, mode = []byte(red), os.FileMode(step.Mode)
			step.Note = fmt.Sprintf("removed %d %s", n, map[bool]string{true: "secret", false: "secrets"}[n == 1])
		} else {
			content = []byte(c.Content)
		}
		if mode == 0 {
			mode = 0o644
		}
		if err := state.MkdirAll(filepath.Dir(step.path()), 0o755); err != nil {
			return step, adminOr(err)
		}
		if err := state.WriteFileAtomic(step.path(), content, mode); err != nil {
			return step, adminOr(err)
		}
		step.WrittenSHA256, step.WrittenSize = sum(content), len(content)
	case core.SetUserEnv:
		prev, set, err := e.getUserEnv(c.Name)
		if err != nil {
			return step, err
		}
		step.PrevSet, step.PrevValue = set, prev
		if err := e.setUserEnv(c.Name, c.Value); err != nil {
			return step, err
		}
	case core.RunCommand:
		if len(c.Args) == 0 {
			return step, errors.New("empty command")
		}
		if out, err := e.Exec(c.Args[0], c.Args[1:]...); err != nil {
			return step, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
		}
	case core.SetMode:
		if err := step.resolve(); err != nil {
			return step, err
		}
		st, err := os.Stat(step.path())
		if err != nil {
			return step, err
		}
		step.Existed, step.Mode = true, uint32(st.Mode().Perm())
		if err := e.chmod(step.path(), os.FileMode(c.Mode)); err != nil {
			return step, adminOr(err)
		}
	case core.ShareFile:
		if err := e.share(&step); err != nil {
			return step, err
		}
	case core.SetJSON:
		prev, existed, err := setJSON(c.Path, c.Keys, c.Value)
		if err != nil {
			return step, err
		}
		step.PrevSet, step.PrevValue = existed, prev
	default:
		return step, fmt.Errorf("unknown change kind %q", c.Kind)
	}
	return step, nil
}

// resolve checks that the file to change is an ordinary file. A fix never
// writes its own content through a link, which could lead anywhere. History
// files are often links into a dotfiles folder, so there the real file is
// changed and the link is kept.
func (s *Step) resolve() error {
	st, err := os.Lstat(s.Change.Path)
	if err != nil {
		return nil // missing or unreadable: reported when it is read
	}
	if st.Mode()&os.ModeSymlink != 0 && (s.Change.Kind == core.RedactSecrets || s.Change.Kind == core.SetMode) {
		real, err := filepath.EvalSymlinks(s.Change.Path)
		if err != nil {
			return err
		}
		s.Target = real
		if st, err = os.Lstat(real); err != nil {
			return err
		}
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("%s is not an ordinary file, so Fineprint will not change it", s.Change.Path)
	}
	return nil
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// checkUndo refuses an undo that would lose later edits or restore a damaged
// backup.
func (e *Engine) checkUndo(steps []Step) error {
	for _, s := range steps {
		if s.Skipped || s.Note == noSecretsLeft {
			continue
		}
		if s.BackupSHA256 != "" {
			data, err := os.ReadFile(s.Backup)
			if err != nil {
				return err
			}
			if sum(data) != s.BackupSHA256 {
				return fmt.Errorf("the backup %s is damaged, so nothing was restored", s.Backup)
			}
		}
		changed := fmt.Errorf("%s was changed after the fix, so nothing was undone; if a newer fix changed it, undo that one first", s.path()+s.Change.Name)
		switch s.Change.Kind {
		case core.RedactSecrets:
			if _, err := s.unredacted(); err != nil {
				return err
			}
		case core.SetUserEnv:
			v, set, err := e.getUserEnv(s.Change.Name)
			if err != nil {
				return err
			}
			back := set == s.PrevSet && v == s.PrevValue
			if set && v != s.Change.Value && !back { // macOS forgets it at a restart
				return changed
			}
		case core.SetJSON:
			v, set, err := getJSON(s.Change.Path, s.Change.Keys)
			if err != nil {
				return err
			}
			fixed := set == (s.Change.Value != "") && (!set || sameJSON(v, s.Change.Value))
			if back := set == s.PrevSet && v == s.PrevValue; !fixed && !back {
				return changed
			}
		case core.SetMode:
			st, err := os.Stat(s.path())
			if err != nil || runtime.GOOS == "windows" {
				continue
			}
			if m := uint32(st.Mode().Perm()); m != s.Change.Mode && m != s.Mode {
				return changed
			}
		}
		if s.Change.Kind == core.WriteFile && s.WrittenSHA256 != "" {
			data, err := os.ReadFile(s.path())
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if sum(data) != s.WrittenSHA256 {
				where := "delete it yourself if you no longer need it"
				if s.Existed {
					where = "the earlier version is in " + s.Backup
				}
				return fmt.Errorf("%s was edited after the fix, so nothing was undone; %s", s.path(), where)
			}
		}
	}
	return nil
}

// unredacted returns the current file with the removed keys put back.
// Commands the shell added since the fix are kept. A nil result means that the
// user deleted the file, and it stays deleted.
func (s Step) unredacted() ([]byte, error) {
	now, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, adminOr(err)
	}
	old, err := os.ReadFile(s.Backup)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(now, old) {
		return now, nil // already back
	}
	size := s.WrittenSize
	if size == 0 {
		size = len(now) // a record from before the size was kept
	}
	if len(now) < size || sum(now[:size]) != s.WrittenSHA256 {
		return nil, fmt.Errorf("%s was rewritten after the fix, so nothing was undone, because newer lines would be lost; if a newer fix changed it, undo that one first. The earlier version is in %s", s.path(), s.Backup)
	}
	return append(old, now[size:]...), nil
}

// Preview returns the lines a WriteFile change adds and removes, for display
// before the user confirms. Other changes return nothing.
func Preview(c core.Change) []string {
	if c.Kind != core.WriteFile {
		return nil
	}
	split := func(s string) []string {
		if s = strings.TrimSuffix(s, "\n"); s == "" {
			return nil
		}
		return strings.Split(s, "\n")
	}
	old, _ := os.ReadFile(c.Path)
	was, now := split(string(old)), split(c.Content)
	for len(was) > 0 && len(now) > 0 && was[0] == now[0] {
		was, now = was[1:], now[1:]
	}
	for len(was) > 0 && len(now) > 0 && was[len(was)-1] == now[len(now)-1] {
		was, now = was[:len(was)-1], now[:len(now)-1]
	}
	var out []string
	for _, l := range was {
		out = append(out, "- "+sanitize.Line(l))
	}
	for _, l := range now {
		out = append(out, "+ "+sanitize.Line(l))
	}
	return out
}

// newerFirst refuses an undo while a newer fix of the same setting is in
// place: the setting would stay, and undoing the newer one later would bring
// this fix back.
func (e *Engine) newerFirst(rec *Record) error {
	all, err := e.List()
	if err != nil {
		return err
	}
	mine := map[string]bool{}
	for _, s := range rec.Steps {
		mine[s.target()] = true
	}
	for _, r := range all { // newest first
		if r.ID == rec.ID {
			break
		}
		if r.Undone {
			continue
		}
		for _, s := range r.Steps {
			if !s.Skipped && s.Change.Kind != core.RunCommand && mine[s.target()] {
				return fmt.Errorf("a newer fix changed the same thing. Undo that one first: `fineprint undo %s`", r.ID)
			}
		}
	}
	return nil
}

// target names what a step changed.
func (s Step) target() string {
	return strings.Join(append([]string{string(s.Change.Kind), s.path(), s.Change.Name}, s.Change.Keys...), "\x00")
}

// Undo reverses one applied fix.
func (e *Engine) Undo(rec *Record) error {
	if rec.Undone {
		return errors.New("already undone")
	}
	if err := e.newerFirst(rec); err != nil {
		return err
	}
	if err := e.checkUndo(rec.Steps); err != nil {
		return err
	}
	if err := e.undoFiles(rec.Steps); err != nil {
		return err
	}
	restart := e.undoCommands(rec.Steps)
	rec.Undone = true
	for i, st := range rec.Steps {
		// The file has its keys back, so a second copy of them is only a
		// risk.
		if st.Change.Kind == core.RedactSecrets && st.Backup != "" {
			if err := os.Remove(st.Backup); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("undone, but the copy with the old keys could not be deleted (%s): %w", st.Backup, err)
			}
			rec.Steps[i].Backup, rec.Steps[i].BackupSHA256 = "", ""
		}
	}
	if err := state.WriteJSON(filepath.Join(rec.Dir, "manifest.json"), rec); err != nil {
		return err
	}
	if restart != nil {
		return fmt.Errorf("every setting is back, but this did not work: %w", restart)
	}
	return nil
}

// undoCommands runs the undo command of each command, in the order of the fix:
// systemd must read the restored files before it restarts the service.
func (e *Engine) undoCommands(steps []Step) error {
	var errs []error
	for _, s := range steps {
		if u := s.Change.UndoArgs; s.Change.Kind == core.RunCommand && len(u) > 0 {
			if out, err := e.Exec(u[0], u[1:]...); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w: %s", strings.Join(u, " "), err, strings.TrimSpace(string(out))))
			}
		}
	}
	return errors.Join(errs...)
}

// undoFiles puts back everything except commands, the last change first.
func (e *Engine) undoFiles(steps []Step) error {
	var errs []error
	for i := len(steps) - 1; i >= 0; i-- {
		s := steps[i]
		c := s.Change
		if s.Skipped {
			continue
		}
		switch c.Kind {
		case core.SetMode:
			if err := e.chmod(s.path(), os.FileMode(s.Mode)); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		case core.ShareFile:
			if err := e.unshare(s); err != nil {
				errs = append(errs, err)
			}
		case core.SetJSON:
			if v, set, err := getJSON(c.Path, c.Keys); err == nil && set == s.PrevSet && v == s.PrevValue {
				continue
			}
			if _, _, err := setJSON(c.Path, c.Keys, s.PrevValue); err != nil {
				errs = append(errs, err)
			}
		case core.RedactSecrets:
			if s.Note == noSecretsLeft {
				continue
			}
			data, err := s.unredacted()
			if err == nil && data != nil {
				mode := os.FileMode(s.Mode)
				if st, err := os.Stat(s.path()); err == nil {
					mode = st.Mode().Perm() // another fix may have made it private
				}
				err = state.WriteFileAtomic(s.path(), data, mode)
			}
			if err != nil {
				errs = append(errs, err)
			}
		case core.WriteFile:
			if !s.Existed {
				if err := os.Remove(s.path()); err != nil && !errors.Is(err, os.ErrNotExist) {
					errs = append(errs, err)
				}
				continue
			}
			data, err := os.ReadFile(s.Backup)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if err := state.WriteFileAtomic(s.path(), data, os.FileMode(s.Mode)); err != nil {
				errs = append(errs, err)
			}
		case core.SetUserEnv:
			var err error
			if s.PrevSet {
				err = e.setUserEnv(c.Name, s.PrevValue)
			} else {
				err = e.unsetUserEnv(c.Name)
			}
			if err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// Forget deletes the backup of one fix. It cannot be undone afterwards. It is
// how the user gets rid of keys that a backup still holds.
func (e *Engine) Forget(rec *Record) error {
	rel, err := filepath.Rel(e.BackupRoot, rec.Dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("%s is not a Fineprint backup", rec.Dir)
	}
	return os.RemoveAll(rec.Dir)
}

// List returns applied fixes, newest first.
func (e *Engine) List() ([]*Record, error) {
	entries, err := os.ReadDir(e.BackupRoot)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Record
	for _, d := range entries {
		if !d.IsDir() {
			continue
		}
		dir := filepath.Join(e.BackupRoot, d.Name())
		var rec Record
		data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if errors.Is(err, os.ErrPermission) {
			return nil, fmt.Errorf("the backup %s belongs to another user of this computer; run this command with sudo", d.Name())
		}
		if err != nil || json.Unmarshal(data, &rec) != nil {
			continue
		}
		rec.Dir = dir
		for i := range rec.Steps {
			if rec.Steps[i].Backup != "" && !filepath.IsAbs(rec.Steps[i].Backup) {
				rec.Steps[i].Backup = filepath.Join(dir, rec.Steps[i].Backup)
			}
		}
		out = append(out, &rec)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].AppliedAt.Equal(out[j].AppliedAt) {
			return out[i].AppliedAt.After(out[j].AppliedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// ----- per-user environment variables -----

func (e *Engine) getUserEnv(name string) (string, bool, error) {
	switch e.OS {
	case "darwin":
		out, err := e.Exec("launchctl", "getenv", name)
		v := strings.TrimSpace(string(out))
		if err != nil || v == "" {
			return "", false, nil
		}
		return v, true, nil
	case "windows":
		out, err := e.Exec("reg", "query", `HKCU\Environment`, "/v", name)
		if err != nil {
			return "", false, nil // not set
		}
		return parseRegQuery(string(out), name)
	}
	return "", false, fmt.Errorf("user environment variables are not supported on %s", e.OS)
}

func (e *Engine) setUserEnv(name, value string) error {
	var out []byte
	var err error
	switch e.OS {
	case "darwin":
		out, err = e.Exec("launchctl", "setenv", name, value)
	case "windows":
		out, err = e.Exec("setx", name, value)
	default:
		return fmt.Errorf("user environment variables are not supported on %s", e.OS)
	}
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (e *Engine) unsetUserEnv(name string) error {
	var out []byte
	var err error
	switch e.OS {
	case "darwin":
		out, err = e.Exec("launchctl", "unsetenv", name)
	case "windows":
		out, err = e.Exec("reg", "delete", `HKCU\Environment`, "/v", name, "/f")
	default:
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// parseRegQuery reads "    NAME    REG_SZ    value" from `reg query`.
func parseRegQuery(out, name string) (string, bool, error) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) >= 3 && strings.EqualFold(f[0], name) && strings.HasPrefix(f[1], "REG_") {
			idx := strings.Index(line, f[1]) + len(f[1])
			return strings.TrimSpace(line[idx:]), true, nil
		}
	}
	return "", false, nil
}

var reSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	s = reSlug.ReplaceAllString(strings.ToLower(s), "-")
	s = strings.Trim(s, "-")
	if len(s) > 40 {
		s = s[:40]
	}
	return s
}
