package render

import (
	"html/template"
	"io"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

var htmlTmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"label": func(s doctor.Severity) string { return s.Label() },
	"cls":   func(s doctor.Severity) string { return string(s) },
	"auto":  func(f *doctor.Fix) bool { return f.Automatic() },
}).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<title>Local AI Doctor report</title>
<style>
:root{--bg:#fff;--fg:#1b1d22;--muted:#5d6370;--line:#e3e5ea;--card:#f7f8fa;--risky:#c0362c;--attention:#b26b00;--working:#1f7a3f;--not_checked:#6b7280;--accent:#3d6fd6}
@media (prefers-color-scheme:dark){:root{--bg:#111317;--fg:#e8eaee;--muted:#9aa1ad;--line:#2a2e36;--card:#181b21;--risky:#ff6b5e;--attention:#f2a93b;--working:#4cc27a;--not_checked:#9aa1ad;--accent:#8db4f0}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Inter,Roboto,sans-serif}
main{max-width:860px;margin:0 auto;padding:40px 20px 64px}
h1{font-size:24px;margin:0 0 4px}.sub{color:var(--muted);margin:0 0 24px}
.summary{display:flex;gap:12px;flex-wrap:wrap;margin-bottom:28px}
.pill{border:1px solid var(--line);border-radius:999px;padding:6px 14px;background:var(--card)}
.pill b{font-variant-numeric:tabular-nums}
h2{font-size:13px;letter-spacing:.06em;text-transform:uppercase;margin:32px 0 10px}
h2.risky{color:var(--risky)}h2.attention{color:var(--attention)}h2.working{color:var(--working)}h2.not_checked{color:var(--not_checked)}
.f{border:1px solid var(--line);border-left:4px solid var(--line);border-radius:8px;background:var(--card);padding:14px 16px;margin:0 0 10px}
.f.risky{border-left-color:var(--risky)}.f.attention{border-left-color:var(--attention)}.f.working{border-left-color:var(--working)}.f.not_checked{border-left-color:var(--not_checked)}
.t{font-weight:600}.ev{margin:6px 0 0;padding:0;list-style:none;color:var(--muted);font:13px/1.5 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;overflow-wrap:anywhere}
.fix{margin-top:8px}.fix code,.id code{background:var(--bg);border:1px solid var(--line);border-radius:4px;padding:1px 5px;font-size:13px}
.id{color:var(--muted);font-size:13px;margin-top:6px}.next{margin-top:6px;font-size:14px}
a{color:var(--accent)}footer{margin-top:40px;color:var(--muted);font-size:13px;border-top:1px solid var(--line);padding-top:16px}
</style>
</head>
<body><main>
<h1>Local AI Doctor report</h1>
<p class="sub">Version {{.Rep.Tool.Version}} · {{.Rep.StartedAt.Format "2 Jan 2006 15:04 MST"}} · {{len .Running}} running runtimes, {{.Rep.Inventory.Models}} models, {{.Rep.Inventory.MCPConfigs}} MCP configs</p>
<div class="summary">
<span class="pill"><b>{{index .Counts "risky"}}</b> risky</span>
<span class="pill"><b>{{index .Counts "attention"}}</b> need attention</span>
<span class="pill"><b>{{index .Counts "working"}}</b> working</span>
{{with index .Counts "not_checked"}}<span class="pill"><b>{{.}}</b> not checked</span>{{end}}
</div>
{{range .Groups}}{{if .Findings}}
<h2 class="{{cls .Sev}}">{{label .Sev}}</h2>
{{range .Findings}}
<div class="f {{cls .Severity}}">
<div class="t">{{.Title}}</div>
{{if .Evidence}}<ul class="ev">{{range .Evidence}}<li>{{.}}</li>{{end}}</ul>{{end}}
{{if .KnownIssue}}<div class="next">Known issue: {{.KnownIssue}}</div>{{end}}
{{with .Fix}}<div class="fix">Fix: {{.Summary}}{{if auto .}} · run <code>aidoctor fix</code>{{end}}{{range .Manual}}<div>{{.}}</div>{{end}}</div>{{end}}
{{if .Next}}<div class="next">Next: {{range $i, $n := .Next}}{{if $i}} · {{end}}{{if $n.URL}}<a href="{{$n.URL}}" rel="noopener noreferrer">{{$n.Label}}</a>{{else}}{{$n.Label}}{{end}}{{end}}</div>{{end}}
<div class="id">Why: <code>aidoctor explain {{.ID}}</code></div>
</div>
{{end}}{{end}}{{end}}
<footer>Generated on this computer by Local AI Doctor. Nothing in this report was sent anywhere. Links open only if you click them.</footer>
</main></body></html>
`))

type htmlGroup struct {
	Sev      doctor.Severity
	Findings []doctor.Finding
}

// HTML writes a self-contained static report (no scripts, no external
// resources).
func HTML(w io.Writer, rep *doctor.Report, noSuggestions bool) error {
	counts := map[string]int{}
	for s, n := range rep.Counts() {
		counts[string(s)] = n
	}
	var groups []htmlGroup
	for _, sev := range []doctor.Severity{doctor.Risky, doctor.Attention, doctor.NotChecked, doctor.Working} {
		g := htmlGroup{Sev: sev}
		for _, f := range rep.Findings {
			if f.Severity == sev {
				f.Next = visibleNext(f.Next, noSuggestions)
				g.Findings = append(g.Findings, f)
			}
		}
		groups = append(groups, g)
	}
	var running []doctor.RuntimeSummary
	for _, r := range rep.Inventory.Runtimes {
		if r.Running {
			running = append(running, r)
		}
	}
	return htmlTmpl.Execute(w, map[string]any{"Rep": rep, "Counts": counts, "Groups": groups, "Running": running})
}
