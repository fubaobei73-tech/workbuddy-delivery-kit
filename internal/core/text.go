package core

import (
	"bytes"
	"encoding/csv"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

func readBounded(path string, limit int64) ([]byte, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > limit {
		return data[:limit], true, nil
	}
	return data, false, nil
}

func validateText(path, format string) (map[string]any, []Finding) {
	const limit = 64 << 20
	data, tooLarge, err := readBounded(path, limit)
	if err != nil {
		return nil, []Finding{failf("read_error", "读取文件失败: %v", err)}
	}
	var findings []Finding
	if tooLarge {
		findings = append(findings, warnf("text_too_large", "文本超过 64 MiB，只检查了前 64 MiB"))
	}
	validUTF8 := utf8.Valid(data)
	if !validUTF8 {
		findings = append(findings, warnf("not_utf8_text", "文本不是有效 UTF-8；可能为其他编码，已跳过内容级检查"))
	}
	text := string(data)
	if validUTF8 {
		text = strings.TrimPrefix(text, "\uFEFF")
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		findings = append(findings, failf("empty_text", "文件只有空白内容"))
	}
	if validUTF8 {
		findings = append(findings, placeholderFindings(text)...)
	}
	if format == "md" {
		fences := 0
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				fences++
			}
		}
		if fences%2 != 0 {
			findings = append(findings, warnf("unclosed_code_fence", "Markdown 中有未闭合的代码围栏（```）"))
		}
	}
	return map[string]any{
		"check_scope": "text",
		"text_chars":  utf8.RuneCountInString(text),
		"lines":       strings.Count(text, "\n") + 1,
	}, findings
}

func validateCSV(path string) (map[string]any, []Finding) {
	const limit = 64 << 20
	data, tooLarge, err := readBounded(path, limit)
	if err != nil {
		return nil, []Finding{failf("read_error", "读取 CSV 失败: %v", err)}
	}
	var findings []Finding
	if tooLarge {
		findings = append(findings, warnf("csv_too_large", "CSV 超过 64 MiB，只检查了前 64 MiB"))
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) {
		findings = append(findings, warnf("not_utf8_csv", "CSV 不是有效 UTF-8；跳过逐行检查（GBK 编码请先转换）"))
		return map[string]any{"check_scope": "encoding_only"}, findings
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.ReuseRecord = true
	rows := 0
	columns := -1
	badRows := 0
	firstBadRow := 0
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			findings = append(findings, failf("csv_parse_error", "CSV 第 %d 行解析失败: %v", rows+1, err))
			break
		}
		if rows == 0 {
			columns = len(rec)
			if columns == 0 {
				findings = append(findings, failf("empty_csv", "CSV 第一行没有列"))
			}
		} else if len(rec) != columns {
			badRows++
			if firstBadRow == 0 {
				firstBadRow = rows + 1
			}
		}
		rows++
	}
	if rows == 0 {
		findings = append(findings, failf("empty_csv", "CSV 没有任何数据行"))
	}
	if badRows > 0 {
		findings = append(findings, warnf("inconsistent_csv_columns", "有 %d 行列数与表头（%d 列）不一致，首处在第 %d 行", badRows, columns, firstBadRow))
	}
	return map[string]any{
		"check_scope":       "csv",
		"rows":              rows,
		"columns":           columns,
		"inconsistent_rows": badRows,
	}, findings
}

func validateImage(path, format string) (map[string]any, []Finding) {
	data, tooLarge, err := readBounded(path, 64<<20)
	if err != nil {
		return nil, []Finding{failf("read_error", "读取图片失败: %v", err)}
	}
	if tooLarge {
		return map[string]any{"check_scope": "image_header_only"}, []Finding{warnf("image_too_large", "图片超过 64 MiB，仅检查文件头")}
	}
	var ok bool
	switch format {
	case "png":
		ok = bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	case "jpg", "jpeg":
		ok = len(data) >= 4 && data[0] == 0xFF && data[1] == 0xD8 && data[len(data)-2] == 0xFF && data[len(data)-1] == 0xD9
	case "gif":
		ok = bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))
	case "webp":
		ok = len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
	}
	var findings []Finding
	if !ok {
		findings = append(findings, failf("invalid_image_signature", "图片文件头/尾签名不符合 %s 格式，可能损坏", format))
	}
	return map[string]any{"check_scope": "image_signature"}, findings
}
