package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	latestReleaseURL = "https://api.github.com/repos/evangelion3131/vless-extension/releases/latest"
	maxMetadataSize  = 2 << 20
	maxArchiveSize   = 600 << 20
)

var errUnsafeReleaseRedirect = errors.New("refusing unsafe release redirect")

type githubRelease struct {
	TagName string        `json:"tag_name"`
	Body    string        `json:"body"`
	Assets  []releaseItem `json:"assets"`
}

type releaseItem struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type remoteRelease struct {
	Release   githubRelease
	Manifest  ReleaseManifest
	Checksums map[string]string
	Archive   releaseItem
}

func newHTTPClient() *http.Client {
	return &http.Client{Timeout: 35 * time.Second}
}

func fetchLatestRelease(ctx context.Context, client *http.Client, goos, goarch, source string) (remoteRelease, error) {
	if source != "" {
		return fetchReleaseFromSource(ctx, client, goos, goarch, source)
	}
	var result remoteRelease
	var latest githubRelease
	if err := getJSON(ctx, client, latestReleaseURL, &latest); err != nil {
		return result, fmt.Errorf("fetch latest release: %w", err)
	}
	if latest.TagName == "" {
		return result, fmt.Errorf("latest release has no tag")
	}
	manifestAsset, ok := findAsset(latest, "manifest.json")
	if !ok {
		return result, fmt.Errorf("В релизе нет manifest.json: релиз не содержит файлов для обновления")
	}
	checksumsAsset, ok := findAsset(latest, "checksums.txt")
	if !ok {
		return result, fmt.Errorf("release has no checksums.txt")
	}
	checksumBytes, err := getBytes(ctx, client, checksumsAsset.BrowserDownloadURL, maxMetadataSize)
	if err != nil {
		return result, fmt.Errorf("download checksums.txt: %w", err)
	}
	checksums, err := parseChecksums(checksumBytes)
	if err != nil {
		return result, err
	}
	manifestBytes, err := getBytes(ctx, client, manifestAsset.BrowserDownloadURL, maxMetadataSize)
	if err != nil {
		return result, fmt.Errorf("download release manifest: %w", err)
	}
	if err := verifyChecksum("manifest.json", manifestBytes, checksums); err != nil {
		return result, err
	}
	var manifest ReleaseManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return result, fmt.Errorf("decode release manifest: %w", err)
	}
	releaseVersion, err := normalizeReleaseVersion(latest.TagName)
	if err != nil {
		return result, err
	}
	manifestVersion, err := normalizeReleaseVersion(manifest.Version)
	if err != nil {
		return result, fmt.Errorf("release manifest: %w", err)
	}
	if manifestVersion != releaseVersion {
		return result, fmt.Errorf("release tag and manifest versions differ")
	}
	if err := validateComponents(manifest.Components); err != nil {
		return result, err
	}
	extensionVersion, err := normalizeReleaseVersion(manifest.Components.Extension)
	if err != nil || extensionVersion != manifestVersion {
		return result, fmt.Errorf("release extension version and manifest version differ")
	}
	archiveName, err := portableArchiveName(goos, goarch)
	if err != nil {
		return result, err
	}
	archive, ok := findAsset(latest, archiveName)
	if !ok {
		return result, fmt.Errorf("release has no %s", archiveName)
	}
	if _, ok := checksums[archiveName]; !ok {
		return result, fmt.Errorf("checksums.txt has no entry for %s", archiveName)
	}
	result.Release = latest
	result.Manifest = manifest
	result.Checksums = checksums
	result.Archive = archive
	return result, nil
}

func fetchReleaseFromSource(ctx context.Context, client *http.Client, goos, goarch, source string) (remoteRelease, error) {
	var result remoteRelease
	base, err := validateReleaseSource(source)
	if err != nil {
		return result, err
	}
	checksumBytes, err := getSourceBytes(ctx, client, sourceAssetURL(base, "checksums.txt"), maxMetadataSize)
	if err != nil {
		if strings.Contains(err.Error(), "HTTP 404") {
			return result, fmt.Errorf("В релизе нет checksums.txt: невозможно проверить SHA-256")
		}
		return result, fmt.Errorf("download checksums.txt: %w", err)
	}
	checksums, err := parseChecksums(checksumBytes)
	if err != nil {
		return result, err
	}
	manifestBytes, err := getSourceBytes(ctx, client, sourceAssetURL(base, "manifest.json"), maxMetadataSize)
	if err != nil {
		if strings.Contains(err.Error(), "HTTP 404") {
			return result, fmt.Errorf("В релизе нет manifest.json: релиз не содержит файлов для обновления")
		}
		return result, fmt.Errorf("download release manifest: %w", err)
	}
	if err := verifyChecksum("manifest.json", manifestBytes, checksums); err != nil {
		return result, err
	}
	var manifest ReleaseManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return result, fmt.Errorf("decode release manifest: %w", err)
	}
	manifestVersion, err := normalizeReleaseVersion(manifest.Version)
	if err != nil {
		return result, fmt.Errorf("release manifest: %w", err)
	}
	if err := validateComponents(manifest.Components); err != nil {
		return result, err
	}
	extensionVersion, err := normalizeReleaseVersion(manifest.Components.Extension)
	if err != nil || extensionVersion != manifestVersion {
		return result, fmt.Errorf("release extension version and manifest version differ")
	}
	archiveName, err := portableArchiveName(goos, goarch)
	if err != nil {
		return result, err
	}
	if _, ok := checksums[archiveName]; !ok {
		return result, fmt.Errorf("checksums.txt has no entry for %s", archiveName)
	}
	result.Release = githubRelease{TagName: manifest.Version}
	result.Manifest = manifest
	result.Checksums = checksums
	result.Archive = releaseItem{Name: archiveName, BrowserDownloadURL: sourceAssetURL(base, archiveName)}
	return result, nil
}

func sourceAssetURL(base, name string) string {
	return strings.TrimRight(base, "/") + "/" + url.PathEscape(name)
}

func getJSON(ctx context.Context, client *http.Client, address string, destination any) error {
	data, err := getBytes(ctx, client, address, maxMetadataSize)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, destination); err != nil {
		return fmt.Errorf("decode JSON response: %w", err)
	}
	return nil
}

func getBytes(ctx context.Context, client *http.Client, address string, limit int64) ([]byte, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "https" {
		return nil, fmt.Errorf("refusing non-HTTPS URL %q", address)
	}
	if parsed.Host != "api.github.com" && parsed.Host != "github.com" {
		return nil, fmt.Errorf("refusing untrusted download host %q", parsed.Host)
	}
	return getBytesWithRedirectPolicy(ctx, client, address, limit, nil)
}

func getSourceBytes(ctx context.Context, client *http.Client, address string, limit int64) ([]byte, error) {
	parsed, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("invalid release download URL %q", address)
	}
	if err := validateReleaseDownloadURL(parsed); err != nil {
		return nil, fmt.Errorf("refusing release download URL %q: %w", address, err)
	}
	return getBytesWithRedirectPolicy(ctx, client, address, limit, validateReleaseDownloadURL)
}

func getReleaseAssetBytes(ctx context.Context, client *http.Client, address string, limit int64, source string) ([]byte, error) {
	if source != "" {
		return getSourceBytes(ctx, client, address, limit)
	}
	return getBytes(ctx, client, address, limit)
}

func getBytesWithRedirectPolicy(ctx context.Context, client *http.Client, address string, limit int64, validateRedirect func(*url.URL) error) ([]byte, error) {
	requestClient := client
	if validateRedirect != nil {
		copyClient := *client
		priorRedirect := client.CheckRedirect
		copyClient.CheckRedirect = func(request *http.Request, via []*http.Request) error {
			if err := validateRedirect(request.URL); err != nil {
				return fmt.Errorf("%w to %q: %v", errUnsafeReleaseRedirect, request.URL, err)
			}
			if priorRedirect != nil {
				return priorRedirect(request, via)
			}
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return nil
		}
		requestClient = &copyClient
	}
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		requestCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
		request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, address, nil)
		if err != nil {
			cancel()
			return nil, err
		}
		request.Header.Set("Accept", "application/vnd.github+json")
		request.Header.Set("User-Agent", "vless-eevee-updater")
		response, err := requestClient.Do(request)
		if err == nil {
			if response.StatusCode == http.StatusOK {
				data, readErr := io.ReadAll(io.LimitReader(response.Body, limit+1))
				response.Body.Close()
				cancel()
				if readErr != nil {
					lastErr = readErr
				} else if int64(len(data)) > limit {
					return nil, fmt.Errorf("download exceeds size limit (%d bytes)", limit)
				} else {
					return data, nil
				}
			} else {
				io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
				response.Body.Close()
				cancel()
				lastErr = fmt.Errorf("HTTP %s", response.Status)
				if response.StatusCode < 500 && response.StatusCode != http.StatusTooManyRequests {
					return nil, lastErr
				}
			}
		} else {
			cancel()
			if errors.Is(err, errUnsafeReleaseRedirect) {
				return nil, err
			}
			lastErr = err
		}
		if attempt < 3 {
			timer := time.NewTimer(time.Duration(1<<attempt) * time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return nil, lastErr
}

func findAsset(release githubRelease, name string) (releaseItem, bool) {
	for _, asset := range release.Assets {
		if asset.Name == name && asset.BrowserDownloadURL != "" {
			return asset, true
		}
	}
	return releaseItem{}, false
}

func portableArchiveName(goos, goarch string) (string, error) {
	switch {
	case goos == "windows" && goarch == "amd64":
		return "vless-eevee.windows.x64.portable.zip", nil
	case goos == "linux" && (goarch == "amd64" || goarch == "arm64"):
		return "vless-eevee.linux." + goarch + ".portable.tar.gz", nil
	case goos == "darwin" && goarch == "amd64":
		return "vless-eevee.macos.x64.portable.tar.gz", nil
	case goos == "darwin" && goarch == "arm64":
		return "vless-eevee.macos.arm64.portable.tar.gz", nil
	default:
		return "", fmt.Errorf("unsupported platform %s/%s", goos, goarch)
	}
}

func parseChecksums(data []byte) (map[string]string, error) {
	checksums := make(map[string]string)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 || len(fields[0]) != sha256.Size*2 {
			return nil, fmt.Errorf("invalid checksums.txt entry %q", scanner.Text())
		}
		if _, err := hex.DecodeString(fields[0]); err != nil {
			return nil, fmt.Errorf("invalid SHA-256 in checksums.txt")
		}
		name := strings.TrimPrefix(fields[1], "*")
		if strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
			return nil, fmt.Errorf("invalid checksummed asset name %q", name)
		}
		if _, exists := checksums[name]; exists {
			return nil, fmt.Errorf("duplicate checksums.txt entry %q", name)
		}
		checksums[name] = strings.ToLower(fields[0])
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(checksums) == 0 {
		return nil, fmt.Errorf("checksums.txt is empty")
	}
	return checksums, nil
}

func verifyChecksum(name string, data []byte, checksums map[string]string) error {
	expected, ok := checksums[name]
	if !ok {
		return fmt.Errorf("no SHA-256 checksum for %s", name)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != expected {
		return fmt.Errorf("SHA-256 mismatch for %s", name)
	}
	return nil
}

func validateComponents(components ComponentVersions) error {
	if components.Helper == "" || components.Extension == "" {
		return fmt.Errorf("release manifest must include helper and extension versions")
	}
	if _, err := normalizeReleaseVersion(components.Helper); err != nil {
		return fmt.Errorf("invalid helper version: %w", err)
	}
	if _, err := normalizeReleaseVersion(components.Extension); err != nil {
		return fmt.Errorf("invalid extension version: %w", err)
	}
	for _, name := range []string{"xray", "sing-box", "mihomo"} {
		version, ok := components.Cores[name]
		if !ok {
			return fmt.Errorf("release manifest missing core version %q", name)
		}
		if _, err := normalizeReleaseVersion(version); err != nil {
			return fmt.Errorf("invalid %s version: %w", name, err)
		}
	}
	for _, name := range []string{"geoip", "geosite"} {
		version, ok := components.Geo[name]
		if !ok {
			return fmt.Errorf("release manifest missing geo version %q", name)
		}
		if _, err := normalizeReleaseVersion(version); err != nil {
			return fmt.Errorf("invalid %s version: %w", name, err)
		}
	}
	return nil
}
