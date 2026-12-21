// Package sanitize makes untrusted text safe to show on a terminal or in a
// report. File names, model metadata, MCP configs and server replies are
// data: they must not be able to move the cursor, recolor the report or
// reorder the text around them.
package sanitize

import (
	"strings"
	"unicode"
)

// Line removes control characters (including the escape character that starts
// terminal sequences) and bidirectional overrides, and turns line breaks and
// tabs into spaces.
func Line(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case unicode.IsControl(r), isBidi(r):
			return -1
		}
		return r
	}, s)
}

// Lines applies Line to every element of a copy of ss.
func Lines(ss []string) []string {
	if ss == nil {
		return nil
	}
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = Line(s)
	}
	return out
}

func isBidi(r rune) bool {
	return r == 0x061c || r == 0x200e || r == 0x200f ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}
