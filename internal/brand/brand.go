// Package brand draws the Fineprint logo. The report, the README and the
// pictures in docs/ all use these shapes, so the logo has one source.
//
// The idea: fine print that you can read. Thin lines grow bold and end in a
// check mark, and the name goes from thin "fine" to bold "print".
package brand

import (
	"fmt"
	"strings"
)

// The colors. Blue is only used with dark ink on it or as an accent.
const (
	Blue  = "#8db4f0"
	Ink   = "#14171c"
	Paper = "#eceef2" // the ink on a dark background
)

// MarkSize is the width and height of Mark and Icon.
const (
	MarkSize = 64
)

type line struct {
	d     string
	width float64
}

var lines = []line{
	{"M8 12h48", 2.4},
	{"M8 24h48", 4.6},
	{"M8 39h20", 7.5},
	{"M8 55h12", 7.5},
}

const check = "M34 47l8 8 16-17"

// Mark draws the symbol in a box of 64 by 64. Each stroke has a class
// (l1 to l4, and ck for the check), so a picture can animate it.
func Mark(ink, accent string) string {
	var b strings.Builder
	b.WriteString(`<g fill="none" stroke-linecap="round" stroke-linejoin="round">`)
	for i, l := range lines {
		fmt.Fprintf(&b, `<path class="l%d" pathLength="1" d="%s" stroke="%s" stroke-width="%g"/>`, i+1, l.d, ink, l.width)
	}
	fmt.Fprintf(&b, `<path class="ck" pathLength="1" d="%s" stroke="%s" stroke-width="8.5"/></g>`, check, accent)
	return b.String()
}

// Icon is the symbol on a blue tile, for places that need a square.
func Icon() string {
	return fmt.Sprintf(`<rect width="64" height="64" rx="15" fill="%s"/><g transform="translate(8 8.5) scale(.75)">%s</g>`, Blue, Mark(Ink, "#fff"))
}

// Wordmark draws the name with its own letters, so it needs no font.
func Wordmark(ink, accent string) string {
	const (
		thin, bold = 5.0, 9.5
		stem       = "M0 44v36"
	)
	letters := []struct {
		d       string
		width   float64
		advance float64
		dot     bool
	}{
		{"M23 19h-2a12 12 0 0 0-12 12v49M0 44h21", thin, 34, false},
		{stem, thin, 18, true},
		{"M0 44v36M0 60a15.5 16 0 0 1 31 0v20", thin, 48, false},
		{"M0 62h35a17.5 18 0 1 0-6 13", thin, 56, false},
		{"M0 44v54M0 62a18 18 0 1 1 36 0a18 18 0 1 1-36 0", bold, 57, false},
		{"M0 44v36M0 61a16 16 0 0 1 17-16.5", bold, 33, false},
		{stem, bold, 24, true},
		{"M0 44v36M0 60a16 16 0 0 1 32 0v20", bold, 49, false},
		{"M9 27v40a13 13 0 0 0 13 13h3M0 44h23", bold, 30, false},
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<g fill="none" stroke="%s" stroke-linecap="round" stroke-linejoin="round">`, ink)
	x := 5.0
	for _, l := range letters {
		fmt.Fprintf(&b, `<g transform="translate(%g 0)"><path d="%s" stroke-width="%g"/>`, x, l.d, l.width)
		if l.dot {
			fmt.Fprintf(&b, `<circle cy="27" r="%.1f" fill="%s" stroke="none"/>`, l.width*.68, accent)
		}
		b.WriteString("</g>")
		x += l.advance
	}
	b.WriteString("</g>")
	return b.String()
}

// Logo is the symbol and the name side by side, in a box of LogoWidth by
// LogoHeight.
func Logo(ink, accent string) string {
	return fmt.Sprintf(`<g transform="translate(0 12) scale(1.25)">%s</g><g class="word" transform="translate(100 2)">%s</g>`, Mark(ink, accent), Wordmark(ink, accent))
}

// Size of Logo.
const (
	LogoWidth  = 464
	LogoHeight = 106
)
