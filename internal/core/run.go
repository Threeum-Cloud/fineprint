package core

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/threeum-cloud/fineprint/internal/sanitize"
)

// CheckTimeout bounds one check. Deep checks get DeepCheckTimeout.
var (
	CheckTimeout     = 60 * time.Second
	DeepCheckTimeout = 10 * time.Minute
)

// Run executes checks concurrently and assembles the report. A check that
// panics or times out produces a "not checked" finding instead of taking
// the run down.
func Run(ctx context.Context, env *Env, checks []Check, tool ToolInfo) *Report {
	now := time.Now
	if env.Now != nil {
		now = env.Now
	}
	start := now()
	results := make([][]Finding, len(checks))
	var wg sync.WaitGroup
	for i, c := range checks {
		wg.Add(1)
		go func(i int, c Check) {
			defer wg.Done()
			timeout := CheckTimeout
			if env.Options.Deep {
				timeout = DeepCheckTimeout
			}
			cctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			defer func() {
				if r := recover(); r != nil {
					results[i] = []Finding{{
						ID: c.Name() + "-error", Check: c.Name(), Severity: NotChecked,
						Title:    "The " + c.Name() + " check failed",
						Evidence: []string{fmt.Sprint(r)},
						Detail:   string(debug.Stack()),
					}}
				}
			}()
			fs := c.Run(cctx, env)
			for j := range fs {
				if fs[j].Check == "" {
					fs[j].Check = c.Name()
				}
			}
			if cctx.Err() == context.DeadlineExceeded {
				fs = append(fs, Finding{ID: c.Name() + "-timeout", Check: c.Name(), Severity: NotChecked,
					Title: "The " + c.Name() + " check ran out of time", Evidence: []string{"stopped after " + timeout.String()}})
			}
			for j := range fs {
				cleanFinding(&fs[j])
			}
			results[i] = fs
		}(i, c)
	}
	wg.Wait()
	rep := &Report{Schema: ReportSchema, Tool: tool, StartedAt: start.UTC(), Findings: []Finding{}}
	for _, fs := range results {
		rep.Findings = append(rep.Findings, fs...)
	}
	rep.Inventory = inventory(env)
	rep.Sort()
	rep.Duration = now().Sub(start)
	return rep
}

// cleanFinding makes the display text of a finding safe to print. Model
// names, chat templates, MCP configs and server replies are untrusted and can
// carry terminal escape sequences or text-direction overrides. Changes are
// left alone: they are applied byte for byte.
func cleanFinding(f *Finding) {
	f.Title = sanitize.Line(f.Title)
	f.Subject = sanitize.Line(f.Subject)
	f.KnownIssue = sanitize.Line(f.KnownIssue)
	f.Evidence = sanitize.Lines(f.Evidence)
	f.Refs = sanitize.Lines(f.Refs)
	if f.Fix != nil {
		fix := *f.Fix
		fix.Summary = sanitize.Line(fix.Summary)
		fix.Manual = sanitize.Lines(fix.Manual)
		fix.Command = sanitize.Line(fix.Command)
		f.Fix = &fix
	}
}

func inventory(env *Env) Inventory {
	inv := Inventory{Runtimes: []RuntimeSummary{}, Models: len(env.Models), MCPConfigs: len(env.MCP)}
	for _, c := range env.MCP {
		inv.MCPServers += len(c.Servers)
	}
	for _, r := range env.Runtimes {
		inv.Runtimes = append(inv.Runtimes, RuntimeSummary{Kind: r.Kind, Version: r.Version, Endpoint: r.Endpoint, Running: r.Running()})
	}
	return inv
}
