// Package cli implements the fineprint command.
package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/threeum-cloud/fineprint/internal/checks"
	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/discover"
	"github.com/threeum-cloud/fineprint/internal/fix"
	"github.com/threeum-cloud/fineprint/internal/render"
	"github.com/threeum-cloud/fineprint/internal/sanitize"
	"github.com/threeum-cloud/fineprint/internal/state"
	"github.com/threeum-cloud/fineprint/internal/track"
)

// Build information, set by the linker.
var (
	Version = "dev"
	Commit  = ""
)

// app holds global flags and I/O.
type app struct {
	in     io.Reader
	lines  *bufio.Reader // over in; one reader, so no typed line is lost
	out    io.Writer
	errOut io.Writer
	isTTY  bool

	opts     core.Options
	format   string
	output   string
	noHTML   bool
	yes      bool
	noColor  bool
	verbose  bool
	stateDir string

	extraPacks []string
	eng        *fix.Engine // tests set it; nil means the real one
}

// ExecuteContext runs the CLI and returns the process exit code:
// 0 nothing to report, 1 something needs attention, 3 something is risky,
// 2 Fineprint itself failed.
func ExecuteContext(ctx context.Context) int {
	a := &app{in: os.Stdin, out: os.Stdout, errOut: os.Stderr, isTTY: term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))}
	root := a.rootCmd()
	if err := root.ExecuteContext(ctx); err != nil {
		var ee exitError
		if errors.As(err, &ee) {
			return ee.code
		}
		fmt.Fprintln(a.errOut, "fineprint:", err)
		return 2
	}
	return 0
}

type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit %d", e.code) }

func (a *app) rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "fineprint",
		Short: "Check your local AI setup and fix what's wrong",
		Long: `Fineprint checks the local AI runtimes, models and MCP configs on this
computer (Ollama, llama.cpp, LM Studio, vLLM, MLX and MCP clients), explains
each problem in plain words and offers a fix you can undo.

Nothing leaves this computer. Fineprint talks only to runtimes on 127.0.0.1
unless you use an option that says it uses the network.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       Version,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runCheck(cmd.Context())
		},
	}
	root.SetVersionTemplate("fineprint {{.Version}}\n")
	a.checkFlags(root)
	pf := root.PersistentFlags()
	pf.BoolVar(&a.noColor, "no-color", false, "disable colors (NO_COLOR is also respected)")
	pf.BoolVarP(&a.yes, "yes", "y", false, "answer yes to every question (first run, fix, undo)")
	pf.StringVar(&a.stateDir, "state-dir", "", "folder for Fineprint's own files (default: ~/.local/state/fineprint)")

	check := &cobra.Command{
		Use:   "check",
		Short: "Run the checks (the default command)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runCheck(cmd.Context())
		},
	}
	a.checkFlags(check)
	root.AddCommand(check, a.fixCmd(), a.undoCmd(), a.forgetCmd(), a.ignoreCmd(), a.explainCmd(), a.reportCmd(), a.mcpCmd(), a.demoCmd(), a.pinsCmd(), a.packCmd(), a.updateCmd(), a.versionCmd())
	return root
}

func (a *app) checkFlags(c *cobra.Command) {
	f := c.Flags()
	f.BoolVar(&a.opts.Deep, "deep", false, "also run active tests that send prompts to loaded models (long-prompt needle test, tool-call test)")
	f.BoolVar(&a.opts.VerifySources, "verify-sources", false, "hash model files, and compare them and their chat templates with Hugging Face (uses the network)")
	f.BoolVar(&a.opts.MCPTools, "mcp-tools", false, "list MCP tools to pin their descriptions (asks first; starts each stdio server)")
	f.BoolVar(&a.opts.Offline, "offline", false, "never use the network (overrides --verify-sources)")
	f.BoolVar(&a.opts.NoSuggestions, "no-suggestions", false, "hide next steps that point to hosted services")
	f.StringSliceVar(&a.opts.Endpoints, "endpoint", nil, "extra runtime URL on this computer to check, e.g. http://127.0.0.1:9000 (repeatable)")
	f.StringSliceVar(&a.extraPacks, "pack", nil, "folder holding check packs, in addition to the default pack folder (repeatable)")
	f.BoolVar(&a.opts.Router, "router", false, "ask your router (UPnP) which ports it forwards to this computer; uses the local network")
	f.IntVar(&a.opts.ContextTokens, "context", core.DefaultContextTokens, "context length in tokens for the estimate of whether models fit in memory")
	f.StringVarP(&a.format, "format", "f", "text", "output format: text, json, sarif or html")
	f.StringVarP(&a.output, "output", "o", "", "write the report to a file instead of standard output")
	f.BoolVar(&a.noHTML, "no-html", false, "do not write the HTML report to the state folder")
	f.BoolVarP(&a.verbose, "verbose", "v", false, "show all evidence for working checks")
}

func (a *app) home() string {
	h, _ := os.UserHomeDir()
	return state.Home(os.Getenv, h)
}

func (a *app) state() string {
	if a.stateDir != "" {
		return a.stateDir
	}
	return state.Dir(os.Getenv, a.home())
}

func (a *app) color() bool {
	return a.isTTY && !a.noColor && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
}

func (a *app) tool() core.ToolInfo {
	return core.ToolInfo{Name: "fineprint", Version: Version, Commit: Commit}
}

// consent shows the first-run line. On a terminal it asks once and
// remembers the answer; elsewhere it prints the line and continues, since
// the default checks only read local files and loopback ports.
func (a *app) consent() error {
	path := filepath.Join(a.state(), "consent.json")
	var c struct {
		Version int       `json:"version"`
		At      time.Time `json:"at"`
	}
	_ = state.ReadJSON(path, &c)
	if c.Version >= 1 {
		return nil
	}
	line := "fineprint reads: running processes and listening ports, runtime APIs on 127.0.0.1, GPU and driver details, model files (headers, and both ends of files of the same size), Ollama's settings and log, MCP client configs, shell history and ~/.env (for API keys). Nothing leaves this computer."
	if !a.isTTY || a.yes || a.format != "text" && a.format != "" {
		fmt.Fprintln(a.errOut, line)
	} else {
		fmt.Fprintln(a.out, line)
		if !a.ask("Continue?", true) {
			return exitError{1}
		}
	}
	c.Version, c.At = 1, time.Now().UTC()
	_ = state.WriteJSON(path, c)
	return nil
}

func (a *app) readLine() (string, error) {
	if a.lines == nil {
		a.lines = bufio.NewReader(a.in)
	}
	return a.lines.ReadString('\n')
}

// ask asks a yes/no question on the terminal.
func (a *app) ask(q string, def bool) bool {
	if !a.isTTY {
		return false
	}
	hint := " [y/N] "
	if def {
		hint = " [Y/n] "
	}
	fmt.Fprint(a.out, q+hint)
	line, _ := a.readLine()
	line = strings.ToLower(strings.TrimSpace(line))
	if line == "" {
		return def
	}
	return line == "y" || line == "yes"
}

func (a *app) confirmer() func(string, []string) bool {
	return func(q string, details []string) bool {
		if !a.isTTY {
			fmt.Fprintln(a.errOut, "fineprint: skipped (needs a terminal to ask): "+q)
			return false
		}
		fmt.Fprintln(a.out, q)
		for _, d := range details {
			fmt.Fprintln(a.out, "  "+sanitize.Line(d))
		}
		return a.ask("Go ahead?", false)
	}
}

// packDirs returns the default pack folder followed by any --pack folders.
func (a *app) packDirs() []string {
	var dirs []string
	if d, err := os.UserConfigDir(); err == nil {
		dirs = append(dirs, filepath.Join(d, "fineprint", "packs"))
	}
	return append(dirs, a.extraPacks...)
}

// buildEnv runs discovery.
func (a *app) buildEnv(ctx context.Context) (*core.Env, error) {
	a.opts.PackDirs = a.packDirs()
	d, err := discover.New(a.opts)
	if err != nil {
		return nil, err
	}
	env, err := d.Run(ctx)
	if err != nil {
		return nil, err
	}
	env.StateDir = a.state()
	env.Confirm = a.confirmer()
	if !a.opts.Offline {
		env.Remote = &http.Client{Timeout: 10 * time.Minute}
	}
	checks.AdvisoryCache = filepath.Join(env.StateDir, "advisories.json")
	checks.Version = Version
	return env, nil
}

func (a *app) check(ctx context.Context) (*core.Report, *core.Env, error) {
	if err := a.consent(); err != nil {
		return nil, nil, err
	}
	env, err := a.buildEnv(ctx)
	if err != nil {
		return nil, nil, err
	}
	stop := a.spinner("Checking")
	rep := core.Run(ctx, env, checks.All(), a.tool())
	stop()
	rules, err := track.Rules(a.state())
	if err != nil {
		fmt.Fprintln(a.errOut, "fineprint: the ignore list could not be read, so nothing is hidden:", err)
	}
	track.Apply(rep, rules)
	return rep, env, nil
}

func (a *app) runCheck(ctx context.Context) error {
	rep, _, err := a.check(ctx)
	if err != nil {
		return err
	}
	o := a.opts
	what := fmt.Sprint(o.Deep, o.VerifySources, o.MCPTools, o.Offline, o.Router, o.WantedContext(), o.Endpoints, a.extraPacks)
	_ = track.Compare(a.state(), what, rep) // a report without the comparison is still a report
	if err := a.emit(rep); err != nil {
		return err
	}
	if rep.Counts()[core.Risky] > 0 {
		return exitError{3}
	}
	if rep.Counts()[core.Attention] > 0 {
		return exitError{1}
	}
	return nil
}

// emit writes the report in the chosen format, and the HTML copy.
func (a *app) emit(rep *core.Report) error {
	w := a.out
	if a.output != "" {
		f, err := os.Create(a.output)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	var err error
	switch a.format {
	case "text", "":
		render.Text(w, rep, render.Style{Color: a.color() && a.output == "", Verbose: a.verbose, NoSuggestions: a.opts.NoSuggestions})
	case "json":
		err = render.JSON(w, rep, a.opts.NoSuggestions)
	case "sarif":
		err = render.SARIF(w, rep)
	case "html":
		err = render.HTML(w, rep, a.opts.NoSuggestions)
	default:
		return fmt.Errorf("unknown format %q (use text, json, sarif or html)", a.format)
	}
	if err != nil {
		return err
	}
	if !a.noHTML && (a.format == "text" || a.format == "") {
		if p, err := a.writeHTML(rep); err == nil && a.output == "" {
			fmt.Fprintf(a.out, "Report: %s\n", p)
		}
	}
	return nil
}

func (a *app) writeHTML(rep *core.Report) (string, error) {
	p := filepath.Join(a.state(), "reports", "latest.html")
	if err := state.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	var b strings.Builder
	if err := render.HTML(&b, rep, a.opts.NoSuggestions); err != nil {
		return "", err
	}
	return p, state.WriteFileAtomic(p, []byte(b.String()), 0o600)
}

// spinner prints progress on a terminal and returns a stop function.
func (a *app) spinner(label string) func() {
	if !a.isTTY {
		return func() {}
	}
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for i := 0; ; i++ {
			select {
			case <-done:
				fmt.Fprint(a.errOut, "\r\x1b[2K")
				return
			case <-t.C:
				fmt.Fprintf(a.errOut, "\r%s %s…", frames[i%len(frames)], label)
			}
		}
	}()
	return func() { close(done); <-stopped }
}
