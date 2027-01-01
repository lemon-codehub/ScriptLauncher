---
name: script-launcher-add
description: Add an existing script, executable, or recurring command as a local Script Launcher entry using its built-in CLI. Use when the user asks to register, save, or add a task to Script Launcher（添加脚本入口、添加启动命令）.
---

# Add a Script Launcher entry

Use the local terminal on the computer running Script Launcher. The CLI writes to that user's launcher data. A cloud agent without access to that computer cannot add entries through this CLI.

## Find the CLI

- macOS default: `/Applications/Script Launcher.app/Contents/MacOS/scriptlauncher`.
- Windows: use the user's installed `scriptlauncher.exe` or its path on `PATH`. For the GUI EXE, use an execution tool that waits and captures stdout, for example Python `subprocess.run` with an argument list and `capture_output=True`. Pass arguments as separate list elements.
- For a different installation, use its executable path. Run `add --help` to confirm it supports creating entries. If the executable is missing or the installed version lacks `add`, report the blocker instead of writing directly to the database or using the remote console.

## Add the entry

1. Resolve the user's script or command, display name, and any requested working directory or flags. Use the actual path or command from the task. When a project-relative script depends on the project root, pass the root as `--cwd`. CLI resolves relative script and working directory paths from the terminal's current directory. For a bare command, ensure it is resolvable on the CLI process's `PATH`, or use its confirmed absolute path.
2. If the user names a group, run `groups` and match its name or ID. Use either `--group` or `--group-id`. If names are ambiguous, resolve the intended ID before adding. If no group was specified, omit both flags to use the automatically created `AI 添加` group.
3. Run `add --name NAME [--group NAME | --group-id ID] [--cwd DIRECTORY] [--icon NAME] [--terminal] -- SCRIPT_OR_COMMAND [ARG ...]` only when the user asks to add an entry. Put all CLI options before `--`. Put the script path or command and its arguments after `--`, passing each argument separately and quoting shell literals as needed. For compound shell logic, use a script file the user has approved or supplied. Leave `--terminal` unset unless a separate terminal window is wanted.
4. Read the exit code and stdout JSON. On success, `created: true` confirms a new entry. `created: false` means the matching configuration already exists and `entry` is the existing entry. Report the entry name and `entry.id`; mention the group if known. On error, use stderr to identify what needs correction. If a retry is needed, reuse the same configuration to avoid creating a duplicate.

macOS examples (replace the example name, paths, group and arguments with the actual values):

```bash
launcher='/Applications/Script Launcher.app/Contents/MacOS/scriptlauncher'
"$launcher" add --help
"$launcher" groups
"$launcher" add --name '构建项目' --group '开发' --cwd '/path/to/project' -- '/path/to/project/build.sh' --release
"$launcher" add --name '查看状态' -- '/path/to/status.sh' --format json
```

`add` saves the entry for later use. New entries have remote execution disabled. If the desktop app is already open, use its **刷新入口** button to load the addition. For validation or examples, set `SCRIPT_LAUNCHER_DATA_DIR` to an isolated temporary directory; omit the variable override for a real addition unless the user's application uses a custom data directory.
