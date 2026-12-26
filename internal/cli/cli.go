// Package cli wires the wbdk subcommands together.
package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/fubaobei73-tech/workbuddy-delivery-kit/internal/buildinfo"
	"github.com/fubaobei73-tech/workbuddy-delivery-kit/internal/core"
	"github.com/fubaobei73-tech/workbuddy-delivery-kit/internal/installer"
	"github.com/fubaobei73-tech/workbuddy-delivery-kit/internal/mcp"
)

func Run(args []string, in io.Reader, out, errOut io.Writer) int {
	if len(args) == 0 {
		printHelp(out)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		printHelp(out)
		return 0
	case "version", "--version", "-v":
		fmt.Fprintf(out, "wbdk %s (%s/%s)\n", buildinfo.Version, runtime.GOOS, runtime.GOARCH)
		return 0
	case "install":
		return runInstall(args[1:], out, errOut)
	case "doctor":
		return runDoctor(args[1:], out, errOut)
	case "inspect":
		return runInspect(args[1:], out, errOut)
	case "mcp":
		if err := mcp.NewServer(buildinfo.Version).Serve(in, out, errOut); err != nil {
			fmt.Fprintf(errOut, "wbdk mcp: %v\n", err)
			return 1
		}
		return 0
	default:
		fmt.Fprintf(errOut, "未知命令: %s\n\n", args[0])
		printHelp(errOut)
		return 1
	}
}

func printHelp(w io.Writer) {
	fmt.Fprint(w, `wbdk — WorkBuddy Delivery Kit
把 WorkBuddy 的“做完了”变成可检查、可追溯的交付。

用法:
  wbdk install [--home <WorkBuddy配置目录>] [--dry-run]
      把交付 Skill 和 MCP 服务器装入 WorkBuddy。--dry-run 只显示计划，不写文件。
      默认目录: 用户主目录下的 .workbuddy（也可设 WORKBUDDY_CONFIG_DIR）。

  wbdk doctor [--home <目录>] [--json]
      只读体检：检查可执行文件、Skill、mcp.json 是否一致。

  wbdk mcp
      启动本地 MCP stdio 服务器（由 WorkBuddy 调用，不需要手动运行）。

  wbdk inspect <文件或目录>... [--json]
      不启动 WorkBuddy，直接检查交付文件并输出摘要；有 FAIL 时退出码为 1。

  wbdk version | wbdk help

安装后请完全退出并重新打开 WorkBuddy。WBDK 不会删除你的文件，也不会读取你的
账号、对话或凭据；安装只新增自己的文件，并在修改 mcp.json 前先做完整备份。
`)
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func runInstall(args []string, out, errOut io.Writer) int {
	fs := newFlagSet("install")
	home := fs.String("home", "", "WorkBuddy 配置目录（默认 ~/.workbuddy）")
	dryRun := fs.Bool("dry-run", false, "只显示将要新增/修改什么，不写任何文件")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(out, "用法: wbdk install [--home <WorkBuddy配置目录>] [--dry-run]")
			return 0
		}
		fmt.Fprintf(errOut, "install 参数错误: %v\n", err)
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(errOut, "install 不接受多余参数: %s\n", strings.Join(fs.Args(), " "))
		return 1
	}
	plan, err := installer.BuildPlan(installer.Options{
		Home: strings.TrimSpace(*home), Version: buildinfo.Version,
	})
	if err != nil {
		fmt.Fprintf(errOut, "安装未开始: %v\n", err)
		return 1
	}
	if *dryRun {
		fmt.Fprintf(out, "WBDK %s 安装预览（--dry-run，不会写入任何文件）\n", plan.Version)
	} else {
		fmt.Fprintf(out, "WBDK %s 安装\n", plan.Version)
	}
	fmt.Fprintf(out, "WorkBuddy 配置目录: %s\n", plan.Home)
	if len(plan.Changes) == 0 {
		fmt.Fprintln(out, "已安装的内容与当前版本一致，无需改动。")
		fmt.Fprintln(out, "如果 WorkBuddy 里看不到 wbdk，请运行 `wbdk doctor` 并重启 WorkBuddy。")
		return 0
	}
	fmt.Fprintln(out, "计划/已执行的文件变化:")
	for _, c := range plan.Changes {
		fmt.Fprintf(out, "  [%s] %s\n      %s\n", c.Action, c.Path, c.Detail)
	}
	if len(plan.Backups) > 0 {
		fmt.Fprintln(out, "备份文件（不会自动删除）:")
		for _, b := range plan.Backups {
			fmt.Fprintf(out, "  %s\n", b)
		}
	}
	if *dryRun {
		fmt.Fprintln(out, "\n这是预览，没有写入任何文件。确认后运行: wbdk install")
		return 0
	}
	if err := plan.Apply(); err != nil {
		fmt.Fprintf(errOut, "安装中断: %v\n", err)
		fmt.Fprintln(errOut, "已写入的文件会保留，原配置备份（如有）也会保留。请根据上面的路径检查后重试。")
		return 1
	}
	fmt.Fprintln(out, "\nWBDK 已安装。")
	fmt.Fprintln(out, "下一步：")
	fmt.Fprintln(out, "  1. 完全退出 WorkBuddy，再重新打开它（不是只关闭窗口）。")
	fmt.Fprintln(out, "  2. 在 WorkBuddy 的 MCP 服务器/连接器页面确认 wbdk 为绿色，技能列表确认 wbdk-delivery 已启用。")
	fmt.Fprintln(out, "  3. 在新任务里直接说：“用 WBDK 交付流程，把……做成……”。")
	fmt.Fprintln(out, "  4. 可随时运行 `wbdk doctor` 检查安装状态。")
	return 0
}

func runDoctor(args []string, out, errOut io.Writer) int {
	fs := newFlagSet("doctor")
	home := fs.String("home", "", "WorkBuddy 配置目录（默认 ~/.workbuddy）")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(out, "用法: wbdk doctor [--home <目录>] [--json]")
			return 0
		}
		fmt.Fprintf(errOut, "doctor 参数错误: %v\n", err)
		return 1
	}
	report := installer.Diagnose(strings.TrimSpace(*home), buildinfo.Version)
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	} else {
		fmt.Fprintf(out, "WBDK doctor · 配置目录: %s\n", report.Home)
		for _, c := range report.Checks {
			fmt.Fprintf(out, "[%s] %s — %s\n", strings.ToUpper(c.Status), c.Name, c.Detail)
		}
		if report.OK {
			fmt.Fprintln(out, "\n体检通过。若 WorkBuddy 仍看不到 wbdk，请完全退出并重新打开 WorkBuddy。")
		} else {
			fmt.Fprintln(out, "\n体检未通过：请按上面的提示处理，或者重新运行 wbdk install。")
		}
	}
	if report.OK {
		return 0
	}
	return 1
}

func runInspect(args []string, out, errOut io.Writer) int {
	fs := newFlagSet("inspect")
	asJSON := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(out, "用法: wbdk inspect <文件或目录>... [--json]")
			return 0
		}
		fmt.Fprintf(errOut, "inspect 参数错误: %v\n", err)
		return 1
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(errOut, "用法: wbdk inspect <文件或目录>... [--json]")
		return 1
	}
	var paths []string
	for _, arg := range fs.Args() {
		info, err := os.Stat(arg)
		if err != nil {
			fmt.Fprintf(errOut, "无法读取 %s: %v\n", arg, err)
			return 1
		}
		if !info.IsDir() {
			paths = append(paths, arg)
			continue
		}
		walkErr := filepath.WalkDir(arg, func(p string, d iofs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			base := filepath.Base(p)
			if base == ".DS_Store" || base == "Thumbs.db" || base == "desktop.ini" {
				return nil
			}
			paths = append(paths, p)
			return nil
		})
		if walkErr != nil {
			fmt.Fprintf(errOut, "遍历 %s 失败: %v\n", arg, walkErr)
			return 1
		}
	}
	reports := make([]core.FileReport, 0, len(paths))
	hasFail := false
	for _, p := range paths {
		rep := core.InspectFile(p, p)
		reports = append(reports, rep)
		if rep.Status == "fail" {
			hasFail = true
		}
	}
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"files": reports, "ok": !hasFail})
	} else {
		for _, r := range reports {
			fmt.Fprintf(out, "%s  %s  (%s, %d 字节)\n", strings.ToUpper(r.Status), r.Path, r.Format, r.Size)
			for _, f := range r.Findings {
				fmt.Fprintf(out, "  - [%s] %s: %s\n", strings.ToUpper(f.Severity), f.Code, f.Message)
			}
			for k, v := range r.Stats {
				fmt.Fprintf(out, "  · %s=%v\n", k, v)
			}
		}
	}
	if hasFail {
		return 1
	}
	return 0
}
