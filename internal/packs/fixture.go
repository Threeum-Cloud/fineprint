package packs

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

// Fixture is a seeded fault (or a healthy case) for one check, stored as
// fixtures/<name>.yaml in the pack folder.
type Fixture struct {
	Check string `yaml:"check"`
	// Cmdline is the runtime process's command line.
	Cmdline []string `yaml:"cmdline"`
	// HTTP maps paths on the fake runtime to response bodies.
	HTTP map[string]string `yaml:"http"`
	// Files maps ~/ paths to contents in a temporary home folder.
	Files map[string]string `yaml:"files"`
	// Expect is "finding" (the seeded fault must be found) or "none".
	Expect string `yaml:"expect"`
	// Evidence, if set, must equal the finding's first evidence line: the
	// golden output users will see.
	Evidence string `yaml:"evidence"`

	name string
}

// Result is the outcome of one fixture.
type Result struct {
	Fixture string
	Check   string
	OK      bool
	Detail  string
}

// Test runs every fixture of the pack and checks that each check has at
// least one seeded fault that it finds.
func Test(ctx context.Context, p *Pack) ([]Result, error) {
	if p.fs == nil {
		return nil, fmt.Errorf("pack %s has no folder", p.Name)
	}
	var fixtures []Fixture
	err := fs.WalkDir(p.fs, "fixtures", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || (path.Ext(name) != ".yaml" && path.Ext(name) != ".yml") {
			return err
		}
		data, err := fs.ReadFile(p.fs, name)
		if err != nil {
			return err
		}
		var f Fixture
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(&f); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		f.name = name
		fixtures = append(fixtures, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(fixtures, func(i, j int) bool { return fixtures[i].name < fixtures[j].name })
	checks := map[string]Check{}
	for _, c := range p.Checks {
		checks[c.ID] = c
	}
	seeded := map[string]bool{}
	var results []Result
	for _, f := range fixtures {
		c, ok := checks[f.Check]
		if !ok {
			results = append(results, Result{Fixture: f.name, Check: f.Check, Detail: "no check with this id"})
			continue
		}
		r := runFixture(ctx, p, c, f)
		if r.OK && f.Expect == "finding" {
			seeded[c.ID] = true
		}
		results = append(results, r)
	}
	for _, c := range p.Checks {
		if !seeded[c.ID] {
			results = append(results, Result{Check: c.ID, Detail: "no passing seeded-fault fixture (expect: finding)"})
		}
	}
	return results, nil
}

func runFixture(ctx context.Context, p *Pack, c Check, f Fixture) Result {
	res := Result{Fixture: f.name, Check: c.ID}
	if f.Expect != "finding" && f.Expect != "none" {
		res.Detail = `expect must be "finding" or "none"`
		return res
	}
	home, err := os.MkdirTemp("", "aidoctor-pack-")
	if err != nil {
		res.Detail = err.Error()
		return res
	}
	defer func() { _ = os.RemoveAll(home) }()
	for p, content := range f.Files {
		if checkFilePath(p) != nil {
			res.Detail = "fixture file outside the home folder: " + p
			return res
		}
		full := filepath.Join(home, filepath.FromSlash(strings.TrimPrefix(p, "~/")))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			res.Detail = err.Error()
			return res
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			res.Detail = err.Error()
			return res
		}
	}
	env := &doctor.Env{Home: home, HTTP: http.DefaultClient, Now: time.Now, Getenv: func(string) string { return "" }}
	if c.Runtime != "" {
		rtm := &doctor.Runtime{Kind: c.Runtime}
		if len(f.Cmdline) > 0 {
			rtm.Process = &doctor.Process{Name: f.Cmdline[0], Cmdline: f.Cmdline}
		}
		if f.HTTP != nil {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, ok := f.HTTP[r.URL.Path]
				if !ok {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			rtm.Endpoint, rtm.Reachable = srv.URL, true
		}
		env.Runtimes = []*doctor.Runtime{rtm}
	}
	one := &Pack{Schema: p.Schema, Name: p.Name, Checks: []Check{c}, Dir: p.Dir}
	var found []doctor.Finding
	for _, x := range Evaluate(ctx, env, one) {
		if x.ID == p.FindingID(c) && x.Severity != doctor.NotChecked {
			found = append(found, x)
		}
	}
	switch {
	case f.Expect == "finding" && len(found) == 0:
		res.Detail = "seeded fault was not found"
	case f.Expect == "none" && len(found) > 0:
		res.Detail = "healthy fixture raised: " + found[0].Evidence[0]
	case f.Expect == "finding" && f.Evidence != "" && found[0].Evidence[0] != f.Evidence:
		res.Detail = fmt.Sprintf("evidence = %q, want %q", found[0].Evidence[0], f.Evidence)
	default:
		res.OK = true
	}
	return res
}
