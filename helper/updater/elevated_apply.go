package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
)

func runElevatedApply(arguments []string, stdout, stderr *os.File) int {
	var staging, target, manifestHash, dataDir, configDir string
	for index := 0; index < len(arguments); index++ {
		switch arguments[index] {
		case "--staging":
			if index+1 >= len(arguments) {
				return elevatedFailure(stderr, "--staging requires a value")
			}
			staging = arguments[index+1]
			index++
		case "--target":
			if index+1 >= len(arguments) {
				return elevatedFailure(stderr, "--target requires a value")
			}
			target = arguments[index+1]
			index++
		case "--manifest-hash":
			if index+1 >= len(arguments) {
				return elevatedFailure(stderr, "--manifest-hash requires a value")
			}
			manifestHash = arguments[index+1]
			index++
		case "--data-dir":
			if index+1 >= len(arguments) {
				return elevatedFailure(stderr, "--data-dir requires a value")
			}
			dataDir = arguments[index+1]
			index++
		case "--config-dir":
			if index+1 >= len(arguments) {
				return elevatedFailure(stderr, "--config-dir requires a value")
			}
			configDir = arguments[index+1]
			index++
		default:
			return elevatedFailure(stderr, "неизвестный аргумент привилегированного шага")
		}
	}
	if staging == "" || target == "" || manifestHash == "" {
		return elevatedFailure(stderr, "--staging, --target и --manifest-hash обязательны")
	}
	_ = configDir
	if err := validateElevatedTarget(runtime.GOOS, target); err != nil {
		return elevatedFailure(stderr, err.Error())
	}
	resolvedStaging, err := filepath.EvalSymlinks(staging)
	if err != nil {
		return elevatedFailure(stderr, fmt.Sprintf("проверить staging-папку: %v", err))
	}
	resolvedTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return elevatedFailure(stderr, fmt.Sprintf("проверить целевую папку: %v", err))
	}
	files, err := verifyElevationManifest(resolvedStaging, manifestHash)
	if err != nil {
		return elevatedFailure(stderr, err.Error())
	}
	sort.Strings(files)

	ctx := context.Background()
	controller := newWorkerController()
	if err := controller.Stop(ctx, resolvedTarget, dataDir); err != nil {
		return elevatedFailure(stderr, fmt.Sprintf("остановить Worker: %v", err))
	}

	transactions := make([]*fileTransaction, 0, len(files))
	for _, relative := range files {
		transaction, err := beginFileTransaction(resolvedTarget, resolvedStaging, []string{relative})
		if err != nil {
			rollbackErr := rollbackTransactions(transactions)
			if rollbackErr != nil {
				return elevatedFailure(stderr, fmt.Sprintf("%v (ошибка отката: %v)", err, rollbackErr))
			}
			_ = controller.Start(ctx, resolvedTarget, dataDir)
			return elevatedFailure(stderr, fmt.Sprintf("установить обновление: %v", err))
		}
		transactions = append(transactions, transaction)
	}
	if err := controller.Start(ctx, resolvedTarget, dataDir); err != nil {
		rollbackErr := rollbackTransactions(transactions)
		if rollbackErr != nil {
			return elevatedFailure(stderr, fmt.Sprintf("%v (ошибка отката: %v)", err, rollbackErr))
		}
		_ = controller.Start(ctx, resolvedTarget, dataDir)
		return elevatedFailure(stderr, fmt.Sprintf("запустить Worker после обновления: %v", err))
	}
	if err := commitTransactions(transactions); err != nil {
		rollbackErr := rollbackTransactions(transactions)
		if rollbackErr != nil {
			return elevatedFailure(stderr, fmt.Sprintf("%v (ошибка отката: %v)", err, rollbackErr))
		}
		return elevatedFailure(stderr, fmt.Sprintf("зафиксировать обновление: %v", err))
	}
	fmt.Fprintln(stdout, "Обновление установлено")
	return exitOK
}

func elevatedFailure(stderr *os.File, message string) int {
	fmt.Fprintln(stderr, message)
	return exitInstall
}
