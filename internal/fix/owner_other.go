//go:build !unix

package fix

import "os"

func sameAccess(a, b os.FileInfo) bool { return a.Mode().Perm() == b.Mode().Perm() }

func keepOwner(string, os.FileInfo) {}
