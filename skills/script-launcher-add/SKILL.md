---
name: script-launcher-add
description: Manage local Script Launcher entries (list, add, update, duplicate, delete, run) using its built-in CLI. Use when the user asks to register, query, update, run, or remove scripts/commands in Script Launcher（添加脚本入口、管理启动命令、查询或运行脚本）.
---

# Manage Script Launcher entries

Use the local terminal on the computer running Script Launcher. The CLI reads and writes that user's local launcher database. A cloud agent without access to that computer cannot call this CLI.

## Find the CLI

- macOS default: `/Applications/Script Launcher.app/Contents/MacOS/scriptlauncher`.
- Windows: use the user's installed `scriptlauncher.exe` or its path on `PATH`. For the GUI EXE, use an execution tool that waits and captures stdout, for example Python `subprocess.run` with an argument list and `capture_output=True`. Pass arguments as separate list elements.
- For a different installation, use its executable path. Run `--help` to confirm supported subcommands. If the executable is missing, report the blocker instead of writing directly to SQLite or using the remote console.

## Available CLI commands

All commands write JSON to stdout (except `run --stream`, which streams raw stdout/stderr and exits with the script's exit code):

- `groups` — list groups (`id`, `name`).
- `list [--group NAME | --group-id ID] [--query TEXT]` — list entries with `groupName`.
- `add --name NAME [--group NAME | --group-id ID] [--cwd DIR] [--icon NAME] [--color COLOR] [--env KEY=VALUE]... [--terminal] [--inline] -- SCRIPT_OR_COMMAND [ARG ...]` — save an entry without running it (remote execution disabled by default; uses `AI 添加` if no group is specified). Use `--inline` when registering a multi-line or piped shell snippet.
- `update --id ID [--name ...] [--group ... | --group-id ...] [--cwd ...] [--icon ...] [--color ...] [--env KEY=VALUE]... [--clear-env] [--terminal=true|false] [--inline=true|false] [-- SCRIPT [ARG ...]]` — update only specified fields of an entry.
- `duplicate --id ID` — duplicate an entry (resets remote permission and click count).
- `delete (--id ID | --name NAME [--group NAME | --group-id ID])` — delete a matching entry (fails if name is ambiguous).
- `run (--id ID | --name NAME [--group NAME | --group-id ID]) [--stream]` — execute an entry synchronously.

## Workflow when adding an entry

1. Resolve the user's script, command, or inline snippet, display name, working directory, and any `--env KEY=VALUE` flags. When a project-relative script depends on the project root, pass `--cwd`.
2. If the user names a group, run `groups` and match its name or ID. Use `--group` or `--group-id`. Omit both to use `AI 添加`.
3. Put all CLI options before `--`, and pass the script/command (or inline snippet with `--inline`) plus arguments after `--`. Leave `--terminal` unset unless a separate terminal window is wanted.
4. Read the exit code and stdout JSON. On `add`, `created: true` confirms a new entry and `created: false` means an identical entry already existed. Report the entry name and `entry.id`.

macOS examples:

```bash
launcher='/Applications/Script Launcher.app/Contents/MacOS/scriptlauncher'
"$launcher" groups
"$launcher" list --group '开发'
"$launcher" add --name '构建项目' --group '开发' --cwd '/path/to/project' --env 'NODE_ENV=production' -- '/path/to/project/build.sh' --release
"$launcher" add --name '查看监听端口' --group '开发' --inline -- 'lsof -iTCP -sTCP:LISTEN | head -n 20'
"$launcher" run --name '构建项目' --group '开发'
```

For isolated testing, set `SCRIPT_LAUNCHER_DATA_DIR` to a temporary directory; omit it for real operations unless the user's app uses a custom data directory.
