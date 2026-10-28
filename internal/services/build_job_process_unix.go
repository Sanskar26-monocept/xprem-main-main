//go:build !windows

package services

import (
	"os/exec"
	"syscall"
)

// prepareProcessGroup puts the step in its own process group and, when the
// build is stopped, kills the whole group: Gradle and Node spawn children
// that would otherwise keep running.
func prepareProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
