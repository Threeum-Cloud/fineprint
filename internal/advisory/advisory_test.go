package advisory

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
			t.Errorf("%s has no preconditions; Fineprint only reports advisories whose preconditions it can check", a.ID)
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

func TestCacheMergesWithBuiltin(t *testing.T) {
	base, _, _ := Load("")
	p := filepath.Join(t.TempDir(), "advisories.json")
	os.WriteFile(p, []byte(`{"schema":"fineprint.advisories/v1","generated":"2099-01-01","advisories":[{"id":"X","runtime":"ollama","preconditions":["always"]}]}`), 0o600)
	s, src, err := Load(p)
	if err != nil || !strings.HasPrefix(src, "built-in + update") {
		t.Fatalf("src=%s err=%v", src, err)
	}
	if len(s.Advisories) != len(base.Advisories)+1 {
		t.Fatalf("merge kept %d advisories, want %d", len(s.Advisories), len(base.Advisories)+1)
	}
	os.WriteFile(p, []byte(`{"schema":"wrong"}`), 0o600)
	if _, src, _ := Load(p); src != "built-in" {
		t.Fatal("invalid cache should fall back to built-in")
	}
}

func TestRanges(t *testing.T) {
	a := Advisory{NeedsVersion: true, Ranges: []Range{{Introduced: "0", Fixed: "0.1.34"}, {Introduced: "0.3.0", LastAffected: "0.3.2"}}}
	cases := map[string]Status{"0.1.20": Affected, "0.1.34": NotAffected, "0.2.0": NotAffected, "0.3.1": Affected, "0.3.2": Affected, "0.3.3": NotAffected, "": NotAffected}
	for v, want := range cases {
		if got := a.VersionStatus(v); got != want {
			t.Errorf("%q: got %v want %v", v, got, want)
		}
	}
}

func TestFetchOSV(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Package struct{ Ecosystem, Name string } `json:"package"`
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		if q.Package.Name != "vllm" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`{"vulns":[
		 {"id":"GHSA-aaaa","aliases":["CVE-2099-1"],"summary":"Remote code execution in model loading","published":"2099-01-02T00:00:00Z",
		  "affected":[{"package":{"ecosystem":"PyPI","name":"vllm"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"0.9.0"}]}]}]},
		 {"id":"GHSA-gone","withdrawn":"2099-01-03T00:00:00Z","affected":[{"package":{"ecosystem":"PyPI","name":"vllm"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"}]}]}]},
		 {"id":"GHSA-git","affected":[{"package":{"ecosystem":"PyPI","name":"vllm"},"ranges":[{"type":"GIT","events":[{"introduced":"abc"}]}]}]}
		]}`))
	}))
	defer srv.Close()
	old := OSVBase
	OSVBase = srv.URL
	defer func() { OSVBase = old }()
	snap, err := FetchOSV(context.Background(), srv.Client(), time.Date(2099, 1, 5, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Advisories) != 1 {
		t.Fatalf("got %d advisories, want 1 (withdrawn and git-only skipped)", len(snap.Advisories))
	}
	a := snap.Advisories[0]
	if a.Runtime != "vllm" || a.Fixed != "0.9.0" || a.VersionStatus("0.8.5") != Affected || a.VersionStatus("0.9.0") != NotAffected {
		t.Fatalf("bad advisory: %+v", a)
	}
	if a.Exposure[0] != "server_reachable_from_network" || a.Preconditions[0] != "runtime_running" {
		t.Fatalf("bad conditions: %+v", a)
	}
	if err := snap.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestOSVOpenRangeHasNoFix(t *testing.T) {
	var v osvVuln
	_ = json.Unmarshal([]byte(`{"id":"G","affected":[{"package":{"ecosystem":"Go","name":"m"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"0.1.0"},{"introduced":"0.2.0"}]}]}]}`), &v)
	a, ok := fromOSV(v, "ollama", "Go", "m")
	if !ok || a.Fixed != "" || a.VersionStatus("0.3.0") != Affected || a.VersionStatus("0.1.5") != NotAffected {
		t.Fatalf("%+v", a)
	}
}

func TestMergeMatchesAliases(t *testing.T) {
	snap := func(day string, as ...Advisory) *Snapshot {
		for i := range as {
			as[i].Runtime = "ollama"
		}
		return &Snapshot{Schema: SnapshotSchema, Generated: day, Advisories: as}
	}
	open := []Range{{Introduced: "0"}}
	bounded := []Range{{LastAffected: "0.9.6"}}
	base := snap("2026-12-20", Advisory{ID: "CVE-1", Aliases: []string{"GHSA-1"}, Ranges: bounded}, Advisory{ID: "CVE-2"})
	// OSV lists CVE-1 twice: once without a limit, once with the fix.
	got := Merge(base, snap("2026-12-21",
		Advisory{ID: "GHSA-1", Aliases: []string{"CVE-1"}, Ranges: []Range{{Introduced: "0", Fixed: "0.9.7"}}, Fixed: "0.9.7"},
		Advisory{ID: "GO-1", Aliases: []string{"CVE-1", "GHSA-1"}, Ranges: open}))
	if len(got.Advisories) != 2 {
		t.Fatalf("got %d advisories, want 2: %+v", len(got.Advisories), got.Advisories)
	}
	a := got.Advisories[0]
	if a.ID != "GHSA-1" || a.Fixed != "0.9.7" || strings.Join(a.Aliases, ",") != "CVE-1,GO-1" {
		t.Errorf("merged = %+v", a)
	}
	// The same ID always takes the newer entry, even if a fix was withdrawn.
	got = Merge(snap("2026-12-20", Advisory{ID: "X", Fixed: "1"}), snap("2026-12-21", Advisory{ID: "X"}))
	if len(got.Advisories) != 1 || got.Advisories[0].Fixed != "" {
		t.Errorf("same ID: %+v", got.Advisories)
	}
}

func TestLastAffected(t *testing.T) {
	cases := []struct {
		a    Advisory
		want string
	}{
		{Advisory{Ranges: []Range{{LastAffected: "0.9.6"}, {Introduced: "0.10.0", LastAffected: "0.10.2"}}}, "0.10.2"},
		{Advisory{Ranges: []Range{{LastAffected: "0.9.6"}, {Introduced: "0.10.0"}}}, ""},
		{Advisory{}, ""},
	}
	for _, c := range cases {
		if got := c.a.LastAffected(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.a, got, c.want)
		}
	}
}
