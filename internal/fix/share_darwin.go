package fix

import "golang.org/x/sys/unix"

// cloneFile makes to a copy of from that uses the same storage until one of
// them is written to (APFS).
func cloneFile(from, to string) error { return unix.Clonefile(from, to, unix.CLONE_NOFOLLOW) }
