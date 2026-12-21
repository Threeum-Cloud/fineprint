package checks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/gguf"
	"github.com/threeum-cloud/fineprint/internal/hw"
)

// llamaKV describes a model whose cache is 1 GiB at 8,192 tokens.
func llamaKV(extra map[string]any) map[string]any {
	kv := map[string]any{"general.architecture": "llama", "llama.context_length": uint32(131072), "llama.block_count": uint32(32),
		"llama.attention.head_count": uint32(32), "llama.attention.head_count_kv": uint32(8), "llama.embedding_length": uint32(4096)}
	for k, v := range extra {
		kv[k] = v
	}
	return kv
}

func writeModel(t *testing.T, env *core.Env, name string, kv map[string]any) core.Model {
	t.Helper()
	p := filepath.Join(env.Home, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, (&gguf.Builder{KV: kv}).Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return core.Model{Runtime: core.KindLMStudio, Name: name, Path: p}
}

func TestFit(t *testing.T) {
	run := func(env *core.Env) []core.Finding { return Fit{}.Run(context.Background(), env) }
	env := newEnv(t)
	if fs := run(env); len(fs) != 0 {
		t.Fatal("no models, nothing to say")
	}
	env.Models = []core.Model{writeModel(t, env, "m.gguf", llamaKV(nil))}
	only(t, run(env), "fit-ok/not_checked") // memory unknown

	// 1 GiB of cache plus 0.75 GiB of overhead.
	env.Hardware = hw.Info{GPUVendor: hw.VendorNVIDIA, GPUMemoryBytes: 2 << 30, RAMBytes: 64 << 30}
	only(t, run(env), "fit-ok/working")
	env.Options.ContextTokens = 32768
	fs := run(env)
	only(t, fs, "fit-01/attention")
	if !strings.Contains(fs[0].Evidence[1], "32,768") {
		t.Errorf("evidence = %v", fs[0].Evidence)
	}
	// Two GPUs share the model.
	env.Hardware.GPUTotalMemoryBytes = 6 << 30
	only(t, run(env), "fit-ok/working")
	// A context beyond what the model was trained for is not used.
	env.Models = []core.Model{writeModel(t, env, "short.gguf", llamaKV(map[string]any{"llama.context_length": uint32(4096)}))}
	env.Hardware.GPUTotalMemoryBytes = 2 << 30
	only(t, run(env), "fit-ok/working")

	// Adapters and projectors are not loaded alone.
	env.Models = []core.Model{
		writeModel(t, env, "lora.gguf", llamaKV(map[string]any{"general.type": "adapter"})),
		writeModel(t, env, "mmproj-x.gguf", llamaKV(nil)),
	}
	if fs := run(env); len(fs) != 0 {
		t.Fatalf("adapter or projector estimated: %s", dump(fs))
	}
}

func TestMemoryBudget(t *testing.T) {
	cases := []struct {
		h    hw.Info
		want uint64
	}{
		{hw.Info{UnifiedMemory: true, GPUVendor: hw.VendorApple, RAMBytes: 32 << 30, GPUMemoryBytes: 32 << 30}, 24 << 30},
		{hw.Info{GPUVendor: hw.VendorAMD, GPUMemoryBytes: 16 << 30, RAMBytes: 32 << 30}, 16 << 30},
		{hw.Info{GPUVendor: hw.VendorAMD, GPUMemoryBytes: 512 << 20, RAMBytes: 32 << 30}, 32 << 30}, // integrated
		{hw.Info{GPUVendor: hw.VendorNone, RAMBytes: 32 << 30}, 32 << 30},
	}
	for _, c := range cases {
		if got, _ := memoryBudget(c.h); got != c.want {
			t.Errorf("%+v: %d, want %d", c.h, got, c.want)
		}
	}
}

func TestSplitModelIsCountedOnce(t *testing.T) {
	env := newEnv(t)
	first := writeModel(t, env, "big-instruct-00001-of-00002.gguf", llamaKV(map[string]any{"tokenizer.chat_template": "{{ messages }}"}))
	second := writeModel(t, env, "big-instruct-00002-of-00002.gguf", map[string]any{"split.no": uint32(1)})
	a, _ := fileBytes(first.Path)
	b, _ := fileBytes(second.Path)
	if n, ok := modelBytes(first.Path); !ok || n != a+b {
		t.Errorf("size = %d %v, want %d", n, ok, a+b)
	}
	env.Models = []core.Model{first, second}
	// The second part has no metadata, which is normal.
	only(t, Provenance{}.Run(context.Background(), env), "prov-ok/working")
	if err := os.Remove(second.Path); err != nil {
		t.Fatal(err)
	}
	if _, ok := modelBytes(first.Path); ok {
		t.Error("a missing part must make the size unknown")
	}
}

func TestMissingChatTemplate(t *testing.T) {
	env := newEnv(t)
	run := func(ms ...core.Model) []core.Finding {
		env.Models = ms
		return Provenance{}.Run(context.Background(), env)
	}
	only(t, run(writeModel(t, env, "gemma-3-4b-it-Q4.gguf", llamaKV(nil))), "prov-05/attention")
	// Near misses: a base model, words that only contain a marker, a file
	// with a template, a projector, and Ollama, which keeps the template in
	// a separate file.
	ollama := writeModel(t, env, "sha256-abc", llamaKV(map[string]any{"general.name": "Llama 3 8B Instruct"}))
	ollama.Runtime = core.KindOllama
	only(t, run(
		writeModel(t, env, "llama-3-8b.gguf", llamaKV(nil)),
		writeModel(t, env, "summit-7b-chatty.gguf", llamaKV(nil)),
		writeModel(t, env, "ok-instruct.gguf", llamaKV(map[string]any{"tokenizer.chat_template": "{{ messages }}"})),
		writeModel(t, env, "mmproj-gemma-3-it.gguf", llamaKV(nil)),
		ollama,
	), "prov-ok/working")
}

func TestDrivers(t *testing.T) {
	env := newEnv(t)
	run := func(osName string, h hw.Info) []core.Finding {
		env.OS, env.Hardware = osName, h
		return Drivers{}.Run(context.Background(), env)
	}
	nv := func(v string) hw.Info { return hw.Info{GPUVendor: hw.VendorNVIDIA, GPUDriver: v} }
	only(t, run("linux", nv("525.60.11")), "drv-01/attention")
	only(t, run("linux", nv("525.60.13")), "drv-ok/working")
	only(t, run("windows", nv("527.41")), "drv-ok/working")
	only(t, run("linux", hw.Info{GPUVendor: hw.VendorNVIDIA, NVIDIANoDriver: true}), "drv-02/attention")
	for _, h := range []hw.Info{nv(""), nv("[N/A]"), {GPUVendor: hw.VendorAMD}} {
		if fs := run("linux", h); len(fs) != 0 {
			t.Errorf("%+v: %s", h, dump(fs))
		}
	}
}

func TestDiskDuplicates(t *testing.T) {
	old := MinDuplicateBytes
	defer func() { MinDuplicateBytes = old }()
	env := newEnv(t)
	body := strings.Repeat("a", 3<<20)
	file := func(name, s string) core.Model {
		p := filepath.Join(env.Home, name)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		return core.Model{Name: name, Path: p}
	}
	run := func(ms ...core.Model) []core.Finding {
		env.Models = ms
		return Disk{}.Run(context.Background(), env)
	}
	a, b := file("a", body), file("b", body)
	only(t, run(a, b), "disk-ok/working") // too small to matter
	MinDuplicateBytes = 1
	fs := run(a, b)
	only(t, fs, "disk-01/attention")
	if !strings.Contains(fs[0].Title, "3.0 MB") {
		t.Errorf("title = %q", fs[0].Title)
	}
	// Same size, different end.
	only(t, run(a, file("c", body[:len(body)-1]+"b")), "disk-ok/working")
	// Different only in the middle: the quick comparison cannot tell, the
	// full one can.
	mid := file("mid", body[:len(body)/2]+"b"+body[len(body)/2+1:])
	only(t, run(a, mid), "disk-01/attention")
	env.Options.VerifySources = true
	only(t, run(a, mid), "disk-ok/working")
	only(t, run(a, b), "disk-01/attention")
	// Two names for one file take no extra space.
	link := filepath.Join(env.Home, "link")
	if err := os.Link(a.Path, link); err != nil {
		t.Skip("no hard links here")
	}
	fs = run(a, core.Model{Name: "link", Path: link})
	only(t, fs, "disk-ok/working")
	if !strings.Contains(fs[0].Evidence[0], "1 model file,") {
		t.Errorf("a link was counted: %v", fs[0].Evidence)
	}
}
