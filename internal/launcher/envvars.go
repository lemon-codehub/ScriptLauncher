package launcher

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

type EnvVar struct {
	Key   string
	Value string
}

// ParseEnvVars parses newline-separated KEY=VALUE entries.
// Empty lines and lines starting with '#' are ignored.
func ParseEnvVars(raw string) ([]EnvVar, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	vars := make([]EnvVar, 0, len(lines))
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, value, ok := strings.Cut(trimmed, "=")
		if !ok {
			return nil, fmt.Errorf("环境变量第 %d 行格式无效，请使用 KEY=VALUE 格式", i+1)
		}
		key = strings.TrimSpace(key)
		if !isValidEnvKey(key) {
			return nil, fmt.Errorf("环境变量名 %q 无效：仅支持字母、数字和下划线，且不能以数字开头", key)
		}
		if strings.ContainsRune(value, 0) {
			return nil, fmt.Errorf("环境变量 %q 的值包含非法字符", key)
		}
		vars = append(vars, EnvVar{Key: key, Value: value})
	}
	return vars, nil
}

// NormalizeEnvVars validates and cleans custom environment variable text for storage.
func NormalizeEnvVars(raw string) (string, error) {
	if _, err := ParseEnvVars(raw); err != nil {
		return "", err
	}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.TrimSpace(normalized)
	return normalized, nil
}

func isValidEnvKey(key string) bool {
	if key == "" {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}

func applyCustomEnvironment(cmd *exec.Cmd, vars []EnvVar) {
	if len(vars) == 0 {
		return
	}
	base := cmd.Env
	if base == nil {
		base = os.Environ()
	}
	for _, kv := range vars {
		base = setEnvValue(base, kv.Key, kv.Value)
	}
	cmd.Env = base
}

func setEnvValue(env []string, key, value string) []string {
	caseInsensitive := runtime.GOOS == "windows"
	result := make([]string, 0, len(env)+1)
	replaced := false
	for _, item := range env {
		existingKey, _, ok := strings.Cut(item, "=")
		match := ok && (existingKey == key || (caseInsensitive && strings.EqualFold(existingKey, key)))
		if match {
			if !replaced {
				result = append(result, key+"="+value)
				replaced = true
			}
			continue
		}
		result = append(result, item)
	}
	if !replaced {
		result = append(result, key+"="+value)
	}
	return result
}
