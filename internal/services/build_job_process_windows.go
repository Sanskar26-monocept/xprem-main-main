//go:build windows

package services

import "os/exec"

// prepareProcessGroup is a no-op on Windows: the build server runs on Linux.
func prepareProcessGroup(cmd *exec.Cmd) {}
