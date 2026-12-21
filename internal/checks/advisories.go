package checks

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/advisory"
	"github.com/threeum-cloud/fineprint/internal/core"
)

// AdvisoryCache is the path of the snapshot written by `fineprint update`.
// The CLI sets it; empty means "built-in snapshot only".
var AdvisoryCache string

// Advisories matches running runtimes against the advisory snapshot. An
// advisory is reported only when its preconditions are present on this
// machine; it is Risky only when its exposure condition is also present
// (for example the server is reachable from the network).
type Advisories struct{}

// Name implements core.Check.
func (Advisories) Name() string { return "advisories" }

// Run implements core.Check.
func (Advisories) Run(ctx context.Context, env *core.Env) []core.Finding {
	snap, _, err := advisory.Load(AdvisoryCache)
	if err != nil {
		f := finding("adv-ok", core.NotChecked, "")
		f.Title = "Security advisories were not checked"
		f.Evidence = []string{err.Error()}
		return []core.Finding{f}
	}
	var out []core.Finding
	for _, r := range env.Runtimes {
		if !r.Running() {
			continue
		}
		advs := snap.ForRuntime(r.Kind)
		if len(advs) == 0 {
			continue
		}
		version := r.Version
		if version == "" && r.Kind == core.KindLlamaRPC {
			version = siblingLlamaBuild(env, r)
		}
		var noFix, withFix []advisory.Advisory
		var notApplying []string
		exposedAny := false
		for _, a := range advs {
			if !preconditionsMet(r, a.Preconditions) {
				notApplying = append(notApplying, a.ID+" (needs "+describeConds(a.Preconditions)+")")
				continue
			}
			if a.VersionStatus(version) == advisory.NotAffected {
				notApplying = append(notApplying, a.ID+" (version "+version+" not affected)")
				continue
			}
			if exposureMet(r, a.Exposure) {
				exposedAny = true
			}
			if a.HasFix() || a.LastAffected() != "" {
				withFix = append(withFix, a)
			} else {
				noFix = append(noFix, a)
			}
		}
		sev := core.Attention
		if exposedAny {
			sev = core.Risky
		}
		name := core.RuntimeDisplayName(r.Kind)
		verText := version
		if verText == "" {
			verText = "unknown version"
		}
		if len(noFix) > 0 {
			f := finding("adv-01", sev, r.Kind)
			f.Title = name + " is affected by " + commas(len(noFix)) + " " + plural(len(noFix), "advisory", "advisories") + " with no fix yet"
			f.Evidence = append(f.Evidence, name+" "+verText+"; "+conditionEvidence(r))
			for _, a := range noFix {
				f.Evidence = append(f.Evidence, a.ID+": "+a.Summary)
				f.Refs = append(f.Refs, append([]string{a.ID}, a.Aliases...)...)
				f.Refs = append(f.Refs, a.Sources...)
			}
			f.Detail = noFix[0].FixNote
			f.Fix = &core.Fix{Summary: "Apply the mitigation (there is no fixed release to upgrade to)", Manual: uniqueMitigations(noFix)}
			if !exposedAny {
				f.Evidence = append(f.Evidence, "not reachable from the network, so only programs on this computer can reach it")
			}
			out = append(out, f)
		}
		if len(withFix) > 0 {
			target, unfixed := upgradeTarget(withFix)
			kind := " fixed "
			if len(unfixed) > 0 {
				kind = " "
			}
			f := finding("adv-02", sev, r.Kind)
			if version == "" {
				f.Title = name + " may be affected by " + commas(len(withFix)) + kind + plural(len(withFix), "advisory", "advisories")
			} else {
				f.Title = name + " " + version + " is affected by " + commas(len(withFix)) + kind + plural(len(withFix), "advisory", "advisories")
			}
			f.Evidence = append(f.Evidence, name+" "+verText+"; "+conditionEvidence(r))
			for _, a := range withFix {
				state := "fixed in " + a.Fixed
				if !a.HasFix() {
					state = "last version listed as affected: " + a.LastAffected()
				}
				f.Evidence = append(f.Evidence, a.ID+": "+a.Summary+" ("+state+")")
				f.Refs = append(f.Refs, append([]string{a.ID}, a.Aliases...)...)
				f.Refs = append(f.Refs, a.Sources...)
			}
			f.Fix = &core.Fix{Summary: "Upgrade to " + target, Manual: []string{"Upgrade " + name + " to " + target + ", then re-run fineprint."}}
			f.Fix.Manual = append(f.Fix.Manual, uniqueMitigations(unfixed)...)
			if version == "" {
				f.Fix.Manual = append(f.Fix.Manual, "Fineprint could not read the version. Check it with `llama-cli --version` (llama.cpp) or the runtime's About screen.")
			}
			out = append(out, f)
		}
		if len(noFix) == 0 && len(withFix) == 0 {
			f := finding("adv-ok", core.Working, r.Kind)
			f.Title = "Known advisories for " + name + " do not apply"
			f.Evidence = notApplying
			out = append(out, f)
		}
	}
	return out
}

// upgradeTarget returns the version that is past every advisory, in words,
// and the advisories that name no fixed version, whose mitigation still
// matters after an upgrade.
func upgradeTarget(advs []advisory.Advisory) (string, []advisory.Advisory) {
	var unfixed []advisory.Advisory
	target, beyond := "", false
	for _, a := range advs {
		v, after := a.Fixed, false
		if !a.HasFix() {
			v, after = a.LastAffected(), true
			unfixed = append(unfixed, a)
		}
		c := advisory.Compare(v, target)
		if target == "" || c > 0 || c == 0 && after {
			target, beyond = v, after
		}
	}
	if beyond {
		return "a version newer than " + target, unfixed
	}
	return target + " or later", unfixed
}

func preconditionsMet(r *core.Runtime, conds []string) bool {
	for _, c := range conds {
		if !conditionMet(r, c) {
			return false
		}
	}
	return true
}

func exposureMet(r *core.Runtime, conds []string) bool {
	for _, c := range conds {
		if conditionMet(r, c) {
			return true
		}
	}
	return false
}

func conditionMet(r *core.Runtime, c string) bool {
	switch c {
	case "rpc_running":
		return r.Kind == core.KindLlamaRPC && r.Running()
	case "runtime_running":
		return r.Running()
	case "rpc_reachable_from_network", "server_reachable_from_network", "nonloopback_bind":
		return len(exposedListeners(r)) > 0
	case "sleep_idle_seconds":
		v, ok := r.Process.Flag("--sleep-idle-seconds")
		if !ok {
			return false
		}
		n, err := strconv.Atoi(v)
		return err != nil || n > 0
	case "slot_save_path":
		_, ok := r.Process.Flag("--slot-save-path")
		return ok
	case "always":
		return true
	}
	return false
}

func describeConds(conds []string) string {
	var parts []string
	for _, c := range conds {
		switch c {
		case "rpc_running":
			parts = append(parts, "rpc-server running")
		case "sleep_idle_seconds":
			parts = append(parts, "--sleep-idle-seconds")
		case "slot_save_path":
			parts = append(parts, "--slot-save-path")
		default:
			parts = append(parts, strings.ReplaceAll(c, "_", " "))
		}
	}
	return strings.Join(parts, " and ")
}

func conditionEvidence(r *core.Runtime) string {
	var parts []string
	if ex := exposedListeners(r); len(ex) > 0 {
		parts = append(parts, "listening on "+ex[0].Addr())
	} else if len(r.Listeners) > 0 {
		parts = append(parts, "listening on "+r.Listeners[0].Addr())
	}
	if r.Process != nil {
		for _, flag := range []string{"--sleep-idle-seconds", "--slot-save-path"} {
			if v, ok := r.Process.Flag(flag); ok {
				if flag == "--slot-save-path" {
					v = "<path>"
				}
				parts = append(parts, strings.TrimSpace(flag+" "+v))
			}
		}
	}
	if len(parts) == 0 {
		return "running"
	}
	return strings.Join(parts, ", ")
}

func uniqueMitigations(advs []advisory.Advisory) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range advs {
		if !seen[a.Mitigation] {
			seen[a.Mitigation] = true
			out = append(out, a.Mitigation)
		}
	}
	return out
}

// siblingLlamaBuild returns the build of a running llama-server installed
// in the same folder as rpc-server, since both come from one release.
func siblingLlamaBuild(env *core.Env, rpc *core.Runtime) string {
	if rpc.Process == nil || rpc.Process.Exe == "" {
		return ""
	}
	for _, r := range env.RuntimesOf(core.KindLlamaServer) {
		if r.Process != nil && r.Process.Exe != "" && r.Version != "" &&
			filepath.Dir(r.Process.Exe) == filepath.Dir(rpc.Process.Exe) {
			return r.Version
		}
	}
	return ""
}
