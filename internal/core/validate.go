package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	severityFail = "fail"
	severityWarn = "warn"
)

type Finding struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

type FileReport struct {
	Path     string         `json:"path"`
	Format   string         `json:"format"`
	Size     int64          `json:"size"`
	SHA256   string         `json:"sha256,omitempty"`
	Status   string         `json:"status"`
	Findings []Finding      `json:"findings"`
	Stats    map[string]any `json:"stats,omitempty"`
}

func failf(code, format string, args ...any) Finding {
	return Finding{Severity: severityFail, Code: code, Message: fmt.Sprintf(format, args...)}
}

func warnf(code, format string, args ...any) Finding {
	return Finding{Severity: severityWarn, Code: code, Message: fmt.Sprintf(format, args...)}
}

func fileStatus(findings []Finding) string {
	status := "pass"
	for _, f := range findings {
		if f.Severity == severityFail {
			return "fail"
		}
		if f.Severity == severityWarn {
			status = "warn"
		}
	}
	return status
}

func formatFromPath(p string) string {
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".docx", ".pptx", ".xlsx", ".pdf", ".csv", ".json", ".md",
		".txt", ".html", ".doc", ".xls", ".ppt",
		".png", ".jpg", ".jpeg", ".gif", ".webp":
		return strings.TrimPrefix(ext, ".")
	case ".markdown":
		return "md"
	case ".text":
		return "txt"
	case ".htm":
		return "html"
	default:
		if ext == "" {
			return "file"
		}
		return strings.TrimPrefix(ext, ".")
	}
}

// InspectFile performs read-only checks on one regular file.
func InspectFile(path, displayPath string) FileReport {
	rep := FileReport{Path: displayPath, Findings: []Finding{}, Stats: map[string]any{}}
	info, err := os.Stat(path)
	if err != nil {
		rep.Format = formatFromPath(path)
		rep.Status = "fail"
		rep.Findings = append(rep.Findings, failf("stat_error", "无法读取文件信息: %v", err))
		return rep
	}
	rep.Format = formatFromPath(path)
	rep.Size = info.Size()
	if !info.Mode().IsRegular() {
		rep.Status = "fail"
		rep.Findings = append(rep.Findings, failf("not_a_regular_file", "不是普通文件"))
		return rep
	}
	sum, err := hashFile(path)
	if err != nil {
		rep.Status = "fail"
		rep.Findings = append(rep.Findings, failf("hash_error", "计算文件哈希失败: %v", err))
		return rep
	}
	rep.SHA256 = sum
	if info.Size() == 0 {
		rep.Status = "fail"
		rep.Findings = append(rep.Findings, failf("empty_file", "文件是 0 字节"))
		return rep
	}

	var stats map[string]any
	var findings []Finding
	switch rep.Format {
	case "docx":
		stats, findings = validateDocx(path)
	case "pptx":
		stats, findings = validatePptx(path)
	case "xlsx":
		stats, findings = validateXlsx(path)
	case "pdf":
		stats, findings = validatePDF(path)
	case "csv":
		stats, findings = validateCSV(path)
	case "json":
		stats, findings = validateJSON(path)
	case "md", "txt", "html":
		stats, findings = validateText(path, rep.Format)
	case "doc", "xls", "ppt":
		stats, findings = validateLegacyOffice(path)
	case "png", "jpg", "jpeg", "gif", "webp":
		stats, findings = validateImage(path, rep.Format)
	default:
		stats = map[string]any{"check_scope": "basic"}
	}
	if stats != nil {
		rep.Stats = stats
	}
	if findings == nil {
		findings = []Finding{}
	}
	rep.Findings = findings
	rep.Status = fileStatus(findings)
	return rep
}

var placeholderRe = regexp.MustCompile(`(?i)(\bTODO\b|\bTBD\b|\bFIXME\b|待补充|待完善|占位符|Lorem\s+ipsum)`)

func placeholderFindings(text string) []Finding {
	matches := placeholderRe.FindAllString(text, 4)
	if len(matches) == 0 {
		return nil
	}
	seen := map[string]bool{}
	unique := make([]string, 0, len(matches))
	for _, m := range matches {
		key := strings.ToLower(strings.TrimSpace(m))
		if !seen[key] {
			seen[key] = true
			unique = append(unique, m)
		}
	}
	return []Finding{warnf("placeholder_text", "检测到可能的占位内容：%s；如为有意保留请说明", strings.Join(unique, "、"))}
}

func jsonKindName(v any) string {
	switch v.(type) {
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case nil:
		return "null"
	default:
		return "unknown"
	}
}

func validateJSON(path string) (map[string]any, []Finding) {
	const limit = 64 << 20
	info, err := os.Stat(path)
	if err != nil {
		return nil, []Finding{failf("stat_error", "%v", err)}
	}
	if info.Size() > limit {
		return map[string]any{"check_scope": "skipped_too_large"}, []Finding{warnf("json_too_large", "JSON 超过 64 MiB，只做了基础检查，未验证语法")}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, []Finding{failf("read_error", "读取 JSON 失败: %v", err)}
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) {
		return nil, []Finding{failf("invalid_json", "JSON 不是有效的 UTF-8 文本")}
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, []Finding{failf("invalid_json", "JSON 语法无效: %v", err)}
	}
	// Reject trailing tokens such as "{}{}".
	var extra any
	if err := dec.Decode(&extra); err == nil {
		return nil, []Finding{failf("invalid_json", "JSON 末尾还有多余内容")}
	} else if err != io.EOF {
		return nil, []Finding{failf("invalid_json", "JSON 末尾有多余或无效内容: %v", err)}
	}
	stats := map[string]any{"json_kind": jsonKindName(v)}
	if obj, ok := v.(map[string]any); ok {
		stats["top_level_keys"] = len(obj)
	}
	if arr, ok := v.([]any); ok {
		stats["top_level_items"] = len(arr)
	}
	return stats, nil
}
