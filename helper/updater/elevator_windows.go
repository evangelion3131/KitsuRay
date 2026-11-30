//go:build windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
)

type platformElevator struct{}

func (platformElevator) Elevate(ctx context.Context, request ElevatorRequest) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	admin, err := isRunningAsAdministrator()
	if err != nil {
		return err
	}
	args := []string{
		"--apply-update",
		"--staging", request.StagingDir,
		"--target", request.TargetDir,
		"--manifest-hash", request.ManifestHash,
		"--data-dir", request.DataDir,
		"--config-dir", request.ConfigDir,
	}
	if admin {
		command := exec.CommandContext(ctx, executable, args...)
		output, err := command.CombinedOutput()
		if err != nil {
			return errors.New(strings.TrimSpace(string(output)))
		}
		return nil
	}
	powershellArgs := []string{
		"-NoProfile", "-NonInteractive", "-Command",
		"$p=Start-Process -FilePath " + psQuote(executable) +
			" -ArgumentList " + psQuote(windowsArgumentLine(args)) +
			" -Verb RunAs -Wait -PassThru; exit $p.ExitCode",
	}
	output, err := exec.CommandContext(ctx, "powershell.exe", powershellArgs...).CombinedOutput()
	detail := strings.ToLower(strings.TrimSpace(string(output)))
	if err != nil {
		if strings.Contains(detail, "cancel") || strings.Contains(detail, "canceled") ||
			strings.Contains(detail, "declined") || strings.Contains(detail, "operation was canceled") {
			return errElevationCancelled
		}
		if detail == "" {
			detail = err.Error()
		}
		return errors.New(detail)
	}
	return nil
}

func isRunningAsAdministrator() (bool, error) {
	command := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"$i=[Security.Principal.WindowsIdentity]::GetCurrent(); $p=New-Object Security.Principal.WindowsPrincipal($i); if($p.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)){exit 0}; exit 1")
	err := command.Run()
	if err == nil {
		return true, nil
	}
	var exitError *exec.ExitError
	if errors.As(err, &exitError) && exitError.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

func psQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}
