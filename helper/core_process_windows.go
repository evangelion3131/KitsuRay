//go:build windows

package main

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"syscall"
)

func configureCoreProcess(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= 0x00000200 // CREATE_NEW_PROCESS_GROUP
}

func terminateCoreProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	if cmd.ProcessState != nil {
		return nil
	}
	killTree := exec.Command("taskkill", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
	hideWindow(killTree)
	if output, err := killTree.CombinedOutput(); err == nil {
		return nil
	} else {
		if cmd.ProcessState != nil {
			return fmt.Errorf("taskkill не смог завершить дерево процессов после выхода корневого процесса: %w: %s", err, output)
		}
		killErr := cmd.Process.Kill()
		if killErr == nil {
			return fmt.Errorf("taskkill не смог завершить дерево процессов; остановлен только корневой процесс: %w: %s", err, output)
		}
		return errors.Join(err, errors.New(string(output)), killErr)
	}
}
