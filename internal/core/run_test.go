package core

import (
	"context"
	"strings"
	"testing"
)

type hostile struct{}

func (hostile) Name() string { return "hostile" }
func (hostile) Run(context.Context, *Env) []Finding {
	return []Finding{{ID: "x", Title: "a\x1b[2Jb", Subject: "s\u202e", Evidence: []string{"one\ntwo\x07"},
		Fix: &Fix{Summary: "f\x1b]0;t", Manual: []string{"m\r"}, Changes: []Change{{Kind: WriteFile, Content: "keep\n\tbytes"}}}}}
}

func TestRunCleansUntrustedText(t *testing.T) {
	rep := Run(context.Background(), &Env{}, []Check{hostile{}}, ToolInfo{})
	f := rep.Findings[0]
	all := f.Title + f.Subject + strings.Join(f.Evidence, "") + f.Fix.Summary + strings.Join(f.Fix.Manual, "")
	if strings.ContainsAny(all, "\x1b\x07\r\n\u202e") {
		t.Errorf("control characters reached the report: %q", all)
	}
	if f.Fix.Changes[0].Content != "keep\n\tbytes" {
		t.Errorf("the content of a fix must not change: %q", f.Fix.Changes[0].Content)
	}
}
