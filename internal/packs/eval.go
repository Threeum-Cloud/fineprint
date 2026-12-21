package packs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
	"github.com/threeum-cloud/local-ai-doctor/internal/secrets"
)

const (
	maxFileBytes  = 1 << 20
	maxBodyBytes  = 4 << 20
	maxValueChars = 120
)

// Evaluate runs every check of p against env. Checks whose source does not
// exist on this machine (runtime not running, file absent) produce nothing.
func Evaluate(ctx context.Context, env *doctor.Env, p *Pack) []doctor.Finding {
	var out []doctor.Finding
	ran, fired := 0, 0
	for _, c := range p.Checks {
		fs, n := evalCheck(ctx, env, p, c)
		ran += n
		for _, f := range fs {
			if f.Severity != doctor.NotChecked {
				fired++
			}
		}
		out = append(out, fs...)
	}
	if ran > 0 && fired == 0 {
		out = append(out, doctor.Finding{
			ID: p.Name + ".ok", Check: "packs", Severity: doctor.Working,
			Title:    fmt.Sprintf("Check pack %s: %d %s passed", p.Name, ran, plural(ran, "check", "checks")),
			Evidence: []string{packSource(p)},
		})
	}
	return out
}

func packSource(p *Pack) string {
	if strings.HasPrefix(p.Dir, "builtin:") {
		return "built into aidoctor"
	}
	return "from " + p.Dir
}

// evalCheck returns findings and how many subjects were evaluated.
func evalCheck(ctx context.Context, env *doctor.Env, p *Pack, c Check) ([]doctor.Finding, int) {
	var out []doctor.Finding
	n := 0
	emit := func(subject string, values []string, found bool) {
		n++
		if !c.When.fires(values, found) {
			return
		}
		f := doctor.Finding{
			ID: p.FindingID(c), Check: "packs", Severity: doctor.Severity(c.Severity),
			Title: c.Title, Subject: subject,
		}
		shown := firstMatching(c.When, values)
		f.Evidence = append(f.Evidence, expand(c.Evidence, shown, subject))
		f.Evidence = append(f.Evidence, "check pack "+p.Name+" ("+packSource(p)+")")
		if c.Fix.Summary != "" || len(c.Fix.Steps) > 0 {
			f.Fix = &doctor.Fix{Summary: c.Fix.Summary, Manual: c.Fix.Steps}
		}
		out = append(out, f)
	}
	switch {
	case c.Source.Flag != "":
		for _, r := range env.RuntimesOf(c.Runtime) {
			if r.Process == nil {
				continue
			}
			v, ok := r.Process.Flag(c.Source.Flag)
			var vals []string
			if ok {
				vals = []string{v}
			}
			emit(doctor.RuntimeDisplayName(r.Kind), vals, ok)
		}
	case c.Source.HTTP != "":
		for _, r := range env.RuntimesOf(c.Runtime) {
			if !r.Reachable {
				continue
			}
			body, err := get(ctx, env.HTTP, r.Endpoint+c.Source.HTTP)
			if err != nil {
				n++
				out = append(out, doctor.Finding{ID: p.FindingID(c), Check: "packs", Severity: doctor.NotChecked,
					Title: c.Title + " (not checked)", Subject: r.Kind, Evidence: []string{err.Error()}})
				continue
			}
			vals, found, err := extract(body, c.Source.JSON)
			if err != nil {
				n++
				out = append(out, doctor.Finding{ID: p.FindingID(c), Check: "packs", Severity: doctor.NotChecked,
					Title: c.Title + " (not checked)", Subject: r.Kind, Evidence: []string{err.Error()}})
				continue
			}
			emit(doctor.RuntimeDisplayName(r.Kind), vals, found)
		}
	case c.Source.File != "":
		if checkFilePath(c.Source.File) != nil || env.Home == "" {
			return nil, 0
		}
		path := filepath.Join(env.Home, filepath.FromSlash(strings.TrimPrefix(c.Source.File, "~/")))
		data, err := readLimited(path)
		if err != nil {
			return nil, 0 // the file does not exist here: nothing to check
		}
		vals, found, err := extract(data, c.Source.JSON)
		if err != nil {
			return []doctor.Finding{{ID: p.FindingID(c), Check: "packs", Severity: doctor.NotChecked,
				Title: c.Title + " (not checked)", Subject: c.Source.File, Evidence: []string{err.Error()}}}, 1
		}
		emit(c.Source.File, vals, found)
	}
	return out, n
}

func (w When) fires(values []string, found bool) bool {
	switch {
	case w.Missing:
		return !found
	case w.Present:
		return found
	}
	for _, v := range values {
		if w.matchOne(v) {
			return true
		}
	}
	return false
}

func firstMatching(w When, values []string) string {
	if w.Missing {
		return "not set"
	}
	for _, v := range values {
		if w.Present || w.matchOne(v) {
			return v
		}
	}
	return ""
}

func (w When) matchOne(v string) bool {
	switch {
	case w.Equals != nil:
		return v == *w.Equals
	case w.Differs != nil:
		return v != *w.Differs
	case w.Matches != "":
		re, err := regexp.Compile(w.Matches)
		return err == nil && re.MatchString(v)
	case w.Below != nil, w.Above != nil:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return false
		}
		if w.Below != nil {
			return f < *w.Below
		}
		return f > *w.Above
	}
	return false
}

// expand fills {value} and {runtime}. Values are redacted and truncated
// so a pack can never put a secret or a large file into a report.
func expand(tpl, value, runtime string) string {
	if tpl == "" {
		tpl = "value: {value}"
	}
	value, _ = secrets.Redact(value, "****")
	value = strings.Join(strings.Fields(value), " ")
	if len(value) > maxValueChars {
		value = value[:maxValueChars] + "…"
	}
	return strings.NewReplacer("{value}", value, "{runtime}", runtime).Replace(tpl)
}

func get(ctx context.Context, c *http.Client, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "local-ai-doctor")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("GET %s: HTTP %d", req.URL.Path, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
}

func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, maxFileBytes))
}

// extract returns the values at path in a JSON document, or the whole text
// when path is empty.
func extract(data []byte, path string) ([]string, bool, error) {
	if path == "" {
		return []string{string(data)}, true, nil
	}
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, false, fmt.Errorf("not JSON: %w", err)
	}
	vals := walk(doc, splitPath(path))
	if len(vals) > 64 {
		vals = vals[:64]
	}
	var out []string
	for _, v := range vals {
		out = append(out, scalar(v))
	}
	return out, len(out) > 0, nil
}

type step struct {
	key   string
	all   bool
	index int // -1 when not indexing
}

func splitPath(p string) []step {
	var out []step
	for _, part := range strings.Split(p, ".") {
		s := step{key: part, index: -1}
		if i := strings.IndexByte(part, '['); i >= 0 && strings.HasSuffix(part, "]") {
			s.key = part[:i]
			inner := part[i+1 : len(part)-1]
			if inner == "*" {
				s.all = true
			} else if n, err := strconv.Atoi(inner); err == nil && n >= 0 {
				s.index = n
			}
		}
		out = append(out, s)
	}
	return out
}

func walk(v any, path []step) []any {
	if len(path) == 0 {
		return []any{v}
	}
	s := path[0]
	cur := v
	if s.key != "" {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		next, ok := m[s.key]
		if !ok {
			return nil
		}
		cur = next
	}
	switch {
	case s.all:
		arr, ok := cur.([]any)
		if !ok {
			return nil
		}
		var out []any
		for _, e := range arr {
			out = append(out, walk(e, path[1:])...)
		}
		return out
	case s.index >= 0:
		arr, ok := cur.([]any)
		if !ok || s.index >= len(arr) {
			return nil
		}
		return walk(arr[s.index], path[1:])
	}
	return walk(cur, path[1:])
}

func scalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case nil:
		return "null"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
