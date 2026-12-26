package core

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	reportJSONName  = "check-report.json"
	reportMDName    = "check-report.md"
	maxDeliverables = 500
)

type CheckRequest struct {
	Workspace    string
	RunID        string
	Deliverables []string
	Now          time.Time
}

type ReportSummary struct {
	Files     int  `json:"files"`
	PassFiles int  `json:"pass_files"`
	WarnFiles int  `json:"warn_files"`
	FailFiles int  `json:"fail_files"`
	Warnings  int  `json:"warnings"`
	Failures  int  `json:"failures"`
	OK        bool `json:"ok"`
}

type Report struct {
	SchemaVersion int           `json:"schema_version"`
	RunID         string        `json:"run_id"`
	CheckedAt     string        `json:"checked_at"`
	Result        string        `json:"result"`
	Summary       ReportSummary `json:"summary"`
	OutputDir     string        `json:"output_dir"`
	Acceptance    []string      `json:"acceptance"`
	Deliverables  []FileReport  `json:"deliverables"`
}

type CheckResult struct {
	Report     *Report
	Task       *Task
	RunDir     string
	OutputDir  string
	ReportJSON string
	ReportMD   string
}

// Check inspects the requested deliverables (or everything in output/) and
// writes the report inside the task's own run directory.
func Check(req CheckRequest) (CheckResult, error) {
	workspace, err := ResolveWorkspace(req.Workspace)
	if err != nil {
		return CheckResult{}, err
	}
	task, runDir, err := LoadTask(workspace, req.RunID)
	if err != nil {
		return CheckResult{}, err
	}
	outputDir := filepath.Join(runDir, outputDirName)

	// Read-only descriptor check: a task directory whose output is a symlink
	// is not trusted as a destination for deliverables.
	if outInfo, statErr := os.Lstat(outputDir); statErr == nil && outInfo.Mode()&os.ModeSymlink != 0 {
		return CheckResult{}, errors.New("output 目录是符号链接，拒绝检查")
	}

	var targets []string
	seen := map[string]bool{}
	if len(req.Deliverables) > 0 {
		for _, raw := range req.Deliverables {
			d, e := normalizeDeliverable(raw)
			if e != nil {
				return CheckResult{}, e
			}
			if !seen[d] {
				seen[d] = true
				targets = append(targets, d)
			}
		}
	} else if len(task.Deliverables) > 0 {
		for _, raw := range task.Deliverables {
			d, e := normalizeDeliverable(raw)
			if e != nil {
				return CheckResult{}, e
			}
			if !seen[d] {
				seen[d] = true
				targets = append(targets, d)
			}
		}
	} else {
		targets, err = discoverDeliverables(outputDir)
		if err != nil {
			return CheckResult{}, err
		}
	}

	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()

	report := &Report{
		SchemaVersion: schemaVersion,
		RunID:         task.RunID,
		CheckedAt:     now.Format(time.RFC3339),
		OutputDir:     outputDir,
		Acceptance:    append([]string(nil), task.Acceptance...),
		Deliverables:  []FileReport{},
	}

	if len(targets) == 0 {
		report.Deliverables = append(report.Deliverables, FileReport{
			Path:   "(output)",
			Format: "directory",
			Status: "fail",
			Findings: []Finding{failf(
				"no_deliverables",
				"output 目录里没有交付文件；请把最终文件保存到 %s，或在 wbdk_check 中传 deliverables",
				outputDir,
			)},
		})
	}

	for _, rel := range targets {
		rep := inspectDeliverable(outputDir, rel)
		report.Deliverables = append(report.Deliverables, rep)
	}

	report.Summary = summarizeReport(report.Deliverables)
	if report.Summary.OK {
		report.Result = "pass"
	} else {
		report.Result = "needs_fix"
	}

	reportJSON := filepath.Join(runDir, reportJSONName)
	reportMD := filepath.Join(runDir, reportMDName)
	if err := writeReports(report, reportJSON, reportMD); err != nil {
		return CheckResult{}, err
	}

	// Only the tool's own task metadata is updated. Deliverable files are never
	// opened for writing by Check.
	if len(targets) > 0 {
		task.Deliverables = targets
	}
	task.Status = "needs_fix"
	if report.Summary.OK {
		task.Status = "checked"
	}
	task.UpdatedAt = now.Format(time.RFC3339)
	task.LastCheck = &CheckSummary{
		At:     report.CheckedAt,
		OK:     report.Summary.OK,
		Fail:   report.Summary.Failures,
		Warn:   report.Summary.Warnings,
		Report: reportMDName,
	}
	if err := writeTask(runDir, task); err != nil {
		return CheckResult{}, err
	}
	if err := writeTaskMarkdown(runDir, task); err != nil {
		return CheckResult{}, err
	}

	return CheckResult{
		Report:     report,
		Task:       task,
		RunDir:     runDir,
		OutputDir:  outputDir,
		ReportJSON: reportJSON,
		ReportMD:   reportMD,
	}, nil
}

func inspectDeliverable(outputDir, rel string) FileReport {
	abs := filepath.Join(outputDir, filepath.FromSlash(rel))
	// normalizeDeliverable already rejects traversal, but keep a second
	// containment check at the point of filesystem access.
	if !isWithin(outputDir, abs) {
		return FileReport{
			Path: rel, Format: formatFromPath(rel), Status: "fail",
			Findings: []Finding{failf("path_outside_output", "路径位于 output 目录之外，已拒绝读取")},
		}
	}
	info, err := os.Lstat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return FileReport{
				Path: rel, Format: formatFromPath(rel), Status: "fail",
				Findings: []Finding{failf("missing_file", "预期交付文件不存在；请保存到 output/%s", rel)},
			}
		}
		return FileReport{
			Path: rel, Format: formatFromPath(rel), Status: "fail",
			Findings: []Finding{failf("stat_error", "无法读取交付文件信息: %v", err)},
		}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return FileReport{
			Path: rel, Format: formatFromPath(rel), Status: "fail",
			Findings: []Finding{failf("symlink_not_allowed", "交付文件是符号链接；请直接生成普通文件，WBDK 不跟随符号链接检查")},
		}
	}
	if info.IsDir() {
		return FileReport{
			Path: rel, Format: "directory", Status: "fail",
			Findings: []Finding{failf("deliverable_is_directory", "交付清单需要填写文件，而不是文件夹")},
		}
	}
	// Reject a symlinked parent directory that escapes output/. Lstat above
	// only catches a symlink in the final path component.
	realOutput, err := filepath.EvalSymlinks(outputDir)
	if err != nil {
		return FileReport{
			Path: rel, Format: formatFromPath(rel), Status: "fail",
			Findings: []Finding{failf("stat_error", "无法解析 output 目录: %v", err)},
		}
	}
	realParent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return FileReport{
			Path: rel, Format: formatFromPath(rel), Status: "fail",
			Findings: []Finding{failf("stat_error", "无法解析交付文件所在目录: %v", err)},
		}
	}
	if !isWithin(realOutput, realParent) {
		return FileReport{
			Path: rel, Format: formatFromPath(rel), Status: "fail",
			Findings: []Finding{failf("path_outside_output", "交付文件的上级目录经符号链接指向 output 之外，已拒绝读取")},
		}
	}
	abs = filepath.Join(realParent, filepath.Base(abs))
	return InspectFile(abs, rel)
}

func discoverDeliverables(outputDir string) ([]string, error) {
	info, err := os.Stat(outputDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("无法读取 output 目录: %w", err)
	}
	if !info.IsDir() {
		return nil, errors.New("output 路径存在但不是目录")
	}
	var out []string
	err = filepath.WalkDir(outputDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		base := filepath.Base(p)
		if base == ".DS_Store" || base == "Thumbs.db" || base == "desktop.ini" {
			return nil
		}
		rel, e := filepath.Rel(outputDir, p)
		if e != nil {
			return e
		}
		out = append(out, filepath.ToSlash(rel))
		if len(out) > maxDeliverables {
			return fmt.Errorf("output 目录超过 %d 个文件，请明确传 deliverables 或整理目录", maxDeliverables)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

func summarizeReport(files []FileReport) ReportSummary {
	s := ReportSummary{Files: len(files)}
	for _, f := range files {
		switch f.Status {
		case "fail":
			s.FailFiles++
		case "warn":
			s.WarnFiles++
		default:
			s.PassFiles++
		}
		for _, finding := range f.Findings {
			switch finding.Severity {
			case severityFail:
				s.Failures++
			case severityWarn:
				s.Warnings++
			}
		}
	}
	s.OK = s.Failures == 0
	return s
}

// FormatTaskSummary returns a compact model-facing summary for resume.
func FormatTaskSummary(task *Task, runDir string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "WBDK 任务 %s（状态：%s）\n", task.RunID, task.Status)
	fmt.Fprintf(&b, "工作区：%s\n", task.Workspace)
	fmt.Fprintf(&b, "输出目录：%s\n", filepath.Join(runDir, outputDirName))
	fmt.Fprintf(&b, "任务文件：%s\n", filepath.Join(runDir, taskFileName))
	fmt.Fprintf(&b, "目标：%s\n", truncateForSummary(task.Goal, 800))
	b.WriteString("验收标准：\n")
	for _, a := range task.Acceptance {
		fmt.Fprintf(&b, "- [ ] %s\n", a)
	}
	if len(task.Deliverables) > 0 {
		b.WriteString("预期交付文件（相对 output 目录）：\n")
		for _, d := range task.Deliverables {
			fmt.Fprintf(&b, "- %s\n", d)
		}
	}
	if task.LastCheck != nil {
		fmt.Fprintf(&b, "最近检查：%s，FAIL=%d，WARN=%d，报告：%s\n",
			task.LastCheck.At, task.LastCheck.Fail, task.LastCheck.Warn,
			filepath.Join(runDir, task.LastCheck.Report))
	} else {
		b.WriteString("最近检查：尚未运行 wbdk_check。\n")
	}
	return b.String()
}

func truncateForSummary(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}
