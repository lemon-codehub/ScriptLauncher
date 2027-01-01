//go:build !darwin

package launcher

import "os/exec"

func applyUserShellEnvironment(_ *exec.Cmd) {}
