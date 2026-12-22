package main

import (
	"fmt"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/threeum-cloud/fineprint/internal/brand"
)

const mono = `ui-monospace,SFMono-Regular,Menlo,Consolas,'DejaVu Sans Mono',monospace`

func svg(w, h float64, label, body string) string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f" role="img" aria-label="%s">
%s
</svg>
`, w, h, w, h, html.EscapeString(label), body)
}

// brandFiles writes the logo in each form. The logo draws itself once when
// the page opens. It stands still for people who ask for less motion.
func brandFiles() error {
	const draw = `<style>@media (prefers-reduced-motion:no-preference){
.l1,.l2,.l3,.l4,.ck{stroke-dasharray:1 2;animation:d .45s cubic-bezier(.3,.7,.3,1) both}
.l2{animation-delay:.12s}.l3{animation-delay:.24s}.l4{animation-delay:.36s}.ck{animation-delay:.62s}
.word>g>g{animation:w .5s ease-out both}
%s}
@keyframes d{0%%{stroke-dashoffset:1.2;opacity:0}15%%{opacity:1}to{stroke-dashoffset:0}}
@keyframes w{from{opacity:0}}
}</style>`
	var delays strings.Builder
	for i := 1; i <= 9; i++ {
		fmt.Fprintf(&delays, ".word>g>g:nth-child(%d){animation-delay:%.2fs}", i, .5+float64(i)*.06)
	}
	files := map[string]string{
		"docs/brand/icon.svg":           svg(64, 64, "Fineprint", brand.Icon()),
		"docs/brand/social-preview.svg": share(),
	}
	for theme, ink := range map[string]string{"light": brand.Ink, "dark": brand.Paper} {
		files["docs/brand/mark-"+theme+".svg"] = svg(64, 64, "Fineprint", brand.Mark(ink, brand.Blue))
		files["docs/brand/logo-"+theme+".svg"] = svg(brand.LogoWidth, brand.LogoHeight, "Fineprint", brand.Logo(ink, brand.Blue))
		files["docs/brand/logo-animated-"+theme+".svg"] = svg(brand.LogoWidth, brand.LogoHeight, "Fineprint", fmt.Sprintf(draw, delays.String())+"\n"+brand.Logo(ink, brand.Blue))
	}
	for path, s := range files {
		if err := write(path, s); err != nil {
			return err
		}
	}
	return nil
}

// share is the picture that shows when somebody shares a link to the
// repository. docs/brand/README.md says how to turn it into a PNG.
func share() string {
	const w, h = 1280.0, 640.0
	rows := []string{"Long prompts are no longer cut short", "Websites can no longer use your AI", "Models run on the GPU again"}
	var b strings.Builder
	fmt.Fprintf(&b, `<rect width="%.0f" height="%.0f" fill="#fff"/><g transform="translate(88 84) scale(1.5)">%s</g>`, w, h, brand.Logo(brand.Ink, brand.Blue))
	fmt.Fprintf(&b, `<g font-family="-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif" fill="%s"><text x="88" y="318" font-size="46" font-weight="650" letter-spacing="-1">Find what is quietly wrong</text><text x="88" y="374" font-size="46" font-weight="650" letter-spacing="-1">with your local AI. Fix it. Undo it.</text>`, brand.Ink)
	for i, r := range rows {
		y := 446 + float64(i)*50
		fmt.Fprintf(&b, `<g transform="translate(88 %.0f)"><circle cx="15" cy="0" r="15" fill="%s"/><path d="M8.5 .5l4.5 4.5 8.5-9.5" fill="none" stroke="%s" stroke-width="3.4" stroke-linecap="round" stroke-linejoin="round"/><text x="46" y="8" font-size="25">%s</text></g>`, y, brand.Blue, brand.Ink, r)
	}
	fmt.Fprintf(&b, `<text x="1192" y="554" font-size="22" text-anchor="end" fill="#59606c">Ollama · llama.cpp · LM Studio · vLLM · MLX</text></g><rect y="%.0f" width="%.0f" height="12" fill="%s"/>`, h-12, w, brand.Blue)
	return svg(w, h, "Fineprint: find what is quietly wrong with your local AI, fix it, undo it.", b.String())
}

// film builds a looping terminal animation. Each piece of text has a time
// at which it appears. The scenes follow each other in the same window.
type film struct {
	length float64 // seconds in one loop
	css    strings.Builder
	body   strings.Builder
	n      int
}

// show makes a class that is visible from one time to another.
func (f *film) show(from, to float64) string {
	f.n++
	pc := func(t float64) string { return fmt.Sprintf("%.2f%%", 100*t/f.length) }
	fmt.Fprintf(&f.css, "@keyframes k%d{0%%,%s{opacity:0}%s,%s{opacity:1}%s,to{opacity:0}}.k%d{animation-name:k%d}\n",
		f.n, pc(from), pc(from+.18), pc(to), pc(to+.3), f.n, f.n)
	return fmt.Sprintf("k%d", f.n)
}

type cue struct {
	text string // with ANSI colors
	at   float64
}

const (
	filmLine = 22.0
	filmTop  = 74.0
	filmPad  = 28.0
	filmChar = 8.43
)

// scene types a command, then shows its output line by line.
func (f *film) scene(command string, typeAt float64, lines []cue, end float64, first bool) {
	class := "s"
	if !first {
		class = "s later"
	}
	fmt.Fprintf(&f.body, `<g class="%s">`+"\n", class)
	fmt.Fprintf(&f.body, `<text y="%.0f"><tspan class="t %s" x="%.0f" fill="#8b93a1">$</tspan>`, filmTop, f.show(max(typeAt-.4, .01), end), filmPad)
	for i, r := range command {
		if r == ' ' {
			continue
		}
		fmt.Fprintf(&f.body, `<tspan class="t %s" x="%.1f">%c</tspan>`, f.show(typeAt+float64(i)*.035, end), filmPad+float64(i+2)*filmChar, r)
	}
	f.body.WriteString("</text>\n")
	for i, l := range lines {
		if spans, _ := colored(l.text, filmPad, filmChar); spans != "" {
			fmt.Fprintf(&f.body, "<text class=\"t %s\" y=\"%.0f\">%s</text>\n", f.show(l.at, end), filmTop+float64(i+1)*filmLine+8, spans)
		}
	}
	f.body.WriteString("</g>\n")
}

// story is the picture at the top of the README: find, fix, undo.
func story(report, fixes string) string {
	f := &film{length: 23}

	var first []cue
	at := .9
	titles := false
	for _, l := range strings.Split(report, "\n") {
		plain := strip(l)
		if plain == "NEEDS ATTENTION" {
			break
		}
		if plain == "RISKY" {
			titles = true
		}
		if titles && plain != "RISKY" && !strings.HasPrefix(plain, " [") {
			continue // the picture shows each title, without its details
		}
		first = append(first, cue{l, at})
		at += .13
		if plain == "" {
			at += .3
		}
	}

	var second []cue
	at = 11
	for _, l := range strings.Split(strings.TrimSpace(fixes), "\n") {
		plain := strip(l)
		if strings.HasPrefix(plain, "Check your own") {
			break
		}
		if strings.Contains(plain, "✓ solved") {
			at += .42
		}
		if strings.HasPrefix(plain, "Then Fineprint undid") {
			at += 1.2
		}
		second = append(second, cue{l, at})
	}

	f.scene("fineprint demo", .2, first, 9.2, true)
	f.scene("fineprint demo --fix", 9.8, second, 22.4, false)

	cols := 0
	for _, c := range append(append([]cue{}, first...), second...) {
		cols = max(cols, utf8.RuneCountInString(strip(c.text)))
	}
	w := filmPad*2 + float64(cols)*filmChar
	h := filmTop + float64(max(len(first), len(second)))*filmLine + 36
	style := fmt.Sprintf(`<style>.later{opacity:0}
@media (prefers-reduced-motion:no-preference){.later{opacity:1}.t{animation:%.0fs linear infinite both}
%s}</style>`, f.length, f.css.String())
	frame := window(w, h)
	return svg(w, h, "Fineprint checks a pretend computer and lists what to do first. Then it fixes ten problems, checks again, and undoes everything.",
		style+"\n"+frame+fmt.Sprintf(`<g font-family="%s" font-size="14" fill="#e6e9ee" xml:space="preserve">`+"\n%s</g>", mono, f.body.String()))
}

// window is the terminal window, with the logo in its title bar.
func window(w, h float64) string {
	return fmt.Sprintf(`<rect x=".5" y=".5" width="%.0f" height="%.0f" rx="14" fill="#14171c" stroke="#2b313b"/>
<path d="M1 44h%.0f" stroke="#2b313b"/>
<g fill="#3a414d"><circle cx="26" cy="22" r="5.5"/><circle cx="45" cy="22" r="5.5"/><circle cx="64" cy="22" r="5.5"/></g>
<g transform="translate(%.1f 10.5) scale(.22)">%s</g>
`, w-1, h-1, w-2, w/2-51, brand.Logo("#aab1be", brand.Blue))
}

// cycle shows the four steps of a fix.
func cycle(dark bool) string {
	ink, muted, line, card := brand.Ink, "#59606c", "#dfe4ec", "#f6f8fb"
	if dark {
		ink, muted, line, card = brand.Paper, "#a0a7b4", "#2b313b", "#161a20"
	}
	steps := []struct{ title, a, b, icon string }{
		{"Show", "You see every change", "before it happens", `<path d="M-9-6h18M-9 0h18M-9 6h10"/>`},
		{"Fix", "It saves a backup,", "then makes the change", `<path d="M-9 1l6 6L9-6"/>`},
		{"Check", "It checks again and says", "if the problem is solved", `<circle cx="-2" cy="-2" r="7"/><path d="M3.5 3.500L9 9"/>`},
		{"Undo", "One command puts", "everything back", `<path d="M-8-3h11a6 6 0 0 1 0 12h-6M-3-8l-5 5 5 5"/>`},
	}
	const w, h, cardW, gap = 900.0, 178.0, 204.0, 28.0
	var b strings.Builder
	b.WriteString(`<style>@media (prefers-reduced-motion:no-preference){.c{animation:c .5s cubic-bezier(.3,.7,.3,1) both}@keyframes c{from{opacity:0;transform:translateY(10px)}}}</style>` + "\n")
	fmt.Fprintf(&b, `<g font-family="-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif">`)
	for i, s := range steps {
		x := float64(i) * (cardW + gap)
		fmt.Fprintf(&b, `<g class="c" style="animation-delay:%.2fs">`, .2+float64(i)*.35)
		fmt.Fprintf(&b, `<rect x="%.1f" y=".5" width="%.0f" height="%.0f" rx="16" fill="%s" stroke="%s"/>`, x+.5, cardW-1, h-1, card, line)
		fmt.Fprintf(&b, `<circle cx="%.0f" cy="42" r="19" fill="%s"/><g transform="translate(%.0f 42)" fill="none" stroke="%s" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round">%s</g>`, x+39, brand.Blue, x+39, brand.Ink, s.icon)
		fmt.Fprintf(&b, `<text x="%.0f" y="96" font-size="20" font-weight="650" fill="%s">%s</text><text font-size="14.5" fill="%s"><tspan x="%.0f" y="123">%s</tspan><tspan x="%.0f" y="144">%s</tspan></text>`, x+20, ink, s.title, muted, x+20, s.a, x+20, s.b)
		if i > 0 {
			fmt.Fprintf(&b, `<path d="M%.0f 89h12M%.0f 84l5 5-5 5" fill="none" stroke="%s" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/>`, x-20, x-13, muted)
		}
		b.WriteString("</g>\n")
	}
	b.WriteString("</g>")
	return svg(w, h, "Fineprint shows the change, makes a backup and fixes the problem, checks again, and can undo everything.", b.String())
}
