//go:build linux

package launcher

import (
	"errors"
	"os/exec"
	"strings"
)

func launchInTerminal(command *exec.Cmd, customEnv []EnvVar) error {
	var parts []string
	if command.Dir != "" {
		parts = append(parts, "cd "+shellJoin([]string{command.Dir}))
	}
	for _, kv := range customEnv {
		parts = append(parts, "export "+kv.Key+"="+shellJoin([]string{kv.Value}))
	}
	parts = append(parts, shellJoin(command.Args))
	line := strings.Join(parts, " && ")
	line += `; status=$?; printf "\n\n进程已结束，退出码：%s\n" "$status"; exec bash`
	for _, terminal := range []string{"x-terminal-emulator", "gnome-terminal", "konsole"} {
		if _, err := exec.LookPath(terminal); err != nil {
			continue
		}
		switch terminal {
		case "gnome-terminal":
			return exec.Command(terminal, "--", "bash", "-lc", line).Run()
		case "konsole":
			return exec.Command(terminal, "-e", "bash", "-lc", line).Run()
		default:
			return exec.Command(terminal, "-e", "bash", "-lc", line).Run()
		}
	}
	return errors.New("未找到可用的终端程序")
}
