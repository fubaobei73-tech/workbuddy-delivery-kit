package core

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	maxOfficeEntryBytes = 64 << 20
	maxZipEntries       = 100000
)

func zipFiles(zr *zip.Reader) (map[string]*zip.File, []Finding) {
	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[f.Name] = f
	}
	var findings []Finding
	if len(zr.File) > maxZipEntries {
		findings = append(findings, warnf("zip_many_entries", "压缩包包含 %d 个条目，仅检查结构，可能较慢", len(zr.File)))
	}
	return files, findings
}

func readZipEntry(f *zip.File, limit int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("条目 %s 解压后超过 %d 字节，跳过内容解析", f.Name, limit)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("条目 %s 解压后超过 %d 字节，跳过内容解析", f.Name, limit)
	}
	return data, nil
}

func missingRequired(files map[string]*zip.File, required []string) []Finding {
	var findings []Finding
	for _, name := range required {
		if _, ok := files[name]; !ok {
			findings = append(findings, failf("missing_ooxml_part", "缺少 OOXML 必需部件：%s（文件可能损坏或不是真正的 Office 文档）", name))
		}
	}
	return findings
}

func validateXML(data []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

type docxStats struct {
	paragraphs int
	tables     int
	headings   int
	text       strings.Builder
	textChars  int
}

func parseDocxDocument(data []byte) (docxStats, error) {
	var out docxStats
	dec := xml.NewDecoder(bytes.NewReader(data))
	inText := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				out.paragraphs++
			case "tbl":
				out.tables++
			case "pStyle":
				for _, a := range t.Attr {
					if a.Name.Local == "val" && headingStyleRe.MatchString(a.Value) {
						out.headings++
					}
				}
			case "t":
				inText = true
			}
		case xml.CharData:
			if inText {
				out.text.Write([]byte(t))
			}
		case xml.EndElement:
			if t.Name.Local == "t" {
				inText = false
			}
		}
	}
}

func validateDocx(path string) (map[string]any, []Finding) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return map[string]any{"check_scope": "zip"}, []Finding{failf("zip_invalid", "无法作为 DOCX/ZIP 打开: %v", err)}
	}
	defer zr.Close()
	files, findings := zipFiles(&zr.Reader)
	findings = append(findings, missingRequired(files, []string{"[Content_Types].xml", "word/document.xml"})...)
	if len(findings) > 0 && len(missingRequired(files, []string{"word/document.xml"})) > 0 {
		return map[string]any{"check_scope": "ooxml"}, findings
	}
	docFile, ok := files["word/document.xml"]
	if !ok {
		return map[string]any{"check_scope": "ooxml"}, findings
	}
	data, err := readZipEntry(docFile, maxOfficeEntryBytes)
	if err != nil {
		findings = append(findings, failf("ooxml_read_error", "无法读取正文: %v", err))
		return map[string]any{"check_scope": "ooxml"}, findings
	}
	stats, err := parseDocxDocument(data)
	if err != nil {
		findings = append(findings, failf("xml_invalid", "word/document.xml 不是有效 XML: %v", err))
		return map[string]any{"check_scope": "ooxml"}, findings
	}
	text := strings.TrimSpace(stats.text.String())
	images := 0
	for name := range files {
		if strings.HasPrefix(name, "word/media/") {
			images++
		}
	}
	if stats.paragraphs == 0 {
		findings = append(findings, failf("empty_document", "文档没有任何段落"))
	}
	if text == "" && stats.tables == 0 && images == 0 {
		findings = append(findings, failf("empty_document", "文档没有可见文字、表格或图片"))
	}
	findings = append(findings, placeholderFindings(stats.text.String())...)
	return map[string]any{
		"check_scope": "ooxml",
		"paragraphs":  stats.paragraphs,
		"tables":      stats.tables,
		"headings":    stats.headings,
		"text_chars":  len([]rune(text)),
		"images":      images,
	}, findings
}

type slideStats struct {
	textChars     int
	pictures      int
	graphicFrames int
	tables        int
	text          strings.Builder
}

func parseSlide(data []byte) (slideStats, error) {
	var out slideStats
	dec := xml.NewDecoder(bytes.NewReader(data))
	inText := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "t":
				inText = true
			case "pic":
				out.pictures++
			case "graphicFrame":
				out.graphicFrames++
			case "tbl":
				out.tables++
			}
		case xml.CharData:
			if inText {
				out.text.Write([]byte(t))
			}
		case xml.EndElement:
			if t.Name.Local == "t" {
				inText = false
			}
		}
	}
}

var (
	slideEntryRe   = regexp.MustCompile(`^ppt/slides/slide[0-9]+\.xml$`)
	chartEntryRe   = regexp.MustCompile(`^ppt/charts/chart[0-9]+\.xml$`)
	sheetEntryRe   = regexp.MustCompile(`^xl/worksheets/sheet[0-9]+\.xml$`)
	relationEntry  = regexp.MustCompile(`^ppt/.*\.rels$`)
	headingStyleRe = regexp.MustCompile(`(?i)^(Heading|标题)\s*[1-9]$`)
)

func validatePptx(path string) (map[string]any, []Finding) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return map[string]any{"check_scope": "zip"}, []Finding{failf("zip_invalid", "无法作为 PPTX/ZIP 打开: %v", err)}
	}
	defer zr.Close()
	files, findings := zipFiles(&zr.Reader)
	findings = append(findings, missingRequired(files, []string{"[Content_Types].xml", "ppt/presentation.xml"})...)
	if _, ok := files["ppt/presentation.xml"]; !ok {
		return map[string]any{"check_scope": "ooxml"}, findings
	}
	presData, err := readZipEntry(files["ppt/presentation.xml"], maxOfficeEntryBytes)
	if err != nil {
		findings = append(findings, failf("ooxml_read_error", "无法读取 presentation.xml: %v", err))
	} else if err := validateXML(presData); err != nil {
		findings = append(findings, failf("xml_invalid", "ppt/presentation.xml 不是有效 XML: %v", err))
	}

	slides := make([]string, 0)
	for name, f := range files {
		if f.FileInfo().IsDir() {
			continue
		}
		if slideEntryRe.MatchString(name) {
			slides = append(slides, name)
		}
	}
	sort.Strings(slides)
	if len(slides) == 0 {
		findings = append(findings, failf("no_slides", "没有找到任何幻灯片"))
	}
	var allText strings.Builder
	textChars := 0
	emptySlides := []string{}
	for _, name := range slides {
		data, err := readZipEntry(files[name], maxOfficeEntryBytes)
		if err != nil {
			findings = append(findings, failf("ooxml_read_error", "无法读取 %s: %v", name, err))
			continue
		}
		st, err := parseSlide(data)
		if err != nil {
			findings = append(findings, failf("xml_invalid", "%s 不是有效 XML: %v", name, err))
			continue
		}
		text := st.text.String()
		allText.WriteString(text)
		allText.WriteByte('\n')
		textChars += len([]rune(strings.TrimSpace(text)))
		if strings.TrimSpace(text) == "" && st.pictures == 0 && st.graphicFrames == 0 && st.tables == 0 {
			emptySlides = append(emptySlides, filepath.Base(name))
		}
	}
	if len(emptySlides) > 0 {
		findings = append(findings, warnf("empty_slides", "以下页面没有文字、图片、表格或图形：%s", strings.Join(emptySlides, "、")))
	}
	findings = append(findings, placeholderFindings(allText.String())...)

	mediaCount, chartCount, noteCount, externalLinks := 0, 0, 0, 0
	for name, f := range files {
		if f.FileInfo().IsDir() {
			continue
		}
		switch {
		case strings.HasPrefix(name, "ppt/media/"):
			mediaCount++
		case chartEntryRe.MatchString(name):
			chartCount++
		case strings.HasPrefix(name, "ppt/notesSlides/notesSlide") && strings.HasSuffix(name, ".xml"):
			noteCount++
		}
		if relationEntry.MatchString(name) {
			if data, e := readZipEntry(f, 8<<20); e == nil {
				externalLinks += countExternalRelations(data)
			}
		}
	}
	return map[string]any{
		"check_scope":    "ooxml",
		"slides":         len(slides),
		"text_chars":     textChars,
		"media_files":    mediaCount,
		"charts":         chartCount,
		"notes":          noteCount,
		"external_links": externalLinks,
	}, findings
}

func countExternalRelations(data []byte) int {
	dec := xml.NewDecoder(bytes.NewReader(data))
	n := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return n
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "Relationship" {
			continue
		}
		for _, a := range se.Attr {
			if a.Name.Local == "TargetMode" && strings.EqualFold(a.Value, "External") {
				n++
			}
		}
	}
}

type workbookStats struct {
	sheetNames []string
}

func parseWorkbook(data []byte) (workbookStats, error) {
	var out workbookStats
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "sheet" {
			continue
		}
		for _, a := range se.Attr {
			if a.Name.Local == "name" {
				out.sheetNames = append(out.sheetNames, a.Value)
			}
		}
	}
}

type sheetStats struct {
	rows            int
	cells           int
	formulas        int
	formulasNoCache int
	errorCells      []string
}

func parseWorksheet(data []byte) (sheetStats, error) {
	var out sheetStats
	dec := xml.NewDecoder(bytes.NewReader(data))
	inCell, inFormula, inValue := false, false, false
	cellType := ""
	hasFormula, hasValue := false, false
	var formula, value strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				out.rows++
			case "c":
				inCell = true
				cellType = ""
				hasFormula, hasValue = false, false
				formula.Reset()
				value.Reset()
				for _, a := range t.Attr {
					if a.Name.Local == "t" {
						cellType = a.Value
					}
				}
			case "f":
				if inCell {
					hasFormula = true
					inFormula = true
					out.formulas++
				}
			case "v":
				if inCell {
					inValue = true
				}
			}
		case xml.CharData:
			if inFormula {
				formula.Write([]byte(t))
			}
			if inValue {
				value.Write([]byte(t))
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "f":
				inFormula = false
			case "v":
				inValue = false
				if strings.TrimSpace(value.String()) != "" {
					hasValue = true
				}
			case "c":
				if inCell {
					out.cells++
					val := strings.TrimSpace(value.String())
					if cellType == "e" || (hasFormula && strings.HasPrefix(val, "#")) {
						if len(out.errorCells) < 10 {
							out.errorCells = append(out.errorCells, val)
						} else {
							out.errorCells = append(out.errorCells, "")
						}
					}
					if hasFormula && !hasValue {
						out.formulasNoCache++
					}
				}
				inCell = false
			}
		}
	}
}

func validateXlsx(path string) (map[string]any, []Finding) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return map[string]any{"check_scope": "zip"}, []Finding{failf("zip_invalid", "无法作为 XLSX/ZIP 打开: %v", err)}
	}
	defer zr.Close()
	files, findings := zipFiles(&zr.Reader)
	findings = append(findings, missingRequired(files, []string{"[Content_Types].xml", "xl/workbook.xml"})...)
	wbFile, ok := files["xl/workbook.xml"]
	if !ok {
		return map[string]any{"check_scope": "ooxml"}, findings
	}
	wbData, err := readZipEntry(wbFile, maxOfficeEntryBytes)
	if err != nil {
		findings = append(findings, failf("ooxml_read_error", "无法读取 workbook.xml: %v", err))
		return map[string]any{"check_scope": "ooxml"}, findings
	}
	wb, err := parseWorkbook(wbData)
	if err != nil {
		findings = append(findings, failf("xml_invalid", "xl/workbook.xml 不是有效 XML: %v", err))
		return map[string]any{"check_scope": "ooxml"}, findings
	}
	if len(wb.sheetNames) == 0 {
		findings = append(findings, failf("no_worksheets", "工作簿没有工作表"))
	}

	var sheets []string
	for name, f := range files {
		if !f.FileInfo().IsDir() && sheetEntryRe.MatchString(name) {
			sheets = append(sheets, name)
		}
	}
	sort.Strings(sheets)
	if len(sheets) == 0 {
		findings = append(findings, failf("no_worksheets", "没有找到任何工作表 XML"))
	}
	totalRows, totalCells, totalFormulas, noCache := 0, 0, 0, 0
	errorCells := []string{}
	for _, name := range sheets {
		data, err := readZipEntry(files[name], maxOfficeEntryBytes)
		if err != nil {
			findings = append(findings, failf("ooxml_read_error", "无法读取 %s: %v", name, err))
			continue
		}
		st, err := parseWorksheet(data)
		if err != nil {
			findings = append(findings, failf("xml_invalid", "%s 不是有效 XML: %v", name, err))
			continue
		}
		totalRows += st.rows
		totalCells += st.cells
		totalFormulas += st.formulas
		noCache += st.formulasNoCache
		errorCells = append(errorCells, st.errorCells...)
	}
	if len(errorCells) > 0 {
		shown := errorCells
		if len(shown) > 5 {
			shown = shown[:5]
		}
		findings = append(findings, failf("formula_errors", "发现 %d 个错误结果单元格（例如 %s）；请修复公式或错误值", len(errorCells), strings.Join(shown, "、")))
	}
	if totalFormulas > 0 {
		findings = append(findings, warnf("formulas_need_recalc", "发现 %d 个公式；WBDK 不执行 Excel 公式重算，请用 Excel/WPS 打开确认结果", totalFormulas))
	}
	if noCache > 0 {
		findings = append(findings, warnf("formulas_without_cached_value", "%d 个公式没有缓存结果，部分预览器可能显示空白；请用 Excel/WPS 打开并保存", noCache))
	}

	text := ""
	if ss, ok := files["xl/sharedStrings.xml"]; ok {
		if data, e := readZipEntry(ss, maxOfficeEntryBytes); e == nil {
			text = extractSharedStrings(data)
			findings = append(findings, placeholderFindings(text)...)
		}
	}
	return map[string]any{
		"check_scope":            "ooxml",
		"sheets":                 len(wb.sheetNames),
		"sheet_names":            wb.sheetNames,
		"rows":                   totalRows,
		"cells":                  totalCells,
		"formulas":               totalFormulas,
		"formulas_without_cache": noCache,
		"shared_string_chars":    len([]rune(text)),
	}, findings
}

func extractSharedStrings(data []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var b strings.Builder
	inT := false
	for {
		tok, err := dec.Token()
		if err != nil {
			return b.String()
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "t" {
				inT = true
			}
		case xml.CharData:
			if inT {
				b.Write([]byte(t))
				b.WriteByte('\n')
			}
		case xml.EndElement:
			if t.Name.Local == "t" {
				inT = false
			}
		}
	}
}

func validatePDF(path string) (map[string]any, []Finding) {
	f, err := os.Open(path)
	if err != nil {
		return nil, []Finding{failf("read_error", "无法打开 PDF: %v", err)}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, []Finding{failf("stat_error", "%v", err)}
	}
	head := make([]byte, 1024)
	n, _ := f.Read(head)
	head = head[:n]
	var findings []Finding
	if !bytes.Contains(head, []byte("%PDF-")) {
		findings = append(findings, failf("invalid_pdf_header", "文件头缺少 %%PDF- 标记"))
	}
	tailLen := int64(2048)
	if info.Size() < tailLen {
		tailLen = info.Size()
	}
	tail := make([]byte, tailLen)
	if _, err := f.ReadAt(tail, info.Size()-tailLen); err == nil {
		if !bytes.Contains(tail, []byte("%%EOF")) {
			findings = append(findings, warnf("missing_pdf_eof", "文件末尾没有找到 %%EOF 标记，PDF 可能不完整"))
		}
	}
	return map[string]any{"check_scope": "pdf_header_and_eof"}, findings
}

func validateLegacyOffice(path string) (map[string]any, []Finding) {
	f, err := os.Open(path)
	if err != nil {
		return nil, []Finding{failf("read_error", "无法打开文件: %v", err)}
	}
	defer f.Close()
	head := make([]byte, 8)
	if _, err := io.ReadFull(f, head); err != nil {
		return nil, []Finding{failf("invalid_office_file", "文件太小，不是有效的旧版 Office 文档: %v", err)}
	}
	ole := []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
	if !bytes.Equal(head, ole) {
		return nil, []Finding{failf("invalid_office_file", "缺少 OLE 文档签名，该文件不是旧版 Office 文档")}
	}
	return map[string]any{"check_scope": "ole_header_only"}, nil
}
