# WorkBuddy Delivery Kit

**WBDK** 给 WorkBuddy 加一层“交付纪律”：开始前写验收标准，交付文件只写进独立输出目录，交付前跑机检并留下报告。它不换模型、不抢方向盘，也不要求你配置 API Key。

[源码仓库](https://github.com/fubaobei73-tech/workbuddy-delivery-kit) · [Releases](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases)

> 非官方社区项目，与腾讯、WorkBuddy、CodeBuddy 没有任何关联。
> English: [README.en.md](./README.en.md)

## 为什么做这个

WorkBuddy 能把事做出来，但很多人卡在最后一公里：需求没写清、文件没保存到约定位置、PPT 是空壳、Excel 有 `#DIV/0!`、Markdown 还留着 TODO，最后只收到一句“已完成”。

大量“专家”和技能都在教模型**具体怎么做某件事**。WBDK 只管另一层：**怎么确认它真的做完了**。

```text
你的一句话
   ↓
wbdk_begin   写验收标准 → 建独立输出目录 → 记录输入 SHA-256
   ↓
WorkBuddy    在 output/ 里完成任务（原始输入只读）
   ↓
wbdk_check   跑机检 → 写 check-report.md/json
   ↓
通过？  ── 否 → 按 FAIL 修复后重试
   └── 是 → 逐条确认验收标准 → 带路径和报告交付
```

## 它做什么

- **开始前**：把模糊需求固化成 3–6 条可检查的验收标准，建立 `<workspace>/wbdk-runs/<run_id>/`，给出独立的 `output/`。
- **执行中**：记录输入文件的大小和 SHA-256；可选复制只读副本；明确要求原始输入只读、交付只写 `output/`。
- **交付前**：自动检查常见交付文件的真实结构，生成供模型继续修复的 `check-report.md`。
- **续接**：上下文丢失或长任务中断后，用 `wbdk_resume` 找回目标、验收标准和上次检查结果。
- **最小化打扰**：只提供三个 MCP 工具和一个 Skill，不需要额外 API、账号或后台服务。

WBDK 不能替你变聪明，也不会自动修改 Word/PPT 内容。它负责让问题**可见、可修、可复查**。

## 快速开始

### 1. 确认前提

- 已安装并登录 WorkBuddy 桌面版；
- 用户配置目录存在（通常是 `~/.workbuddy`，Windows 为 `%USERPROFILE%\.workbuddy`）。

发布版是单文件程序，**不需要安装 Node.js、Python 或 Go**。

### 2. 下载

打开本仓库的 **Releases** 页面，按系统选择文件：

| 系统 | 文件 |
|---|---|
| Windows 64 位 | [`wbdk-windows-amd64.exe`](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-windows-amd64.exe) |
| macOS Apple Silicon | [`wbdk-darwin-arm64.tar.gz`](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-darwin-arm64.tar.gz) |
| macOS Intel | [`wbdk-darwin-amd64.tar.gz`](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-darwin-amd64.tar.gz) |
| Linux 64 位 | [`wbdk-linux-amd64.tar.gz`](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-linux-amd64.tar.gz) |
| Linux ARM64 | [`wbdk-linux-arm64.tar.gz`](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-linux-arm64.tar.gz) |
| Windows ARM64 | [`wbdk-windows-arm64.exe`](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-windows-arm64.exe)（WorkBuddy 自身是否支持取决于其版本） |

可用 `checksums.txt` 校验下载文件。二进制目前没有商业代码签名，Windows SmartScreen 或 macOS Gatekeeper 可能提示；请核对来源和校验值后再决定是否运行，也可以直接从源码构建（见“开发”）。

macOS / Linux 的 `.tar.gz` 解压后是一个同名文件夹（里面包含 `wbdk`、README 和 LICENSE）。先进入该文件夹，再执行下面的命令。

### 3. 安装

先预览将要写什么：

```powershell
# Windows PowerShell，在下载目录执行
.\wbdk-windows-amd64.exe install --dry-run
```

也可以直接在 PowerShell 里下载到临时目录并预览：

```powershell
$wbdk = Join-Path $env:TEMP 'wbdk.exe'
Invoke-WebRequest 'https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-windows-amd64.exe' -OutFile $wbdk
& $wbdk install --dry-run
```

```bash
# macOS / Linux，解压后进入 wbdk-darwin-arm64（或对应目录）
./wbdk install --dry-run
```

确认无误后去掉 `--dry-run`：

```powershell
.\wbdk-windows-amd64.exe install
```

```bash
./wbdk install
```

安装后，**完全退出并重新打开 WorkBuddy**（不是只关窗口）。在 WorkBuddy 的 MCP 服务器/连接器页面确认 `wbdk` 已连接，在技能列表中确认 `wbdk-delivery` 已启用。

安装目录不是默认位置时，可传 `--home <WorkBuddy配置目录>`，或设置环境变量 `WORKBUDDY_CONFIG_DIR`。

### 4. 开始使用

新建任务后直接说：

> 用 WBDK 交付流程，把工作区里的 `sales.xlsx` 做成 3 页销售汇报 PPT，并生成一份 Excel 汇总。验收标准：总额和源数据一致；PPT 不超过 3 页；最终文件可正常打开。

之后可以随时检查安装：

```bash
wbdk doctor
```

也可以不启动 WorkBuddy，单独检查文件：

```bash
wbdk inspect report.docx data.xlsx slides.pptx
```

## 安装会改什么

WBDK 的目标是“**只动自己该动的东西**”。安装器在这些位置新增/更新文件：

| 路径（相对 `~/.workbuddy`） | 动作 |
|---|---|
| `mcp.json` | 把 `mcpServers.wbdk` 合并进去；**改之前先完整备份**；保留其他服务器和顶层字段 |
| `skills/wbdk-delivery/SKILL.md` | 新增或更新交付流程 Skill；同名文件不是 WBDK 安装的则拒绝覆盖 |
| `delivery-kit/bin/wbdk-<版本>-<平台>-<哈希>[.exe]` | 复制当前可执行文件；不同版本使用新文件名，**旧版本保留** |
| `delivery-kit/receipt.json` | 记录版本、二进制路径和 Skill 哈希，供 `wbdk doctor` 使用 |
| `delivery-kit/backups/` | 修改 `mcp.json` 或升级自己的 Skill 前的备份 |

它**不修改** `settings.json`、`auth/`、`sessions/`、记忆内容、其他技能/连接器，也不读取账号、会话或模型 API Key 配置。为了合并条目，安装器会读取 `mcp.json`，并在修改前原样备份（里面可能含有其他服务器的凭据，请妥善保管该备份）。`--dry-run` 不写任何文件。重复安装同一版本是 no-op。`mcp.json` 格式无效、`wbdk` 条目被其他程序占用、同名技能不是 WBDK 的，都会**取消安装而不是覆盖**。

WBDK 没有 `uninstall` 命令。若要手动移除：在 WorkBuddy 技能页停用/卸载 `wbdk-delivery`，从 `mcp.json` 的 `mcpServers` 中移除 `wbdk`，再把 `delivery-kit` 目录和你自己的技能目录移到别处或删除。操作前请自行确认路径。

## 自动检查什么

`wbdk_check` 只看文件本身，不调用大模型，也不联网。

| 类型 | 机检内容 |
|---|---|
| 所有文件 | 是否存在、是否为普通文件、是否 0 字节、SHA-256、路径是否越出 `output/`、符号链接保护 |
| DOCX | ZIP/OOXML 有效性、必需部件、段落/标题/表格/图片数、是否有可见内容、明显占位内容（WARN） |
| PPTX | ZIP/OOXML 有效性、幻灯片数、文本量、图片/图表/备注数量、外链数量、空白页（WARN）、占位内容（WARN） |
| XLSX | ZIP/OOXML 有效性、工作表名和数量、行/单元格数；公式数量；错误结果单元格（FAIL）；公式无缓存结果或未重算（WARN）；共享字符串中的占位内容 |
| PDF | `%PDF-` 文件头；末尾 `%%EOF`（缺失为 WARN） |
| CSV | UTF-8、可解析、非空、各行列数与表头一致 |
| JSON | 语法有效、无尾部垃圾内容 |
| Markdown / TXT / HTML | 非空、UTF-8 提示、占位内容（WARN）、未闭合的 Markdown 代码围栏（WARN） |
| 旧版 DOC/XLS/PPT | OLE 文件签名（仅基础检查） |
| PNG/JPEG/GIF/WebP | 基本文件头/尾签名 |
| 其他扩展名 | 只检查存在和非空 |

结果含义：

- **PASS**：没有发现机检问题。
- **WARN**：建议检查，例如“有公式但没有缓存结果”“疑似 TODO”；不直接阻止通过，但最终回复应说明。
- **FAIL**：必须处理，例如交付文件缺失、文件打不开、明显的错误单元格、0 字节文件。

**机检通过不等于验收通过。** 它不验证：事实是否正确、数字的业务含义和跨文件一致性、公式计算是否正确、引用是否真实、Office 版式是否溢出或好看、宏/脚本是否安全、代码是否通过测试。这些仍需 WorkBuddy 和用户逐条确认。

完整报告写到 `wbdk-runs/<run_id>/check-report.md` 和 `check-report.json`；`task.json` 记录验收标准、文件清单和每次检查摘要。

## MCP 工具

| 工具 | 作用 |
|---|---|
| `wbdk_begin` | 开始任务：`workspace`、`goal`、`acceptance` 必填；可传 `constraints`、`deliverables`、`inputs`、`copy_inputs` |
| `wbdk_check` | 机检并写报告：`workspace`、`run_id` 必填；可选传最终 `deliverables` |
| `wbdk_resume` | 打开最近一次任务或指定 `run_id` 的任务 |

工作区的选择有保护：`workspace` 不能是磁盘根目录、用户主目录或其上级、或 `~/.workbuddy`。`inputs` 只接受工作区内的普通文件。每次任务的状态都在：

```text
<workspace>/wbdk-runs/<run_id>/
  task.json              # 结构化任务、输入清单、检查摘要
  task.md                # 人类可读的任务卡
  output/                # 最终交付文件写在这里
  inputs/                # 仅在 copy_inputs=true 时出现（只读副本）
  check-report.md/json   # wbdk_check 生成
```

## 安全边界（请读）

- **WBDK 不是安全沙箱。** Skill 是给模型的指令，不是内核级强制。WorkBuddy 仍可用自己的工具读写文件；模型也可能不遵守流程。MCP 的三个工具本身只做受控读取和新增，不能阻止 WorkBuddy 自身的其他工具。
- **WBDK 不删除用户文件。** 程序不提供删除工具；原始输入只做哈希或复制，不写入；交付文件只读检查。更新 `mcp.json` 前会备份；升级技能前也会备份。它不会自动清理 `wbdk-runs/` 或旧版本二进制，这些需要用户手动管理。
- **零网络、零遥测。** `wbdk` 二进制不发起网络请求，不读取 `auth/`、会话或模型 API Key 配置，不收集使用数据。任务目标、验收标准和输出摘要只存在本机；WorkBuddy 在对话中如何使用这些文字，由 WorkBuddy 自身决定。
- **安装器拒绝冲突。** `mcp.json` 的 `wbdk` 条目或技能目录若已被不是 WBDK 安装的内容占用，会取消安装并保留原文件。可以用 `wbdk install --dry-run` 先看计划。
- 需要额外的防删/危险命令拦截时，WBDK 不能替代 [WorkBuddy Safe Guard](https://github.com/kiwiYHuang/workbuddy-safe-guard) 之类的工具，也不能替代你自己的备份。

更完整的安全说明见 [SECURITY.md](./SECURITY.md)。

## 与已有项目的关系

WBDK 不试图做“大而全的全家桶”，可以和现有社区项目一起用：

- [WorkBuddy Safe Guard](https://github.com/kiwiYHuang/workbuddy-safe-guard)：用 pre-tool hook 拦截危险操作、改前备份。WBDK 不修改 `settings.json` 或 hooks，因此通常可并存。
- [WorkBuddy Quality Kit](https://github.com/3748019-gif/workbuddy-quality-kit)：深入 Office/PPT 的内容质量技能。WBDK 关心通用的“验收—机检—报告”闭环，不替代其内容规则。
- [workbuddy-bridge](https://github.com/ttgg20200101-claw/workbuddy-bridge)：让另一个 AI 当监工、通过 CLI 派活给 WorkBuddy。WBDK 则直接运行在 WorkBuddy 内，不需要第二个 AI 客户端。

社区项目变化很快；以上只说明定位差异，不代表已做联合兼容测试。

## 开发

需要 Go 1.23 或更高版本。核心程序零第三方依赖。

```bash
go test ./...
go vet ./...
go build -o wbdk .
./wbdk inspect internal/core/testdata/valid.docx
```

`internal/core/testdata` 里的小型真实夹具由 `scripts/gen_test_fixtures.py` 生成（仅重建夹具时需要 Python 的 `python-docx`、`python-pptx`、`openpyxl`、`pypdf`、`Pillow`）。

目录：

```text
main.go
internal/cli/        命令行入口
internal/mcp/        MCP stdio 服务器与工具定义
internal/core/       任务、检查、报告、路径保护
internal/installer/  安装计划、备份、合并 mcp.json、doctor
internal/assets/     内嵌 Skill
scripts/             测试夹具生成脚本
.github/             issue 模板、PR 模板、Dependabot 配置
```

参与贡献见 [CONTRIBUTING.md](./CONTRIBUTING.md)。设计/兼容性建议请先开 issue 讨论。安全漏洞请按 [SECURITY.md](./SECURITY.md) 私下报告。

## 当前状态与路线

v0.1.0 是面向真实使用的最小版本，优先做**可验证、可回退、可维护**：

- 已实现：跨平台单文件 CLI、三个 MCP 工具、安装/诊断、常见交付文件机检、单元和端到端测试。
- 正在/需要用真实 WorkBuddy 版本补的验证：安装后的 MCP 握手与 Skill 自动触发回归。
- 下一步候选：更多交付类型的校验器、真实客户端回归脚本、可选的完成前门禁（需防止循环）、Office 渲染预览（可选依赖 LibreOffice）。

发现问题或有想支持的格式，欢迎提 issue；请附 WorkBuddy 版本、系统、你想要的验收场景（不要上传敏感文件内容）。

## 许可证与声明

- 代码采用 [MIT License](./LICENSE)。
- “WorkBuddy”“CodeBuddy”“腾讯”等名称归其权利人所有；本项目不是腾讯官方产品，也未获其背书。
- WBDK 按“现状”提供，不保证模型输出、第三方软件或任何具体任务结果；重要文件请自行备份并保留人工复核。
