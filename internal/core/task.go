package core

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	schemaVersion = 1
	taskFileName  = "task.json"
	taskMDName    = "task.md"
	outputDirName = "output"
	inputDirName  = "inputs"
)

var ErrNoTasks = errors.New("这个工作区里还没有 WBDK 任务")

type InputRecord struct {
	Source   string `json:"source"`
	CopiedTo string `json:"copied_to,omitempty"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
}

type CheckSummary struct {
	At     string `json:"at"`
	OK     bool   `json:"ok"`
	Fail   int    `json:"fail"`
	Warn   int    `json:"warn"`
	Report string `json:"report"`
}

type Task struct {
	SchemaVersion int           `json:"schema_version"`
	RunID         string        `json:"run_id"`
	CreatedAt     string        `json:"created_at"`
	UpdatedAt     string        `json:"updated_at"`
	Workspace     string        `json:"workspace"`
	Goal          string        `json:"goal"`
	Constraints   []string      `json:"constraints,omitempty"`
	Acceptance    []string      `json:"acceptance"`
	Deliverables  []string      `json:"deliverables,omitempty"`
	Inputs        []InputRecord `json:"inputs,omitempty"`
	Status        string        `json:"status"`
	LastCheck     *CheckSummary `json:"last_check,omitempty"`
}

type BeginRequest struct {
	Workspace    string
	Goal         string
	Acceptance   []string
	Constraints  []string
	Deliverables []string
	Inputs       []string
	CopyInputs   bool
	Now          time.Time
}

type BeginResult struct {
	Task      *Task
	RunDir    string
	OutputDir string
	TaskFile  string
}

func (r BeginResult) RunID() string { return r.Task.RunID }

func cleanList(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

func tooLong(s string, max int) bool {
	return utf8.RuneCountInString(s) > max
}

// Begin creates an isolated run directory and a verified input manifest. It
// never modifies any input and never opens an output file for writing.
func Begin(req BeginRequest) (BeginResult, error) {
	workspace, err := ResolveWorkspace(req.Workspace)
	if err != nil {
		return BeginResult{}, err
	}
	goal := strings.TrimSpace(req.Goal)
	if goal == "" {
		return BeginResult{}, errors.New("goal 不能为空")
	}
	if tooLong(goal, 20000) {
		return BeginResult{}, errors.New("goal 太长（最多 20000 字符）")
	}
	acceptance := cleanList(req.Acceptance)
	if len(acceptance) == 0 {
		return BeginResult{}, errors.New("acceptance 至少需要 1 条可检查的验收标准")
	}
	if len(acceptance) > 30 {
		return BeginResult{}, errors.New("acceptance 最多 30 条")
	}
	for _, a := range acceptance {
		if tooLong(a, 2000) {
			return BeginResult{}, errors.New("单条验收标准最长 2000 字符")
		}
	}
	constraints := cleanList(req.Constraints)
	for _, c := range constraints {
		if tooLong(c, 2000) {
			return BeginResult{}, errors.New("单条约束最长 2000 字符")
		}
	}
	if len(constraints) > 30 {
		return BeginResult{}, errors.New("constraints 最多 30 条")
	}

	deliverables := make([]string, 0, len(req.Deliverables))
	seenDeliverable := make(map[string]bool, len(req.Deliverables))
	for _, raw := range req.Deliverables {
		d, e := normalizeDeliverable(raw)
		if e != nil {
			return BeginResult{}, e
		}
		if seenDeliverable[d] {
			continue
		}
		seenDeliverable[d] = true
		deliverables = append(deliverables, d)
	}

	inputs := cleanList(req.Inputs)
	if len(inputs) > 100 {
		return BeginResult{}, errors.New("inputs 最多 100 个文件")
	}
	resolvedInputs := make([]string, 0, len(inputs))
	seenInput := make(map[string]bool, len(inputs))
	for _, input := range inputs {
		real, e := resolveInput(workspace, input)
		if e != nil {
			return BeginResult{}, e
		}
		if seenInput[real] {
			continue
		}
		seenInput[real] = true
		resolvedInputs = append(resolvedInputs, real)
	}

	// Hash before creating anything so invalid input does not leave a run.
	records := make([]InputRecord, 0, len(resolvedInputs))
	for _, real := range resolvedInputs {
		info, e := os.Stat(real)
		if e != nil {
			return BeginResult{}, fmt.Errorf("读取输入文件信息失败: %w", e)
		}
		sum, e := hashFile(real)
		if e != nil {
			return BeginResult{}, fmt.Errorf("计算输入文件哈希失败: %w", e)
		}
		rel, e := filepath.Rel(workspace, real)
		if e != nil {
			return BeginResult{}, e
		}
		records = append(records, InputRecord{
			Source: filepath.ToSlash(rel),
			Size:   info.Size(),
			SHA256: sum,
		})
	}

	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}
	now = now.UTC()
	runsDir := filepath.Join(workspace, runsDirName)
	if info, e := os.Lstat(runsDir); e == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return BeginResult{}, fmt.Errorf("%s 已存在但不是普通文件夹（不能是符号链接），无法创建任务", runsDir)
		}
	} else if !os.IsNotExist(e) {
		return BeginResult{}, fmt.Errorf("无法检查任务目录 %s: %w", runsDir, e)
	}
	if e := os.MkdirAll(runsDir, 0o700); e != nil {
		return BeginResult{}, fmt.Errorf("创建任务目录失败: %w", e)
	}
	if realRuns, e := filepath.EvalSymlinks(runsDir); e != nil || !isWithin(workspace, realRuns) {
		return BeginResult{}, fmt.Errorf("%s 解析后不在 workspace 内，拒绝创建任务", runsDir)
	}

	var runDir, runID string
	for attempt := 0; attempt < 5; attempt++ {
		suffix, e := randomHex(3)
		if e != nil {
			return BeginResult{}, e
		}
		runID = now.Format("20060102-150405") + "-" + suffix
		runDir = filepath.Join(runsDir, runID)
		if e = os.Mkdir(runDir, 0o700); e == nil {
			break
		}
		if !os.IsExist(e) {
			return BeginResult{}, fmt.Errorf("创建任务目录失败: %w", e)
		}
		runDir = ""
	}
	if runDir == "" {
		return BeginResult{}, errors.New("创建任务目录时多次发生重名，请重试")
	}
	outputDir := filepath.Join(runDir, outputDirName)
	if err := os.Mkdir(outputDir, 0o700); err != nil {
		return BeginResult{}, fmt.Errorf("创建 output 目录失败: %w", err)
	}

	if req.CopyInputs && len(records) > 0 {
		inputDir := filepath.Join(runDir, inputDirName)
		if err := os.Mkdir(inputDir, 0o700); err != nil {
			return BeginResult{}, fmt.Errorf("创建 inputs 目录失败: %w", err)
		}
		usedNames := make(map[string]bool)
		for i := range records {
			src := resolvedInputs[i]
			name := filepath.Base(src)
			candidate := name
			for n := 2; usedNames[candidate]; n++ {
				ext := filepath.Ext(name)
				candidate = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), n, ext)
			}
			usedNames[candidate] = true
			dst := filepath.Join(inputDir, candidate)
			if err := copyFileExclusive(src, dst); err != nil {
				return BeginResult{}, fmt.Errorf("复制输入文件失败: %w", err)
			}
			records[i].CopiedTo = filepath.ToSlash(filepath.Join(inputDirName, candidate))
		}
	}

	task := &Task{
		SchemaVersion: schemaVersion,
		RunID:         runID,
		CreatedAt:     now.Format(time.RFC3339),
		UpdatedAt:     now.Format(time.RFC3339),
		Workspace:     workspace,
		Goal:          goal,
		Constraints:   constraints,
		Acceptance:    acceptance,
		Deliverables:  deliverables,
		Inputs:        records,
		Status:        "in_progress",
	}
	if err := writeTask(runDir, task); err != nil {
		return BeginResult{}, err
	}
	if err := writeTaskMarkdown(runDir, task); err != nil {
		return BeginResult{}, err
	}
	return BeginResult{
		Task:      task,
		RunDir:    runDir,
		OutputDir: outputDir,
		TaskFile:  filepath.Join(runDir, taskFileName),
	}, nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成随机编号失败: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyFileExclusive(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func writeTask(runDir string, task *Task) error {
	data, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := writeFileAtomic(filepath.Join(runDir, taskFileName), data, 0o600); err != nil {
		return fmt.Errorf("写入 task.json 失败: %w", err)
	}
	return nil
}

func writeTaskMarkdown(runDir string, task *Task) error {
	var b strings.Builder
	b.WriteString("# WBDK 交付任务\n\n")
	fmt.Fprintf(&b, "- **Run ID**: `%s`\n", task.RunID)
	fmt.Fprintf(&b, "- **创建时间**: %s\n", task.CreatedAt)
	fmt.Fprintf(&b, "- **工作区**: `%s`\n", task.Workspace)
	fmt.Fprintf(&b, "- **输出目录**: `%s`\n", filepath.Join(runDir, outputDirName))
	fmt.Fprintf(&b, "- **状态**: %s\n\n", task.Status)
	b.WriteString("## 目标\n\n")
	b.WriteString(task.Goal)
	b.WriteString("\n\n## 验收标准\n\n")
	for _, a := range task.Acceptance {
		fmt.Fprintf(&b, "- [ ] %s\n", a)
	}
	if len(task.Constraints) > 0 {
		b.WriteString("\n## 约束与禁止事项\n\n")
		for _, c := range task.Constraints {
			fmt.Fprintf(&b, "- %s\n", c)
		}
	}
	if len(task.Deliverables) > 0 {
		b.WriteString("\n## 预期交付文件（相对 output_dir）\n\n")
		for _, d := range task.Deliverables {
			fmt.Fprintf(&b, "- `%s`\n", d)
		}
	}
	if len(task.Inputs) > 0 {
		b.WriteString("\n## 输入文件（只读）\n\n")
		for _, in := range task.Inputs {
			fmt.Fprintf(&b, "- `%s` — %d 字节，SHA-256 `%s`", in.Source, in.Size, in.SHA256)
			if in.CopiedTo != "" {
				fmt.Fprintf(&b, "；只读副本 `%s`", in.CopiedTo)
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("\n## 流程\n\n")
	b.WriteString("1. 将最终交付文件写入 `output/`；不要改原始输入。\n")
	b.WriteString("2. 调用 `wbdk_check`（`workspace` + `run_id`）。\n")
	b.WriteString("3. 修复 FAIL 后重试；最后逐条对照验收标准确认。\n")
	if err := writeFileAtomic(filepath.Join(runDir, taskMDName), []byte(b.String()), 0o600); err != nil {
		return fmt.Errorf("写入 task.md 失败: %w", err)
	}
	return nil
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(dst)+".tmp-*")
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

// LoadTask reads one task identified by a validated run id.
func LoadTask(workspaceInput, runID string) (task *Task, runDir string, err error) {
	workspace, err := ResolveWorkspace(workspaceInput)
	if err != nil {
		return nil, "", err
	}
	runDir, err = resolveRunDir(workspace, runID)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(filepath.Join(runDir, taskFileName))
	if err != nil {
		return nil, "", fmt.Errorf("读取任务文件失败: %w", err)
	}
	var t Task
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, "", fmt.Errorf("task.json 不是有效 JSON: %w", err)
	}
	if t.SchemaVersion != schemaVersion {
		return nil, "", fmt.Errorf("不支持的 task.json schema_version: %d", t.SchemaVersion)
	}
	if err := validateRunID(t.RunID); err != nil || t.RunID != runID {
		return nil, "", errors.New("task.json 中的 run_id 与目录不一致")
	}
	if !samePath(t.Workspace, workspace) {
		return nil, "", errors.New("task.json 中的 workspace 与当前工作区不一致")
	}
	if len(t.Acceptance) == 0 {
		return nil, "", errors.New("task.json 没有验收标准，任务状态损坏")
	}
	return &t, runDir, nil
}

// LatestTask finds the most recently created task in the workspace.
func LatestTask(workspaceInput string) (task *Task, runDir string, err error) {
	workspace, err := ResolveWorkspace(workspaceInput)
	if err != nil {
		return nil, "", err
	}
	runsDir := filepath.Join(workspace, runsDirName)
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", ErrNoTasks
		}
		return nil, "", fmt.Errorf("读取任务列表失败: %w", err)
	}
	type candidate struct {
		id      string
		created time.Time
	}
	var candidates []candidate
	for _, e := range entries {
		if !e.IsDir() || validateRunID(e.Name()) != nil {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(runsDir, e.Name(), taskFileName))
		if readErr != nil {
			continue
		}
		var t Task
		if json.Unmarshal(data, &t) != nil || t.RunID != e.Name() {
			continue
		}
		created, parseErr := time.Parse(time.RFC3339, t.CreatedAt)
		if parseErr != nil {
			created = time.Time{}
		}
		candidates = append(candidates, candidate{id: e.Name(), created: created})
	}
	if len(candidates) == 0 {
		return nil, "", ErrNoTasks
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].created.Equal(candidates[j].created) {
			return candidates[i].id > candidates[j].id
		}
		return candidates[i].created.After(candidates[j].created)
	})
	return LoadTask(workspace, candidates[0].id)
}
