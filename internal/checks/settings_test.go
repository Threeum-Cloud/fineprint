package checks

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/hw"
)

// noSystemUnits hides any ollama.service of the machine running the tests.
func noSystemUnits(t *testing.T) {
	t.Helper()
	units, dropIn := SystemdUnitDirs, SystemdDropInDir
	SystemdUnitDirs, SystemdDropInDir = []string{t.TempDir()}, filepath.Join(t.TempDir(), "ollama.service.d")
	t.Cleanup(func() { SystemdUnitDirs, SystemdDropInDir = units, dropIn })
}

func put(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestContextSettingFromSystemd(t *testing.T) {
	noSystemUnits(t)
	env := newEnv(t)
	env.Runtimes = []*core.Runtime{{Kind: core.KindOllama, Installed: true}}
	run := func() []core.Finding { return Truncation{}.Run(context.Background(), env) }
	unit := filepath.Join(SystemdUnitDirs[0], "ollama.service")
	put(t, unit, "[Service]\nEnvironment=\"PATH=/usr/bin\" OLLAMA_CONTEXT_LENGTH=32768\n")
	if fs := run(); len(fs) != 0 {
		t.Fatalf("a large context is fine: %s", dump(fs))
	}
	put(t, filepath.Join(SystemdDropInDir, "override.conf"), "[Service]\nEnvironment=\"OLLAMA_CONTEXT_LENGTH=4096\"\n")
	fs := run()
	only(t, fs, "trunc-03/attention")
	if !strings.Contains(fs[0].Title, "4,096") || !fs[0].Fix.RequiresAdmin {
		t.Errorf("finding = %s", dump(fs))
	}
	// The drop-in Fineprint writes must win over `systemctl edit`'s.
	fix := fs[0].Fix.Changes[0]
	put(t, fix.Path, fix.Content)
	if fs := run(); len(fs) != 0 {
		t.Fatalf("still reported after its own fix: %s", dump(fs))
	}
	put(t, filepath.Join(SystemdDropInDir, "zzz.conf"), "[Service]\nEnvironment=OLLAMA_CONTEXT_LENGTH=8k\n")
	if fs := run(); len(fs) != 1 || !strings.Contains(fs[0].Title, "not a valid number") {
		t.Fatalf("findings = %s", dump(fs))
	}
	put(t, filepath.Join(SystemdDropInDir, "zzzz.conf"), "[Service]\nEnvironment=\n")
	if fs := run(); len(fs) != 0 {
		t.Fatalf("an empty assignment clears the setting: %s", dump(fs))
	}
}

func TestUserServiceFixNeedsNoAdmin(t *testing.T) {
	noSystemUnits(t)
	env := newEnv(t)
	dir := filepath.Join(env.Home, ".config", "systemd", "user")
	put(t, filepath.Join(dir, "ollama.service"), "[Service]\n")
	fix := ollamaEnvFix(env, "OLLAMA_HOST", "127.0.0.1:11434", "", "zz-fineprint-host.conf")
	if fix.RequiresAdmin || !strings.HasPrefix(fix.Changes[0].Path, dir) {
		t.Fatalf("fix = %+v", fix)
	}
	if got := strings.Join(fix.Changes[2].Args, " "); got != "systemctl --user restart ollama" {
		t.Errorf("restart = %q", got)
	}
	if got := strings.Join(fix.Changes[1].UndoArgs, " "); got != "systemctl --user daemon-reload" {
		t.Errorf("reload = %q", got)
	}
}

func TestContextSettingYieldsToTheServer(t *testing.T) {
	env := newEnv(t)
	env.OS = "darwin"
	old := LaunchctlGetenv
	LaunchctlGetenv = func(context.Context, string) string { return "4096" }
	defer func() { LaunchctlGetenv = old }()
	env.Runtimes = []*core.Runtime{{Kind: core.KindOllama, Installed: true}}
	only(t, Truncation{}.Run(context.Background(), env), "trunc-03/attention")
	s := fakeOllama(t, 32768, 131072, 1, 1)
	env.Runtimes[0].Endpoint, env.Runtimes[0].Reachable = s.URL, true
	only(t, Truncation{}.Run(context.Background(), env), "trunc-ok/working")
}

func TestLMStudioTruncation(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[
			{"id":"small","type":"llm","state":"loaded","max_context_length":131072,"loaded_context_length":4096},
			{"id":"big","type":"llm","state":"loaded","max_context_length":131072,"loaded_context_length":32768},
			{"id":"embed","type":"embeddings","state":"loaded","max_context_length":8192,"loaded_context_length":2048},
			{"id":"idle","type":"llm","state":"not-loaded","max_context_length":131072}]}`))
	}))
	defer s.Close()
	env := newEnv(t)
	env.Runtimes = []*core.Runtime{{Kind: core.KindLMStudio, Endpoint: s.URL, Reachable: true}}
	fs := Truncation{}.Run(context.Background(), env)
	only(t, fs, "trunc-01/attention")
	if fs[0].Subject != "small" {
		t.Errorf("subject = %q", fs[0].Subject)
	}
}

func TestSpillLlamaServerFlags(t *testing.T) {
	env := newEnv(t)
	p := &core.Process{Name: "llama-server"}
	env.Runtimes = []*core.Runtime{{Kind: core.KindLlamaServer, Process: p}}
	run := func(vendor string, args ...string) []core.Finding {
		env.Hardware.GPUVendor = vendor
		p.Cmdline = append([]string{"llama-server"}, args...)
		return Spill{}.Run(context.Background(), env)
	}
	only(t, run(hw.VendorNVIDIA, "-ngl", "0"), "spill-01/attention")
	only(t, run(hw.VendorApple, "--device=none"), "spill-01/attention")
	for _, fs := range [][]core.Finding{run(hw.VendorNVIDIA, "-ngl", "99"), run(hw.VendorNVIDIA), run(hw.VendorNone, "-ngl", "0")} {
		if len(fs) != 0 {
			t.Errorf("findings = %s", dump(fs))
		}
	}
}

func TestSpillFromOllamaLog(t *testing.T) {
	env := newEnv(t)
	env.OS, env.Hardware.GPUVendor = "darwin", hw.VendorApple
	env.Runtimes = []*core.Runtime{{Kind: core.KindOllama, Installed: true}}
	log := filepath.Join(env.Home, ".ollama", "logs", "server.log")
	run := func(s string) []core.Finding {
		put(t, log, s)
		if err := os.Chtimes(log, env.Now(), env.Now()); err != nil {
			t.Fatal(err)
		}
		return Spill{}.Run(context.Background(), env)
	}
	full, part := "load_tensors: offloaded 33/33 layers to GPU\n", "load_tensors: offloaded 20/33 layers to GPU\n"
	cpu, gpu := "msg=\"inference compute\" id=cpu library=cpu\n", "msg=\"inference compute\" id=0 library=Metal\n"
	only(t, run(full+part), "spill-02/attention")
	only(t, run(gpu+full+cpu), "spill-02/attention")
	for _, ok := range []string{part + full, cpu + gpu, part + gpu, "", "offloaded 40/33 layers to GPU\n"} {
		if fs := run(ok); len(fs) != 0 {
			t.Errorf("%q: %s", ok, dump(fs))
		}
	}
	// Old news is no news.
	put(t, log, part)
	then := env.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(log, then, then); err != nil {
		t.Fatal(err)
	}
	if fs := (Spill{}).Run(context.Background(), env); len(fs) != 0 {
		t.Errorf("old log reported: %s", dump(fs))
	}
}

func TestExposureOfSocketOnlyServers(t *testing.T) {
	env := newEnv(t)
	env.Runtimes = []*core.Runtime{
		{Kind: core.KindKoboldCpp, Process: &core.Process{Name: "koboldcpp"}, Listeners: []core.Listener{{IP: "0.0.0.0", Port: 5001}}},
		{Kind: core.KindTabbyAPI, Process: &core.Process{Name: "python"}, Listeners: []core.Listener{{IP: "0.0.0.0", Port: 5000}}},
		{Kind: core.KindJan, Process: &core.Process{Name: "Jan"}, Listeners: []core.Listener{{IP: "127.0.0.1", Port: 1337}}},
	}
	fs := Exposure{}.Run(context.Background(), env)
	only(t, fs, "exposure-01/risky", "exposure-01/attention", "exposure-ok/working")
	if !strings.Contains(fs[0].Fix.Manual[0], "--host 127.0.0.1") {
		t.Errorf("fix = %+v", fs[0].Fix)
	}
	if fs := (Runtimes{}).Run(context.Background(), env); len(fs) != 0 {
		t.Errorf("unprobed servers reported as silent: %s", dump(fs))
	}
}

func TestOllamaAdvisoryUpgradeAdvice(t *testing.T) {
	env := newEnv(t)
	run := func(v string) []core.Finding {
		env.Runtimes = []*core.Runtime{{Kind: core.KindOllama, Version: v, Reachable: true, Listeners: []core.Listener{{IP: "127.0.0.1", Port: 11434}}}}
		return Advisories{}.Run(context.Background(), env)
	}
	fs := run("0.13.4")
	only(t, fs, "adv-02/attention")
	if fs[0].Fix.Summary != "Upgrade to a version newer than 0.20.2" {
		t.Errorf("summary = %q", fs[0].Fix.Summary)
	}
	if len(fs[0].Fix.Manual) < 2 {
		t.Error("an advisory with no fixed version must keep its mitigation")
	}
	only(t, run("0.21.0"), "adv-ok/working")
	only(t, run(""), "adv-ok/working") // no guessing without a version
}
