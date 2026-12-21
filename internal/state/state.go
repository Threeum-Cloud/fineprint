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
	if u := getenv("SUDO_USER"); u != "" && os.Geteuid() == 0 {
		if h := sudoHome(u); h != "" {
			home = h
		}
	} else if d := getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "fineprint")
	}
	return filepath.Join(home, ".local", "state", "fineprint")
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

// WriteFileAtomic writes to a temporary file in the same folder and
// renames it over path.
func WriteFileAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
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
	return os.Rename(name, path)
}
