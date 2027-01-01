package launcher

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func resolveEntryPath(entry Entry) (string, error) {
	if entry.IsWorkflow() {
		return "", errors.New("组合工作流没有关联的本地脚本文件")
	}
	if entry.InlineScript {
		if dir := strings.TrimSpace(entry.WorkingDirectory); dir != "" {
			expanded := expandHome(dir)
			if absolute, err := filepath.Abs(expanded); err == nil {
				if _, statErr := os.Stat(absolute); statErr == nil {
					return absolute, nil
				}
			}
		}
		return "", errors.New("内联脚本片段没有关联的本地脚本文件")
	}
	path := expandHome(strings.TrimSpace(entry.ScriptPath))
	if path == "" {
		return "", errors.New("脚本路径为空")
	}
	if !filepath.IsAbs(path) && strings.TrimSpace(entry.WorkingDirectory) != "" {
		path = filepath.Join(expandHome(strings.TrimSpace(entry.WorkingDirectory)), path)
	}
	if absolute, err := filepath.Abs(path); err == nil {
		if _, statErr := os.Stat(absolute); statErr == nil {
			return absolute, nil
		}
	}
	if executable, err := exec.LookPath(strings.TrimSpace(entry.ScriptPath)); err == nil {
		if absolute, absErr := filepath.Abs(executable); absErr == nil {
			return absolute, nil
		}
		return executable, nil
	}
	return "", errors.New("脚本路径不是可定位的本地文件")
}
