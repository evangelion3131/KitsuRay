//go:build darwin

package main

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

func showDirectoryPicker(ctx context.Context) (string, error) {
	script := `POSIX path of (choose folder with prompt "Выберите папку распакованного расширения")`
	output, err := exec.CommandContext(ctx, "osascript", "-e", script).CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if strings.Contains(message, "-128") || strings.Contains(strings.ToLower(message), "cancel") {
			return "", errFolderSelectionCancelled
		}
		return "", errors.New(message)
	}
	directory := strings.TrimSpace(string(output))
	if directory == "" {
		return "", errFolderSelectionCancelled
	}
	return directory, nil
}
