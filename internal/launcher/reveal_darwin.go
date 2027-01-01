//go:build darwin

package launcher

import "os/exec"

func revealInFileManager(path string) error {
	return exec.Command("open", "-R", path).Run()
}
