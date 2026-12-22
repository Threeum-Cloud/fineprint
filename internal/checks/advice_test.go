package checks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/hw"
	rt "github.com/threeum-cloud/fineprint/internal/runtime"
)

type loaded struct {
	name             string
	fixed            int64 // weights and buffers
	context, trained int
	vram             int64 // 0: all of it, -1: none
	params           string
}

// 40 layers, 8 key/value heads of 128 values: 163,840 bytes per token.
const testPerToken = 163_840

func ollamaWith(t *testing.T, models ...loaded) (*core.Env, *core.Runtime) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ps":
			var out []map[string]any
			for _, m := range models {
				size := m.fixed + testPerToken*int64(m.context)
				vram := m.vram
				if vram == 0 {
					vram = size
				}
				vram = max(vram, 0)
				out = append(out, map[string]any{"name": m.name, "size": size, "size_vram": vram, "context_length": m.context})
			}
			json.NewEncoder(w).Encode(map[string]any{"models": out})
		case "/api/show":
			var req struct{ Model string }
			json.NewDecoder(r.Body).Decode(&req)
			for _, m := range models {
				if m.name == req.Model {
					json.NewEncoder(w).Encode(map[string]any{"parameters": m.params, "model_info": map[string]any{
						"general.architecture": "llama", "llama.context_length": m.trained, "llama.block_count": 40, "llama.attention.head_count": 40,
						"llama.attention.head_count_kv": 8, "llama.attention.key_length": 128, "llama.attention.value_length": 128}})
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	noSystemUnits(t)
	env := newEnv(t)
	put(t, filepath.Join(SystemdUnitDirs[0], "ollama.service"), "[Service]\n")
	env.Hardware = hw.Info{GPUVendor: hw.VendorNVIDIA, GPUMemoryBytes: 16 << 30} // limit: 16.3e9
	r := &core.Runtime{Kind: core.KindOllama, Endpoint: s.URL, Reachable: true}
	env.Runtimes = []*core.Runtime{r}
	return env, r
}

func settings(f core.Finding) string {
	var out []string
	if f.Fix != nil {
		for _, c := range f.Fix.Changes {
			if c.Kind == core.WriteFile {
				_, v, _ := strings.Cut(c.Content, "Environment=")
				out = append(out, strings.Trim(strings.TrimSpace(v), `"`))
			}
		}
	}
	return strings.Join(out, " ")
}

// The two memory checks must agree: never "raise the context" for a model
// that already does not fit.
func TestMemoryAdvice(t *testing.T) {
	cases := []struct {
		name         string
		models       []loaded
		trunc, spill string // settings of the fix, or "-" for no finding
		says         string
	}{
		{"room for more", []loaded{{name: "a", fixed: 5e9, context: 4096, trained: 131072}},
			"OLLAMA_CONTEXT_LENGTH=16384", "-", ""},
		{"room only with a compact cache", []loaded{{name: "a", fixed: 14.2e9, context: 4096, trained: 131072}},
			"OLLAMA_CONTEXT_LENGTH=16384 OLLAMA_KV_CACHE_TYPE=q8_0", "-", ""},
		{"room for a little more", []loaded{{name: "a", fixed: 15.4e9, context: 4096, trained: 131072}},
			"OLLAMA_CONTEXT_LENGTH=10240 OLLAMA_KV_CACHE_TYPE=q8_0", "-", ""},
		{"model too large for the card", []loaded{{name: "a", fixed: 20e9, context: 4096, trained: 131072, vram: 15e9}},
			"", "", "a version of about 13.9 GB or less leaves room for 16,384 tokens"},
		{"too much context", []loaded{{name: "a", fixed: 10e9, context: 40960, trained: 40960, vram: 14e9}},
			"-", "OLLAMA_KV_CACHE_TYPE=q8_0", ""},
		{"far too much context", []loaded{{name: "a", fixed: 12e9, context: 131072, trained: 131072, vram: 14e9}},
			"-", "OLLAMA_CONTEXT_LENGTH=25600", ""},
		{"another loaded model limits the shared setting", []loaded{
			{name: "a", fixed: 3e9, context: 4096, trained: 131072},
			{name: "b", fixed: 12e9, context: 4096, trained: 131072}},
			"OLLAMA_CONTEXT_LENGTH=7168 OLLAMA_KV_CACHE_TYPE=q8_0", "-", ""},
		{"another model has no room for a longer context", []loaded{
			{name: "a", fixed: 1e9, context: 4096, trained: 131072},
			{name: "b", fixed: 15.9e9, context: 4096, trained: 131072, vram: 14e9}},
			"", "", ""},
		{"another model keeps its own context", []loaded{
			{name: "a", fixed: 3e9, context: 4096, trained: 131072},
			{name: "b", fixed: 9e9, context: 4096, trained: 131072, params: "num_ctx 4096"}},
			"OLLAMA_CONTEXT_LENGTH=16384", "-", ""},
		{"crowded out by another model", []loaded{
			{name: "a", fixed: 9e9, context: 32768, trained: 32768, vram: 6e9},
			{name: "b", fixed: 9e9, context: 16384, trained: 32768}},
			"-", "", "it fits on the GPU by itself, but b is loaded too"},
		{"the model sets its own context", []loaded{{name: "a", fixed: 5e9, context: 4096, trained: 131072, params: "num_ctx 4096"}},
			"", "-", ""},
		{"nearly as long as the card allows", []loaded{{name: "a", fixed: 15.4e9, context: 9216, trained: 131072, vram: 16.9e9}},
			"-", "-", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env, _ := ollamaWith(t, c.models...)
			check := func(fs []core.Finding, id, want string) {
				t.Helper()
				for _, f := range fs {
					if f.ID != id {
						continue
					}
					if want == "-" {
						t.Fatalf("unexpected finding: %s", dump([]core.Finding{f}))
					}
					if got := settings(f); got != want {
						t.Errorf("%s fix sets %q, want %q\n%s", id, got, want, dump([]core.Finding{f}))
					}
					if f.Fix == nil || f.Fix.Summary == "" {
						t.Errorf("%s does not say what to do", id)
					}
					if c.says != "" && !strings.Contains(strings.Join(f.Evidence, "\n"), c.says) {
						t.Errorf("%s evidence does not say %q: %q", id, c.says, f.Evidence)
					}
					return
				}
				if want != "-" {
					t.Errorf("no %s finding: %s", id, dump(fs))
				}
			}
			check(Truncation{}.Run(context.Background(), env), "trunc-01", c.trunc)
			check(Spill{}.Run(context.Background(), env), "spill-01", c.spill)
		})
	}
}

func TestMemPlanNeedsFacts(t *testing.T) {
	env := newEnv(t)
	env.Hardware = hw.Info{GPUVendor: hw.VendorNVIDIA, GPUMemoryBytes: 16 << 30}
	m := rt.OllamaRunning{Size: 1000, SizeVRAM: 1000}
	info := map[string]any{"general.architecture": "x", "x.block_count": 40.0, "x.attention.head_count": 40.0, "x.attention.key_length": 128.0}
	if newMemPlan(env, m, rt.OllamaShow{ModelInfo: info}, 4096, "", "") != nil {
		t.Error("a cache larger than the whole model cannot be right")
	}
	m.Size = 50e9
	if newMemPlan(env, m, rt.OllamaShow{ModelInfo: info}, 4096, "", "") == nil {
		t.Error("these facts are enough")
	}
	info["x.attention.head_count_kv"] = nil // Ollama left out a long list
	if newMemPlan(env, m, rt.OllamaShow{ModelInfo: info}, 4096, "", "") != nil {
		t.Error("an unknown head count must not be guessed")
	}
	if newMemPlan(newEnv(t), m, rt.OllamaShow{}, 4096, "", "") != nil {
		t.Error("no GPU, no plan")
	}
}

func TestWebsites(t *testing.T) {
	serve := func(allow string, status int) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch allow {
			case "echo":
				w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
			case "":
			default:
				w.Header().Set("Access-Control-Allow-Origin", allow)
			}
			w.WriteHeader(status)
		}))
		t.Cleanup(s.Close)
		return s
	}
	run := func(kind, version, allow string, status int, args ...string) []core.Finding {
		noSystemUnits(t)
		env := newEnv(t)
		env.Runtimes = []*core.Runtime{{Kind: kind, Version: version, Endpoint: serve(allow, status).URL, Reachable: true, Process: &core.Process{Cmdline: append([]string{kind}, args...)}}}
		return Websites{}.Run(context.Background(), env)
	}
	only(t, run(core.KindOllama, "1", "*", 200), "web-01/attention")
	only(t, run(core.KindOllama, "1", "", 200), "web-ok/working")
	only(t, run(core.KindOllama, "1", "http://localhost", 200), "web-ok/working")
	only(t, run(core.KindVLLM, "1", "*", 401), "web-ok/working")
	if fs := run(core.KindLlamaServer, "b13000", "*", 200, "--api-key", "x"); len(fs) != 0 {
		t.Errorf("a server with a key is not open: %s", dump(fs))
	}
	fs := run(core.KindLlamaServer, "b13000", "echo", 200, "-m", "my model.gguf")
	only(t, fs, "web-01/attention")
	if want := "llama.cpp -m 'my model.gguf' --cors-origins localhost"; fs[0].Fix.Command != want {
		t.Errorf("command = %q, want %q", fs[0].Fix.Command, want)
	}
	if old := run(core.KindLlamaServer, "b9000", "echo", 200)[0].Fix; old.Command != "" || !strings.Contains(old.Summary, "Update") {
		t.Errorf("a build without the option needs an update first: %+v", old)
	}
}

func TestWebsiteFixKeepsOtherOrigins(t *testing.T) {
	env, r := ollamaWith(t)
	put(t, filepath.Join(SystemdUnitDirs[0], "ollama.service"), "[Service]\nEnvironment=\"OLLAMA_ORIGINS=*,https://my.app,http://*\"\n")
	f := core.Finding{Fix: websiteFix(context.Background(), env, r)}
	if got := settings(f); got != "OLLAMA_ORIGINS=https://my.app" {
		t.Errorf("fix sets %q", got)
	}
}

func TestCloudModels(t *testing.T) {
	noSystemUnits(t)
	off := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/tags":
			w.Write([]byte(`{"models":[{"name":"a:1"},{"name":"big:cloud","remote_model":"big","remote_host":"https://ollama.com:443"}]}`))
		case r.URL.Path == "/api/status" && off != "":
			w.Write([]byte(`{"cloud":{"disabled":` + off + `}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	env := newEnv(t)
	env.Runtimes = []*core.Runtime{{Kind: core.KindOllama, Endpoint: s.URL, Reachable: true}}
	run := func() []core.Finding { return Cloud{}.Run(context.Background(), env) }
	fs := run()
	only(t, fs, "cloud-01/attention")
	if got := strings.Join(fs[0].Evidence, "|"); got != "your prompts to it are sent to ollama.com|big:cloud" {
		t.Errorf("evidence = %q", got)
	}
	if !fs[0].Fix.Decide {
		t.Error("using cloud models can be a choice, so --all must leave it alone")
	}
	off = "true"
	only(t, run(), "cloud-ok/working")
	off = "" // an older Ollama without /api/status
	put(t, filepath.Join(env.Home, ".ollama", "server.json"), `{"disable_ollama_cloud":true}`)
	only(t, run(), "cloud-ok/working")
}

func TestPromptLog(t *testing.T) {
	noSystemUnits(t)
	env := newEnv(t)
	env.Runtimes = []*core.Runtime{{Kind: core.KindOllama}}
	for value, want := range map[string]int{"": 0, "0": 0, "false": 0, "1": 1, "true": 1, "yes": 1} {
		put(t, filepath.Join(SystemdUnitDirs[0], "ollama.service"), "[Service]\nEnvironment=OLLAMA_DEBUG_LOG_REQUESTS="+value+"\n")
		if fs := (PromptLog{}).Run(context.Background(), env); len(fs) != want {
			t.Errorf("%q: %d findings, want %d", value, len(fs), want)
		}
	}
}

func TestRestartCommand(t *testing.T) {
	env := newEnv(t)
	key := fakeKey("sk-proj-", 40)
	p := &core.Process{Cmdline: []string{"/usr/bin/llama-server", "-m", "/models/it's here.gguf", "--host=0.0.0.0", "-c", "4096", "--api-key", "hunter2", "--alias", key, "--flash-attn"}}
	got := restartCommand(env, p, []string{"--host"}, "127.0.0.1")
	want := `/usr/bin/llama-server -m '/models/it'\''s here.gguf' --host 127.0.0.1 -c 4096 --api-key YOUR_KEY --alias YOUR_KEY --flash-attn`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := restartCommand(env, p, []string{"-c", "--ctx-size"}, ""); strings.Contains(got, "4096") {
		t.Errorf("option not removed: %s", got)
	}
	if got := restartCommand(env, &core.Process{Cmdline: []string{"x"}}, []string{"--host"}, "127.0.0.1"); got != "x --host 127.0.0.1" {
		t.Errorf("option not added: %s", got)
	}
	if restartCommand(env, nil, []string{"--host"}, "x") != "" {
		t.Error("no process, no command")
	}
	env.OS = "windows"
	if got := restartCommand(env, &core.Process{Cmdline: []string{`C:\AI tools\llama-server.exe`, `-m`, `C:\m.gguf`}}, []string{"--host"}, "::1"); got != `"C:\AI tools\llama-server.exe" -m C:\m.gguf --host ::1` {
		t.Errorf("windows: %s", got)
	}
}

func TestRestartCommandNeverShowsAKey(t *testing.T) {
	env := newEnv(t)
	for _, args := range []string{
		"--api-key hunter1 hunter2 --port 1", "--api_key hunter1", "--api_key=hunter1", "--api-key=hunter1 hunter2",
		"--api-key -hunter1", "--hf-token hunter1", "-hft hunter1", "--some-new-token hunter1",
	} {
		p := &core.Process{Cmdline: append([]string{"vllm", "serve", "m"}, strings.Fields(args)...)}
		got := restartCommand(env, p, []string{"--host"}, "127.0.0.1")
		if strings.Contains(got, "hunter") || !strings.Contains(got, "YOUR_KEY") || !strings.HasSuffix(got, "--host 127.0.0.1") {
			t.Errorf("%s: %s", args, got)
		}
	}
	p := &core.Process{Cmdline: []string{"vllm", "serve", "--hf-token", "hunter1", "org/model"}}
	if got := restartCommand(env, p, []string{"--host"}, "::1"); got != "vllm serve --hf-token YOUR_KEY org/model --host ::1" {
		t.Errorf("the model name is gone: %s", got)
	}
	r := &core.Runtime{Kind: core.KindVLLM, Process: &core.Process{Cmdline: []string{"vllm", "--api_key", "x"}}}
	if !hasAPIKey(r) {
		t.Error("--api_key is a key too")
	}
}

func ollamaService(t *testing.T, setting string) {
	t.Helper()
	put(t, filepath.Join(SystemdUnitDirs[0], "ollama.service"), "[Service]\nEnvironment="+setting+"\n")
}

func TestMemoryAdviceForModelsTogether(t *testing.T) {
	env, _ := ollamaWith(t, loaded{name: "a", fixed: 7e9, context: 4096, trained: 131072}, loaded{name: "b", fixed: 8e9, context: 4096, trained: 131072})
	ollamaService(t, "OLLAMA_KV_CACHE_TYPE=q8_0")
	fs := Truncation{}.Run(context.Background(), env)
	if len(fs) != 2 || settings(fs[0]) != "" || !strings.Contains(dump(fs[:1]), "but not together with b") || !strings.Contains(dump(fs[:1]), "ollama stop b") {
		t.Errorf("findings = %s", dump(fs))
	}
}

func TestSpillAdviceCountsTheOtherModels(t *testing.T) {
	// a alone would fit with a compact cache, but b holds 5.7 GB.
	env, _ := ollamaWith(t, loaded{name: "a", fixed: 8.5e9, context: 50000, trained: 50000, vram: 10e9}, loaded{name: "b", fixed: 5e9, context: 4096, trained: 4096})
	fs := Spill{}.Run(context.Background(), env)
	if got := settings(fs[0]); got != "OLLAMA_CONTEXT_LENGTH=12288" {
		t.Errorf("fix sets %q\n%s", got, dump(fs))
	}
	env, _ = ollamaWith(t, loaded{name: "a", fixed: 11e9, context: 50000, trained: 50000, vram: 10e9}, loaded{name: "b", fixed: 5e9, context: 4096, trained: 4096})
	fs = Spill{}.Run(context.Background(), env)
	if got := settings(fs[0]); got != "" || !strings.Contains(dump(fs), "ollama stop b") {
		t.Errorf("fix sets %q\n%s", got, dump(fs))
	}
}

func TestCompactCacheForModelsTogether(t *testing.T) {
	// An app gave a more context than the setting. With a compact cache both
	// fit, and nobody has to unload anything.
	env, _ := ollamaWith(t, loaded{name: "a", fixed: 9e9, context: 40960, trained: 40960, vram: 13e9}, loaded{name: "b", fixed: 2.4e9, context: 4096, trained: 131072})
	fs := Spill{}.Run(context.Background(), env)
	if got := settings(fs[0]); got != "OLLAMA_KV_CACHE_TYPE=q8_0" {
		t.Errorf("fix sets %q\n%s", got, dump(fs))
	}
	// b may grow only as far as a keeps its place.
	fs = Truncation{}.Run(context.Background(), env)
	if got := settings(fs[0]); got != "OLLAMA_CONTEXT_LENGTH=15360 OLLAMA_KV_CACHE_TYPE=q8_0" {
		t.Errorf("fix sets %q\n%s", got, dump(fs))
	}
}

func TestAdviceNamesAModelWithoutAPlan(t *testing.T) {
	env, _ := ollamaWith(t, loaded{name: "a", fixed: 4.7e9, context: 4096, trained: 131072}, loaded{name: "b", fixed: 11.3e9, context: 0, trained: 0})
	fs := Truncation{}.Run(context.Background(), env)
	if s := dump(fs); !strings.Contains(s, "but not together with b") || strings.Contains(s, "smaller version") {
		t.Errorf("findings = %s", s)
	}
}

func TestOwnContextAdviceKeepsTheCache(t *testing.T) {
	// 16,384 tokens fit only with a compact cache, and num_ctx does not
	// change the cache.
	env, _ := ollamaWith(t, loaded{name: "a", fixed: 14.2e9, context: 4096, trained: 131072, params: "num_ctx 4096"})
	fs := Truncation{}.Run(context.Background(), env)
	if s := dump(fs); !strings.Contains(s, "Raise num_ctx in the model to 12,288") {
		t.Errorf("findings = %s", s)
	}
}

func TestMemoryAdviceCountsParallelRequests(t *testing.T) {
	// Four requests at once reserve the context four times: 8 GB of model and
	// 2.7 GB of context now, 18.7 GB with 16,384 tokens.
	env, _ := ollamaWith(t, loaded{name: "a", fixed: 8e9 + 3*4096*testPerToken, context: 4096, trained: 131072})
	ollamaService(t, "OLLAMA_NUM_PARALLEL=4")
	fs := Truncation{}.Run(context.Background(), env)
	if got := settings(fs[0]); got != "OLLAMA_CONTEXT_LENGTH=16384 OLLAMA_KV_CACHE_TYPE=q8_0" {
		t.Errorf("fix sets %q\n%s", got, dump(fs))
	}
}

func TestModelThatDoesNotUseTheGPU(t *testing.T) {
	env, r := ollamaWith(t, loaded{name: "a", fixed: 5e9, context: 4096, trained: 4096, vram: -1})
	fs := Spill{}.Run(context.Background(), env)
	if s := dump(fs); !strings.Contains(s, "Ollama is not using the GPU") || strings.Contains(s, "another program") {
		t.Errorf("findings = %s", s)
	}
	// An integrated GPU borrows system memory, so there is nothing to plan.
	env.Hardware = hw.Info{GPUVendor: hw.VendorAMD, GPUMemoryBytes: 512 << 20, RAMBytes: 32 << 30}
	fs = Spill{}.Run(context.Background(), env)
	if s := dump(fs); strings.Contains(s, "fits on the GPU") || r == nil {
		t.Errorf("findings = %s", s)
	}
}

func TestContextChosenByAFixIsNotReported(t *testing.T) {
	noSystemUnits(t)
	env := newEnv(t)
	env.Runtimes = []*core.Runtime{{Kind: core.KindOllama, Installed: true}}
	run := func() []core.Finding { return Truncation{}.Run(context.Background(), env) }
	ollamaService(t, "OLLAMA_CONTEXT_LENGTH=10240")
	only(t, run(), "trunc-03/attention")
	record := func(undone string, c core.Change) {
		b, _ := json.Marshal(c)
		put(t, filepath.Join(env.StateDir, "backups", "x", "manifest.json"), `{"undone": `+undone+`, "steps": [{"change": `+string(b)+`}]}`)
	}
	record("false", core.Change{Kind: core.WriteFile, Content: "[Service]\nEnvironment=\"OLLAMA_CONTEXT_LENGTH=10240\"\n"})
	only(t, run())
	record("false", core.Change{Kind: core.SetUserEnv, Name: "OLLAMA_CONTEXT_LENGTH", Value: "10240"})
	only(t, run())
	record("true", core.Change{Kind: core.SetUserEnv, Name: "OLLAMA_CONTEXT_LENGTH", Value: "10240"})
	only(t, run(), "trunc-03/attention")
}

func TestSettingsUseOneFileEach(t *testing.T) {
	seen := map[string]bool{}
	for name, file := range dropIns {
		if seen[file] {
			t.Errorf("%s shares %s with another setting, so one fix would overwrite the other", name, file)
		}
		seen[file] = true
	}
}

func TestSharedFilesAreNotReportedAgain(t *testing.T) {
	old := MinDuplicateBytes
	MinDuplicateBytes = 1
	defer func() { MinDuplicateBytes = old }()
	env := newEnv(t)
	a, b := filepath.Join(env.Home, "a"), filepath.Join(env.Home, "b")
	put(t, a, "same")
	put(t, b, "same")
	env.Models = []core.Model{{Name: "a", Path: a}, {Name: "b", Path: b}}
	run := func() []core.Finding { return Disk{}.Run(context.Background(), env) }
	only(t, run(), "disk-01/attention")
	st, _ := os.Stat(b)
	real, _ := filepath.EvalSymlinks(b)
	list, _ := json.Marshal([]SharedFile{{Path: real, Size: st.Size(), Modified: st.ModTime().UnixNano()}})
	put(t, SharedPath(env.StateDir), string(list))
	only(t, run(), "disk-ok/working")
	put(t, b, "SAME") // the app replaced the file since
	put(t, a, "SAME")
	list, _ = json.Marshal([]SharedFile{{Path: real, Size: st.Size(), Modified: 1}})
	put(t, SharedPath(env.StateDir), string(list))
	only(t, run(), "disk-01/attention")
}
