package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func callTool(t *testing.T, s *Server, name string, args any) (string, bool) {
	t.Helper()
	req := map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	}
	resp := rawCall(t, s, req)
	if resp["error"] != nil {
		t.Fatalf("unexpected JSON-RPC error: %+v", resp["error"])
	}
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("missing result object: %+v", resp)
	}
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("missing content: %+v", result)
	}
	text, _ := content[0].(map[string]any)["text"].(string)
	isError, _ := result["isError"].(bool)
	return text, isError
}

func rawCall(t *testing.T, s *Server, req any) map[string]any {
	t.Helper()
	line, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = s.Serve(bytes.NewReader(append(line, '\n')), &out, io.Discard)
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	var resp map[string]any
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON response %q: %v", out.String(), err)
	}
	return resp
}

func TestInitializeAndToolList(t *testing.T) {
	s := NewServer("0.1.0-test")
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := s.Serve(strings.NewReader(input), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected exactly 2 responses (notification gets none), got %d: %s", len(lines), out.String())
	}
	var initResp struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			Capabilities    struct {
				Tools map[string]any `json:"tools"`
			} `json:"capabilities"`
			ServerInfo struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &initResp); err != nil {
		t.Fatal(err)
	}
	if initResp.Result.ProtocolVersion != "2025-06-18" || initResp.Result.ServerInfo.Name != "wbdk" ||
		initResp.Result.ServerInfo.Version != "0.1.0-test" || initResp.Result.Capabilities.Tools == nil {
		t.Fatalf("unexpected initialize response: %+v", initResp)
	}
	var listResp struct {
		Result struct {
			Tools []struct {
				Name        string         `json:"name"`
				Description string         `json:"description"`
				InputSchema map[string]any `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range listResp.Result.Tools {
		names[tool.Name] = true
		if tool.Description == "" || tool.InputSchema["type"] != "object" {
			t.Errorf("incomplete tool definition: %+v", tool)
		}
	}
	for _, want := range []string{"wbdk_begin", "wbdk_check", "wbdk_resume"} {
		if !names[want] {
			t.Errorf("missing tool %s", want)
		}
	}
}

func TestEndToEndTools(t *testing.T) {
	s := NewServer("0.1.0-test")
	ws := t.TempDir()
	text, isErr := callTool(t, s, "wbdk_begin", map[string]any{
		"workspace": ws, "goal": "生成测试报告",
		"acceptance":   []string{"报告存在且非空", "数据文件可打开"},
		"deliverables": []string{"report.md", "data.xlsx"},
	})
	if isErr {
		t.Fatalf("begin failed: %s", text)
	}
	runID := regexp.MustCompile(`run_id：([^\r\n]+)`).FindStringSubmatch(text)
	outputDir := regexp.MustCompile(`output_dir：([^\r\n]+)`).FindStringSubmatch(text)
	if runID == nil || outputDir == nil {
		t.Fatalf("begin response missing paths: %s", text)
	}
	if err := os.WriteFile(filepath.Join(strings.TrimSpace(outputDir[1]), "report.md"), []byte("# 报告\n\n结论：通过。\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile(filepath.Join("..", "core", "testdata", "valid.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(strings.TrimSpace(outputDir[1]), "data.xlsx"), fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	text, isErr = callTool(t, s, "wbdk_check", map[string]any{
		"workspace": ws, "run_id": strings.TrimSpace(runID[1]),
	})
	if isErr || !strings.Contains(text, "WBDK 检查结果：PASS") || !strings.Contains(text, "check-report.md") {
		t.Fatalf("unexpected check result (isError=%v): %s", isErr, text)
	}
	text, isErr = callTool(t, s, "wbdk_resume", map[string]any{"workspace": ws})
	if isErr || !strings.Contains(text, strings.TrimSpace(runID[1])) || !strings.Contains(text, "报告存在且非空") {
		t.Fatalf("unexpected resume result (isError=%v): %s", isErr, text)
	}
	// Validation problems are tool-level errors (isError=true), not crashes.
	text, isErr = callTool(t, s, "wbdk_begin", map[string]any{"workspace": ws, "goal": "x", "acceptance": []string{}})
	if !isErr || !strings.Contains(text, "acceptance") {
		t.Fatalf("empty acceptance should return isError=true with guidance, got isError=%v: %s", isErr, text)
	}
}

func TestProtocolErrorsAreReported(t *testing.T) {
	s := NewServer("test")
	var out bytes.Buffer
	if err := s.Serve(strings.NewReader("{not json}\n"), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var resp map[string]any
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	e, _ := resp["error"].(map[string]any)
	if e == nil || e["code"].(float64) != -32700 {
		t.Fatalf("expected parse error, got %+v", resp)
	}
	unknown := rawCall(t, s, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "does/not/exist"})
	e, _ = unknown["error"].(map[string]any)
	if e == nil || e["code"].(float64) != -32601 {
		t.Fatalf("expected method-not-found, got %+v", unknown)
	}
	unknownTool := rawCall(t, s, map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{"name": "nope", "arguments": map[string]any{}},
	})
	e, _ = unknownTool["error"].(map[string]any)
	if e == nil || e["code"].(float64) != -32602 {
		t.Fatalf("expected unknown-tool error, got %+v", unknownTool)
	}
}
