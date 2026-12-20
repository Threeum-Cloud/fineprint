package checks

import (
	"os"
	"path/filepath"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

// SystemdDirs are where Doctor looks for an Ollama systemd unit and writes
// drop-ins. Tests point them at a temporary folder.
var (
	SystemdUnitDirs  = []string{"/etc/systemd/system", "/usr/lib/systemd/system", "/lib/systemd/system"}
	SystemdDropInDir = "/etc/systemd/system/ollama.service.d"
)

// ollamaEnvFix builds a fix that sets one environment variable for the
// Ollama service, the way Ollama's own documentation describes for each
// operating system:
//
//   - Linux with the systemd service: a drop-in file plus a reload and
//     restart (needs administrator rights).
//   - macOS app: launchctl setenv, then quit and reopen Ollama.
//   - Windows app: a user environment variable, then quit and reopen
//     Ollama from the Start menu.
//
// Every change is backed up and undone by `aidoctor undo`.
func ollamaEnvFix(env *doctor.Env, name, value, summary, dropIn string) *doctor.Fix {
	fix := &doctor.Fix{Summary: summary}
	manualShell := "If you start Ollama yourself with `ollama serve`, start it as `" + name + "=" + value + " ollama serve` instead."
	switch env.OS {
	case "linux":
		if unit := findSystemdUnit("ollama.service"); unit != "" {
			path := filepath.Join(SystemdDropInDir, dropIn)
			fix.RequiresAdmin = true
			fix.Restart = "the ollama service"
			fix.Changes = []doctor.Change{
				{
					Kind: doctor.WriteFile, Path: path, Mode: 0o644,
					Content:  "# Written by Local AI Doctor. Remove with `aidoctor undo`.\n[Service]\nEnvironment=\"" + name + "=" + value + "\"\n",
					Describe: "Write " + path + " setting " + name + "=" + value,
				},
				{
					Kind: doctor.RunCommand, Args: []string{"systemctl", "daemon-reload"}, UndoArgs: []string{"systemctl", "daemon-reload"},
					Describe: "Reload systemd",
				},
				{
					Kind: doctor.RunCommand, Args: []string{"systemctl", "restart", "ollama"}, UndoArgs: []string{"systemctl", "restart", "ollama"},
					Describe: "Restart the ollama service",
				},
			}
			fix.Manual = []string{manualShell}
			return fix
		}
		fix.Manual = []string{manualShell}
	case "darwin":
		fix.Restart = "Ollama (quit it from the menu bar and open it again)"
		fix.Changes = []doctor.Change{{
			Kind: doctor.SetUserEnv, Name: name, Value: value,
			Describe: "Run `launchctl setenv " + name + " " + value + "` so the Ollama app picks it up",
		}}
		fix.Manual = []string{"Quit Ollama from the menu bar and open it again.", manualShell}
	case "windows":
		fix.Restart = "Ollama (quit it from the taskbar and start it again)"
		fix.Changes = []doctor.Change{{
			Kind: doctor.SetUserEnv, Name: name, Value: value,
			Describe: "Set the user environment variable " + name + "=" + value,
		}}
		fix.Manual = []string{"Quit Ollama from the taskbar and start it again from the Start menu.", manualShell}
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
