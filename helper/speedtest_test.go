package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeCoreRecord struct {
	core       string
	port       int
	startedAt  time.Time
	configPath string
	cmd        *exec.Cmd
	log        *coreOutputLog
}

func TestFakeSpeedCoreProcess(t *testing.T) {
	if os.Getenv("VLESS_TEST_FAKE_SPEED_CORE") != "1" {
		return
	}
	port, err := strconv.Atoi(os.Getenv("VLESS_TEST_CORE_PORT"))
	if err != nil {
		t.Fatal(err)
	}
	upstream := os.Getenv("VLESS_TEST_UPSTREAM")
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	fmt.Fprintf(os.Stderr, "fake core SOCKS listener ready port=%d\n", port)
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go fakeSpeedSOCKSConnection(conn, upstream)
	}
}

func fakeSpeedSOCKSConnection(conn net.Conn, upstreamAddress string) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	greeting := make([]byte, 2)
	if _, err := io.ReadFull(conn, greeting); err != nil {
		return
	}
	methods := make([]byte, int(greeting[1]))
	if _, err := io.ReadFull(conn, methods); err != nil {
		return
	}
	if _, err := conn.Write([]byte{0x05, 0x00}); err != nil {
		return
	}
	header := make([]byte, 4)
	if _, err := io.ReadFull(conn, header); err != nil {
		return
	}
	var host string
	switch header[3] {
	case 0x01:
		address := make([]byte, 4)
		if _, err := io.ReadFull(conn, address); err != nil {
			return
		}
		host = net.IP(address).String()
	case 0x03:
		length := make([]byte, 1)
		if _, err := io.ReadFull(conn, length); err != nil {
			return
		}
		address := make([]byte, int(length[0]))
		if _, err := io.ReadFull(conn, address); err != nil {
			return
		}
		host = string(address)
	default:
		return
	}
	targetPort := make([]byte, 2)
	if _, err := io.ReadFull(conn, targetPort); err != nil {
		return
	}
	upstream, err := net.DialTimeout("tcp", upstreamAddress, time.Second)
	if err != nil {
		_, _ = conn.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer upstream.Close()
	if _, err := conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}); err != nil {
		return
	}
	if os.Getenv("VLESS_TEST_FAKE_SPEED_CORE") == "1" {
		fmt.Fprintf(os.Stderr, "fake core CONNECT %s:%d -> local upstream\n", host, binaryPort(targetPort))
	}
	_ = conn.SetDeadline(time.Time{})
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, conn)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(conn, upstream)
		done <- struct{}{}
	}()
	<-done
	_ = conn.Close()
	_ = upstream.Close()
	<-done
}

func binaryPort(value []byte) int {
	return int(value[0])<<8 | int(value[1])
}

func TestSpeedMeasurementAcrossCoreAdapters(t *testing.T) {
	requestCount := atomic.Int64{}
	droppedFirstRequest := atomic.Bool{}
	var requestMu sync.Mutex
	var requestSizes []int64
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestCount.Add(1)
		size, err := strconv.ParseInt(request.URL.Query().Get("bytes"), 10, 64)
		if err != nil || request.URL.Path != "/__down" {
			http.Error(writer, "invalid speed request", http.StatusBadRequest)
			return
		}
		if request.Header.Get("User-Agent") != "vless-eevee" || request.Header.Get("Accept-Encoding") != "identity" {
			http.Error(writer, "missing speed-test headers", http.StatusBadRequest)
			return
		}
		requestMu.Lock()
		requestSizes = append(requestSizes, size)
		requestMu.Unlock()
		if droppedFirstRequest.CompareAndSwap(false, true) {
			hijacker, ok := writer.(http.Hijacker)
			if !ok {
				t.Error("TLS test server does not support HTTP hijacking")
				return
			}
			conn, _, err := hijacker.Hijack()
			if err == nil {
				_ = conn.Close()
			}
			return
		}
		writer.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		writer.WriteHeader(http.StatusOK)
		flusher, _ := writer.(http.Flusher)
		chunk := make([]byte, 64*1024)
		for written := int64(0); written < size; {
			n := int64(len(chunk))
			if size-written < n {
				n = size - written
			}
			if _, err := writer.Write(chunk[:n]); err != nil {
				return
			}
			written += n
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(3 * time.Millisecond)
		}
	}))
	defer upstream.Close()

	endpoint, targetAddress := testSpeedEndpoint(t, upstream)
	t.Setenv("VLESS_EEVEE_DATA_DIR", t.TempDir())
	link := "vless://11111111-1111-4111-8111-111111111111@node.example:443?security=none&type=tcp#speed-test"
	type result struct {
		core     string
		port     int
		elapsed  time.Duration
		measure  speedMeasurementResult
		cleanup  error
		record   *fakeCoreRecord
		readyErr error
	}
	results := make(chan result, 3)
	var recordsMu sync.Mutex
	ports := make(map[int]bool)

	for _, coreName := range []string{"xray", "sing-box", "mihomo"} {
		adapter, err := getCoreAdapter(coreName)
		if err != nil {
			t.Fatal(err)
		}
		go func(adapter coreAdapter) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			var record *fakeCoreRecord
			starter := func(adapter coreAdapter, configPath, dataDir string, port int) (*exec.Cmd, *coreOutputLog, error) {
				config, err := os.ReadFile(configPath)
				if err != nil {
					return nil, nil, err
				}
				configText := string(config)
				if !strings.Contains(configText, strconv.Itoa(port)) {
					return nil, nil, fmt.Errorf("%s config does not contain allocated port %d", adapter.Name(), port)
				}
				if adapter.Name() == "mihomo" {
					if !strings.Contains(configText, "bind-address: \"127.0.0.1\"") ||
						!strings.Contains(configText, "socks-port: "+strconv.Itoa(port)) {
						return nil, nil, fmt.Errorf("Mihomo config does not bind SOCKS to allocated localhost port %d", port)
					}
					if strings.Contains(configText, "authentication:") {
						return nil, nil, fmt.Errorf("Mihomo test inbound unexpectedly requires authentication")
					}
				} else {
					if !strings.Contains(configText, `"listen": "127.0.0.1"`) {
						return nil, nil, fmt.Errorf("%s config does not bind its inbound to localhost", adapter.Name())
					}
					if adapter.Name() == "xray" &&
						(!strings.Contains(configText, `"protocol": "socks"`) || !strings.Contains(configText, `"auth": "noauth"`)) {
						return nil, nil, fmt.Errorf("Xray config does not create an unauthenticated SOCKS inbound")
					}
					if adapter.Name() == "sing-box" && !strings.Contains(configText, `"type": "socks"`) {
						return nil, nil, fmt.Errorf("sing-box config does not create a SOCKS inbound")
					}
				}
				cmd := exec.Command(os.Args[0], "-test.run=^TestFakeSpeedCoreProcess$")
				cmd.Env = append(os.Environ(),
					"VLESS_TEST_FAKE_SPEED_CORE=1",
					"VLESS_TEST_CORE_PORT="+strconv.Itoa(port),
					"VLESS_TEST_UPSTREAM="+targetAddress)
				configureCoreProcess(cmd)
				log := &coreOutputLog{}
				cmd.Stdout, cmd.Stderr = log, log
				startedAt := time.Now()
				if err := cmd.Start(); err != nil {
					return nil, nil, err
				}
				record = &fakeCoreRecord{core: adapter.Name(), port: port, startedAt: startedAt, configPath: configPath, cmd: cmd, log: log}
				return cmd, log, nil
			}
			startedAt := time.Now()
			port, cleanup, err := startTestProxyWith(ctx, adapter, link, nil, nil, "speed-integration", starter)
			if err != nil {
				results <- result{core: adapter.Name(), readyErr: err, record: record}
				return
			}
			readyElapsed := time.Since(startedAt)
			downloadStarted := time.Now()
			measurement := downloadSpeedThroughProxy(ctx, port, endpoint, 1, 5*time.Second)
			elapsed := time.Since(downloadStarted)
			cleanupErr := cleanup()
			recordsMu.Lock()
			ports[port] = true
			recordsMu.Unlock()
			t.Logf("%s fake-core: port=%d ready_after=%s sample_elapsed=%s status=%s Mbps=%0.2f cleanup=%v exit=%v stderr=%q upstream_requests=%d",
				adapter.Name(), port, readyElapsed, elapsed, measurement.Status, measurement.Mbps,
				cleanupErr, record.cmd.ProcessState, record.log.String(), requestCount.Load())
			results <- result{core: adapter.Name(), port: port, elapsed: elapsed, measure: measurement, cleanup: cleanupErr, record: record}
		}(adapter)
	}

	for index := 0; index < 3; index++ {
		got := <-results
		if got.readyErr != nil {
			t.Errorf("%s startup failed: %v", got.core, got.readyErr)
			continue
		}
		if got.measure.Status != "ok" || got.measure.Mbps <= 0 {
			t.Errorf("%s measurement = %+v, want positive successful result", got.core, got.measure)
		}
		if got.elapsed < speedSampleDuration {
			t.Errorf("%s sample took %s, expected at least %s", got.core, got.elapsed, speedSampleDuration)
		}
		if got.cleanup != nil {
			t.Errorf("%s cleanup failed: %v", got.core, got.cleanup)
		}
		if got.record == nil || got.record.cmd.ProcessState == nil {
			t.Errorf("%s core process was not reaped", got.core)
		}
		if got.record != nil && strings.Count(got.record.log.String(), "fake core CONNECT") < 2 {
			t.Errorf("%s reused a request connection or skipped a request; expected fresh SOCKS connects: %q",
				got.core, got.record.log.String())
		}
	}
	if len(ports) != 3 {
		t.Errorf("measurement ports were not unique: %v", ports)
	}
	requestMu.Lock()
	defer requestMu.Unlock()
	foundWarmup, foundSample := false, false
	for _, size := range requestSizes {
		foundWarmup = foundWarmup || size == speedWarmupBytes
		foundSample = foundSample || size == 1024*1024
	}
	if !foundWarmup || !foundSample {
		t.Errorf("upstream request order/sizes missing warmup or measured request: %v", requestSizes)
	}
	if !droppedFirstRequest.Load() {
		t.Fatal("network failure retry was not exercised")
	}
}

func TestSpeedMeasurementMaintainsConfiguredConcurrentStreams(t *testing.T) {
	var measuredRequests atomic.Int64
	var activeRequests atomic.Int64
	var peakRequests atomic.Int64
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		size, err := strconv.ParseInt(request.URL.Query().Get("bytes"), 10, 64)
		if err != nil {
			http.Error(writer, "invalid bytes parameter", http.StatusBadRequest)
			return
		}
		writer.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		writer.WriteHeader(http.StatusOK)
		if size == speedWarmupBytes {
			_, _ = writer.Write(make([]byte, size))
			return
		}

		measuredRequests.Add(1)
		active := activeRequests.Add(1)
		for peak := peakRequests.Load(); active > peak; peak = peakRequests.Load() {
			if peakRequests.CompareAndSwap(peak, active) {
				break
			}
		}
		defer activeRequests.Add(-1)
		flusher, _ := writer.(http.Flusher)
		chunk := make([]byte, 16*1024)
		for written := int64(0); written < size; {
			n := int64(len(chunk))
			if size-written < n {
				n = size - written
			}
			if _, err := writer.Write(chunk[:n]); err != nil {
				return
			}
			written += n
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(2 * time.Millisecond)
		}
	}))
	defer upstream.Close()
	endpoint, targetAddress := testSpeedEndpoint(t, upstream)
	t.Setenv("VLESS_EEVEE_DATA_DIR", t.TempDir())
	adapter, err := getCoreAdapter("sing-box")
	if err != nil {
		t.Fatal(err)
	}
	var record *fakeCoreRecord
	starter := testFakeCoreStarter(t, targetAddress, &record)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	port, cleanup, err := startTestProxyWith(ctx, adapter,
		"vless://11111111-1111-4111-8111-111111111111@node.example:443?security=none&type=tcp",
		nil, nil, "parallel-streams", starter)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cleanup(); err != nil {
			t.Errorf("cleanup fake core: %v", err)
		}
	}()

	_, timeout := normalizeSpeedTestOptions(1, 3)
	startedAt := time.Now()
	result := downloadSpeedThroughProxyWithCoreWorkers(ctx, adapter.Name(), port, endpoint, 1, timeout, 4, record.log)
	if result.Status != "ok" || result.Mbps <= 0 {
		t.Fatalf("parallel measurement = %+v, want successful positive speed", result)
	}
	if elapsed := time.Since(startedAt); elapsed < speedSampleDuration {
		t.Fatalf("measurement took %s, expected at least %s", elapsed, speedSampleDuration)
	}
	if got := peakRequests.Load(); got != 4 {
		t.Fatalf("peak active measured requests = %d, want all 4 workers active", got)
	}
	if got := measuredRequests.Load(); got <= 4 {
		t.Fatalf("measured request count = %d, want workers to start replacement requests", got)
	}
	deadline := time.Now().Add(2 * time.Second)
	for activeRequests.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := activeRequests.Load(); got != 0 {
		t.Fatalf("active upstream requests after measurement = %d, want 0", got)
	}
}

func TestOneSecondTimeoutAppliesPerNetworkAttempt(t *testing.T) {
	var requests atomic.Int64
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		select {
		case <-request.Context().Done():
			return
		case <-time.After(2 * time.Second):
		}
		writer.Header().Set("Content-Length", strconv.Itoa(speedWarmupBytes))
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write(make([]byte, speedWarmupBytes))
	}))
	defer upstream.Close()
	endpoint, targetAddress := testSpeedEndpoint(t, upstream)
	t.Setenv("VLESS_EEVEE_DATA_DIR", t.TempDir())
	adapter, err := getCoreAdapter("sing-box")
	if err != nil {
		t.Fatal(err)
	}
	var record *fakeCoreRecord
	starter := testFakeCoreStarter(t, targetAddress, &record)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	port, cleanup, err := startTestProxyWith(ctx, adapter,
		"vless://11111111-1111-4111-8111-111111111111@node.example:443?security=none&type=tcp",
		nil, nil, "one-second-timeout", starter)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cleanup(); err != nil {
			t.Errorf("cleanup fake core: %v", err)
		}
	}()

	_, timeout := normalizeSpeedTestOptions(1, 1)
	startedAt := time.Now()
	result := downloadSpeedThroughProxyWithCoreWorkers(ctx, adapter.Name(), port, endpoint, 1, timeout, 4, record.log)
	elapsed := time.Since(startedAt)
	if result.Status != "timeout" {
		t.Fatalf("one-second timeout result = %+v, want timeout status", result)
	}
	if elapsed >= 6*time.Second {
		t.Fatalf("three one-second attempts took %s, expected under 6 seconds", elapsed)
	}
	if got := requests.Load(); got != speedRetryCount {
		t.Fatalf("upstream request count = %d, want %d one-second warmup attempts", got, speedRetryCount)
	}
}

func TestSpeedWarmupAllowsSlowFirstHTTPResponse(t *testing.T) {
	var warmupRequests atomic.Int64
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		size, err := strconv.ParseInt(request.URL.Query().Get("bytes"), 10, 64)
		if err != nil {
			http.Error(writer, "invalid bytes parameter", http.StatusBadRequest)
			return
		}
		if size == speedWarmupBytes && warmupRequests.Add(1) == 1 {
			time.Sleep(4 * time.Second)
		}
		writer.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write(make([]byte, size))
	}))
	defer upstream.Close()
	endpoint, targetAddress := testSpeedEndpoint(t, upstream)
	t.Setenv("VLESS_EEVEE_DATA_DIR", t.TempDir())
	adapter, err := getCoreAdapter("sing-box")
	if err != nil {
		t.Fatal(err)
	}
	var record *fakeCoreRecord
	starter := testFakeCoreStarter(t, targetAddress, &record)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	port, cleanup, err := startTestProxyWith(ctx, adapter,
		"vless://11111111-1111-4111-8111-111111111111@node.example:443?security=none&type=tcp",
		nil, nil, "slow-warmup", starter)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cleanup(); err != nil {
			t.Errorf("cleanup fake core: %v", err)
		}
	}()
	_, timeout := normalizeSpeedTestOptions(1, 5)
	result := downloadSpeedThroughProxyWithCore(ctx, adapter.Name(), port, endpoint, 1, timeout, record.log)
	if result.Status != "ok" || result.Mbps <= 0 {
		t.Fatalf("slow-warmup measurement = %+v, want successful positive speed", result)
	}
	if got := warmupRequests.Load(); got != 1 {
		t.Fatalf("slow warmup made %d attempts, want one (legacy 3s timeout should migrate to safer default)", got)
	}
}

func TestSpeedWarmupAllowsSlowTLSHandshake(t *testing.T) {
	var handshakes atomic.Int64
	upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		size, err := strconv.ParseInt(request.URL.Query().Get("bytes"), 10, 64)
		if err != nil {
			http.Error(writer, "invalid bytes parameter", http.StatusBadRequest)
			return
		}
		writer.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write(make([]byte, size))
	}))
	upstream.TLS = &tls.Config{
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			handshakes.Add(1)
			time.Sleep(4 * time.Second)
			return nil, nil
		},
	}
	upstream.StartTLS()
	defer upstream.Close()
	endpoint, targetAddress := testSpeedEndpoint(t, upstream)
	t.Setenv("VLESS_EEVEE_DATA_DIR", t.TempDir())
	adapter, err := getCoreAdapter("sing-box")
	if err != nil {
		t.Fatal(err)
	}
	var record *fakeCoreRecord
	starter := testFakeCoreStarter(t, targetAddress, &record)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	port, cleanup, err := startTestProxyWith(ctx, adapter,
		"vless://11111111-1111-4111-8111-111111111111@node.example:443?security=none&type=tcp",
		nil, nil, "slow-tls-handshake", starter)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cleanup(); err != nil {
			t.Errorf("cleanup fake core: %v", err)
		}
	}()
	_, timeout := normalizeSpeedTestOptions(1, 5)
	result := downloadSpeedThroughProxyWithCore(ctx, adapter.Name(), port, endpoint, 1, timeout, record.log)
	if result.Status != "ok" || result.Mbps <= 0 {
		t.Fatalf("slow-TLS-warmup measurement = %+v, want successful positive speed", result)
	}
	if got := handshakes.Load(); got < 2 {
		t.Fatalf("TLS handshake count = %d, want warmup and measured request", got)
	}
}

func TestSpeedCancellationStopsCore(t *testing.T) {
	requestStarted := make(chan struct{}, 1)
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		select {
		case requestStarted <- struct{}{}:
		default:
		}
		<-request.Context().Done()
	}))
	defer upstream.Close()
	endpoint, targetAddress := testSpeedEndpoint(t, upstream)
	t.Setenv("VLESS_EEVEE_DATA_DIR", t.TempDir())
	adapter, err := getCoreAdapter("sing-box")
	if err != nil {
		t.Fatal(err)
	}
	var record *fakeCoreRecord
	starter := testFakeCoreStarter(t, targetAddress, &record)
	ctx, cancel := context.WithCancel(context.Background())
	resultChannel := make(chan speedMeasurementResult, 1)
	go func() {
		resultChannel <- measureSpeedWithAdapter(ctx, adapter,
			"vless://11111111-1111-4111-8111-111111111111@node.example:443?security=none&type=tcp",
			nil, nil, 1, time.Second, endpoint, starter)
	}()
	select {
	case <-requestStarted:
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("speed request did not reach local fake upstream")
	}
	cancel()
	select {
	case result := <-resultChannel:
		if result.Status != "timeout" {
			t.Fatalf("cancelled speed test = %+v, want timeout status", result)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("cancelled speed test did not return")
	}
	if record == nil || record.cmd.ProcessState == nil {
		t.Fatal("cancelled speed test left its core process running")
	}
	if _, err := os.Stat(record.configPath); !os.IsNotExist(err) {
		t.Errorf("cancelled speed test left config %s behind (stat error %v)", record.configPath, err)
	}
	if conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(record.port)), 100*time.Millisecond); err == nil {
		_ = conn.Close()
		t.Errorf("cancelled speed test left SOCKS port %d accepting connections", record.port)
	}
	t.Logf("cancelled fake-core: port=%d exit=%v stderr=%q", record.port, record.cmd.ProcessState, record.log.String())
}

func TestSpeedMeasurementRejectsEmptyResponse(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	endpoint, targetAddress := testSpeedEndpoint(t, server)
	t.Setenv("VLESS_EEVEE_DATA_DIR", t.TempDir())
	adapter, err := getCoreAdapter("xray")
	if err != nil {
		t.Fatal(err)
	}
	var record *fakeCoreRecord
	starter := testFakeCoreStarter(t, targetAddress, &record)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	port, cleanup, err := startTestProxyWith(ctx, adapter,
		"vless://11111111-1111-4111-8111-111111111111@node.example:443?security=none&type=tcp",
		nil, nil, "empty-response", starter)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cleanup(); err != nil {
			t.Errorf("cleanup fake core: %v", err)
		}
	}()
	result := downloadSpeedThroughProxy(ctx, port, endpoint, 1, time.Second)
	if result.Status != "network_error" || result.Mbps != 0 {
		t.Fatalf("empty response result = %+v, want explicit network_error without a speed", result)
	}
}

func TestSpeedRequestClassifiesRateLimit(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	endpoint, _ := testSpeedEndpoint(t, server)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{
		TLSClientConfig: endpoint.tlsConfig,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, target.Host)
		},
	}
	defer transport.CloseIdleConnections()
	_, err = speedRequest(context.Background(), &http.Client{Transport: transport}, endpoint, speedWarmupBytes)
	var failure *speedFailure
	if !errors.As(err, &failure) || failure.status != "rate_limited" {
		t.Fatalf("speedRequest error = %v, want rate_limited", err)
	}
}

func TestSpeedRequestLogsTLSHandshakeEOF(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			_ = conn.Close()
		}
	}()
	address := listener.Addr().String()
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", address)
		},
	}
	defer transport.CloseIdleConnections()

	var logOutput strings.Builder
	speedDebug.RLock()
	oldLogger, oldFile := speedDebug.logger, speedDebug.file
	speedDebug.RUnlock()
	setSpeedDebugLogger(log.New(&logOutput, "", 0), nil)
	t.Cleanup(func() {
		setSpeedDebugLogger(oldLogger, oldFile)
	})
	_, err = speedRequestWithFallback(context.Background(), &http.Client{Transport: transport},
		speedEndpoint{host: speedTestHost, port: listener.Addr().(*net.TCPAddr).Port}, speedWarmupBytes, false)
	if err == nil || !isRetryableSpeedFailure(err) {
		t.Fatalf("speed request error = %v, want retryable TLS connection EOF", err)
	}
	if got := logOutput.String(); !strings.Contains(got, "TLS handshake finished") ||
		!strings.Contains(got, "completed=false") || !strings.Contains(got, "tls_completed=false") {
		t.Fatalf("debug log = %q, want TLS handshake failure details", got)
	}
}

func TestSpeedRequestDoesNotRetryHTTPFailure(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "temporarily unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	endpoint, _ := testSpeedEndpoint(t, server)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{
		TLSClientConfig: endpoint.tlsConfig,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, target.Host)
		},
	}
	defer transport.CloseIdleConnections()
	_, err = speedRequest(context.Background(), &http.Client{Transport: transport}, endpoint, speedWarmupBytes)
	var failure *speedFailure
	if !errors.As(err, &failure) || failure.status != "network_error" || isRetryableSpeedFailure(err) {
		t.Fatalf("HTTP 503 error = %v, want non-retryable network_error", err)
	}
}

func TestSpeedFailureRetryPolicy(t *testing.T) {
	tests := []struct {
		status    string
		retryable bool
	}{
		{status: "timeout", retryable: true},
		{status: "network_error", retryable: true},
		{status: "proxy_unreachable", retryable: true},
		{status: "core_failed"},
		{status: "rate_limited"},
	}
	for _, test := range tests {
		err := newSpeedFailure(test.status, "test failure", nil)
		if test.retryable {
			err = newRetryableSpeedFailure(test.status, "test failure", nil)
		}
		if got := isRetryableSpeedFailure(err); got != test.retryable {
			t.Errorf("%s retryable = %v, want %v", test.status, got, test.retryable)
		}
	}
}

func TestReserveTestPortIsLoopbackAndLeasesAreUnique(t *testing.T) {
	first, releaseFirst, err := reserveTestPort()
	if err != nil {
		t.Fatal(err)
	}
	defer releaseFirst()
	second, releaseSecond, err := reserveTestPort()
	if err != nil {
		t.Fatal(err)
	}
	defer releaseSecond()
	if first == second {
		t.Fatalf("concurrent test port lease reused port %d", first)
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(first)))
	if err != nil {
		t.Fatalf("selected port %d is not available on loopback after reservation: %v", first, err)
	}
	if got := listener.Addr().(*net.TCPAddr).IP.String(); got != "127.0.0.1" {
		t.Fatalf("reservation listener bound to %s, want 127.0.0.1", got)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWaitForSOCKSReadyRequiresHandshake(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		greeting := make([]byte, 3)
		if _, err := io.ReadFull(conn, greeting); err != nil {
			return
		}
		if string(greeting) != string([]byte{0x05, 0x01, 0x00}) {
			return
		}
		_, _ = conn.Write([]byte{0x05, 0x00})
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := waitForSOCKSReady(ctx, port, done); err != nil {
		t.Fatalf("SOCKS readiness handshake failed: %v", err)
	}
}

func TestWaitForSOCKSReadyReturnsWhenCoreExits(t *testing.T) {
	done := make(chan struct{})
	close(done)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := waitForSOCKSReady(ctx, 1, done); err == nil || !strings.Contains(err.Error(), "завершилось") {
		t.Fatalf("readiness error = %v, want immediate core-exit error", err)
	}
}

func TestSOCKS5DialUsesRemoteDNS(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	gotTarget := make(chan string, 1)
	serverErr := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverErr <- err
			return
		}
		defer conn.Close()
		greeting := make([]byte, 3)
		if _, err := io.ReadFull(conn, greeting); err != nil {
			serverErr <- err
			return
		}
		if _, err := conn.Write([]byte{0x05, 0x00}); err != nil {
			serverErr <- err
			return
		}
		header := make([]byte, 5)
		if _, err := io.ReadFull(conn, header); err != nil {
			serverErr <- err
			return
		}
		if header[3] != 0x03 {
			serverErr <- fmt.Errorf("SOCKS address type = %d, want domain name", header[3])
			return
		}
		address := make([]byte, int(header[4])+2)
		if _, err := io.ReadFull(conn, address); err != nil {
			serverErr <- err
			return
		}
		gotTarget <- string(address[:len(address)-2])
		if _, err := conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0x01, 0xbb}); err != nil {
			serverErr <- err
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := socks5DialContextWithCore(ctx, "sing-box", port, "speed.cloudflare.com:443",
		time.Second, &atomic.Int64{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	select {
	case target := <-gotTarget:
		if target != "speed.cloudflare.com" {
			t.Fatalf("SOCKS target = %q, want domain sent to proxy", target)
		}
	case err := <-serverErr:
		if err != nil {
			t.Fatal(err)
		}
		t.Fatal("SOCKS target was not received")
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SOCKS target")
	}
}

func TestSOCKSFailureIncludesCorePortAndStage(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = socks5DialContextWithCore(context.Background(), "mihomo", port, "speed.cloudflare.com:443",
		time.Second, &atomic.Int64{}, nil)
	if err == nil {
		t.Fatal("SOCKS connection to a closed port unexpectedly succeeded")
	}
	for _, expected := range []string{"ядро mihomo", fmt.Sprintf("порт %d", port), "этап SOCKS connect"} {
		if !strings.Contains(err.Error(), expected) {
			t.Errorf("SOCKS error %q does not contain %q", err, expected)
		}
	}
}

func TestSpeedFallbackURLUsesSameHostWithCacheBust(t *testing.T) {
	endpoint := speedEndpoint{host: speedTestHost, port: 443}
	primary, err := url.Parse(speedURL(endpoint, 1024))
	if err != nil {
		t.Fatal(err)
	}
	fallback, err := url.Parse(speedFallbackURL(endpoint, 1024))
	if err != nil {
		t.Fatal(err)
	}
	if primary.Host != fallback.Host || primary.Path != fallback.Path {
		t.Fatalf("fallback URL changed approved host/path: primary=%s fallback=%s", primary, fallback)
	}
	if fallback.Query().Get("bytes") != "1024" || fallback.Query().Get(speedFallbackQueryKey) == "" {
		t.Fatalf("fallback URL missing size/cache-bust query: %s", fallback)
	}
}

func TestPortCollisionRetriesOnDifferentPort(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer upstream.Close()
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VLESS_EEVEE_DATA_DIR", t.TempDir())
	adapter, err := getCoreAdapter("xray")
	if err != nil {
		t.Fatal(err)
	}
	record := new(*fakeCoreRecord)
	fakeStarter := testFakeCoreStarter(t, target.Host, record)
	calls := 0
	var selectedPorts []int
	starter := func(adapter coreAdapter, configPath, dataDir string, port int) (*exec.Cmd, *coreOutputLog, error) {
		calls++
		selectedPorts = append(selectedPorts, port)
		if calls == 1 {
			return nil, nil, fmt.Errorf("listen tcp 127.0.0.1:%d: bind: address already in use", port)
		}
		return fakeStarter(adapter, configPath, dataDir, port)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	port, cleanup, err := startTestProxyWith(ctx, adapter,
		"vless://11111111-1111-4111-8111-111111111111@node.example:443?security=none&type=tcp",
		nil, nil, "port-retry-test", starter)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(selectedPorts) != 2 || selectedPorts[0] == selectedPorts[1] || port != selectedPorts[1] {
		t.Fatalf("port retry calls=%d ports=%v returned=%d", calls, selectedPorts, port)
	}
	if err := cleanup(); err != nil {
		t.Fatalf("cleanup after port retry: %v", err)
	}
	if record == nil || (*record).cmd.ProcessState == nil {
		t.Fatal("retry core process was not reaped")
	}
}

func TestSpeedMeasurementSemaphoreLimitsConcurrency(t *testing.T) {
	capacity := cap(coreMeasurementSlots)
	if capacity != 8 {
		t.Fatalf("core-test concurrency = %d, want 8", capacity)
	}
	for i := 0; i < capacity; i++ {
		if err := acquireCoreMeasurement(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	held := capacity
	defer func() {
		for i := 0; i < held; i++ {
			releaseCoreMeasurement()
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := acquireCoreMeasurement(ctx); err == nil {
		releaseCoreMeasurement()
		t.Fatal("acquired a speed-test slot while all slots were occupied")
	}

	releaseCoreMeasurement()
	held--
	if err := acquireCoreMeasurement(context.Background()); err != nil {
		t.Fatalf("did not acquire released speed-test slot: %v", err)
	}
	held++
}

func testSpeedEndpoint(t *testing.T, server *httptest.Server) (speedEndpoint, string) {
	t.Helper()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(target.Port())
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(server.TLS.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(certificate)
	serverName := "localhost"
	if len(certificate.DNSNames) > 0 {
		serverName = certificate.DNSNames[0]
	}
	return speedEndpoint{
		host: speedTestHost,
		port: port,
		tlsConfig: &tls.Config{
			RootCAs:    roots,
			ServerName: serverName,
			MinVersion: tls.VersionTLS12,
		},
	}, target.Host
}

func testFakeCoreStarter(t *testing.T, targetAddress string, record **fakeCoreRecord) coreStarter {
	t.Helper()
	return func(adapter coreAdapter, configPath, _ string, port int) (*exec.Cmd, *coreOutputLog, error) {
		config, err := os.ReadFile(configPath)
		if err != nil {
			return nil, nil, err
		}
		if !strings.Contains(string(config), strconv.Itoa(port)) {
			return nil, nil, fmt.Errorf("%s config does not contain allocated port %d", adapter.Name(), port)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestFakeSpeedCoreProcess$")
		cmd.Env = append(os.Environ(),
			"VLESS_TEST_FAKE_SPEED_CORE=1",
			"VLESS_TEST_CORE_PORT="+strconv.Itoa(port),
			"VLESS_TEST_UPSTREAM="+targetAddress)
		configureCoreProcess(cmd)
		log := &coreOutputLog{}
		cmd.Stdout, cmd.Stderr = log, log
		if err := cmd.Start(); err != nil {
			return nil, nil, err
		}
		*record = &fakeCoreRecord{core: adapter.Name(), port: port, startedAt: time.Now(), configPath: configPath, cmd: cmd, log: log}
		return cmd, log, nil
	}
}
