//go:build !linux && !darwin && !windows

package sysproxy

import "fmt"

func newPlatformManager(dataDir string) (Manager, error) {
	return nil, fmt.Errorf("system proxy is unsupported on this platform")
}
