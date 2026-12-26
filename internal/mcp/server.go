// Package mcp implements the small MCP stdio server exposed by wbdk mcp.
package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/fubaobei73-tech/workbuddy-delivery-kit/internal/core"
)

const (
	jsonRPCVersion = "2.0"
	maxLineBytes   = 8 << 20
)

type Server struct {
	version string
	tools   map[string]tool
	order   []string
}

type tool struct {
	name        string
	description string
	inputSchema map[string]any
	handler     func(json.RawMessage) (string, bool)
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func NewServer(version string) *Server {
	s := &Server{version: version, tools: map[string]tool{}}
	s.registerTools()
	return s
}

func (s *Server) add(t tool) {
	s.tools[t.name] = t
	s.order = append(s.order, t.name)
}

func objectSchema(props map[string]any, required ...string) map[string]any {
	m := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}

func stringProp(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func stringArrayProp(description string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": description}
}

func (s *Server) registerTools() {
	s.add(tool{
		name: "wbdk_begin",
		description: "WBDK 交付流程：开始一个需要落盘产出的任务，建立验收标准、隔离输出目录和输入哈希清单。" +
			"仅用于创建/修改文件的任务（Word/Excel/PPT/PDF、报告、表格、批量处理、网页、代码等），不要用于普通问答。" +
			"先根据用户要求写好验收标准再调用；然后把最终文件写入返回的 output_dir，完成后必须调用 wbdk_check。",
		inputSchema: objectSchema(map[string]any{
			"workspace":    stringProp("当前任务工作区的绝对路径；必须是具体的任务文件夹，不能是磁盘根目录、用户主目录或 ~/.workbuddy。"),
			"goal":         stringProp("要完成的目标，保留用户的关键背景和具体要求。"),
			"acceptance":   stringArrayProp("可检查的验收标准，通常 3–6 条；必须包含用户明确提出的格式、数量、内容要求。至少 1 条。"),
			"constraints":  stringArrayProp("用户要求必须遵守的约束或禁止事项（可选）。"),
			"deliverables": stringArrayProp("预期交付文件相对 output_dir 的路径，如 report.docx（可选；之后可在 wbdk_check 中调整）。"),
			"inputs":       stringArrayProp("工作区内只读输入文件的绝对或相对路径，仅普通文件（可选）；上游原件不会被修改。"),
			"copy_inputs":  map[string]any{"type": "boolean", "description": "是否把输入文件复制到任务目录作为只读副本，默认 false；大文件不要复制。"},
		}, "workspace", "goal", "acceptance"),
		handler: s.handleBegin,
	})
	s.add(tool{
		name: "wbdk_check",
		description: "WBDK 交付流程：检查 output_dir 中的交付文件并写出 check-report.md/json。" +
			"检查结果是给 WorkBuddy 修复问题用的：出现 FAIL 必须修复后重试；WARN 需确认或说明。" +
			"机检不能代替验收，最终还要逐条核对验收标准、数字、引用和版式。",
		inputSchema: objectSchema(map[string]any{
			"workspace":    stringProp("当前任务工作区的绝对路径。"),
			"run_id":       stringProp("wbdk_begin 返回的 run_id。"),
			"deliverables": stringArrayProp("实际交付文件相对 output_dir 的路径（可选）。不传时用任务记录的文件；若仍为空则自动检查 output_dir 下所有文件。"),
		}, "workspace", "run_id"),
		handler: s.handleCheck,
	})
	s.add(tool{
		name: "wbdk_resume",
		description: "WBDK 交付流程：重新打开工作区最近一次任务，或按 run_id 打开指定任务。" +
			"上下文丢失、长任务中断、继续返工时先调用它，读取目标、验收标准、输出目录和最近检查结果。",
		inputSchema: objectSchema(map[string]any{
			"workspace": stringProp("当前任务工作区的绝对路径。"),
			"run_id":    stringProp("要打开的任务编号（可选）；不传则打开该工作区最近一次任务。"),
		}, "workspace"),
		handler: s.handleResume,
	})
}

// Serve reads newline-delimited JSON-RPC requests from in and writes
// newline-delimited responses to out. stdout is reserved for MCP messages.
func (s *Server) Serve(in io.Reader, out, errOut io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), maxLineBytes)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			if writeErr := enc.Encode(map[string]any{
				"jsonrpc": jsonRPCVersion,
				"id":      nil,
				"error":   rpcError{Code: -32700, Message: "Parse error: " + err.Error()},
			}); writeErr != nil {
				return writeErr
			}
			continue
		}
		// A request has an id member; a notification does not. A JSON null id
		// is treated as a request with a null id.
		hasID := len(req.ID) > 0
		if !hasID {
			// notifications/initialized and any other notification need no reply.
			continue
		}
		result, rerr := s.dispatch(req.Method, req.Params)
		resp := map[string]any{"jsonrpc": jsonRPCVersion, "id": req.ID}
		if rerr != nil {
			resp["error"] = rerr
		} else {
			resp["result"] = result
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("读取 MCP 输入失败: %w", err)
	}
	return nil
}

func (s *Server) dispatch(method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(params, &p)
		version := p.ProtocolVersion
		if version == "" {
			version = "2024-11-05"
		}
		// Echoing the client's requested version keeps this basic
		// tools-only server compatible with newer MCP revisions.
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "wbdk", "version": s.version},
			"instructions":    "WorkBuddy Delivery Kit: for file-producing tasks use wbdk_begin, write deliverables to the returned output_dir, then call wbdk_check. Never delete or overwrite the user's original files.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		tools := make([]map[string]any, 0, len(s.order))
		for _, name := range s.order {
			t := s.tools[name]
			tools = append(tools, map[string]any{
				"name":        t.name,
				"description": t.description,
				"inputSchema": t.inputSchema,
			})
		}
		return map[string]any{"tools": tools}, nil
	case "resources/list":
		return map[string]any{"resources": []any{}}, nil
	case "resources/templates/list":
		return map[string]any{"resourceTemplates": []any{}}, nil
	case "prompts/list":
		return map[string]any{"prompts": []any{}}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(params, &p); err != nil || p.Name == "" {
			return nil, &rpcError{Code: -32602, Message: "Invalid params: tools/call requires name and arguments"}
		}
		t, ok := s.tools[p.Name]
		if !ok {
			return nil, &rpcError{Code: -32602, Message: "Unknown tool: " + p.Name}
		}
		args := p.Arguments
		if len(args) == 0 || string(args) == "null" {
			args = json.RawMessage(`{}`)
		}
		text, isError := t.handler(args)
		return map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": isError,
		}, nil
	default:
		return nil, &rpcError{Code: -32601, Message: "Method not found: " + method}
	}
}

func toolError(format string, args ...any) (string, bool) {
	return fmt.Sprintf(format, args...), true
}

func (s *Server) handleBegin(raw json.RawMessage) (string, bool) {
	var args struct {
		Workspace    string   `json:"workspace"`
		Goal         string   `json:"goal"`
		Acceptance   []string `json:"acceptance"`
		Constraints  []string `json:"constraints"`
		Deliverables []string `json:"deliverables"`
		Inputs       []string `json:"inputs"`
		CopyInputs   bool     `json:"copy_inputs"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return toolError("参数不是有效 JSON：%v", err)
	}
	res, err := core.Begin(core.BeginRequest{
		Workspace:    args.Workspace,
		Goal:         args.Goal,
		Acceptance:   args.Acceptance,
		Constraints:  args.Constraints,
		Deliverables: args.Deliverables,
		Inputs:       args.Inputs,
		CopyInputs:   args.CopyInputs,
	})
	if err != nil {
		return toolError("无法开始 WBDK 任务：%v", err)
	}
	var b strings.Builder
	b.WriteString("WBDK 任务已建立。\n")
	fmt.Fprintf(&b, "run_id：%s\n", res.RunID())
	fmt.Fprintf(&b, "output_dir：%s\n", res.OutputDir)
	fmt.Fprintf(&b, "task_file：%s\n", res.TaskFile)
	if len(res.Task.Deliverables) > 0 {
		b.WriteString("预期交付文件（相对 output_dir）：\n")
		for _, d := range res.Task.Deliverables {
			fmt.Fprintf(&b, "- %s\n", d)
		}
	}
	b.WriteString("验收标准：\n")
	for _, a := range res.Task.Acceptance {
		fmt.Fprintf(&b, "- [ ] %s\n", a)
	}
	if len(res.Task.Inputs) > 0 {
		b.WriteString("输入文件（只读，SHA-256 已记录）：\n")
		for _, in := range res.Task.Inputs {
			fmt.Fprintf(&b, "- %s (%d bytes)\n", in.Source, in.Size)
		}
	}
	b.WriteString("下一步：只在 output_dir 创建/保存最终交付文件，不要修改原始输入。完成后调用 wbdk_check（workspace + run_id + 实际 deliverables）。\n")
	return b.String(), false
}

func (s *Server) handleCheck(raw json.RawMessage) (string, bool) {
	var args struct {
		Workspace    string   `json:"workspace"`
		RunID        string   `json:"run_id"`
		Deliverables []string `json:"deliverables"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return toolError("参数不是有效 JSON：%v", err)
	}
	res, err := core.Check(core.CheckRequest{
		Workspace:    args.Workspace,
		RunID:        args.RunID,
		Deliverables: args.Deliverables,
	})
	if err != nil {
		return toolError("WBDK 检查无法执行：%v", err)
	}
	return core.FormatCheckForModel(res), false
}

func (s *Server) handleResume(raw json.RawMessage) (string, bool) {
	var args struct {
		Workspace string `json:"workspace"`
		RunID     string `json:"run_id"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return toolError("参数不是有效 JSON：%v", err)
	}
	var task *core.Task
	var runDir string
	var err error
	if strings.TrimSpace(args.RunID) == "" {
		task, runDir, err = core.LatestTask(args.Workspace)
	} else {
		task, runDir, err = core.LoadTask(args.Workspace, args.RunID)
	}
	if err != nil {
		return toolError("无法打开 WBDK 任务：%v", err)
	}
	return core.FormatTaskSummary(task, runDir) +
		"\n下一步：继续只在 output_dir 中写入最终交付文件；完成后调用 wbdk_check。\n", false
}
