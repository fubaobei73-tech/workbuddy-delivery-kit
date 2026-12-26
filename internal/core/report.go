package core

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

func writeReports(report *Report, reportJSON, reportMD string) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(reportJSON, data, 0o600); err != nil {
		return fmt.Errorf("写入 check-report.json 失败: %w", err)
	}
	if err := os.WriteFile(reportMD, []byte(renderReportMarkdown(report)), 0o600); err != nil {
		return fmt.Errorf("写入 check-report.md 失败: %w", err)
	}
	return nil
}

func statusZh(status string) string {
	switch status {
	case "pass":
		return "PASS"
	case "warn":
		return "WARN"
	case "fail":
		return "FAIL"
	default:
		return strings.ToUpper(status)
	}
}

func renderReportMarkdown(report *Report) string {
	var b strings.Builder
	b.WriteString("# WBDK 交付检查报告\n\n")
	fmt.Fprintf(&b, "- **Run ID**：`%s`\n", report.RunID)
	fmt.Fprintf(&b, "- **检查时间**：%s\n", report.CheckedAt)
	if report.Result == "pass" {
		b.WriteString("- **结果**：**PASS**（没有 FAIL；仍需逐条确认验收标准）\n")
	} else {
		b.WriteString("- **结果**：**NEEDS_FIX**（请修复下列 FAIL 后重新检查）\n")
	}
	fmt.Fprintf(&b, "- **输出目录**：`%s`\n", report.OutputDir)
	fmt.Fprintf(&b, "- **机检摘要**：%d 个文件 · %d PASS · %d WARN · %d FAIL · 共 %d 条 FAIL / %d 条 WARN\n\n",
		report.Summary.Files, report.Summary.PassFiles, report.Summary.WarnFiles, report.Summary.FailFiles,
		report.Summary.Failures, report.Summary.Warnings)

	b.WriteString("## 交付文件详情\n\n")
	for _, f := range report.Deliverables {
		label := statusZh(f.Status)
		fmt.Fprintf(&b, "### %s · `%s`\n\n", label, f.Path)
		fmt.Fprintf(&b, "- 格式：%s；大小：%d 字节\n", f.Format, f.Size)
		if f.SHA256 != "" {
			fmt.Fprintf(&b, "- SHA-256：`%s`\n", f.SHA256)
		}
		if len(f.Stats) > 0 {
			fmt.Fprintf(&b, "- 统计：%s\n", formatStats(f.Stats))
		}
		if len(f.Findings) == 0 {
			b.WriteString("- 机检没有发现问题。\n")
		}
		for _, finding := range f.Findings {
			fmt.Fprintf(&b, "- **%s** `%s`：%s\n", statusZh(finding.Severity), finding.Code, finding.Message)
		}
		b.WriteString("\n")
	}

	b.WriteString("## 验收标准（必须逐条确认）\n\n")
	for _, a := range report.Acceptance {
		fmt.Fprintf(&b, "- [ ] %s\n", a)
	}
	b.WriteString("\n## 说明\n\n")
	b.WriteString("- 机检只检查文件结构、可读性、明显占位内容和部分格式问题；不证明事实正确性、数字业务含义、版式美观或引用真实性。\n")
	b.WriteString("- 只有没有 FAIL 且已逐条确认验收标准后，才应把任务回复为完成；有 FAIL 时请修复并重新运行 `wbdk_check`。\n")
	return b.String()
}

func formatStats(stats map[string]any) string {
	keys := make([]string, 0, len(stats))
	for k := range stats {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%s", k, statValue(stats[k])))
	}
	return strings.Join(parts, "，")
}

func statValue(v any) string {
	switch t := v.(type) {
	case []any:
		items := make([]string, 0, len(t))
		for _, x := range t {
			items = append(items, itemOrFallback(x))
		}
		return "[" + strings.Join(items, ", ") + "]"
	case []string:
		return "[" + strings.Join(t, ", ") + "]"
	default:
		return fmt.Sprint(t)
	}
}

func itemOrFallback(v any) string {
	return fmt.Sprint(v)
}

// FormatCheckForModel returns a concise result for the MCP tool response.
func FormatCheckForModel(res CheckResult) string {
	r := res.Report
	var b strings.Builder
	if r.Result == "pass" {
		b.WriteString("WBDK 检查结果：PASS（没有 FAIL；仍需逐条确认验收标准）\n")
	} else {
		b.WriteString("WBDK 检查结果：NEEDS_FIX（请修复 FAIL 后再次调用 wbdk_check）\n")
	}
	fmt.Fprintf(&b, "run_id：%s\n输出目录：%s\n报告：%s\n", r.RunID, r.OutputDir, res.ReportMD)
	fmt.Fprintf(&b, "摘要：%d 个文件，%d FAIL，%d WARN\n", r.Summary.Files, r.Summary.Failures, r.Summary.Warnings)
	shown := 0
	for _, f := range r.Deliverables {
		for _, finding := range f.Findings {
			if finding.Severity == severityFail || finding.Severity == severityWarn {
				if shown >= 12 {
					b.WriteString("- …其余见报告\n")
					goto done
				}
				fmt.Fprintf(&b, "- [%s] %s `%s`：%s\n", statusZh(finding.Severity), f.Path, finding.Code, truncateForSummary(finding.Message, 500))
				shown++
			}
		}
	}
done:
	b.WriteString("验收标准（请逐条确认通过/未通过/未验证）：\n")
	for _, a := range r.Acceptance {
		fmt.Fprintf(&b, "- [ ] %s\n", a)
	}
	b.WriteString("注意：机检通过不等于任务验收通过；请核对语义、数字、引用和版式。\n")
	return b.String()
}
