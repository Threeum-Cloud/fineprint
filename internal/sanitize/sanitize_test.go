package sanitize

import "testing"

func TestLine(t *testing.T) {
	cases := map[string]string{
		"plain  text ✓":                "plain  text ✓",
		"a\x1b[2J\x1b[31mred":          "a[2J[31mred",
		"two\nlines\tand tab":          "two lines and tab",
		"model\u202egnp.exe\u2069":     "modelgnp.exe",
		"\u009b31mC1 control sequence": "31mC1 control sequence",
	}
	for in, want := range cases {
		if got := Line(in); got != want {
			t.Errorf("Line(%q) = %q, want %q", in, got, want)
		}
	}
	if Lines(nil) != nil {
		t.Error("nil must stay nil so JSON omits it")
	}
}
