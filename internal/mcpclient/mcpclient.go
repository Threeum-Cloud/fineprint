// Package mcpclient lists the tools of an MCP server, over stdio or
// Streamable HTTP. It implements only initialize and tools/list.
//
// Listing tools of a stdio server means starting the server the way its
// client would, so Doctor asks the user first and shows the exact command.
package mcpclient

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/threeum-cloud/local-ai-doctor/internal/mcpconf"
)

// ProtocolVersion is the MCP protocol version Doctor offers.
const ProtocolVersion = "2025-06-18"

// Tool is one tool as the server describes it.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// Hash covers everything the model reads about the tool: name,
// description and input schema (re-encoded so key order does not matter).
func (t Tool) Hash() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00", t.Name, t.Description)
	var v any
	if json.Unmarshal(t.InputSchema, &v) == nil {
		b, _ := json.Marshal(v) // encoding/json sorts map keys
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))
}

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func initParams(version string) map[string]any {
	return map[string]any{
		"protocolVersion": ProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "local-ai-doctor", "version": version},
	}
}

type transport interface {
	call(ctx context.Context, id int, method string, params any) (json.RawMessage, error)
	notify(ctx context.Context, method string) error
	close()
}

// ListTools connects to the server, lists every tool (following
// pagination) and disconnects.
func ListTools(ctx context.Context, s mcpconf.Server, version string, timeout time.Duration) ([]Tool, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var t transport
	var err error
	switch s.Transport {
	case mcpconf.TransportStdio:
		t, err = startStdio(ctx, s)
	case mcpconf.TransportHTTP:
		t = &httpTransport{url: s.URL, headers: s.Headers, client: &http.Client{Timeout: timeout}}
	default:
		return nil, fmt.Errorf("the %s transport is not supported for listing tools yet", s.Transport)
	}
	if err != nil {
		return nil, err
	}
	defer t.close()
	if _, err := t.call(ctx, 1, "initialize", initParams(version)); err != nil {
		return nil, fmt.Errorf("initialize: %w", err)
	}
	if err := t.notify(ctx, "notifications/initialized"); err != nil {
		return nil, err
	}
	var tools []Tool
	cursor := ""
	for page := 0; page < 50; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		res, err := t.call(ctx, 2+page, "tools/list", params)
		if err != nil {
			return nil, fmt.Errorf("tools/list: %w", err)
		}
		var r struct {
			Tools      []Tool `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := json.Unmarshal(res, &r); err != nil {
			return nil, err
		}
		tools = append(tools, r.Tools...)
		if r.NextCursor == "" {
			break
		}
		cursor = r.NextCursor
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	return tools, nil
}

// ----- stdio -----

type stdioTransport struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	lines chan []byte
}

func startStdio(ctx context.Context, s mcpconf.Server) (*stdioTransport, error) {
	if s.Command == "" {
		return nil, errors.New("no command configured")
	}
	cmd := exec.CommandContext(ctx, s.Command, s.Args...)
	cmd.Env = os.Environ()
	for k, v := range s.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stderr = io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	t := &stdioTransport{cmd: cmd, stdin: stdin, lines: make(chan []byte, 16)}
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 16<<20)
		for sc.Scan() {
			b := append([]byte(nil), sc.Bytes()...)
			select {
			case t.lines <- b:
			case <-ctx.Done():
				return
			}
		}
		close(t.lines)
	}()
	return t, nil
}

func (t *stdioTransport) send(m rpcMsg) error {
	m.JSONRPC = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = t.stdin.Write(append(b, '\n'))
	return err
}

func (t *stdioTransport) call(ctx context.Context, id int, method string, params any) (json.RawMessage, error) {
	want := json.RawMessage(fmt.Sprint(id))
	if err := t.send(rpcMsg{ID: want, Method: method, Params: params}); err != nil {
		return nil, err
	}
	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("no answer: %w", ctx.Err())
		case line, ok := <-t.lines:
			if !ok {
				return nil, errors.New("server exited")
			}
			var m rpcMsg
			if json.Unmarshal(line, &m) != nil {
				continue // log output on stdout
			}
			if m.Method != "" && len(m.ID) > 0 {
				// a request from the server (roots/list, sampling): answer with an empty result
				_ = t.send(rpcMsg{ID: m.ID, Result: json.RawMessage(`{}`)})
				continue
			}
			if !bytes.Equal(bytes.TrimSpace(m.ID), want) {
				continue
			}
			if m.Error != nil {
				return nil, fmt.Errorf("server error %d: %s", m.Error.Code, m.Error.Message)
			}
			return m.Result, nil
		}
	}
}

func (t *stdioTransport) notify(ctx context.Context, method string) error {
	return t.send(rpcMsg{Method: method})
}

func (t *stdioTransport) close() {
	_ = t.stdin.Close()
	done := make(chan struct{})
	go func() { _ = t.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = t.cmd.Process.Kill()
		<-done
	}
}

// ----- Streamable HTTP -----

type httpTransport struct {
	url     string
	headers map[string]string
	client  *http.Client
	session string
}

func (t *httpTransport) post(ctx context.Context, m rpcMsg) (*http.Response, error) {
	m.JSONRPC = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", ProtocolVersion)
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	if t.session != "" {
		req.Header.Set("Mcp-Session-Id", t.session)
	}
	return t.client.Do(req)
}

func (t *httpTransport) call(ctx context.Context, id int, method string, params any) (json.RawMessage, error) {
	want := json.RawMessage(fmt.Sprint(id))
	resp, err := t.post(ctx, rpcMsg{ID: want, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if s := resp.Header.Get("Mcp-Session-Id"); s != "" {
		t.session = s
	}
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body := io.LimitReader(resp.Body, 16<<20)
	var msgs [][]byte
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		sc := bufio.NewScanner(body)
		sc.Buffer(make([]byte, 64*1024), 16<<20)
		for sc.Scan() {
			if d, ok := strings.CutPrefix(sc.Text(), "data:"); ok {
				msgs = append(msgs, []byte(strings.TrimSpace(d)))
				var m rpcMsg
				if json.Unmarshal(msgs[len(msgs)-1], &m) == nil && bytes.Equal(m.ID, want) {
					break
				}
			}
		}
	} else {
		b, err := io.ReadAll(body)
		if err != nil {
			return nil, err
		}
		msgs = append(msgs, b)
	}
	for _, b := range msgs {
		var m rpcMsg
		if json.Unmarshal(b, &m) != nil || !bytes.Equal(m.ID, want) {
			continue
		}
		if m.Error != nil {
			return nil, fmt.Errorf("server error %d: %s", m.Error.Code, m.Error.Message)
		}
		return m.Result, nil
	}
	return nil, errors.New("no response to request")
}

func (t *httpTransport) notify(ctx context.Context, method string) error {
	resp, err := t.post(ctx, rpcMsg{Method: method})
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func (t *httpTransport) close() {}
