package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/fix"
	"github.com/threeum-cloud/fineprint/internal/render"
	"github.com/threeum-cloud/fineprint/internal/track"
)

// Results of a fix, after checking again.
const (
	fixSolved       = "solved"
	fixAfterRestart = "after_restart"
	fixStillThere   = "still_there"
	fixFailed       = "failed"
)

// fixReport is the JSON form of `fineprint fix`. Fields are only added.
type fixReport struct {
	Schema    string       `json:"schema"` // fineprint.fix/v1
	Available []fixOffer   `json:"available"`
	Applied   []fixOutcome `json:"applied"`
}

type fixOffer struct {
	Key           string        `json:"key"`
	ID            string        `json:"id"`
	Severity      core.Severity `json:"severity"`
	Title         string        `json:"title"`
	Summary       string        `json:"summary"`
	Changes       []string      `json:"changes"`
	RequiresAdmin bool          `json:"requires_admin"`
	Restart       string        `json:"restart,omitempty"`
	Decide        bool          `json:"decide"`
}

type fixOutcome struct {
	Key     string   `json:"key"`
	Title   string   `json:"title"`
	Status  string   `json:"status"`
	Backup  string   `json:"backup,omitempty"`
	Error   string   `json:"error,omitempty"`
	Then    []string `json:"then,omitempty"`
	Skipped []string `json:"skipped,omitempty"`

	finding core.Finding
}

func (a *app) engine() *fix.Engine {
	if a.eng != nil {
		return a.eng
	}
	e := &fix.Engine{BackupRoot: filepath.Join(a.state(), "backups"), OS: runtime.GOOS, Exec: fix.RealExec}
	if a.isTTY {
		e.Progress = func(s string) { fmt.Fprintf(a.errOut, "  %s…\n", s) }
	}
	return e
}

func (a *app) json() bool { return a.format == "json" }

func (a *app) writeJSON(v any) error {
	enc := json.NewEncoder(a.out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (a *app) fixCmd() *cobra.Command {
	var all bool
	c := &cobra.Command{
		Use:   "fix [finding-id...]",
		Short: "Apply fixes you choose, with a backup for undo",
		Long: `Runs the checks, lists the findings that have an automatic fix, and applies
the ones you choose. Each change is shown first and everything is backed up.
Then Fineprint checks again and says what is solved. ` + "`fineprint undo`" + ` reverses
a fix.

Without a terminal, or with --format json, no fix is applied unless you name it
(or use --all) and add --yes.`,
		Example: `  fineprint fix                      choose from a list
  fineprint fix exposure-01          fix one finding
  fineprint fix --all                fix everything that needs no decision
  fineprint fix --format json        list the fixes for another program
  fineprint fix trunc-01 --yes --format json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if a.format != "text" && a.format != "json" && a.format != "" {
				return fmt.Errorf("fix has no %s output (use text or json)", a.format)
			}
			a.noHTML = true
			rep, _, err := a.check(cmd.Context())
			if err != nil {
				return err
			}
			return a.runFix(cmd.Context(), rep, args, all, func(ctx context.Context) (*core.Report, error) {
				again, _, err := a.check(ctx)
				return again, err
			})
		},
	}
	c.Flags().BoolVar(&all, "all", false, "apply every automatic fix that needs no decision from you (still asks once unless --yes)")
	a.checkFlags(c)
	return c
}

func (a *app) runFix(ctx context.Context, rep *core.Report, args []string, all bool, again func(context.Context) (*core.Report, error)) error {
	fixable := render.Fixable(rep)
	out := fixReport{Schema: "fineprint.fix/v1", Available: []fixOffer{}, Applied: []fixOutcome{}}
	for _, f := range fixable {
		o := fixOffer{Key: f.Key(), ID: f.ID, Severity: f.Severity, Title: f.Title, Summary: f.Fix.Summary, RequiresAdmin: f.Fix.RequiresAdmin, Restart: f.Fix.Restart, Decide: f.Fix.Decide}
		for _, ch := range f.Fix.Changes {
			o.Changes = append(o.Changes, ch.Describe)
		}
		out.Available = append(out.Available, o)
	}
	if len(fixable) == 0 && len(args) == 0 {
		if a.json() {
			return a.writeJSON(out)
		}
		fmt.Fprintln(a.out, "Nothing to fix automatically. Run `fineprint` to see what you can do by hand.")
		return nil
	}
	var chosen []core.Finding
	switch {
	case len(args) > 0:
		var err error
		if chosen, err = pickByID(rep, fixable, args); err != nil {
			return err
		}
	case all:
		chosen = a.withoutDecisions(fixable)
	case a.json():
		return a.writeJSON(out)
	default:
		a.listFixes(fixable)
		if !a.isTTY {
			fmt.Fprintln(a.out, "\nTo apply one: fineprint fix <id> --yes")
			return nil
		}
		fmt.Fprint(a.out, "Apply which? (numbers like 1,3, \"all\", or Enter for none) ")
		line, _ := a.readLine()
		if strings.EqualFold(strings.TrimSpace(line), "all") {
			chosen = a.withoutDecisions(fixable)
		} else {
			chosen = pickByNumber(fixable, line)
		}
	}
	if len(chosen) == 0 {
		if a.json() {
			return a.writeJSON(out)
		}
		fmt.Fprintln(a.out, "Nothing applied.")
		return nil
	}
	if !a.yes && (!a.isTTY || a.json()) {
		return errors.New("add --yes to apply the fix without a question")
	}
	if !a.json() {
		fmt.Fprintln(a.out, "\nThese changes will be made:")
		for _, f := range chosen {
			fmt.Fprintf(a.out, "  %s\n", f.Title)
			for _, ch := range f.Fix.Changes {
				fmt.Fprintf(a.out, "    - %s\n", ch.Describe)
				for _, l := range fix.Preview(ch) {
					fmt.Fprintf(a.out, "        %s\n", l)
				}
			}
		}
		if !a.yes && !a.ask("Back up and apply?", false) {
			fmt.Fprintln(a.out, "Nothing applied.")
			return nil
		}
	}
	out.Applied = applyFixes(a.engine(), chosen)
	recheck(ctx, out.Applied, again)
	if a.json() {
		if err := a.writeJSON(out); err != nil {
			return err
		}
	} else {
		a.printOutcomes(out.Applied)
	}
	for _, o := range out.Applied {
		if o.Status == fixFailed {
			return exitError{1}
		}
	}
	return nil
}

// withoutDecisions leaves out the fixes that only the user can judge, such as
// approving a changed MCP server.
func (a *app) withoutDecisions(fixable []core.Finding) []core.Finding {
	var chosen []core.Finding
	var left []string
	for _, f := range fixable {
		if f.Fix.Decide {
			left = append(left, f.ID)
			continue
		}
		chosen = append(chosen, f)
	}
	if len(left) > 0 && !a.json() {
		fmt.Fprintf(a.out, "Left out, because only you can decide: %s. Use `fineprint fix <id>` for these.\n", strings.Join(left, ", "))
	}
	return chosen
}

func (a *app) listFixes(fixable []core.Finding) {
	fmt.Fprintln(a.out, "Fixes available:")
	for i, f := range fixable {
		var notes []string
		if f.Fix.RequiresAdmin {
			notes = append(notes, "needs sudo")
		}
		if f.Fix.Decide {
			notes = append(notes, "your decision")
		}
		note := ""
		if len(notes) > 0 {
			note = " (" + strings.Join(notes, ", ") + ")"
		}
		fmt.Fprintf(a.out, "  %d. %s\n     %s%s   [%s]\n", i+1, f.Title, f.Fix.Summary, note, f.ID)
	}
}

// applyFixes applies each fix. One that fails does not stop the others.
func applyFixes(eng *fix.Engine, chosen []core.Finding) []fixOutcome {
	var out []fixOutcome
	for _, f := range chosen {
		o := fixOutcome{Key: f.Key(), Title: f.Title, finding: f}
		// One setting can solve two findings. It is changed once, so that
		// one undo puts it back.
		if i := slices.IndexFunc(out, func(p fixOutcome) bool {
			return p.Status != fixFailed && reflect.DeepEqual(p.finding.Fix.Changes, f.Fix.Changes)
		}); i >= 0 {
			o.Backup, o.Skipped = out[i].Backup, out[i].Skipped
			out = append(out, o)
			continue
		}
		rec, err := eng.Apply(f)
		if err != nil {
			o.Status, o.Error = fixFailed, err.Error()
			if errors.Is(err, fix.ErrNeedsAdmin) {
				// The full path, because sudo often looks in fewer folders.
				o.Error = "this needs administrator rights. Run: sudo \"$(command -v fineprint)\" fix " + f.ID
			}
			out = append(out, o)
			continue
		}
		o.Backup, o.Then = rec.ID, f.Fix.Manual
		for _, s := range rec.Steps {
			if s.Skipped {
				o.Skipped = append(o.Skipped, s.Change.Path+": "+s.Note)
			}
		}
		if rec.HoldsKeys() {
			o.Then = append(o.Then[:len(o.Then):len(o.Then)], "The backup for undo still holds the old keys. When you no longer need it: `fineprint forget --keys`.")
		}
		out = append(out, o)
	}
	return out
}

// recheck runs the checks again and records what each fix achieved. A
// service that was just restarted gets a few seconds to come back.
func recheck(ctx context.Context, applied []fixOutcome, check func(context.Context) (*core.Report, error)) {
	restarted := false
	for _, o := range applied {
		for _, ch := range o.finding.Fix.Changes {
			restarted = restarted || ch.Kind == core.RunCommand && o.Status != fixFailed
		}
	}
	for try := 0; ; try++ {
		if restarted {
			select {
			case <-ctx.Done():
				return
			case <-time.After(recheckPause):
			}
		}
		rep, err := check(ctx)
		if err != nil {
			return
		}
		open := false
		for i := range applied {
			o := &applied[i]
			if o.Status == fixFailed {
				continue
			}
			_, there := findKey(rep, o.Key)
			switch {
			case !there:
				o.Status = fixSolved
			case o.finding.Fix.Restart != "":
				o.Status = fixAfterRestart
			default:
				o.Status = fixStillThere
				open = true
			}
		}
		if !open || !restarted || try == 2 {
			return
		}
	}
}

// recheckPause is how long to wait for a restarted service. Tests shorten it.
var recheckPause = 2 * time.Second

func findKey(rep *core.Report, key string) (core.Finding, bool) {
	for _, f := range rep.Findings {
		if f.Key() == key && f.Severity != core.Working {
			return f, true
		}
	}
	return core.Finding{}, false
}

func (a *app) printOutcomes(applied []fixOutcome) {
	fmt.Fprintln(a.out, "\nChecked again:")
	backups := 0
	for _, o := range applied {
		switch o.Status {
		case fixFailed:
			fmt.Fprintf(a.out, "  ✗ %s\n    not changed: %s\n", o.Title, o.Error)
			continue
		case fixSolved:
			fmt.Fprintf(a.out, "  ✓ Solved: %s\n", o.Title)
		case fixAfterRestart:
			fmt.Fprintf(a.out, "  … Done, but it takes effect after a restart of %s\n    %s\n", o.finding.Fix.Restart, o.Title)
		case fixStillThere:
			fmt.Fprintf(a.out, "  ~ Changed, but still there: %s\n", o.Title)
		default:
			fmt.Fprintf(a.out, "  ✓ Changed: %s\n", o.Title)
		}
		backups++
		for _, s := range o.Skipped {
			fmt.Fprintf(a.out, "    skipped %s\n", s)
		}
		for _, m := range o.Then {
			fmt.Fprintf(a.out, "    · %s\n", m)
		}
	}
	if backups > 0 {
		fmt.Fprintln(a.out, "\nChanged your mind? `fineprint undo` puts back the last fix, `fineprint undo --all` puts back all of them.")
	}
}

// pickByID finds the fixes the user named, and says why when there is none.
func pickByID(rep *core.Report, fixable []core.Finding, args []string) ([]core.Finding, error) {
	var chosen []core.Finding
	seen := map[string]bool{}
	for _, id := range args {
		found := false
		for _, f := range fixable {
			if f.Key() == id || f.ID == id {
				found = true
				if !seen[f.Key()] {
					seen[f.Key()] = true
					chosen = append(chosen, f)
				}
			}
		}
		if found {
			continue
		}
		if f, ok := rep.Find(id); ok && f.Severity != core.Working {
			how := "run `fineprint explain " + f.ID + "` to see what you can do"
			if f.Fix != nil && f.Fix.Command != "" {
				how = "run this instead: " + f.Fix.Command
			} else if f.Fix != nil && len(f.Fix.Manual) > 0 {
				how = f.Fix.Manual[0]
			}
			return nil, fmt.Errorf("%s has no automatic fix; %s", id, how)
		}
		var ids []string
		for _, f := range fixable {
			ids = append(ids, f.ID)
		}
		if near := track.Nearest(id, ids); near != "" {
			return nil, fmt.Errorf("%q was not found on this computer; did you mean %s?", id, near)
		}
		return nil, fmt.Errorf("%q was not found on this computer (run `fineprint fix` to see the list)", id)
	}
	return chosen, nil
}

// ----- undo -----

type backupInfo struct {
	ID        string    `json:"id"`
	Finding   string    `json:"finding"`
	Title     string    `json:"title"`
	AppliedAt time.Time `json:"applied_at"`
	Undone    bool      `json:"undone"`
	HoldsKeys bool      `json:"holds_keys"`
}

func info(r *fix.Record) backupInfo {
	return backupInfo{r.ID, r.Finding, r.Title, r.AppliedAt, r.Undone, r.HoldsKeys()}
}

func (a *app) undoCmd() *cobra.Command {
	var list, all bool
	c := &cobra.Command{
		Use:   "undo [backup-id]",
		Short: "Undo a fix (the most recent one by default)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			eng := a.engine()
			recs, err := eng.List()
			if err != nil {
				return err
			}
			if list {
				return a.listBackups(recs)
			}
			var targets []*fix.Record
			switch {
			case len(args) == 1:
				r, err := findBackup(recs, args[0])
				if err != nil {
					return err
				}
				targets = append(targets, r)
			default:
				for _, r := range recs { // newest first, so later fixes come off first
					if !r.Undone && (all || len(targets) == 0) {
						targets = append(targets, r)
					}
				}
			}
			if len(targets) == 0 {
				if a.json() {
					return a.writeJSON(map[string]any{"schema": "fineprint.undo/v1", "undone": []backupInfo{}})
				}
				fmt.Fprintln(a.out, map[bool]string{true: "No fixes have been applied.", false: "Every applied fix has already been undone."}[len(recs) == 0])
				return nil
			}
			if !a.yes && (!a.isTTY || a.json()) {
				return errors.New("add --yes to undo without a question")
			}
			if !a.json() {
				for _, r := range targets {
					fmt.Fprintf(a.out, "Undo %q, applied %s\n", r.Title, r.AppliedAt.Local().Format("2 Jan 15:04"))
					for _, s := range r.Steps {
						fmt.Fprintf(a.out, "  - reverse: %s\n", s.Change.Describe)
					}
				}
				if !a.yes && !a.ask("Put everything back the way it was?", false) {
					return nil
				}
			}
			done := []backupInfo{}
			for _, r := range targets {
				if err := eng.Undo(r); err != nil {
					return fmt.Errorf("%s: %w", r.ID, err)
				}
				done = append(done, info(r))
			}
			if a.json() {
				return a.writeJSON(map[string]any{"schema": "fineprint.undo/v1", "undone": done})
			}
			fmt.Fprintln(a.out, "Everything is back the way it was.")
			for _, r := range targets {
				if slices.ContainsFunc(r.Steps, func(s fix.Step) bool { return s.Change.Kind == core.SetUserEnv }) {
					fmt.Fprintln(a.out, "Restart Ollama, so that it reads its old settings.")
					break
				}
			}
			return nil
		},
	}
	c.Flags().BoolVar(&list, "list", false, "list applied fixes and their backups")
	c.Flags().BoolVar(&all, "all", false, "undo every fix, newest first")
	c.Flags().StringVarP(&a.format, "format", "f", "text", "output format: text or json")
	return c
}

func (a *app) listBackups(recs []*fix.Record) error {
	if a.json() {
		list := []backupInfo{}
		for _, r := range recs {
			list = append(list, info(r))
		}
		return a.writeJSON(map[string]any{"schema": "fineprint.backups/v1", "backups": list})
	}
	if len(recs) == 0 {
		fmt.Fprintln(a.out, "No fixes have been applied.")
		return nil
	}
	for _, r := range recs {
		st := ""
		if r.Undone {
			st += " (undone)"
		}
		if r.HoldsKeys() {
			st += " (holds old API keys)"
		}
		fmt.Fprintf(a.out, "%s  %s%s\n", r.ID, r.Title, st)
	}
	return nil
}

func findBackup(recs []*fix.Record, id string) (*fix.Record, error) {
	for _, r := range recs {
		if r.ID == id {
			return r, nil
		}
	}
	return nil, fmt.Errorf("there is no backup %q (run `fineprint undo --list` to see them)", id)
}

// ----- forget -----

func (a *app) forgetCmd() *cobra.Command {
	var keys bool
	c := &cobra.Command{
		Use:   "forget <backup-id>",
		Short: "Delete the backup of a fix, for example because it holds old API keys",
		Long:  "Deletes one backup for good, or with --keys every backup that holds old API keys.\nThe fixes stay, and they can no longer be undone.",
		Example: `  fineprint forget --keys            delete every backup that holds old keys
  fineprint forget 20261222T101500Z-secret-02`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if keys == (len(args) == 1) {
				return errors.New("name one backup, or use --keys (run `fineprint undo --list` to see them)")
			}
			eng := a.engine()
			recs, err := eng.List()
			if err != nil {
				return err
			}
			var targets []*fix.Record
			if keys {
				for _, r := range recs {
					if r.HoldsKeys() {
						targets = append(targets, r)
					}
				}
				if len(targets) == 0 {
					fmt.Fprintln(a.out, "No backup holds old keys.")
					return nil
				}
			} else {
				r, err := findBackup(recs, args[0])
				if err != nil {
					return err
				}
				targets = append(targets, r)
			}
			if !a.yes {
				if !a.isTTY {
					return errors.New("add --yes to delete without a question")
				}
				for _, r := range targets {
					fmt.Fprintf(a.out, "  %s  %s\n", r.ID, r.Title)
				}
				if !a.ask("Delete for good? These fixes can then not be undone.", false) {
					return nil
				}
			}
			for _, r := range targets {
				if err := eng.Forget(r); err != nil {
					return err
				}
			}
			fmt.Fprintln(a.out, "Deleted.")
			return nil
		},
	}
	c.Flags().BoolVar(&keys, "keys", false, "delete every backup that holds old API keys")
	return c
}

// ----- ignore -----

func (a *app) ignoreCmd() *cobra.Command {
	var list bool
	var reason, remove string
	c := &cobra.Command{
		Use:   "ignore <finding-id>",
		Short: "Hide a finding you have decided to live with",
		Long: `Hides a finding from reports and exit codes. The report still says how many
are hidden. Use the ID (cloud-01) for every finding of that kind, or the ID and
subject (trunc-01:qwen3:8b) for one.`,
		Example: `  fineprint ignore cloud-01 --reason "I use these on purpose"
  fineprint ignore --list
  fineprint ignore --remove cloud-01`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rules, err := track.Rules(a.state())
			if err != nil {
				return fmt.Errorf("the ignore list could not be read: %w", err)
			}
			switch {
			case remove != "":
				ok, err := track.Show(a.state(), remove)
				if err != nil {
					return err
				}
				if !ok {
					return fmt.Errorf("%q is not on the ignore list", remove)
				}
				fmt.Fprintf(a.out, "%s will show again.\n", remove)
				return nil
			case list || len(args) == 0:
				if len(rules) == 0 {
					fmt.Fprintln(a.out, "Nothing is ignored.")
				}
				for _, r := range rules {
					line := r.Finding
					if r.Reason != "" {
						line += "  " + r.Reason
					}
					fmt.Fprintln(a.out, line)
				}
				return nil
			}
			id, _, _ := strings.Cut(args[0], ":")
			if err := a.known(id); err != nil {
				return err
			}
			if err := track.Ignore(a.state(), track.Rule{Finding: args[0], Reason: reason, Added: time.Now().UTC()}); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "%s is hidden. Show it again with `fineprint ignore --remove %s`.\n", args[0], args[0])
			return nil
		},
	}
	c.Flags().BoolVar(&list, "list", false, "show what is ignored")
	c.Flags().StringVar(&reason, "reason", "", "a note to your future self")
	c.Flags().StringVar(&remove, "remove", "", "show this finding again")
	return c
}
