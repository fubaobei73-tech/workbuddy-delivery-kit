package cli

import (
	"bytes"
	"strings"
	"testing"
)

func runCLI(args []string, input string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := Run(args, strings.NewReader(input), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestHelpVersionAndUnknownCommand(t *testing.T) {
	code, out, _ := runCLI([]string{"help"}, "")
	if code != 0 || !strings.Contains(out, "wbdk install") || !strings.Contains(out, "wbdk mcp") {
		t.Fatalf("unexpected help: code=%d out=%s", code, out)
	}
	code, out, _ = runCLI([]string{"version"}, "")
	if code != 0 || !strings.HasPrefix(out, "wbdk ") {
		t.Fatalf("unexpected version: code=%d out=%s", code, out)
	}
	code, _, errOut := runCLI([]string{"nonsense"}, "")
	if code == 0 || !strings.Contains(errOut, "未知命令") {
		t.Fatalf("unknown command should fail: code=%d err=%s", code, errOut)
	}
}

func TestInspectExitCodes(t *testing.T) {
	code, out, errOut := runCLI([]string{"inspect", "../core/testdata/valid.docx"}, "")
	if code != 0 || !strings.Contains(out, "PASS") {
		t.Fatalf("valid file should pass: code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, _ = runCLI([]string{"inspect", "../core/testdata/placeholders.md"}, "")
	if code != 0 || !strings.Contains(out, "WARN") || !strings.Contains(out, "placeholder_text") {
		t.Fatalf("placeholder file should warn but exit 0: code=%d out=%s", code, out)
	}
	code, out, _ = runCLI([]string{"inspect", "../core/testdata/not_a_docx.docx"}, "")
	if code == 0 || !strings.Contains(out, "FAIL") {
		t.Fatalf("broken docx should fail: code=%d out=%s", code, out)
	}
	code, out, _ = runCLI([]string{"inspect", "--json", "../core/testdata/valid.json"}, "")
	if code != 0 || !strings.Contains(out, `"ok": true`) {
		t.Fatalf("JSON inspect failed: code=%d out=%s", code, out)
	}
}

func TestMCPModeKeepsStdoutProtocolOnly(t *testing.T) {
	req := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}` + "\n"
	code, out, errOut := runCLI([]string{"mcp"}, req)
	if code != 0 {
		t.Fatalf("mcp mode exited %d: %s", code, errOut)
	}
	if strings.Count(strings.TrimSpace(out), "\n") != 0 || !strings.HasPrefix(strings.TrimSpace(out), "{") ||
		!strings.Contains(out, `"jsonrpc":"2.0"`) {
		t.Fatalf("stdout is not one clean JSON-RPC line: %q", out)
	}
	if strings.Contains(out, "wbdk —") {
		t.Fatalf("CLI banner or extra stdout leaked in MCP mode: %q", out)
	}
}
