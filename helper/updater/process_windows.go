//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

func setDetachedProcess(command *exec.Cmd, _ string) {
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
}
