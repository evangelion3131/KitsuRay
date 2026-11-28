//go:build windows

package main

import (
	"os"
)

func replaceFile(source, destination string) error {
	backup := destination + ".replace-backup"
	_ = os.Remove(backup)
	if err := os.Rename(destination, backup); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(source, destination); err != nil {
		if _, statErr := os.Stat(backup); statErr == nil {
			_ = os.Rename(backup, destination)
		}
		return err
	}
	_ = os.Remove(backup)
	return nil
}
