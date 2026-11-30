package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var (
	errElevationCancelled = errors.New("обновление отменено: нужны права администратора")
	errNoPKExec           = errors.New("pkexec не установлен")
)

type ElevatorRequest struct {
	StagingDir   string
	TargetDir    string
	ManifestHash string
	DataDir      string
	ConfigDir    string
}

type Elevator interface {
	Elevate(context.Context, ElevatorRequest) error
}

type elevationManifest struct {
	Files map[string]string `json:"files"`
}

func newElevator() Elevator {
	return platformElevator{}
}

func windowsArgumentLine(arguments []string) string {
	quoted := make([]string, len(arguments))
	for index, argument := range arguments {
		quoted[index] = quoteWindowsArgument(argument)
	}
	return strings.Join(quoted, " ")
}

func quoteWindowsArgument(argument string) string {
	if argument != "" && !strings.ContainsAny(argument, " \t\n\v\"") {
		return argument
	}

	var quoted strings.Builder
	quoted.WriteByte('"')
	backslashes := 0
	for _, character := range argument {
		switch character {
		case '\\':
			backslashes++
		case '"':
			quoted.WriteString(strings.Repeat("\\", backslashes*2+1))
			quoted.WriteByte('"')
			backslashes = 0
		default:
			quoted.WriteString(strings.Repeat("\\", backslashes))
			quoted.WriteRune(character)
			backslashes = 0
		}
	}
	quoted.WriteString(strings.Repeat("\\", backslashes*2))
	quoted.WriteByte('"')
	return quoted.String()
}

func createElevationManifest(stagingDir string, files []string) (string, error) {
	manifest := elevationManifest{Files: make(map[string]string)}
	for _, relative := range files {
		if err := validateRelativePath(relative); err != nil {
			return "", err
		}
		path := filepath.Join(stagingDir, filepath.FromSlash(relative))
		hash, err := hashRegularFile(path)
		if err != nil {
			return "", err
		}
		manifest.Files[filepath.ToSlash(relative)] = hash
	}
	manifestData, err := json.Marshal(manifest)
	if err != nil {
		return "", err
	}
	manifestPath := filepath.Join(stagingDir, ".vless-eevee-elevation-manifest.json")
	if err := os.WriteFile(manifestPath, manifestData, 0600); err != nil {
		return "", err
	}
	sum := sha256.Sum256(manifestData)
	return hex.EncodeToString(sum[:]), nil
}

func verifyElevationManifest(stagingDir, manifestHash string) ([]string, error) {
	if len(manifestHash) != 64 {
		return nil, fmt.Errorf("некорректный hash манифеста привилегированного шага")
	}
	manifestPath := filepath.Join(stagingDir, ".vless-eevee-elevation-manifest.json")
	resolvedManifest, err := filepath.EvalSymlinks(manifestPath)
	if err != nil {
		return nil, err
	}
	resolvedStaging, err := filepath.EvalSymlinks(stagingDir)
	if err != nil {
		return nil, err
	}
	if !isWithin(resolvedStaging, resolvedManifest) {
		return nil, fmt.Errorf("манифест привилегированного шага находится вне staging-папки")
	}
	data, err := os.ReadFile(resolvedManifest)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), manifestHash) {
		return nil, fmt.Errorf("hash манифеста привилегированного шага не совпадает")
	}
	var manifest elevationManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	files := make([]string, 0, len(manifest.Files))
	for relative, expectedHash := range manifest.Files {
		if err := validateRelativePath(relative); err != nil {
			return nil, err
		}
		path := filepath.Join(resolvedStaging, filepath.FromSlash(relative))
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, err
		}
		if !isWithin(resolvedStaging, resolved) {
			return nil, fmt.Errorf("staging-файл %q ведёт за пределы staging-папки", relative)
		}
		actual, err := hashRegularFile(resolved)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(actual, expectedHash) {
			return nil, fmt.Errorf("hash staging-файла %q не совпадает", relative)
		}
		files = append(files, relative)
	}
	return files, nil
}

func hashRegularFile(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("staging-файл %q не является обычным файлом", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func validateElevatedTarget(goos, target string) error {
	absolute, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return err
	}
	allowed := knownInstallDirectories(goos)
	for _, directory := range allowed {
		canonical, err := filepath.EvalSymlinks(directory)
		if err == nil && samePath(canonical, resolved) {
			return nil
		}
	}
	return fmt.Errorf("целевой путь установки не входит в белый список: %s", target)
}

func knownInstallDirectories(goos string) []string {
	switch goos {
	case "linux":
		return []string{"/opt/vless-eevee", "/usr/lib/vless-eevee"}
	case "darwin":
		return []string{
			"/Library/Application Support/vless-eevee",
			filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "vless-eevee"),
		}
	case "windows":
		directories := []string{}
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
			if base := os.Getenv(env); base != "" {
				directories = append(directories, filepath.Join(base, "vless-eevee"))
			}
		}
		return directories
	default:
		return nil
	}
}

func samePath(a, b string) bool {
	absoluteA, errA := filepath.Abs(a)
	absoluteB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(absoluteA), filepath.Clean(absoluteB))
	}
	return filepath.Clean(absoluteA) == filepath.Clean(absoluteB)
}

func isWithin(root, path string) bool {
	relative, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}
