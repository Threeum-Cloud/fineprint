package render

import (
	"html/template"
	"io"
	"strconv"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/brand"
	"github.com/threeum-cloud/fineprint/internal/catalog"
	"github.com/threeum-cloud/fineprint/internal/core"
)

// The report is one static file: no scripts, no fonts or pictures from
// elsewhere, and a policy that blocks both. <details> does the folding.
var htmlTmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"label": func(s core.Severity) string { return s.Label() },
	"cls":   func(s core.Severity) string { return string(s) },
	"auto":  func(f *core.Fix) bool { return f.Automatic() },
	"first": firstStep,
	"rich":  rich,
	"logo": func() template.HTML {
		return template.HTML(brand.Logo("currentColor", brand.Blue)) //nolint:gosec // fixed drawing
	},
	"about": func(id string) *catalog.Entry {
		if e, ok := catalog.Get(id); ok && e.What != "" {
			return &e
		}
		return nil
	},
}).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<title>Fineprint report</title>
<style>
:root{--bg:#fff;--fg:#14171c;--muted:#59606c;--line:#e4e8ef;--soft:#f6f8fb;--blue:#8db4f0;--tint:#eef4fd;--risky:#c8372d;--attention:#d9730d;--working:#217a45;--not_checked:#6b7280}
@media (prefers-color-scheme:dark){:root{--bg:#0f1115;--fg:#eceef2;--muted:#a0a7b4;--line:#262b34;--soft:#161a20;--tint:#1b1e24;--risky:#ff7a6e;--attention:#ff9f45;--working:#5cc988;--not_checked:#a0a7b4}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",Inter,Roboto,sans-serif;-webkit-font-smoothing:antialiased}
main{max-width:820px;margin:0 auto;padding:56px 24px 80px}
.logo{display:block;width:158px;height:36px;margin:0 0 40px;color:var(--fg)}
h1{font-size:32px;line-height:1.2;letter-spacing:-.02em;margin:0 0 8px;font-weight:650}
.sub{color:var(--muted);margin:0}
.counts{display:grid;grid-template-columns:repeat(auto-fit,minmax(130px,1fr));gap:12px;margin:32px 0 0;padding:0;list-style:none}
.counts li{border:1px solid var(--line);border-radius:14px;padding:16px 18px}
.counts b{display:block;font-size:30px;line-height:1.1;font-weight:650;font-variant-numeric:tabular-nums}
.counts span{color:var(--muted);font-size:14px}
.counts .risky b{color:var(--risky)}.counts .attention b{color:var(--attention)}.counts .working b{color:var(--working)}
.start{background:var(--tint);border-radius:18px;padding:22px 24px;margin:24px 0 0}
.start h2{font-size:18px;margin:0 0 12px;letter-spacing:-.01em}
.start ol{margin:0;padding:0;list-style:none;counter-reset:n}
.start li{counter-increment:n;display:grid;grid-template-columns:28px 1fr;padding:8px 0}
.start li::before{content:counter(n);width:20px;height:20px;border-radius:50%;background:var(--blue);color:#14171c;font-size:12px;font-weight:650;display:grid;place-items:center;margin-top:2px}
.group{font-size:18px;margin:48px 0 14px;letter-spacing:-.01em}
.group i{display:inline-block;width:9px;height:9px;border-radius:50%;margin-right:10px;background:currentColor}
.group.risky i{color:var(--risky)}.group.attention i{color:var(--attention)}.group.working i{color:var(--working)}.group.not_checked i{color:var(--not_checked)}
.f{border:1px solid var(--line);border-radius:14px;padding:18px 20px;margin:0 0 12px}
.t{font-weight:600}
.new{background:var(--blue);color:#14171c;border-radius:999px;font-size:12px;font-weight:600;padding:2px 9px;margin-left:8px;white-space:nowrap}
.ev{margin:8px 0 0;padding:0;list-style:none;color:var(--muted);font:13px/1.6 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;overflow-wrap:anywhere}
.fix{margin-top:14px;padding-top:14px;border-top:1px solid var(--line)}
.fix p{margin:6px 0 0;color:var(--muted);font-size:15px}
code{font:13px/1.5 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;background:var(--soft);border:1px solid var(--line);border-radius:7px;padding:2px 7px;overflow-wrap:anywhere}
.cmd{display:block;margin-top:8px;padding:9px 12px;width:fit-content;max-width:100%}
.start .cmd{background:var(--bg)}
details{margin-top:12px;font-size:15px}
summary{cursor:pointer;color:var(--muted);width:fit-content}
details p{margin:8px 0 0}details b{font-weight:600}
.next{margin-top:12px;font-size:15px;color:var(--muted)}
a{color:inherit;text-decoration:underline;text-decoration-color:var(--blue);text-decoration-thickness:2px;text-underline-offset:3px}
.ok{border:1px solid var(--line);border-radius:14px;padding:4px 20px}
.ok div{padding:12px 0;border-top:1px solid var(--line)}.ok div:first-child{border-top:0}
footer{margin-top:56px;color:var(--muted);font-size:14px;border-top:1px solid var(--line);padding-top:20px}
@media (max-width:520px){main{padding:32px 16px 56px}h1{font-size:26px}}
@media print{main{padding:0}.f{break-inside:avoid}}
</style>
</head>
<body><main>
<svg class="logo" viewBox="0 0 464 106" role="img" aria-label="Fineprint">{{logo}}</svg>
<h1>{{.Headline}}</h1>
<p class="sub">Fineprint {{.Rep.Tool.Version}} · {{.Rep.StartedAt.Format "2 January 2006, 15:04 MST"}} · {{len .Running}} running runtimes, {{.Rep.Inventory.Models}} models, {{.Rep.Inventory.MCPConfigs}} MCP configs</p>
{{with .Rep.Since}}<p class="sub">Since {{.At.Format "2 January, 15:04 MST"}}: {{.New}} new, {{len .Gone}} gone</p>{{end}}
<ul class="counts">
<li class="risky"><b>{{index .Counts "risky"}}</b><span>risky</span></li>
<li class="attention"><b>{{index .Counts "attention"}}</b><span>need attention</span></li>
<li class="working"><b>{{index .Counts "working"}}</b><span>working</span></li>
{{with index .Counts "not_checked"}}<li><b>{{.}}</b><span>not checked</span></li>{{end}}
</ul>
{{with .First}}<section class="start"><h2>Do this first</h2><ol>
{{range .}}<li><div>{{.Title}}<code class="cmd">{{first .}}</code></div></li>
{{end}}</ol></section>{{end}}
{{range .Groups}}{{if .Findings}}
<h2 class="group {{cls .Sev}}"><i></i>{{label .Sev}}</h2>
{{if eq (cls .Sev) "working"}}<div class="ok">{{range .Findings}}<div>{{.Title}}{{if .Evidence}}<ul class="ev">{{range .Evidence}}<li>{{.}}</li>{{end}}</ul>{{end}}</div>{{end}}</div>
{{else}}{{range .Findings}}
<article class="f">
<div class="t">{{.Title}}{{if .New}}<span class="new">new</span>{{end}}</div>
{{if .Evidence}}<ul class="ev">{{range .Evidence}}<li>{{.}}</li>{{end}}</ul>{{end}}
{{if .KnownIssue}}<div class="next">Known issue: {{.KnownIssue}}</div>{{end}}
{{$id := .ID}}{{with .Fix}}<div class="fix"><b>{{.Summary}}</b>
{{if auto .}}<code class="cmd">fineprint fix {{$id}}</code>{{else if .Command}}<code class="cmd">{{.Command}}</code>{{end}}
{{range .Manual}}<p>{{rich .}}</p>{{end}}</div>{{end}}
{{if .Next}}<div class="next">You can also: {{range $i, $n := .Next}}{{if $i}} · {{end}}{{if $n.URL}}<a href="{{$n.URL}}" rel="noopener noreferrer">{{$n.Label}}</a>{{else}}{{$n.Label}}{{end}}{{end}}</div>{{end}}
{{with about .ID}}<details><summary>What this means ({{.ID}})</summary><p>{{rich .What}}</p>{{if .Why}}<p><b>Why it matters.</b> {{rich .Why}}</p>{{end}}{{if .Limits}}<p><b>What this does not prove.</b> {{rich .Limits}}</p>{{end}}</details>{{end}}
</article>
{{end}}{{end}}{{end}}{{end}}
{{with .Rep.Ignored}}<h2 class="group"><i></i>Ignored by you</h2><div class="ok">{{range .}}<div>{{.Finding.Title}}{{if .Reason}}<ul class="ev"><li>{{.Reason}}</li></ul>{{end}}</div>{{end}}</div>{{end}}
<footer>Made on this computer by Fineprint. Nothing in this report was sent anywhere. It can name your models, folders and servers, so look through it before you share it.</footer>
</main></body></html>
`))

// rich shows `text in backticks` as code. Everything is escaped first.
func rich(s string) template.HTML {
	parts := strings.Split(template.HTMLEscapeString(s), "`")
	if len(parts)%2 == 0 { // a backtick without a partner stays as it is
		return template.HTML(strings.Join(parts, "`")) //nolint:gosec // escaped above
	}
	for i := 1; i < len(parts); i += 2 {
		parts[i] = "<code>" + parts[i] + "</code>"
	}
	return template.HTML(strings.Join(parts, "")) //nolint:gosec // escaped above
}

type htmlGroup struct {
	Sev      core.Severity
	Findings []core.Finding
}

// HTML writes a self-contained static report (no scripts, no external
// resources).
func HTML(w io.Writer, rep *core.Report, noSuggestions bool) error {
	counts := map[string]int{}
	for s, n := range rep.Counts() {
		counts[string(s)] = n
	}
	var groups []htmlGroup
	for _, sev := range []core.Severity{core.Risky, core.Attention, core.NotChecked, core.Working} {
		g := htmlGroup{Sev: sev}
		for _, f := range rep.Findings {
			if f.Severity == sev {
				f.Next = visibleNext(f.Next, noSuggestions)
				g.Findings = append(g.Findings, f)
			}
		}
		groups = append(groups, g)
	}
	var running []core.RuntimeSummary
	for _, r := range rep.Inventory.Runtimes {
		if r.Running {
			running = append(running, r)
		}
	}
	return htmlTmpl.Execute(w, map[string]any{"Rep": rep, "Counts": counts, "Groups": groups, "Running": running, "First": First(rep), "Headline": headline(rep)})
}

// headline says in one sentence how things stand.
func headline(rep *core.Report) string {
	c := rep.Counts()
	switch {
	case c[core.Risky] > 0:
		return "Your local AI has " + number(c[core.Risky]) + plural(c[core.Risky], " risk", " risks") + " to fix"
	case c[core.Attention] > 0:
		return "No risks found, but your local AI can work better"
	case c[core.Working] > 0:
		return "Fineprint found nothing to fix"
	}
	return "No local AI found on this computer"
}

func number(n int) string {
	words := []string{"no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
	if n < len(words) {
		return words[n]
	}
	return strconv.Itoa(n)
}
