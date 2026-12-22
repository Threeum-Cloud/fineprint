// Package discover builds the Env that checks read: running runtimes,
// listening sockets, model files, MCP client configs and the hardware
// class. It only reads; the only network traffic is to loopback runtime
// endpoints.
package discover

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/hw"
	"github.com/threeum-cloud/fineprint/internal/mcpconf"
	rt "github.com/threeum-cloud/fineprint/internal/runtime"
	"github.com/threeum-cloud/fineprint/internal/state"
)

// Default ports per runtime.
var defaultPorts = map[string][]int{
	core.KindOllama:       {11434},
	core.KindLlamaServer:  {8080},
	core.KindLlamaRPC:     {50052},
	core.KindLMStudio:     {1234},
	core.KindVLLM:         {8000},
	core.KindMLX:          {8080},
	core.KindMCPInspector: {6274, 6277},
}

// Discoverer gathers the environment. Its function fields let tests
// replace the operating system.
type Discoverer struct {
	OS      string
	Arch    string
	Home    string
	Getenv  func(string) string
	HTTP    *http.Client
	Options core.Options

	ListProcesses func(ctx context.Context) ([]core.Process, error)
	ListListeners func(ctx context.Context) ([]core.Listener, error)
	DetectHW      func(ctx context.Context) hw.Info
}

// New returns a Discoverer for the current machine.
func New(opts core.Options) (*Discoverer, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &Discoverer{
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		Home:          state.Home(os.Getenv, home),
		Getenv:        os.Getenv,
		HTTP:          LoopbackClient(4 * time.Second),
		Options:       opts,
		ListProcesses: systemProcesses,
		ListListeners: systemListeners,
		DetectHW:      hw.Detect,
	}, nil
}

// LoopbackClient returns an HTTP client that refuses to connect anywhere
// except loopback addresses, ignores proxy settings, and does not follow
// redirects off loopback.
func LoopbackClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ip := net.ParseIP(host)
			if host == "localhost" {
				ip = net.IPv4(127, 0, 0, 1)
				addr = net.JoinHostPort(ip.String(), addr[strings.LastIndexByte(addr, ':')+1:])
			}
			if ip == nil || !ip.IsLoopback() {
				return nil, errors.New("fineprint only connects to loopback addresses for runtime checks")
			}
			return dialer.DialContext(ctx, network, addr)
		},
		MaxIdleConns:        8,
		IdleConnTimeout:     10 * time.Second,
		TLSHandshakeTimeout: 2 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if ip := net.ParseIP(req.URL.Hostname()); ip == nil || !ip.IsLoopback() {
				return errors.New("redirect away from loopback refused")
			}
			return nil
		},
	}
}

// Run builds the Env.
func (d *Discoverer) Run(ctx context.Context) (*core.Env, error) {
	env := &core.Env{
		OS:      d.OS,
		Arch:    d.Arch,
		Home:    d.Home,
		Options: d.Options,
		HTTP:    d.HTTP,
		Now:     time.Now,
		Getenv:  d.Getenv,
	}
	procs, _ := d.ListProcesses(ctx)
	lis, _ := d.ListListeners(ctx)
	env.Processes = relevantProcesses(procs)
	env.Listeners = lis
	byPID := map[int32]*core.Process{}
	for i := range env.Processes {
		byPID[env.Processes[i].PID] = &env.Processes[i]
	}
	for i := range env.Listeners {
		if p, ok := byPID[env.Listeners[i].PID]; ok && env.Listeners[i].Process == "" {
			env.Listeners[i].Process = p.Name
		}
	}
	env.Runtimes = d.findRuntimes(ctx, env, byPID)
	env.Models = d.findModels()
	env.MCP = mcpconf.Discover(mcpconf.Paths{OS: d.OS, Home: d.Home, AppData: d.Getenv("APPDATA")})
	env.HistoryFiles = existing(d.historyFiles())
	env.EnvFiles = existing([]string{filepath.Join(d.Home, ".env")})
	if d.DetectHW != nil {
		env.Hardware = d.DetectHW(ctx)
	} else {
		env.Hardware = hw.Info{OS: d.OS, Arch: d.Arch, GPUVendor: hw.VendorUnknown}
	}
	return env, nil
}

// KindOfProcess classifies a process by name and command line.
func KindOfProcess(p core.Process) string {
	name := strings.ToLower(strings.TrimSuffix(p.Name, ".exe"))
	cmd := strings.ToLower(strings.Join(p.Cmdline, " "))
	switch {
	case name == "ollama" || name == "ollama app" || strings.HasPrefix(name, "ollama_llama_server"):
		return core.KindOllama
	case name == "llama-server":
		return core.KindLlamaServer
	case name == "rpc-server" || name == "ggml-rpc-server" || name == "llama-rpc-server":
		return core.KindLlamaRPC
	case name == "lm studio" || name == "lmstudio" || name == "lms" || strings.Contains(cmd, "lm studio.app") || strings.Contains(cmd, "lm-studio"):
		return core.KindLMStudio
	case strings.Contains(cmd, "vllm serve") || strings.Contains(cmd, "vllm.entrypoints"):
		return core.KindVLLM
	case strings.Contains(cmd, "mlx_lm.server") || strings.Contains(cmd, "mlx_lm server") || strings.Contains(cmd, "mlx-lm.server"):
		return core.KindMLX
	case strings.Contains(cmd, "@modelcontextprotocol/inspector") || strings.Contains(cmd, "mcp-inspector"):
		return core.KindMCPInspector
	}
	return socketOnlyKind(name, p.Cmdline)
}

// socketOnlyKind recognizes the servers in core.SocketOnly. Names must match
// exactly or up to a separator, and command lines are read only for the
// interpreters that start these servers, so a file or folder that happens to
// share a name does not count.
func socketOnlyKind(name string, cmdline []string) string {
	is := func(s string, words ...string) bool {
		for _, w := range words {
			if s == w || strings.HasPrefix(s, w+"-") || strings.HasPrefix(s, w+"_") || strings.HasPrefix(s, w+".") {
				return true
			}
		}
		return false
	}
	switch {
	case is(name, "koboldcpp"):
		return core.KindKoboldCpp
	case is(name, "llamafile", "llamafiler") || strings.HasSuffix(name, ".llamafile"):
		return core.KindLlamafile
	case name == "local-ai" || name == "localai":
		return core.KindLocalAI
	case name == "gpt4all" || name == "chat" && len(cmdline) > 0 && strings.Contains(strings.ToLower(cmdline[0]), "gpt4all"):
		return core.KindGPT4All
	case name == "jan":
		return core.KindJan
	case is(name, "mistralrs"):
		return core.KindMistralRS
	case name == "text-generation-launcher" || name == "text-generation-router":
		return core.KindTGI
	}
	if !is(name, "python", "python3", "uv", "sglang") {
		return ""
	}
	// The script or module is among the first arguments; what follows
	// belongs to it.
	for _, arg := range cmdline[:min(len(cmdline), 5)] {
		parts := strings.FieldsFunc(strings.ToLower(arg), func(r rune) bool { return r == '/' || r == '\\' })
		for i, part := range parts {
			last := i == len(parts)-1
			switch {
			case last && (part == "sglang" || part == "sglang.launch_server"):
				return core.KindSGLang
			case last && part == "koboldcpp.py":
				return core.KindKoboldCpp
			case !last && part == "tabbyapi" && strings.HasSuffix(parts[len(parts)-1], ".py"):
				return core.KindTabbyAPI
			case !last && part == "text-generation-webui" && parts[len(parts)-1] == "server.py":
				return core.KindTextGenWebUI
			}
		}
	}
	return ""
}

func relevantProcesses(all []core.Process) []core.Process {
	var out []core.Process
	for _, p := range all {
		if KindOfProcess(p) != "" {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out
}

func (d *Discoverer) findRuntimes(ctx context.Context, env *core.Env, byPID map[int32]*core.Process) []*core.Runtime {
	byKind := map[string]*core.Runtime{}
	get := func(kind string) *core.Runtime {
		if r, ok := byKind[kind]; ok {
			return r
		}
		r := &core.Runtime{Kind: kind}
		byKind[kind] = r
		return r
	}
	// 1. processes and the sockets they own
	for i := range env.Processes {
		p := &env.Processes[i]
		kind := KindOfProcess(*p)
		r := get(kind)
		if r.Process == nil || isServerProcess(kind, p) {
			r.Process = p
		}
		for _, l := range env.Listeners {
			if l.PID == p.PID && !hasListener(r.Listeners, l) {
				r.Listeners = append(r.Listeners, l)
			}
		}
	}
	// An app such as Jan or GPT4All is a server only while it listens.
	for kind, r := range byKind {
		if _, ok := core.SocketOnly[kind]; ok && len(r.Listeners) == 0 {
			if _, asked := r.Process.Flag("--host", "--hostname"); !asked {
				delete(byKind, kind)
			}
		}
	}
	// 2. well-known ports owned by unknown processes (containers, other users)
	for kind, ports := range defaultPorts {
		for _, l := range env.Listeners {
			if _, known := byPID[l.PID]; known {
				continue
			}
			for _, port := range ports {
				if l.Port == port && (kind != core.KindMLX) {
					// an unclaimed socket on a default port is only attached
					// if the endpoint answers like that runtime (checked below)
					r := get(kind)
					if !hasListener(r.Listeners, l) {
						r.Listeners = append(r.Listeners, l)
					}
				}
			}
		}
	}
	// 3. probe endpoints on loopback
	if host := d.Getenv("OLLAMA_HOST"); host != "" {
		if u := ollamaHostURL(host); u != "" {
			d.Options.Endpoints = append(d.Options.Endpoints, u)
		}
	}
	for kind, r := range byKind {
		d.probe(ctx, r, kind)
	}
	// unclaimed default-port sockets that don't answer as that runtime are
	// dropped again
	for kind, r := range byKind {
		keepRPC := kind == core.KindLlamaRPC && len(r.Listeners) > 0
		if r.Process == nil && !r.Reachable && !keepRPC {
			delete(byKind, kind)
		}
	}
	// 4. default ports with nothing found yet (for example Docker
	// Desktop, which hides the owning process)
	for _, kind := range []string{core.KindOllama, core.KindLMStudio, core.KindVLLM, core.KindLlamaServer} {
		if _, ok := byKind[kind]; ok {
			continue
		}
		r := &core.Runtime{Kind: kind}
		d.probe(ctx, r, kind)
		if r.Reachable {
			byKind[kind] = r
		}
	}
	// 5. extra endpoints given by the user
	for _, ep := range d.Options.Endpoints {
		if r := d.classify(ctx, ep); r != nil {
			if existing, ok := byKind[r.Kind]; ok && existing.Reachable {
				continue
			}
			byKind[r.Kind] = r
		}
	}
	// 6. installed but not running
	for kind, dir := range map[string]string{
		core.KindOllama:   filepath.Join(d.Home, ".ollama"),
		core.KindLMStudio: filepath.Join(d.Home, ".lmstudio"),
	} {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			get := byKind[kind]
			if get == nil {
				get = &core.Runtime{Kind: kind}
				byKind[kind] = get
			}
			get.Installed = true
		}
	}
	out := make([]*core.Runtime, 0, len(byKind))
	for _, r := range byKind {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}

func isServerProcess(kind string, p *core.Process) bool {
	if kind == core.KindOllama {
		// prefer "ollama serve" over the menu-bar app or runners
		for _, a := range p.Cmdline {
			if a == "serve" {
				return true
			}
		}
	}
	return false
}

func hasListener(ls []core.Listener, l core.Listener) bool {
	for _, x := range ls {
		if x.IP == l.IP && x.Port == l.Port {
			return true
		}
	}
	return false
}

// candidatePorts lists loopback ports to probe for a runtime: its own
// listening sockets first, then its defaults.
func candidatePorts(r *core.Runtime, kind string) []int {
	var ports []int
	seen := map[int]bool{}
	for _, l := range r.Listeners {
		if !seen[l.Port] {
			seen[l.Port] = true
			ports = append(ports, l.Port)
		}
	}
	if p, ok := r.Process.Flag("--port"); ok {
		if n, err := strconv.Atoi(p); err == nil && !seen[n] {
			seen[n] = true
			ports = append(ports, n)
		}
	}
	for _, p := range defaultPorts[kind] {
		if !seen[p] {
			seen[p] = true
			ports = append(ports, p)
		}
	}
	return ports
}

func (d *Discoverer) probe(ctx context.Context, r *core.Runtime, kind string) {
	if _, socketOnly := core.SocketOnly[kind]; socketOnly || kind == core.KindLlamaRPC || kind == core.KindMCPInspector {
		return // no HTTP API to identify; sockets and flags are enough
	}
	var lastErr error
	for _, port := range candidatePorts(r, kind) {
		base := "http://127.0.0.1:" + strconv.Itoa(port)
		version, err := identify(ctx, rt.New(base, d.HTTP), kind)
		if err == nil {
			r.Endpoint, r.Version, r.Reachable, r.Error = base, version, true, ""
			return
		}
		lastErr = err
	}
	if lastErr != nil && r.Process != nil {
		r.Error = lastErr.Error()
	}
}

// identify checks that the server at c is the expected runtime and returns
// its version when it reports one.
func identify(ctx context.Context, c *rt.Client, kind string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	switch kind {
	case core.KindOllama:
		return c.OllamaVersion(ctx)
	case core.KindLlamaServer:
		p, err := c.LlamaProps(ctx)
		if err != nil {
			return "", err
		}
		if p.BuildInfo == "" && p.Ctx() == 0 {
			return "", errors.New("not a llama.cpp server")
		}
		return p.Build(), nil
	case core.KindLMStudio:
		_, err := c.LMStudioModels(ctx)
		return "", err
	case core.KindVLLM:
		return c.VLLMVersion(ctx)
	default:
		_, err := c.Models(ctx)
		return "", err
	}
}

// classify probes a user-supplied endpoint and works out which runtime it
// is. Only loopback endpoints are accepted.
func (d *Discoverer) classify(ctx context.Context, ep string) *core.Runtime {
	u, err := url.Parse(ep)
	if err != nil || u.Host == "" {
		return nil
	}
	base := u.Scheme + "://" + u.Host
	c := rt.New(base, d.HTTP)
	for _, kind := range []string{core.KindOllama, core.KindLlamaServer, core.KindVLLM, core.KindLMStudio, core.KindMLX} {
		if v, err := identify(ctx, c, kind); err == nil {
			return &core.Runtime{Kind: kind, Endpoint: base, Version: v, Reachable: true}
		}
	}
	return &core.Runtime{Kind: "unknown", Endpoint: base, Error: "did not answer like a known runtime"}
}

// ollamaHostURL turns an OLLAMA_HOST value into a loopback probe URL. A
// wildcard bind (0.0.0.0) is probed on 127.0.0.1.
func ollamaHostURL(v string) string {
	if !strings.Contains(v, "://") {
		v = "http://" + v
	}
	u, err := url.Parse(v)
	if err != nil {
		return ""
	}
	port := u.Port()
	if port == "" {
		port = "11434"
	}
	return "http://127.0.0.1:" + port
}

func (d *Discoverer) historyFiles() []string {
	h := d.Home
	files := []string{
		filepath.Join(h, ".bash_history"),
		filepath.Join(h, ".zsh_history"),
		filepath.Join(h, ".local", "share", "fish", "fish_history"),
	}
	if hf := d.Getenv("HISTFILE"); hf != "" {
		files = append(files, hf)
	}
	// Terminal on macOS keeps a copy of the history for each window.
	sessions, _ := filepath.Glob(filepath.Join(h, core.TerminalSessions, "*.history*"))
	files = append(files, sessions...)
	if d.OS == "windows" {
		appData := d.Getenv("APPDATA")
		if appData == "" {
			appData = filepath.Join(h, "AppData", "Roaming")
		}
		files = append(files, filepath.Join(appData, "Microsoft", "Windows", "PowerShell", "PSReadLine", "ConsoleHost_history.txt"))
	}
	return files
}

func existing(paths []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range paths {
		if seen[p] {
			continue
		}
		seen[p] = true
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			out = append(out, p)
		}
	}
	return out
}
