//go:build !windows

package main

func cleanupLegacyProcesses() error {
	return nil
}
