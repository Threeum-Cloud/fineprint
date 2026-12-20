// Package secrets finds API keys and tokens written in plain text.
//
// The provider rules are a small subset adapted from gitleaks
// (https://github.com/gitleaks/gitleaks, MIT License), chosen for the keys
// people paste into local AI and MCP configurations. A match is only
// reported when it has the provider's documented shape, so "Risky" stays
// rare and believable. Values are always masked before they leave this
// package.
package secrets

import (
	"bufio"
	"io"
	"regexp"
	"sort"
	"strings"
)

// Rule is one secret pattern.
type Rule struct {
	ID          string
	Description string
	re          *regexp.Regexp
	// group is the submatch that holds the secret (0 = whole match).
	group int
}

func rule(id, desc, pattern string, group int) Rule {
	return Rule{ID: id, Description: desc, re: regexp.MustCompile(pattern), group: group}
}

// Rules are checked in order; the first match on a span wins, so the more
// specific prefixes (sk-ant-, sk-or-, sk-proj-) come before generic sk-.
var Rules = []Rule{
	rule("anthropic-api-key", "Anthropic API key", `\bsk-ant-(?:api03|admin01)-[A-Za-z0-9_\-]{80,120}`, 0),
	rule("openrouter-api-key", "OpenRouter API key", `\bsk-or-v1-[a-f0-9]{64}\b`, 0),
	rule("openai-api-key", "OpenAI API key", `\bsk-(?:proj|svcacct|admin)-[A-Za-z0-9_\-]{20,200}`, 0),
	rule("openai-api-key-legacy", "OpenAI API key", `\bsk-[A-Za-z0-9]{20}T3BlbkFJ[A-Za-z0-9]{20}\b`, 0),
	rule("huggingface-token", "Hugging Face access token", `\bhf_[A-Za-z]{34}\b`, 0),
	rule("github-pat", "GitHub personal access token", `\bghp_[A-Za-z0-9]{36}\b`, 0),
	rule("github-fine-grained-pat", "GitHub fine-grained token", `\bgithub_pat_[A-Za-z0-9_]{82}\b`, 0),
	rule("github-oauth", "GitHub OAuth token", `\bgho_[A-Za-z0-9]{36}\b`, 0),
	rule("aws-access-key-id", "AWS access key ID", `\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`, 0),
	rule("google-api-key", "Google API key", `\bAIza[0-9A-Za-z_\-]{35}\b`, 0),
	rule("groq-api-key", "Groq API key", `\bgsk_[A-Za-z0-9]{52}\b`, 0),
	rule("slack-token", "Slack token", `\bxox[bpoas]-[0-9A-Za-z\-]{10,72}\b`, 0),
	rule("stripe-secret-key", "Stripe secret key", `\b(?:sk|rk)_live_[0-9A-Za-z]{24,99}\b`, 0),
	rule("notion-token", "Notion integration token", `\bntn_[0-9A-Za-z]{46}\b`, 0),
	rule("private-key", "Private key", `-----BEGIN (?:RSA |EC |OPENSSH |DSA |PGP )?PRIVATE KEY(?: BLOCK)?-----`, 0),
}

// Match is one secret found in a text.
type Match struct {
	RuleID      string `json:"rule"`
	Description string `json:"description"`
	// Line is 1-based.
	Line int `json:"line"`
	// Masked shows only a recognisable prefix, never the secret.
	Masked string `json:"masked"`
	// start/end are byte offsets of the secret within its line.
	start, end int
	raw        string
}

// Raw returns the unmasked value. It exists only so the fix package can
// redact the exact bytes; it must never be printed or stored.
func (m Match) Raw() string { return m.raw }

// ScanText scans a string line by line.
func ScanText(s string) []Match {
	return Scan(strings.NewReader(s))
}

// Scan scans a reader line by line. Lines longer than 1 MiB are skipped.
func Scan(r io.Reader) []Match {
	var out []Match
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	n := 0
	for sc.Scan() {
		n++
		out = append(out, scanLine(sc.Text(), n)...)
	}
	return out
}

func scanLine(line string, n int) []Match {
	var out []Match
	var taken [][2]int
	for _, r := range Rules {
		for _, loc := range r.re.FindAllStringSubmatchIndex(line, -1) {
			s, e := loc[2*r.group], loc[2*r.group+1]
			if overlaps(taken, s, e) {
				continue
			}
			if looksLikePlaceholder(line[s:e]) {
				continue
			}
			taken = append(taken, [2]int{s, e})
			out = append(out, Match{RuleID: r.ID, Description: r.Description, Line: n, Masked: Mask(line[s:e]), start: s, end: e, raw: line[s:e]})
		}
	}
	return out
}

func overlaps(spans [][2]int, s, e int) bool {
	for _, sp := range spans {
		if s < sp[1] && sp[0] < e {
			return true
		}
	}
	return false
}

// looksLikePlaceholder rejects documentation examples such as
// sk-proj-XXXXXXXXXXXXXXXXXXXXXXXX or keys made of one repeated character.
func looksLikePlaceholder(v string) bool {
	upper := strings.ToUpper(v)
	for _, p := range []string{"XXXXXXXX", "YOUR_", "<", "EXAMPLE", "REPLACE"} {
		if strings.Contains(upper, p) {
			return true
		}
	}
	counts := map[rune]int{}
	for _, c := range v {
		counts[c]++
	}
	return len(counts) < 6
}

// Mask keeps a short provider prefix so the user can recognise the key and
// hides everything else.
func Mask(v string) string {
	if strings.HasPrefix(v, "-----BEGIN") {
		return "-----BEGIN … PRIVATE KEY-----"
	}
	keep := 0
	for _, p := range []string{"sk-ant-api03-", "sk-ant-admin01-", "sk-or-v1-", "sk-proj-", "sk-svcacct-", "sk-admin-", "github_pat_", "sk_live_", "rk_live_", "ghp_", "gho_", "hf_", "gsk_", "ntn_", "AKIA", "ASIA", "AIza", "xoxb-", "xoxp-", "xoxa-", "xoxo-", "xoxs-", "sk-"} {
		if strings.HasPrefix(v, p) {
			keep = len(p)
			break
		}
	}
	return v[:keep] + "****"
}

// Redact replaces every secret in text with the given marker and reports
// how many were replaced.
func Redact(text, marker string) (string, int) {
	lines := strings.SplitAfter(text, "\n")
	count := 0
	for i, l := range lines {
		ms := scanLine(strings.TrimRight(l, "\r\n"), i+1)
		if len(ms) == 0 {
			continue
		}
		// replace from the end of the line so earlier offsets stay valid
		sort.Slice(ms, func(a, b int) bool { return ms[a].start > ms[b].start })
		for _, m := range ms {
			l = l[:m.start] + marker + l[m.end:]
			count++
		}
		lines[i] = l
	}
	return strings.Join(lines, ""), count
}
