// Package state manages Fineprint's own files: consent, MCP pins, the
// advisory cache, reports and fix backups. Fineprint writes nowhere else
// unless the user confirms a fix.
package state

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// Dir returns the state folder: $FINEPRINT_STATE_DIR, else
// $XDG_STATE_HOME/fineprint, else ~/.local/state/fineprint on Linux and
// macOS, and %LOCALAPPDATA%\fineprint on Windows. When run with sudo, the
// invoking user's folder is used so backups stay with them.
func Dir(getenv func(string) string, home string) string {
	if d := getenv("FINEPRINT_STATE_DIR"); d != "" {
		return d
	}
	if runtime.GOOS == "windows" {
		if d := getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "fineprint")
		}
		return filepath.Join(home, "AppData", "Local", "fineprint")
	}
	if h := Home(getenv, home); h != home {
		home = h
	} else if d := getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "fineprint")
	}
	return filepath.Join(home, ".local", "state", "fineprint")
}

// Home returns the home folder of the person using Fineprint. With sudo that
// is the person who typed the command, not root.
func Home(getenv func(string) string, home string) string {
	if u := getenv("SUDO_USER"); u != "" && os.Geteuid() == 0 {
		if h := sudoHome(u); h != "" {
			return h
		}
	}
	return home
}

func sudoHome(user string) string {
	for _, base := range []string{"/home", "/Users"} {
		p := filepath.Join(base, user)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return p
		}
	}
	return ""
}

// ReadJSON decodes path into v. A missing file leaves v unchanged and
// returns nil.
func ReadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// WriteJSON writes v atomically with owner-only permissions.
func WriteJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, append(data, '\n'), 0o600)
}

// MkdirAll creates a folder and its missing parents. With sudo, each belongs
// to the owner of the folder it is in.
func MkdirAll(path string, mode os.FileMode) error {
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		return nil
	}
	parent := filepath.Dir(path)
	if parent != path {
		if err := MkdirAll(parent, mode); err != nil {
			return err
		}
	}
	if err := os.Mkdir(path, mode); err != nil {
		if errors.Is(err, os.ErrExist) {
			if st, e := os.Stat(path); e == nil && st.IsDir() {
				return nil // another process was first
			}
		}
		return err
	}
	return chownLike(path, parent)
}

// WriteFileAtomic writes to a temporary file in the same folder and
// renames it over path. The owner stays the same, also with sudo.
func WriteFileAtomic(path string, data []byte, mode os.FileMode) error {
	if err := MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil && runtime.GOOS != "windows" {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := chownLike(name, ownerModel(path)); err != nil {
		return err
	}
	return os.Rename(name, path)
}
