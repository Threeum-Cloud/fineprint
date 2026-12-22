package track

import (
	"testing"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
)

func rep(fs ...core.Finding) *core.Report {
	return &core.Report{StartedAt: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC), Findings: fs}
}

func bad(id, subject string) core.Finding {
	return core.Finding{ID: id, Subject: subject, Severity: core.Attention, Title: id + " " + subject}
}

func TestIgnore(t *testing.T) {
	dir := t.TempDir()
	if err := Ignore(dir, Rule{Finding: "cloud-01", Reason: "on purpose"}); err != nil {
		t.Fatal(err)
	}
	if err := Ignore(dir, Rule{Finding: "trunc-01:a"}); err != nil {
		t.Fatal(err)
	}
	if err := Ignore(dir, Rule{Finding: "cloud-01", Reason: "still"}); err != nil {
		t.Fatal(err)
	}
	rules, _ := Rules(dir)
	if len(rules) != 2 {
		t.Fatalf("rules = %+v", rules)
	}
	ok := core.Finding{ID: "cloud-01", Severity: core.Working}
	r := rep(bad("cloud-01", "ollama"), bad("trunc-01", "a"), bad("trunc-01", "b"), ok)
	Apply(r, rules)
	if len(r.Ignored) != 2 || len(r.Findings) != 2 || r.Findings[0].Subject != "b" {
		t.Fatalf("findings %+v, ignored %+v", r.Findings, r.Ignored)
	}
	if r.Ignored[0].Reason != "still" || r.Counts()[core.Attention] != 1 {
		t.Errorf("%+v %+v", r.Ignored[0], r.Counts())
	}
	if ok, _ := Show(dir, "cloud-01"); !ok {
		t.Error("rule not removed")
	}
	if ok, _ := Show(dir, "cloud-01"); ok {
		t.Error("removed twice")
	}
}

func TestCompare(t *testing.T) {
	dir := t.TempDir()
	first := rep(bad("a-01", ""), bad("b-01", "x"))
	if err := Compare(dir, "opts", first); err != nil || first.Since != nil {
		t.Fatalf("the first run has nothing to compare with: %v %+v", err, first.Since)
	}
	hidden := rep(bad("c-01", ""))
	hidden.Ignored = []core.Ignored{{Finding: bad("b-01", "x")}}
	if err := Compare(dir, "opts", hidden); err != nil {
		t.Fatal(err)
	}
	s := hidden.Since
	if s == nil || s.New != 1 || len(s.Gone) != 1 || s.Gone[0].Key != "a-01" || !hidden.Findings[0].New {
		t.Fatalf("since = %+v; ignoring a finding does not make it gone", s)
	}
	other := rep()
	Compare(dir, "deep", other)
	if other.Since != nil {
		t.Error("runs with other options must not be compared")
	}
}

func TestNearest(t *testing.T) {
	ids := []string{"trunc-01", "trunc-02", "exposure-01"}
	for typed, want := range map[string]string{"trunc01": "trunc-01", "TRUNC-01": "trunc-01", "exposre-01": "exposure-01", "banana": ""} {
		if got := Nearest(typed, ids); got != want {
			t.Errorf("%q: %q, want %q", typed, got, want)
		}
	}
}
