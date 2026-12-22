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

// picture draws terminal output, with its colors, as an SVG for the README.
func picture(title, text string) string {
	const size, charW, lineH, padX, top = 14.0, 8.43, 21.0, 24.0, 58.0
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var body strings.Builder
	widest := 0
	for i, l := range lines {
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
			// Each part starts at its own column, so a font of another
			// width does not push the rest of the line.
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
		widest = max(widest, col)
		if spans.Len() > 0 {
			fmt.Fprintf(&body, "<text y=\"%.0f\">%s</text>\n", top+float64(i)*lineH, spans.String())
		}
	}
	w, h := padX*2+float64(widest)*charW, top+float64(len(lines)-1)*lineH+26
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f" role="img" aria-label="%s">
<rect x=".5" y=".5" width="%.0f" height="%.0f" rx="12" fill="#14171c" stroke="#2b313b"/>
<g fill="#3a414d"><circle cx="24" cy="22" r="5.5"/><circle cx="42" cy="22" r="5.5"/><circle cx="60" cy="22" r="5.5"/></g>
<g font-family="ui-monospace,SFMono-Regular,Menlo,Consolas,'DejaVu Sans Mono',monospace" font-size="%.0f" fill="#e6e9ee" xml:space="preserve">
%s</g>
</svg>
`, w, h, w, h, html.EscapeString(title), w-1, h-1, size, body.String())
}

// shorten keeps the head of a report and the named findings.
func shorten(report string, keep ...string) string {
	var out []string
	finding := []string{}
	flush := func() {
		text := strings.Join(finding, "\n")
		for _, k := range keep {
			if strings.Contains(text, "fineprint explain "+k) {
				out = append(out, finding...)
				break
			}
		}
		finding = []string{}
	}
	inFindings := false
	for _, l := range strings.Split(report, "\n") {
		plain := strip(l)
		switch {
		case plain == "RISKY" || plain == "NEEDS ATTENTION":
			flush()
			inFindings = true
			out = append(out, l)
		case plain == "WORKING":
			flush()
			return strings.Join(out, "\n")
		case strings.HasPrefix(plain, " ["):
			flush()
			finding = append(finding, l)
		case plain == "":
			flush()
			out = append(out, l)
		case inFindings:
			finding = append(finding, l)
		default:
			out = append(out, l)
		}
	}
	flush()
	return strings.Join(out, "\n")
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
