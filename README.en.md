# WorkBuddy Delivery Kit

**WBDK** adds a delivery discipline to WorkBuddy: write acceptance criteria first, write deliverables to an isolated output folder, and run deterministic checks with a written report before claiming completion. It does not replace your model, take over the agent loop, or require an API key.

[Repository](https://github.com/fubaobei73-tech/workbuddy-delivery-kit) · [Releases](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases)

> Unofficial community project. Not affiliated with Tencent, WorkBuddy, or CodeBuddy.
> 中文: [README.md](./README.md)

## Why

WorkBuddy can do a lot, but the last mile is often weak: vague requirements, files saved in the wrong place, empty slides, `#DIV/0!` in a spreadsheet, leftover TODOs, and a confident "done" with no evidence.

Most experts and skills teach the model **how to do a specific job**. WBDK handles another layer: **how to verify that the job was actually delivered**.

```text
Your request
   ↓
wbdk_begin   acceptance criteria → isolated output folder → input SHA-256 manifest
   ↓
WorkBuddy    do the work in output/ (inputs stay read-only)
   ↓
wbdk_check   run deterministic checks → write check-report.md/json
   ↓
Passed?  ── no → fix FAILs and run the check again
   └── yes → confirm each acceptance criterion → deliver paths + report
```

## What it does

- **Before work:** turn the request into a compact set of checkable acceptance criteria and create `<workspace>/wbdk-runs/<run_id>/` with a separate `output/`.
- **During work:** record the size and SHA-256 of inputs; optionally copy read-only copies; keep original inputs untouched.
- **Before delivery:** inspect common deliverable formats structurally and write `check-report.md` with concrete issues to fix.
- **Resume:** recover the goal, acceptance criteria, folders, and last check after a long task loses context.
- **Stay small:** three MCP tools + one Skill. No daemon, extra account, or network service.

WBDK does not make the model smarter and does not rewrite your Office files. It makes delivery problems **visible, fixable, and reviewable**.

## Quick start

### Prerequisites

- WorkBuddy desktop installed and signed in.
- The user configuration folder exists: normally `~/.workbuddy` (`%USERPROFILE%\.workbuddy` on Windows).

Release binaries are single files. **Node.js, Python, and Go are not required.**

### 1. Download

Open this repository's **Releases** page and choose:

| Platform | Asset |
|---|---|
| Windows x64 | [`wbdk-windows-amd64.exe`](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-windows-amd64.exe) |
| macOS Apple Silicon | [`wbdk-darwin-arm64.tar.gz`](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-darwin-arm64.tar.gz) |
| macOS Intel | [`wbdk-darwin-amd64.tar.gz`](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-darwin-amd64.tar.gz) |
| Linux x64 | [`wbdk-linux-amd64.tar.gz`](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-linux-amd64.tar.gz) |
| Linux ARM64 | [`wbdk-linux-arm64.tar.gz`](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-linux-arm64.tar.gz) |
| Windows ARM64 | [`wbdk-windows-arm64.exe`](https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-windows-arm64.exe) (WorkBuddy itself may not support this platform yet) |

Verify against `checksums.txt` if you want. The binaries are currently not commercially code-signed, so Windows SmartScreen or macOS Gatekeeper may warn you. Check the source and checksum before running, or build from source (see Development).

The macOS/Linux `.tar.gz` extracts to a folder of the same name containing `wbdk`, the READMEs, and LICENSE. Enter that folder before running the commands below.

### 2. Install

Preview first:

```powershell
# Windows PowerShell, from the download folder
.\wbdk-windows-amd64.exe install --dry-run
```

Or download to a temporary folder and preview directly from PowerShell:

```powershell
$wbdk = Join-Path $env:TEMP 'wbdk.exe'
Invoke-WebRequest 'https://github.com/fubaobei73-tech/workbuddy-delivery-kit/releases/latest/download/wbdk-windows-amd64.exe' -OutFile $wbdk
& $wbdk install --dry-run
```

```bash
# macOS / Linux, after extracting and entering wbdk-darwin-arm64 (or your target folder)
./wbdk install --dry-run
```

Then run the same command without `--dry-run`:

```powershell
.\wbdk-windows-amd64.exe install
```

```bash
./wbdk install
```

**Fully quit and reopen WorkBuddy** (not just close the window). Confirm `wbdk` is connected in the MCP servers/connectors page and `wbdk-delivery` is enabled in Skills.

If your WorkBuddy profile lives elsewhere, pass `--home <workbuddy-config-dir>` or set `WORKBUDDY_CONFIG_DIR`.

### 3. Use it

In a new task, say:

> Use the WBDK delivery workflow. Turn `sales.xlsx` in the workspace into a 3-slide sales review deck and an Excel summary. Acceptance: totals match the source; no more than 3 slides; both files open correctly.

Check the installation at any time:

```bash
wbdk doctor
```

Inspect files without starting WorkBuddy:

```bash
wbdk inspect report.docx data.xlsx slides.pptx
```

## What installation changes

WBDK only adds or updates its own files:

| Path under `~/.workbuddy` | Action |
|---|---|
| `mcp.json` | Merge `mcpServers.wbdk`; **full backup before any change**; preserve other servers and top-level keys |
| `skills/wbdk-delivery/SKILL.md` | Add/update the delivery Skill; refuse to overwrite an unrelated file with the same name |
| `delivery-kit/bin/wbdk-<version>-<os>-<arch>-<hash>[.exe]` | Copy the current binary; each new build gets a new filename; **old binaries are kept** |
| `delivery-kit/receipt.json` | Installed version, binary path, and Skill hash for `wbdk doctor` |
| `delivery-kit/backups/` | Backup made before changing `mcp.json` or upgrading WBDK's own Skill |

It does **not** modify `settings.json`, `auth/`, `sessions/`, memory, other skills/connectors, or your documents. `--dry-run` writes nothing. Installing the same build again is a no-op. Invalid `mcp.json`, a conflicting `mcpServers.wbdk` entry, or an unrelated file at the Skill path cancels the install instead of overwriting it.

There is no `uninstall` command in v0.1.0. To remove manually: disable/remove `wbdk-delivery` in WorkBuddy, remove the `wbdk` key from `mcpServers`, then move or delete the `delivery-kit` folder and the Skill folder after confirming their paths.

## What gets checked

`wbdk_check` is deterministic, local, and makes no model or network calls.

| Type | Checks |
|---|---|
| Every file | Existence, regular file, zero-byte, SHA-256, path escaping `output/`, symlink protection |
| DOCX | ZIP/OOXML validity, required parts, paragraphs/headings/tables/images, visible content, placeholder text (WARN) |
| PPTX | ZIP/OOXML validity, slide count, text volume, media/chart/note counts, external links, blank slides (WARN), placeholders (WARN) |
| XLSX | ZIP/OOXML validity, sheet names/count, rows/cells, formula count, error result cells (FAIL), formulas without cached values / not recalculated (WARN), placeholders in shared strings |
| PDF | `%PDF-` header; trailing `%%EOF` (WARN if missing) |
| CSV | UTF-8, parseable, non-empty, row width consistent with header |
| JSON | Valid syntax, no trailing garbage |
| Markdown / TXT / HTML | Non-empty, UTF-8 warning, placeholders (WARN), unclosed Markdown code fence (WARN) |
| Legacy DOC/XLS/PPT | OLE signature only |
| PNG/JPEG/GIF/WebP | Basic header/footer signature |
| Other extensions | Non-empty only |

- **PASS:** no machine-detectable issue.
- **WARN:** review or explain; e.g. formulas without cached values, possible TODO text. Does not block by itself.
- **FAIL:** must be addressed; e.g. missing deliverable, unreadable file, obvious error cell, zero-byte file.

**A passing machine check is not acceptance.** WBDK cannot judge factual correctness, business meaning or cross-file consistency of numbers, formula calculation results, whether citations are real, visual overflow/layout, macro safety, or whether code tests pass. WorkBuddy and the user still have to confirm the acceptance criteria.

Reports live at `wbdk-runs/<run_id>/check-report.md` and `.json`. `task.json` stores acceptance criteria, the file manifest, and a summary of the latest check.

## MCP tools

| Tool | Purpose |
|---|---|
| `wbdk_begin` | Start: required `workspace`, `goal`, `acceptance`; optional `constraints`, `deliverables`, `inputs`, `copy_inputs` |
| `wbdk_check` | Inspect and write the report: required `workspace`, `run_id`; optional final `deliverables` |
| `wbdk_resume` | Open the latest task or a task by `run_id` |

`workspace` cannot be a disk root, the user's home directory (or an ancestor), or `~/.workbuddy`. `inputs` accepts only regular files inside the workspace. Task state:

```text
<workspace>/wbdk-runs/<run_id>/
  task.json              # structured task, input manifest, check summary
  task.md                # human-readable task card
  output/                # final deliverables go here
  inputs/                # only with copy_inputs=true (read-only copies)
  check-report.md/json   # written by wbdk_check
```

## Security boundaries (read this)

- **WBDK is not a sandbox.** A Skill is guidance to the model, not kernel enforcement. WorkBuddy can still use its own tools, and a model may ignore the workflow. WBDK's three MCP tools perform only constrained reads and new writes; they cannot stop WorkBuddy's other tools.
- **WBDK does not delete user files.** No delete tool is exposed; inputs are hashed or copied, never written to; deliverables are opened read-only for checks. `mcp.json` and WBDK's own Skill are backed up before replacement. Old run folders and versioned binaries are never cleaned up automatically.
- **No network, no telemetry.** The `wbdk` binary makes no network requests and does not read `auth/`, sessions, or model API keys. It reads `mcp.json` only to merge its own entry. Goals, criteria, hashes, and reports stay local; what WorkBuddy does with text in a conversation is governed by WorkBuddy itself.
- **Install refuses conflicts.** If `mcpServers.wbdk` or the Skill path is already occupied by something WBDK does not recognize as its own, install stops and leaves it alone. Use `wbdk install --dry-run` to preview.
- For command blocking and pre-edit backups, use a dedicated tool such as [WorkBuddy Safe Guard](https://github.com/kiwiYHuang/workbuddy-safe-guard). WBDK is not a replacement for backups or a security product.

See [SECURITY.md](./SECURITY.md) for the threat model.

## Relationship to other community projects

- [WorkBuddy Safe Guard](https://github.com/kiwiYHuang/workbuddy-safe-guard): hook-based blocking and pre-edit backups. WBDK does not change `settings.json` or hooks, so they should normally coexist.
- [WorkBuddy Quality Kit](https://github.com/3748019-gif/workbuddy-quality-kit): deep Office/PPT content quality skills. WBDK is the generic acceptance → check → report layer and does not replace its rules.
- [workbuddy-bridge](https://github.com/ttgg20200101-claw/workbuddy-bridge): an external AI supervisor dispatching tasks through WorkBuddy's CLI. WBDK runs inside WorkBuddy and needs no second AI client.

These projects evolve quickly. The notes describe positioning, not a claim of joint compatibility testing.

## Development

Go 1.23+ is required. The core has zero third-party dependencies.

```bash
go test ./...
go vet ./...
go build -o wbdk .
./wbdk inspect internal/core/testdata/valid.docx
```

`internal/core/testdata` contains small realistic fixtures generated by `scripts/gen_test_fixtures.py` (only needed to rebuild fixtures; it uses Python packages `python-docx`, `python-pptx`, `openpyxl`, `pypdf`, `Pillow`).

```text
main.go
internal/cli/        CLI entry point
internal/mcp/        MCP stdio server and tool definitions
internal/core/       tasks, checks, reports, path protections
internal/installer/  install planning, backups, mcp.json merge, doctor
internal/assets/     embedded Skill
scripts/             fixture generator
.github/             issue templates, PR template, Dependabot config
```

See [CONTRIBUTING.md](./CONTRIBUTING.md). For vulnerabilities, follow [SECURITY.md](./SECURITY.md) instead of opening a public issue.

## Status and roadmap

v0.1.0 is a small real-world MVP focused on being verifiable, reversible, and maintainable:

- Implemented: cross-platform single-file CLI, three MCP tools, install/doctor, common deliverable checks, unit and end-to-end tests.
- Still needs regression runs against real WorkBuddy clients: post-install MCP handshake and Skill auto-triggering.
- Next candidates: more validators, real-client smoke scripts, an optional completion gate (with loop protection), optional Office rendering preview (LibreOffice).

## License and disclaimer

- Code: [MIT License](./LICENSE).
- "WorkBuddy", "CodeBuddy", "Tencent" and related names belong to their respective owners. This is an unofficial project and is not endorsed by Tencent.
- Provided “as is”, without warranty of any kind. Back up important files and keep a human in the loop.
