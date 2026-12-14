package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultSpeedTestMB         = 1
	defaultSpeedTimeoutSeconds = 15
	defaultSpeedTestWorkers    = 4
	maxSpeedTestWorkers        = 8
	coreReadyTimeout           = 10 * time.Second
	speedSampleDuration        = 3 * time.Second
	speedWarmupBytes           = 64 * 1024
	speedConnectTimeout        = 2 * time.Second
	speedSOCKSHandshakeTimeout = 8 * time.Second
	speedRetryCount            = 3
	speedRetryBackoff          = 200 * time.Millisecond
	corePortRetryCount         = 4
	maxConcurrentCoreTests     = 8
	speedTestHost              = "speed.cloudflare.com"
	speedTestPath              = "/__down"
	speedFallbackQueryKey      = "KITSURAY_retry"
	speedTestURLTemplate       = "https://%s" + speedTestPath + "?bytes=%d"
	speedFallbackURLTemplate   = "https://%s" + speedTestPath + "?bytes=%d&" + speedFallbackQueryKey + "=%d"
)

type speedMeasurementResult struct {
	Mbps     float64
	Status   string
	Category string
	Reason   string
}

type speedFailure struct {
	status    string
	reason    string
	cause     error
	retryable bool
	core      string
	port      int
	stage     string
}

func (failure *speedFailure) Error() string {
	message := failure.reason
	if failure.core != "" || failure.port != 0 || failure.stage != "" {
		var details []string
		if failure.core != "" {
			details = append(details, "ядро "+failure.core)
		}
		if failure.port != 0 {
			details = append(details, fmt.Sprintf("порт %d", failure.port))
		}
		if failure.stage != "" {
			details = append(details, "этап "+failure.stage)
		}
		message = strings.Join(details, ", ") + ": " + message
	}
	if failure.cause != nil {
		return message + ": " + failure.cause.Error()
	}
	return message
}

func (failure *speedFailure) Unwrap() error { return failure.cause }

func newSpeedFailure(status, reason string, cause error) error {
	return &speedFailure{status: status, reason: reason, cause: cause}
}

func newRetryableSpeedFailure(status, reason string, cause error) error {
	return &speedFailure{status: status, reason: reason, cause: cause, retryable: true}
}

type speedEndpoint struct {
	host      string
	port      int
	tlsConfig *tls.Config
}

var cloudflareSpeedEndpoint = speedEndpoint{
	host: speedTestHost,
	port: 443,
}

type coreStarter func(coreAdapter, string, string, int) (*exec.Cmd, *coreOutputLog, error)

type testPortLeases struct {
	sync.Mutex
	ports map[int]struct{}
}

var leasedTestPorts = testPortLeases{ports: make(map[int]struct{})}
var coreMeasurementSlots = make(chan struct{}, maxConcurrentCoreTests)

func normalizeSpeedTestOptions(sizeMB, timeoutSeconds int) (int, time.Duration) {
	switch sizeMB {
	case 1, 5, 10, 50:
	default:
		sizeMB = defaultSpeedTestMB
	}
	switch timeoutSeconds {
	case 1, 2, 3, 5, 10, 15, 20:
	default:
		timeoutSeconds = defaultSpeedTimeoutSeconds
	}
	return sizeMB, time.Duration(timeoutSeconds) * time.Second
}

func normalizeSpeedTestWorkers(workers int) int {
	if workers < 1 || workers > maxSpeedTestWorkers {
		return defaultSpeedTestWorkers
	}
	return workers
}

func measureSpeed(ctx context.Context, core, link string, raw []byte, selected *serverMetadata, sizeMB, timeoutSeconds, workers int) speedMeasurementResult {
	sizeMB, timeout := normalizeSpeedTestOptions(sizeMB, timeoutSeconds)
	workers = normalizeSpeedTestWorkers(workers)
	operationTimeout := coreReadyTimeout + time.Duration(speedRetryCount)*
		(2*(speedSOCKSHandshakeTimeout+2*timeout)+speedSampleDuration) +
		time.Duration(speedRetryCount*(speedRetryCount-1)/2)*speedRetryBackoff + 2*time.Second
	operationContext, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()

	return measureSpeedWithFallbackWorkers(operationContext, core, link, raw, selected, sizeMB, timeout, workers,
		cloudflareSpeedEndpoint, func(adapter coreAdapter, configPath, dataDir string, _ int) (*exec.Cmd, *coreOutputLog, error) {
			return startCoreProcess(adapter, configPath, dataDir)
		})
}

func measureSpeedWithFallback(ctx context.Context, preferred, link string, raw []byte, selected *serverMetadata,
	sizeMB int, timeout time.Duration, endpoint speedEndpoint, starter coreStarter,
) speedMeasurementResult {
	return measureSpeedWithFallbackWorkers(ctx, preferred, link, raw, selected, sizeMB, timeout,
		defaultSpeedTestWorkers, endpoint, starter)
}

func measureSpeedWithFallbackWorkers(ctx context.Context, preferred, link string, raw []byte, selected *serverMetadata,
	sizeMB int, timeout time.Duration, workers int, endpoint speedEndpoint, starter coreStarter,
) speedMeasurementResult {
	workers = normalizeSpeedTestWorkers(workers)
	preparedRaw, preparedSelected, err := prepareSpeedProfile(raw, selected)
	if err != nil {
		return failedSpeedResult("config_invalid", err.Error())
	}
	adapters, err := buildableSpeedAdapters(preferred, link, preparedRaw, preparedSelected)
	if err != nil {
		return speedFailureResult(err)
	}
	var result speedMeasurementResult
	for _, adapter := range adapters {
		debugSpeedf("trying speed-test core=%s", adapter.Name())
		result = measureSpeedWithAdapterWorkers(ctx, adapter, link, preparedRaw, preparedSelected,
			sizeMB, timeout, workers, endpoint, starter)
		if result.Status != "unsupported_by_core" {
			return result
		}
		debugSpeedf("speed-test core unsupported core=%s reason=%q; trying fallback", adapter.Name(), result.Reason)
	}
	return result
}

func prepareSpeedProfile(raw json.RawMessage, selected *serverMetadata) (json.RawMessage, *serverMetadata, error) {
	if len(raw) == 0 {
		return raw, selected, nil
	}
	minimal, metadata, err := minimalSpeedProfile(raw, selected)
	if err != nil {
		return nil, nil, err
	}
	return minimal, metadata, nil
}

func buildableSpeedAdapters(preferred, link string, raw json.RawMessage, selected *serverMetadata) ([]coreAdapter, error) {
	var candidates []coreAdapter
	seen := make(map[string]bool)
	onlyUnsupportedErrors := true
	for _, name := range []string{normalizeCoreName(preferred), "xray", "sing-box", "mihomo"} {
		adapter, err := getCoreAdapter(name)
		if err != nil || seen[adapter.Name()] {
			continue
		}
		seen[adapter.Name()] = true
		if _, err := adapter.BuildConfig(link, raw, selected, 1); err != nil {
			debugSpeedf("speed config unsupported or invalid core=%s error=%q", name, err)
			if !isUnsupportedCoreConfigError(err) {
				onlyUnsupportedErrors = false
			}
			continue
		}
		candidates = append(candidates, adapter)
	}
	if len(candidates) == 0 {
		status := "config_invalid"
		reason := "не удалось собрать конфигурацию для замера"
		if onlyUnsupportedErrors {
			status = "unsupported_by_core"
			reason = "ни одно ядро не поддерживает сервер или транспорт"
		}
		return nil, newSpeedFailure(status, reason, nil)
	}
	return candidates, nil
}

func isUnsupportedCoreConfigError(err error) bool {
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "не поддерж") ||
		strings.Contains(text, "unsupported") ||
		strings.Contains(text, "does not support")
}

func measureSpeedWithAdapter(ctx context.Context, adapter coreAdapter, link string, raw []byte, selected *serverMetadata, sizeMB int, timeout time.Duration, endpoint speedEndpoint, starter coreStarter) (result speedMeasurementResult) {
	return measureSpeedWithAdapterWorkers(ctx, adapter, link, raw, selected, sizeMB, timeout,
		defaultSpeedTestWorkers, endpoint, starter)
}

func measureSpeedWithAdapterWorkers(ctx context.Context, adapter coreAdapter, link string, raw []byte, selected *serverMetadata, sizeMB int, timeout time.Duration, workers int, endpoint speedEndpoint, starter coreStarter) (result speedMeasurementResult) {
	preparedRaw, preparedSelected, err := prepareSpeedProfile(raw, selected)
	if err != nil {
		return failedSpeedResult("config_invalid", err.Error())
	}
	raw, selected = preparedRaw, preparedSelected
	workers = normalizeSpeedTestWorkers(workers)
	startedAt := time.Now()
	debugSpeedf("measurement started core=%s size_mb=%d timeout=%s workers=%d endpoint=%s", adapter.Name(), sizeMB, timeout, workers, endpoint.host)
	port, cleanup, coreLog, err := startTestProxyDetailed(ctx, adapter, link, raw, selected, "speed", starter)
	if err != nil {
		debugSpeedf("measurement startup failed core=%s elapsed=%s status=%s reason=%q", adapter.Name(), time.Since(startedAt), speedFailureStatus(err), err)
		return speedFailureResult(err)
	}
	defer func() {
		if cleanupErr := cleanup(); cleanupErr != nil {
			reason := "не удалось завершить ядро после замера: " + cleanupErr.Error()
			if result.Status != "ok" {
				reason = result.Reason + "; " + reason
			}
			result = speedFailureResult(withSpeedDiagnostics(
				newSpeedFailure("core_failed", reason, cleanupErr), adapter.Name(), port, "очистка"))
		}
		debugSpeedf("measurement finished core=%s elapsed=%s status=%s Mbps=%.3f reason=%q", adapter.Name(), time.Since(startedAt), result.Status, result.Mbps, result.Reason)
	}()
	debugSpeedf("local SOCKS ready core=%s port=%d", adapter.Name(), port)
	return downloadSpeedThroughProxyWithCoreWorkers(ctx, adapter.Name(), port, endpoint, sizeMB, timeout, workers, coreLog)
}

func speedFailureStatus(err error) string {
	var failure *speedFailure
	if errors.As(err, &failure) {
		return failure.status
	}
	return "core_failed"
}

func failedSpeedResult(status, reason string) speedMeasurementResult {
	return speedMeasurementResult{Status: status, Category: speedCategoryForStatus(status), Reason: sanitizeSpeedReason(reason)}
}

func withSpeedDiagnostics(err error, core string, port int, stage string) error {
	if err == nil {
		return nil
	}
	var failure *speedFailure
	if errors.As(err, &failure) {
		copy := *failure
		if copy.core == "" {
			copy.core = core
		}
		if copy.port == 0 {
			copy.port = port
		}
		if copy.stage == "" {
			copy.stage = stage
		}
		return &copy
	}
	return &speedFailure{
		status: "core_failed", reason: err.Error(), cause: err,
		core: core, port: port, stage: stage,
	}
}

func acquireCoreMeasurement(ctx context.Context) error {
	select {
	case coreMeasurementSlots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return newSpeedFailure("timeout", "ожидание свободного слота замера отменено", ctx.Err())
	}
}

func releaseCoreMeasurement() {
	<-coreMeasurementSlots
}

func speedFailureResult(err error) speedMeasurementResult {
	var failure *speedFailure
	if errors.As(err, &failure) {
		return failedSpeedResult(failure.status, failure.Error())
	}
	if errors.Is(err, context.Canceled) {
		return failedSpeedResult("timeout", "замер отменён")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return failedSpeedResult("timeout", "истёк общий таймаут замера")
	}
	return failedSpeedResult("core_failed", err.Error())
}

func startTestProxy(core, link string, raw []byte, selected *serverMetadata, purpose string) (int, func() error, error) {
	adapter, err := getCoreAdapter(core)
	if err != nil {
		return 0, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), coreReadyTimeout+time.Second)
	defer cancel()
	return startTestProxyWith(ctx, adapter, link, raw, selected, purpose, func(adapter coreAdapter, configPath, dataDir string, _ int) (*exec.Cmd, *coreOutputLog, error) {
		return startCoreProcess(adapter, configPath, dataDir)
	})
}

func startTestProxyWith(ctx context.Context, adapter coreAdapter, link string, raw []byte, selected *serverMetadata, purpose string, starter coreStarter) (port int, cleanup func() error, resultErr error) {
	port, cleanup, _, resultErr = startTestProxyDetailed(ctx, adapter, link, raw, selected, purpose, starter)
	return port, cleanup, resultErr
}

func startTestProxyDetailed(ctx context.Context, adapter coreAdapter, link string, raw []byte, selected *serverMetadata, purpose string, starter coreStarter) (int, func() error, *coreOutputLog, error) {
	if err := acquireCoreMeasurement(ctx); err != nil {
		return 0, nil, nil, withSpeedDiagnostics(err, adapter.Name(), 0, "ожидание слота")
	}
	var releaseSlot sync.Once
	releaseSlotOnce := func() {
		releaseSlot.Do(releaseCoreMeasurement)
	}
	slotTransferred := false
	defer func() {
		if !slotTransferred {
			releaseSlotOnce()
		}
	}()

	var lastErr error
	excludedPorts := make(map[int]struct{}, corePortRetryCount)
	for attempt := 1; attempt <= corePortRetryCount; attempt++ {
		port, cleanup, coreLog, err := startTestProxyAttempt(ctx, adapter, link, raw, selected, purpose, starter, excludedPorts)
		if err == nil {
			slotTransferred = true
			return port, func() error {
				defer releaseSlotOnce()
				return cleanup()
			}, coreLog, nil
		}
		lastErr = err
		if port != 0 {
			excludedPorts[port] = struct{}{}
		}
		if !isCorePortCollision(err) || attempt == corePortRetryCount {
			return 0, nil, nil, err
		}
		debugSpeedf("core bind collision; retrying with a new port core=%s attempt=%d/%d error=%q",
			adapter.Name(), attempt, corePortRetryCount, err)
	}
	return 0, nil, nil, lastErr
}

func isCorePortCollision(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "address already in use") ||
		strings.Contains(text, "only one usage of each socket address") ||
		strings.Contains(text, "eaddrinuse")
}

func startTestProxyAttempt(ctx context.Context, adapter coreAdapter, link string, raw []byte, selected *serverMetadata, purpose string, starter coreStarter, excludedPorts map[int]struct{}) (port int, cleanup func() error, coreLog *coreOutputLog, resultErr error) {
	port, releasePort, err := reserveTestPortExcluding(excludedPorts)
	if err != nil {
		return 0, nil, nil, withSpeedDiagnostics(err, adapter.Name(), 0, "выделение порта")
	}
	debugSpeedf("reserved local SOCKS port core=%s port=%d purpose=%s", adapter.Name(), port, purpose)
	releaseOnError := true
	defer func() {
		if releaseOnError {
			releasePort()
		}
	}()

	dir, err := workDir()
	if err != nil {
		return port, nil, nil, withSpeedDiagnostics(err, adapter.Name(), port, "подготовка")
	}
	configPath, err := writeCoreConfig(adapter, link, raw, selected, port, dir, fmt.Sprintf("%s-%d", purpose, port))
	if err != nil {
		return port, nil, nil, withSpeedDiagnostics(
			newSpeedFailure("config_invalid", "не удалось собрать конфигурацию ядра", err),
			adapter.Name(), port, "сборка конфига")
	}
	cmd, coreLog, err := starter(adapter, configPath, dir, port)
	if err != nil {
		_ = os.Remove(configPath)
		return port, nil, nil, withSpeedDiagnostics(err, adapter.Name(), port, "запуск ядра")
	}
	if cmd == nil || cmd.Process == nil {
		_ = os.Remove(configPath)
		return port, nil, nil, withSpeedDiagnostics(
			newSpeedFailure("core_failed", "starter не вернул запущенный процесс", nil),
			adapter.Name(), port, "запуск ядра")
	}
	if coreLog == nil {
		coreLog = &coreOutputLog{}
	}
	coreStartedAt := time.Now()
	debugSpeedf("core process started core=%s port=%d config=%s pid=%d", adapter.Name(), port, configPath, cmd.Process.Pid)

	done := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(done)
	}()
	var cleanupOnce sync.Once
	var cleanupErr error
	cleanup = func() error {
		cleanupOnce.Do(func() {
			debugSpeedf("stopping core process core=%s port=%d", adapter.Name(), port)
			terminateErr := terminateCoreProcess(cmd)
			if !waitForCoreExit(done, 5*time.Second) {
				treeErr := terminateCoreProcess(cmd)
				processErr := cmd.Process.Kill()
				terminateErr = errors.Join(terminateErr, treeErr, processErr)
				if !waitForCoreExit(done, 5*time.Second) {
					cleanupErr = fmt.Errorf("процесс %s не завершился после остановки", adapter.Name())
				}
			}
			select {
			case <-done:
				releasePort()
				if terminateErr != nil && cmd.ProcessState == nil {
					cleanupErr = errors.Join(cleanupErr, fmt.Errorf("остановка дерева процессов %s: %w", adapter.Name(), terminateErr))
				}
			default:
			}
			if err := os.Remove(configPath); err != nil && !os.IsNotExist(err) {
				cleanupErr = errors.Join(cleanupErr, fmt.Errorf("удаление временного конфига: %w", err))
			}
			debugSpeedf("core process stopped core=%s port=%d elapsed=%s exit=%v cleanup_error=%v output=%q",
				adapter.Name(), port, time.Since(coreStartedAt), waitErr, cleanupErr, coreLog.String())
		})
		return cleanupErr
	}

	ready := false
	defer func() {
		if !ready {
			releaseOnError = false
			if cleanupErr := cleanup(); cleanupErr != nil {
				if resultErr == nil {
					resultErr = cleanupErr
				} else {
					resultErr = fmt.Errorf("%w; cleanup: %v", resultErr, cleanupErr)
				}
			}
		}
	}()
	readyContext, cancelReady := context.WithTimeout(ctx, coreReadyTimeout)
	defer cancelReady()
	if err := waitForSOCKSReady(readyContext, port, done); err != nil {
		debugSpeedf("core readiness failed core=%s port=%d elapsed=%s error=%q output=%q",
			adapter.Name(), port, time.Since(coreStartedAt), err, coreLog.String())
		select {
		case <-done:
			return port, nil, nil, withSpeedDiagnostics(coreStartError(adapter.Name(), waitErr, coreLog),
				adapter.Name(), port, "запуск SOCKS")
		default:
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			if ctx.Err() != nil {
				return port, nil, nil, withSpeedDiagnostics(
					newSpeedFailure("timeout", "замер отменён во время запуска ядра", ctx.Err()),
					adapter.Name(), port, "ожидание SOCKS")
			}
			return port, nil, nil, withSpeedDiagnostics(
				newSpeedFailure("core_failed", fmt.Sprintf("локальный SOCKS не готов за %s; stderr: %s",
					coreReadyTimeout, shortCoreOutput(coreLog)), err),
				adapter.Name(), port, "ожидание SOCKS")
		}
		return port, nil, nil, withSpeedDiagnostics(
			newSpeedFailure("core_failed", fmt.Sprintf("локальный SOCKS не готов: %v; stderr: %s", err, shortCoreOutput(coreLog)), nil),
			adapter.Name(), port, "ожидание SOCKS")
	}
	select {
	case <-done:
		return port, nil, nil, withSpeedDiagnostics(coreStartError(adapter.Name(), waitErr, coreLog),
			adapter.Name(), port, "запуск SOCKS")
	default:
	}
	ready = true
	releaseOnError = false
	debugSpeedf("core SOCKS ready core=%s port=%d elapsed=%s", adapter.Name(), port, time.Since(coreStartedAt))
	return port, cleanup, coreLog, nil
}

func waitForCoreExit(done <-chan struct{}, timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}

func shortCoreOutput(log *coreOutputLog) string {
	output := strings.TrimSpace(stripCoreANSI(log.String()))
	if output == "" {
		return "нет вывода"
	}
	if runes := []rune(output); len(runes) > 400 {
		return "…" + string(runes[len(runes)-400:])
	}
	return output
}

func waitForSOCKSReady(ctx context.Context, port int, done <-chan struct{}) error {
	delay := 50 * time.Millisecond
	var lastProbeErr error
	for {
		select {
		case <-done:
			return fmt.Errorf("ядро завершилось до готовности")
		default:
		}
		if err := probeSOCKS5(ctx, port); err == nil {
			return nil
		} else {
			lastProbeErr = err
		}
		timer := time.NewTimer(delay)
		select {
		case <-done:
			timer.Stop()
			return fmt.Errorf("ядро завершилось до готовности: %w", lastProbeErr)
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("SOCKS5 не ответил на handshake: %v: %w", lastProbeErr, ctx.Err())
		case <-timer.C:
		}
		delay = min(delay*2, 400*time.Millisecond)
	}
}

func probeSOCKS5(ctx context.Context, port int) error {
	probeContext, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(probeContext, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(250 * time.Millisecond))
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		return err
	}
	response := make([]byte, 2)
	if _, err := io.ReadFull(conn, response); err != nil {
		return err
	}
	if response[0] != 0x05 || response[1] != 0x00 {
		return fmt.Errorf("SOCKS5 не принял метод без аутентификации")
	}
	return nil
}

func reserveTestPort() (int, func(), error) {
	return reserveTestPortExcluding(nil)
}

func reserveTestPortExcluding(excluded map[int]struct{}) (int, func(), error) {
	for attempt := 0; attempt < 8; attempt++ {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, nil, err
		}
		port := listener.Addr().(*net.TCPAddr).Port
		leasedTestPorts.Lock()
		_, leased := leasedTestPorts.ports[port]
		_, excludedPort := excluded[port]
		exists := leased || excludedPort
		if !exists {
			leasedTestPorts.ports[port] = struct{}{}
		}
		leasedTestPorts.Unlock()
		_ = listener.Close()
		if exists {
			continue
		}
		var once sync.Once
		return port, func() {
			once.Do(func() {
				leasedTestPorts.Lock()
				delete(leasedTestPorts.ports, port)
				leasedTestPorts.Unlock()
			})
		}, nil
	}
	return 0, nil, fmt.Errorf("не удалось зарезервировать уникальный порт")
}

func coreStartError(core string, waitErr error, log *coreOutputLog) error {
	rawOutput := log.String()
	debugSpeedf("core exited before becoming ready core=%s exit=%v output=%q", core, waitErr, rawOutput)
	detail := strings.TrimSpace(stripCoreANSI(rawOutput))
	if waitErr != nil {
		detail = fmt.Sprintf("код завершения: %v; %s", waitErr, detail)
	}
	if detail == "" {
		detail = "ядро завершилось без вывода"
	}
	if runes := []rune(detail); len(runes) > 500 {
		detail = "…" + string(runes[len(runes)-500:])
	}
	status := coreOutputFailureStatus(rawOutput)
	if status == "upstream_failed" {
		status = "core_failed"
	}
	return newSpeedFailure(status, fmt.Sprintf("%s не запустился: %s", core, detail), nil)
}

func downloadSpeedThroughProxy(ctx context.Context, socksPort int, endpoint speedEndpoint, sizeMB int, timeout time.Duration) speedMeasurementResult {
	return downloadSpeedThroughProxyWithCoreLog(ctx, socksPort, endpoint, sizeMB, timeout, nil)
}

func downloadSpeedThroughProxyWithCoreLog(ctx context.Context, socksPort int, endpoint speedEndpoint, sizeMB int, timeout time.Duration, coreLog *coreOutputLog) speedMeasurementResult {
	return downloadSpeedThroughProxyWithCore(ctx, "", socksPort, endpoint, sizeMB, timeout, coreLog)
}

func downloadSpeedThroughProxyWithCore(ctx context.Context, core string, socksPort int, endpoint speedEndpoint, sizeMB int, timeout time.Duration, coreLog *coreOutputLog) speedMeasurementResult {
	return downloadSpeedThroughProxyWithCoreWorkers(ctx, core, socksPort, endpoint, sizeMB, timeout,
		defaultSpeedTestWorkers, coreLog)
}

func downloadSpeedThroughProxyWithCoreWorkers(ctx context.Context, core string, socksPort int, endpoint speedEndpoint, sizeMB int, timeout time.Duration, workers int, coreLog *coreOutputLog) speedMeasurementResult {
	workers = normalizeSpeedTestWorkers(workers)
	var lastErr error
	for attempt := 0; attempt < speedRetryCount; attempt++ {
		debugSpeedf("speed attempt starting attempt=%d/%d socks_port=%d size_mb=%d", attempt+1, speedRetryCount, socksPort, sizeMB)
		if attempt > 0 {
			debugSpeedf("using cache-busted fallback URL on approved host=%s", endpoint.host)
		}
		if attempt > 0 {
			delay := time.Duration(attempt) * speedRetryBackoff
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return speedFailureResult(withSpeedDiagnostics(
					newSpeedFailure("timeout", "замер отменён во время повтора", ctx.Err()),
					core, socksPort, "повтор замера"))
			case <-timer.C:
			}
		}
		mbps, err := runSpeedAttemptDetailed(ctx, core, socksPort, endpoint, sizeMB, timeout, workers, coreLog, attempt > 0)
		if err == nil {
			debugSpeedf("speed attempt succeeded attempt=%d/%d Mbps=%.3f", attempt+1, speedRetryCount, mbps)
			return speedMeasurementResult{Mbps: mbps, Status: "ok"}
		}
		lastErr = err
		debugSpeedf("speed attempt failed attempt=%d/%d status=%s retryable=%t error=%q",
			attempt+1, speedRetryCount, speedFailureStatus(err), isRetryableSpeedFailure(err), err)
		if !isRetryableSpeedFailure(err) || attempt+1 == speedRetryCount {
			break
		}
	}
	debugSpeedf("speed measurement failed status=%s error=%q", speedFailureStatus(lastErr), lastErr)
	return speedFailureResult(lastErr)
}

func isRetryableSpeedFailure(err error) bool {
	var failure *speedFailure
	if errors.As(err, &failure) {
		return failure.retryable
	}
	return false
}

func runSpeedAttempt(ctx context.Context, socksPort int, endpoint speedEndpoint, sizeMB int, timeout time.Duration) (float64, error) {
	return runSpeedAttemptWithCoreLog(ctx, socksPort, endpoint, sizeMB, timeout, nil)
}

func runSpeedAttemptWithCoreLog(ctx context.Context, socksPort int, endpoint speedEndpoint, sizeMB int, timeout time.Duration, coreLog *coreOutputLog) (float64, error) {
	return runSpeedAttemptDetailed(ctx, "", socksPort, endpoint, sizeMB, timeout,
		defaultSpeedTestWorkers, coreLog, false)
}

func runSpeedAttemptDetailed(ctx context.Context, core string, socksPort int, endpoint speedEndpoint, sizeMB int, timeout time.Duration, workers int, coreLog *coreOutputLog, fallbackURL bool) (float64, error) {
	attemptStartedAt := time.Now()
	debugSpeedf("opening warmup request core=%s socks_port=%d tls_http_timeout=%s", core, socksPort, timeout)
	var sampleDeadline atomic.Int64
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: endpoint.host}
	if endpoint.tlsConfig != nil {
		tlsConfig = endpoint.tlsConfig.Clone()
		tlsConfig.MinVersion = tls.VersionTLS12
		if tlsConfig.ServerName == "" {
			tlsConfig.ServerName = endpoint.host
		}
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return socks5DialContextWithCore(ctx, core, socksPort, address, timeout, &sampleDeadline, coreLog)
		},
		TLSClientConfig:       tlsConfig,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		IdleConnTimeout:       10 * time.Second,
		DisableCompression:    true,
		DisableKeepAlives:     true,
		ForceAttemptHTTP2:     false,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}

	warmupTimeout := speedSOCKSHandshakeTimeout + 2*timeout
	warmupContext, cancelWarmup := context.WithTimeout(ctx, warmupTimeout)
	warmup, err := speedRequestWithFallback(warmupContext, client, endpoint, speedWarmupBytes, fallbackURL)
	if err != nil {
		cancelWarmup()
		return 0, withSpeedDiagnostics(err, core, socksPort, "HTTP прогрев")
	}
	if _, err := io.Copy(io.Discard, warmup.Body); err != nil {
		warmup.Body.Close()
		cancelWarmup()
		return 0, withSpeedDiagnostics(classifySpeedNetworkError("ошибка прогрева соединения", err),
			core, socksPort, "HTTP прогрев/чтение")
	}
	if err := warmup.Body.Close(); err != nil {
		cancelWarmup()
		return 0, withSpeedDiagnostics(classifySpeedNetworkError("закрытие ответа прогрева", err),
			core, socksPort, "HTTP прогрев/закрытие")
	}
	cancelWarmup()
	debugSpeedf("warmup completed bytes=%d elapsed=%s", speedWarmupBytes, time.Since(attemptStartedAt))

	chunkBytes := int64(sizeMB) * 1024 * 1024
	totalBytes, err := measureSpeedStreams(ctx, client, endpoint, core, socksPort, chunkBytes,
		timeout, workers, fallbackURL, &sampleDeadline)
	if err != nil {
		return 0, withSpeedDiagnostics(err, core, socksPort, "HTTP загрузка")
	}
	if totalBytes <= 0 {
		return 0, withSpeedDiagnostics(
			newRetryableSpeedFailure("network_error", "сервер не передал данные для замера", nil),
			core, socksPort, "HTTP загрузка")
	}
	mbps := float64(totalBytes*8) / speedSampleDuration.Seconds() / 1_000_000
	if mbps <= 0 {
		return 0, withSpeedDiagnostics(
			newRetryableSpeedFailure("network_error", "получена нулевая скорость при ненулевом размере ответа", nil),
			core, socksPort, "расчёт скорости")
	}
	debugSpeedf("speed sample completed workers=%d bytes=%d elapsed=%s Mbps=%.3f",
		workers, totalBytes, speedSampleDuration, mbps)
	return mbps, nil
}

func measureSpeedStreams(ctx context.Context, client *http.Client, endpoint speedEndpoint, core string,
	socksPort int, chunkBytes int64, timeout time.Duration, workers int, fallbackURL bool,
	sampleDeadline *atomic.Int64,
) (int64, error) {
	workers = normalizeSpeedTestWorkers(workers)
	sampleContext, cancelSample := context.WithCancel(ctx)
	defer cancelSample()

	var sampleStarted atomic.Int64
	var totalBytes atomic.Int64
	var activeRequests atomic.Int64
	var peakActiveRequests atomic.Int64
	var requestCount atomic.Int64
	errorsFound := make(chan error, workers)
	var wait sync.WaitGroup
	var sampleTimer *time.Timer
	sampleEnded := func() bool {
		started := sampleStarted.Load()
		return started != 0 && time.Since(time.Unix(0, started)) >= speedSampleDuration
	}

	for worker := 0; worker < workers; worker++ {
		wait.Add(1)
		go func(worker int) {
			defer wait.Done()
			buffer := make([]byte, 64*1024)
			for {
				if sampleEnded() {
					return
				}
				requestTimeout := speedSOCKSHandshakeTimeout + 2*timeout + speedSampleDuration
				requestContext, cancelRequest := context.WithTimeout(sampleContext, requestTimeout)
				active := activeRequests.Add(1)
				requestCount.Add(1)
				for peak := peakActiveRequests.Load(); active > peak; peak = peakActiveRequests.Load() {
					if peakActiveRequests.CompareAndSwap(peak, active) {
						break
					}
				}
				response, err := speedRequestWithFallback(requestContext, client, endpoint, chunkBytes, fallbackURL)
				if err != nil {
					activeRequests.Add(-1)
					cancelRequest()
					if sampleEnded() {
						return
					}
					select {
					case errorsFound <- classifySpeedNetworkError("не удалось получить данные потока", err):
					default:
					}
					cancelSample()
					return
				}

				var responseBytes int64
				for {
					n, readErr := response.Body.Read(buffer)
					if n > 0 {
						now := time.Now()
						if sampleStarted.CompareAndSwap(0, now.UnixNano()) {
							sampleDeadline.Store(now.Add(speedSampleDuration).UnixNano())
							sampleTimer = time.AfterFunc(speedSampleDuration, cancelSample)
							debugSpeedf("parallel speed sampling started workers=%d", workers)
						}
						totalBytes.Add(int64(n))
						responseBytes += int64(n)
					}
					if readErr != nil {
						if errors.Is(readErr, io.EOF) {
							break
						}
						if sampleEnded() {
							break
						}
						response.Body.Close()
						activeRequests.Add(-1)
						cancelRequest()
						select {
						case errorsFound <- classifySpeedNetworkError("ошибка загрузки данных потока", readErr):
						default:
						}
						cancelSample()
						return
					}
					if sampleEnded() {
						break
					}
				}
				response.Body.Close()
				activeRequests.Add(-1)
				cancelRequest()
				if sampleEnded() {
					return
				}
				if responseBytes == 0 {
					select {
					case errorsFound <- newRetryableSpeedFailure("network_error", "сервер завершил ответ без данных", nil):
					default:
					}
					cancelSample()
					return
				}
			}
		}(worker + 1)
	}
	wait.Wait()
	if sampleTimer != nil {
		sampleTimer.Stop()
	}
	elapsed := time.Duration(0)
	if started := sampleStarted.Load(); started != 0 {
		elapsed = time.Since(time.Unix(0, started))
	}
	debugSpeedf("parallel speed streams finished configured_workers=%d peak_active_requests=%d requests=%d bytes=%d elapsed=%s",
		workers, peakActiveRequests.Load(), requestCount.Load(), totalBytes.Load(), elapsed)
	select {
	case err := <-errorsFound:
		return 0, err
	default:
	}
	if err := ctx.Err(); err != nil && !sampleEnded() {
		return 0, classifySpeedNetworkError("замер скорости отменён", err)
	}
	if sampleStarted.Load() == 0 {
		return 0, newRetryableSpeedFailure("network_error", "потоки не получили данные для замера", nil)
	}
	return totalBytes.Load(), nil
}

func speedRequest(ctx context.Context, client *http.Client, endpoint speedEndpoint, bytes int64) (*http.Response, error) {
	return speedRequestWithFallback(ctx, client, endpoint, bytes, false)
}

func speedRequestWithFallback(ctx context.Context, client *http.Client, endpoint speedEndpoint, bytes int64, fallback bool) (*http.Response, error) {
	targetURL := speedURL(endpoint, bytes)
	if fallback {
		targetURL = speedFallbackURL(endpoint, bytes)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, newSpeedFailure("network_error", "не удалось сформировать запрос скорости", err)
	}
	req.Header.Set("User-Agent", "KitsuRay")
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Cache-Control", "no-cache")
	var tlsHandshakeComplete atomic.Bool
	var responseStarted atomic.Bool
	trace := &httptrace.ClientTrace{
		TLSHandshakeStart: func() {
			debugSpeedf("HTTP TLS handshake started host=%s", endpoint.host)
		},
		TLSHandshakeDone: func(state tls.ConnectionState, err error) {
			tlsHandshakeComplete.Store(err == nil)
			debugSpeedf("HTTP TLS handshake finished host=%s completed=%t version=0x%x error=%q",
				endpoint.host, err == nil, state.Version, err)
		},
		GotFirstResponseByte: func() {
			responseStarted.Store(true)
			debugSpeedf("HTTP response started host=%s", endpoint.host)
		},
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	resp, err := client.Do(req)
	if err != nil {
		debugSpeedf("HTTP request failed host=%s tls_completed=%t response_started=%t error=%q",
			endpoint.host, tlsHandshakeComplete.Load(), responseStarted.Load(), err)
		return nil, classifySpeedNetworkError("не удалось получить ответ от speed.cloudflare.com", err)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		resp.Body.Close()
		return nil, newSpeedFailure("rate_limited", "speed.cloudflare.com ограничил частоту запросов (HTTP 429)", nil)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		resp.Body.Close()
		return nil, newSpeedFailure("network_error", fmt.Sprintf("speed.cloudflare.com ответил %s", resp.Status), nil)
	}
	return resp, nil
}

func speedURL(endpoint speedEndpoint, bytes int64) string {
	return fmt.Sprintf(speedTestURLTemplate, speedEndpointHost(endpoint), bytes)
}

func speedFallbackURL(endpoint speedEndpoint, bytes int64) string {
	return fmt.Sprintf(speedFallbackURLTemplate, speedEndpointHost(endpoint), bytes, time.Now().UnixNano())
}

func speedEndpointHost(endpoint speedEndpoint) string {
	if endpoint.port != 443 {
		return net.JoinHostPort(endpoint.host, strconv.Itoa(endpoint.port))
	}
	return endpoint.host
}

func socks5DialContext(ctx context.Context, socksPort int, target string, timeout time.Duration, sampleDeadline *atomic.Int64, coreLog *coreOutputLog) (net.Conn, error) {
	return socks5DialContextWithCore(ctx, "", socksPort, target, timeout, sampleDeadline, coreLog)
}

func socks5DialContextWithCore(ctx context.Context, core string, socksPort int, target string, timeout time.Duration, sampleDeadline *atomic.Int64, coreLog *coreOutputLog) (net.Conn, error) {
	dialContext, cancel := context.WithTimeout(ctx, speedConnectTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(dialContext, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(socksPort)))
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
			return nil, withSpeedDiagnostics(newRetryableSpeedFailure("timeout", "таймаут подключения к локальному SOCKS-прокси", err),
				core, socksPort, "SOCKS connect")
		}
		return nil, withSpeedDiagnostics(newRetryableSpeedFailure("proxy_unreachable", "локальный SOCKS-прокси недоступен", err),
			core, socksPort, "SOCKS connect")
	}
	closeOnFailure := func(err error, stage string) (net.Conn, error) {
		conn.Close()
		var failure *speedFailure
		if errors.As(err, &failure) {
			return nil, withSpeedDiagnostics(err, core, socksPort, stage)
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || isTimeoutError(err) {
			return nil, withSpeedDiagnostics(newRetryableSpeedFailure("timeout", "таймаут при обмене с локальным SOCKS-прокси", err),
				core, socksPort, stage)
		}
		return nil, withSpeedDiagnostics(newRetryableSpeedFailure("proxy_unreachable", "локальный SOCKS-прокси не завершил обмен", err),
			core, socksPort, stage)
	}
	handshakeDeadline := time.Now().Add(speedSOCKSHandshakeTimeout)
	if parentDeadline, ok := ctx.Deadline(); ok && parentDeadline.Before(handshakeDeadline) {
		handshakeDeadline = parentDeadline
	}
	if err := conn.SetDeadline(handshakeDeadline); err != nil {
		return closeOnFailure(err, "SOCKS handshake")
	}
	stopCancellation := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopCancellation()
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		return closeOnFailure(err, "SOCKS handshake")
	}
	method := make([]byte, 2)
	if _, err := io.ReadFull(conn, method); err != nil {
		return closeOnFailure(err, "SOCKS handshake")
	}
	if method[0] != 0x05 || method[1] != 0x00 {
		return closeOnFailure(fmt.Errorf("SOCKS5 отклонил анонимный метод"), "SOCKS handshake")
	}
	host, portText, err := net.SplitHostPort(target)
	if err != nil {
		return closeOnFailure(err, "SOCKS CONNECT")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 || len(host) > 255 {
		return closeOnFailure(fmt.Errorf("некорректный адрес назначения %q", target), "SOCKS CONNECT")
	}
	request := append([]byte{0x05, 0x01, 0x00, 0x03, byte(len(host))}, []byte(host)...)
	request = append(request, byte(port>>8), byte(port))
	if _, err := conn.Write(request); err != nil {
		return closeOnFailure(err, "SOCKS CONNECT")
	}
	reply := make([]byte, 4)
	if _, err := io.ReadFull(conn, reply); err != nil {
		return closeOnFailure(err, "SOCKS CONNECT")
	}
	if reply[0] != 0x05 || reply[1] != 0x00 {
		coreOutput := ""
		if coreLog != nil {
			coreOutput = coreLog.String()
		}
		debugSpeedf("SOCKS CONNECT rejected code=%d target=%s core_output=%q", reply[1], target, coreOutput)
		return closeOnFailure(socksConnectFailure(reply[1], coreOutput), "SOCKS CONNECT")
	}
	switch reply[3] {
	case 0x01:
		_, err = io.ReadFull(conn, make([]byte, 4+2))
	case 0x03:
		length := make([]byte, 1)
		if _, err = io.ReadFull(conn, length); err == nil {
			_, err = io.ReadFull(conn, make([]byte, int(length[0])+2))
		}
	case 0x04:
		_, err = io.ReadFull(conn, make([]byte, 16+2))
	default:
		err = fmt.Errorf("SOCKS5 вернул неизвестный адресный тип %d", reply[3])
	}
	if err != nil {
		return closeOnFailure(err, "SOCKS CONNECT")
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return closeOnFailure(err, "SOCKS CONNECT")
	}
	return &speedTimeoutConn{Conn: conn, timeout: timeout, sampleDeadline: sampleDeadline}, nil
}

type speedTimeoutConn struct {
	net.Conn
	timeout        time.Duration
	sampleDeadline *atomic.Int64
}

func (conn *speedTimeoutConn) Read(buffer []byte) (int, error) {
	deadline := time.Now().Add(conn.timeout)
	if value := conn.sampleDeadline.Load(); value != 0 {
		sampleEnd := time.Unix(0, value)
		if sampleEnd.Before(deadline) {
			deadline = sampleEnd
		}
	}
	if err := conn.Conn.SetReadDeadline(deadline); err != nil {
		return 0, err
	}
	return conn.Conn.Read(buffer)
}

func (conn *speedTimeoutConn) Write(buffer []byte) (int, error) {
	if err := conn.Conn.SetWriteDeadline(time.Now().Add(conn.timeout)); err != nil {
		return 0, err
	}
	return conn.Conn.Write(buffer)
}

func classifySpeedNetworkError(stage string, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || isTimeoutError(err) {
		return newRetryableSpeedFailure("timeout", stage+" (таймаут)", err)
	}
	var failure *speedFailure
	if errors.As(err, &failure) {
		return err
	}
	return newRetryableSpeedFailure("network_error", stage, err)
}

func isTimeoutError(err error) bool {
	var netErr net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout())
}

func registerSpeedTest(clientID string, requestID int, cancel context.CancelFunc) func() {
	if clientID == "" {
		return func() {}
	}
	speedTests.Lock()
	if speedTests.tests[clientID] == nil {
		speedTests.tests[clientID] = make(map[int]context.CancelFunc)
	}
	speedTests.tests[clientID][requestID] = cancel
	speedTests.Unlock()
	return func() {
		speedTests.Lock()
		delete(speedTests.tests[clientID], requestID)
		if len(speedTests.tests[clientID]) == 0 {
			delete(speedTests.tests, clientID)
		}
		speedTests.Unlock()
	}
}

var speedTests = struct {
	sync.Mutex
	tests map[string]map[int]context.CancelFunc
}{tests: make(map[string]map[int]context.CancelFunc)}

func cancelSpeedTests(clientID string) {
	speedTests.Lock()
	var cancelFunctions []context.CancelFunc
	for _, cancel := range speedTests.tests[clientID] {
		cancelFunctions = append(cancelFunctions, cancel)
	}
	speedTests.Unlock()
	for _, cancel := range cancelFunctions {
		cancel()
	}
}

func cancelAllSpeedTests() {
	speedTests.Lock()
	var cancelFunctions []context.CancelFunc
	for _, tests := range speedTests.tests {
		for _, cancel := range tests {
			cancelFunctions = append(cancelFunctions, cancel)
		}
	}
	speedTests.Unlock()
	for _, cancel := range cancelFunctions {
		cancel()
	}
}
