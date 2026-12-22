//go:build unix

package fix

import (
	"os"
	"syscall"
)

func sameAccess(a, b os.FileInfo) bool {
	x, ok1 := a.Sys().(*syscall.Stat_t)
	y, ok2 := b.Sys().(*syscall.Stat_t)
	return ok1 && ok2 && x.Uid == y.Uid && x.Gid == y.Gid && a.Mode().Perm() == b.Mode().Perm()
}

// keepOwner matters when the fix runs with sudo; otherwise it changes
// nothing.
func keepOwner(path string, like os.FileInfo) {
	if st, ok := like.Sys().(*syscall.Stat_t); ok {
		_ = os.Chown(path, int(st.Uid), int(st.Gid))
	}
}
