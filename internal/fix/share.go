package fix

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/threeum-cloud/fineprint/internal/checks"
	"github.com/threeum-cloud/fineprint/internal/state"
)

// clone is cloneFile. Tests replace it to reach the hard link path.
var clone = cloneFile

// share stores the file at step.Change.Path together with the identical file
// at step.Change.From. It never trusts the quick comparison a check made: it
// reads both files in full first. The new file is prepared next to the old
// one and renamed over it, so the path always holds a complete model.
func (e *Engine) share(step *Step) error {
	from, err := filepath.EvalSymlinks(step.Change.From)
	if err != nil {
		return err
	}
	to, err := filepath.EvalSymlinks(step.Change.Path)
	if err != nil {
		return err
	}
	a, err := os.Stat(from)
	if err != nil {
		return err
	}
	b, err := os.Stat(to)
	if err != nil {
		return err
	}
	if !a.Mode().IsRegular() || !b.Mode().IsRegular() {
		return fmt.Errorf("%s is not an ordinary file, so Fineprint will not change it", to)
	}
	step.Target, step.Existed, step.Mode = to, true, uint32(b.Mode().Perm())
	skip := func(why string) error { step.Skipped, step.Note = true, why; return nil }
	if os.SameFile(a, b) {
		return skip("already stored once")
	}
	if a.Size() != b.Size() {
		return skip("the two files are different, so both were kept")
	}
	e.progress("Comparing " + filepath.Base(to) + " in full")
	sa, err := hashFile(from)
	if err != nil {
		return err
	}
	sb, err := hashFile(to)
	if err != nil {
		return err
	}
	if sa != sb {
		return skip("the two files are different, so both were kept")
	}
	tmp, err := tempName(to)
	if err != nil {
		return adminOr(err)
	}
	defer os.Remove(tmp)
	cloned := clone(from, tmp) == nil
	if !cloned {
		_ = os.Remove(tmp)
		// A hard link gives both names one owner and one set of
		// permissions, so it is used only when they already agree.
		if !sameAccess(a, b) {
			return skip("this disk can only share files with the same owner and permissions, so both were kept")
		}
		if err := os.Link(from, tmp); err != nil {
			if errors.Is(err, os.ErrPermission) {
				return ErrNeedsAdmin
			}
			if errors.Is(err, syscall.EXDEV) {
				return skip("the files are on different disks, so both were kept")
			}
			return skip("this disk cannot share files, so both were kept")
		}
	} else if err := matchFile(tmp, b); err != nil {
		return err
	}
	if err := os.Rename(tmp, to); err != nil {
		return adminOr(err)
	}
	step.Note = "stored once"
	if !cloned {
		// Two names for one file have one date. Keep this one's for undo.
		step.DateBefore, step.DateAfter = b.ModTime().UnixNano(), a.ModTime().UnixNano()
	}
	if cloned {
		return e.rememberShared(to, true)
	}
	return nil
}

// unshare gives the file its own storage again.
func (e *Engine) unshare(s Step) error {
	st, err := os.Stat(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return nil // the user removed the model since
	}
	if err != nil {
		return err
	}
	e.progress("Copying " + filepath.Base(s.path()))
	tmp, err := tempName(s.path())
	if err != nil {
		return adminOr(err)
	}
	defer os.Remove(tmp)
	if err := copyFile(s.path(), tmp); err != nil {
		return err
	}
	if err := matchFile(tmp, st); err != nil {
		return err
	}
	if s.DateBefore != 0 && st.ModTime().UnixNano() == s.DateAfter {
		date := time.Unix(0, s.DateBefore)
		if err := os.Chtimes(tmp, date, date); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, s.path()); err != nil {
		return adminOr(err)
	}
	return e.rememberShared(s.path(), false)
}

// rememberShared adds a file to, or removes it from, the list the disk check
// reads.
func (e *Engine) rememberShared(path string, on bool) error {
	list := checks.SharedPath(filepath.Dir(e.BackupRoot))
	var all, keep []checks.SharedFile
	if err := state.ReadJSON(list, &all); err != nil {
		all = nil
	}
	for _, f := range all {
		if f.Path != path {
			keep = append(keep, f)
		}
	}
	if on {
		st, err := os.Stat(path)
		if err != nil {
			return err
		}
		keep = append(keep, checks.SharedFile{Path: path, Size: st.Size(), Modified: st.ModTime().UnixNano()})
	}
	return state.WriteJSON(list, keep)
}

// matchFile gives tmp the permissions, times and owner of the file it will
// replace.
func matchFile(tmp string, like os.FileInfo) error {
	keepOwner(tmp, like)
	if err := os.Chmod(tmp, like.Mode().Perm()); err != nil {
		return err
	}
	return os.Chtimes(tmp, like.ModTime(), like.ModTime())
}

func tempName(beside string) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(beside), ".fineprint-*")
	if err != nil {
		return "", err
	}
	name := f.Name()
	_ = f.Close()
	return name, os.Remove(name) // cloning and linking need a free name
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func adminOr(err error) error {
	if errors.Is(err, os.ErrPermission) {
		return ErrNeedsAdmin
	}
	return err
}
