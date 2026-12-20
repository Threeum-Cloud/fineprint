package advisory

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEmbeddedSnapshotIsValid(t *testing.T) {
	s, src, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if src != "built-in" || len(s.Advisories) == 0 {
		t.Fatalf("src=%s n=%d", src, len(s.Advisories))
	}
	for _, a := range s.Advisories {
		if len(a.Sources) == 0 {
			t.Errorf("%s has no source", a.ID)
		}
		if a.Mitigation == "" {
			t.Errorf("%s has no mitigation", a.ID)
		}
		if len(a.Preconditions) == 0 {
			t.Errorf("%s has no preconditions; Doctor only reports advisories whose preconditions it can check", a.ID)
		}
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"b12657", "b12658", -1},
		{"b13468", "b12658", 1},
		{"0.12.3", "0.12.10", -1},
		{"v0.13.0", "0.13.0", 0},
		{"0.13.0-rc1", "0.13.0", -1},
		{"1.2", "1.2.0", 0},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q,%q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestVersionStatus(t *testing.T) {
	a := Advisory{Introduced: "b11450", Fixed: "b12658"}
	if a.VersionStatus("b12000") != Affected {
		t.Error("b12000 should be affected")
	}
	if a.VersionStatus("b12658") != NotAffected {
		t.Error("fixed build should not be affected")
	}
	if a.VersionStatus("b11000") != NotAffected {
		t.Error("build before introduction should not be affected")
	}
	if a.VersionStatus("") != MaybeAffected {
		t.Error("unknown version should be maybe affected")
	}
	noFix := Advisory{Introduced: "b12658"}
	if noFix.VersionStatus("b13468") != Affected {
		t.Error("no fix: newer builds stay affected")
	}
}

func TestNewerCacheWins(t *testing.T) {
	p := filepath.Join(t.TempDir(), "advisories.json")
	os.WriteFile(p, []byte(`{"schema":"aidoctor.advisories/v1","generated":"2099-01-01","advisories":[{"id":"X","runtime":"ollama","preconditions":["always"]}]}`), 0o600)
	s, src, err := Load(p)
	if err != nil || src != "cache" || s.Advisories[0].ID != "X" {
		t.Fatalf("src=%s err=%v", src, err)
	}
	os.WriteFile(p, []byte(`{"schema":"wrong"}`), 0o600)
	if _, src, _ := Load(p); src != "built-in" {
		t.Fatal("invalid cache should fall back to built-in")
	}
}
