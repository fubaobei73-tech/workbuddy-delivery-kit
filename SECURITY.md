# Security Policy

WBDK is a local tool that reads user files and edits a small part of the user's WorkBuddy configuration. We take that seriously. Thanks for reporting problems responsibly.

## Supported versions

Security fixes target the latest released `0.1.x` version. Older builds may not receive fixes.

## Reporting a vulnerability

Please use GitHub's private vulnerability reporting for this repository (**Security → Report a vulnerability**). Do not open a public issue with exploit details or real user data.

Include, if possible:

- affected WBDK version, OS, and WorkBuddy version;
- the exact command/tool call;
- a minimal reproduction using synthetic files;
- impact and any suggested mitigation.

Please remove credentials, personal data, and proprietary documents. We will acknowledge the report and coordinate disclosure as time permits; this is a volunteer project, so no fixed response SLA is promised.

## Threat model and intended controls

### What WBDK is

- A single Go binary distributed via GitHub Releases.
- A stdio MCP server with three tools: begin a task, check deliverables, resume a task.
- An installer that copies its binary into `~/.workbuddy/delivery-kit/bin/`, installs its own Skill file, and merges `mcpServers.wbdk` into `~/.workbuddy/mcp.json`.

### Controls in v0.1.0

- No network requests, telemetry, external SDKs, or background service in the `wbdk` binary.
- No arbitrary command execution or delete tool exposed to the model.
- Inputs passed to `wbdk_begin` must resolve to regular files inside the chosen workspace. Originals are hashed and, optionally, copied; they are not edited.
- Outputs are inspected read-only. Paths must stay under the task's `output/`; absolute paths, `..` traversal, symlink deliverables, and symlinked parents escaping `output/` are rejected.
- The workspace cannot be a volume root, the user's home directory (or an ancestor), or `~/.workbuddy`.
- A new run directory is created exclusively. State files and reports are written only inside it.
- The installer refuses to overwrite unrelated files. `mcp.json` is fully backed up before a merge; its old contents are preserved if writing fails.
- Existing servers and unknown top-level keys in `mcp.json` are preserved. JSON is parsed with number preservation.
- Config backups may contain credentials belonging to other MCP servers and are created with owner-only permissions where the OS supports it (on Windows, the user profile ACL applies).

### Out of scope / not guaranteed

- **The Skill is not a sandbox.** WorkBuddy's own file, shell, browser, or other tools can still act outside the WBDK flow. A model can ignore the Skill. Use dedicated guard tools and backups if you need enforcement.
- WBDK does not protect against a malicious local process running as the same user, a compromised WorkBuddy installation/model output, or a tampered release binary. Download from the official repository, verify `checksums.txt`, or build from source.
- The installer trusts files inside the user's own profile (`~/.workbuddy`) to the extent that it reads `mcp.json` and checks conflicts. It is not a defense against another program that can already modify your profile.
- It does not scan documents for malware, macros, prompt injection, or sensitive-data leakage; it does not fact-check citations or content.
- Files under `wbdk-runs/`, task metadata, check reports, and installation receipts are stored in plaintext on local disk. Backups of `mcp.json` may include secrets. Do not commit or share these directories.
- No code signing currently. Check source and checksums before running downloads; build from source if that is a concern.
- Releases depend on GitHub and the Go toolchain supply chains. Verify released checksums and, if needed, build from source.

## Safe defaults for users

- Preview installs with `wbdk install --dry-run`.
- Keep independent backups of important files.
- Review the Skill and `mcp.json` diff if you have strict security requirements.
- Don't share `~/.workbuddy/delivery-kit/backups/` or task reports containing private paths/content in public issues.
