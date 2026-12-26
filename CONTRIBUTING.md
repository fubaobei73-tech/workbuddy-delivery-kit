# Contributing to WBDK

谢谢愿意一起把 WBDK 做好。它是一个小工具，但目标是对普通 WorkBuddy 用户也可靠，所以改动请尽量**小、清楚、可验证**。

## 开始之前

- 先搜 issue，避免重复；较大的改动请先开 issue 说明场景、失败样例和希望的行为。
- 安全漏洞不要发公开 issue，按 [SECURITY.md](./SECURITY.md) 报告。
- 参与即表示同意以 MIT License 发布你的贡献。

## 设计约束

提交 PR 前请确认没有违背这些底线：

- **本地优先**：核心 `wbdk` 不依赖网络、账号、API Key、遥测或后台常驻服务。
- **不删除用户文件**：不要新增删除/清理/自动回收功能。需要改变自己的配置时先备份；写入目标要明确且最小化。
- **不改别人的东西**：安装器只管理自己的 `mcpServers.wbdk` 条目、自己的技能目录和 `delivery-kit` 目录；冲突要拒绝而不是覆盖。
- **最小权限**：MCP 工具不接受任意 shell 命令，不读取工作区外的输入，不跟随符号链接越界，不做隐藏的网络请求。
- **诚实**：机检只报告它真正验证过的内容；不要把“结构正确”写成“内容正确”。Skill 和 README 不承诺 WBDK 无法保证的结果。
- **跨平台**：Windows、macOS、Linux 的路径、权限、换行和终端编码都要考虑；提交前请至少在当前系统跑完整测试。

## 本地开发

需要 Go 1.23+。核心没有第三方 Go 依赖。

```bash
go test ./...
go vet ./...
go build -o wbdk .
./wbdk inspect internal/core/testdata/valid.docx internal/core/testdata/formula.xlsx
```

检查格式化：

```bash
gofmt -l .
```

有输出就说明还需要运行 `gofmt -w`。Windows 上可以用 Git Bash，或手动运行 `gofmt -w .`。

## 增加一个文件校验器

1. 在 `internal/core` 里实现只读检查函数，返回 `(stats map[string]any, findings []Finding)`；
2. 在 `formatFromPath` 和 `InspectFile` 中接上扩展名；
3. 用 `scripts/gen_test_fixtures.py` 或手工添加一个**很小、可公开**的夹具到 `internal/core/testdata/`；
4. 在 `internal/core/validate_test.go` 加成功、警告、失败用例，并确认检查前后文件字节不变；
5. 说明每条 FAIL/WARN 的依据，避免把正常但少见的情况判成 FAIL；
6. 更新中英文 README 的检查表与 `CHANGELOG.md`。

优先做低误报、可解释的检查。不要为了“看起来严格”把主观问题写成 FAIL。

## 修改 MCP 流程或 Skill

- 工具名、参数和返回文本同时影响模型体验，改动前先在 issue 里描述动机。
- 保持工具数量少、描述清楚；参数错误返回 `isError: true` 和可操作提示，不要崩溃或写 stdout 垃圾。
- 改动 `internal/assets/skills/wbdk-delivery/SKILL.md` 时，确认它仍在讲同一套工具和边界；不要写“检查通过就一定正确”之类的话。
- 在 `internal/mcp/server_test.go` 和 `internal/core/*_test.go` 添回调用例。

## 修改安装器

安装器涉及用户配置，务必加/保持这些测试：

- `--dry-run` / `BuildPlan` 不写任何文件；
- 已有 `mcp.json` 的其他服务器、未知顶层字段和值在合并后保留；
- 修改前备份存在且内容和原文件一致；
- 冲突（同名服务器、同名技能、非法 JSON）导致安装取消且原文件不变；
- 重复安装是 no-op；升级自己的 Skill 先备份；旧二进制保留；
- `wbdk doctor` 能发现指向错误路径的配置。

请尽量在 Windows 和 Unix 上都能通过。不要为了测试清理去改用户真实目录。

## 提交 PR

- 一个 PR 解决一件事；说明背景、用户可见的变化、测试结果和风险。
- UI/输出文案改变时，附上新旧输出示例（请先去掉个人信息和密钥）。
- 如果新增了依赖或外部链接，请说明必要性；核心应保持零第三方 Go 依赖。
- 如果没法在某个系统上测试，请直说，方便维护者复核。

## 发布（维护者）

- `main` 通过全部测试；在 `CHANGELOG.md` 写清版本和日期。
- 为六个目标（Windows/macOS/Linux × amd64/arm64）以 `CGO_ENABLED=0`、`-trimpath` 和注入 `internal/buildinfo.Version` 的 `-ldflags` 构建；Windows 直接上传 `.exe`，其余打包为 `wbdk-<os>-<arch>.tar.gz`（内含 `wbdk`、README、LICENSE），并生成 `checksums.txt`，上传到 GitHub Release。
- 发布前尽量在真实 WorkBuddy 上做一次安装 → 重启 → MCP 连接 → Skill 触发 → `wbdk_check` 的 smoke test，并记录版本。
