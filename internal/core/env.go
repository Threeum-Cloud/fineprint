package core

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/threeum-cloud/fineprint/internal/hw"
	"github.com/threeum-cloud/fineprint/internal/mcpconf"
)

// Runtime kinds that Fineprint knows about.
const (
	KindOllama       = "ollama"
	KindLlamaServer  = "llama.cpp"
	KindLlamaRPC     = "llama.cpp-rpc"
	KindLMStudio     = "lmstudio"
	KindVLLM         = "vllm"
	KindMLX          = "mlx"
	KindMCPInspector = "mcp-inspector"
)

// Servers Fineprint recognizes by process and socket only. It does not talk
// to their APIs, so only the exposure check covers them.
const (
	KindGPT4All      = "gpt4all"
	KindJan          = "jan"
	KindKoboldCpp    = "koboldcpp"
	KindLlamafile    = "llamafile"
	KindLocalAI      = "localai"
	KindMistralRS    = "mistral.rs"
	KindSGLang       = "sglang"
	KindTabbyAPI     = "tabbyapi"
	KindTextGenWebUI = "text-generation-webui"
	KindTGI          = "text-generation-inference"
)

// SocketOnlyRuntime describes a server that is recognized but not probed.
type SocketOnlyRuntime struct {
	Name string
	// Loopback is how to keep the server on this computer.
	Loopback string
	// MayHaveAuth is true when the server can ask for a key in a way that
	// does not show on its command line.
	MayHaveAuth bool
}

// SocketOnly lists the recognized, unprobed servers by kind.
var SocketOnly = map[string]SocketOnlyRuntime{
	KindGPT4All:      {Name: "GPT4All", Loopback: "Turn off the local API server in GPT4All's settings, or restrict it to this computer."},
	KindJan:          {Name: "Jan", Loopback: "In Jan's Local API Server settings, set the server host to 127.0.0.1.", MayHaveAuth: true},
	KindKoboldCpp:    {Name: "KoboldCpp", Loopback: "Restart KoboldCpp with `--host 127.0.0.1`. Without it, KoboldCpp listens on every interface."},
	KindLlamafile:    {Name: "llamafile", Loopback: "Restart llamafile with `--host 127.0.0.1`."},
	KindLocalAI:      {Name: "LocalAI", Loopback: "Start LocalAI with `--address 127.0.0.1:8080`, and set an API key if other machines must reach it.", MayHaveAuth: true},
	KindMistralRS:    {Name: "mistral.rs", Loopback: "Restart the mistral.rs server bound to 127.0.0.1."},
	KindSGLang:       {Name: "SGLang", Loopback: "Restart SGLang with `--host 127.0.0.1`, and add `--api-key` if it must be reachable from other machines."},
	KindTabbyAPI:     {Name: "TabbyAPI", Loopback: "Set `host: 127.0.0.1` in TabbyAPI's config.yml and keep its authentication on.", MayHaveAuth: true},
	KindTextGenWebUI: {Name: "text-generation-webui", Loopback: "Restart text-generation-webui without `--listen`."},
	KindTGI:          {Name: "text-generation-inference", Loopback: "Restart the server with `--hostname 127.0.0.1`."},
}

// RuntimeDisplayName is the name used in reports.
func RuntimeDisplayName(kind string) string {
	switch kind {
	case KindOllama:
		return "Ollama"
	case KindLlamaServer:
		return "llama.cpp server"
	case KindLlamaRPC:
		return "llama.cpp RPC server"
	case KindLMStudio:
		return "LM Studio"
	case KindVLLM:
		return "vLLM"
	case KindMLX:
		return "MLX server"
	case KindMCPInspector:
		return "MCP Inspector"
	}
	if s, ok := SocketOnly[kind]; ok {
		return s.Name
	}
	return kind
}

// Options are the user's choices for a run.
type Options struct {
	// Deep runs active probes that load models and send prompts (needle
	// test, tool-call probe). Off by default.
	Deep bool
	// VerifySources hashes model files and compares them, and their chat
	// templates, with the source repository on Hugging Face. It reads
	// large files and uses the network, so it is opt-in.
	VerifySources bool
	// MCPTools starts configured stdio MCP servers to list their tools.
	// Fineprint asks before doing so.
	MCPTools bool
	// Offline disables every network request except to loopback.
	Offline bool
	// NoSuggestions hides next steps that point to hosted services.
	NoSuggestions bool
	// Endpoints are extra runtime URLs to probe (for custom ports).
	Endpoints []string
	// PackDirs are folders holding check packs, one sub-folder per pack.
	PackDirs []string
	// Router asks the home router (UPnP) which ports it forwards to this
	// computer. It uses the local network, so it is opt-in.
	Router bool
	// ContextTokens is the context length the user wants. The memory-fit
	// estimate uses it. Zero means DefaultContextTokens.
	ContextTokens int
}

// DefaultContextTokens is the context length assumed when the user names
// none.
const DefaultContextTokens = 8192

// WantedContext returns ContextTokens or its default.
func (o Options) WantedContext() int {
	if o.ContextTokens > 0 {
		return o.ContextTokens
	}
	return DefaultContextTokens
}

// Process is a running process that discovery found relevant.
type Process struct {
	PID     int32    `json:"pid"`
	Name    string   `json:"name"`
	Exe     string   `json:"exe,omitempty"`
	Cmdline []string `json:"cmdline,omitempty"`
}

// Flag returns the value of a command-line flag (--name value or
// --name=value) and whether it was present. vLLM and SGLang also accept
// --some_name for --some-name.
func (p *Process) Flag(names ...string) (string, bool) {
	if p == nil {
		return "", false
	}
	for i, a := range p.Cmdline {
		name, value, joined := strings.Cut(a, "=")
		name = FlagName(name)
		for _, n := range names {
			if name == n && !joined {
				if i+1 < len(p.Cmdline) && !strings.HasPrefix(p.Cmdline[i+1], "-") {
					return p.Cmdline[i+1], true
				}
				return "", true
			}
			if name == n {
				return value, true
			}
		}
	}
	return "", false
}

// TerminalSessions is the folder in the home folder where Terminal on macOS
// keeps the history of each window.
const TerminalSessions = ".zsh_sessions"

// FlagName is the usual spelling of a command-line option.
func FlagName(s string) string {
	if !strings.HasPrefix(s, "-") {
		return s
	}
	return strings.ReplaceAll(s, "_", "-")
}

// Listener is a listening TCP socket.
type Listener struct {
	IP      string `json:"ip"`
	Port    int    `json:"port"`
	PID     int32  `json:"pid,omitempty"`
	Process string `json:"process,omitempty"`
}

// Loopback reports whether the socket only accepts local connections.
func (l Listener) Loopback() bool {
	ip := net.ParseIP(l.IP)
	return ip != nil && ip.IsLoopback()
}

// Wildcard reports whether the socket listens on every interface.
func (l Listener) Wildcard() bool {
	ip := net.ParseIP(l.IP)
	return ip != nil && ip.IsUnspecified()
}

// Addr formats the listener as host:port.
func (l Listener) Addr() string { return net.JoinHostPort(l.IP, strconv.Itoa(l.Port)) }

// Runtime is one local AI runtime that discovery found, running or not.
type Runtime struct {
	Kind string `json:"kind"`
	// Endpoint is the loopback base URL Fineprint used, e.g.
	// http://127.0.0.1:11434.
	Endpoint  string     `json:"endpoint,omitempty"`
	Version   string     `json:"version,omitempty"`
	Reachable bool       `json:"reachable"`
	Error     string     `json:"error,omitempty"`
	Process   *Process   `json:"process,omitempty"`
	Listeners []Listener `json:"listeners,omitempty"`
	// Installed is true when the runtime was found on disk but may not be
	// running.
	Installed bool `json:"installed"`
}

// Running reports whether a process or an answering endpoint was found.
func (r *Runtime) Running() bool { return r.Reachable || r.Process != nil || len(r.Listeners) > 0 }

// Model is a model file found on disk.
type Model struct {
	Runtime string `json:"runtime"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	// Repo is the source repository when the folder layout reveals it
	// (Hugging Face cache, LM Studio publisher/repo folders).
	Repo     string `json:"repo,omitempty"`
	Revision string `json:"revision,omitempty"`
	// File is the file name inside Repo.
	File string `json:"file,omitempty"`
}

// Env is everything a check may read. It is built once per run by the
// discover package; tests build it by hand.
type Env struct {
	OS        string
	Arch      string
	Home      string
	StateDir  string
	Options   Options
	Runtimes  []*Runtime
	Listeners []Listener
	Processes []Process
	Models    []Model
	MCP       []mcpconf.Config
	// HistoryFiles are shell history files to scan for secrets.
	HistoryFiles []string
	// EnvFiles are .env-style files to scan for secrets.
	EnvFiles []string
	Hardware hw.Info
	// HTTP is used for loopback runtime APIs. Remote is used for the
	// network (Hugging Face, OSV) and is nil when Offline.
	HTTP   *http.Client
	Remote *http.Client
	Now    func() time.Time
	// Confirm asks the user a yes/no question. Nil means "no".
	Confirm func(question string, details []string) bool
	// Getenv reads the environment of the Fineprint process.
	Getenv func(string) string
}

// RuntimesOf returns the runtimes of one kind.
func (e *Env) RuntimesOf(kind string) []*Runtime {
	var out []*Runtime
	for _, r := range e.Runtimes {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}
