package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	exitOK         = 0
	exitNoUpdate   = 1
	exitNetwork    = 2
	exitChecksum   = 3
	exitInstall    = 4
	exitPermission = 5
	exitLocked     = 6
	exitReadOnly   = 7
	exitNoSpace    = 8
	exitCancelled  = 9
)

type operationOptions struct {
	Directory            string
	DataDirectory        string
	ConfigDirectory      string
	ReleaseURL           string
	Mode                 string
	GOOS                 string
	GOARCH               string
	Controller           workerController
	Elevator             Elevator
	UseUnpackedExtension bool
	UnpackedExtensionDir string
	HTTPClient           *http.Client
	Progress             func(string)
}

func compareComponentVersions(actual, expected ComponentVersions) error {
	pairs := [][2]string{{actual.Helper, expected.Helper}}
	for _, name := range []string{"xray", "sing-box", "mihomo"} {
		pairs = append(pairs, [2]string{actual.Cores[name], expected.Cores[name]})
	}
	for _, name := range []string{"geoip", "geosite"} {
		pairs = append(pairs, [2]string{actual.Geo[name], expected.Geo[name]})
	}
	for _, pair := range pairs {
		actualVersion, actualErr := normalizeReleaseVersion(pair[0])
		expectedVersion, expectedErr := normalizeReleaseVersion(pair[1])
		if actualErr != nil || expectedErr != nil || actualVersion != expectedVersion {
			return fmt.Errorf("component version %q does not match expected %q", pair[0], pair[1])
		}
	}
	return nil
}

func runOperation(ctx context.Context, options operationOptions) (UpdateResult, int, error) {
	result := UpdateResult{Components: make(map[string]ComponentStatus)}
	if options.ReleaseURL != "" {
		source, err := validateReleaseSource(options.ReleaseURL)
		if err != nil {
			return result, exitInstall, err
		}
		options.ReleaseURL = source
		result.ReleaseSource = source
	}
	if options.Directory == "" {
		return result, exitInstall, fmt.Errorf("--dir is required")
	}
	directory, err := filepath.Abs(options.Directory)
	if err != nil {
		return result, exitInstall, err
	}
	if options.DataDirectory == "" {
		options.DataDirectory, err = defaultAppConfigDir()
		if err != nil {
			return result, exitPermission, err
		}
	}
	if options.ConfigDirectory == "" {
		options.ConfigDirectory, err = defaultAppConfigDir()
		if err != nil {
			return result, exitPermission, err
		}
	}
	if options.GOOS == "" {
		options.GOOS = runtime.GOOS
	}
	if options.GOARCH == "" {
		options.GOARCH = runtime.GOARCH
	}
	if options.Controller == nil {
		options.Controller = newWorkerController()
	}
	if options.Elevator == nil {
		options.Elevator = newElevator()
	}
	if options.HTTPClient == nil {
		options.HTTPClient = newHTTPClient()
	}
	config, err := loadUpdaterConfig(options.ConfigDirectory)
	if err != nil {
		return result, classifyFilesystemError(err), err
	}
	if options.UnpackedExtensionDir == "" {
		options.UnpackedExtensionDir = config.UnpackedExtensionDir
		options.UseUnpackedExtension = config.UseUnpackedExtension
	}
	current, hasComponents, err := readComponents(directory)
	if err != nil {
		return result, classifyFilesystemError(err), err
	}
	if !hasComponents {
		current = ComponentVersions{Cores: map[string]string{}, Geo: map[string]string{}}
	}
	release, err := fetchLatestRelease(ctx, options.HTTPClient, options.GOOS, options.GOARCH, options.ReleaseURL)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "sha-256") || strings.Contains(strings.ToLower(err.Error()), "checksum") {
			return result, exitChecksum, err
		}
		return result, exitNetwork, err
	}
	result.Current = current
	result.Latest = release.Manifest.Components
	result.ReleaseNotes = release.Release.Body
	if result.Current.Cores == nil {
		result.Current.Cores = map[string]string{}
	}
	if result.Current.Geo == nil {
		result.Current.Geo = map[string]string{}
	}
	helperUpdate, helperErr := versionNeedsUpdate(current.Helper, release.Manifest.Components.Helper)
	if !hasComponents {
		helperUpdate, helperErr = true, nil
	}
	if helperErr != nil {
		result.Components["helper"] = ComponentStatus{Status: "failed", Current: current.Helper, Latest: release.Manifest.Components.Helper, Error: helperErr.Error()}
	} else if helperUpdate {
		result.Components["helper"] = ComponentStatus{Status: "update_available", Current: current.Helper, Latest: release.Manifest.Components.Helper}
		result.UpdateAvailable = true
	} else {
		result.Components["helper"] = ComponentStatus{Status: "up_to_date", Current: current.Helper, Latest: release.Manifest.Components.Helper}
	}
	coresUpdate, coreDetails, coreErr := coresNeedUpdate(current, release.Manifest.Components, hasComponents)
	if coreErr != nil {
		result.Components["cores"] = ComponentStatus{Status: "failed", Error: coreErr.Error()}
	} else if coresUpdate {
		result.Components["cores"] = ComponentStatus{Status: "update_available", Details: coreDetails}
		result.UpdateAvailable = true
	} else {
		result.Components["cores"] = ComponentStatus{Status: "up_to_date", Details: coreDetails}
	}
	if options.UseUnpackedExtension {
		extensionStatus, err := unpackedExtensionStatus(options.UnpackedExtensionDir, release.Manifest.Version)
		result.Components["extension"] = extensionStatus
		if err == nil && extensionStatus.Status == "update_available" {
			result.UpdateAvailable = true
		} else if err != nil {
			result.Components["extension"] = ComponentStatus{Status: "failed", Error: err.Error()}
		}
	}
	if options.Mode == "check" {
		if code := componentStatusExitCode(result); code != exitOK {
			return result, code, nil
		}
		if result.UpdateAvailable {
			return result, exitOK, nil
		}
		return result, exitNoUpdate, nil
	}
	if options.Mode != "apply" {
		return result, exitInstall, fmt.Errorf("unknown operation %q", options.Mode)
	}
	if !result.UpdateAvailable {
		if code := componentStatusExitCode(result); code != exitOK {
			return result, code, nil
		}
		return result, exitNoUpdate, nil
	}
	if release.Archive.Name == "" {
		archiveName, err := portableArchiveName(options.GOOS, options.GOARCH)
		if err != nil {
			return result, exitInstall, err
		}
		return result, exitNetwork, fmt.Errorf("release has no %s", archiveName)
	}
	if options.Progress != nil {
		options.Progress("Downloading and verifying portable release")
	}
	archiveData, err := getReleaseAssetBytes(ctx, options.HTTPClient, release.Archive.BrowserDownloadURL, maxArchiveSize, options.ReleaseURL)
	if err != nil {
		return result, exitNetwork, fmt.Errorf("download portable archive: %w", err)
	}
	if err := verifyChecksum(release.Archive.Name, archiveData, release.Checksums); err != nil {
		return result, exitChecksum, err
	}
	if err := os.MkdirAll(options.ConfigDirectory, 0700); err != nil {
		return result, exitPermission, fmt.Errorf("create updater configuration directory: %w", err)
	}
	archiveDir, err := os.MkdirTemp(options.ConfigDirectory, ".KitsuRay-release-*")
	if err != nil {
		return result, classifyFilesystemError(err), fmt.Errorf("create release staging directory: %w", err)
	}
	defer os.RemoveAll(archiveDir)
	if err := extractPortableArchive(archiveData, release.Archive.Name, archiveDir); err != nil {
		return result, classifyFilesystemError(err), err
	}
	if err := validatePortablePayload(archiveDir, options.GOOS); err != nil {
		return result, classifyFilesystemError(err), err
	}
	payloadComponents, err := readPortableComponents(archiveDir)
	if err != nil {
		return result, classifyFilesystemError(err), err
	}
	if err := compareComponentVersions(payloadComponents, release.Manifest.Components); err != nil {
		return result, exitInstall, fmt.Errorf("portable archive metadata mismatch: %w", err)
	}
	code, err := applyRelease(ctx, options, directory, options.DataDirectory, archiveDir, current, hasComponents, release.Manifest.Components, &result)
	if options.UseUnpackedExtension && (code == exitOK || code == exitNoUpdate) {
		extensionStatus := result.Components["extension"]
		if extensionStatus.Status == "update_available" || !hasComponents {
			if options.Progress != nil {
				options.Progress("Обновление распакованного расширения")
			}
			if applyErr := applyUnpackedExtension(filepath.Join(archiveDir, "extension"), options.UnpackedExtensionDir); applyErr != nil {
				result.Components["extension"] = ComponentStatus{
					Status: "failed",
					Error:  applyErr.Error(),
					Latest: release.Manifest.Version,
				}
				result.Error = applyErr.Error()
				code = maxExit(code, classifyFilesystemError(applyErr))
			} else {
				result.Components["extension"] = ComponentStatus{
					Status:  "updated",
					Current: release.Manifest.Version,
					Latest:  release.Manifest.Version,
				}
			}
		}
	}
	return result, code, err
}

func coresNeedUpdate(current, latest ComponentVersions, hasComponents bool) (bool, map[string]string, error) {
	details := make(map[string]string)
	needsUpdate := !hasComponents
	for name, latestVersion := range latest.Cores {
		currentVersion := current.Cores[name]
		if !hasComponents || currentVersion == "" {
			details[name] = "unknown"
			needsUpdate = true
			continue
		}
		needed, err := versionNeedsUpdate(currentVersion, latestVersion)
		if err != nil {
			return false, details, fmt.Errorf("%s: %w", name, err)
		}
		if needed {
			details[name] = "update_available"
			needsUpdate = true
		} else {
			details[name] = "up_to_date"
		}
	}
	for name, latestVersion := range latest.Geo {
		currentVersion := current.Geo[name]
		if !hasComponents || currentVersion == "" {
			details[name] = "unknown"
			needsUpdate = true
			continue
		}
		needed, err := versionNeedsUpdate(currentVersion, latestVersion)
		if err != nil {
			return false, details, fmt.Errorf("%s: %w", name, err)
		}
		if needed {
			details[name] = "update_available"
			needsUpdate = true
		} else {
			details[name] = "up_to_date"
		}
	}
	return needsUpdate, details, nil
}

func versionNeedsUpdate(current, latest string) (bool, error) {
	if strings.TrimSpace(current) == "" {
		if _, err := normalizeReleaseVersion(latest); err != nil {
			return false, err
		}
		return true, nil
	}
	currentVersion, err := normalizeReleaseVersion(current)
	if err != nil {
		return false, fmt.Errorf("invalid installed version %q: %w", current, err)
	}
	latestVersion, err := normalizeReleaseVersion(latest)
	if err != nil {
		return false, fmt.Errorf("invalid release version %q: %w", latest, err)
	}
	comparison, err := compareSemanticVersions(latestVersion, currentVersion)
	return comparison > 0, err
}

func extractPortableArchive(data []byte, archiveName, destination string) error {
	if strings.HasSuffix(archiveName, ".zip") {
		return extractZip(data, destination)
	}
	if strings.HasSuffix(archiveName, ".tar.gz") {
		gzipReader, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("open portable tar.gz: %w", err)
		}
		defer gzipReader.Close()
		return extractTar(gzipReader, destination)
	}
	return fmt.Errorf("unsupported portable archive %q", archiveName)
}

func extractZip(data []byte, destination string) error {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("open portable ZIP: %w", err)
	}
	var expanded uint64
	for _, entry := range archive.File {
		name, err := archivePath(entry.Name)
		if err != nil {
			return err
		}
		if entry.FileInfo().Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("portable archive contains symlink %q", entry.Name)
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(filepath.Join(destination, filepath.FromSlash(name)), 0755); err != nil {
				return err
			}
			continue
		}
		if !entry.FileInfo().Mode().IsRegular() {
			return fmt.Errorf("portable archive contains non-regular file %q", entry.Name)
		}
		expanded += entry.UncompressedSize64
		if expanded > maxArchiveSize {
			return fmt.Errorf("portable archive expands beyond size limit")
		}
		if err := extractEntry(name, entry.UncompressedSize64, entry.Open, destination); err != nil {
			return err
		}
	}
	return nil
}

func extractTar(reader io.Reader, destination string) error {
	archive := tar.NewReader(reader)
	var expanded int64
	for {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read portable tar: %w", err)
		}
		name, err := archivePath(header.Name)
		if err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(filepath.Join(destination, filepath.FromSlash(name)), 0755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if header.Size < 0 {
				return fmt.Errorf("portable archive has invalid file size")
			}
			expanded += header.Size
			if expanded > maxArchiveSize {
				return fmt.Errorf("portable archive expands beyond size limit")
			}
			open := func() (io.ReadCloser, error) {
				return io.NopCloser(archive), nil
			}
			if err := extractEntry(name, uint64(header.Size), open, destination); err != nil {
				return err
			}
		default:
			return fmt.Errorf("portable archive contains unsupported entry %q", header.Name)
		}
	}
	return nil
}

func archivePath(raw string) (string, error) {
	if strings.Contains(raw, `\`) {
		return "", fmt.Errorf("portable archive contains invalid path %q", raw)
	}
	name := path.Clean(strings.TrimPrefix(raw, "./"))
	if name == "." && strings.HasSuffix(raw, "/") {
		return name, nil
	}
	if name == "." || path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") ||
		strings.Contains(name, ":") {
		return "", fmt.Errorf("portable archive contains unsafe path %q", raw)
	}
	return name, nil
}

func extractEntry(name string, size uint64, open func() (io.ReadCloser, error), destination string) error {
	filename := filepath.Join(destination, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
		return err
	}
	source, err := open()
	if err != nil {
		return err
	}
	defer source.Close()
	output, err := os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(output, io.LimitReader(source, int64(size)+1))
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if written != int64(size) {
		return fmt.Errorf("portable archive entry %q has an unexpected size", name)
	}
	return nil
}

func validatePortablePayload(directory, goos string) error {
	for _, name := range []string{"helper", "xray", "sing-box", "mihomo", "geoip.dat", "geosite.dat", "components.json"} {
		if _, err := os.Stat(filepath.Join(directory, filepath.FromSlash(name))); err != nil {
			if goos == "windows" && isExecutable(name) {
				if _, exeErr := os.Stat(filepath.Join(directory, name+".exe")); exeErr == nil {
					continue
				}
			}
			return fmt.Errorf("portable archive missing required file %s: %w", name, err)
		}
	}
	return nil
}

func isExecutable(name string) bool {
	switch name {
	case "helper", "xray", "sing-box", "mihomo":
		return true
	default:
		return false
	}
}

func readPortableComponents(directory string) (ComponentVersions, error) {
	data, err := os.ReadFile(filepath.Join(directory, "components.json"))
	if err != nil {
		return ComponentVersions{}, fmt.Errorf("portable archive has no components.json: %w", err)
	}
	var components ComponentVersions
	if err := json.Unmarshal(data, &components); err != nil {
		return ComponentVersions{}, fmt.Errorf("decode portable components.json: %w", err)
	}
	return components, nil
}

func unpackedExtensionStatus(extensionDir, latestVersion string) (ComponentStatus, error) {
	if strings.TrimSpace(extensionDir) == "" {
		return ComponentStatus{}, fmt.Errorf("укажите путь к распакованному расширению")
	}
	absolute, err := filepath.Abs(extensionDir)
	if err != nil {
		return ComponentStatus{}, err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return ComponentStatus{}, fmt.Errorf("проверить папку распакованного расширения: %w", err)
	}
	info, err := os.Lstat(resolved)
	if err != nil {
		return ComponentStatus{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return ComponentStatus{}, fmt.Errorf("папка распакованного расширения некорректна")
	}
	manifestPath := filepath.Join(resolved, "manifest.json")
	manifestInfo, err := os.Lstat(manifestPath)
	if err != nil {
		return ComponentStatus{}, fmt.Errorf("не найден manifest.json распакованного расширения: %w", err)
	}
	if manifestInfo.Mode()&os.ModeSymlink != 0 || !manifestInfo.Mode().IsRegular() {
		return ComponentStatus{}, fmt.Errorf("manifest.json распакованного расширения некорректен")
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return ComponentStatus{}, err
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return ComponentStatus{}, fmt.Errorf("прочитать manifest.json расширения: %w", err)
	}
	current, err := normalizeReleaseVersion(manifest.Version)
	if err != nil {
		return ComponentStatus{}, fmt.Errorf("версия распакованного расширения: %w", err)
	}
	latest, err := normalizeReleaseVersion(latestVersion)
	if err != nil {
		return ComponentStatus{}, err
	}
	status := "up_to_date"
	if current != latest {
		status = "update_available"
	}
	return ComponentStatus{Status: status, Current: current, Latest: latest}, nil
}

func applyUnpackedExtension(sourceDir, targetDir string) error {
	if strings.TrimSpace(targetDir) == "" {
		return fmt.Errorf("укажите путь к распакованному расширению")
	}
	target, err := filepath.Abs(targetDir)
	if err != nil {
		return err
	}
	if err := validateDirectoryAndManifest(sourceDir); err != nil {
		return err
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(parent, ".KitsuRay-extension-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	if err := copyExtensionDirectory(sourceDir, staging); err != nil {
		return err
	}
	if err := validateDirectoryAndManifest(staging); err != nil {
		return err
	}

	backup := ""
	if info, statErr := os.Lstat(target); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("целевой путь распакованного расширения некорректен")
		}
		backup, err = os.MkdirTemp(parent, ".KitsuRay-extension-backup-*")
		if err != nil {
			return err
		}
		if err := os.Remove(backup); err != nil {
			return err
		}
		if err := os.Rename(target, backup); err != nil {
			return err
		}
	} else if !os.IsNotExist(statErr) {
		return statErr
	}
	if err := os.Rename(staging, target); err != nil {
		if backup != "" {
			if rollbackErr := os.Rename(backup, target); rollbackErr != nil {
				return fmt.Errorf("%w (ошибка отката расширения: %v)", err, rollbackErr)
			}
		}
		return err
	}
	if backup != "" {
		if err := os.RemoveAll(backup); err != nil {
			return fmt.Errorf("обновление установлено, но резервную копию расширения не удалось удалить: %w", err)
		}
	}
	return nil
}

func validateDirectoryAndManifest(directory string) error {
	info, err := os.Lstat(directory)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("папка расширения некорректна")
	}
	manifestPath := filepath.Join(directory, "manifest.json")
	info, err = os.Lstat(manifestPath)
	if err != nil {
		return fmt.Errorf("manifest.json расширения отсутствует: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("manifest.json расширения некорректен")
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("прочитать manifest.json расширения: %w", err)
	}
	if _, err := normalizeReleaseVersion(manifest.Version); err != nil {
		return fmt.Errorf("версия manifest.json расширения некорректна: %w", err)
	}
	return nil
}

func copyExtensionDirectory(source, destination string) error {
	return filepath.Walk(source, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		target := filepath.Join(destination, relative)
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("распакованное расширение содержит символическую ссылку: %s", relative)
		}
		if info.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("распакованное расширение содержит не-файл: %s", relative)
		}
		return copyRegularFile(path, target)
	})
}

func applyRelease(ctx context.Context, options operationOptions, directory, dataDir, archiveDir string, current ComponentVersions, hasComponents bool, latest ComponentVersions, result *UpdateResult) (int, error) {
	helperStatus := result.Components["helper"]
	coresStatus := result.Components["cores"]
	helperNeeded := helperStatus.Status == "update_available"
	coresNeeded := coresStatus.Status == "update_available"
	code := componentStatusExitCode(*result)
	var pending []*fileTransaction
	if helperNeeded || coresNeeded {
		updatePaths := make([]string, 0)
		if helperNeeded {
			updatePaths = append(updatePaths, executableName("helper", options.GOOS))
		}
		if coresNeeded {
			updatePaths = append(updatePaths, coreFileNames(options.GOOS)...)
		}
		updatePaths = append(updatePaths, "components.json")
		if err := canReplaceUpdateFiles(directory, updatePaths); err != nil {
			classification := classifyFilesystemError(err)
			if classification == exitPermission {
				if options.Elevator == nil {
					options.Elevator = newElevator()
				}
				manifestHash, manifestErr := createElevationManifest(archiveDir, updatePaths)
				if manifestErr != nil {
					markInstallFailure(result, helperNeeded, coresNeeded, manifestErr)
					code = exitInstall
				} else {
					if options.Progress != nil {
						options.Progress("Нужны права администратора")
					}
					elevationErr := options.Elevator.Elevate(ctx, ElevatorRequest{
						StagingDir:   archiveDir,
						TargetDir:    directory,
						ManifestHash: manifestHash,
						DataDir:      dataDir,
						ConfigDir:    options.ConfigDirectory,
					})
					if elevationErr != nil {
						if errors.Is(elevationErr, errElevationCancelled) {
							markPermissionFailure(result, elevationErr)
							result.Error = elevationErr.Error()
							code = exitCancelled
						} else if errors.Is(elevationErr, errNoPKExec) {
							err := fmt.Errorf("нет pkexec: установите polkit или выполните обновление через sudo")
							markPermissionFailure(result, err)
							result.Error = err.Error()
							code = exitPermission
						} else {
							markInstallFailure(result, helperNeeded, coresNeeded, elevationErr)
							result.Error = elevationErr.Error()
							code = classifyFilesystemError(elevationErr)
						}
					} else {
						result.Current = latest
						result.UpdateAvailable = false
						for _, name := range []string{"helper", "cores"} {
							if status, ok := result.Components[name]; ok && status.Status == "update_available" {
								status.Status = "updated"
								status.Error = ""
								result.Components[name] = status
							}
						}
						code = exitOK
					}
				}
			} else {
				markInstallFailure(result, helperNeeded, coresNeeded, err)
				code = maxExit(code, classification)
			}
		} else {
			if options.Progress != nil {
				options.Progress("Stopping Worker")
			}
			if err := options.Controller.Stop(ctx, directory, dataDir); err != nil {
				if errors.Is(err, errPermissionDenied) || os.IsPermission(err) {
					markPermissionFailure(result, err)
					code = exitPermission
				} else {
					markInstallFailure(result, helperNeeded, coresNeeded, err)
					code = classifyFilesystemError(err)
				}
			} else {
				if helperNeeded {
					transaction, err := applyFilesFromArchive(directory, archiveDir, []string{executableName("helper", options.GOOS)})
					if err != nil {
						setGroupError(result, "helper", err)
						code = maxExit(code, classifyFilesystemError(err))
					} else {
						pending = append(pending, transaction)
						result.Components["helper"] = ComponentStatus{Status: "updated", Current: latest.Helper, Latest: latest.Helper}
						current.Helper = latest.Helper
					}
				}
				if coresNeeded {
					coreFiles := coreFileNames(options.GOOS)
					transaction, err := applyFilesFromArchive(directory, archiveDir, coreFiles)
					if err != nil {
						setGroupError(result, "cores", err)
						code = maxExit(code, classifyFilesystemError(err))
					} else {
						pending = append(pending, transaction)
						result.Components["cores"] = ComponentStatus{Status: "updated", Details: latestCoreDetails(latest)}
						current.Cores = copyMap(latest.Cores)
						current.Geo = copyMap(latest.Geo)
					}
				}
				if len(pending) > 0 {
					if !hasComponents || helperNeeded || coresNeeded {
						metaStage, err := stageJSON(directory, "components.json", current)
						if err == nil {
							var metadataTransaction *fileTransaction
							metadataTransaction, err = beginFileTransaction(directory, metaStage, []string{"components.json"})
							os.RemoveAll(metaStage)
							if err == nil {
								pending = append(pending, metadataTransaction)
							}
						}
						if err != nil {
							rollbackErr := rollbackTransactions(pending)
							pending = nil
							if rollbackErr != nil {
								err = fmt.Errorf("%w; rollback failed: %v", err, rollbackErr)
							}
							markInstallFailure(result, helperNeeded, coresNeeded, err)
							code = maxExit(code, classifyFilesystemError(err))
						}
					}
				}
				if options.Progress != nil {
					options.Progress("Starting Worker")
				}
				if len(pending) > 0 {
					if err := options.Controller.Start(ctx, directory, dataDir); err != nil {
						rollbackErr := rollbackTransactions(pending)
						pending = nil
						if rollbackErr != nil {
							err = fmt.Errorf("%w; rollback failed: %v", err, rollbackErr)
						}
						_ = options.Controller.Start(ctx, directory, dataDir)
						markInstallFailure(result, helperNeeded, coresNeeded, err)
						code = maxExit(code, classifyFilesystemError(err))
					} else {
						result.Current.Helper = current.Helper
						result.Current.Cores = copyMap(current.Cores)
						result.Current.Geo = copyMap(current.Geo)
						if err := commitTransactions(pending); err != nil {
							markInstallFailure(result, helperNeeded, coresNeeded, err)
							code = maxExit(code, classifyFilesystemError(err))
						}
						pending = nil
					}
				} else if err := options.Controller.Start(ctx, directory, dataDir); err != nil {
					markInstallFailure(result, helperNeeded, coresNeeded, err)
					code = maxExit(code, classifyFilesystemError(err))
				}
			}
		}
	}
	if code == 0 {
		result.UpdateAvailable = false
		return exitOK, nil
	}
	return code, nil
}

func applyFilesFromArchive(directory, archiveDir string, files []string) (*fileTransaction, error) {
	stagedRoot, err := stageFiles(archiveDir, directory, files)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stagedRoot)
	return beginFileTransaction(directory, stagedRoot, files)
}

func stageJSON(directory, name string, value any) (string, error) {
	stagedRoot, err := os.MkdirTemp(filepath.Dir(directory), ".KitsuRay-metadata-*")
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		os.RemoveAll(stagedRoot)
		return "", err
	}
	if err := os.WriteFile(filepath.Join(stagedRoot, name), append(data, '\n'), 0644); err != nil {
		os.RemoveAll(stagedRoot)
		return "", err
	}
	return stagedRoot, nil
}

func coreFileNames(goos string) []string {
	names := []string{"xray", "sing-box", "mihomo"}
	if goos == "windows" {
		names = []string{"xray.exe", "sing-box.exe", "mihomo.exe"}
	}
	return append(names, "geoip.dat", "geosite.dat")
}

func latestCoreDetails(versions ComponentVersions) map[string]string {
	details := make(map[string]string, len(versions.Cores)+len(versions.Geo))
	for name, version := range versions.Cores {
		details[name] = version
	}
	for name, version := range versions.Geo {
		details[name] = version
	}
	return details
}

func copyMap(source map[string]string) map[string]string {
	copied := make(map[string]string, len(source))
	for name, version := range source {
		copied[name] = version
	}
	return copied
}

func markPermissionFailure(result *UpdateResult, err error) {
	if result.Components["helper"].Status == "update_available" {
		result.Components["helper"] = ComponentStatus{Status: "permission_denied", Current: result.Components["helper"].Current, Latest: result.Components["helper"].Latest, Error: err.Error()}
	}
	if result.Components["cores"].Status == "update_available" {
		result.Components["cores"] = ComponentStatus{Status: "permission_denied", Details: result.Components["cores"].Details, Error: err.Error()}
	}
}

func markInstallFailure(result *UpdateResult, helper, cores bool, err error) {
	statusName := "failed"
	if classifyFilesystemError(err) == exitPermission {
		statusName = "permission_denied"
	}
	if helper {
		status := result.Components["helper"]
		result.Components["helper"] = ComponentStatus{Status: statusName, Current: status.Current, Latest: status.Latest, Details: status.Details, Error: err.Error()}
	}
	if cores {
		status := result.Components["cores"]
		result.Components["cores"] = ComponentStatus{Status: statusName, Current: status.Current, Latest: status.Latest, Details: status.Details, Error: err.Error()}
	}
}

func setGroupError(result *UpdateResult, component string, err error) {
	status := result.Components[component]
	name := "failed"
	if classifyFilesystemError(err) == exitPermission {
		name = "permission_denied"
	}
	result.Components[component] = ComponentStatus{Status: name, Current: status.Current, Latest: status.Latest, Details: status.Details, Error: err.Error()}
}

func classifyFilesystemError(err error) int {
	if errors.Is(err, os.ErrPermission) || errors.Is(err, errPermissionDenied) {
		return exitPermission
	}
	lower := strings.ToLower(err.Error())
	for _, marker := range []string{"permission denied", "access is denied", "access denied", "operation not permitted", "authentication is required"} {
		if strings.Contains(lower, marker) {
			return exitPermission
		}
	}
	for _, marker := range []string{"read-only file system", "filesystem is read-only", "the media is write protected"} {
		if strings.Contains(lower, marker) {
			return exitReadOnly
		}
	}
	for _, marker := range []string{"no space left", "disk full", "insufficient disk space", "not enough disk space"} {
		if strings.Contains(lower, marker) {
			return exitNoSpace
		}
	}
	for _, marker := range []string{"being used by another process", "sharing violation", "text file busy", "device or resource busy", "file is locked", "process cannot access"} {
		if strings.Contains(lower, marker) {
			return exitLocked
		}
	}
	return exitInstall
}

func maxExit(a, b int) int {
	if b > a {
		return b
	}
	return a
}

func componentStatusExitCode(result UpdateResult) int {
	code := exitOK
	for _, status := range result.Components {
		switch status.Status {
		case "permission_denied":
			code = maxExit(code, exitPermission)
		case "failed":
			code = maxExit(code, exitInstall)
		}
	}
	return code
}

func rollbackTransactions(transactions []*fileTransaction) error {
	var failures []string
	for index := len(transactions) - 1; index >= 0; index-- {
		if err := transactions[index].Rollback(); err != nil {
			failures = append(failures, err.Error())
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("rollback failed: %s", strings.Join(failures, "; "))
	}
	return nil
}

func commitTransactions(transactions []*fileTransaction) error {
	var failures []string
	for _, transaction := range transactions {
		if err := transaction.Commit(); err != nil {
			failures = append(failures, err.Error())
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("cleanup update backups: %s", strings.Join(failures, "; "))
	}
	return nil
}
