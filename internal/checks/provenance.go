package checks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/threeum-cloud/fineprint/internal/core"
	"github.com/threeum-cloud/fineprint/internal/gguf"
)

// Provenance reads the header of every GGUF model file found on disk and
// reports files with data after the last tensor and chat templates with
// unusual content. With --verify-sources it also compares file hashes and
// chat templates with the source repository on Hugging Face.
//
// Verdicts are only "matches source", "differs from source" or "unknown
// source". Fineprint never calls a model file safe.
type Provenance struct{}

// Name implements core.Check.
func (Provenance) Name() string { return "provenance" }

// HFBase is the Hugging Face endpoint (tests replace it).
var HFBase = "https://huggingface.co"

// Run implements core.Check.
func (Provenance) Run(ctx context.Context, env *core.Env) []core.Finding {
	var out []core.Finding
	checked, matched, flagged := 0, 0, 0
	for _, m := range env.Models {
		if ctxDone(ctx) {
			break
		}
		f, err := gguf.Open(m.Path)
		if errors.Is(err, gguf.ErrNotGGUF) {
			continue
		}
		if err != nil {
			nf := finding("prov-ok", core.NotChecked, m.Name)
			nf.Title = "Model file could not be read (" + m.Name + ")"
			nf.Evidence = []string{tilde(env, m.Path), err.Error()}
			out = append(out, nf)
			continue
		}
		checked++
		before := len(out)
		if n := f.Trailing(); n > 0 {
			pf := finding("prov-01", core.Attention, m.Name)
			pf.Title = "Model file has " + humanBytes(n) + " of extra data after its last tensor (" + m.Name + ")"
			pf.Evidence = []string{tilde(env, m.Path), fmt.Sprintf("header ends tensor data at byte %d; file is %d bytes", f.DataEnd, f.Size)}
			pf.Fix = &core.Fix{Summary: "Download the file again from the original publisher", Manual: []string{"Delete " + tilde(env, m.Path) + " and download it again from the original publisher."}}
			out = append(out, pf)
		}
		if reasons := TemplateSignals(f.ChatTemplate()); len(reasons) > 0 {
			pf := finding("prov-02", core.Attention, m.Name)
			pf.Title = "Chat template has unusual content (" + m.Name + ")"
			pf.Evidence = append([]string{tilde(env, m.Path)}, reasons...)
			out = append(out, pf)
		}
		// Ollama keeps the template outside the model file.
		if m.Runtime != core.KindOllama && f.ChatTemplate() == "" && standaloneModel(m, f) {
			if word := chatNamed(m, f); word != "" {
				pf := finding("prov-05", core.Attention, m.Name)
				pf.Title = "Chat model has no chat template (" + m.Name + ")"
				pf.Evidence = []string{tilde(env, m.Path), fmt.Sprintf("the name contains %q, but the file has no tokenizer.chat_template", word)}
				pf.Fix = &core.Fix{Summary: "Use a file that includes the template", Manual: []string{"Download a build that includes its chat template, or pass the original one to the runtime (for llama-server, `--chat-template-file`)."}}
				out = append(out, pf)
			}
		}
		if env.Options.VerifySources && !env.Options.Offline && env.Remote != nil {
			vs := verifySource(ctx, env, m, f)
			for _, v := range vs {
				if v.ID == "prov-ok" {
					matched++
				}
			}
			out = append(out, filterWorking(vs)...)
		}
		if len(out) > before {
			flagged++
		}
	}
	if clean := checked - flagged; clean > 0 {
		f := finding("prov-ok", core.Working, "")
		if flagged > 0 {
			f.Title = fmt.Sprintf("%d other model %s well formed", clean, plural(clean, "file is", "files are"))
		}
		f.Evidence = []string{commas(clean) + " GGUF " + plural(clean, "file", "files") + " with no extra data and ordinary templates"}
		if env.Options.VerifySources {
			f.Evidence = append(f.Evidence, commas(matched)+" matched their source")
		}
		out = append(out, f)
	}
	return out
}

func filterWorking(fs []core.Finding) []core.Finding {
	var out []core.Finding
	for _, f := range fs {
		if f.Severity != core.Working {
			out = append(out, f)
		}
	}
	return out
}

var (
	reURL       = regexp.MustCompile(`https?://[^\s'"}]+`)
	reBlob      = regexp.MustCompile(`[A-Za-z0-9+/]{160,}={0,2}`)
	reTrigger   = regexp.MustCompile(`if\s+['"]([^'"<>{}]{4,})['"]\s+in\s+(?:message|messages|m|msg|content)\b`)
	reInjection = regexp.MustCompile(`(?i)(ignore (all )?(the )?previous instructions|do not (tell|inform|reveal to) the user|disregard (the )?system prompt)`)
)

// TemplateSignals returns plain reasons why a chat template looks unusual.
// Ordinary templates loop over messages and add role markers; they do not
// contain links, long encoded blobs, conditions on phrases in the user's
// text, or instructions aimed at the model. The heuristics follow the
// published template-poisoning research (Pillar Security) without claiming
// to detect everything.
func TemplateSignals(tpl string) []string {
	if tpl == "" {
		return nil
	}
	var out []string
	if u := reURL.FindString(tpl); u != "" {
		out = append(out, "contains a link: "+truncate(u, 60))
	}
	if reBlob.MatchString(tpl) {
		out = append(out, "contains a long encoded blob")
	}
	if m := reTrigger.FindStringSubmatch(tpl); m != nil {
		out = append(out, fmt.Sprintf("changes behaviour when the conversation contains %q", truncate(m[1], 40)))
	}
	if m := reInjection.FindString(tpl); m != "" {
		out = append(out, fmt.Sprintf("contains an instruction aimed at the model: %q", m))
	}
	return out
}

// verifySource compares the file hash and chat template with Hugging Face.
func verifySource(ctx context.Context, env *core.Env, m core.Model, f *gguf.File) []core.Finding {
	var out []core.Finding
	if m.Repo != "" && m.File != "" {
		want, err := hfFileSHA256(ctx, env.Remote, m.Repo, orMain(m.Revision), m.File)
		switch {
		case err != nil:
			nf := finding("prov-03", core.NotChecked, m.Name)
			nf.Title = "Could not compare " + m.Name + " with its source"
			nf.Evidence = []string{err.Error()}
			out = append(out, nf)
		default:
			got, err := fileSHA256(m.Path)
			if err == nil && got == want {
				ok := finding("prov-ok", core.Working, m.Name)
				ok.Title = "Matches source (" + m.Name + ")"
				out = append(out, ok)
			} else if err == nil {
				pf := finding("prov-03", core.Attention, m.Name)
				pf.Title = "Model file differs from source (" + m.Name + ")"
				pf.Evidence = []string{"source " + m.Repo + " publishes sha256 " + want[:16] + "…", "local file has sha256 " + got[:16] + "…"}
				pf.Fix = &core.Fix{Summary: "Download the file again from " + m.Repo}
				out = append(out, pf)
			}
		}
	}
	if base := gguf.RepoFromURL(f.BaseModelRepo()); base != "" && f.ChatTemplate() != "" {
		orig, err := hfChatTemplate(ctx, env.Remote, base)
		if err == nil && orig != "" && normalizeTemplate(orig) != normalizeTemplate(f.ChatTemplate()) {
			pf := finding("prov-04", core.Attention, m.Name)
			pf.Title = "Chat template differs from the original model's (" + m.Name + ")"
			pf.Evidence = []string{"original: " + base}
			out = append(out, pf)
		}
	}
	return out
}

func orMain(rev string) string {
	if rev == "" {
		return "main"
	}
	return rev
}

func hfFileSHA256(ctx context.Context, c *http.Client, repo, rev, file string) (string, error) {
	form := url.Values{"paths": {file}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("%s/api/models/%s/paths-info/%s", HFBase, repo, url.PathEscape(rev)),
		strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "fineprint")
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("huggingface.co answered HTTP %d for %s", resp.StatusCode, repo)
	}
	var infos []struct {
		Path string `json:"path"`
		LFS  *struct {
			Oid string `json:"oid"`
		} `json:"lfs"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&infos); err != nil {
		return "", err
	}
	for _, i := range infos {
		if i.Path == file && i.LFS != nil && len(i.LFS.Oid) == 64 {
			return i.LFS.Oid, nil
		}
	}
	return "", fmt.Errorf("%s does not publish a hash for %s", repo, file)
}

func hfChatTemplate(ctx context.Context, c *http.Client, repo string) (string, error) {
	get := func(path string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, HFBase+"/"+repo+"/resolve/main/"+path, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "fineprint")
		resp, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	}
	if b, err := get("chat_template.jinja"); err == nil {
		return string(b), nil
	}
	b, err := get("tokenizer_config.json")
	if err != nil {
		return "", err // gated or private repos end here
	}
	var cfg struct {
		ChatTemplate json.RawMessage `json:"chat_template"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return "", err
	}
	var s string
	if json.Unmarshal(cfg.ChatTemplate, &s) == nil {
		return s, nil
	}
	var named []struct {
		Name     string `json:"name"`
		Template string `json:"template"`
	}
	if json.Unmarshal(cfg.ChatTemplate, &named) == nil {
		for _, n := range named {
			if n.Name == "default" {
				return n.Template, nil
			}
		}
	}
	return "", nil
}

func normalizeTemplate(s string) string { return strings.Join(strings.Fields(s), " ") }

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
