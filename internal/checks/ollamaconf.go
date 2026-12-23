package checks

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
)

// LaunchctlGetenv reads a variable set with `launchctl setenv`, the way the
// macOS app is configured. Tests replace it.
var LaunchctlGetenv = func(ctx context.Context, name string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/bin/launchctl", "getenv", name).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ollamaSetting reads one environment variable from where the Ollama
// service gets it, and says where it was found.
func ollamaSetting(ctx context.Context, env *core.Env, name string) (value, source string) {
	switch env.OS {
	case "linux":
		if unit, _ := findOllamaUnit(env); unit != nil {
			if v, file := unit.environment(name); v != "" {
				return v, filepath.ToSlash(tilde(env, file))
			}
			return "", ""
		}
	case "darwin":
		if v := LaunchctlGetenv(ctx, name); v != "" {
			return v, "launchctl"
		}
	}
	if env.Getenv != nil {
		if v := env.Getenv(name); v != "" {
			return v, "environment variable"
		}
	}
	return "", ""
}

// ServiceSetting reads one setting of the Ollama systemd service. The demo's
// pretend Ollama uses it, so that fixes really change how it behaves.
func ServiceSetting(env *core.Env, name string) string {
	unit, _ := findOllamaUnit(env)
	if unit == nil {
		return ""
	}
	v, _ := unit.environment(name)
	return v
}

// ollamaUnit is an installed ollama.service.
type ollamaUnit struct {
	path string
	// dropIns are the folders whose *.conf files extend the unit; writeDir
	// is the one fixes write to.
	dropIns  []string
	writeDir string
	user     bool
}

// findOllamaUnit looks for a system service first, then a user service.
func findOllamaUnit(env *core.Env) (*ollamaUnit, bool) {
	if p := findSystemdUnit("ollama.service"); p != "" {
		return &ollamaUnit{path: p, dropIns: []string{p + ".d", SystemdDropInDir}, writeDir: SystemdDropInDir}, true
	}
	config := ""
	if env.Getenv != nil {
		config = env.Getenv("XDG_CONFIG_HOME")
	}
	if config == "" {
		config = filepath.Join(env.Home, ".config")
	}
	p := filepath.Join(config, "systemd", "user", "ollama.service")
	if _, err := os.Stat(p); err == nil {
		return &ollamaUnit{path: p, dropIns: []string{p + ".d"}, writeDir: p + ".d", user: true}, true
	}
	return nil, false
}

// environment returns the last value systemd would use for name among the
// unit's Environment= lines, and the file that sets it. Drop-ins apply after
// the unit, in order of file name.
func (u *ollamaUnit) environment(name string) (value, file string) {
	byName := map[string]string{}
	for _, dir := range u.dropIns {
		confs, _ := filepath.Glob(filepath.Join(dir, "*.conf"))
		for _, c := range confs {
			byName[filepath.Base(c)] = c // /etc comes last and hides the same name elsewhere
		}
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)
	files := []string{u.path}
	for _, n := range names {
		files = append(files, byName[n])
	}
	for _, p := range files {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			rest, ok := strings.CutPrefix(strings.TrimSpace(line), "Environment=")
			if !ok {
				continue
			}
			if strings.TrimSpace(rest) == "" { // an empty assignment clears the list
				value, file = "", ""
				continue
			}
			for _, kv := range splitQuoted(rest) {
				if v, ok := strings.CutPrefix(kv, name+"="); ok {
					value, file = v, p
				}
			}
		}
	}
	return value, file
}

// splitQuoted splits on spaces outside single or double quotes and drops
// the quotes.
func splitQuoted(s string) []string {
	var out []string
	var b strings.Builder
	quote := rune(0)
	in := false
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote, in = r, true
		case quote == 0 && (r == ' ' || r == '\t' || r == '\r'):
			if in {
				out = append(out, b.String())
				b.Reset()
				in = false
			}
		default:
			b.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, b.String())
	}
	return out
}
