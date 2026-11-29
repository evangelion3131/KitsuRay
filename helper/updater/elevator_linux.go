//go:build linux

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
	pkexec, err := exec.LookPath("pkexec")
	if err != nil {
		return errNoPKExec
	}
	executable, err := os.Executable()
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
	command := exec.CommandContext(ctx, pkexec, append([]string{executable}, args...)...)
	output, err := command.CombinedOutput()
	if err == nil {
		return nil
	}
	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		code := exitError.ExitCode()
		if code == 126 || code == 127 {
			detail := strings.ToLower(string(output))
			if strings.Contains(detail, "cancel") || strings.Contains(detail, "dismiss") || code == 126 {
				return errElevationCancelled
			}
		}
	}
	detail := strings.TrimSpace(string(output))
	if detail == "" {
		detail = err.Error()
	}
	return errors.New(detail)
}
