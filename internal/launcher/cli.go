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
	"strings"
)

const cliHelp = `Script Launcher — 本地入口管理

用法：
  scriptlauncher --help
  scriptlauncher groups
  scriptlauncher add --name 名称 [--group 分组名 | --group-id ID] [--cwd 目录] [--icon 图标] [--terminal] -- 脚本路径或命令 [参数...]

groups 和 add 将 JSON 写入标准输出。add 默认使用「AI 添加」分组；找不到指定分组时返回错误。
add 保存配置，不会运行脚本。AI 添加的入口默认关闭远程执行。
`

func RunCLI(args []string, stdout, stderr io.Writer, open func() (*LauncherService, error)) int {
	if len(args) == 0 || isCLIHelp(args[0]) || (len(args) == 2 && isCLIHelp(args[1]) && (args[0] == "add" || args[0] == "groups")) {
		fmt.Fprint(stdout, cliHelp)
		return 0
	}
	var action func(*LauncherService) (any, error)
	switch args[0] {
	case "groups":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "groups 不接受参数")
			return 2
		}
		action = func(service *LauncherService) (any, error) { return service.cliGroups() }
	case "add":
		input, group, err := parseCLIEntry(args[1:])
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		action = func(service *LauncherService) (any, error) {
			if input.GroupID == 0 {
				id, err := service.cliGroupID(group)
				if err != nil {
					return nil, err
				}
				input.GroupID = id
			}
			entry, created, err := service.createEntry(input, true)
			if err != nil {
				return nil, err
			}
			return struct {
				Created bool  `json:"created"`
				Entry   Entry `json:"entry"`
			}{created, entry}, nil
		}
	default:
		fmt.Fprintln(stderr, "未知命令，请使用 --help 查看用法")
		return 2
	}

	service, err := open()
	if err == nil {
		defer service.Close()
		var result any
		result, err = action(service)
		if err == nil {
			err = json.NewEncoder(stdout).Encode(result)
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func isCLIHelp(arg string) bool {
	return arg == "--help" || arg == "-h" || arg == "help"
}

func parseCLIEntry(args []string) (EntryInput, string, error) {
	var input EntryInput
	var group string
	flags := flag.NewFlagSet("add", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&input.Name, "name", "", "入口名称")
	flags.StringVar(&group, "group", "", "已有分组名称")
	flags.Int64Var(&input.GroupID, "group-id", 0, "已有分组 ID")
	flags.StringVar(&input.WorkingDirectory, "cwd", "", "工作目录")
	flags.StringVar(&input.Icon, "icon", "Terminal", "入口图标")
	flags.BoolVar(&input.ShowTerminal, "terminal", false, "在系统终端运行")
	if err := flags.Parse(args); err != nil {
		return input, "", err
	}
	input.Name, group = strings.TrimSpace(input.Name), strings.TrimSpace(group)
	if input.Name == "" || flags.NArg() == 0 || strings.TrimSpace(flags.Arg(0)) == "" {
		return input, "", errors.New("请提供 --name 和脚本路径或命令，使用 add --help 查看用法")
	}
	groupIDProvided := false
	flags.Visit(func(option *flag.Flag) { groupIDProvided = groupIDProvided || option.Name == "group-id" })
	if groupIDProvided && (input.GroupID <= 0 || group != "") {
		return input, "", errors.New("请只选择一个分组，分组 ID 必须为正数")
	}
	var err error
	input.ScriptPath, err = cliScriptPath(flags.Arg(0))
	if err != nil {
		return input, "", err
	}
	if cwd := strings.TrimSpace(input.WorkingDirectory); cwd != "" {
		input.WorkingDirectory, err = filepath.Abs(expandHome(cwd))
		if err != nil {
			return input, "", err
		}
		info, err := os.Stat(input.WorkingDirectory)
		if err != nil || !info.IsDir() {
			return input, "", errors.New("工作目录必须是存在的文件夹")
		}
	}
	input.Arguments = shellJoin(flags.Args()[1:])
	return input, group, nil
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

func (s *LauncherService) cliGroupID(name string) (int64, error) {
	const defaultGroup = "AI 添加"
	if name == "" {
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
