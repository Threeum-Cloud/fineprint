package checks

import (
	"strings"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/secrets"
)

// secretFlag reports whether the value of an option is a secret. It is broad on
// purpose: hiding a harmless value costs nothing.
func secretFlag(name string) bool {
	if name == "-hft" {
		return true
	}
	for _, end := range []string{"-key", "-keys", "-token", "-password", "-secret"} {
		if strings.HasPrefix(name, "-") && strings.HasSuffix(name, end) {
			return true
		}
	}
	return false
}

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
		written, _, joined := strings.Cut(arg, "=")
		name := core.FlagName(written)
		takesNext := !joined && i+1 < len(p.Cmdline) && !strings.HasPrefix(p.Cmdline[i+1], "-")
		switch {
		case i > 0 && is[name]:
			if takesNext {
				i++
			}
			if value != "" && !done {
				out = append(out, written, value)
			}
			done = true
		case i > 0 && secretFlag(name):
			// A key can start with a dash, and vLLM takes several API keys.
			if !joined {
				i++
			}
			for name == "--api-key" && i+1 < len(p.Cmdline) && !strings.HasPrefix(p.Cmdline[i+1], "-") {
				i++
			}
			out = append(out, written, "YOUR_KEY")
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
