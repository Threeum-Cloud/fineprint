// Package mcpconf finds and parses the MCP server configuration of every
// supported MCP client (Claude Desktop, Claude Code, Cursor, VS Code, Cline,
// Windsurf, Zed, Gemini CLI, LM Studio, OpenCode, Goose and Codex).
//
// It only reads files. It never starts a server; see package mcpclient for
// listing tools, which Doctor does only after asking.
package mcpconf

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"gopkg.in/yaml.v3"

	"github.com/threeum-cloud/local-ai-doctor/internal/jsonc"
)

// Transports.
const (
	TransportStdio = "stdio"
	TransportHTTP  = "http"
	TransportSSE   = "sse"
)

// Server is one configured MCP server.
type Server struct {
	Name      string            `json:"name"`
	Transport string            `json:"transport"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	URL       string            `json:"url,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Disabled  bool              `json:"disabled,omitempty"`
	// Scope is set for project-scoped entries (for example a project path
	// in ~/.claude.json).
	Scope string `json:"scope,omitempty"`
}

// Fingerprint hashes what defines the server's behaviour: transport,
// command, arguments, URL and the names (not values) of environment
// variables and headers. Secret values never enter the hash, so rotating a
// key does not count as drift.
func (s Server) Fingerprint() string {
	h := sha256.New()
	fmt.Fprintf(h, "t=%s\nc=%s\nu=%s\n", s.Transport, s.Command, s.URL)
	for _, a := range s.Args {
		fmt.Fprintf(h, "a=%s\n", a)
	}
	for _, k := range sortedKeys(s.Env) {
		fmt.Fprintf(h, "e=%s\n", k)
	}
	for _, k := range sortedKeys(s.Headers) {
		fmt.Fprintf(h, "h=%s\n", strings.ToLower(k))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Describe is a one-line description with no secret values.
func (s Server) Describe() string {
	if s.URL != "" {
		return s.Transport + " " + s.URL
	}
	return strings.TrimSpace(s.Command + " " + strings.Join(s.Args, " "))
}

// Config is one client's configuration file.
type Config struct {
	Client  string   `json:"client"`
	Path    string   `json:"path"`
	Servers []Server `json:"servers"`
	Error   string   `json:"error,omitempty"`
}

// Location is a candidate config file for a client.
type location struct {
	client string
	path   string
	format format
}

type format int

const (
	fmtMCPServers     format = iota // {"mcpServers": {...}}
	fmtClaudeCode                   // ~/.claude.json: top level and per project
	fmtVSCodeMCP                    // mcp.json: {"servers": {...}}
	fmtVSCodeSettings               // settings.json: {"mcp": {"servers": {...}}}
	fmtZed                          // settings.json: {"context_servers": {...}}
	fmtOpenCode                     // opencode.json: {"mcp": {...}}
	fmtGoose                        // config.yaml: extensions
	fmtCodex                        // config.toml: [mcp_servers.*]
)

// Paths describes the per-OS base folders used to locate configs. It is a
// struct so tests can point it at a fixture tree.
type Paths struct {
	OS      string // "darwin", "linux", "windows"
	Home    string
	AppData string // Windows %APPDATA%
}

func (p Paths) locations() []location {
	h := p.Home
	var appSupport, codeUser, xdg string
	switch p.OS {
	case "darwin":
		appSupport = filepath.Join(h, "Library", "Application Support")
		codeUser = filepath.Join(appSupport, "Code", "User")
		xdg = filepath.Join(h, ".config")
	case "windows":
		appSupport = p.AppData
		if appSupport == "" {
			appSupport = filepath.Join(h, "AppData", "Roaming")
		}
		codeUser = filepath.Join(appSupport, "Code", "User")
		xdg = filepath.Join(h, ".config")
	default:
		xdg = filepath.Join(h, ".config")
		appSupport = xdg
		codeUser = filepath.Join(xdg, "Code", "User")
	}
	clineSettings := filepath.Join(codeUser, "globalStorage", "saoudrizwan.claude-dev", "settings", "cline_mcp_settings.json")
	locs := []location{
		{"Claude Desktop", filepath.Join(appSupport, "Claude", "claude_desktop_config.json"), fmtMCPServers},
		{"Claude Code", filepath.Join(h, ".claude.json"), fmtClaudeCode},
		{"Cursor", filepath.Join(h, ".cursor", "mcp.json"), fmtMCPServers},
		{"Windsurf", filepath.Join(h, ".codeium", "windsurf", "mcp_config.json"), fmtMCPServers},
		{"VS Code", filepath.Join(codeUser, "mcp.json"), fmtVSCodeMCP},
		{"VS Code", filepath.Join(codeUser, "settings.json"), fmtVSCodeSettings},
		{"Cline", clineSettings, fmtMCPServers},
		{"Gemini CLI", filepath.Join(h, ".gemini", "settings.json"), fmtMCPServers},
		{"LM Studio", filepath.Join(h, ".lmstudio", "mcp.json"), fmtMCPServers},
		{"Zed", filepath.Join(xdg, "zed", "settings.json"), fmtZed},
		{"OpenCode", filepath.Join(xdg, "opencode", "opencode.json"), fmtOpenCode},
		{"Goose", filepath.Join(xdg, "goose", "config.yaml"), fmtGoose},
		{"Codex", filepath.Join(h, ".codex", "config.toml"), fmtCodex},
	}
	if p.OS == "darwin" {
		// Zed on macOS also reads ~/.config/zed; nothing extra needed.
		locs = append(locs, location{"Zed", filepath.Join(appSupport, "Zed", "settings.json"), fmtZed})
	}
	return locs
}

// Discover reads every config file that exists. Files that exist but do
// not parse are returned with Error set, so the report can say "not
// checked" instead of silently skipping them.
func Discover(p Paths) []Config {
	var out []Config
	seen := map[string]bool{}
	for _, loc := range p.locations() {
		if seen[loc.path] {
			continue
		}
		seen[loc.path] = true
		data, err := os.ReadFile(loc.path)
		if err != nil {
			continue
		}
		cfg := Config{Client: loc.client, Path: loc.path}
		servers, err := Parse(loc.format, data)
		if err != nil {
			cfg.Error = err.Error()
		}
		if loc.format == fmtVSCodeSettings && err == nil && len(servers) == 0 {
			continue // ordinary VS Code settings without MCP
		}
		if loc.format == fmtZed && err == nil && len(servers) == 0 {
			continue
		}
		cfg.Servers = servers
		out = append(out, cfg)
	}
	return out
}

// Parse parses one config file of the given format.
func Parse(f format, data []byte) ([]Server, error) {
	switch f {
	case fmtGoose:
		return parseGoose(data)
	case fmtCodex:
		return parseCodex(data)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(jsonc.ToJSON(data), &root); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	switch f {
	case fmtMCPServers:
		return parseStdMap(root["mcpServers"], "")
	case fmtClaudeCode:
		servers, err := parseStdMap(root["mcpServers"], "")
		if err != nil {
			return nil, err
		}
		var projects map[string]struct {
			MCPServers json.RawMessage `json:"mcpServers"`
		}
		if raw, ok := root["projects"]; ok {
			if err := json.Unmarshal(raw, &projects); err == nil {
				for _, dir := range sortedKeysAny(projects) {
					ps, err := parseStdMap(projects[dir].MCPServers, dir)
					if err == nil {
						servers = append(servers, ps...)
					}
				}
			}
		}
		return servers, nil
	case fmtVSCodeMCP:
		return parseStdMap(root["servers"], "")
	case fmtVSCodeSettings:
		var mcp struct {
			Servers json.RawMessage `json:"servers"`
		}
		if raw, ok := root["mcp"]; ok {
			if err := json.Unmarshal(raw, &mcp); err != nil {
				return nil, err
			}
		}
		return parseStdMap(mcp.Servers, "")
	case fmtZed:
		return parseZed(root["context_servers"])
	case fmtOpenCode:
		return parseOpenCode(root["mcp"])
	}
	return nil, fmt.Errorf("unknown format")
}

type stdEntry struct {
	Type      string            `json:"type"`
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	Env       map[string]string `json:"env"`
	URL       string            `json:"url"`
	ServerURL string            `json:"serverUrl"` // Windsurf
	HTTPURL   string            `json:"httpUrl"`   // Gemini CLI
	Headers   map[string]string `json:"headers"`
	Disabled  bool              `json:"disabled"`
}

func parseStdMap(raw json.RawMessage, scope string) ([]Server, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var m map[string]stdEntry
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("mcp servers: %w", err)
	}
	var out []Server
	for _, name := range sortedKeysAny(m) {
		e := m[name]
		s := Server{Name: name, Command: e.Command, Args: e.Args, Env: e.Env, Headers: e.Headers, Disabled: e.Disabled, Scope: scope}
		s.URL = firstNonEmpty(e.URL, e.ServerURL, e.HTTPURL)
		s.Transport = transportOf(e.Type, s.Command, s.URL)
		out = append(out, s)
	}
	return out, nil
}

func transportOf(typ, command, url string) string {
	switch strings.ToLower(typ) {
	case "sse":
		return TransportSSE
	case "http", "streamable-http", "streamable_http", "streamablehttp", "remote":
		return TransportHTTP
	case "stdio", "local":
		return TransportStdio
	}
	if command != "" {
		return TransportStdio
	}
	if strings.HasSuffix(strings.TrimRight(url, "/"), "/sse") {
		return TransportSSE
	}
	if url != "" {
		return TransportHTTP
	}
	return TransportStdio
}

func parseZed(raw json.RawMessage) ([]Server, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("context_servers: %w", err)
	}
	var out []Server
	for _, name := range sortedKeysAny(m) {
		var e struct {
			Command json.RawMessage   `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		}
		if err := json.Unmarshal(m[name], &e); err != nil {
			continue
		}
		s := Server{Name: name, Args: e.Args, Env: e.Env, URL: e.URL, Headers: e.Headers}
		// Older Zed: "command": {"path": ..., "args": [...], "env": {...}}
		var cmdObj struct {
			Path string            `json:"path"`
			Args []string          `json:"args"`
			Env  map[string]string `json:"env"`
		}
		var cmdStr string
		if json.Unmarshal(e.Command, &cmdStr) == nil {
			s.Command = cmdStr
		} else if json.Unmarshal(e.Command, &cmdObj) == nil {
			s.Command, s.Args, s.Env = cmdObj.Path, cmdObj.Args, cmdObj.Env
		}
		s.Transport = transportOf("", s.Command, s.URL)
		out = append(out, s)
	}
	return out, nil
}

func parseOpenCode(raw json.RawMessage) ([]Server, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var m map[string]struct {
		Type        string            `json:"type"`
		Command     []string          `json:"command"`
		Environment map[string]string `json:"environment"`
		URL         string            `json:"url"`
		Headers     map[string]string `json:"headers"`
		Enabled     *bool             `json:"enabled"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("mcp: %w", err)
	}
	var out []Server
	for _, name := range sortedKeysAny(m) {
		e := m[name]
		s := Server{Name: name, Env: e.Environment, URL: e.URL, Headers: e.Headers}
		if len(e.Command) > 0 {
			s.Command, s.Args = e.Command[0], e.Command[1:]
		}
		s.Disabled = e.Enabled != nil && !*e.Enabled
		s.Transport = transportOf(e.Type, s.Command, s.URL)
		out = append(out, s)
	}
	return out, nil
}

func parseGoose(data []byte) ([]Server, error) {
	var root struct {
		Extensions map[string]struct {
			Type    string            `yaml:"type"`
			Cmd     string            `yaml:"cmd"`
			Args    []string          `yaml:"args"`
			Envs    map[string]string `yaml:"envs"`
			URI     string            `yaml:"uri"`
			Headers map[string]string `yaml:"headers"`
			Enabled *bool             `yaml:"enabled"`
		} `yaml:"extensions"`
	}
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	var out []Server
	for _, name := range sortedKeysAny(root.Extensions) {
		e := root.Extensions[name]
		if e.Type == "builtin" || e.Type == "platform" || e.Type == "frontend" {
			continue // built into Goose, not an external MCP server
		}
		s := Server{Name: name, Command: e.Cmd, Args: e.Args, Env: e.Envs, URL: e.URI, Headers: e.Headers}
		s.Disabled = e.Enabled != nil && !*e.Enabled
		s.Transport = transportOf(e.Type, s.Command, s.URL)
		out = append(out, s)
	}
	return out, nil
}

func parseCodex(data []byte) ([]Server, error) {
	var root struct {
		MCPServers map[string]struct {
			Command     string            `toml:"command"`
			Args        []string          `toml:"args"`
			Env         map[string]string `toml:"env"`
			URL         string            `toml:"url"`
			HTTPHeaders map[string]string `toml:"http_headers"`
			Enabled     *bool             `toml:"enabled"`
		} `toml:"mcp_servers"`
	}
	if _, err := toml.Decode(string(data), &root); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	var out []Server
	for _, name := range sortedKeysAny(root.MCPServers) {
		e := root.MCPServers[name]
		s := Server{Name: name, Command: e.Command, Args: e.Args, Env: e.Env, URL: e.URL, Headers: e.HTTPHeaders}
		s.Disabled = e.Enabled != nil && !*e.Enabled
		s.Transport = transportOf("", s.Command, s.URL)
		out = append(out, s)
	}
	return out, nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedKeysAny[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
