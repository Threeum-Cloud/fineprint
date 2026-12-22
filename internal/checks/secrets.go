package checks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/secrets"
)

// Secrets finds API keys in MCP client configs, shell history and ~/.env.
// Only provider-shaped keys count, and every value is masked.
type Secrets struct{}

// Name implements core.Check.
func (Secrets) Name() string { return "secrets" }

const maxScanBytes = 32 << 20

// Run implements core.Check.
func (Secrets) Run(ctx context.Context, env *core.Env) []core.Finding {
	var out []core.Finding
	var withKeys []string // files that hold keys
	scanned := 0
	for _, cfg := range env.MCP {
		scanned++
		var ev []string
		for _, s := range cfg.Servers {
			for _, v := range serverValues(s.Env, s.Args, s.Headers, s.URL) {
				for _, m := range secrets.ScanText(v.value) {
					ev = append(ev, fmt.Sprintf("server %q %s: %s %s", s.Name, v.where, m.Description, m.Masked))
				}
			}
		}
		if len(ev) == 0 {
			continue
		}
		withKeys = append(withKeys, cfg.Path)
		f := finding("secret-01", core.Risky, cfg.Path)
		f.Title = fmt.Sprintf("%s config holds %d plain-text API %s", cfg.Client, len(ev), plural(len(ev), "key", "keys"))
		f.Evidence = append([]string{tilde(env, cfg.Path)}, ev...)
		f.Fix = &core.Fix{Summary: "Move the keys out of the config, and replace them with new ones", Manual: []string{
			"Store each key in your OS keychain or a secret manager, and pass it to the server through the environment instead of the config file.",
			"Make new keys at the provider and turn off the old ones: any program that could read this file could have copied them.",
		}}
		out = append(out, f)
	}
	var sessions []string // files of Terminal sessions with keys
	sessionKeys := map[string]bool{}
	for _, p := range env.HistoryFiles {
		ms, err := scanFile(p)
		if err != nil {
			continue
		}
		scanned++
		if len(ms) == 0 {
			continue
		}
		withKeys = append(withKeys, p)
		if filepath.Base(filepath.Dir(p)) == core.TerminalSessions {
			sessions = append(sessions, p)
			for _, m := range ms {
				sessionKeys[m.Raw()] = true
			}
			continue
		}
		f := historyFinding(p, len(ms), p)
		f.Title = "Shell history" + f.Title
		f.Evidence = []string{tilde(env, p)}
		for i, m := range ms {
			if i == 5 {
				f.Evidence = append(f.Evidence, fmt.Sprintf("and %d more", len(ms)-5))
				break
			}
			f.Evidence = append(f.Evidence, fmt.Sprintf("line %d: %s %s", m.Line, m.Description, m.Masked))
		}
		f.Fix.Changes[0].Describe = "Replace each key in " + tilde(env, p) + " with [removed by fineprint]"
		out = append(out, f)
	}
	if len(sessions) > 0 {
		// Many files hold the same key, so they are one finding.
		dir := filepath.Dir(sessions[0])
		f := historyFinding(dir, len(sessionKeys), sessions...)
		f.Title = "Saved Terminal sessions" + strings.Replace(f.Title, "holds", "hold", 1)
		f.Evidence = []string{fmt.Sprintf("%d %s in %s", len(sessions), plural(len(sessions), "file", "files"), tilde(env, dir))}
		for i, p := range sessions {
			f.Fix.Changes[i].Describe = "Replace each key in " + tilde(env, p) + " with [removed by fineprint]"
		}
		out = append(out, f)
	}
	for _, p := range env.EnvFiles {
		ms, err := scanFile(p)
		if err != nil {
			continue
		}
		scanned++
		if len(ms) == 0 {
			continue
		}
		withKeys = append(withKeys, p)
		f := finding("secret-03", core.Attention, p)
		f.Title = fmt.Sprintf("%s holds %d API %s", tilde(env, p), len(ms), plural(len(ms), "key", "keys"))
		f.Evidence = []string{tilde(env, p)}
		for _, m := range ms {
			f.Evidence = append(f.Evidence, fmt.Sprintf("line %d: %s %s", m.Line, m.Description, m.Masked))
		}
		f.Fix = &core.Fix{Summary: "Move the keys to your system's keychain", Manual: []string{"Store each key in the keychain or a secret manager, and load it only in the terminal or app that needs it."}}
		out = append(out, f)
	}
	if clean := scanned - len(withKeys); clean > 0 {
		f := finding("secret-ok", core.Working, "")
		if len(withKeys) > 0 {
			f.Title = fmt.Sprintf("No API keys in %d other %s", clean, plural(clean, "file", "files"))
		}
		f.Evidence = []string{fmt.Sprintf("%d %s scanned (MCP configs, shell history, ~/.env)", scanned, plural(scanned, "file", "files"))}
		out = append(out, f)
	}
	if f, ok := openFiles(env, withKeys); ok {
		out = append(out, f)
	}
	return out
}

// PermOf reads the permission bits of a file. The demo replaces it on
// Windows, where files do not have them.
var PermOf = func(st os.FileInfo) os.FileMode { return st.Mode().Perm() }

// openFiles reports files with keys that other users of the computer can
// read.
func openFiles(env *core.Env, paths []string) (core.Finding, bool) {
	if env.OS == "windows" {
		return core.Finding{}, false // access lists, not permission bits
	}
	var ev []string
	var changes []core.Change
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		perm := PermOf(st)
		if perm&0o077 == 0 {
			continue
		}
		private := perm &^ 0o077
		ev = append(ev, fmt.Sprintf("%s has permissions %o", tilde(env, p), perm))
		changes = append(changes, core.Change{Kind: core.SetMode, Path: p, Mode: uint32(private), Describe: fmt.Sprintf("Set the permissions of %s to %o, so only you can read it", tilde(env, p), private)})
	}
	if len(ev) == 0 {
		return core.Finding{}, false
	}
	f := finding("secret-04", core.Attention, "")
	f.Title = fmt.Sprintf("Other users of this computer can open %d %s with your API keys", len(ev), plural(len(ev), "file", "files"))
	f.Evidence = ev
	f.Fix = &core.Fix{Summary: "Make " + plural(len(ev), "the file", "the files") + " private", Changes: changes}
	return f, true
}

func historyFinding(subject string, keys int, files ...string) core.Finding {
	f := finding("secret-02", core.Risky, subject)
	f.Title = fmt.Sprintf(" holds %d API %s", keys, plural(keys, "key", "keys"))
	f.Fix = &core.Fix{
		Summary: "Remove the keys from the history " + plural(len(files), "file", "files"),
		Manual:  []string{"Make a new key at the provider and turn off the old one, because someone may have copied it.", "Open a new terminal afterwards: a running shell may write its in-memory history back."},
	}
	for _, p := range files {
		f.Fix.Changes = append(f.Fix.Changes, core.Change{Kind: core.RedactSecrets, Path: p})
	}
	return f
}

type located struct{ where, value string }

func serverValues(envVars map[string]string, args []string, headers map[string]string, u string) []located {
	var out []located
	for _, k := range sortedKeys(envVars) {
		out = append(out, located{"env " + k, envVars[k]})
	}
	for i, a := range args {
		out = append(out, located{fmt.Sprintf("argument %d", i+1), a})
	}
	for _, k := range sortedKeys(headers) {
		out = append(out, located{"header " + k, headers[k]})
	}
	if u != "" {
		out = append(out, located{"URL", u})
	}
	return out
}

func scanFile(p string) ([]secrets.Match, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() > maxScanBytes {
		return nil, fmt.Errorf("%s is larger than %d bytes", p, maxScanBytes)
	}
	return secrets.Scan(f), nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
