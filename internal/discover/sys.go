package discover

import (
	"context"
	"strings"

	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"

	"github.com/threeum-cloud/fineprint/internal/core"
)

// systemProcesses lists processes with their names and command lines.
// Processes that cannot be read (other users, protected system processes)
// are skipped.
func systemProcesses(ctx context.Context) ([]core.Process, error) {
	ps, err := process.ProcessesWithContext(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]core.Process, 0, 32)
	for _, p := range ps {
		name, err := p.NameWithContext(ctx)
		if err != nil {
			continue
		}
		proc := core.Process{PID: p.Pid, Name: name}
		// Only read command lines of plausible candidates: cheap filter
		// on the name, then the full classification.
		if maybeRelevant(name) {
			proc.Cmdline, _ = p.CmdlineSliceWithContext(ctx)
			proc.Exe, _ = p.ExeWithContext(ctx)
		}
		if KindOfProcess(proc) != "" {
			out = append(out, proc)
		}
	}
	return out, nil
}

func maybeRelevant(name string) bool {
	switch {
	case containsFold(name, "ollama"), containsFold(name, "llama"), containsFold(name, "rpc-server"),
		containsFold(name, "lm studio"), containsFold(name, "lmstudio"), name == "lms",
		containsFold(name, "python"), containsFold(name, "vllm"), containsFold(name, "node"),
		containsFold(name, "mlx"), containsFold(name, "uv"),
		containsFold(name, "koboldcpp"), containsFold(name, "local-ai"), containsFold(name, "localai"),
		containsFold(name, "gpt4all"), containsFold(name, "mistralrs"), containsFold(name, "sglang"),
		containsFold(name, "text-generation"), strings.EqualFold(name, "chat"), strings.EqualFold(name, "chat.exe"):
		return true
	}
	return false
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), sub)
}

// systemListeners lists listening TCP sockets (IPv4 and IPv6).
func systemListeners(ctx context.Context) ([]core.Listener, error) {
	conns, err := psnet.ConnectionsWithContext(ctx, "tcp")
	if err != nil {
		return nil, err
	}
	var out []core.Listener
	seen := map[string]bool{}
	for _, c := range conns {
		if c.Status != "LISTEN" {
			continue
		}
		l := core.Listener{IP: c.Laddr.IP, Port: int(c.Laddr.Port), PID: c.Pid}
		key := l.Addr()
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, l)
	}
	return out, nil
}
