package checks

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/threeum-cloud/local-ai-doctor/internal/advisory"
	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

// AdvisoryCache is the path of the snapshot written by `aidoctor update`.
// The CLI sets it; empty means "built-in snapshot only".
var AdvisoryCache string

// Advisories matches running runtimes against the advisory snapshot. An
// advisory is reported only when its preconditions are present on this
// machine; it is Risky only when its exposure condition is also present
// (for example the server is reachable from the network).
type Advisories struct{}

// Name implements doctor.Check.
func (Advisories) Name() string { return "advisories" }

// Run implements doctor.Check.
func (Advisories) Run(ctx context.Context, env *doctor.Env) []doctor.Finding {
	snap, _, err := advisory.Load(AdvisoryCache)
	if err != nil {
		f := finding("adv-ok", doctor.NotChecked, "")
		f.Title = "Security advisories were not checked"
		f.Evidence = []string{err.Error()}
		return []doctor.Finding{f}
	}
	var out []doctor.Finding
	for _, r := range env.Runtimes {
		if !r.Running() {
			continue
		}
		advs := snap.ForRuntime(r.Kind)
		if len(advs) == 0 {
			continue
		}
		version := r.Version
		if version == "" && r.Kind == doctor.KindLlamaRPC {
			version = siblingLlamaBuild(env, r)
		}
		var noFix, withFix []advisory.Advisory
		var notApplying []string
		exposedAny := false
		for _, a := range advs {
			if !preconditionsMet(env, r, a.Preconditions) {
				notApplying = append(notApplying, a.ID+" (needs "+describeConds(a.Preconditions)+")")
				continue
			}
			if a.VersionStatus(version) == advisory.NotAffected {
				notApplying = append(notApplying, a.ID+" (version "+version+" not affected)")
				continue
			}
			if exposureMet(env, r, a.Exposure) {
				exposedAny = true
			}
			if a.HasFix() {
				withFix = append(withFix, a)
			} else {
				noFix = append(noFix, a)
			}
		}
		sev := doctor.Attention
		if exposedAny {
			sev = doctor.Risky
		}
		name := doctor.RuntimeDisplayName(r.Kind)
		verText := version
		if verText == "" {
			verText = "unknown version"
		}
		if len(noFix) > 0 {
			f := finding("adv-01", sev, r.Kind)
			f.Title = name + " is affected by " + commas(len(noFix)) + " " + plural(len(noFix), "advisory", "advisories") + " with no fix yet"
			f.Evidence = append(f.Evidence, name+" "+verText+"; "+conditionEvidence(env, r))
			for _, a := range noFix {
				f.Evidence = append(f.Evidence, a.ID+": "+a.Summary)
				f.Refs = append(f.Refs, append([]string{a.ID}, a.Aliases...)...)
				f.Refs = append(f.Refs, a.Sources...)
			}
			f.Detail = noFix[0].FixNote
			f.Fix = &doctor.Fix{Summary: "Apply the mitigation (there is no fixed release to upgrade to)", Manual: uniqueMitigations(noFix)}
			if !exposedAny {
				f.Evidence = append(f.Evidence, "not reachable from the network, so only programs on this computer can reach it")
			}
			out = append(out, f)
		}
		if len(withFix) > 0 {
			target := ""
			for _, a := range withFix {
				if target == "" || advisory.Compare(a.Fixed, target) > 0 {
					target = a.Fixed
				}
			}
			f := finding("adv-02", sev, r.Kind)
			if version == "" {
				f.Title = name + " may be affected by " + commas(len(withFix)) + " fixed " + plural(len(withFix), "advisory", "advisories")
			} else {
				f.Title = name + " " + version + " is affected by " + commas(len(withFix)) + " fixed " + plural(len(withFix), "advisory", "advisories")
			}
			f.Evidence = append(f.Evidence, name+" "+verText+"; "+conditionEvidence(env, r))
			for _, a := range withFix {
				f.Evidence = append(f.Evidence, a.ID+": "+a.Summary+" (fixed in "+a.Fixed+")")
				f.Refs = append(f.Refs, append([]string{a.ID}, a.Aliases...)...)
				f.Refs = append(f.Refs, a.Sources...)
			}
			f.Fix = &doctor.Fix{Summary: "Upgrade to " + target + " or later", Manual: []string{"Upgrade " + name + " to " + target + " or later, then re-run aidoctor."}}
			if version == "" {
				f.Fix.Manual = append(f.Fix.Manual, "Doctor could not read the version. Check it with `llama-cli --version` (llama.cpp) or the runtime's About screen.")
			}
			out = append(out, f)
		}
		if len(noFix) == 0 && len(withFix) == 0 {
			f := finding("adv-ok", doctor.Working, r.Kind)
			f.Title = "Known advisories for " + name + " do not apply"
			f.Evidence = notApplying
			out = append(out, f)
		}
	}
	return out
}

func preconditionsMet(env *doctor.Env, r *doctor.Runtime, conds []string) bool {
	for _, c := range conds {
		if !conditionMet(env, r, c) {
			return false
		}
	}
	return true
}

func exposureMet(env *doctor.Env, r *doctor.Runtime, conds []string) bool {
	for _, c := range conds {
		if conditionMet(env, r, c) {
			return true
		}
	}
	return false
}

func conditionMet(env *doctor.Env, r *doctor.Runtime, c string) bool {
	switch c {
	case "rpc_running":
		return r.Kind == doctor.KindLlamaRPC && r.Running()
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

func conditionEvidence(env *doctor.Env, r *doctor.Runtime) string {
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
func siblingLlamaBuild(env *doctor.Env, rpc *doctor.Runtime) string {
	if rpc.Process == nil || rpc.Process.Exe == "" {
		return ""
	}
	for _, r := range env.RuntimesOf(doctor.KindLlamaServer) {
		if r.Process != nil && r.Process.Exe != "" && r.Version != "" &&
			filepath.Dir(r.Process.Exe) == filepath.Dir(rpc.Process.Exe) {
			return r.Version
		}
	}
	return ""
}
