//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

func showDirectoryPicker(ctx context.Context) (string, error) {
	for _, name := range []string{"zenity", "kdialog"} {
		binary, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		var command *exec.Cmd
		if name == "zenity" {
			command = exec.CommandContext(ctx, binary, "--file-selection", "--directory", "--title=Выберите папку распакованного расширения")
		} else {
			command = exec.CommandContext(ctx, binary, "--getexistingdirectory", ".", "Выберите папку распакованного расширения")
		}
		output, err := command.CombinedOutput()
		if err == nil {
			directory := strings.TrimSpace(string(output))
			if directory == "" {
				return "", errFolderSelectionCancelled
			}
			return directory, nil
		}
		var exitError *exec.ExitError
		if errors.As(err, &exitError) && exitError.ExitCode() == 1 {
			return "", errFolderSelectionCancelled
		}
		return "", fmt.Errorf("не удалось открыть диалог выбора папки (%s): %s", name, strings.TrimSpace(string(output)))
	}
	return "", errors.New("не найден графический диалог выбора папки: установите zenity или kdialog")
}
