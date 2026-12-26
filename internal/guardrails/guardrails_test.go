// Package guardrails contains tests that protect WBDK's non-negotiable design
// constraints. It has no production code.
package guardrails

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestProductionCodeHasNoDeleteOrNetworkPrimitives enforces the promise made
// in README/SECURITY: the wbdk binary does not call delete APIs or make
// network/exec calls. Adding one of these requires an explicit design review
// and updating this test.
func TestProductionCodeHasNoDeleteOrNetworkPrimitives(t *testing.T) {
	forbidden := []string{
		"os.Remove(", "os.RemoveAll(",
		"os/exec", "exec.Command(",
		"net/http", "net.Dial", "net.Listen",
	}
	checked := 0
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		checked++
		for _, needle := range forbidden {
			if strings.Contains(string(data), needle) {
				t.Errorf("%s contains forbidden primitive %q; WBDK's local/non-destructive contract requires review", p, needle)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 10 {
		t.Fatalf("expected to inspect product Go files, only checked %d", checked)
	}
}
