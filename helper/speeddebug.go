package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
)

var speedDebug = struct {
	sync.RWMutex
	logger *log.Logger
	file   *os.File
}{}

func initSpeedDebugLogging() {
	if os.Getenv("VLESS_EEVEE_DEBUG") != "1" {
		return
	}

	configDir, err := os.UserConfigDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "speed debug: locate config directory: %v\n", err)
		setSpeedDebugLogger(log.New(os.Stderr, "speed-debug ", log.LstdFlags|log.Lmicroseconds), nil)
		return
	}
	directory := filepath.Join(configDir, "vless-eevee")
	if err := os.MkdirAll(directory, 0700); err != nil {
		fmt.Fprintf(os.Stderr, "speed debug: create log directory %s: %v\n", directory, err)
		setSpeedDebugLogger(log.New(os.Stderr, "speed-debug ", log.LstdFlags|log.Lmicroseconds), nil)
		return
	}
	path := filepath.Join(directory, "helper-debug.log")
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "speed debug: open log file %s: %v\n", path, err)
		setSpeedDebugLogger(log.New(os.Stderr, "speed-debug ", log.LstdFlags|log.Lmicroseconds), nil)
		return
	}
	setSpeedDebugLogger(log.New(io.MultiWriter(os.Stderr, file), "speed-debug ", log.LstdFlags|log.Lmicroseconds), file)
	debugSpeedf("debug logging enabled; file=%s", path)
}

func setSpeedDebugLogger(logger *log.Logger, file *os.File) {
	speedDebug.Lock()
	speedDebug.logger = logger
	speedDebug.file = file
	speedDebug.Unlock()
}

func debugSpeedf(format string, arguments ...any) {
	speedDebug.RLock()
	logger := speedDebug.logger
	speedDebug.RUnlock()
	if logger != nil {
		logger.Printf(format, arguments...)
	}
}
