//go:build windows

package main

import (
	"os"
	"path/filepath"
)

func cleanupOldExecutable() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	err = os.Remove(filepath.Clean(executable) + ".old")
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
