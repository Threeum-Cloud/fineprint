package brand

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
)

// Every drawing must be valid XML, and the logo may not need a font.
func TestDrawingsAreValid(t *testing.T) {
	for name, art := range map[string]string{"mark": Mark(Ink, Blue), "icon": Icon(), "wordmark": Wordmark(Ink, Blue), "logo": Logo(Paper, Blue)} {
		d := xml.NewDecoder(strings.NewReader("<svg>" + art + "</svg>"))
		for {
			if _, err := d.Token(); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if strings.Contains(art, "<text") {
			t.Errorf("%s needs a font", name)
		}
	}
}
