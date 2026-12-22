package checks

import (
	"strings"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/secrets"
)

// keyFlags are options whose value is a secret.
var keyFlags = map[string]bool{"--api-key": true, "--hf-token": true, "-hft": true, "--token": true}

// restartCommand rebuilds the command line of a running server with one
// option changed, so the user can copy it instead of piecing it together.
// flags are the names of the option; the first is used when it has to be
// added. An empty value removes the option. It returns "" when the process
// or its command line is unknown.
func restartCommand(env *core.Env, p *core.Process, flags []string, value string) string {
	if p == nil || len(p.Cmdline) == 0 {
		return ""
	}
	is := map[string]bool{}
	for _, f := range flags {
		is[f] = true
	}
	var out []string
	done := false
	for i := 0; i < len(p.Cmdline); i++ {
		arg := p.Cmdline[i]
		name, _, joined := strings.Cut(arg, "=")
		takesNext := !joined && i+1 < len(p.Cmdline) && !strings.HasPrefix(p.Cmdline[i+1], "-")
		switch {
		case i > 0 && is[name]:
			if takesNext {
				i++
			}
			if value != "" && !done {
				out = append(out, name, value)
			}
			done = true
		case i > 0 && keyFlags[name]:
			if takesNext {
				i++
			}
			out = append(out, name, "YOUR_KEY")
		default:
			out = append(out, arg)
		}
	}
	if !done && value != "" {
		out = append(out, flags[0], value)
	}
	for i, a := range out {
		a, _ = secrets.Redact(a, "YOUR_KEY")
		out[i] = quoteArg(env.OS, a)
	}
	return strings.Join(out, " ")
}

// quoteArg quotes an argument for the shell people paste into.
func quoteArg(goos, s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		plain := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=@,+", r) || goos == "windows" && r == '\\'
		return !plain
	}) < 0 {
		return s
	}
	if goos == "windows" {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
