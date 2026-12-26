package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestBeginCheckFixLoop(t *testing.T) {
	ws := t.TempDir()
	src := filepath.Join(ws, "source.txt")
	mustWrite(t, src, "original content")
	srcHash, _ := hashFile(src)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	res, err := Begin(BeginRequest{
		Workspace: ws, Goal: "生成一份报告", Acceptance: []string{"报告存在且非空", "包含结论"},
		Constraints:  []string{"不得修改原始文件"},
		Deliverables: []string{"report.md"}, Inputs: []string{"source.txt"},
		CopyInputs: true, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.RunID() == "" || res.OutputDir == "" || res.TaskFile == "" {
		t.Fatalf("incomplete begin result: %+v", res)
	}
	if !isWithin(filepath.Join(ws, runsDirName), res.RunDir) {
		t.Fatalf("run dir escaped workspace: %s", res.RunDir)
	}
	afterHash, _ := hashFile(src)
	if afterHash != srcHash {
		t.Fatal("original input was modified")
	}
	if got := res.Task.Inputs[0].CopiedTo; got != "inputs/source.txt" {
		t.Fatalf("copied_to = %q", got)
	}
	copyPath := filepath.Join(res.RunDir, "inputs", "source.txt")
	if data, err := os.ReadFile(copyPath); err != nil || string(data) != "original content" {
		t.Fatalf("missing or wrong input copy: %v %q", err, string(data))
	}
	if _, err := os.Stat(filepath.Join(res.RunDir, "task.md")); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(res.OutputDir, "report.md")
	mustWrite(t, report, "# 报告\n\n结论：测试通过。\n")
	cr, err := Check(CheckRequest{Workspace: ws, RunID: res.RunID(), Now: now.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if !cr.Report.Summary.OK || cr.Report.Result != "pass" || cr.Report.Summary.Files != 1 {
		t.Fatalf("first check should pass: %+v", cr.Report.Summary)
	}
	for _, p := range []string{cr.ReportJSON, cr.ReportMD} {
		if info, err := os.Stat(p); err != nil || info.Size() == 0 {
			t.Fatalf("missing report file %s: %v", p, err)
		}
	}
	var decoded Report
	if err := json.Unmarshal([]byte(mustRead(t, cr.ReportJSON)), &decoded); err != nil {
		t.Fatalf("check-report.json invalid: %v", err)
	}
	if decoded.Result != "pass" || decoded.RunID != res.RunID() {
		t.Fatalf("unexpected report JSON: %+v", decoded)
	}
	task, _, err := LoadTask(ws, res.RunID())
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != "checked" || task.LastCheck == nil || !task.LastCheck.OK || task.LastCheck.Fail != 0 {
		t.Fatalf("task not updated after passing check: %+v", task)
	}

	// A second expected deliverable is missing: the tool must fail the check
	// (not the tool call) and leave a report the model can act on.
	cr2, err := Check(CheckRequest{
		Workspace: ws, RunID: res.RunID(), Deliverables: []string{"report.md", "missing.xlsx"},
		Now: now.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if cr2.Report.Summary.OK || cr2.Report.Summary.FailFiles != 1 || cr2.Report.Result != "needs_fix" {
		t.Fatalf("missing deliverable should make check fail: %+v", cr2.Report.Summary)
	}
	text := FormatCheckForModel(cr2)
	if !strings.Contains(text, "NEEDS_FIX") || !strings.Contains(text, "missing_file") {
		t.Fatalf("model-facing summary missing details: %s", text)
	}

	// Add the missing valid workbook and re-check: no deletion or overwrite of
	// the original deliverable is needed.
	fixture, err := os.ReadFile(filepath.Join("testdata", "valid.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(res.OutputDir, "missing.xlsx"), fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	cr3, err := Check(CheckRequest{
		Workspace: ws, RunID: res.RunID(), Deliverables: []string{"report.md", "missing.xlsx"},
		Now: now.Add(3 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !cr3.Report.Summary.OK || cr3.Report.Summary.Files != 2 || cr3.Report.Summary.FailFiles != 0 {
		t.Fatalf("final check should pass: %+v", cr3.Report.Summary)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBeginRejectsUnsafeInputsAndDeliverables(t *testing.T) {
	ws := t.TempDir()
	other := t.TempDir()
	outside := filepath.Join(other, "outside.txt")
	mustWrite(t, outside, "secret")
	cases := []BeginRequest{
		{Workspace: ws, Goal: "g", Acceptance: []string{"a"}, Deliverables: []string{"../escape.md"}},
		{Workspace: ws, Goal: "g", Acceptance: []string{"a"}, Inputs: []string{outside}},
		{Workspace: ws, Goal: "g", Acceptance: []string{"a"}, Deliverables: []string{"C:\\escape.md"}},
	}
	for i, req := range cases {
		if _, err := Begin(req); err == nil {
			t.Errorf("case %d: expected an error", i)
		}
	}
	if _, err := os.Stat(filepath.Join(ws, runsDirName)); !os.IsNotExist(err) {
		t.Fatalf("rejected begin requests must not create a run directory (err=%v)", err)
	}
}

func TestResolveWorkspaceRejectsDangerousDirectories(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	if _, err := ResolveWorkspace(home); err == nil {
		t.Fatalf("home directory must not be accepted as workspace")
	}
	if _, err := ResolveWorkspace(filepath.Join(home, ".workbuddy")); err == nil {
		t.Fatalf("WorkBuddy config directory must not be accepted as workspace")
	}
	// A normal subdirectory is fine.
	ws := t.TempDir()
	if got, err := ResolveWorkspace(ws); err != nil || got == "" {
		t.Fatalf("normal temporary workspace rejected: %v", err)
	}
}

func TestCheckAutoDiscoveryAndLatestTask(t *testing.T) {
	ws := t.TempDir()
	t1 := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	r1, err := Begin(BeginRequest{Workspace: ws, Goal: "first", Acceptance: []string{"output exists"}, Now: t1})
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(r1.OutputDir, "one.txt"), "hello")
	if err := os.MkdirAll(filepath.Join(r1.OutputDir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(r1.OutputDir, "sub", "two.json"), `{"ok":true}`)
	cr, err := Check(CheckRequest{Workspace: ws, RunID: r1.RunID(), Now: t1.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if !cr.Report.Summary.OK || cr.Report.Summary.Files != 2 {
		t.Fatalf("auto discovery expected 2 files: %+v", cr.Report.Summary)
	}
	if task, _, _ := LoadTask(ws, r1.RunID()); len(task.Deliverables) != 2 || task.Deliverables[1] != "sub/two.json" {
		t.Fatalf("task deliverables not recorded: %+v", task.Deliverables)
	}
	t2 := t1.Add(time.Hour)
	r2, err := Begin(BeginRequest{Workspace: ws, Goal: "second", Acceptance: []string{"output exists"}, Now: t2})
	if err != nil {
		t.Fatal(err)
	}
	latest, _, err := LatestTask(ws)
	if err != nil {
		t.Fatal(err)
	}
	if latest.RunID != r2.RunID() || latest.Goal != "second" {
		t.Fatalf("latest task = %+v, want %s", latest, r2.RunID())
	}
	if summary := FormatTaskSummary(latest, r2.RunDir); !strings.Contains(summary, r2.RunID()) || !strings.Contains(summary, "尚未运行 wbdk_check") {
		t.Fatalf("unexpected resume summary: %s", summary)
	}
	if _, _, err := LoadTask(ws, "../x"); err == nil {
		t.Fatal("invalid run id accepted")
	}
}

func TestEmptyOutputFailsCheck(t *testing.T) {
	ws := t.TempDir()
	res, err := Begin(BeginRequest{Workspace: ws, Goal: "empty", Acceptance: []string{"a file exists"}})
	if err != nil {
		t.Fatal(err)
	}
	cr, err := Check(CheckRequest{Workspace: ws, RunID: res.RunID()})
	if err != nil {
		t.Fatal(err)
	}
	if cr.Report.Summary.OK || cr.Report.Result != "needs_fix" || !hasFinding(cr.Report.Deliverables[0], "no_deliverables") {
		t.Fatalf("empty output should fail with no_deliverables: %+v", cr.Report.Summary)
	}
}

func TestSymlinkDeliverableIsRejected(t *testing.T) {
	ws := t.TempDir()
	res, err := Begin(BeginRequest{Workspace: ws, Goal: "link", Acceptance: []string{"a file exists"}})
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	mustWrite(t, outside, "do not follow me")
	link := filepath.Join(res.OutputDir, "link.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	cr, err := Check(CheckRequest{Workspace: ws, RunID: res.RunID(), Deliverables: []string{"link.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if cr.Report.Summary.OK || !hasFinding(cr.Report.Deliverables[0], "symlink_not_allowed") {
		t.Fatalf("symlink should fail safely: %+v", cr.Report.Deliverables[0])
	}
}

func TestSymlinkedParentOutsideOutputIsRejected(t *testing.T) {
	ws := t.TempDir()
	res, err := Begin(BeginRequest{Workspace: ws, Goal: "linked parent", Acceptance: []string{"a file exists"}})
	if err != nil {
		t.Fatal(err)
	}
	outsideDir := t.TempDir()
	mustWrite(t, filepath.Join(outsideDir, "secret.txt"), "do not read me")
	link := filepath.Join(res.OutputDir, "linked")
	if err := os.Symlink(outsideDir, link); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	cr, err := Check(CheckRequest{Workspace: ws, RunID: res.RunID(), Deliverables: []string{"linked/secret.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if cr.Report.Summary.OK || !hasFinding(cr.Report.Deliverables[0], "path_outside_output") {
		t.Fatalf("symlinked parent should fail safely: %+v", cr.Report.Deliverables[0])
	}
	if cr.Report.Deliverables[0].SHA256 != "" {
		t.Fatalf("outside file must not be hashed: %+v", cr.Report.Deliverables[0])
	}
}
