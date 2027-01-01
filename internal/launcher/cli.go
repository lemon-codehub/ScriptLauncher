package launcher

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const cliHelp = `Script Launcher — 本地入口管理与自动化 CLI

用法：
  scriptlauncher --help
  scriptlauncher groups
  scriptlauncher list [--group 分组名 | --group-id ID] [--query 关键词]
  scriptlauncher add --name 名称 [--group 分组名 | --group-id ID] [--cwd 目录] [--icon 图标] [--color 颜色] [--env KEY=VALUE]... [--shortcut 快捷键] [--terminal] [--inline] -- 脚本路径或命令 [参数...]
  scriptlauncher add --name 名称 [--group 分组名 | --group-id ID] [--icon 图标] [--color 颜色] [--shortcut 快捷键] --workflow [--workflow-mode sequential|parallel] [--continue-on-error] --step 入口ID [--step 入口ID...]
  scriptlauncher update --id ID [--name 名称] [--group 分组名 | --group-id ID] [--cwd 目录] [--icon 图标] [--color 颜色] [--env KEY=VALUE]... [--clear-env] [--shortcut 快捷键] [--clear-shortcut] [--terminal=true|false] [--inline=true|false] [-- 脚本路径或命令 [参数...]]
  scriptlauncher duplicate --id ID
  scriptlauncher delete (--id ID | --name 名称 [--group 分组名 | --group-id ID])
  scriptlauncher run (--id ID | --name 名称 [--group 分组名 | --group-id ID]) [--stream]

除 run --stream 外，所有命令均将 JSON 写入标准输出。
add 默认使用「AI 添加」分组；保存配置且不会自动运行脚本，新增入口默认关闭远程执行。
`

type stringSliceFlag []string

func (f *stringSliceFlag) String() string { return strings.Join(*f, "\n") }
func (f *stringSliceFlag) Set(value string) error {
	*f = append(*f, value)
	return nil
}

func RunCLI(args []string, stdout, stderr io.Writer, open func() (*LauncherService, error)) int {
	if len(args) == 0 || isCLIHelp(args[0]) || (len(args) == 2 && isCLIHelp(args[1]) && isCLISubcommand(args[0])) {
		fmt.Fprint(stdout, cliHelp)
		return 0
	}

	var runAction func(*LauncherService) (any, int, error)
	switch args[0] {
	case "groups":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "groups 不接受参数")
			return 2
		}
		runAction = func(service *LauncherService) (any, int, error) {
			groups, err := service.cliGroups()
			return groups, 0, err
		}
	case "list":
		groupName, groupID, query, err := parseCLIList(args[1:])
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		runAction = func(service *LauncherService) (any, int, error) {
			items, err := service.cliListEntries(groupName, groupID, query)
			return items, 0, err
		}
	case "add":
		input, group, err := parseCLIEntry(args[1:])
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		runAction = func(service *LauncherService) (any, int, error) {
			if input.GroupID == 0 {
				id, err := service.cliGroupID(group, true)
				if err != nil {
					return nil, 1, err
				}
				input.GroupID = id
			}
			entry, created, err := service.createEntry(input, true)
			if err != nil {
				return nil, 1, err
			}
			return struct {
				Created bool  `json:"created"`
				Entry   Entry `json:"entry"`
			}{created, entry}, 0, nil
		}
	case "update":
		opts, err := parseCLIUpdate(args[1:])
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		runAction = func(service *LauncherService) (any, int, error) {
			entry, err := service.cliUpdateEntry(opts)
			return entry, 0, err
		}
	case "duplicate":
		id, err := parseCLIIDOnly("duplicate", args[1:])
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		runAction = func(service *LauncherService) (any, int, error) {
			entry, err := service.DuplicateEntry(id)
			return entry, 0, err
		}
	case "delete":
		selector, err := parseCLISelector("delete", args[1:], false)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		runAction = func(service *LauncherService) (any, int, error) {
			entry, err := service.cliResolveEntry(selector)
			if err != nil {
				return nil, 1, err
			}
			if err := service.DeleteEntry(entry.ID); err != nil {
				return nil, 1, err
			}
			return struct {
				Deleted bool   `json:"deleted"`
				ID      int64  `json:"id"`
				Name    string `json:"name"`
			}{true, entry.ID, entry.Name}, 0, nil
		}
	case "run":
		selector, err := parseCLISelector("run", args[1:], true)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		runAction = func(service *LauncherService) (any, int, error) {
			entry, err := service.cliResolveEntry(selector)
			if err != nil {
				return nil, 1, err
			}
			if selector.stream {
				service.OnExecution(func(event ExecutionEvent) {
					if event.Kind != "output" {
						return
					}
					if event.Stream == "stderr" {
						_, _ = io.WriteString(stderr, event.Text)
					} else {
						_, _ = io.WriteString(stdout, event.Text)
					}
				})
				result := service.ExecuteEntry(entry.ID)
				if result.Status == "success" {
					return nil, 0, nil
				}
				if result.Error != "" && result.Output == "" {
					fmt.Fprintln(stderr, result.Error)
				}
				if result.ExitCode > 0 {
					return nil, result.ExitCode, nil
				}
				return nil, 1, nil
			}
			result := service.ExecuteEntry(entry.ID)
			code := 0
			if result.Status != "success" {
				code = 1
			}
			return result, code, nil
		}
	default:
		fmt.Fprintln(stderr, "未知命令，请使用 --help 查看用法")
		return 2
	}

	service, err := open()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer service.Close()

	result, exitCode, err := runAction(service)
	if err != nil {
		fmt.Fprintln(stderr, err)
		if exitCode != 0 {
			return exitCode
		}
		return 1
	}
	if result != nil {
		if err := json.NewEncoder(stdout).Encode(result); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	return exitCode
}

func isCLIHelp(arg string) bool {
	return arg == "--help" || arg == "-h" || arg == "help"
}

func isCLISubcommand(arg string) bool {
	switch arg {
	case "groups", "list", "add", "update", "duplicate", "delete", "run":
		return true
	default:
		return false
	}
}

func parseCLIList(args []string) (string, int64, string, error) {
	var group string
	var groupID int64
	var query string
	flags := flag.NewFlagSet("list", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&group, "group", "", "按分组名称筛选")
	flags.Int64Var(&groupID, "group-id", 0, "按分组 ID 筛选")
	flags.StringVar(&query, "query", "", "按名称、脚本或参数关键词筛选")
	if err := flags.Parse(args); err != nil {
		return "", 0, "", err
	}
	if flags.NArg() > 0 {
		return "", 0, "", errors.New("list 不接受位置参数，请使用 --group、--group-id 或 --query")
	}
	groupIDProvided := false
	flags.Visit(func(option *flag.Flag) { groupIDProvided = groupIDProvided || option.Name == "group-id" })
	group = strings.TrimSpace(group)
	if groupIDProvided && (groupID <= 0 || group != "") {
		return "", 0, "", errors.New("请只选择一个分组筛选条件，分组 ID 必须为正数")
	}
	return group, groupID, strings.TrimSpace(query), nil
}

func parseCLIEntry(args []string) (EntryInput, string, error) {
	var input EntryInput
	var group string
	var envList stringSliceFlag
	var stepIDs stringSliceFlag
	var isWorkflow bool
	var continueOnError bool
	flags := flag.NewFlagSet("add", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&input.Name, "name", "", "入口名称")
	flags.StringVar(&group, "group", "", "已有分组名称")
	flags.Int64Var(&input.GroupID, "group-id", 0, "已有分组 ID")
	flags.StringVar(&input.WorkingDirectory, "cwd", "", "工作目录")
	flags.StringVar(&input.Icon, "icon", "", "入口图标")
	flags.StringVar(&input.Color, "color", "", "卡片颜色")
	flags.StringVar(&input.Shortcut, "shortcut", "", "全局快捷键")
	flags.BoolVar(&input.ShowTerminal, "terminal", false, "在系统终端运行")
	flags.BoolVar(&input.InlineScript, "inline", false, "内联脚本片段")
	flags.BoolVar(&isWorkflow, "workflow", false, "创建组合工作流")
	flags.StringVar(&input.WorkflowMode, "workflow-mode", WorkflowModeSequential, "工作流执行模式：sequential 或 parallel")
	flags.BoolVar(&continueOnError, "continue-on-error", false, "工作流步骤失败时继续执行后续步骤")
	flags.Var(&stepIDs, "step", "工作流步骤入口 ID（可重复指定）")
	flags.Var(&envList, "env", "环境变量（KEY=VALUE，可重复指定）")
	if err := flags.Parse(args); err != nil {
		return input, "", err
	}
	input.Name, group = strings.TrimSpace(input.Name), strings.TrimSpace(group)
	if input.Name == "" {
		return input, "", errors.New("请提供 --name，使用 add --help 查看用法")
	}
	groupIDProvided := false
	flags.Visit(func(option *flag.Flag) { groupIDProvided = groupIDProvided || option.Name == "group-id" })
	if groupIDProvided && (input.GroupID <= 0 || group != "") {
		return input, "", errors.New("请只选择一个分组，分组 ID 必须为正数")
	}

	if isWorkflow {
		input.EntryKind = EntryKindWorkflow
		if input.Icon == "" {
			input.Icon = "Workflow"
		}
		if len(stepIDs) == 0 {
			return input, "", errors.New("组合工作流请至少通过 --step 指定一个入口 ID")
		}
		for _, rawID := range stepIDs {
			stepID, err := strconv.ParseInt(strings.TrimSpace(rawID), 10, 64)
			if err != nil || stepID <= 0 {
				return input, "", fmt.Errorf("无效的工作流步骤 ID：%s", rawID)
			}
			input.WorkflowSteps = append(input.WorkflowSteps, WorkflowStep{
				EntryID:         stepID,
				ContinueOnError: continueOnError,
			})
		}
		return input, group, nil
	}

	input.EntryKind = EntryKindCommand
	if input.Icon == "" {
		input.Icon = "Terminal"
	}
	if flags.NArg() == 0 || strings.TrimSpace(flags.Arg(0)) == "" {
		return input, "", errors.New("请提供 --name 和脚本路径或命令，使用 add --help 查看用法")
	}
	if len(envList) > 0 {
		normalized, err := NormalizeEnvVars(strings.Join(envList, "\n"))
		if err != nil {
			return input, "", err
		}
		input.EnvVars = normalized
	}
	var err error
	if input.InlineScript {
		input.ScriptPath = strings.TrimSpace(strings.ReplaceAll(flags.Arg(0), "\r\n", "\n"))
	} else {
		input.ScriptPath, err = cliScriptPath(flags.Arg(0))
		if err != nil {
			return input, "", err
		}
	}
	if cwd := strings.TrimSpace(input.WorkingDirectory); cwd != "" {
		input.WorkingDirectory, err = cliWorkingDir(cwd)
		if err != nil {
			return input, "", err
		}
	}
	input.Arguments = shellJoin(flags.Args()[1:])
	return input, group, nil
}

type cliUpdateOptions struct {
	id            int64
	set           map[string]bool
	name          string
	group         string
	groupID       int64
	cwd           string
	icon          string
	color         string
	shortcut      string
	clearShortcut bool
	envList       stringSliceFlag
	clearEnv      bool
	showTerminal  bool
	inlineScript  bool
	commandArgs   []string
}

func parseCLIUpdate(args []string) (cliUpdateOptions, error) {
	opts := cliUpdateOptions{set: map[string]bool{}}
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Int64Var(&opts.id, "id", 0, "入口 ID")
	flags.StringVar(&opts.name, "name", "", "入口名称")
	flags.StringVar(&opts.group, "group", "", "已有分组名称")
	flags.Int64Var(&opts.groupID, "group-id", 0, "已有分组 ID")
	flags.StringVar(&opts.cwd, "cwd", "", "工作目录")
	flags.StringVar(&opts.icon, "icon", "", "入口图标")
	flags.StringVar(&opts.color, "color", "", "卡片颜色")
	flags.StringVar(&opts.shortcut, "shortcut", "", "全局快捷键")
	flags.BoolVar(&opts.clearShortcut, "clear-shortcut", false, "清空全局快捷键")
	flags.Var(&opts.envList, "env", "环境变量（KEY=VALUE，可重复指定，覆盖已有配置）")
	flags.BoolVar(&opts.clearEnv, "clear-env", false, "清空环境变量")
	flags.BoolVar(&opts.showTerminal, "terminal", false, "在系统终端运行")
	flags.BoolVar(&opts.inlineScript, "inline", false, "内联脚本片段")
	if err := flags.Parse(args); err != nil {
		return opts, err
	}
	flags.Visit(func(option *flag.Flag) { opts.set[option.Name] = true })
	if opts.id <= 0 {
		return opts, errors.New("请提供有效的 --id")
	}
	if opts.set["group"] && opts.set["group-id"] {
		return opts, errors.New("请只指定 --group 或 --group-id 之一")
	}
	if opts.set["group-id"] && opts.groupID <= 0 {
		return opts, errors.New("分组 ID 必须为正数")
	}
	if opts.clearEnv && opts.set["env"] {
		return opts, errors.New("--env 与 --clear-env 不能同时使用")
	}
	if opts.clearShortcut && opts.set["shortcut"] {
		return opts, errors.New("--shortcut 与 --clear-shortcut 不能同时使用")
	}
	opts.commandArgs = flags.Args()
	return opts, nil
}

func parseCLIIDOnly(cmd string, args []string) (int64, error) {
	var id int64
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Int64Var(&id, "id", 0, "入口 ID")
	if err := flags.Parse(args); err != nil {
		return 0, err
	}
	if flags.NArg() > 0 || id <= 0 {
		return 0, fmt.Errorf("%s 需要有效的 --id 参数", cmd)
	}
	return id, nil
}

type cliEntrySelector struct {
	id      int64
	name    string
	group   string
	groupID int64
	stream  bool
}

func parseCLISelector(cmd string, args []string, allowStream bool) (cliEntrySelector, error) {
	var sel cliEntrySelector
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Int64Var(&sel.id, "id", 0, "入口 ID")
	flags.StringVar(&sel.name, "name", "", "入口名称")
	flags.StringVar(&sel.group, "group", "", "分组名称")
	flags.Int64Var(&sel.groupID, "group-id", 0, "分组 ID")
	if allowStream {
		flags.BoolVar(&sel.stream, "stream", false, "直接流式输出标准输出/错误而非 JSON")
	}
	if err := flags.Parse(args); err != nil {
		return sel, err
	}
	if flags.NArg() > 0 {
		return sel, fmt.Errorf("%s 不接受位置参数，请使用 --id 或 --name", cmd)
	}
	sel.name = strings.TrimSpace(sel.name)
	sel.group = strings.TrimSpace(sel.group)
	if (sel.id > 0 && sel.name != "") || (sel.id <= 0 && sel.name == "") {
		return sel, fmt.Errorf("%s 需要指定 --id 或 --name 之一", cmd)
	}
	groupIDProvided := false
	flags.Visit(func(option *flag.Flag) { groupIDProvided = groupIDProvided || option.Name == "group-id" })
	if groupIDProvided && (sel.groupID <= 0 || sel.group != "") {
		return sel, errors.New("请只选择一个分组筛选条件，分组 ID 必须为正数")
	}
	return sel, nil
}

func cliWorkingDir(raw string) (string, error) {
	abs, err := filepath.Abs(expandHome(raw))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return "", errors.New("工作目录必须是存在的文件夹")
	}
	return abs, nil
}

func cliScriptPath(value string) (string, error) {
	path := expandHome(strings.TrimSpace(value))
	info, err := os.Stat(path)
	if err == nil {
		if info.IsDir() && !strings.EqualFold(filepath.Ext(path), ".app") {
			return "", errors.New("请选择脚本文件、程序或 macOS App")
		}
		return filepath.Abs(path)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if !strings.ContainsAny(path, `/\`) {
		if resolved, err := exec.LookPath(path); err == nil {
			return filepath.Abs(resolved)
		}
	}
	return "", fmt.Errorf("找不到脚本或命令：%s", value)
}

type cliGroup struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type cliEntry struct {
	Entry
	GroupName string `json:"groupName"`
}

func (s *LauncherService) cliGroups() ([]cliGroup, error) {
	rows, err := s.db.Query("SELECT id, name FROM groups ORDER BY sort_order, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := []cliGroup{}
	for rows.Next() {
		var group cliGroup
		if err := rows.Scan(&group.ID, &group.Name); err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}
	return groups, rows.Err()
}

func (s *LauncherService) cliGroupID(name string, createDefault bool) (int64, error) {
	const defaultGroup = "AI 添加"
	if name == "" && createDefault {
		name = defaultGroup
		now := nowString()
		if _, err := s.db.Exec(`
			INSERT INTO groups(name, sort_order, created_at, updated_at)
			SELECT ?, (SELECT COALESCE(MAX(sort_order), -1) + 1 FROM groups), ?, ?
			WHERE NOT EXISTS (SELECT 1 FROM groups WHERE name = ?)
		`, name, now, now, name); err != nil {
			return 0, err
		}
	}
	var id int64
	var count int
	err := s.db.QueryRow("SELECT COALESCE(MIN(id), 0), COUNT(*) FROM groups WHERE name = ?", name).Scan(&id, &count)
	if err == nil && count == 0 {
		return 0, fmt.Errorf("找不到分组 %q，请使用 groups 查看分组", name)
	}
	if err == nil && count > 1 {
		return 0, fmt.Errorf("分组 %q 有重名，请改用 --group-id", name)
	}
	return id, err
}

func (s *LauncherService) cliListEntries(groupName string, groupID int64, query string) ([]cliEntry, error) {
	if groupName != "" {
		var err error
		groupID, err = s.cliGroupID(groupName, false)
		if err != nil {
			return nil, err
		}
	} else if groupID > 0 {
		if err := s.requireGroup(groupID); err != nil {
			return nil, err
		}
	}
	state, err := s.GetState()
	if err != nil {
		return nil, err
	}
	groupNames := make(map[int64]string, len(state.Groups))
	for _, g := range state.Groups {
		groupNames[g.ID] = g.Name
	}
	q := strings.ToLower(strings.TrimSpace(query))
	items := []cliEntry{}
	for _, entry := range state.Entries {
		if groupID > 0 && entry.GroupID != groupID {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(entry.Name+" "+entry.ScriptPath+" "+entry.Arguments+" "+groupNames[entry.GroupID]), q) {
			continue
		}
		items = append(items, cliEntry{Entry: entry, GroupName: groupNames[entry.GroupID]})
	}
	return items, nil
}

func (s *LauncherService) cliResolveEntry(sel cliEntrySelector) (Entry, error) {
	if sel.id > 0 {
		return s.getEntry(sel.id)
	}
	groupID := sel.groupID
	if sel.group != "" {
		var err error
		groupID, err = s.cliGroupID(sel.group, false)
		if err != nil {
			return Entry{}, err
		}
	} else if groupID > 0 {
		if err := s.requireGroup(groupID); err != nil {
			return Entry{}, err
		}
	}
	state, err := s.GetState()
	if err != nil {
		return Entry{}, err
	}
	var matches []Entry
	for _, entry := range state.Entries {
		if groupID > 0 && entry.GroupID != groupID {
			continue
		}
		if entry.Name == sel.name {
			matches = append(matches, entry)
		}
	}
	if len(matches) == 0 {
		return Entry{}, fmt.Errorf("找不到名称为 %q 的入口，请使用 list 查看入口", sel.name)
	}
	if len(matches) > 1 {
		ids := make([]string, len(matches))
		for i, m := range matches {
			ids[i] = strconv.FormatInt(m.ID, 10)
		}
		return Entry{}, fmt.Errorf("名称 %q 匹配到多个入口（ID: %s），请改用 --id 或指定 --group", sel.name, strings.Join(ids, ", "))
	}
	return matches[0], nil
}

func (s *LauncherService) cliUpdateEntry(opts cliUpdateOptions) (Entry, error) {
	existing, err := s.getEntry(opts.id)
	if err != nil {
		return Entry{}, err
	}
	input := EntryInput{
		Color:            existing.Color,
		GroupID:          existing.GroupID,
		Name:             existing.Name,
		Icon:             existing.Icon,
		EntryKind:        existing.EntryKind,
		ScriptPath:       existing.ScriptPath,
		InlineScript:     existing.InlineScript,
		WorkingDirectory: existing.WorkingDirectory,
		Arguments:        existing.Arguments,
		EnvVars:          existing.EnvVars,
		WorkflowMode:     existing.WorkflowMode,
		WorkflowSteps:    existing.WorkflowSteps,
		Shortcut:         existing.Shortcut,
		ShowTerminal:     existing.ShowTerminal,
		AllowRemote:      existing.AllowRemote,
	}
	if opts.set["name"] {
		input.Name = opts.name
	}
	if opts.set["group"] {
		id, err := s.cliGroupID(strings.TrimSpace(opts.group), false)
		if err != nil {
			return Entry{}, err
		}
		input.GroupID = id
	}
	if opts.set["group-id"] {
		input.GroupID = opts.groupID
	}
	if opts.set["icon"] {
		input.Icon = opts.icon
	}
	if opts.set["color"] {
		input.Color = opts.color
	}
	if opts.clearShortcut {
		input.Shortcut = ""
	} else if opts.set["shortcut"] {
		input.Shortcut = opts.shortcut
	}
	if opts.set["cwd"] {
		if strings.TrimSpace(opts.cwd) == "" {
			input.WorkingDirectory = ""
		} else {
			cwd, err := cliWorkingDir(opts.cwd)
			if err != nil {
				return Entry{}, err
			}
			input.WorkingDirectory = cwd
		}
	}
	if opts.clearEnv {
		input.EnvVars = ""
	} else if opts.set["env"] {
		normalized, err := NormalizeEnvVars(strings.Join(opts.envList, "\n"))
		if err != nil {
			return Entry{}, err
		}
		input.EnvVars = normalized
	}
	if opts.set["terminal"] {
		input.ShowTerminal = opts.showTerminal
	}
	if opts.set["inline"] {
		input.InlineScript = opts.inlineScript
	}
	if len(opts.commandArgs) > 0 && input.EntryKind != EntryKindWorkflow {
		if input.InlineScript {
			input.ScriptPath = strings.TrimSpace(strings.ReplaceAll(opts.commandArgs[0], "\r\n", "\n"))
		} else {
			resolved, err := cliScriptPath(opts.commandArgs[0])
			if err != nil {
				return Entry{}, err
			}
			input.ScriptPath = resolved
		}
		input.Arguments = shellJoin(opts.commandArgs[1:])
	}
	if input.AllowRemote && input.EntryKind != EntryKindWorkflow && !SupportsRemoteExecutionFor(input.ScriptPath, input.ShowTerminal, input.InlineScript) {
		input.AllowRemote = false
	}
	return s.UpdateEntry(opts.id, input)
}
