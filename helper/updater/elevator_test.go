package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type mockElevator struct {
	err      error
	requests []ElevatorRequest
}

func (mock *mockElevator) Elevate(_ context.Context, request ElevatorRequest) error {
	mock.requests = append(mock.requests, request)
	return mock.err
}

func TestElevatorCancellation(t *testing.T) {
	mock := &mockElevator{err: errElevationCancelled}
	err := mock.Elevate(context.Background(), ElevatorRequest{})
	if !errors.Is(err, errElevationCancelled) {
		t.Fatalf("Elevate error = %v, want cancelled", err)
	}
}

func TestWindowsArgumentLine(t *testing.T) {
	tests := []struct {
		argument string
		want     string
	}{
		{"--apply-update", "--apply-update"},
		{`C:\Program Files\vless-eevee`, `"C:\Program Files\vless-eevee"`},
		{`C:\path with space\`, `"C:\path with space\\"`},
		{`a"b`, `"a\"b"`},
		{"", `""`},
	}
	for _, test := range tests {
		if got := windowsArgumentLine([]string{test.argument}); got != test.want {
			t.Errorf("windowsArgumentLine(%q) = %q, want %q", test.argument, got, test.want)
		}
	}
}

func TestElevatedTargetWhitelist(t *testing.T) {
	target := "/tmp/vless-eevee-outside"
	if err := validateElevatedTarget("linux", target); err == nil {
		t.Fatal("arbitrary target accepted")
	}
	for _, target := range []string{"/opt/vless-eevee", "/usr/lib/vless-eevee"} {
		if _, err := os.Stat(target); os.IsNotExist(err) {
			continue
		}
		if err := validateElevatedTarget("linux", target); err != nil {
			t.Errorf("known target %q rejected: %v", target, err)
		}
	}
}

func TestElevatedTargetRejectsSymlink(t *testing.T) {
	if runtimeGOOSForElevatorTest != "linux" {
		t.Skip()
	}
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "vless-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := validateElevatedTarget("linux", link); err == nil {
		t.Fatal("symlink target accepted")
	}
}

const runtimeGOOSForElevatorTest = "linux"

func TestElevationManifestHashAndFiles(t *testing.T) {
	staging := t.TempDir()
	path := filepath.Join(staging, "helper")
	if err := os.WriteFile(path, []byte("verified"), 0755); err != nil {
		t.Fatal(err)
	}
	hash, err := createElevationManifest(staging, []string{"helper"})
	if err != nil {
		t.Fatal(err)
	}
	files, err := verifyElevationManifest(staging, hash)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != "helper" {
		t.Fatalf("verified files = %v", files)
	}
	if err := os.WriteFile(path, []byte("tampered"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyElevationManifest(staging, hash); err == nil {
		t.Fatal("tampered staging file accepted")
	}
}

func TestFilesystemErrorClassification(t *testing.T) {
	tests := []struct {
		err  error
		code int
	}{
		{os.ErrPermission, exitPermission},
		{errors.New("text file busy"), exitLocked},
		{errors.New("read-only file system"), exitReadOnly},
		{errors.New("no space left on device"), exitNoSpace},
	}
	for _, test := range tests {
		if got := classifyFilesystemError(test.err); got != test.code {
			t.Errorf("classifyFilesystemError(%q) = %d, want %d", test.err, got, test.code)
		}
	}
}

func TestElevationManifestRejectsOutsideSymlink(t *testing.T) {
	staging := t.TempDir()
	outside := filepath.Join(t.TempDir(), "helper")
	if err := os.WriteFile(outside, []byte("outside"), 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(staging, "helper")
	if err := os.Symlink(outside, link); err != firstErr(t) {
		t.Fatal(err)
	}
	if _, err := createElevationManifest(staging, []string{"helper"}); err == nil {
		t.Fatal("outside symlink staging file accepted")
	}
}

func firstErr(t *testing.T) error {
	t.Helper()
	return nil
}
