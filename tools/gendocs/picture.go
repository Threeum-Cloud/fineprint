package main

import (
	"fmt"
	"html"
	"strings"
	"unicode/utf8"
)

// Colors of the terminal pictures, by ANSI code.
var ansi = map[string]string{
	"0": "", "1": "bold", "31": "#ff8a7f", "32": "#7fd6a0", "33": "#ffab5c", "90": "#8b93a1", "38;5;111": "#8db4f0",
}

// colored turns one line of terminal output into SVG text parts. It also
// returns the number of columns.
func colored(l string, padX, charW float64) (string, int) {
	color, bold, col := "", false, 0
	var spans strings.Builder
	for l != "" {
		if rest, ok := strings.CutPrefix(l, "\x1b["); ok {
			var code string
			code, l, _ = strings.Cut(rest, "m")
			switch v := ansi[code]; {
			case code == "0" || code == "":
				color, bold = "", false
			case v == "bold":
				bold = true
			default:
				color = v
			}
			continue
		}
		part := l
		if n := strings.Index(l, "\x1b["); n >= 0 {
			part = l[:n]
		}
		l = l[len(part):]
		// Each part starts at its own column, so a font of another width
		// does not push the rest of the line.
		lead := len(part) - len(strings.TrimLeft(part, " "))
		if shown := part[lead:]; shown != "" {
			attr := ""
			if color != "" {
				attr += ` fill="` + color + `"`
			}
			if bold {
				attr += ` font-weight="600"`
			}
			fmt.Fprintf(&spans, `<tspan x="%.1f"%s>%s</tspan>`, padX+float64(col+lead)*charW, attr, html.EscapeString(shown))
		}
		col += utf8.RuneCountInString(part)
	}
	return spans.String(), col
}

func strip(s string) string {
	for {
		i := strings.Index(s, "\x1b[")
		if i < 0 {
			return s
		}
		j := strings.IndexByte(s[i:], 'm')
		if j < 0 {
			return s
		}
		s = s[:i] + s[i+j+1:]
	}
}
