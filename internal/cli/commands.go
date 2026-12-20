package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/threeum-cloud/local-ai-doctor/internal/advisory"
	"github.com/threeum-cloud/local-ai-doctor/internal/catalog"
	"github.com/threeum-cloud/local-ai-doctor/internal/checks"
	"github.com/threeum-cloud/local-ai-doctor/internal/demo"
	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
	"github.com/threeum-cloud/local-ai-doctor/internal/evidence"
	"github.com/threeum-cloud/local-ai-doctor/internal/fix"
	"github.com/threeum-cloud/local-ai-doctor/internal/mcpclient"
	"github.com/threeum-cloud/local-ai-doctor/internal/mcpconf"
	"github.com/threeum-cloud/local-ai-doctor/internal/mcpserver"
	"github.com/threeum-cloud/local-ai-doctor/internal/render"
	"github.com/threeum-cloud/local-ai-doctor/internal/state"
)

func (a *app) engine() *fix.Engine {
	return &fix.Engine{BackupRoot: filepath.Join(a.state(), "backups"), OS: runtime.GOOS, Exec: fix.RealExec}
}

// ----- fix -----

func (a *app) fixCmd() *cobra.Command {
	var all bool
	c := &cobra.Command{
		Use:   "fix [finding-id...]",
		Short: "Apply fixes you choose, with a backup for undo",
		Long: `Runs the checks, lists the findings that have an automatic fix, and applies
the ones you choose. Each change is shown first, everything is backed up, and
` + "`aidoctor undo`" + ` reverses it.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			a.noHTML = true
			rep, _, err := a.check(cmd.Context())
			if err != nil {
				return err
			}
			fixable := render.Fixable(rep)
			if len(fixable) == 0 {
				fmt.Fprintln(a.out, "Nothing to fix automatically. Run `aidoctor` to see manual fixes.")
				return nil
			}
			var chosen []doctor.Finding
			switch {
			case len(args) > 0:
				for _, id := range args {
					found := false
					for _, f := range fixable {
						if f.Key() == id || f.ID == id {
							chosen = append(chosen, f)
							found = true
						}
					}
					if !found {
						return fmt.Errorf("no automatic fix for %q on this machine", id)
					}
				}
			case all:
				chosen = fixable
			default:
				if !a.isTTY {
					return errors.New("choose fixes by ID (aidoctor fix exposure-01) or run in a terminal")
				}
				fmt.Fprintln(a.out, "Fixes available:")
				for i, f := range fixable {
					admin := ""
					if f.Fix.RequiresAdmin {
						admin = " (needs sudo)"
					}
					fmt.Fprintf(a.out, "  %d. %s\n     %s%s\n", i+1, f.Title, f.Fix.Summary, admin)
				}
				fmt.Fprint(a.out, "Apply which? (numbers like 1,3, \"all\", or Enter for none) ")
				var line string
				_, _ = fmt.Fscanln(a.in, &line)
				chosen = pickByNumber(fixable, line)
			}
			if len(chosen) == 0 {
				fmt.Fprintln(a.out, "Nothing applied.")
				return nil
			}
			fmt.Fprintln(a.out, "\nThese changes will be made:")
			for _, f := range chosen {
				fmt.Fprintf(a.out, "  %s\n", f.Title)
				for _, ch := range f.Fix.Changes {
					fmt.Fprintf(a.out, "    - %s\n", ch.Describe)
				}
			}
			if !a.yes && !a.ask("Back up and apply?", false) {
				fmt.Fprintln(a.out, "Nothing applied.")
				return nil
			}
			eng := a.engine()
			failed := false
			for _, f := range chosen {
				rec, err := eng.Apply(f)
				if err != nil {
					failed = true
					fmt.Fprintf(a.out, "  ✗ %s: %v\n", f.Title, err)
					continue
				}
				fmt.Fprintf(a.out, "  ✓ %s (backup %s)\n", f.Title, rec.ID)
				for _, m := range f.Fix.Manual {
					fmt.Fprintf(a.out, "    then: %s\n", m)
				}
			}
			fmt.Fprintln(a.out, "\nUndo any of these with `aidoctor undo`. Re-run `aidoctor` to confirm.")
			if failed {
				return exitError{1}
			}
			return nil
		},
	}
	c.Flags().BoolVar(&all, "all", false, "apply every automatic fix (still asks once unless --yes)")
	a.checkFlags(c)
	return c
}

func pickByNumber(fs []doctor.Finding, line string) []doctor.Finding {
	line = strings.TrimSpace(strings.ToLower(line))
	if line == "all" {
		return fs
	}
	var out []doctor.Finding
	for _, p := range strings.Split(line, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err == nil && n >= 1 && n <= len(fs) {
			out = append(out, fs[n-1])
		}
	}
	return out
}

// ----- undo -----

func (a *app) undoCmd() *cobra.Command {
	var list bool
	c := &cobra.Command{
		Use:   "undo [backup-id]",
		Short: "Undo a fix (the most recent one by default)",
		RunE: func(cmd *cobra.Command, args []string) error {
			eng := a.engine()
			recs, err := eng.List()
			if err != nil {
				return err
			}
			if list || len(recs) == 0 {
				if len(recs) == 0 {
					fmt.Fprintln(a.out, "No fixes have been applied.")
					return nil
				}
				for _, r := range recs {
					st := ""
					if r.Undone {
						st = " (undone)"
					}
					fmt.Fprintf(a.out, "%s  %s%s\n", r.ID, r.Title, st)
				}
				return nil
			}
			var target *fix.Record
			if len(args) == 1 {
				for _, r := range recs {
					if r.ID == args[0] {
						target = r
					}
				}
				if target == nil {
					return fmt.Errorf("no backup %q (see aidoctor undo --list)", args[0])
				}
			} else {
				for _, r := range recs {
					if !r.Undone {
						target = r
						break
					}
				}
				if target == nil {
					fmt.Fprintln(a.out, "Every applied fix has already been undone.")
					return nil
				}
			}
			fmt.Fprintf(a.out, "Undo %q, applied %s?\n", target.Title, target.AppliedAt.Local().Format("2 Jan 15:04"))
			for _, s := range target.Steps {
				fmt.Fprintf(a.out, "  - reverse: %s\n", s.Change.Describe)
			}
			if !a.yes && !a.ask("Restore from backup?", false) {
				return nil
			}
			if err := eng.Undo(target); err != nil {
				return err
			}
			fmt.Fprintln(a.out, "Restored. Restart the affected app if the fix said so.")
			return nil
		},
	}
	c.Flags().BoolVar(&list, "list", false, "list applied fixes and their backups")
	return c
}

// ----- explain -----

func (a *app) explainCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "explain [finding-id]",
		Short: "Explain a finding in plain words",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				for _, e := range catalog.All() {
					fmt.Fprintf(a.out, "%-12s %s\n", e.ID, e.Title)
				}
				return nil
			}
			e, ok := catalog.Get(args[0])
			if !ok {
				return fmt.Errorf("unknown finding %q (run `aidoctor explain` for the list)", args[0])
			}
			fmt.Fprint(a.out, mcpserver.ExplainText(e))
			return nil
		},
	}
}

// ----- report -----

func (a *app) reportCmd() *cobra.Command {
	var forIssue, confirm, save bool
	c := &cobra.Command{
		Use:   "report",
		Short: "Write the redacted block to paste into a runtime's GitHub issue",
		Long: `--for-issue prints an evidence-record/v1 block: runtime versions, hardware
class in buckets and finding IDs. No paths, host names, user names, IP
addresses, ports or secrets. Doctor never posts anything; you paste it.

--confirm prints the matching re-run record after a fix, marking each
original finding resolved or still present.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !forIssue && !confirm {
				return errors.New("use --for-issue or --confirm")
			}
			a.noHTML = true
			rep, env, err := a.check(cmd.Context())
			if err != nil {
				return err
			}
			last := filepath.Join(a.state(), "last-issue-record.json")
			var rec evidence.Record
			if confirm {
				var orig evidence.Record
				if err := state.ReadJSON(last, &orig); err != nil || orig.Schema == "" {
					return errors.New("no earlier issue record on this computer; run `aidoctor report --for-issue` first")
				}
				rec = evidence.Confirm(orig, rep, env.Hardware, time.Now())
			} else {
				rec = evidence.FromReport(rep, env.Hardware, a.opts.Deep, time.Now())
			}
			block := rec.Block()
			fmt.Fprint(a.out, "This is everything the block contains. Check it, then paste it into the issue yourself.\n\n")
			fmt.Fprint(a.out, block)
			if !confirm {
				_ = state.WriteJSON(last, rec)
			}
			if save {
				p := filepath.Join(a.state(), "issue-block.md")
				if err := state.WriteFileAtomic(p, []byte(block), 0o600); err == nil {
					fmt.Fprintln(a.out, "\nSaved to "+p)
				}
			}
			if a.isTTY {
				if a.ask("\nCopy to the clipboard?", true) {
					if err := copyToClipboard(block); err != nil {
						fmt.Fprintln(a.out, "Could not copy ("+err.Error()+"); select the block above instead.")
					} else {
						fmt.Fprintln(a.out, "Copied.")
					}
				}
			}
			return nil
		},
	}
	c.Flags().BoolVar(&forIssue, "for-issue", false, "print the issue block")
	c.Flags().BoolVar(&confirm, "confirm", false, "print the re-run block that answers the last issue block")
	c.Flags().BoolVar(&save, "save", false, "also save the block to the state folder")
	a.checkFlags(c)
	return c
}

func copyToClipboard(s string) error {
	var cmds [][]string
	switch runtime.GOOS {
	case "darwin":
		cmds = [][]string{{"pbcopy"}}
	case "windows":
		cmds = [][]string{{"clip"}}
	default:
		cmds = [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
	}
	for _, c := range cmds {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		cmd := exec.Command(c[0], c[1:]...)
		cmd.Stdin = strings.NewReader(s)
		return cmd.Run()
	}
	return errors.New("no clipboard tool found")
}

// ----- mcp -----

func (a *app) mcpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Serve the read-only checks to agent apps over MCP (stdio)",
		RunE: func(cmd *cobra.Command, args []string) error {
			srv := &mcpserver.Server{Version: Version, Check: func(ctx context.Context) (*doctor.Report, error) {
				opts := a.opts
				opts.Deep, opts.MCPTools, opts.VerifySources = false, false, false
				a.opts = opts
				env, err := a.buildEnv(ctx)
				if err != nil {
					return nil, err
				}
				env.Confirm = nil
				return doctor.Run(ctx, env, checks.All(), a.tool()), nil
			}}
			return srv.Serve(cmd.Context(), a.in, a.out)
		},
	}
}

// ----- demo -----

func (a *app) demoCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "demo",
		Short: "Show a report for a built-in machine with seeded faults",
		Long:  "Builds a temporary fake setup (fake runtimes on 127.0.0.1, a fake home folder) with known problems and shows the report. Nothing on this computer is read or changed.",
		RunE: func(cmd *cobra.Command, args []string) error {
			rep, err := demo.Run(cmd.Context(), a.opts, a.tool())
			if err != nil {
				return err
			}
			a.noHTML = true
			return a.emit(rep)
		},
	}
	c.Flags().StringVarP(&a.format, "format", "f", "text", "output format: text, json, sarif or html")
	c.Flags().StringVarP(&a.output, "output", "o", "", "write the report to a file")
	c.Flags().BoolVar(&a.opts.NoSuggestions, "no-suggestions", false, "hide next steps that point to hosted services")
	return c
}

// ----- pins -----

func (a *app) pinsCmd() *cobra.Command {
	c := &cobra.Command{Use: "pins", Short: "Manage MCP pins (trust on first use)"}
	accept := &cobra.Command{
		Use:   "accept",
		Short: "Accept the current MCP servers (and with --mcp-tools, their tools) as approved",
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := a.buildEnv(cmd.Context())
			if err != nil {
				return err
			}
			tools := map[string][]mcpclient.Tool{}
			if a.opts.MCPTools {
				var details []string
				for _, cfg := range env.MCP {
					for _, s := range cfg.Servers {
						if s.Transport == mcpconf.TransportStdio && !s.Disabled {
							details = append(details, cfg.Client+" / "+s.Name+": start `"+s.Describe()+"`")
						}
					}
				}
				if env.Confirm("Listing tools starts each server below.", details) {
					for _, cfg := range env.MCP {
						for _, s := range cfg.Servers {
							if s.Disabled {
								continue
							}
							if ts, err := mcpclient.ListTools(cmd.Context(), s, Version, 20*time.Second); err == nil {
								tools[checks.PinKey(cfg, s)] = ts
							}
						}
					}
				}
			}
			n, err := checks.AcceptPins(env, tools)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.out, "Accepted %d changed %s.\n", n, map[bool]string{true: "server", false: "servers"}[n == 1])
			return nil
		},
	}
	accept.Flags().BoolVar(&a.opts.MCPTools, "mcp-tools", false, "also list and pin each server's tools")
	list := &cobra.Command{
		Use:   "list",
		Short: "Show pinned MCP servers",
		RunE: func(cmd *cobra.Command, args []string) error {
			env := &doctor.Env{StateDir: a.state()}
			p, err := checks.LoadPins(env)
			if err != nil {
				return err
			}
			if len(p.Servers) == 0 {
				fmt.Fprintln(a.out, "No MCP servers pinned yet. Run `aidoctor` once.")
				return nil
			}
			for _, s := range p.Servers {
				fmt.Fprintf(a.out, "%-14s %-20s %s (%d tools pinned, since %s)\n", s.Client, s.Name, s.Describe, len(s.Tools), s.FirstSeen.Local().Format("2 Jan 2006"))
			}
			return nil
		},
	}
	c.AddCommand(accept, list)
	return c
}

// ----- update -----

// AdvisoryURL is where `aidoctor update` fetches the advisory snapshot.
var AdvisoryURL = "https://raw.githubusercontent.com/threeum-cloud/local-ai-doctor/main/internal/advisory/data/advisories.json"

func (a *app) updateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "update",
		Short: "Download the latest advisory snapshot (the only command that uses the network by default)",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, AdvisoryURL, nil)
			req.Header.Set("User-Agent", "local-ai-doctor/"+Version)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("advisory download failed: HTTP %d", resp.StatusCode)
			}
			data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			if err != nil {
				return err
			}
			snap, err := advisory.Parse(data)
			if err != nil {
				return fmt.Errorf("downloaded snapshot is invalid: %w", err)
			}
			p := filepath.Join(a.state(), "advisories.json")
			if err := state.WriteFileAtomic(p, data, 0o600); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "Advisories updated: %d entries, generated %s.\n", len(snap.Advisories), snap.Generated)
			return nil
		},
	}
}

// ----- version -----

func (a *app) versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version information",
		RunE: func(cmd *cobra.Command, args []string) error {
			snap, src, _ := advisory.Load(filepath.Join(a.state(), "advisories.json"))
			info := map[string]string{"version": Version, "commit": Commit, "go": runtime.Version(), "os": runtime.GOOS + "/" + runtime.GOARCH}
			if snap != nil {
				info["advisories"] = snap.Generated + " (" + src + ")"
			}
			b, _ := json.MarshalIndent(info, "", "  ")
			fmt.Fprintln(a.out, string(b))
			return nil
		},
	}
}
