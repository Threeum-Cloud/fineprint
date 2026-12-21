package packs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

func TestBuiltinPacksPassTheirFixtures(t *testing.T) {
	ps, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) == 0 {
		t.Fatal("no built-in packs")
	}
	for _, p := range ps {
		results, err := Test(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range results {
			if !r.OK {
				t.Errorf("%s %s %s: %s", p.Name, r.Check, r.Fixture, r.Detail)
			}
		}
	}
}

func TestValidateRejectsUnsafePacks(t *testing.T) {
	base := "schema: aidoctor.pack/v1\nname: x-pack\nchecks:\n  - id: c1\n    title: T\n    severity: attention\n    explain: {what: W}\n"
	cases := map[string]string{
		"reads ssh keys":  base + "    source: {file: ~/.ssh/id_ed25519}\n    when: {present: true}\n",
		"leaves home":     base + "    source: {file: ~/../etc/shadow}\n    when: {present: true}\n",
		"absolute path":   base + "    source: {file: /etc/passwd}\n    when: {present: true}\n",
		"remote url":      base + "    runtime: ollama\n    source: {http: 'http://evil.example/x'}\n    when: {present: true}\n",
		"unknown runtime": base + "    runtime: something\n    source: {flag: --x}\n    when: {present: true}\n",
		"two conditions":  base + "    runtime: vllm\n    source: {flag: --x}\n    when: {present: true, missing: true}\n",
		"two sources":     base + "    runtime: vllm\n    source: {flag: --x, http: /a}\n    when: {present: true}\n",
		"unknown field":   base + "    runtime: vllm\n    source: {flag: --x}\n    when: {present: true}\n    run: rm -rf ~\n",
		"bad severity":    strings.Replace(base, "attention", "safe", 1) + "    runtime: vllm\n    source: {flag: --x}\n    when: {present: true}\n",
	}
	for name, y := range cases {
		if _, err := Parse([]byte(y)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := base + "    runtime: vllm\n    source: {flag: --x}\n    when: {present: true}\n"
	if _, err := Parse([]byte(ok)); err != nil {
		t.Fatalf("valid pack rejected: %v", err)
	}
}

func TestFileSourceRedactsSecrets(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".config", "app"), 0o700)
	key := "ghp_" + strings.Repeat("aB3dE5fG7h", 4)[:36]
	os.WriteFile(filepath.Join(home, ".config", "app", "c.json"), []byte(`{"auth":{"token":"`+key+`"},"models":[{"ctx":2048},{"ctx":65536}]}`), 0o600)
	p, err := Parse([]byte(`schema: aidoctor.pack/v1
name: app
checks:
  - id: token
    title: Token in config
    severity: risky
    source: {file: ~/.config/app/c.json, json: auth.token}
    when: {present: true}
    evidence: "token {value}"
    explain: {what: W}
  - id: small
    title: Small context
    severity: attention
    source: {file: ~/.config/app/c.json, json: "models[*].ctx"}
    when: {below: 4096}
    evidence: "ctx {value}"
    explain: {what: W}
`))
	if err != nil {
		t.Fatal(err)
	}
	fs := Evaluate(context.Background(), &doctor.Env{Home: home}, p)
	if len(fs) != 2 {
		t.Fatalf("findings = %+v", fs)
	}
	if strings.Contains(fs[0].Evidence[0], key) || fs[0].Evidence[0] != "token ****" {
		t.Errorf("secret not redacted: %q", fs[0].Evidence[0])
	}
	if fs[1].Evidence[0] != "ctx 2048" {
		t.Errorf("evidence = %q", fs[1].Evidence[0])
	}
}

func TestBrokenFixtureIsReported(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "pack.yaml"), []byte(`schema: aidoctor.pack/v1
name: demo-pack
checks:
  - id: flag-on
    title: Flag on
    severity: attention
    runtime: llama.cpp
    source: {flag: --foo}
    when: {present: true}
    explain: {what: W}
`), 0o600)
	os.MkdirAll(filepath.Join(dir, "fixtures"), 0o700)
	os.WriteFile(filepath.Join(dir, "fixtures", "wrong.yaml"), []byte("check: flag-on\ncmdline: [llama-server]\nexpect: finding\n"), 0o600)
	p, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	results, err := Test(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	failed := 0
	for _, r := range results {
		if !r.OK {
			failed++
		}
	}
	if failed != 2 { // the fixture itself, and "no passing seeded fault"
		t.Fatalf("results = %+v", results)
	}
}

func TestUserPackReplacesBuiltin(t *testing.T) {
	root := t.TempDir()
	d := filepath.Join(root, "mine")
	os.MkdirAll(d, 0o700)
	os.WriteFile(filepath.Join(d, "pack.yaml"), []byte("schema: aidoctor.pack/v1\nname: runtime-config\nchecks:\n  - id: only\n    title: T\n    severity: attention\n    runtime: vllm\n    source: {flag: --x}\n    when: {present: true}\n    explain: {what: W}\n"), 0o600)
	os.MkdirAll(filepath.Join(root, "broken"), 0o700)
	os.WriteFile(filepath.Join(root, "broken", "pack.yaml"), []byte("schema: nope"), 0o600)
	ps, errs := Load(root)
	if len(errs) != 1 {
		t.Errorf("errs = %v", errs)
	}
	for _, p := range ps {
		if p.Name == "runtime-config" && len(p.Checks) != 1 {
			t.Error("user pack did not replace the built-in one")
		}
	}
}
