package core

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

const runsDirName = "wbdk-runs"

// ResolveWorkspace returns a canonical absolute directory for a delivery task.
// It refuses especially dangerous choices such as a disk root, the user's home
// directory (or an ancestor of it), and WorkBuddy's own configuration folder.
func ResolveWorkspace(input string) (string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", errors.New("workspace 不能为空，请传当前任务工作区的绝对路径")
	}
	expanded, err := expandHome(input)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return "", fmt.Errorf("解析 workspace 失败: %w", err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("workspace 不存在或无法解析: %w", err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", fmt.Errorf("无法读取 workspace: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("workspace 不是文件夹: %s", real)
	}
	if isVolumeRoot(real) {
		return "", errors.New("为保护文件，不能把磁盘根目录作为 workspace；请使用具体的任务文件夹")
	}
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if homeReal, e := filepath.EvalSymlinks(home); e == nil {
			home = homeReal
		}
		// Reject the home directory itself and any ancestor of it (for example
		// C:\Users or /home), but allow normal project folders underneath it.
		if samePath(real, home) || isWithin(real, home) {
			return "", errors.New("为保护文件，不能把用户主目录或其上级目录作为 workspace；请使用具体的任务文件夹")
		}
		wbHome := filepath.Join(home, ".workbuddy")
		if samePath(real, wbHome) || isWithin(wbHome, real) {
			return "", errors.New("workspace 不能位于 ~/.workbuddy 配置目录内；请使用任务文件夹")
		}
	}
	return real, nil
}

func expandHome(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if p == "~" {
			return home, nil
		}
		return filepath.Join(home, p[2:]), nil
	}
	return p, nil
}

func isVolumeRoot(p string) bool {
	clean := filepath.Clean(p)
	vol := filepath.VolumeName(clean)
	if vol != "" {
		return clean == vol+string(os.PathSeparator) || clean == vol
	}
	return clean == string(os.PathSeparator)
}

func samePath(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// isWithin reports whether target is base itself or lies underneath base.
// Both paths should be cleaned absolute paths.
func isWithin(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// resolveInput returns the canonical path of a regular input file located in
// the workspace. Relative paths are interpreted relative to the workspace.
func resolveInput(workspace, input string) (string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", errors.New("输入路径为空")
	}
	p := input
	if !filepath.IsAbs(p) {
		p = filepath.Join(workspace, p)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("解析输入路径 %q 失败: %w", input, err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("输入文件不存在或无法解析: %s", input)
	}
	if !isWithin(workspace, real) {
		return "", fmt.Errorf("输入文件必须位于 workspace 内: %s", input)
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", fmt.Errorf("无法读取输入文件 %s: %w", input, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("输入只支持普通文件（目录请逐个列出）: %s", input)
	}
	return real, nil
}

// normalizeDeliverable validates a path relative to output_dir and returns it
// in slash form. It deliberately rejects absolute paths and parent traversal.
func normalizeDeliverable(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("交付文件路径为空")
	}
	if strings.ContainsRune(p, 0) {
		return "", errors.New("交付文件路径包含非法字符")
	}
	q := strings.ReplaceAll(p, `\`, "/")
	if strings.HasPrefix(q, "/") {
		return "", fmt.Errorf("交付文件必须相对 output_dir 填写，不能是绝对路径: %s", p)
	}
	if len(q) >= 2 && q[1] == ':' && ((q[0] >= 'A' && q[0] <= 'Z') || (q[0] >= 'a' && q[0] <= 'z')) {
		return "", fmt.Errorf("交付文件必须相对 output_dir 填写，不能是绝对路径: %s", p)
	}
	clean := path.Clean(q)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("交付文件路径不能包含 .. 或指向 output_dir 之外: %s", p)
	}
	return clean, nil
}

func validateRunID(runID string) error {
	if runID == "" {
		return errors.New("run_id 不能为空")
	}
	if len(runID) > 80 {
		return errors.New("run_id 过长")
	}
	for i, r := range runID {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-'
		if !ok || (i == 0 && r == '-') {
			return fmt.Errorf("run_id 格式无效: %q", runID)
		}
	}
	return nil
}

func resolveRunDir(workspace, runID string) (string, error) {
	if err := validateRunID(runID); err != nil {
		return "", err
	}
	runDir := filepath.Join(workspace, runsDirName, runID)
	real, err := filepath.EvalSymlinks(runDir)
	if err != nil {
		return "", fmt.Errorf("找不到任务 %s: %w", runID, err)
	}
	if !isWithin(workspace, real) || !isWithin(filepath.Join(workspace, runsDirName), real) {
		return "", fmt.Errorf("任务目录不在 workspace 内: %s", runID)
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("任务目录无效: %s", runID)
	}
	return real, nil
}
