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
}

func rule(id, desc, pattern string) Rule {
	return Rule{ID: id, Description: desc, re: regexp.MustCompile(pattern)}
}

// Rules are checked in order; the first match on a span wins, so the more
// specific prefixes (sk-ant-, sk-or-, sk-proj-) come before generic sk-.
var Rules = []Rule{
	rule("anthropic-api-key", "Anthropic API key", `\bsk-ant-(?:api03|admin01)-[A-Za-z0-9_\-]{80,120}`),
	rule("openrouter-api-key", "OpenRouter API key", `\bsk-or-v1-[a-f0-9]{64}\b`),
	rule("openai-api-key", "OpenAI API key", `\bsk-(?:proj|svcacct|admin)-[A-Za-z0-9_\-]{20,200}`),
	rule("openai-api-key-legacy", "OpenAI API key", `\bsk-[A-Za-z0-9]{20}T3BlbkFJ[A-Za-z0-9]{20}\b`),
	rule("huggingface-token", "Hugging Face access token", `\bhf_[A-Za-z]{34}\b`),
	rule("github-pat", "GitHub personal access token", `\bghp_[A-Za-z0-9]{36}\b`),
	rule("github-fine-grained-pat", "GitHub fine-grained token", `\bgithub_pat_[A-Za-z0-9_]{82}\b`),
	rule("github-oauth", "GitHub OAuth token", `\bgho_[A-Za-z0-9]{36}\b`),
	rule("aws-access-key-id", "AWS access key ID", `\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`),
	rule("google-api-key", "Google API key", `\bAIza[0-9A-Za-z_\-]{35}\b`),
	rule("groq-api-key", "Groq API key", `\bgsk_[A-Za-z0-9]{52}\b`),
	rule("slack-token", "Slack token", `\bxox[bpoas]-[0-9A-Za-z\-]{10,72}\b`),
	rule("stripe-secret-key", "Stripe secret key", `\b(?:sk|rk)_live_[0-9A-Za-z]{24,99}\b`),
	rule("notion-token", "Notion integration token", `\bntn_[0-9A-Za-z]{46}\b`),
	rule("private-key", "Private key", `-----BEGIN (?:RSA |EC |OPENSSH |DSA |PGP )?PRIVATE KEY(?: BLOCK)?-----`),
}

// Match is one secret found in a text.
type Match struct {
	RuleID      string `json:"rule"`
	Description string `json:"description"`
	// Line is 1-based.
	Line int `json:"line"`
	// Masked shows only a recognizable prefix, never the secret.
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
		for _, loc := range r.re.FindAllStringIndex(line, -1) {
			s, e := loc[0], loc[1]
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

// Mask keeps a short provider prefix so the user can recognize the key and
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
	lines, count := redactPrivateKeys(strings.SplitAfter(text, "\n"), marker)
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

var (
	reKeyBegin = Rules[len(Rules)-1].re
	reKeyEnd   = regexp.MustCompile(`-----END (?:[A-Z]+ )*PRIVATE KEY(?: BLOCK)?-----`)
	reKeyText  = regexp.MustCompile(`^[A-Za-z0-9+/=]*$`)
	reKeyInfo  = regexp.MustCompile(`^(?:Proc-Type|DEK-Info|Version|Comment|Hash|Charset|MessageID): `)
	reKeyRow   = regexp.MustCompile(`[A-Za-z0-9+/=]{40,}`)
	reKeyInOne = regexp.MustCompile(`^(?:[A-Za-z0-9+/=\s]|\\+[rn]|(?:Proc-Type|DEK-Info): [A-Za-z0-9,-]+)*`)
)

// redactPrivateKeys replaces whole private keys, which take many lines. The
// other rules only see one line.
func redactPrivateKeys(lines []string, marker string) ([]string, int) {
	var out []string
	count := 0
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		done := ""
		for {
			loc := reKeyBegin.FindStringIndex(line)
			if loc == nil {
				break
			}
			count++
			done += line[:loc[0]] + marker
			line = line[loc[1]:]
			if end := reKeyEnd.FindStringIndex(line); end != nil {
				if rest := withoutKey(line[:end[0]]); rest == "" {
					line = line[end[1]:]
				} else {
					line = rest + line[end[0]:]
				}
				continue
			}
			last, tail := keyLines(lines, i)
			if last == i { // cut off, or only the name of a key
				line = withoutKey(line)
				continue
			}
			i, line = last, tail
		}
		out = append(out, done+line)
	}
	return out, count
}

// withoutKey removes the text of a key from one line, and keeps commands.
func withoutKey(s string) string {
	if key := reKeyInOne.FindString(s); reKeyRow.MatchString(key) {
		s = s[len(strings.TrimRight(key, "\r\n")):]
	}
	return reKeyRow.ReplaceAllStringFunc(s, func(row string) string {
		if row[0] == '/' {
			return row // more likely a path
		}
		return ""
	})
}

// maxKeyLines is more than the longest private key in use needs.
const maxKeyLines = 200

// keyLines finds where the key that starts on lines[i] ends. It returns that
// line's number and what follows the key on it, or i when no key follows. It
// takes only lines with the shape of a key (long rows, then at most one short
// one), so a search for "BEGIN PRIVATE KEY" in the history never removes the
// commands after it.
func keyLines(lines []string, i int) (last int, tail string) {
	last = i
	short := false
	for n := i + 1; n < len(lines) && n <= i+maxKeyLines; n++ {
		if end := reKeyEnd.FindStringIndex(lines[n]); end != nil {
			if last > i && reKeyText.MatchString(strings.TrimSpace(lines[n][:end[0]])) {
				return n, lines[n][end[1]:]
			}
			break
		}
		// Shells keep the line break as a character at the end.
		text := strings.TrimSpace(strings.TrimRight(lines[n], keyLineEnd))
		if text == "" || last == i && reKeyInfo.MatchString(text) {
			continue
		}
		if !reKeyText.MatchString(text) || short && text[0] != '=' || last == i && (len(text) < 40 || text[0] == '/') {
			break
		}
		if len(text) < 40 {
			short = true
			continue
		}
		last = n
	}
	if last == i {
		return i, ""
	}
	return last, lines[last][len(strings.TrimRight(lines[last], keyLineEnd)):]
}

const keyLineEnd = "\r\n\\` "
