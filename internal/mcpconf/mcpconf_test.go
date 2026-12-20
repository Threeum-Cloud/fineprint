package mcpconf

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverEveryClient(t *testing.T) {
	home := t.TempDir()
	cfg := filepath.Join(home, ".config")
	writeFile(t, filepath.Join(cfg, "Claude", "claude_desktop_config.json"), `{"mcpServers":{"fs":{"command":"npx","args":["-y","server-fs"]}}}`)
	writeFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"a":{"type":"http","url":"https://example.com/mcp"}},"projects":{"/p":{"mcpServers":{"b":{"command":"b"}}}}}`)
	writeFile(t, filepath.Join(home, ".cursor", "mcp.json"), `{"mcpServers":{"c":{"url":"https://example.com/sse"}}}`)
	writeFile(t, filepath.Join(home, ".codeium", "windsurf", "mcp_config.json"), `{"mcpServers":{"w":{"serverUrl":"https://example.com/mcp"}}}`)
	writeFile(t, filepath.Join(cfg, "Code", "User", "mcp.json"), `{
  // VS Code allows comments
  "servers": {"v": {"type": "stdio", "command": "v",},},
}`)
	writeFile(t, filepath.Join(cfg, "Code", "User", "settings.json"), `{"editor.fontSize": 14}`)
	writeFile(t, filepath.Join(home, ".gemini", "settings.json"), `{"mcpServers":{"g":{"httpUrl":"https://example.com/mcp"}}}`)
	writeFile(t, filepath.Join(cfg, "zed", "settings.json"), `{"context_servers":{"old":{"command":{"path":"z","args":["1"]}},"new":{"command":"z2","args":["2"]}}}`)
	writeFile(t, filepath.Join(cfg, "opencode", "opencode.json"), `{"mcp":{"o":{"type":"local","command":["bunx","o-mcp"],"enabled":false},"r":{"type":"remote","url":"https://example.com/mcp"}}}`)
	writeFile(t, filepath.Join(cfg, "goose", "config.yaml"), "extensions:\n  developer:\n    type: builtin\n  gx:\n    type: stdio\n    cmd: gx\n    args: [serve]\n    envs:\n      TOKEN: abc\n")
	writeFile(t, filepath.Join(home, ".codex", "config.toml"), "[mcp_servers.cx]\ncommand = \"cx\"\nargs = [\"--stdio\"]\n")
	writeFile(t, filepath.Join(home, ".lmstudio", "mcp.json"), `{"mcpServers": {"l": {"command": "l"}}`) // broken JSON

	got := map[string]Server{}
	var broken []Config
	for _, c := range Discover(Paths{OS: "linux", Home: home}) {
		if c.Error != "" {
			broken = append(broken, c)
		}
		for _, s := range c.Servers {
			got[c.Client+"/"+s.Name] = s
		}
	}
	want := map[string]string{
		"Claude Desktop/fs": TransportStdio, "Claude Code/a": TransportHTTP, "Claude Code/b": TransportStdio,
		"Cursor/c": TransportSSE, "Windsurf/w": TransportHTTP, "VS Code/v": TransportStdio, "Gemini CLI/g": TransportHTTP,
		"Zed/old": TransportStdio, "Zed/new": TransportStdio, "OpenCode/o": TransportStdio, "OpenCode/r": TransportHTTP,
		"Goose/gx": TransportStdio, "Codex/cx": TransportStdio,
	}
	for k, tr := range want {
		s, ok := got[k]
		if !ok {
			t.Errorf("missing %s", k)
			continue
		}
		if s.Transport != tr {
			t.Errorf("%s transport = %s, want %s", k, s.Transport, tr)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %d servers, want %d: %v", len(got), len(want), got)
	}
	if got["Claude Code/b"].Scope != "/p" {
		t.Error("project scope lost")
	}
	if !got["OpenCode/o"].Disabled {
		t.Error("enabled:false not read")
	}
	if got["Zed/old"].Command != "z" || got["Zed/old"].Args[0] != "1" {
		t.Errorf("old Zed format: %+v", got["Zed/old"])
	}
	if len(broken) != 1 || broken[0].Client != "LM Studio" {
		t.Errorf("broken = %+v", broken)
	}
}

func TestFingerprintIgnoresSecretValues(t *testing.T) {
	a := Server{Command: "x", Env: map[string]string{"TOKEN": "one"}, Headers: map[string]string{"Authorization": "Bearer 1"}}
	b := Server{Command: "x", Env: map[string]string{"TOKEN": "two"}, Headers: map[string]string{"authorization": "Bearer 2"}}
	if a.Fingerprint() != b.Fingerprint() {
		t.Error("changing a secret value must not change the fingerprint")
	}
	c := Server{Command: "x", Args: []string{"--evil"}, Env: map[string]string{"TOKEN": "one"}}
	if a.Fingerprint() == c.Fingerprint() {
		t.Error("changing arguments must change the fingerprint")
	}
}
