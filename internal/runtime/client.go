// Package runtime contains small, read-mostly clients for the HTTP APIs of
// local AI runtimes: Ollama, llama.cpp's llama-server, LM Studio, vLLM and
// any OpenAI-compatible server (MLX, LocalAI and others).
//
// Only the fields Fineprint needs are decoded, and every response is size
// limited. The only calls that do work on the server (generate, chat,
// tokenize) are used by deep checks that the user opted into.
package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const maxBody = 8 << 20

// ErrNotFound is returned for HTTP 404, which usually means the server is
// not the runtime Fineprint expected on that port.
var ErrNotFound = errors.New("endpoint not found")

// Client wraps an *http.Client for one base URL.
type Client struct {
	Base string
	HTTP *http.Client
}

// New returns a client for base (for example http://127.0.0.1:11434).
func New(base string, c *http.Client) *Client {
	if c == nil {
		c = http.DefaultClient
	}
	return &Client{Base: strings.TrimRight(base, "/"), HTTP: c}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "fineprint")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode/100 != 2 {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		return fmt.Errorf("%s %s: HTTP %d %s", method, path, resp.StatusCode, msg)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s %s: unexpected response: %w", method, path, err)
	}
	return nil
}

// Get decodes a GET response.
func (c *Client) Get(ctx context.Context, path string, out any) error {
	return c.do(ctx, http.MethodGet, path, nil, out)
}

// Post decodes a POST response.
func (c *Client) Post(ctx context.Context, path string, in, out any) error {
	return c.do(ctx, http.MethodPost, path, in, out)
}

// ----- Ollama -----

// OllamaRunning is one entry of GET /api/ps.
type OllamaRunning struct {
	Name     string `json:"name"`
	Model    string `json:"model"`
	Size     int64  `json:"size"`
	SizeVRAM int64  `json:"size_vram"`
	// ContextLength is reported by recent Ollama versions.
	ContextLength int `json:"context_length"`
	Details       struct {
		ParameterSize     string `json:"parameter_size"`
		QuantizationLevel string `json:"quantization_level"`
		Family            string `json:"family"`
	} `json:"details"`
}

// OllamaVersion calls GET /api/version.
func (c *Client) OllamaVersion(ctx context.Context) (string, error) {
	var v struct {
		Version string `json:"version"`
	}
	if err := c.Get(ctx, "/api/version", &v); err != nil {
		return "", err
	}
	if v.Version == "" {
		return "", errors.New("no version in /api/version")
	}
	return v.Version, nil
}

// OllamaPS calls GET /api/ps.
func (c *Client) OllamaPS(ctx context.Context) ([]OllamaRunning, error) {
	var v struct {
		Models []OllamaRunning `json:"models"`
	}
	err := c.Get(ctx, "/api/ps", &v)
	return v.Models, err
}

// OllamaShow is the subset of POST /api/show that Fineprint reads.
type OllamaShow struct {
	Parameters string         `json:"parameters"`
	ModelInfo  map[string]any `json:"model_info"`
	Template   string         `json:"template"`
}

// TrainedContext returns <arch>.context_length from model_info.
func (s OllamaShow) TrainedContext() int {
	arch, _ := s.ModelInfo["general.architecture"].(string)
	if v, ok := s.ModelInfo[arch+".context_length"].(float64); ok {
		return int(v)
	}
	for k, v := range s.ModelInfo {
		if strings.HasSuffix(k, ".context_length") {
			if f, ok := v.(float64); ok {
				return int(f)
			}
		}
	}
	return 0
}

// NumCtx returns num_ctx from the Modelfile parameters, if set.
func (s OllamaShow) NumCtx() int {
	for _, line := range strings.Split(s.Parameters, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "num_ctx" {
			var n int
			if _, err := fmt.Sscanf(f[1], "%d", &n); err == nil {
				return n
			}
		}
	}
	return 0
}

// OllamaShowModel calls POST /api/show.
func (c *Client) OllamaShowModel(ctx context.Context, model string) (OllamaShow, error) {
	var v OllamaShow
	err := c.Post(ctx, "/api/show", map[string]any{"model": model}, &v)
	return v, err
}

// OllamaTag is one entry of GET /api/tags.
type OllamaTag struct {
	Name string `json:"name"`
	// RemoteHost and RemoteModel are set for models that run on another
	// computer, such as Ollama's cloud.
	RemoteHost  string `json:"remote_host"`
	RemoteModel string `json:"remote_model"`
}

// OllamaTags calls GET /api/tags.
func (c *Client) OllamaTags(ctx context.Context) ([]OllamaTag, error) {
	var v struct {
		Models []OllamaTag `json:"models"`
	}
	err := c.Get(ctx, "/api/tags", &v)
	return v.Models, err
}

// OllamaCloudOff calls GET /api/status and reports whether Ollama's cloud
// features are turned off. Older versions do not have the endpoint.
func (c *Client) OllamaCloudOff(ctx context.Context) (bool, error) {
	var v struct {
		Cloud struct {
			Disabled bool `json:"disabled"`
		} `json:"cloud"`
	}
	err := c.Get(ctx, "/api/status", &v)
	return v.Cloud.Disabled, err
}

// AllowsOrigin asks for path the way a page on origin would, and reports
// whether the server tells the browser that the page may read the answer.
func (c *Client) AllowsOrigin(ctx context.Context, path, origin string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+path, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Origin", origin)
	req.Header.Set("User-Agent", "fineprint")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
	if resp.StatusCode/100 != 2 {
		return false, nil
	}
	allowed := resp.Header.Get("Access-Control-Allow-Origin")
	return allowed == "*" || strings.EqualFold(allowed, origin), nil
}

// ----- llama.cpp llama-server -----

// LlamaProps is the subset of GET /props that Fineprint reads.
type LlamaProps struct {
	BuildInfo string `json:"build_info"`
	ModelPath string `json:"model_path"`
	NCtx      int    `json:"n_ctx"`
	Default   struct {
		NCtx int `json:"n_ctx"`
	} `json:"default_generation_settings"`
	TotalSlots int `json:"total_slots"`
}

// Ctx returns the per-slot context size the server will use.
func (p LlamaProps) Ctx() int {
	if p.Default.NCtx > 0 {
		return p.Default.NCtx
	}
	return p.NCtx
}

// Build returns the build number such as "b13467" from build_info.
func (p LlamaProps) Build() string {
	b := p.BuildInfo
	if i := strings.IndexByte(b, '-'); i > 0 {
		b = b[:i]
	}
	if strings.HasPrefix(b, "b") {
		return b
	}
	return ""
}

// LlamaProps calls GET /props.
func (c *Client) LlamaProps(ctx context.Context) (LlamaProps, error) {
	var v LlamaProps
	err := c.Get(ctx, "/props", &v)
	return v, err
}

// LlamaTrainedContext reads n_ctx_train from GET /v1/models.
func (c *Client) LlamaTrainedContext(ctx context.Context) (int, error) {
	var v struct {
		Data []struct {
			Meta struct {
				NCtxTrain int `json:"n_ctx_train"`
			} `json:"meta"`
		} `json:"data"`
	}
	if err := c.Get(ctx, "/v1/models", &v); err != nil {
		return 0, err
	}
	if len(v.Data) == 0 {
		return 0, errors.New("no model loaded")
	}
	return v.Data[0].Meta.NCtxTrain, nil
}

// LlamaTokenize calls POST /tokenize and returns the token count.
func (c *Client) LlamaTokenize(ctx context.Context, text string) (int, error) {
	var v struct {
		Tokens []json.RawMessage `json:"tokens"`
	}
	if err := c.Post(ctx, "/tokenize", map[string]any{"content": text}, &v); err != nil {
		return 0, err
	}
	return len(v.Tokens), nil
}

// ----- LM Studio -----

// LMStudioModel is one entry of GET /api/v0/models.
type LMStudioModel struct {
	ID               string `json:"id"`
	Type             string `json:"type"`
	State            string `json:"state"`
	MaxContextLength int    `json:"max_context_length"`
	// LoadedContextLength is set while the model is loaded.
	LoadedContextLength int    `json:"loaded_context_length"`
	Quantization        string `json:"quantization"`
}

// LMStudioModels calls GET /api/v0/models.
func (c *Client) LMStudioModels(ctx context.Context) ([]LMStudioModel, error) {
	var v struct {
		Data []LMStudioModel `json:"data"`
	}
	err := c.Get(ctx, "/api/v0/models", &v)
	return v.Data, err
}

// ----- vLLM -----

// VLLMVersion calls GET /version.
func (c *Client) VLLMVersion(ctx context.Context) (string, error) {
	var v struct {
		Version string `json:"version"`
	}
	if err := c.Get(ctx, "/version", &v); err != nil {
		return "", err
	}
	return v.Version, nil
}

// ----- OpenAI-compatible -----

// Models calls GET /v1/models and returns model IDs.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	var v struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.Get(ctx, "/v1/models", &v); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(v.Data))
	for _, d := range v.Data {
		ids = append(ids, d.ID)
	}
	return ids, nil
}

// ChatRequest is a minimal OpenAI chat completion request.
type ChatRequest struct {
	Model       string        `json:"model"`
	Messages    []ChatMessage `json:"messages"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
	Temperature float64       `json:"temperature"`
	Tools       []any         `json:"tools,omitempty"`
	Stream      bool          `json:"stream"`
}

// ChatMessage is one message.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatResponse is the subset Fineprint reads.
type ChatResponse struct {
	Choices []struct {
		Message struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens int `json:"prompt_tokens"`
	} `json:"usage"`
}

// Chat calls POST /v1/chat/completions.
func (c *Client) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	var v ChatResponse
	err := c.Post(ctx, "/v1/chat/completions", req, &v)
	return v, err
}
