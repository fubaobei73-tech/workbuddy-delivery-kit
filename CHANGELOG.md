# Changelog

## v0.1.0 — 首次公开版本（2026-12-26）

### 新增

- 三个 MCP 工具：`wbdk_begin`（任务、验收标准、隔离输出目录、输入哈希）、
  `wbdk_check`（交付文件机检和报告）、`wbdk_resume`（续接任务）。
- 中文交付流程 Skill：`wbdk-delivery`。
- 不自带运行时依赖的单文件 `wbdk` CLI（Windows / macOS / Linux）。
- `wbdk install`：只新增/合并自己的条目；修改 `mcp.json` 前备份；`--dry-run` 预览；
  不删除旧文件，不覆盖非本工具管理的同名文件。
- `wbdk doctor`：只读检查安装一致性。
- `wbdk inspect`：不启动 WorkBuddy 直接检查文件。
- 基础文件检查：非空、SHA-256、编码/格式错误。
- 深度检查：DOCX、PPTX、XLSX（OOXML 结构、空文档/空白页、公式错误、占位内容等）；
  PDF（文件头/结尾）；CSV/JSON/Markdown/HTML/TXT；旧版 Office 签名；常见图片签名。
- Go 单元/集成测试（Office 真实夹具、MCP stdio 流程、安装/升级/冲突/诊断）。

### 已知限制

- 不进行 Office 视觉排版、公式重算、事实核查或引用真实性检查。
- Skill 是给模型的流程说明，不是强制沙箱；模型仍可能不遵守。
- 需要在真实 WorkBuddy 客户端上做安装后 smoke test；确认你的版本提供用户级 Skill 和 MCP 配置。
