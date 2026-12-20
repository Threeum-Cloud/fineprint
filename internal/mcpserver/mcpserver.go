// Package mcpserver exposes Doctor's read-only checks to agent apps over
// MCP (stdio). It offers two tools: run_checks and explain. It never
// applies fixes, never runs deep checks and never starts other MCP servers.
package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/threeum-cloud/local-ai-doctor/internal/catalog"
	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
	"github.com/threeum-cloud/local-ai-doctor/internal/render"
)

// Server answers MCP requests.
type Server struct {
	Version string
	// Check runs the passive checks and returns the report.
	Check func(ctx context.Context) (*doctor.Report, error)
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

var supported = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// Serve reads newline-delimited JSON-RPC from r and writes responses to w
// until r is closed or ctx is done.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	enc := json.NewEncoder(w)
	for sc.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			_ = enc.Encode(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
			continue
		}
		if len(req.ID) == 0 {
			continue // notification
		}
		res, rerr := s.handle(ctx, req)
		resp := response{JSONRPC: "2.0", ID: req.ID, Result: res, Error: rerr}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return sc.Err()
}

func (s *Server) handle(ctx context.Context, req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := supported[0]
		for _, v := range supported {
			if v == p.ProtocolVersion {
				version = v
			}
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "local-ai-doctor", "version": s.Version},
			"instructions":    "Local AI Doctor checks this computer's local AI setup (runtimes, models, MCP configs). Tools are read-only; fixes are applied only by the user with `aidoctor fix`.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": []map[string]any{
			{
				"name":        "run_checks",
				"description": "Check the local AI setup on this computer (runtimes, network exposure, context truncation, CPU spill, model files, MCP configs, plain-text API keys) and return the findings. Read-only. Secret values are masked.",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
				"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
			},
			{
				"name":        "explain",
				"description": "Explain one Local AI Doctor finding by its ID (for example trunc-01): what it means, why it matters and how to fix it.",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}}, "required": []string{"id"}},
				"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
			},
		}}, nil
	case "tools/call":
		var p struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{-32602, "invalid params"}
		}
		switch p.Name {
		case "run_checks":
			rep, err := s.Check(ctx)
			if err != nil {
				return toolText(err.Error(), true), nil
			}
			var buf bytes.Buffer
			render.Text(&buf, rep, render.Style{})
			var js bytes.Buffer
			_ = render.JSON(&js, rep, false)
			var structured any
			_ = json.Unmarshal(js.Bytes(), &structured)
			res := toolText(buf.String(), false)
			res["structuredContent"] = structured
			return res, nil
		case "explain":
			e, ok := catalog.Get(strings.TrimSpace(p.Arguments["id"]))
			if !ok {
				return toolText("Unknown finding ID. IDs look like trunc-01 or exposure-01.", true), nil
			}
			return toolText(ExplainText(e), false), nil
		}
		return nil, &rpcError{-32602, "unknown tool " + p.Name}
	}
	return nil, &rpcError{-32601, "method not found: " + req.Method}
}

func toolText(text string, isErr bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isErr}
}

// ExplainText formats a catalog entry for `aidoctor explain` and the MCP
// explain tool.
func ExplainText(e catalog.Entry) string {
	var b strings.Builder
	b.WriteString(e.ID + ": " + e.Title + "\n")
	for _, sec := range []struct{ h, t string }{{"What it means", e.What}, {"Why it matters", e.Why}, {"How to fix it", e.Fix}, {"What this check does not prove", e.Limits}} {
		if sec.t != "" {
			b.WriteString("\n" + sec.h + "\n  " + wrap(sec.t, 76, "  ") + "\n")
		}
	}
	return b.String()
}

func wrap(s string, width int, indent string) string {
	var b strings.Builder
	col := 0
	for i, w := range strings.Fields(s) {
		if i > 0 {
			if col+1+len(w) > width {
				b.WriteString("\n" + indent)
				col = 0
			} else {
				b.WriteByte(' ')
				col++
			}
		}
		b.WriteString(w)
		col += len(w)
	}
	return b.String()
}
