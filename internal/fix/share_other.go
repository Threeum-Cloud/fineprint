//go:build !darwin && !linux

package fix

import "errors"

func cloneFile(string, string) error { return errors.New("not supported") }
