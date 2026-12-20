// Package fix applies the automatic fixes that checks describe, with a
// backup of everything it changes, and undoes them.
//
// Nothing here runs without the user's confirmation; the CLI shows each
// change first. Every change kind has an undo that CI exercises on Linux,
// macOS and Windows.
package fix

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
	"github.com/threeum-cloud/local-ai-doctor/internal/secrets"
	"github.com/threeum-cloud/local-ai-doctor/internal/state"
)

// RedactMarker replaces secrets in files.
const RedactMarker = "[removed by aidoctor]"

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
	Change doctor.Change `json:"change"`
	// Files: whether the file existed, its mode, and the backup copy.
	Existed bool   `json:"existed,omitempty"`
	Mode    uint32 `json:"mode,omitempty"`
	Backup  string `json:"backup,omitempty"`
	// Env: the previous value.
	PrevSet   bool   `json:"prev_set,omitempty"`
	PrevValue string `json:"prev_value,omitempty"`
	Note      string `json:"note,omitempty"`
}

// ErrNeedsAdmin is returned when a fix writes a file the user cannot write.
var ErrNeedsAdmin = errors.New("this fix needs administrator rights: run it again with sudo")

// Apply applies every change of f for finding, after backing up. If a
// change fails, the changes already made are undone.
func (e *Engine) Apply(finding doctor.Finding) (*Record, error) {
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
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	rec := &Record{ID: id, Finding: finding.Key(), Title: finding.Title, AppliedAt: now().UTC(), Dir: dir}
	for i, c := range f.Changes {
		step, err := e.apply(dir, i, c)
		if err != nil {
			_ = e.undoSteps(rec.Steps)
			_ = os.RemoveAll(dir)
			return nil, fmt.Errorf("%s: %w", c.Describe, err)
		}
		rec.Steps = append(rec.Steps, step)
		if err := state.WriteJSON(filepath.Join(dir, "manifest.json"), rec); err != nil {
			_ = e.undoSteps(rec.Steps)
			_ = os.RemoveAll(dir)
			return nil, err
		}
	}
	return rec, nil
}

func (e *Engine) apply(dir string, i int, c doctor.Change) (Step, error) {
	step := Step{Change: c}
	switch c.Kind {
	case doctor.WriteFile, doctor.RedactSecrets:
		old, err := os.ReadFile(c.Path)
		switch {
		case err == nil:
			step.Existed = true
			if st, err := os.Stat(c.Path); err == nil {
				step.Mode = uint32(st.Mode().Perm())
			}
			step.Backup = filepath.Join(dir, fmt.Sprintf("file-%d.bak", i))
			if err := os.WriteFile(step.Backup, old, 0o600); err != nil {
				return step, err
			}
		case errors.Is(err, os.ErrNotExist):
			if c.Kind == doctor.RedactSecrets {
				return step, err
			}
		case errors.Is(err, os.ErrPermission):
			return step, ErrNeedsAdmin
		default:
			return step, err
		}
		var content []byte
		mode := os.FileMode(c.Mode)
		if c.Kind == doctor.RedactSecrets {
			red, n := secrets.Redact(string(old), RedactMarker)
			if n == 0 {
				step.Note = "no secrets left to remove"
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
		if err := os.MkdirAll(filepath.Dir(c.Path), 0o755); err != nil {
			if errors.Is(err, os.ErrPermission) {
				return step, ErrNeedsAdmin
			}
			return step, err
		}
		if err := state.WriteFileAtomic(c.Path, content, mode); err != nil {
			if errors.Is(err, os.ErrPermission) {
				return step, ErrNeedsAdmin
			}
			return step, err
		}
	case doctor.SetUserEnv:
		prev, set, err := e.getUserEnv(c.Name)
		if err != nil {
			return step, err
		}
		step.PrevSet, step.PrevValue = set, prev
		if err := e.setUserEnv(c.Name, c.Value); err != nil {
			return step, err
		}
	case doctor.RunCommand:
		if len(c.Args) == 0 {
			return step, errors.New("empty command")
		}
		if out, err := e.Exec(c.Args[0], c.Args[1:]...); err != nil {
			return step, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
		}
	default:
		return step, fmt.Errorf("unknown change kind %q", c.Kind)
	}
	return step, nil
}

// Undo reverses one applied fix.
func (e *Engine) Undo(rec *Record) error {
	if rec.Undone {
		return errors.New("already undone")
	}
	if err := e.undoSteps(rec.Steps); err != nil {
		return err
	}
	rec.Undone = true
	return state.WriteJSON(filepath.Join(rec.Dir, "manifest.json"), rec)
}

func (e *Engine) undoSteps(steps []Step) error {
	var errs []error
	for i := len(steps) - 1; i >= 0; i-- {
		s := steps[i]
		c := s.Change
		switch c.Kind {
		case doctor.WriteFile, doctor.RedactSecrets:
			if s.Note == "no secrets left to remove" {
				continue
			}
			if !s.Existed {
				if err := os.Remove(c.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
					errs = append(errs, err)
				}
				continue
			}
			data, err := os.ReadFile(s.Backup)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if err := state.WriteFileAtomic(c.Path, data, os.FileMode(s.Mode)); err != nil {
				errs = append(errs, err)
			}
		case doctor.SetUserEnv:
			var err error
			if s.PrevSet {
				err = e.setUserEnv(c.Name, s.PrevValue)
			} else {
				err = e.unsetUserEnv(c.Name)
			}
			if err != nil {
				errs = append(errs, err)
			}
		case doctor.RunCommand:
			if len(c.UndoArgs) > 0 {
				if out, err := e.Exec(c.UndoArgs[0], c.UndoArgs[1:]...); err != nil {
					errs = append(errs, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out))))
				}
			}
		}
	}
	return errors.Join(errs...)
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
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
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
