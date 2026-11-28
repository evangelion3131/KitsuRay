//go:build !windows

package main

import "os/exec"

func setDetachedProcess(_ *exec.Cmd, _ string) {}
