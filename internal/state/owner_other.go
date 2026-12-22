//go:build !unix

package state

func chownLike(string, string) error { return nil }

func ownerModel(path string) string { return path }
