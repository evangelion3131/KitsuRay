//go:build windows

package main

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

func showDirectoryPicker(ctx context.Context) (string, error) {
	script := `$ErrorActionPreference='Stop'; Add-Type -AssemblyName System.Windows.Forms; $d=New-Object System.Windows.Forms.FolderBrowserDialog; $d.Description='Выберите папку распакованного расширения'; if($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK){[Console]::Write($d.SelectedPath)}else{exit 3}`
	output, err := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-Command", script).CombinedOutput()
	if err != nil {
		var exitError *exec.ExitError
		if errors.As(err, &exitError) && exitError.ExitCode() == 3 {
			return "", errFolderSelectionCancelled
		}
		return "", errors.New(strings.TrimSpace(string(output)))
	}
	directory := strings.TrimSpace(string(output))
	if directory == "" {
		return "", errFolderSelectionCancelled
	}
	return directory, nil
}
