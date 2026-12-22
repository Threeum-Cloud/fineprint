//go:build unix

package state

import (
	"os"
	"path/filepath"
	"syscall"
)

// chownLike gives a file or folder the owner of another one. It does
// something only when Fineprint runs with sudo: without it, root would own
// files in the user's folders, and the user's own programs could not use them.
func chownLike(path, like string) error {
	if os.Geteuid() != 0 {
		return nil
	}
	st, err := os.Stat(like)
	if err != nil {
		return err
	}
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return os.Lchown(path, int(s.Uid), int(s.Gid))
	}
	return nil
}

// ownerModel is the file whose owner a new version of path gets: the old
// version, or else the folder.
func ownerModel(path string) string {
	if _, err := os.Stat(path); err == nil {
		return path
	}
	return filepath.Dir(path)
}
