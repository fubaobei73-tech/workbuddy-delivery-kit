package core

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func hasFinding(rep FileReport, code string) bool {
	for _, f := range rep.Findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

func TestInspectFixtures(t *testing.T) {
	cases := []struct {
		file      string
		status    string
		wantCodes []string
	}{
		{"valid.docx", "pass", nil},
		{"valid.pptx", "pass", nil},
		{"valid.xlsx", "pass", nil},
		{"formula.xlsx", "warn", []string{"formulas_need_recalc", "formulas_without_cached_value"}},
		{"formula_error.xlsx", "fail", []string{"formula_errors"}},
		{"valid.pdf", "pass", nil},
		{"valid.csv", "pass", nil},
		{"valid.json", "pass", nil},
		{"valid.md", "pass", nil},
		{"placeholders.md", "warn", []string{"placeholder_text"}},
		{"not_a_docx.docx", "fail", []string{"zip_invalid"}},
		{"empty.txt", "fail", []string{"empty_file"}},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			p := filepath.Join("testdata", tc.file)
			before, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			rep := InspectFile(p, tc.file)
			if rep.Status != tc.status {
				t.Fatalf("status = %q, want %q; findings=%+v stats=%v", rep.Status, tc.status, rep.Findings, rep.Stats)
			}
			for _, want := range tc.wantCodes {
				if !hasFinding(rep, want) {
					t.Errorf("missing finding %q; got %+v", want, rep.Findings)
				}
			}
			if rep.SHA256 == "" && rep.Size > 0 {
				t.Errorf("non-empty file has no sha256")
			}
			after, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Errorf("InspectFile changed the file")
			}
		})
	}
}

func TestInspectTrailingGarbageJSON(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(p, []byte(`{"a":1} trailing`), 0o600); err != nil {
		t.Fatal(err)
	}
	rep := InspectFile(p, "bad.json")
	if rep.Status != "fail" || !hasFinding(rep, "invalid_json") {
		t.Fatalf("expected invalid JSON failure, got %+v", rep)
	}
}

func TestCSVInconsistentColumnsIsWarning(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "data.csv")
	if err := os.WriteFile(p, []byte("a,b\n1,2\n3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep := InspectFile(p, "data.csv")
	if rep.Status != "warn" || !hasFinding(rep, "inconsistent_csv_columns") {
		t.Fatalf("expected inconsistent columns warning, got %+v", rep)
	}
}

func TestBrokenPDF(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "broken.pdf")
	if err := os.WriteFile(p, []byte("not a pdf"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep := InspectFile(p, "broken.pdf")
	if rep.Status != "fail" || !hasFinding(rep, "invalid_pdf_header") {
		t.Fatalf("expected invalid PDF header failure, got %+v", rep)
	}
}

func TestUnsupportedFileGetsBasicCheck(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "notes.bin")
	if err := os.WriteFile(p, []byte("some bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep := InspectFile(p, "notes.bin")
	if rep.Status != "pass" || rep.Stats["check_scope"] != "basic" {
		t.Fatalf("unexpected result: %+v", rep)
	}
}
