package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type fileTransaction struct {
	root       string
	backupDir  string
	installed  []string
	backedUp   []string
	oldBackups []string
}

func beginFileTransaction(root, stagedRoot string, paths []string) (*fileTransaction, error) {
	return beginFileTransactionWithDeletes(root, stagedRoot, paths, nil)
}

func beginFileTransactionWithDeletes(root, stagedRoot string, paths, removals []string) (*fileTransaction, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	parent := filepath.Dir(root)
	backupDir, err := os.MkdirTemp(parent, ".vless-eevee-backup-*")
	if err != nil {
		return nil, err
	}
	transaction := &fileTransaction{root: root, backupDir: backupDir}
	for _, relative := range paths {
		if err := transaction.replace(stagedRoot, relative); err != nil {
			rollbackErr := transaction.Rollback()
			if rollbackErr != nil {
				return nil, fmt.Errorf("%w (rollback failed: %v)", err, rollbackErr)
			}
			return nil, err
		}
	}
	for _, relative := range removals {
		if err := transaction.remove(relative); err != nil {
			rollbackErr := transaction.Rollback()
			if rollbackErr != nil {
				return nil, fmt.Errorf("%w (rollback failed: %v)", err, rollbackErr)
			}
			return nil, err
		}
	}
	return transaction, nil
}

func (transaction *fileTransaction) replace(stagedRoot, relative string) error {
	if err := validateRelativePath(relative); err != nil {
		return err
	}
	source := filepath.Join(stagedRoot, filepath.FromSlash(relative))
	info, err := os.Lstat(source)
	if err != nil {
		return fmt.Errorf("staged file %s: %w", relative, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("staged path %s is not a regular file", relative)
	}
	destination := filepath.Join(transaction.root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
		return err
	}
	if existing, err := os.Lstat(destination); err == nil {
		if !existing.Mode().IsRegular() {
			return fmt.Errorf("target path %s is not a regular file", relative)
		}
		backup := filepath.Join(transaction.backupDir, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(backup), 0700); err != nil {
			return err
		}
		if err := os.Rename(destination, backup); err != nil {
			if runtime.GOOS != "windows" || !isExecutablePath(relative) {
				return err
			}
			oldPath := destination + ".old"
			if removeErr := os.Remove(oldPath); removeErr != nil && !os.IsNotExist(removeErr) {
				return fmt.Errorf("%w; cannot remove previous %s: %v", err, oldPath, removeErr)
			}
			if oldErr := os.Rename(destination, oldPath); oldErr != nil {
				return fmt.Errorf("%w; cannot move executable to .old: %v", err, oldErr)
			}
			transaction.oldBackups = append(transaction.oldBackups, relative)
		} else {
			transaction.backedUp = append(transaction.backedUp, relative)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Chmod(source, installedFileMode(relative)); err != nil {
		return err
	}
	if err := os.Rename(source, destination); err != nil {
		return err
	}
	transaction.installed = append(transaction.installed, relative)
	return nil
}

func (transaction *fileTransaction) remove(relative string) error {
	if err := validateRelativePath(relative); err != nil {
		return err
	}
	destination := filepath.Join(transaction.root, filepath.FromSlash(relative))
	info, err := os.Lstat(destination)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("target path %s is not a regular file", relative)
	}
	backup := filepath.Join(transaction.backupDir, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(backup), 0700); err != nil {
		return err
	}
	if err := os.Rename(destination, backup); err != nil {
		return err
	}
	transaction.backedUp = append(transaction.backedUp, relative)
	return nil
}

func (transaction *fileTransaction) Rollback() error {
	var failures []string
	for index := len(transaction.installed) - 1; index >= 0; index-- {
		path := filepath.Join(transaction.root, filepath.FromSlash(transaction.installed[index]))
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			failures = append(failures, err.Error())
		}
	}
	for index := len(transaction.backedUp) - 1; index >= 0; index-- {
		relative := transaction.backedUp[index]
		backup := filepath.Join(transaction.backupDir, filepath.FromSlash(relative))
		destination := filepath.Join(transaction.root, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
			failures = append(failures, err.Error())
			continue
		}
		for index := len(transaction.oldBackups) - 1; index >= 0; index-- {
			relative := transaction.oldBackups[index]
			oldPath := filepath.Join(transaction.root, filepath.FromSlash(relative)) + ".old"
			destination := filepath.Join(transaction.root, filepath.FromSlash(relative))
			if err := os.Rename(oldPath, destination); err != nil {
				failures = append(failures, err.Error())
			}
		}
		if err := os.Rename(backup, destination); err != nil {
			failures = append(failures, err.Error())
		}
	}
	if err := os.RemoveAll(transaction.backupDir); err != nil {
		failures = append(failures, err.Error())
	}
	if len(failures) > 0 {
		return fmt.Errorf("%s", strings.Join(failures, "; "))
	}
	return nil
}

func (transaction *fileTransaction) Commit() error {
	return os.RemoveAll(transaction.backupDir)
}

func stageFiles(sourceRoot, targetRoot string, paths []string) (string, error) {
	parent := filepath.Dir(targetRoot)
	stagedRoot, err := os.MkdirTemp(parent, ".vless-eevee-stage-*")
	if err != nil {
		return "", err
	}
	for _, relative := range paths {
		if err := validateRelativePath(relative); err != nil {
			os.RemoveAll(stagedRoot)
			return "", err
		}
		source := filepath.Join(sourceRoot, filepath.FromSlash(relative))
		destination := filepath.Join(stagedRoot, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
			os.RemoveAll(stagedRoot)
			return "", err
		}
		if err := copyRegularFile(source, destination); err != nil {
			os.RemoveAll(stagedRoot)
			return "", err
		}
		if err := os.Chmod(destination, installedFileMode(relative)); err != nil {
			os.RemoveAll(stagedRoot)
			return "", err
		}
	}
	return stagedRoot, nil
}

func copyRegularFile(source, destination string) error {
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("refusing non-regular file %s", source)
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func validateRelativePath(name string) error {
	if name == "" || filepath.IsAbs(name) || strings.Contains(name, `\`) {
		return fmt.Errorf("unsafe relative path %q", name)
	}
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("unsafe relative path %q", name)
	}
	return nil
}

func installedFileMode(name string) os.FileMode {
	if runtime.GOOS == "windows" {
		return 0644
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".exe":
		return 0755
	}
	base := filepath.Base(name)
	if base == "helper" || base == "tray" || base == "updater" || base == "sing-box" || base == "mihomo" || base == "xray" {
		return 0755
	}
	return 0644
}

func isExecutablePath(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".exe":
		return true
	}
	switch filepath.Base(name) {
	case "helper", "xray", "sing-box", "mihomo":
		return true
	default:
		return false
	}
}

func directoryWritable(directory string) error {
	if info, err := os.Stat(directory); err != nil {
		return err
	} else if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", directory)
	}
	file, err := os.CreateTemp(directory, ".vless-eevee-write-test-*")
	if err != nil {
		return err
	}
	name := file.Name()
	if err := file.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Remove(name)
}
