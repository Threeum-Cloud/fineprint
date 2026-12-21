package discover

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/hw"
)

func TestKindOfProcess(t *testing.T) {
	cases := map[string]core.Process{
		core.KindOllama:       {Name: "ollama", Cmdline: []string{"ollama", "serve"}},
		core.KindLlamaServer:  {Name: "llama-server"},
		core.KindLlamaRPC:     {Name: "rpc-server.exe"},
		core.KindVLLM:         {Name: "python3", Cmdline: []string{"python3", "-m", "vllm.entrypoints.openai.api_server"}},
		core.KindMLX:          {Name: "python", Cmdline: []string{"python", "-m", "mlx_lm.server"}},
		core.KindMCPInspector: {Name: "node", Cmdline: []string{"node", "/x/node_modules/@modelcontextprotocol/inspector/cli.js"}},
		core.KindLMStudio:     {Name: "LM Studio"},
		"":                    {Name: "python3", Cmdline: []string{"python3", "app.py"}},
	}
	for want, p := range cases {
		if got := KindOfProcess(p); got != want {
			t.Errorf("%+v: got %q, want %q", p, got, want)
		}
	}
}

func TestLoopbackClientRefusesOtherHosts(t *testing.T) {
	c := LoopbackClient(time.Second)
	resp, err := c.Get("http://192.0.2.1:11434/api/version")
	if err == nil {
		resp.Body.Close()
		t.Fatal("non-loopback request was allowed")
	}
}

func TestRunFindsRuntimesAndModels(t *testing.T) {
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/version" {
			w.Write([]byte(`{"version":"0.13.4"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer ollama.Close()
	_, portStr, _ := net.SplitHostPort(ollama.Listener.Addr().String())
	port, _ := strconv.Atoi(portStr)

	home := t.TempDir()
	// Ollama manifest + blob
	man := filepath.Join(home, ".ollama", "models", "manifests", "registry.ollama.ai", "library", "qwen3", "8b")
	os.MkdirAll(filepath.Dir(man), 0o755)
	b, _ := json.Marshal(map[string]any{"layers": []map[string]any{
		{"mediaType": "application/vnd.ollama.image.model", "digest": "sha256:abc", "size": 5},
		{"mediaType": "application/vnd.ollama.image.template", "digest": "sha256:def", "size": 1},
	}})
	os.WriteFile(man, b, 0o644)
	// LM Studio and the Hugging Face cache
	lm := filepath.Join(home, ".lmstudio", "models", "org", "Repo-GGUF", "m-Q4_K_M.gguf")
	os.MkdirAll(filepath.Dir(lm), 0o755)
	os.WriteFile(lm, []byte("GGUF"), 0o644)
	hf := filepath.Join(home, ".cache", "huggingface", "hub", "models--org2--Other-GGUF", "snapshots", "rev1", "q8", "o-Q8_0.gguf")
	os.MkdirAll(filepath.Dir(hf), 0o755)
	os.WriteFile(hf, []byte("GGUF"), 0o644)
	os.WriteFile(filepath.Join(home, ".zsh_history"), []byte("ls\n"), 0o600)

	d := &Discoverer{
		OS: "linux", Arch: "amd64", Home: home, Getenv: func(string) string { return "" },
		HTTP: LoopbackClient(2 * time.Second),
		ListProcesses: func(context.Context) ([]core.Process, error) {
			return []core.Process{{PID: 10, Name: "ollama", Cmdline: []string{"ollama", "serve"}}, {PID: 11, Name: "bash"}}, nil
		},
		ListListeners: func(context.Context) ([]core.Listener, error) {
			return []core.Listener{{IP: "127.0.0.1", Port: port, PID: 10}, {IP: "0.0.0.0", Port: 22, PID: 1}}, nil
		},
		DetectHW: func(context.Context) hw.Info { return hw.Info{OS: "linux", GPUVendor: hw.VendorNone} },
	}
	env, err := d.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ol *core.Runtime
	for _, r := range env.Runtimes {
		if r.Kind == core.KindOllama {
			ol = r
		}
	}
	if ol == nil || !ol.Reachable || ol.Version != "0.13.4" || !ol.Installed {
		t.Fatalf("ollama = %+v", ol)
	}
	if len(env.Processes) != 1 {
		t.Errorf("irrelevant processes kept: %+v", env.Processes)
	}
	byName := map[string]core.Model{}
	for _, m := range env.Models {
		byName[m.Name] = m
	}
	if m := byName["qwen3:8b"]; m.Runtime != core.KindOllama || filepath.Base(m.Path) != "sha256-abc" {
		t.Errorf("ollama model = %+v", m)
	}
	if m := byName["org/Repo-GGUF/m-Q4_K_M.gguf"]; m.Repo != "org/Repo-GGUF" || m.File != "m-Q4_K_M.gguf" {
		t.Errorf("lm studio model = %+v", m)
	}
	if m := byName["org2/Other-GGUF/q8/o-Q8_0.gguf"]; m.Repo != "org2/Other-GGUF" || m.Revision != "rev1" || m.File != "q8/o-Q8_0.gguf" {
		t.Errorf("hf model = %+v", m)
	}
	if len(env.HistoryFiles) != 1 {
		t.Errorf("history = %v", env.HistoryFiles)
	}
}

func TestKindOfSocketOnlyProcess(t *testing.T) {
	yes := map[string]core.Process{
		core.KindKoboldCpp:    {Name: "koboldcpp-linux-x64"},
		core.KindLlamafile:    {Name: "llava-v1.5.llamafile"},
		core.KindLocalAI:      {Name: "local-ai"},
		core.KindJan:          {Name: "Jan"},
		core.KindGPT4All:      {Name: "gpt4all"},
		core.KindMistralRS:    {Name: "mistralrs-server"},
		core.KindTGI:          {Name: "text-generation-launcher"},
		core.KindSGLang:       {Name: "python3.12", Cmdline: []string{"python3", "-m", "sglang.launch_server", "--port", "30000"}},
		core.KindTabbyAPI:     {Name: "python", Cmdline: []string{"python", "/home/x/tabbyAPI/main.py"}},
		core.KindTextGenWebUI: {Name: "python", Cmdline: []string{"python", "/opt/text-generation-webui/server.py", "--listen"}},
	}
	for want, p := range yes {
		if got := KindOfProcess(p); got != want {
			t.Errorf("%+v: got %q, want %q", p, got, want)
		}
		if _, ok := core.SocketOnly[want]; !ok {
			t.Errorf("%s has no entry in core.SocketOnly", want)
		}
	}
	if len(yes) != len(core.SocketOnly) {
		t.Errorf("%d kinds tested, %d known", len(yes), len(core.SocketOnly))
	}
	for _, p := range []core.Process{
		{Name: "janitor"},
		{Name: "chat"},
		{Name: "python3", Cmdline: []string{"python3", "train.py", "--data", "/data/sglang/notes.txt"}},
		{Name: "python3", Cmdline: []string{"python3", "/opt/text-generation-webui/download-model.py"}},
		{Name: "vim", Cmdline: []string{"vim", "/home/x/koboldcpp.py"}},
	} {
		if got := KindOfProcess(p); got != "" {
			t.Errorf("%+v taken for %q", p, got)
		}
	}
}

func TestAppsWithoutServerAreNotRuntimes(t *testing.T) {
	d := &Discoverer{
		OS: "linux", Home: t.TempDir(), Getenv: func(string) string { return "" }, HTTP: LoopbackClient(time.Second),
		ListProcesses: func(context.Context) ([]core.Process, error) {
			return []core.Process{{PID: 1, Name: "Jan"}, {PID: 2, Name: "koboldcpp"}}, nil
		},
		ListListeners: func(context.Context) ([]core.Listener, error) {
			return []core.Listener{{IP: "0.0.0.0", Port: 5001, PID: 2}}, nil
		},
	}
	env, err := d.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, r := range env.Runtimes {
		found[r.Kind] = true
	}
	if found[core.KindJan] || !found[core.KindKoboldCpp] {
		t.Errorf("runtimes = %v", found)
	}
}
