package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyChecksum(t *testing.T) {
	payload := []byte("portable release")
	digest := sha256.Sum256(payload)
	checksums := map[string]string{"release.zip": hex.EncodeToString(digest[:])}
	if err := verifyChecksum("release.zip", payload, checksums); err != nil {
		t.Fatalf("valid checksum rejected: %v", err)
	}
	if err := verifyChecksum("release.zip", []byte("tampered"), checksums); err == nil {
		t.Fatal("mismatched checksum accepted")
	}
	if err := verifyChecksum("missing.zip", payload, checksums); err == nil {
		t.Fatal("missing checksum accepted")
	}
}

func TestParseChecksums(t *testing.T) {
	checksums, err := parseChecksums([]byte("abcd\n"))
	if err == nil || checksums != nil {
		t.Fatal("invalid checksums file accepted")
	}
	valid := []byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef  release.zip\n")
	checksums, err = parseChecksums(valid)
	if err != nil {
		t.Fatal(err)
	}
	if checksums["release.zip"] != "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" {
		t.Fatalf("parsed checksum = %v", checksums)
	}
}

func TestPortableArchivePathRejectsTraversal(t *testing.T) {
	for _, name := range []string{"../outside", "/absolute", `..\outside`, "folder/../../outside", "C:/outside"} {
		if _, err := archivePath(name); err == nil {
			t.Errorf("unsafe archive path %q accepted", name)
		}
	}
}

func TestPortableArchiveNames(t *testing.T) {
	tests := []struct {
		goos, goarch, want string
	}{
		{"linux", "amd64", "kitsuray.linux.amd64.portable.tar.gz"},
		{"linux", "arm64", "kitsuray.linux.arm64.portable.tar.gz"},
		{"windows", "amd64", "kitsuray.windows.x64.portable.zip"},
		{"darwin", "amd64", "kitsuray.macos.x64.portable.tar.gz"},
		{"darwin", "arm64", "kitsuray.macos.arm64.portable.tar.gz"},
	}
	for _, test := range tests {
		got, err := portableArchiveName(test.goos, test.goarch)
		if err != nil || got != test.want {
			t.Errorf("portableArchiveName(%s, %s) = %q, %v; want %q", test.goos, test.goarch, got, err, test.want)
		}
	}
}

func TestValidateReleaseSource(t *testing.T) {
	for _, source := range []string{
		"https://releases.example.test/kitsuray",
		"http://127.0.0.1:8080/releases",
		"http://localhost:8080/releases",
		"http://[::1]:8080/releases",
	} {
		if _, err := validateReleaseSource(source); err != nil {
			t.Errorf("validateReleaseSource(%q): %v", source, err)
		}
	}
	for _, source := range []string{
		"http://releases.example.test",
		"http://127.0.0.2:8080/releases",
		"ftp://localhost/releases",
		"file:///tmp/releases",
		"https://user:pass@releases.example.test/releases",
		"https://releases.example.test/releases?token=secret",
	} {
		if _, err := validateReleaseSource(source); err == nil {
			t.Errorf("validateReleaseSource(%q) unexpectedly succeeded", source)
		}
	}
}

func TestReleaseSourceFlagOverridesEnvironment(t *testing.T) {
	source, err := resolveReleaseSource("https://flag.example.test/releases", "http://localhost:8000/env")
	if err != nil {
		t.Fatal(err)
	}
	if source != "https://flag.example.test/releases" {
		t.Fatalf("release source = %q; flag should take precedence", source)
	}
	source, err = resolveReleaseSource("", "http://localhost:8000/env")
	if err != nil {
		t.Fatal(err)
	}
	if source != "http://localhost:8000/env" {
		t.Fatalf("environment release source = %q", source)
	}
}

func TestReleaseSourceLegacyEnvironmentFallback(t *testing.T) {
	t.Setenv(releaseSourceEnvironment, "")
	t.Setenv("VLESS_EEVEE_RELEASE_URL", "https://legacy.example.test/releases")

	source, err := releaseSourceFromEnvironment("")
	if err != nil {
		t.Fatal(err)
	}
	if source != "https://legacy.example.test/releases" {
		t.Fatalf("legacy environment release source = %q", source)
	}
}

func TestLocalReleaseSourceCannotRedirectToRemoteHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, "http://updates.example.test/manifest.json", http.StatusFound)
	}))
	defer server.Close()
	_, err := getSourceBytes(context.Background(), newHTTPClient(), server.URL, maxMetadataSize)
	if err == nil || !strings.Contains(err.Error(), "unsafe release redirect") {
		t.Fatalf("remote HTTP redirect error = %v", err)
	}
}

func TestMissingTestReleaseManifestUsesRussianError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/checksums.txt" {
			_, _ = writer.Write([]byte(strings.Repeat("0", sha256.Size*2) + "  ignored.txt\n"))
			return
		}
		http.NotFound(writer, request)
	}))
	defer server.Close()
	_, err := fetchLatestRelease(context.Background(), newHTTPClient(), "linux", "amd64", server.URL)
	want := "В релизе нет manifest.json: релиз не содержит файлов для обновления"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("missing manifest error = %v", err)
	}
}

func TestFetchReleaseFromLocalSource(t *testing.T) {
	files, archiveName := testReleaseFiles(t, false)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		data, ok := files[strings.TrimPrefix(request.URL.Path, "/")]
		if !ok {
			http.NotFound(writer, request)
			return
		}
		_, _ = writer.Write(data)
	}))
	defer server.Close()

	release, err := fetchLatestRelease(context.Background(), newHTTPClient(), "linux", "amd64", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if release.Release.TagName != "9.9.9" || release.Manifest.Version != "9.9.9" {
		t.Fatalf("release version = %q / %q", release.Release.TagName, release.Manifest.Version)
	}
	if release.Archive.Name != archiveName || release.Archive.BrowserDownloadURL != server.URL+"/"+archiveName {
		t.Fatalf("archive = %+v", release.Archive)
	}
}

func TestCheckAndApplyWithoutPortableArchive(t *testing.T) {
	files, archiveName := testReleaseFiles(t, false)
	delete(files, archiveName)
	checksumLines := strings.Split(string(files["checksums.txt"]), "\n")
	filteredChecksums := make([]string, 0, len(checksumLines))
	for _, line := range checksumLines {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == archiveName {
			continue
		}
		filteredChecksums = append(filteredChecksums, line)
	}
	files["checksums.txt"] = []byte(strings.Join(filteredChecksums, "\n"))
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		data, ok := files[strings.TrimPrefix(request.URL.Path, "/")]
		if !ok {
			http.NotFound(writer, request)
			return
		}
		_, _ = writer.Write(data)
	}))
	defer server.Close()

	var manifest ReleaseManifest
	if err := json.Unmarshal(files["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	metadata, err := json.Marshal(manifest.Components)
	if err != nil {
		t.Fatal(err)
	}
	checkDirectory := t.TempDir()
	if err := os.WriteFile(filepath.Join(checkDirectory, "components.json"), metadata, 0600); err != nil {
		t.Fatal(err)
	}
	result, code, err := runOperation(context.Background(), operationOptions{
		Directory:       checkDirectory,
		DataDirectory:   t.TempDir(),
		ConfigDirectory: t.TempDir(),
		ReleaseURL:      server.URL,
		Mode:            "check",
		GOOS:            "darwin",
		GOARCH:          "amd64",
	})
	if err != nil || code != exitNoUpdate {
		t.Fatalf("check result = %+v, code %d, error %v; want no update without an archive", result, code, err)
	}

	olderComponents := manifest.Components
	olderComponents.Helper = "1.0.0"
	olderMetadata, err := json.Marshal(olderComponents)
	if err != nil {
		t.Fatal(err)
	}
	applyDirectory := t.TempDir()
	if err := os.WriteFile(filepath.Join(applyDirectory, "components.json"), olderMetadata, 0600); err != nil {
		t.Fatal(err)
	}
	result, code, err = runOperation(context.Background(), operationOptions{
		Directory:       applyDirectory,
		DataDirectory:   t.TempDir(),
		ConfigDirectory: t.TempDir(),
		ReleaseURL:      server.URL,
		Mode:            "apply",
		GOOS:            "darwin",
		GOARCH:          "amd64",
	})
	wantArchive := "kitsuray.macos.x64.portable.tar.gz"
	if code != exitNetwork || err == nil || !strings.Contains(err.Error(), wantArchive) {
		t.Fatalf("apply result = %+v, code %d, error %v; want missing %s error", result, code, err, wantArchive)
	}
}

func TestCLIUsesReleaseURLFlagAndReportsSource(t *testing.T) {
	files, _ := testReleaseFiles(t, false)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		data, ok := files[strings.TrimPrefix(request.URL.Path, "/")]
		if !ok {
			http.NotFound(writer, request)
			return
		}
		_, _ = writer.Write(data)
	}))
	defer server.Close()
	t.Setenv(releaseSourceEnvironment, "http://updates.example.test/not-allowed")

	directory := t.TempDir()
	configDirectory := t.TempDir()
	stdout, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer stdout.Close()
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	extensionDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(extensionDir, "manifest.json"), []byte(`{"manifest_version":3,"name":"test","version":"1.0.0"}`), 0644); err != nil {
		t.Fatal(err)
	}
	code := runCLI([]string{
		"--dir", directory,
		"--config-dir", configDirectory,
		"--extension-dir", extensionDir,
		"--release-url", server.URL,
		"--check", "--json",
	}, stdout, stderr)
	if code != exitOK {
		_, _ = stderr.Seek(0, 0)
		errorText, _ := io.ReadAll(stderr)
		t.Fatalf("CLI exit code = %d, stderr: %s", code, errorText)
	}
	_, _ = stdout.Seek(0, 0)
	var result UpdateResult
	if err := json.NewDecoder(stdout).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.ReleaseSource != server.URL || !result.UpdateAvailable {
		t.Fatalf("CLI result = %+v", result)
	}
	logData, err := os.ReadFile(filepath.Join(configDirectory, "updater.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logData), "release_source="+server.URL) {
		t.Fatalf("CLI log is missing release source or deprecated flag warning: %s", logData)
	}
}

func TestFetchReleaseRejectsBadManifestChecksum(t *testing.T) {
	files, _ := testReleaseFiles(t, true)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		data, ok := files[strings.TrimPrefix(request.URL.Path, "/")]
		if !ok {
			http.NotFound(writer, request)
			return
		}
		_, _ = writer.Write(data)
	}))
	defer server.Close()

	_, err := fetchLatestRelease(context.Background(), newHTTPClient(), "linux", "amd64", server.URL)
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("bad checksum error = %v", err)
	}
}

func TestApplyRejectsTamperedPortableArchiveChecksum(t *testing.T) {
	files, archiveName := testReleaseFiles(t, false)
	lines := strings.Split(string(files["checksums.txt"]), "\n")
	for index, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == archiveName {
			lines[index] = strings.Repeat("0", sha256.Size*2) + "  " + archiveName
		}
	}
	files["checksums.txt"] = []byte(strings.Join(lines, "\n"))
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		data, ok := files[strings.TrimPrefix(request.URL.Path, "/")]
		if !ok {
			http.NotFound(writer, request)
			return
		}
		_, _ = writer.Write(data)
	}))
	defer server.Close()

	directory := t.TempDir()
	current := ComponentVersions{
		Helper: "1.0.0",
		Cores:  map[string]string{"xray": "1.0.0", "sing-box": "1.0.0", "mihomo": "1.0.0"},
		Geo:    map[string]string{"geoip": "1.0.0", "geosite": "1.0.0"},
	}
	metadata, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "components.json"), metadata, 0600); err != nil {
		t.Fatal(err)
	}
	result, code, err := runOperation(context.Background(), operationOptions{
		Directory:       directory,
		DataDirectory:   t.TempDir(),
		ConfigDirectory: t.TempDir(),
		ReleaseURL:      server.URL,
		Mode:            "apply",
		GOOS:            "linux",
		GOARCH:          "amd64",
	})
	if code != exitChecksum || err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("apply result = %+v, code %d, error %v", result, code, err)
	}
	if result.ReleaseSource != server.URL {
		t.Fatalf("release_source = %q", result.ReleaseSource)
	}
}

func testReleaseFiles(t *testing.T, corruptManifestHash bool) (map[string][]byte, string) {
	t.Helper()
	archiveName, err := portableArchiveName("linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	archive := []byte("portable release")
	manifest, err := json.Marshal(ReleaseManifest{
		Version: "9.9.9",
		Components: ComponentVersions{
			Helper: "9.9.9",
			Cores:  map[string]string{"xray": "1.0.0", "sing-box": "1.0.0", "mihomo": "1.0.0"},
			Geo:    map[string]string{"geoip": "1.0.0", "geosite": "1.0.0"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	manifestHash := sha256.Sum256(manifest)
	archiveHash := sha256.Sum256(archive)
	manifestHashText := hex.EncodeToString(manifestHash[:])
	if corruptManifestHash {
		manifestHashText = strings.Repeat("0", sha256.Size*2)
	}
	checksums := []byte(fmt.Sprintf("%s  manifest.json\n%x  %s\n", manifestHashText, archiveHash, archiveName))
	return map[string][]byte{
		"manifest.json": manifest,
		"checksums.txt": checksums,
		archiveName:     archive,
	}, archiveName
}
