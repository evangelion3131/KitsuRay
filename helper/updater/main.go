package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func main() {
	os.Exit(runCLI(os.Args[1:], os.Stdout, os.Stderr))
}

func runCLI(arguments []string, stdout, stderr *os.File) int {
	if len(arguments) > 0 && arguments[0] == "--apply-update" {
		return runElevatedApply(arguments[1:], stdout, stderr)
	}
	if len(arguments) > 0 && arguments[0] == "ui" {
		return runUICommand(arguments[1:], stdout, stderr)
	}
	flags := flag.NewFlagSet("vless-eevee-updater", flag.ContinueOnError)
	flags.SetOutput(stderr)
	directory := flags.String("dir", "", "worker and core installation directory")
	extensionDir := flags.String("extension-dir", "", "путь к распакованному расширению")
	releaseURL := flags.String("release-url", "", "base URL for release files (HTTPS or loopback HTTP)")
	dataDir := flags.String("data-dir", "", "worker data directory used when restarting it")
	configDir := flags.String("config-dir", "", "updater settings, log, and lock directory")
	check := flags.Bool("check", false, "check for available updates")
	apply := flags.Bool("apply", false, "download and install available updates")
	yes := flags.Bool("yes", false, "apply updates without confirmation")
	jsonOutput := flags.Bool("json", false, "print structured JSON output")
	if err := flags.Parse(arguments); err != nil {
		if err == flag.ErrHelp {
			return exitOK
		}
		return exitInstall
	}
	if *check == *apply {
		fmt.Fprintln(stderr, "specify exactly one of --check or --apply")
		return exitInstall
	}
	if *directory == "" {
		fmt.Fprintln(stderr, "--dir is required")
		return exitInstall
	}
	resolvedReleaseURL, err := releaseSourceFromEnvironment(*releaseURL)
	if err != nil {
		return emitFailure(stdout, stderr, *jsonOutput || *check, exitInstall, err)
	}
	mode := "check"
	if *apply {
		mode = "apply"
	}
	if mode == "apply" && !*yes {
		fmt.Fprint(stderr, "Install available updates? [y/N] ")
		answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil {
			fmt.Fprintln(stderr, "update cancelled")
			return exitNoUpdate
		}
		if answer != "y\n" && answer != "Y\n" && answer != "yes\n" && answer != "YES\n" {
			fmt.Fprintln(stderr, "update cancelled")
			return exitNoUpdate
		}
	}
	resolvedConfigDir := *configDir
	if resolvedConfigDir == "" {
		configDir, err := os.UserConfigDir()
		if err != nil {
			return emitFailure(stdout, stderr, *jsonOutput || mode == "check", exitPermission, err)
		}
		resolvedConfigDir = filepath.Join(configDir, "vless-eevee")
	}
	if err := os.MkdirAll(resolvedConfigDir, 0700); err != nil {
		return emitFailure(stdout, stderr, *jsonOutput || mode == "check", exitPermission, err)
	}
	logFile, err := os.OpenFile(filepath.Join(resolvedConfigDir, "updater.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return emitFailure(stdout, stderr, *jsonOutput || mode == "check", exitPermission, fmt.Errorf("open updater log: %w", err))
	}
	defer logFile.Close()
	lock, err := acquireUpdaterLock(filepath.Join(resolvedConfigDir, "updater.lock"))
	if err != nil {
		return emitFailure(stdout, stderr, *jsonOutput || mode == "check", exitInstall, err)
	}
	defer releaseUpdaterLock(lock)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	progress := func(message string) {
		fmt.Fprintln(stderr, message)
		fmt.Fprintln(logFile, time.Now().Format(time.RFC3339)+" "+message)
	}
	config, err := loadUpdaterConfig(resolvedConfigDir)
	if err != nil {
		return emitFailure(stdout, stderr, *jsonOutput || mode == "check", exitInstall, err)
	}
	if *extensionDir != "" {
		config.UseUnpackedExtension = true
		config.UnpackedExtensionDir = *extensionDir
		if err := saveUpdaterConfig(resolvedConfigDir, config); err != nil {
			return emitFailure(stdout, stderr, *jsonOutput || mode == "check", exitInstall, err)
		}
	}
	if resolvedReleaseURL != "" {
		fmt.Fprintln(logFile, time.Now().Format(time.RFC3339)+" release_source="+resolvedReleaseURL)
	}
	result, code, operationErr := runOperation(ctx, operationOptions{
		Directory:            *directory,
		DataDirectory:        *dataDir,
		ConfigDirectory:      resolvedConfigDir,
		ReleaseURL:           resolvedReleaseURL,
		Mode:                 mode,
		UseUnpackedExtension: config.UseUnpackedExtension,
		UnpackedExtensionDir: config.UnpackedExtensionDir,
		Progress:             progress,
	})
	if operationErr != nil {
		result.Error = operationErr.Error()
		fmt.Fprintln(logFile, time.Now().Format(time.RFC3339)+" ERROR "+operationErr.Error())
	}
	for name, component := range result.Components {
		if component.Error != "" {
			fmt.Fprintln(logFile, time.Now().Format(time.RFC3339)+" "+name+": "+component.Error)
		}
	}
	fmt.Fprintln(logFile, time.Now().Format(time.RFC3339)+" exit_code="+strconv.Itoa(code))
	if mode == "check" || *jsonOutput {
		encoder := json.NewEncoder(stdout)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(result); err != nil {
			fmt.Fprintln(stderr, err)
			return exitInstall
		}
	} else if operationErr != nil {
		fmt.Fprintln(stderr, operationErr)
	} else {
		fmt.Fprintln(stdout, formatResult(result))
	}
	return code
}

func emitFailure(stdout, stderr *os.File, jsonOutput bool, code int, err error) int {
	if jsonOutput {
		result := UpdateResult{
			Components: make(map[string]ComponentStatus),
			Error:      err.Error(),
		}
		_ = json.NewEncoder(stdout).Encode(result)
	} else {
		fmt.Fprintln(stderr, err)
	}
	return code
}

func formatResult(result UpdateResult) string {
	if result.UpdateAvailable {
		return "Updates are available."
	}
	return "No updates available."
}
