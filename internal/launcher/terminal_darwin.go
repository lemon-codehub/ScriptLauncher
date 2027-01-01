//go:build darwin

package launcher

import (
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
	line += `; status=$?; printf "\n\n进程已结束，退出码：%s\n" "$status"`
	script := `tell application "Terminal"
activate
do script "` + escapeAppleScript(line) + `"
end tell`
	return exec.Command("osascript", "-e", script).Run()
}

func escapeAppleScript(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return value
}
