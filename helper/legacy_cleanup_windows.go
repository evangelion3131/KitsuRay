//go:build windows

package main

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

const (
	processQueryLimitedInformation = 0x1000
	processTerminate               = 0x0001
	processSynchronize             = 0x00100000
	waitObject0                    = 0
	waitTimeout                    = 258
)

var (
	kernel32                   = syscall.NewLazyDLL("kernel32.dll")
	queryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	waitForSingleObject        = kernel32.NewProc("WaitForSingleObject")
)

func cleanupLegacyProcesses() error {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return fmt.Errorf("list processes: %w", err)
	}
	defer syscall.CloseHandle(snapshot)

	entry := syscall.ProcessEntry32{Size: uint32(unsafe.Sizeof(syscall.ProcessEntry32{}))}
	if err := syscall.Process32First(snapshot, &entry); err != nil {
		if errors.Is(err, syscall.ERROR_NO_MORE_FILES) {
			return nil
		}
		return fmt.Errorf("read process list: %w", err)
	}

	var cleanupErr error
	for {
		processName := strings.ToLower(syscall.UTF16ToString(entry.ExeFile[:]))
		if processName == "helper.exe" || processName == "tray.exe" ||
			processName == "vless-eevee-updater.exe" || processName == "xray.exe" ||
			processName == "sing-box.exe" || processName == "mihomo.exe" {
			if err := terminateLegacyProcess(entry.ProcessID); err != nil {
				cleanupErr = errors.Join(cleanupErr, err)
			}
		}
		entry.Size = uint32(unsafe.Sizeof(entry))
		if err := syscall.Process32Next(snapshot, &entry); err != nil {
			if !errors.Is(err, syscall.ERROR_NO_MORE_FILES) {
				cleanupErr = errors.Join(cleanupErr, fmt.Errorf("continue process list: %w", err))
			}
			break
		}
	}
	return cleanupErr
}

func terminateLegacyProcess(pid uint32) error {
	queryHandle, err := syscall.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		return nil
	}
	imagePath, pathErr := processImagePath(queryHandle)
	_ = syscall.CloseHandle(queryHandle)
	if pathErr != nil || !isLegacyExecutablePath(imagePath) {
		return nil
	}

	process, err := syscall.OpenProcess(processTerminate|processSynchronize, false, pid)
	if err != nil {
		return fmt.Errorf("open legacy process %d (%s): %w", pid, imagePath, err)
	}
	defer syscall.CloseHandle(process)
	if err := syscall.TerminateProcess(process, 1); err != nil {
		return fmt.Errorf("stop legacy process %d (%s): %w", pid, imagePath, err)
	}
	result, _, callErr := waitForSingleObject.Call(uintptr(process), 10000)
	if result == waitTimeout {
		return fmt.Errorf("timed out waiting for legacy process %d (%s) to exit", pid, imagePath)
	}
	if result != waitObject0 {
		if callErr != syscall.Errno(0) {
			return fmt.Errorf("wait for legacy process %d (%s): %w", pid, imagePath, callErr)
		}
		return fmt.Errorf("wait for legacy process %d (%s) failed", pid, imagePath)
	}
	return nil
}

func processImagePath(process syscall.Handle) (string, error) {
	path := make([]uint16, 32768)
	size := uint32(len(path))
	result, _, callErr := queryFullProcessImageNameW.Call(
		uintptr(process),
		0,
		uintptr(unsafe.Pointer(&path[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if result == 0 {
		if callErr != syscall.Errno(0) {
			return "", callErr
		}
		return "", fmt.Errorf("query process image path failed")
	}
	return syscall.UTF16ToString(path[:size]), nil
}
