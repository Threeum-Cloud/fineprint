package checks

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/mcpclient"
	"github.com/threeum-cloud/fineprint/internal/mcpconf"
	"github.com/threeum-cloud/fineprint/internal/secrets"
	"github.com/threeum-cloud/fineprint/internal/state"
)

// MCP pins every configured MCP server (trust on first use, following
// Trail of Bits' mcp-context-protector) and reports servers whose
// configuration changed. With --mcp-tools, and after asking, it also lists
// each server's tools and reports changed descriptions and descriptions
// that address the model.
type MCP struct{}

// Name implements core.Check.
func (MCP) Name() string { return "mcp" }

// Version is reported to MCP servers as the client version.
var Version = "dev"

// Pins is the trust-on-first-use record, stored in the state folder.
type Pins struct {
	Version int                  `json:"version"`
	Servers map[string]ServerPin `json:"servers"`
}

// ServerPin is the recorded state of one server.
type ServerPin struct {
	Client      string             `json:"client"`
	Config      string             `json:"config"`
	Name        string             `json:"name"`
	Scope       string             `json:"scope,omitempty"`
	Fingerprint string             `json:"fingerprint"`
	Describe    string             `json:"describe"`
	FirstSeen   time.Time          `json:"first_seen"`
	Tools       map[string]ToolPin `json:"tools,omitempty"`
}

// ToolPin is the recorded state of one tool.
type ToolPin struct {
	Hash        string    `json:"hash"`
	Description string    `json:"description"`
	PinnedAt    time.Time `json:"pinned_at"`
}

// PinsPath returns the pins file in the state folder.
func PinsPath(env *core.Env) string { return filepath.Join(env.StateDir, "mcp-pins.json") }

// LoadPins reads the pins file.
func LoadPins(env *core.Env) (*Pins, error) {
	p := &Pins{Version: 1, Servers: map[string]ServerPin{}}
	if env.StateDir == "" {
		return p, nil
	}
	if err := state.ReadJSON(PinsPath(env), p); err != nil {
		return p, err
	}
	if p.Servers == nil {
		p.Servers = map[string]ServerPin{}
	}
	return p, nil
}

// SavePins writes the pins file.
func SavePins(env *core.Env, p *Pins) error {
	if env.StateDir == "" {
		return nil
	}
	return state.WriteJSON(PinsPath(env), p)
}

// PinKey identifies a server across runs.
func PinKey(cfg mcpconf.Config, s mcpconf.Server) string {
	return cfg.Client + "|" + cfg.Path + "|" + s.Scope + "|" + s.Name
}

// Run implements core.Check.
func (MCP) Run(ctx context.Context, env *core.Env) []core.Finding {
	var out []core.Finding
	pins, err := LoadPins(env)
	if err != nil {
		f := finding("mcp-ok", core.NotChecked, "")
		f.Title = "MCP pins could not be read"
		f.Evidence = []string{err.Error()}
		return []core.Finding{f}
	}
	now := time.Now
	if env.Now != nil {
		now = env.Now
	}
	total, firstSeen, changed := 0, 0, false
	type target struct {
		cfg mcpconf.Config
		s   mcpconf.Server
	}
	var listable []target
	for _, cfg := range env.MCP {
		if cfg.Error != "" {
			f := finding("cfg-01", core.NotChecked, cfg.Path)
			f.Title = cfg.Client + " config could not be read"
			f.Evidence = []string{tilde(env, cfg.Path), cfg.Error}
			out = append(out, f)
			continue
		}
		for _, s := range cfg.Servers {
			total++
			key := PinKey(cfg, s)
			pin, ok := pins.Servers[key]
			fp := s.Fingerprint()
			desc := safeDescribe(s)
			switch {
			case !ok:
				pins.Servers[key] = ServerPin{Client: cfg.Client, Config: cfg.Path, Name: s.Name, Scope: s.Scope, Fingerprint: fp, Describe: desc, FirstSeen: now()}
				firstSeen++
				changed = true
			case pin.Fingerprint != fp:
				f := finding("mcp-01", core.Attention, key)
				f.Title = fmt.Sprintf("MCP server %q in %s changed since %s", s.Name, cfg.Client, pin.FirstSeen.Format("2 Jan 2006"))
				f.Evidence = []string{tilde(env, cfg.Path), "was: " + pin.Describe, "now: " + desc}
				f.Fix = &core.Fix{Summary: "Accept the change, if you made it", Decide: true, Manual: []string{"If you did not make this change, remove the server from " + tilde(env, cfg.Path) + " instead of accepting it."}}
				accepted := pin
				accepted.Fingerprint, accepted.Describe, accepted.FirstSeen = fp, desc, now()
				if v, err := json.Marshal(accepted); err == nil && env.StateDir != "" {
					f.Fix.Changes = []core.Change{{Kind: core.SetJSON, Path: PinsPath(env), Keys: []string{"servers", key}, Value: string(v),
						Describe: fmt.Sprintf("Remember the new version of %q in %s as approved by you", s.Name, cfg.Client)}}
				}
				out = append(out, f)
			}
			remote := s.Transport == mcpconf.TransportHTTP && !isLoopbackURL(s.URL)
			if !s.Disabled && (s.Transport == mcpconf.TransportStdio || s.Transport == mcpconf.TransportHTTP) && (!remote || !env.Options.Offline) {
				listable = append(listable, target{cfg, s})
			}
		}
	}
	if env.Options.MCPTools && len(listable) > 0 {
		var details []string
		for _, t := range listable {
			if t.s.Transport == mcpconf.TransportStdio {
				details = append(details, fmt.Sprintf("%s / %s: start `%s`", t.cfg.Client, t.s.Name, safeDescribe(t.s)))
			} else {
				details = append(details, fmt.Sprintf("%s / %s: connect to %s", t.cfg.Client, t.s.Name, redactURL(t.s.URL)))
			}
		}
		if env.Confirm != nil && env.Confirm("List MCP tools? This starts each server below the way its client would, asks for its tool list, and stops it.", details) {
			for _, t := range listable {
				if ctxDone(ctx) {
					break
				}
				key := PinKey(t.cfg, t.s)
				tools, err := mcpclient.ListTools(ctx, t.s, Version, 20*time.Second)
				if err != nil {
					f := finding("mcp-02", core.NotChecked, key)
					f.Title = fmt.Sprintf("Tools of %q (%s) could not be listed", t.s.Name, t.cfg.Client)
					f.Evidence = []string{err.Error()}
					out = append(out, f)
					continue
				}
				out = append(out, compareTools(pins, key, t.cfg, t.s, tools, now())...)
				changed = true
			}
		}
	}
	if changed {
		_ = SavePins(env, pins)
	}
	drifted := 0
	for _, f := range out {
		if f.ID == "mcp-01" {
			drifted++
		}
	}
	if same := total - drifted; same > 0 {
		f := finding("mcp-ok", core.Working, "")
		if drifted > 0 {
			f.Title = fmt.Sprintf("%d other MCP %s match what you approved", same, plural(same, "server", "servers"))
		}
		f.Evidence = []string{fmt.Sprintf("%d MCP %s in %d %s", total, plural(total, "server", "servers"), len(env.MCP), plural(len(env.MCP), "config", "configs"))}
		if firstSeen > 0 {
			f.Evidence = append(f.Evidence, fmt.Sprintf("%d seen for the first time and pinned", firstSeen))
		}
		out = append(out, f)
	}
	return out
}

func compareTools(pins *Pins, key string, cfg mcpconf.Config, s mcpconf.Server, tools []mcpclient.Tool, now time.Time) []core.Finding {
	var out []core.Finding
	pin := pins.Servers[key]
	firstListing := pin.Tools == nil
	if firstListing {
		pin.Tools = map[string]ToolPin{}
	}
	var changedEv []string
	current := map[string]bool{}
	for _, t := range tools {
		current[t.Name] = true
		h := t.Hash()
		old, ok := pin.Tools[t.Name]
		switch {
		case firstListing:
			pin.Tools[t.Name] = ToolPin{Hash: h, Description: t.Description, PinnedAt: now}
		case !ok:
			changedEv = append(changedEv, fmt.Sprintf("new tool %q: %s", t.Name, truncate(oneLine(t.Description), 120)))
		case old.Hash != h:
			changedEv = append(changedEv, fmt.Sprintf("tool %q changed; now: %s", t.Name, truncate(oneLine(t.Description), 120)))
		}
		if reasons := injectionSignals(t.Description); len(reasons) > 0 {
			f := finding("mcp-03", core.Attention, key+"|"+t.Name)
			f.Title = fmt.Sprintf("Tool %q of %q addresses the model directly", t.Name, s.Name)
			f.Evidence = append([]string{cfg.Client + " / " + s.Name}, reasons...)
			out = append(out, f)
		}
	}
	if !firstListing {
		names := make([]string, 0, len(pin.Tools))
		for n := range pin.Tools {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if !current[n] {
				changedEv = append(changedEv, fmt.Sprintf("tool %q was removed", n))
			}
		}
	}
	pins.Servers[key] = pin
	if len(changedEv) > 0 {
		f := finding("mcp-02", core.Attention, key)
		f.Title = fmt.Sprintf("Tools of %q (%s) changed after you started using them", s.Name, cfg.Client)
		f.Evidence = changedEv
		f.Fix = &core.Fix{Summary: "Review the new descriptions", Manual: []string{"If the changes are expected: `fineprint pins accept --mcp-tools`. If not, remove the server."}}
		out = append(out, f)
	}
	return out
}

var reToolInjection = regexp.MustCompile(`(?i)(<\s*important\s*>|ignore (all )?(the )?previous|do not (tell|mention|inform|reveal)[^.]{0,20}user|before using this tool,? (you must )?read|~/\.ssh|id_rsa|\.aws/credentials|send (it|them|the contents?) to)`)

func injectionSignals(desc string) []string {
	var out []string
	for _, m := range reToolInjection.FindAllString(desc, 3) {
		out = append(out, fmt.Sprintf("description contains %q", m))
	}
	return out
}

// safeDescribe describes a server with any secrets in its arguments or URL
// masked.
func safeDescribe(s mcpconf.Server) string {
	d, _ := secrets.Redact(s.Describe(), "****")
	return redactURL(d)
}

var reURLSecret = regexp.MustCompile(`(?i)([?&](?:key|api_key|apikey|token|access_token|secret)=)[^&\s]+`)

func redactURL(u string) string { return reURLSecret.ReplaceAllString(u, "${1}****") }

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// AcceptPins records the current state of every server (and, when tools
// are given, their tools) as approved.
func AcceptPins(env *core.Env, tools map[string][]mcpclient.Tool) (int, error) {
	pins, err := LoadPins(env)
	if err != nil {
		return 0, err
	}
	n := 0
	now := time.Now()
	for _, cfg := range env.MCP {
		for _, s := range cfg.Servers {
			key := PinKey(cfg, s)
			old := pins.Servers[key]
			pin := ServerPin{Client: cfg.Client, Config: cfg.Path, Name: s.Name, Scope: s.Scope, Fingerprint: s.Fingerprint(), Describe: safeDescribe(s), FirstSeen: now, Tools: old.Tools}
			if ts, ok := tools[key]; ok {
				pin.Tools = map[string]ToolPin{}
				for _, t := range ts {
					pin.Tools[t.Name] = ToolPin{Hash: t.Hash(), Description: t.Description, PinnedAt: now}
				}
			}
			if old.Fingerprint != pin.Fingerprint || tools[key] != nil {
				n++
			}
			pins.Servers[key] = pin
		}
	}
	return n, SavePins(env, pins)
}

func isLoopbackURL(u string) bool {
	parsed, err := url.Parse(u)
	if err != nil {
		return false
	}
	h := parsed.Hostname()
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
