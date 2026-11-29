//go:build darwin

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
	commandParts := []string{
		executable,
		"--apply-update",
		"--staging", request.StagingDir,
		"--target", request.TargetDir,
		"--manifest-hash", request.ManifestHash,
		"--data-dir", request.DataDir,
		"--config-dir", request.ConfigDir,
	}
	quotedParts := make([]string, 0, len(commandParts))
	for _, part := range commandParts {
		quotedParts = append(quotedParts, shellQuote(part))
	}
	commandString := strings.Join(quotedParts, " ")
	appleScriptCommand := strings.ReplaceAll(commandString, `\`, `\\`)
	appleScriptCommand = strings.ReplaceAll(appleScriptCommand, `"`, `\"`)
	script := `do shell script "` + appleScriptCommand + `" with administrator privileges`
	output, err := exec.CommandContext(ctx, "osascript", "-e", script).CombinedOutput()
	if err == nil {
		return nil
	}
	detail := strings.ToLower(strings.TrimSpace(string(output)))
	if strings.Contains(detail, "(-128)") || strings.Contains(detail, "user canceled") || strings.Contains(detail, "cancelled") {
		return errElevationCancelled
	}
	if strings.TrimSpace(string(output)) == "" {
		return err
	}
	return errors.New(strings.TrimSpace(string(output)))
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
