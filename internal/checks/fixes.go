package checks

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/core"
)

// SystemdDirs are where Fineprint looks for an Ollama systemd unit and writes
// drop-ins. Tests point them at a temporary folder.
var (
	SystemdUnitDirs  = []string{"/etc/systemd/system", "/usr/lib/systemd/system", "/lib/systemd/system"}
	SystemdDropInDir = "/etc/systemd/system/ollama.service.d"
)

// envVar is one setting for the Ollama service.
type envVar struct{ name, value string }

// dropIns names the systemd drop-in for each setting. One file per setting
// means that two fixes never overwrite each other. The zz prefix makes them
// apply after the user's own drop-ins.
var dropIns = map[string]string{
	"OLLAMA_HOST":               "zz-fineprint-host.conf",
	"OLLAMA_CONTEXT_LENGTH":     "zz-fineprint-context.conf",
	"OLLAMA_KV_CACHE_TYPE":      "zz-fineprint-cache.conf",
	"OLLAMA_ORIGINS":            "zz-fineprint-origins.conf",
	"OLLAMA_NO_CLOUD":           "zz-fineprint-cloud.conf",
	"OLLAMA_DEBUG_LOG_REQUESTS": "zz-fineprint-log.conf",
}

// ollamaEnvFix builds a fix that sets environment variables for the Ollama
// service, the way Ollama's own documentation describes for each operating
// system:
//
//   - Linux with the systemd service: a drop-in file plus a reload and
//     restart (needs administrator rights, except for a user service).
//   - macOS app: launchctl setenv, then quit and reopen Ollama.
//   - Windows app: a user environment variable, then quit and reopen
//     Ollama from the Start menu.
//
// The macOS and Windows apps have settings of their own that win over the
// environment. inApp says what to change there ("" if there is nothing).
//
// Every change is backed up and undone by `fineprint undo`.
func ollamaEnvFix(env *core.Env, summary, inApp string, vars ...envVar) *core.Fix {
	fix := &core.Fix{Summary: summary}
	var pairs []string
	for _, v := range vars {
		pairs = append(pairs, v.name+"="+v.value)
	}
	manualShell := "If you start Ollama yourself with `ollama serve`, start it as `" + strings.Join(pairs, " ") + " ollama serve` instead."
	appWins := "If this finding comes back, the Ollama app's own setting is in charge: open Ollama, go to Settings, and " + inApp + "."
	switch env.OS {
	case "linux":
		if unit, ok := findOllamaUnit(env); ok {
			systemctl := []string{"systemctl"}
			if unit.user {
				systemctl = append(systemctl, "--user")
			}
			reload := append(systemctl[:len(systemctl):len(systemctl)], "daemon-reload")
			restart := append(systemctl[:len(systemctl):len(systemctl)], "restart", "ollama")
			fix.RequiresAdmin = !unit.user
			for i, v := range vars {
				path := filepath.Join(unit.writeDir, dropIns[v.name])
				fix.Changes = append(fix.Changes, core.Change{
					Kind: core.WriteFile, Path: path, Mode: 0o644,
					Content:  "# Written by Fineprint. Remove with `fineprint undo`.\n[Service]\nEnvironment=\"" + pairs[i] + "\"\n",
					Describe: "Write " + path + " setting " + pairs[i],
				})
			}
			fix.Changes = append(fix.Changes,
				core.Change{
					Kind: core.RunCommand, Args: reload, UndoArgs: reload,
					Describe: "Reload systemd",
				},
				core.Change{
					Kind: core.RunCommand, Args: restart, UndoArgs: restart,
					Describe: "Restart the ollama service",
				})
		}
		fix.Manual = []string{manualShell}
	case "darwin":
		fix.Restart = "Ollama (quit it from the menu bar and open it again)"
		for _, v := range vars {
			fix.Changes = append(fix.Changes, core.Change{
				Kind: core.SetUserEnv, Name: v.name, Value: v.value,
				Describe: "Run `launchctl setenv " + v.name + " " + v.value + "` so the Ollama app picks it up",
			})
		}
		fix.Manual = []string{"Quit Ollama from the menu bar and open it again."}
		if inApp != "" {
			fix.Manual = append(fix.Manual, appWins)
		}
		fix.Manual = append(fix.Manual, manualShell)
	case "windows":
		fix.Restart = "Ollama (quit it from the taskbar and start it again)"
		for _, v := range vars {
			fix.Changes = append(fix.Changes, core.Change{
				Kind: core.SetUserEnv, Name: v.name, Value: v.value,
				Describe: "Set the user environment variable " + v.name + "=" + v.value,
			})
		}
		fix.Manual = []string{"Quit Ollama from the taskbar and start it again from the Start menu."}
		if inApp != "" {
			fix.Manual = append(fix.Manual, appWins)
		}
		fix.Manual = append(fix.Manual, manualShell)
	default:
		fix.Manual = []string{manualShell}
	}
	return fix
}

func findSystemdUnit(name string) string {
	for _, d := range SystemdUnitDirs {
		p := filepath.Join(d, name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
