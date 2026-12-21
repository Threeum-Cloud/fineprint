// Package packs loads and runs check packs: declarative checks that
// runtime and MCP-client maintainers can ship as plain files, without
// writing Go or waiting for a Doctor release.
//
// A pack is a folder with a pack.yaml and, for each check, a seeded-fault
// fixture under fixtures/. Packs are data, never code: a check can read one
// value from a runtime's HTTP API on loopback (GET only), from a runtime's
// command-line flags, or from a text file under the user's home folder, and
// compare it with a condition. Values shown in reports are truncated and
// passed through the secret redactor, and files in sensitive folders can
// never be read. See docs/check-packs.md.
package packs

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

// Schema is the pack format name.
const Schema = "aidoctor.pack/v1"

//go:embed builtin
var builtinFS embed.FS

// Pack is one loaded pack.
type Pack struct {
	Schema      string  `yaml:"schema"`
	Name        string  `yaml:"name"`
	Description string  `yaml:"description"`
	Maintainer  string  `yaml:"maintainer"`
	Homepage    string  `yaml:"homepage"`
	Checks      []Check `yaml:"checks"`

	// Dir is where the pack was loaded from ("builtin:<name>" for packs
	// compiled into the binary).
	Dir string `yaml:"-"`
	fs  fs.FS
}

// Check is one declarative check.
type Check struct {
	ID       string `yaml:"id"`
	Title    string `yaml:"title"`
	Severity string `yaml:"severity"` // attention or risky
	// Runtime selects the runtime the check applies to (doctor.Kind*).
	// Required for http and flag sources.
	Runtime string `yaml:"runtime"`
	Source  Source `yaml:"source"`
	When    When   `yaml:"when"`
	// Evidence is a line shown under the title; {value} and {runtime} are
	// replaced.
	Evidence string  `yaml:"evidence"`
	Explain  Explain `yaml:"explain"`
	Fix      FixText `yaml:"fix"`
}

// Source says where the value comes from. Exactly one field is set.
type Source struct {
	// HTTP is a path on the runtime's loopback endpoint, read with GET.
	HTTP string `yaml:"http"`
	// JSON is a dotted path into the HTTP response, with [*] to match
	// every element of an array (for example models[*].name).
	JSON string `yaml:"json"`
	// Flag is a command-line flag of the runtime's process.
	Flag string `yaml:"flag"`
	// File is a path under the home folder (~/...). With JSON set, the
	// file is parsed as JSON (comments allowed is not supported).
	File string `yaml:"file"`
}

// When is the condition that produces a finding. Exactly one is set.
type When struct {
	Missing bool     `yaml:"missing"`
	Present bool     `yaml:"present"`
	Equals  *string  `yaml:"equals"`
	Differs *string  `yaml:"differs"`
	Matches string   `yaml:"matches"`
	Below   *float64 `yaml:"below"`
	Above   *float64 `yaml:"above"`
}

// Explain is the text shown by `aidoctor explain`.
type Explain struct {
	What   string `yaml:"what"`
	Why    string `yaml:"why"`
	Limits string `yaml:"limits"`
}

// FixText is a manual fix.
type FixText struct {
	Summary string   `yaml:"summary"`
	Steps   []string `yaml:"steps"`
}

// FindingID is the ID a pack check's findings carry: "<pack>.<check>".
func (p *Pack) FindingID(c Check) string { return p.Name + "." + c.ID }

var (
	reName     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,39}$`)
	reCheckID  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,39}$`)
	reHTTPPath = regexp.MustCompile(`^/[A-Za-z0-9/_.\-]*$`)
	reFlag     = regexp.MustCompile(`^--?[A-Za-z0-9][A-Za-z0-9\-]*$`)
	knownKinds = map[string]bool{doctor.KindOllama: true, doctor.KindLlamaServer: true, doctor.KindLlamaRPC: true, doctor.KindLMStudio: true, doctor.KindVLLM: true, doctor.KindMLX: true, doctor.KindMCPInspector: true}
	// Folders a pack may never read, even under the home folder.
	deniedDirs = []string{".ssh", ".gnupg", ".aws", ".azure", ".kube", ".docker", ".netrc", ".password-store", "Library/Keychains", ".config/gcloud", ".local/share/keyrings"}
)

// Validate checks the pack against the v1 rules.
func (p *Pack) Validate() error {
	var errs []error
	if p.Schema != Schema {
		errs = append(errs, fmt.Errorf("schema must be %q", Schema))
	}
	if !reName.MatchString(p.Name) {
		errs = append(errs, fmt.Errorf("name %q must be 2-40 lowercase letters, digits or dashes", p.Name))
	}
	if len(p.Checks) == 0 {
		errs = append(errs, errors.New("a pack needs at least one check"))
	}
	seen := map[string]bool{}
	for i, c := range p.Checks {
		where := fmt.Sprintf("checks[%d] (%s)", i, c.ID)
		if !reCheckID.MatchString(c.ID) {
			errs = append(errs, fmt.Errorf("%s: id must be 2-40 lowercase letters, digits or dashes", where))
		}
		if seen[c.ID] {
			errs = append(errs, fmt.Errorf("%s: duplicate id", where))
		}
		seen[c.ID] = true
		if c.Title == "" || c.Explain.What == "" {
			errs = append(errs, fmt.Errorf("%s: title and explain.what are required", where))
		}
		if c.Severity != string(doctor.Attention) && c.Severity != string(doctor.Risky) {
			errs = append(errs, fmt.Errorf("%s: severity must be attention or risky", where))
		}
		n := 0
		for _, set := range []bool{c.Source.HTTP != "", c.Source.Flag != "", c.Source.File != ""} {
			if set {
				n++
			}
		}
		if n != 1 {
			errs = append(errs, fmt.Errorf("%s: source needs exactly one of http, flag or file", where))
		}
		if (c.Source.HTTP != "" || c.Source.Flag != "") && !knownKinds[c.Runtime] {
			errs = append(errs, fmt.Errorf("%s: runtime must be one of ollama, llama.cpp, llama.cpp-rpc, lmstudio, vllm, mlx, mcp-inspector", where))
		}
		if c.Source.HTTP != "" && !reHTTPPath.MatchString(c.Source.HTTP) {
			errs = append(errs, fmt.Errorf("%s: http must be a plain path such as /api/ps", where))
		}
		if c.Source.Flag != "" && !reFlag.MatchString(c.Source.Flag) {
			errs = append(errs, fmt.Errorf("%s: flag must look like --name", where))
		}
		if c.Source.File != "" {
			if err := checkFilePath(c.Source.File); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", where, err))
			}
		}
		if c.Source.Flag != "" && c.Source.JSON != "" {
			errs = append(errs, fmt.Errorf("%s: json cannot be used with flag", where))
		}
		if err := c.When.validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", where, err))
		}
	}
	return errors.Join(errs...)
}

func (w When) validate() error {
	n := 0
	for _, set := range []bool{w.Missing, w.Present, w.Equals != nil, w.Differs != nil, w.Matches != "", w.Below != nil, w.Above != nil} {
		if set {
			n++
		}
	}
	if n != 1 {
		return errors.New("when needs exactly one of missing, present, equals, differs, matches, below or above")
	}
	if w.Matches != "" {
		if _, err := regexp.Compile(w.Matches); err != nil {
			return fmt.Errorf("when.matches: %w", err)
		}
	}
	return nil
}

func checkFilePath(p string) error {
	if !strings.HasPrefix(p, "~/") {
		return errors.New("file must start with ~/ (packs read only under the home folder)")
	}
	clean := filepath.ToSlash(filepath.Clean(strings.TrimPrefix(p, "~/")))
	if strings.HasPrefix(clean, "..") || strings.Contains(clean, "/../") {
		return errors.New("file may not leave the home folder")
	}
	for _, d := range deniedDirs {
		if clean == d || strings.HasPrefix(clean, d+"/") {
			return fmt.Errorf("file may not read %s", d)
		}
	}
	if strings.Contains(clean, "*") {
		return errors.New("file may not contain wildcards")
	}
	return nil
}

// Parse decodes and validates a pack.yaml.
func Parse(data []byte) (*Pack, error) {
	var p Pack
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("pack.yaml: %w", err)
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

// LoadDir loads the pack in dir.
func LoadDir(dir string) (*Pack, error) {
	return load(os.DirFS(dir), dir)
}

func load(fsys fs.FS, dir string) (*Pack, error) {
	data, err := fs.ReadFile(fsys, "pack.yaml")
	if err != nil {
		return nil, err
	}
	p, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	p.Dir, p.fs = dir, fsys
	return p, nil
}

// Builtin returns the packs compiled into the binary.
func Builtin() ([]*Pack, error) {
	entries, err := builtinFS.ReadDir("builtin")
	if err != nil {
		return nil, err
	}
	var out []*Pack
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sub, _ := fs.Sub(builtinFS, "builtin/"+e.Name())
		p, err := load(sub, "builtin:"+e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// Load returns the built-in packs plus every valid pack in the given
// folders (each folder holds one sub-folder per pack). Packs that fail to
// load are returned as errors and skipped; a user pack with the same name
// as a built-in one replaces it.
func Load(dirs ...string) ([]*Pack, []error) {
	var errs []error
	byName := map[string]*Pack{}
	builtin, err := Builtin()
	if err != nil {
		errs = append(errs, err)
	}
	for _, p := range builtin {
		byName[p.Name] = p
	}
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			p, err := LoadDir(filepath.Join(d, e.Name()))
			if err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					errs = append(errs, err)
				}
				continue
			}
			byName[p.Name] = p
		}
	}
	out := make([]*Pack, 0, len(byName))
	for _, p := range byName {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, errs
}
