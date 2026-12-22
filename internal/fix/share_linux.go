package fix

import (
	"os"

	"golang.org/x/sys/unix"
)

// cloneFile makes to a copy of from that uses the same storage until one of
// them is written to (Btrfs, XFS, bcachefs).
func cloneFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := unix.IoctlFileClone(int(out.Fd()), int(in.Fd())); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
