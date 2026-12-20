package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/threeum-cloud/local-ai-doctor/internal/doctor"
)

func TestServe(t *testing.T) {
	s := &Server{Version: "test", Check: func(context.Context) (*doctor.Report, error) {
		return &doctor.Report{Schema: doctor.ReportSchema, Tool: doctor.ToolInfo{Version: "test"}, Findings: []doctor.Finding{{ID: "spill-01", Severity: doctor.Attention, Title: "Model runs 40% on the CPU"}}}, nil
	}}
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"run_checks","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"explain","arguments":{"id":"nope"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"resources/list"}`,
		`not json`,
	}, "\n")
	var out bytes.Buffer
	if err := s.Serve(context.Background(), strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	var resps []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("bad line %q", line)
		}
		resps = append(resps, m)
	}
	if len(resps) != 6 {
		t.Fatalf("got %d responses (notifications must not be answered)", len(resps))
	}
	if v := resps[0]["result"].(map[string]any)["protocolVersion"]; v != "2025-03-26" {
		t.Errorf("negotiated %v", v)
	}
	text := resps[2]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "40% on the CPU") {
		t.Errorf("run_checks text = %q", text)
	}
	if resps[3]["result"].(map[string]any)["isError"] != true {
		t.Error("unknown explain id should be a tool error")
	}
	if resps[4]["error"] == nil || resps[5]["error"] == nil {
		t.Error("unknown method and parse errors must be JSON-RPC errors")
	}
}
