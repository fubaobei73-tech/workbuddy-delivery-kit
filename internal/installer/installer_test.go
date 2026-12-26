package installer

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/fubaobei73-tech/workbuddy-delivery-kit/internal/assets"
)

func baseOptions(home string, now time.Time) Options {
	return Options{
		Home: home, Version: "0.1.0-test", GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		Now: now, BinaryData: []byte("fake wbdk binary v1"),
	}
}

func TestInstallPlanApplyIsNonDestructiveAndIdempotent(t *testing.T) {
	home := filepath.Join(t.TempDir(), ".workbuddy")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	mcpPath := filepath.Join(home, "mcp.json")
	oldMCP := []byte("{\n  \"mcpServers\": {\n    \"existing\": {\"command\":\"echo\",\"args\":[\"hi\"],\"env\":{\"TOKEN\":\"secret\"}}\n  },\n  \"theme\": \"dark\"\n}\n")
	if err := os.WriteFile(mcpPath, oldMCP, 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 26, 11, 0, 0, 0, time.UTC)
	opts := baseOptions(home, now)
	plan, err := BuildPlan(opts)
	if err != nil {
		t.Fatal(err)
	}
	// BuildPlan must be read-only.
	if _, err := os.Stat(filepath.Join(home, "skills", assets.SkillName)); !os.IsNotExist(err) {
		t.Fatalf("BuildPlan wrote the skill directory: %v", err)
	}
	if got, _ := os.ReadFile(mcpPath); !bytes.Equal(got, oldMCP) {
		t.Fatal("BuildPlan modified mcp.json")
	}
	if !plan.mcpChanged || len(plan.Backups) != 1 || len(plan.Changes) == 0 {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(plan.BinaryDst); err != nil || string(got) != "fake wbdk binary v1" {
		t.Fatalf("binary not installed correctly: %v %q", err, string(got))
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(plan.BinaryDst)
		if err != nil || st.Mode().Perm()&0o111 == 0 {
			t.Fatalf("binary is not executable: %v %v", st, err)
		}
	}
	if got, err := os.ReadFile(plan.SkillPath); err != nil || !bytes.Equal(got, assets.SkillMD) {
		t.Fatalf("skill not installed correctly: %v", err)
	}
	if got, err := os.ReadFile(plan.Backups[0]); err != nil || !bytes.Equal(got, oldMCP) {
		t.Fatalf("mcp backup is not the exact original: %v", err)
	}
	cfg, _, err := readJSON(mcpPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg["theme"] != "dark" {
		t.Fatalf("unrelated mcp.json setting lost: %+v", cfg)
	}
	servers := cfg["mcpServers"].(map[string]any)
	existing := servers["existing"].(map[string]any)
	if existing["command"] != "echo" || existing["env"].(map[string]any)["TOKEN"] != "secret" {
		t.Fatalf("existing MCP server was changed: %+v", existing)
	}
	entry := servers[ServerKey].(map[string]any)
	if entry["command"] != plan.BinaryDst {
		t.Fatalf("wbdk command = %v, want %s", entry["command"], plan.BinaryDst)
	}
	receiptData, err := os.ReadFile(plan.ReceiptPath)
	if err != nil {
		t.Fatal(err)
	}
	var receipt Receipt
	if err := json.Unmarshal(receiptData, &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Binary != plan.BinaryDst || receipt.SkillSHA256 != sha256Hex(assets.SkillMD) || receipt.Version != "0.1.0-test" {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}
	doc := Diagnose(home, "0.1.0-test")
	if !doc.OK {
		t.Fatalf("doctor should pass after install: %+v", doc)
	}

	// A second plan for the same version differs only in timestamp and must
	// be a no-op.
	plan2, err := BuildPlan(baseOptions(home, now.Add(time.Minute)))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan2.Changes) != 0 {
		t.Fatalf("reinstall should be a no-op, changes: %+v", plan2.Changes)
	}
}

func TestUpgradeOwnedSkillKeepsBackup(t *testing.T) {
	home := filepath.Join(t.TempDir(), ".workbuddy")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 26, 11, 0, 0, 0, time.UTC)
	plan, err := BuildPlan(baseOptions(home, now))
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	oldSkill := []byte("old skill from wbdk 0.0.9")
	if err := os.WriteFile(plan.SkillPath, oldSkill, 0o600); err != nil {
		t.Fatal(err)
	}
	receipt, err := os.ReadFile(plan.ReceiptPath)
	if err != nil {
		t.Fatal(err)
	}
	var rec Receipt
	if err := json.Unmarshal(receipt, &rec); err != nil {
		t.Fatal(err)
	}
	rec.SkillSHA256 = sha256Hex(oldSkill)
	rec.Version = "0.0.9"
	data, _ := json.Marshal(rec)
	if err := os.WriteFile(plan.ReceiptPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	upgrade, err := BuildPlan(baseOptions(home, now.Add(time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	if !upgrade.skillChange || upgrade.backupSkill == "" {
		t.Fatalf("expected owned skill upgrade with backup: %+v", upgrade.Changes)
	}
	if err := upgrade.Apply(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(plan.SkillPath); !bytes.Equal(got, assets.SkillMD) {
		t.Fatal("skill was not upgraded")
	}
	if got, _ := os.ReadFile(upgrade.backupSkill); !bytes.Equal(got, oldSkill) {
		t.Fatal("old skill backup is not preserved")
	}
}

func TestInstallRefusesConflictsAndLeavesFilesUntouched(t *testing.T) {
	t.Run("foreign skill", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), ".workbuddy")
		skill := filepath.Join(home, "skills", assets.SkillName, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(skill), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(skill, []byte("my own skill"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := BuildPlan(baseOptions(home, time.Now())); err == nil || !strings.Contains(err.Error(), "技能文件") {
			t.Fatalf("expected a skill conflict, got %v", err)
		}
		if got, _ := os.ReadFile(skill); string(got) != "my own skill" {
			t.Fatal("conflicting skill changed")
		}
	})
	t.Run("foreign server name", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), ".workbuddy")
		if err := os.MkdirAll(home, 0o700); err != nil {
			t.Fatal(err)
		}
		raw := []byte(`{"mcpServers":{"wbdk":{"command":"/some/other/tool","args":["serve"]}}}`)
		if err := os.WriteFile(filepath.Join(home, "mcp.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := BuildPlan(baseOptions(home, time.Now())); err == nil || !strings.Contains(err.Error(), "wbdk") {
			t.Fatalf("expected server name conflict, got %v", err)
		}
		if got, _ := os.ReadFile(filepath.Join(home, "mcp.json")); !bytes.Equal(got, raw) {
			t.Fatal("conflicting mcp.json changed")
		}
	})
	t.Run("invalid json", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), ".workbuddy")
		if err := os.MkdirAll(home, 0o700); err != nil {
			t.Fatal(err)
		}
		raw := []byte(`{"mcpServers": {broken`)
		if err := os.WriteFile(filepath.Join(home, "mcp.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := BuildPlan(baseOptions(home, time.Now())); err == nil {
			t.Fatal("invalid mcp.json should fail the plan")
		}
		if got, _ := os.ReadFile(filepath.Join(home, "mcp.json")); !bytes.Equal(got, raw) {
			t.Fatal("invalid mcp.json changed")
		}
		if _, err := os.Stat(filepath.Join(home, "skills", assets.SkillName)); !os.IsNotExist(err) {
			t.Fatal("failed plan wrote skill files")
		}
	})
}

func TestDoctorDetectsBrokenInstall(t *testing.T) {
	home := filepath.Join(t.TempDir(), ".workbuddy")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	plan, err := BuildPlan(baseOptions(home, time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := readJSON(plan.MCPPath)
	if err != nil {
		t.Fatal(err)
	}
	servers := cfg["mcpServers"].(map[string]any)
	servers[ServerKey].(map[string]any)["command"] = filepath.Join(home, "wrong.exe")
	bad, _ := encodeJSON(cfg)
	if err := os.WriteFile(plan.MCPPath, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	doc := Diagnose(home, "0.1.0-test")
	if doc.OK {
		t.Fatalf("doctor should report a broken mcp command: %+v", doc)
	}
}

func TestInstallRequiresExistingWorkBuddyHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "missing-workbuddy")
	if _, err := BuildPlan(baseOptions(home, time.Now())); err == nil {
		t.Fatal("missing WorkBuddy home should fail install")
	}
}
