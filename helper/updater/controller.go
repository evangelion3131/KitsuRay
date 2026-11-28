package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const workerListenAddress = "127.0.0.1:17837"

var errPermissionDenied = errors.New("permission denied")

type workerController interface {
	Stop(context.Context, string, string) error
	Start(context.Context, string, string) error
}

type platformWorkerController struct {
	goos string
}

func newWorkerController() workerController {
	return platformWorkerController{goos: runtime.GOOS}
}

func (controller platformWorkerController) Stop(ctx context.Context, directory, dataDir string) error {
	helper := filepath.Join(directory, executableName("helper", controller.goos))
	switch controller.goos {
	case "linux":
		if exists("/lib/systemd/system/vless-eevee-worker.service",
			"/usr/lib/systemd/system/vless-eevee-worker.service",
			"/etc/systemd/system/vless-eevee-worker.service") {
			if err := runSystemCommand(ctx, "systemctl", "stop", "vless-eevee-worker.service"); err != nil {
				return err
			}
			if err := waitForWorker(ctx, false); err == nil {
				return nil
			}
			return runHelperControl(ctx, filepath.Join(directory, executableName("helper", controller.goos)), dataDir, "-stop")
		}
	case "darwin":
		if _, err := os.Stat("/Library/LaunchDaemons/com.vless.eevee.worker.plist"); err == nil {
			loaded, err := macWorkerLoaded(ctx)
			if err != nil {
				return err
			}
			if loaded {
				if err := runSystemCommand(ctx, "launchctl", "bootout", "system/com.vless.eevee.worker"); err != nil {
					return err
				}
				return waitForWorker(ctx, false)
			}
		}
	}
	return runHelperControl(ctx, helper, dataDir, "-stop")
}

func (controller platformWorkerController) Start(ctx context.Context, directory, dataDir string) error {
	switch controller.goos {
	case "linux":
		if exists("/lib/systemd/system/vless-eevee-worker.service",
			"/usr/lib/systemd/system/vless-eevee-worker.service",
			"/etc/systemd/system/vless-eevee-worker.service") {
			if err := runSystemCommand(ctx, "systemctl", "start", "vless-eevee-worker.service"); err != nil {
				return err
			}
			return waitForWorker(ctx, true)
		}
	case "darwin":
		if _, err := os.Stat("/Library/LaunchDaemons/com.vless.eevee.worker.plist"); err == nil {
			loaded, err := macWorkerLoaded(ctx)
			if err != nil {
				return err
			}
			if loaded {
				return waitForWorker(ctx, true)
			}
			if err := runSystemCommand(ctx, "launchctl", "bootstrap", "system", "/Library/LaunchDaemons/com.vless.eevee.worker.plist"); err != nil {
				return err
			}
			return waitForWorker(ctx, true)
		}
	}
	helper := filepath.Join(directory, executableName("helper", controller.goos))
	return startDetachedWorker(ctx, helper, dataDir, controller.goos)
}

func macWorkerLoaded(ctx context.Context) (bool, error) {
	commandCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(commandCtx, "launchctl", "print", "system/com.vless.eevee.worker").CombinedOutput()
	if err == nil {
		return true, nil
	}
	detail := strings.ToLower(string(output))
	if strings.Contains(detail, "could not find service") || strings.Contains(detail, "service not found") {
		return false, nil
	}
	if isPermissionFailure(err, string(output)) {
		return false, fmt.Errorf("%w: launchctl print: %s", errPermissionDenied, strings.TrimSpace(string(output)))
	}
	return false, fmt.Errorf("launchctl print worker: %s", strings.TrimSpace(string(output)))
}

func runHelperControl(ctx context.Context, helper, dataDir, command string) error {
	if _, err := os.Stat(helper); err != nil {
		return fmt.Errorf("worker binary is not available: %w", err)
	}
	args := []string{command}
	if dataDir != "" {
		args = append(args, "-data-dir", dataDir)
	}
	if err := runSystemCommand(ctx, helper, args...); err != nil {
		return err
	}
	if command == "-stop" {
		return waitForWorker(ctx, false)
	}
	return nil
}

func runSystemCommand(ctx context.Context, name string, args ...string) error {
	commandCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	output, err := exec.CommandContext(commandCtx, name, args...).CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(output))
		if detail == "" {
			detail = err.Error()
		}
		if isPermissionFailure(err, detail) {
			return fmt.Errorf("%w: %s: %s", errPermissionDenied, name, detail)
		}
		return fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), detail)
	}
	return nil
}

func startDetachedWorker(ctx context.Context, helper, dataDir, goos string) error {
	if _, err := os.Stat(helper); err != nil {
		return fmt.Errorf("worker binary is not available: %w", err)
	}
	args := []string{"-daemon"}
	if dataDir != "" {
		args = append(args, "-data-dir", dataDir)
	}
	command := exec.Command(helper, args...)
	setDetachedProcess(command, goos)
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	if err := command.Start(); err != nil {
		if isPermissionFailure(err, err.Error()) {
			return fmt.Errorf("%w: start worker: %v", errPermissionDenied, err)
		}
		return fmt.Errorf("start worker: %w", err)
	}
	if err := command.Process.Release(); err != nil {
		return err
	}
	return waitForWorker(ctx, true)
}

func executableName(name, goos string) string {
	if goos == "windows" {
		return name + ".exe"
	}
	return name
}

func exists(paths ...string) bool {
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

func isPermissionFailure(err error, output string) bool {
	if errors.Is(err, os.ErrPermission) {
		return true
	}
	lower := strings.ToLower(output)
	for _, marker := range []string{
		"permission denied", "access is denied", "not permitted",
		"authentication is required", "must be authenticated",
		"operation not permitted", "access denied",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func waitForWorker(parent context.Context, running bool) error {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		connection, err := net.DialTimeout("tcp", workerListenAddress, 150*time.Millisecond)
		isRunning := err == nil
		if connection != nil {
			_ = connection.Close()
		}
		if isRunning == running {
			return nil
		}
		select {
		case <-ctx.Done():
			state := "start"
			if !running {
				state = "stop"
			}
			return fmt.Errorf("timed out waiting for Worker to %s", state)
		case <-ticker.C:
		}
	}
}
