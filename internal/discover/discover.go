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

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
	"github.com/threeum-cloud/local-ai-doctor/internal/hw"
	"github.com/threeum-cloud/local-ai-doctor/internal/mcpconf"
	rt "github.com/threeum-cloud/local-ai-doctor/internal/runtime"
)

// Default ports per runtime.
var defaultPorts = map[string][]int{
	doctor.KindOllama:       {11434},
	doctor.KindLlamaServer:  {8080},
	doctor.KindLlamaRPC:     {50052},
	doctor.KindLMStudio:     {1234},
	doctor.KindVLLM:         {8000},
	doctor.KindMLX:          {8080},
	doctor.KindMCPInspector: {6274, 6277},
}

// Discoverer gathers the environment. Its function fields let tests
// replace the operating system.
type Discoverer struct {
	OS      string
	Arch    string
	Home    string
	Getenv  func(string) string
	HTTP    *http.Client
	Options doctor.Options

	ListProcesses func(ctx context.Context) ([]doctor.Process, error)
	ListListeners func(ctx context.Context) ([]doctor.Listener, error)
	DetectHW      func(ctx context.Context) hw.Info
}

// New returns a Discoverer for the current machine.
func New(opts doctor.Options) (*Discoverer, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &Discoverer{
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		Home:          home,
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
				return nil, errors.New("aidoctor only connects to loopback addresses for runtime checks")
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
func (d *Discoverer) Run(ctx context.Context) (*doctor.Env, error) {
	env := &doctor.Env{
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
	byPID := map[int32]*doctor.Process{}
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
func KindOfProcess(p doctor.Process) string {
	name := strings.ToLower(strings.TrimSuffix(p.Name, ".exe"))
	cmd := strings.ToLower(strings.Join(p.Cmdline, " "))
	switch {
	case name == "ollama" || name == "ollama app" || strings.HasPrefix(name, "ollama_llama_server"):
		return doctor.KindOllama
	case name == "llama-server":
		return doctor.KindLlamaServer
	case name == "rpc-server" || name == "ggml-rpc-server" || name == "llama-rpc-server":
		return doctor.KindLlamaRPC
	case name == "lm studio" || name == "lmstudio" || name == "lms" || strings.Contains(cmd, "lm studio.app") || strings.Contains(cmd, "lm-studio"):
		return doctor.KindLMStudio
	case strings.Contains(cmd, "vllm serve") || strings.Contains(cmd, "vllm.entrypoints"):
		return doctor.KindVLLM
	case strings.Contains(cmd, "mlx_lm.server") || strings.Contains(cmd, "mlx_lm server") || strings.Contains(cmd, "mlx-lm.server"):
		return doctor.KindMLX
	case strings.Contains(cmd, "@modelcontextprotocol/inspector") || strings.Contains(cmd, "mcp-inspector"):
		return doctor.KindMCPInspector
	}
	return ""
}

func relevantProcesses(all []doctor.Process) []doctor.Process {
	var out []doctor.Process
	for _, p := range all {
		if KindOfProcess(p) != "" {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out
}

func (d *Discoverer) findRuntimes(ctx context.Context, env *doctor.Env, byPID map[int32]*doctor.Process) []*doctor.Runtime {
	byKind := map[string]*doctor.Runtime{}
	get := func(kind string) *doctor.Runtime {
		if r, ok := byKind[kind]; ok {
			return r
		}
		r := &doctor.Runtime{Kind: kind}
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
	// 2. well-known ports owned by unknown processes (containers, other users)
	for kind, ports := range defaultPorts {
		for _, l := range env.Listeners {
			if _, known := byPID[l.PID]; known {
				continue
			}
			for _, port := range ports {
				if l.Port == port && (kind != doctor.KindMLX) {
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
		keepRPC := kind == doctor.KindLlamaRPC && len(r.Listeners) > 0
		if r.Process == nil && !r.Reachable && !keepRPC {
			delete(byKind, kind)
		}
	}
	// 4. default ports with nothing found yet (for example Docker
	// Desktop, which hides the owning process)
	for _, kind := range []string{doctor.KindOllama, doctor.KindLMStudio, doctor.KindVLLM, doctor.KindLlamaServer} {
		if _, ok := byKind[kind]; ok {
			continue
		}
		r := &doctor.Runtime{Kind: kind}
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
		doctor.KindOllama:   filepath.Join(d.Home, ".ollama"),
		doctor.KindLMStudio: filepath.Join(d.Home, ".lmstudio"),
	} {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			get := byKind[kind]
			if get == nil {
				get = &doctor.Runtime{Kind: kind}
				byKind[kind] = get
			}
			get.Installed = true
		}
	}
	out := make([]*doctor.Runtime, 0, len(byKind))
	for _, r := range byKind {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}

func isServerProcess(kind string, p *doctor.Process) bool {
	if kind == doctor.KindOllama {
		// prefer "ollama serve" over the menu-bar app or runners
		for _, a := range p.Cmdline {
			if a == "serve" {
				return true
			}
		}
	}
	return false
}

func hasListener(ls []doctor.Listener, l doctor.Listener) bool {
	for _, x := range ls {
		if x.IP == l.IP && x.Port == l.Port {
			return true
		}
	}
	return false
}

// candidatePorts lists loopback ports to probe for a runtime: its own
// listening sockets first, then its defaults.
func candidatePorts(r *doctor.Runtime, kind string) []int {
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

func (d *Discoverer) probe(ctx context.Context, r *doctor.Runtime, kind string) {
	if kind == doctor.KindLlamaRPC || kind == doctor.KindMCPInspector {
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
	case doctor.KindOllama:
		return c.OllamaVersion(ctx)
	case doctor.KindLlamaServer:
		p, err := c.LlamaProps(ctx)
		if err != nil {
			return "", err
		}
		if p.BuildInfo == "" && p.Ctx() == 0 {
			return "", errors.New("not a llama.cpp server")
		}
		return p.Build(), nil
	case doctor.KindLMStudio:
		_, err := c.LMStudioModels(ctx)
		return "", err
	case doctor.KindVLLM:
		return c.VLLMVersion(ctx)
	default:
		_, err := c.Models(ctx)
		return "", err
	}
}

// classify probes a user-supplied endpoint and works out which runtime it
// is. Only loopback endpoints are accepted.
func (d *Discoverer) classify(ctx context.Context, ep string) *doctor.Runtime {
	u, err := url.Parse(ep)
	if err != nil || u.Host == "" {
		return nil
	}
	base := u.Scheme + "://" + u.Host
	c := rt.New(base, d.HTTP)
	for _, kind := range []string{doctor.KindOllama, doctor.KindLlamaServer, doctor.KindVLLM, doctor.KindLMStudio, doctor.KindMLX} {
		if v, err := identify(ctx, c, kind); err == nil {
			return &doctor.Runtime{Kind: kind, Endpoint: base, Version: v, Reachable: true}
		}
	}
	return &doctor.Runtime{Kind: "unknown", Endpoint: base, Error: "did not answer like a known runtime"}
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
