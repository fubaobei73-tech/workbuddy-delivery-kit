// Package installer adds WBDK to a WorkBuddy profile without removing or
// overwriting unrelated user data.
package installer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	"github.com/fubaobei73-tech/workbuddy-delivery-kit/internal/assets"
)

const (
	ServerKey      = "wbdk"
	deliveryFolder = "delivery-kit"
	receiptName    = "receipt.json"
	backupsFolder  = "backups"
)

type Options struct {
	Home       string
	Version    string
	Executable string
	GOOS       string
	GOARCH     string
	Now        time.Time
	// For tests: optional injected bytes instead of reading Executable.
	BinaryData []byte
}

type Change struct {
	Action string
	Path   string
	Detail string
}

type Receipt struct {
	Schema       int    `json:"schema"`
	Version      string `json:"version"`
	InstalledAt  string `json:"installed_at"`
	Binary       string `json:"binary"`
	SkillPath    string `json:"skill_path"`
	SkillSHA256  string `json:"skill_sha256"`
	MCPConfig    string `json:"mcp_config"`
	MCPServerKey string `json:"mcp_server_key"`
}

// Plan describes exactly what an install would add or change. It is safe to
// call when the user only wants a preview (--dry-run).
type Plan struct {
	Home        string
	Version     string
	BinaryDst   string
	SkillPath   string
	MCPPath     string
	ReceiptPath string
	Changes     []Change
	Warnings    []string
	Backups     []string

	binaryData  []byte
	skillData   []byte
	oldSkill    []byte
	oldMCP      []byte
	newMCP      []byte
	mcpChanged  bool
	skillChange bool
	binChange   bool
	receiptData []byte
	receiptChg  bool
	backupMCP   string
	backupSkill string
	mcpPerm     os.FileMode
	skillPerm   os.FileMode
	receiptPerm os.FileMode
}

func envOr(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

// DefaultHome returns WorkBuddy's user-level configuration directory.
func DefaultHome() (string, error) {
	if h := strings.TrimSpace(os.Getenv("WORKBUDDY_CONFIG_DIR")); h != "" {
		return filepath.Abs(h)
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("无法确定用户主目录: %w", err)
	}
	return filepath.Join(h, ".workbuddy"), nil
}

func sha256Hex(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func sha256File(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return sha256Hex(data), nil
}

func sanitizeVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "dev"
	}
	var b strings.Builder
	for _, r := range v {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "dev"
	}
	return out
}

func readJSON(path string) (map[string]any, []byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	data := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, raw, err
	}
	// Reject trailing garbage.
	var extra any
	if err := dec.Decode(&extra); err == nil {
		return nil, raw, errors.New("JSON 末尾还有多余内容")
	} else if err != io.EOF {
		return nil, raw, fmt.Errorf("JSON 末尾有多余或无效内容: %w", err)
	}
	return m, raw, nil
}

func encodeJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func uniqueBackupPath(dir, prefix, ext string, now time.Time) string {
	base := prefix + "-" + now.Format("20060102-150405")
	for i := 1; i < 1000; i++ {
		name := base + ext
		if i > 1 {
			name = fmt.Sprintf("%s-%d%s", base, i, ext)
		}
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
	}
	// Extremely unlikely; still never return a path known to exist.
	return filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, time.Now().UnixNano(), ext))
}

func isOurCommand(command, home string) bool {
	if strings.TrimSpace(command) == "" {
		return false
	}
	binDir := filepath.Join(home, deliveryFolder, "bin")
	canon, err := filepath.Abs(command)
	if err != nil {
		return false
	}
	if real, e := filepath.EvalSymlinks(canon); e == nil {
		canon = real
	}
	rel, err := filepath.Rel(binDir, canon)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// BuildPlan computes an install plan and performs no writes.
func BuildPlan(opts Options) (*Plan, error) {
	homeIn := strings.TrimSpace(opts.Home)
	if homeIn == "" {
		var err error
		homeIn, err = DefaultHome()
		if err != nil {
			return nil, err
		}
	}
	home, err := filepath.Abs(homeIn)
	if err != nil {
		return nil, fmt.Errorf("解析 WorkBuddy 配置目录失败: %w", err)
	}
	info, err := os.Stat(home)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("找不到 WorkBuddy 配置目录 %s；请先运行并登录 WorkBuddy，或用 --home 指定正确的目录", home)
	}
	if real, e := filepath.EvalSymlinks(home); e == nil {
		home = real
	}

	version := envOr(opts.Version, "dev")
	goos := envOr(opts.GOOS, runtime.GOOS)
	goarch := envOr(opts.GOARCH, runtime.GOARCH)
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()

	var binaryData []byte
	if opts.BinaryData != nil {
		binaryData = opts.BinaryData
	} else {
		exe := opts.Executable
		if exe == "" {
			exe, err = os.Executable()
			if err != nil {
				return nil, fmt.Errorf("无法定位当前 wbdk 可执行文件: %w", err)
			}
		}
		if real, e := filepath.EvalSymlinks(exe); e == nil {
			exe = real
		}
		if strings.Contains(strings.ToLower(exe), "go-build") {
			return nil, errors.New("当前是用 go run 启动的临时程序；请先 go build 或使用 GitHub Releases 的 wbdk 再安装")
		}
		binaryData, err = os.ReadFile(exe)
		if err != nil {
			return nil, fmt.Errorf("无法读取当前 wbdk 可执行文件: %w", err)
		}
	}
	if len(binaryData) == 0 {
		return nil, errors.New("可执行文件为空，安装已取消")
	}
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	binHash := sha256Hex(binaryData)
	binName := fmt.Sprintf("wbdk-%s-%s-%s-%s%s", sanitizeVersion(version), goos, goarch, binHash[:8], ext)
	deliveryDir := filepath.Join(home, deliveryFolder)
	binDir := filepath.Join(deliveryDir, "bin")
	backupDir := filepath.Join(deliveryDir, backupsFolder)
	binaryDst := filepath.Join(binDir, binName)
	skillPath := filepath.Join(home, "skills", assets.SkillName, "SKILL.md")
	mcpPath := filepath.Join(home, "mcp.json")
	receiptPath := filepath.Join(deliveryDir, receiptName)
	skillData := append([]byte(nil), assets.SkillMD...)

	plan := &Plan{
		Home: home, Version: version, BinaryDst: binaryDst,
		SkillPath: skillPath, MCPPath: mcpPath, ReceiptPath: receiptPath,
		binaryData: binaryData, skillData: skillData,
	}

	// Binary: never overwrite a different existing file.
	if st, e := os.Stat(binaryDst); e == nil {
		if st.IsDir() {
			return nil, fmt.Errorf("安装目标 %s 是文件夹，安装已取消", binaryDst)
		}
		existing, readErr := os.ReadFile(binaryDst)
		if readErr != nil {
			return nil, fmt.Errorf("无法读取已有安装文件 %s: %w", binaryDst, readErr)
		}
		if !bytes.Equal(existing, binaryData) {
			return nil, fmt.Errorf("安装目标 %s 已存在且内容不同；为保留现有文件，安装已取消", binaryDst)
		}
	} else if !os.IsNotExist(e) {
		return nil, fmt.Errorf("无法检查安装目标 %s: %w", binaryDst, e)
	} else {
		plan.binChange = true
		plan.Changes = append(plan.Changes, Change{Action: "新增", Path: binaryDst, Detail: "wbdk 可执行文件（供 WorkBuddy 的 MCP 服务器启动）"})
	}

	// Read an existing receipt to decide whether an existing skill is ours.
	var oldReceipt *Receipt
	if data, e := os.ReadFile(receiptPath); e == nil {
		var r Receipt
		if json.Unmarshal(data, &r) == nil && r.Schema == 1 {
			oldReceipt = &r
		}
	}

	// Skill: create, keep identical, or upgrade a file previously recorded by
	// our receipt. Never overwrite an unrecognised user file.
	if st, e := os.Lstat(skillPath); e == nil {
		if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
			return nil, fmt.Errorf("技能目标 %s 不是普通文件，安装已取消", skillPath)
		}
		existing, readErr := os.ReadFile(skillPath)
		if readErr != nil {
			return nil, fmt.Errorf("无法读取已有技能文件: %w", readErr)
		}
		if !bytes.Equal(existing, skillData) {
			existingHash := sha256Hex(existing)
			if oldReceipt == nil || existingHash != oldReceipt.SkillSHA256 {
				return nil, fmt.Errorf("技能文件 %s 已存在且不是本工具先前安装的版本；为保留现有文件，安装已取消。请先手动备份或移走它", skillPath)
			}
			plan.skillChange = true
			plan.oldSkill = existing
			plan.skillPerm = st.Mode().Perm()
			plan.backupSkill = uniqueBackupPath(backupDir, "skill", ".md", now)
		} else if st.Mode().Perm() != 0 && st.Mode().Perm()&0o200 == 0 {
			plan.skillPerm = st.Mode().Perm()
		}
	} else if os.IsNotExist(e) {
		plan.skillChange = true
		plan.skillPerm = 0o600
	} else {
		return nil, fmt.Errorf("无法检查技能目标 %s: %w", skillPath, e)
	}
	if plan.skillChange {
		action := "新增"
		if oldReceipt != nil {
			action = "更新"
		}
		detail := "WBDK 交付流程技能（SKILL.md）"
		if plan.backupSkill != "" {
			detail += "；原文件先备份到 " + plan.backupSkill
		}
		plan.Changes = append(plan.Changes, Change{Action: action, Path: skillPath, Detail: detail})
		if plan.backupSkill != "" {
			plan.Backups = append(plan.Backups, plan.backupSkill)
		}
	}

	// MCP config: read, validate and merge only our own server key.
	var cfg map[string]any
	existingMCP := false
	if st, e := os.Stat(mcpPath); e == nil {
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%s 不是普通文件，安装已取消", mcpPath)
		}
		existingMCP = true
		plan.mcpPerm = st.Mode().Perm()
		var readErr error
		cfg, plan.oldMCP, readErr = readJSON(mcpPath)
		if readErr != nil {
			return nil, fmt.Errorf("%s 不是有效 JSON，未做任何修改: %w", mcpPath, readErr)
		}
	} else if os.IsNotExist(e) {
		cfg = map[string]any{}
		plan.mcpPerm = 0o600
	} else {
		return nil, fmt.Errorf("无法检查 %s: %w", mcpPath, e)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	serversAny, exists := cfg["mcpServers"]
	var servers map[string]any
	if !exists {
		servers = map[string]any{}
	} else {
		var ok bool
		servers, ok = serversAny.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s 的 mcpServers 不是 JSON 对象，未做任何修改", mcpPath)
		}
	}
	if oldEntry, ok := servers[ServerKey]; ok {
		entry, e := oldEntry.(map[string]any)
		if !e {
			return nil, fmt.Errorf("mcp.json 已有名为 %q 的条目但不是本工具安装的格式，安装已取消", ServerKey)
		}
		cmd, _ := entry["command"].(string)
		if !isOurCommand(cmd, home) {
			return nil, fmt.Errorf("mcp.json 已有名为 %q 的服务器且不是本工具安装的；为保留你的配置，安装已取消", ServerKey)
		}
	}
	desiredEntry := map[string]any{
		"type":    "stdio",
		"command": binaryDst,
		"args":    []any{"mcp"},
		"env":     map[string]any{},
	}
	servers[ServerKey] = desiredEntry
	cfg["mcpServers"] = servers
	newMCP, err := encodeJSON(cfg)
	if err != nil {
		return nil, fmt.Errorf("生成 mcp.json 失败: %w", err)
	}
	plan.newMCP = newMCP
	if !existingMCP {
		plan.mcpChanged = true
		plan.Changes = append(plan.Changes, Change{Action: "新增", Path: mcpPath, Detail: "注册 wbdk MCP 服务器，保留其他已有服务器"})
	} else {
		oldCfg, _ := readJSONOrNil(plan.oldMCP)
		if oldCfg == nil || !reflect.DeepEqual(oldCfg, cfg) {
			plan.mcpChanged = true
			plan.backupMCP = uniqueBackupPath(backupDir, "mcp", ".json", now)
			plan.Backups = append(plan.Backups, plan.backupMCP)
			plan.Changes = append(plan.Changes, Change{Action: "更新", Path: mcpPath, Detail: "只合并 wbdk 服务器；完整原文件先备份到 " + plan.backupMCP})
		}
	}

	receipt := Receipt{
		Schema:       1,
		Version:      version,
		InstalledAt:  now.Format(time.RFC3339),
		Binary:       binaryDst,
		SkillPath:    skillPath,
		SkillSHA256:  sha256Hex(skillData),
		MCPConfig:    mcpPath,
		MCPServerKey: ServerKey,
	}
	plan.receiptData, err = encodeJSON(receipt)
	if err != nil {
		return nil, err
	}
	plan.receiptPerm = 0o600
	var oldReceiptBytes []byte
	oldReceiptBytes, _ = os.ReadFile(receiptPath)
	// Ignore the volatile timestamp when deciding whether the receipt changed.
	if oldReceipt == nil || oldReceipt.Version != receipt.Version || oldReceipt.Binary != receipt.Binary ||
		oldReceipt.SkillSHA256 != receipt.SkillSHA256 || oldReceipt.SkillPath != receipt.SkillPath ||
		oldReceipt.MCPConfig != receipt.MCPConfig || oldReceipt.MCPServerKey != receipt.MCPServerKey {
		plan.receiptChg = true
		plan.Changes = append(plan.Changes, Change{Action: "写入", Path: receiptPath, Detail: "安装记录（版本、路径、技能哈希），供 wbdk doctor 使用"})
	} else if len(oldReceiptBytes) == 0 {
		plan.receiptChg = true
	}

	return plan, nil
}

func readJSONOrNil(data []byte) (map[string]any, []byte) {
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil {
		return nil, data
	}
	return m, data
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(dst)+".wbdk-tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(name, perm)
	}
	if err == nil {
		err = os.Rename(name, dst)
	}
	return err
}

func ensurePermissions(p string, perm os.FileMode) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	return os.Chmod(p, perm)
}

// Apply commits the plan. It only creates files, patches mcp.json after a
// backup, and updates files owned by this installer. It never deletes files.
func (p *Plan) Apply() error {
	deliveryDir := filepath.Join(p.Home, deliveryFolder)
	binDir := filepath.Join(deliveryDir, "bin")
	backupDir := filepath.Join(deliveryDir, backupsFolder)
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		return fmt.Errorf("创建安装目录失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(p.SkillPath), 0o700); err != nil {
		return fmt.Errorf("创建技能目录失败: %w", err)
	}
	if len(p.Backups) > 0 {
		if err := os.MkdirAll(backupDir, 0o700); err != nil {
			return fmt.Errorf("创建备份目录失败: %w", err)
		}
	}
	if p.binChange {
		if err := os.MkdirAll(filepath.Dir(p.BinaryDst), 0o700); err != nil {
			return err
		}
		mode := os.FileMode(0o755)
		if err := writeFileAtomic(p.BinaryDst, p.binaryData, mode); err != nil {
			return fmt.Errorf("复制 wbdk 可执行文件失败: %w", err)
		}
		if err := ensurePermissions(p.BinaryDst, mode); err != nil {
			return err
		}
	}
	if p.skillChange {
		if p.backupSkill != "" && len(p.oldSkill) > 0 {
			if err := writeFileAtomic(p.backupSkill, p.oldSkill, 0o600); err != nil {
				return fmt.Errorf("备份旧技能失败，未改动技能文件: %w", err)
			}
		}
		perm := p.skillPerm
		if perm == 0 {
			perm = 0o600
		}
		if err := writeFileAtomic(p.SkillPath, p.skillData, perm); err != nil {
			return fmt.Errorf("写入技能文件失败: %w", err)
		}
	}
	if p.mcpChanged {
		// Back up the full old config before replacing it. The backup contains
		// the same secrets as the original and is created with restrictive mode.
		if p.backupMCP != "" && len(p.oldMCP) > 0 {
			if err := writeFileAtomic(p.backupMCP, p.oldMCP, 0o600); err != nil {
				return fmt.Errorf("备份 mcp.json 失败，未改动原配置: %w", err)
			}
		}
		perm := p.mcpPerm
		if perm == 0 {
			perm = 0o600
		}
		if err := writeFileAtomic(p.MCPPath, p.newMCP, perm); err != nil {
			return fmt.Errorf("写入 mcp.json 失败（原配置已保留）: %w", err)
		}
	}
	if p.receiptChg {
		if err := writeFileAtomic(p.ReceiptPath, p.receiptData, 0o600); err != nil {
			return fmt.Errorf("写入安装记录失败: %w", err)
		}
	}
	return nil
}

func (p *Plan) HasChanges() bool {
	return len(p.Changes) > 0
}

type DoctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // pass, warn, fail
	Detail string `json:"detail"`
}

type DoctorReport struct {
	OK     bool          `json:"ok"`
	Home   string        `json:"home"`
	Checks []DoctorCheck `json:"checks"`
}

func addCheck(r *DoctorReport, name, status, format string, args ...any) {
	r.Checks = append(r.Checks, DoctorCheck{Name: name, Status: status, Detail: fmt.Sprintf(format, args...)})
	if status == "fail" {
		r.OK = false
	}
}

// Diagnose checks an installed WBDK without changing anything.
func Diagnose(homeIn, currentVersion string) DoctorReport {
	r := DoctorReport{OK: true, Checks: []DoctorCheck{}}
	home := strings.TrimSpace(homeIn)
	if home == "" {
		var err error
		home, err = DefaultHome()
		if err != nil {
			addCheck(&r, "WorkBuddy 配置目录", "fail", "%v", err)
			return r
		}
	}
	home, _ = filepath.Abs(home)
	r.Home = home
	if info, err := os.Stat(home); err != nil || !info.IsDir() {
		addCheck(&r, "WorkBuddy 配置目录", "fail", "找不到目录 %s；请先运行 WorkBuddy 或用 --home 指定", home)
		return r
	}
	addCheck(&r, "WorkBuddy 配置目录", "pass", "%s", home)
	receiptPath := filepath.Join(home, deliveryFolder, receiptName)
	receiptData, err := os.ReadFile(receiptPath)
	if err != nil {
		addCheck(&r, "安装记录", "fail", "没有找到 %s；请先运行 wbdk install", receiptPath)
		return r
	}
	var rec Receipt
	if err := json.Unmarshal(receiptData, &rec); err != nil || rec.Schema != 1 {
		addCheck(&r, "安装记录", "fail", "receipt.json 无效；请重新运行 wbdk install")
		return r
	}
	addCheck(&r, "安装记录", "pass", "版本 %s；已安装于 %s", rec.Version, rec.InstalledAt)
	if rec.Version != currentVersion {
		addCheck(&r, "版本", "warn", "已安装版本 %s 与当前诊断程序 %s 不同；建议重新运行 wbdk install", rec.Version, currentVersion)
	}
	if info, err := os.Stat(rec.Binary); err != nil || !info.Mode().IsRegular() {
		addCheck(&r, "MCP 可执行文件", "fail", "receipt 指向的文件不存在: %s；请重新运行 wbdk install", rec.Binary)
	} else {
		permOK := true
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
			permOK = false
		}
		if !permOK {
			addCheck(&r, "MCP 可执行文件", "fail", "%s 没有执行权限；请重新运行 wbdk install", rec.Binary)
		} else {
			addCheck(&r, "MCP 可执行文件", "pass", "%s", rec.Binary)
		}
	}
	skillData, err := os.ReadFile(rec.SkillPath)
	if err != nil {
		addCheck(&r, "交付 Skill", "fail", "技能文件不存在: %s；请重新运行 wbdk install", rec.SkillPath)
	} else if sha256Hex(skillData) == sha256Hex(assets.SkillMD) {
		addCheck(&r, "交付 Skill", "pass", "%s", rec.SkillPath)
	} else if sha256Hex(skillData) == rec.SkillSHA256 {
		addCheck(&r, "交付 Skill", "warn", "技能是较早安装的版本，与当前 wbdk 内含版本不同；请重新运行 wbdk install")
	} else {
		addCheck(&r, "交付 Skill", "fail", "技能文件已被修改或不是 WBDK 版本: %s", rec.SkillPath)
	}
	cfg, _, err := readJSON(rec.MCPConfig)
	if err != nil {
		addCheck(&r, "mcp.json", "fail", "无法读取或解析 %s: %v", rec.MCPConfig, err)
	} else if servers, ok := cfg["mcpServers"].(map[string]any); !ok {
		addCheck(&r, "mcp.json", "fail", "mcpServers 不存在或不是对象")
	} else if entry, ok := servers[ServerKey].(map[string]any); !ok {
		addCheck(&r, "mcp.json", "fail", "缺少 mcpServers.%s 条目", ServerKey)
	} else if cmd, _ := entry["command"].(string); cmd == "" || !sameFilePath(cmd, rec.Binary) {
		addCheck(&r, "mcp.json", "fail", "mcpServers.%s.command 不指向安装记录中的 wbdk 可执行文件", ServerKey)
	} else if args, _ := entry["args"].([]any); len(args) != 1 || fmt.Sprint(args[0]) != "mcp" {
		addCheck(&r, "mcp.json", "fail", "mcpServers.%s.args 应为 [\"mcp\"]", ServerKey)
	} else {
		addCheck(&r, "mcp.json", "pass", "已注册 %s MCP 服务器", ServerKey)
	}
	return r
}

func sameFilePath(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
	}
	return filepath.Clean(aa) == filepath.Clean(bb)
}
