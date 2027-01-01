//go:build windows

package launcher

import (
	"os/exec"
	"strings"
)

func launchInTerminal(command *exec.Cmd, _ []EnvVar) error {
	line := windowsCommandLine(command.Args)
	if command.Dir != "" {
		line = `cd /d "` + strings.ReplaceAll(command.Dir, `"`, `""`) + `" && ` + line
	}
	launcher := exec.Command("cmd", "/C", "start", "", "cmd", "/K", line)
	launcher.Env = command.Env
	return launcher.Run()
}

func windowsCommandLine(args []string) string {
	quoted := make([]string, len(args))
	for index, arg := range args {
		quoted[index] = `"` + strings.ReplaceAll(arg, `"`, `\"`) + `"`
	}
	return strings.Join(quoted, " ")
}
