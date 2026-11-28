package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

func acquireUpdaterLock(name string) (*os.File, error) {
	for attempt := 0; attempt < 2; attempt++ {
		lock, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			_, writeErr := fmt.Fprintf(lock, "%d\n", os.Getpid())
			if writeErr == nil {
				writeErr = lock.Sync()
			}
			if writeErr != nil {
				lock.Close()
				os.Remove(name)
				return nil, writeErr
			}
			return lock, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		data, readErr := os.ReadFile(name)
		if readErr != nil {
			return nil, fmt.Errorf("updater lock exists and cannot be inspected: %w", readErr)
		}
		pid, parseErr := strconv.Atoi(strings.TrimSpace(string(data)))
		if parseErr != nil || processExists(pid) {
			return nil, fmt.Errorf("another updater process is running")
		}
		if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("remove stale updater lock: %w", err)
		}
	}
	return nil, fmt.Errorf("could not acquire updater lock")
}

func releaseUpdaterLock(lock *os.File) {
	name := lock.Name()
	_ = lock.Close()
	_ = os.Remove(name)
}
