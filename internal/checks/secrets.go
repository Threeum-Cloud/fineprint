package checks

import (
	"context"
	"fmt"
	"os"
	"sort"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
	"github.com/threeum-cloud/local-ai-doctor/internal/secrets"
)

// Secrets finds API keys in MCP client configs, shell history and ~/.env.
// Only provider-shaped keys count, and every value is masked.
type Secrets struct{}

// Name implements doctor.Check.
func (Secrets) Name() string { return "secrets" }

const maxScanBytes = 32 << 20

// Run implements doctor.Check.
func (Secrets) Run(ctx context.Context, env *doctor.Env) []doctor.Finding {
	var out []doctor.Finding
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
		f := finding("secret-01", doctor.Risky, cfg.Path)
		f.Title = fmt.Sprintf("%s config holds %d plain-text API %s", cfg.Client, len(ev), plural(len(ev), "key", "keys"))
		f.Evidence = append([]string{tilde(env, cfg.Path)}, ev...)
		f.Fix = &doctor.Fix{Summary: "Move the keys out of the config and rotate them", Manual: []string{
			"Store each key in your OS keychain or a secret manager, and pass it to the server through the environment instead of the config file.",
			"Rotate the keys at the provider: anything that could read this file could have copied them.",
		}}
		out = append(out, f)
	}
	for _, p := range env.HistoryFiles {
		ms, err := scanFile(p)
		if err != nil {
			continue
		}
		scanned++
		if len(ms) == 0 {
			continue
		}
		f := finding("secret-02", doctor.Risky, p)
		f.Title = fmt.Sprintf("Shell history holds %d API %s", len(ms), plural(len(ms), "key", "keys"))
		f.Evidence = []string{tilde(env, p)}
		for i, m := range ms {
			if i == 5 {
				f.Evidence = append(f.Evidence, fmt.Sprintf("and %d more", len(ms)-5))
				break
			}
			f.Evidence = append(f.Evidence, fmt.Sprintf("line %d: %s %s", m.Line, m.Description, m.Masked))
		}
		f.Fix = &doctor.Fix{
			Summary: "Remove the keys from the history file",
			Changes: []doctor.Change{{Kind: doctor.RedactSecrets, Path: p, Describe: "Replace each key in " + tilde(env, p) + " with [removed by aidoctor]"}},
			Manual:  []string{"Rotate the keys at the provider as well.", "Open a new terminal afterwards: a running shell may write its in-memory history back."},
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
		f := finding("secret-03", doctor.Attention, p)
		f.Title = fmt.Sprintf("%s holds %d API %s", tilde(env, p), len(ms), plural(len(ms), "key", "keys"))
		f.Evidence = []string{tilde(env, p)}
		for _, m := range ms {
			f.Evidence = append(f.Evidence, fmt.Sprintf("line %d: %s %s", m.Line, m.Description, m.Masked))
		}
		if st, err := os.Stat(p); err == nil && st.Mode().Perm()&0o077 != 0 && env.OS != "windows" {
			f.Severity = doctor.Risky
			f.Evidence = append(f.Evidence, fmt.Sprintf("file permissions %o let other users read it", st.Mode().Perm()))
		}
		f.Fix = &doctor.Fix{Summary: "Keep keys in a keychain, or at least make the file private", Manual: []string{"chmod 600 " + tilde(env, p)}}
		out = append(out, f)
	}
	if clean := scanned - len(out); clean > 0 {
		f := finding("secret-ok", doctor.Working, "")
		if len(out) > 0 {
			f.Title = fmt.Sprintf("No API keys in %d other %s", clean, plural(clean, "file", "files"))
		}
		f.Evidence = []string{fmt.Sprintf("%d %s scanned (MCP configs, shell history, ~/.env)", scanned, plural(scanned, "file", "files"))}
		out = append(out, f)
	}
	return out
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
