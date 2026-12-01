package main

import (
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUIThemeConfigDirectoryFallsBackToCurrentUsersHome(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", "")
	currentUser, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}

	got, err := uiThemeConfigDirectory()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(currentUser.HomeDir, ".config")
	if runtime.GOOS == "darwin" {
		want = filepath.Join(currentUser.HomeDir, "Library", "Application Support")
	} else if runtime.GOOS == "windows" {
		want = filepath.Join(currentUser.HomeDir, "AppData", "Roaming")
	}
	if got != want {
		t.Fatalf("theme config directory = %q, want %q", got, want)
	}
	gotDirectory, err := resolvedConfigDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if gotDirectory != filepath.Join(want, "kitsuray") {
		t.Fatalf("resolved tray config directory = %q, want %q", gotDirectory, filepath.Join(want, "kitsuray"))
	}
}

func TestReadUIThemePreferenceUsesSavedUserConfig(t *testing.T) {
	configDir := t.TempDir()
	preferenceDir := configDir
	switch runtime.GOOS {
	case "windows":
		t.Setenv("APPDATA", configDir)
	case "darwin":
		home := filepath.Join(configDir, "home")
		if err := os.MkdirAll(home, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("HOME", home)
		preferenceDir = filepath.Join(home, "Library", "Application Support")
	default:
		t.Setenv("XDG_CONFIG_HOME", configDir)
	}
	path := filepath.Join(preferenceDir, "vless-eevee", "ui-theme.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"name":"anime","mode":"light"}`), 0600); err != nil {
		t.Fatal(err)
	}

	got, err := readUIThemePreference()
	if err != nil {
		t.Fatal(err)
	}
	if got != (uiThemePreference{Name: "anime", Mode: "light"}) {
		t.Fatalf("read UI theme preference = %+v", got)
	}
	if _, err := os.Stat(filepath.Join(preferenceDir, "kitsuray", "ui-theme.json")); err != nil {
		t.Fatalf("legacy theme preference was not migrated: %v", err)
	}
}

func TestTrayMenuHasLogsItem(t *testing.T) {
	want := []string{"Update Manager", "About Project", "Logs", "Exit"}
	if len(trayMenuLabels) != len(want) {
		t.Fatalf("tray menu has %d items, want %d", len(trayMenuLabels), len(want))
	}
	for index, label := range want {
		if trayMenuLabels[index] != label {
			t.Errorf("tray menu item %d = %q, want %q", index, trayMenuLabels[index], label)
		}
	}
}

func TestTrayMenuLabelsFollowLanguage(t *testing.T) {
	want := [4]string{"Менеджер обновлений", "О проекте", "Логи", "Выход"}
	if got := trayMenuLabelsForLanguage("ru"); got != want {
		t.Fatalf("trayMenuLabelsForLanguage(ru) = %v, want %v", got, want)
	}
	if got := trayMenuLabelsForLanguage("en"); got != trayMenuLabels {
		t.Fatalf("trayMenuLabelsForLanguage(en) = %v, want %v", got, trayMenuLabels)
	}
}

func TestCoreLogsDirectoryUsesWorkerDataDir(t *testing.T) {
	got, err := coreLogsDirectory(filepath.Join("var", "lib", "kitsuray"))
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("var", "lib", "kitsuray", "logs")
	if got != want {
		t.Fatalf("coreLogsDirectory() = %q, want %q", got, want)
	}
}

func TestParseUpdaterUIURL(t *testing.T) {
	address, err := parseUpdaterUIURL([]byte(`{"url":"http://127.0.0.1:43210/?t=secret"}`))
	if err != nil || address != "http://127.0.0.1:43210/?t=secret" {
		t.Fatalf("parseUpdaterUIURL() = %q, %v", address, err)
	}
	for _, response := range []string{
		`not json`,
		`{"url":"https://127.0.0.1:43210/?t=secret"}`,
		`{"url":"http://localhost:43210/?t=secret"}`,
		`{"url":"http://127.0.0.1/?t=secret"}`,
		`{"url":"http://127.0.0.1:43210/"}`,
	} {
		if _, err := parseUpdaterUIURL([]byte(response)); err == nil {
			t.Errorf("parseUpdaterUIURL(%q) accepted unsafe URL", response)
		}
	}
}

func TestRenderAboutPage(t *testing.T) {
	page, err := renderAboutPage("<script>", "about.png")
	if err != nil {
		t.Fatal(err)
	}
	text := string(page)
	for _, expected := range []string{
		"KitsuRay 🦊",
		"Private proxy. Just for your browser.",
		"Windows · macOS · Linux",
		`src="about.png"`,
		"window.moveTo(",
		"screen.availWidth - window.outerWidth",
		"&lt;script&gt;",
		"https://github.com/evangelion3131/vless-extension/releases",
	} {
		if !strings.Contains(text, expected) {
			t.Errorf("about page does not contain %q", expected)
		}
	}
	if strings.Contains(text, `<p class="version">Версия helper: <script>`) {
		t.Fatal("about page did not escape the version")
	}
}

func TestRenderAboutPageUsesSelectedTheme(t *testing.T) {
	page, err := renderAboutPageWithTheme("1.2.3", "about.png", uiThemePreference{Name: "anime", Mode: "light"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), `<html lang="en" data-language="en" data-theme="anime" data-theme-mode="light">`) {
		t.Fatal("about page does not include selected theme")
	}
}

func TestRenderAboutPageUsesSelectedLanguage(t *testing.T) {
	page, err := renderAboutPageWithLanguage("1.2.3", "about.png", uiThemePreference{Name: "anime", Mode: "light"}, "ru")
	if err != nil {
		t.Fatal(err)
	}
	text := string(page)
	if !strings.Contains(text, `<html lang="ru" data-language="ru"`) ||
		!strings.Contains(text, "Download the latest version") ||
		!strings.Contains(text, "О проекте — KitsuRay") {
		t.Fatal("about page does not include the selected language and translations")
	}
}

func TestAddThemeQueryPreservesUpdaterToken(t *testing.T) {
	got, err := addThemeQuery("http://127.0.0.1:43210/?t=secret", uiThemePreference{Name: "mono", Mode: "dark"})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("t") != "secret" || parsed.Query().Get("theme") != "mono" || parsed.Query().Get("mode") != "dark" {
		t.Fatalf("theme URL query = %q", parsed.RawQuery)
	}
}

func TestAddThemeQuerySupportsClassic(t *testing.T) {
	got, err := addThemeQuery("http://127.0.0.1:43210/", uiThemePreference{Name: "classic", Mode: "dark"})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("theme") != "classic" || parsed.Query().Get("mode") != "dark" {
		t.Fatalf("Classic theme URL query = %q", parsed.RawQuery)
	}
}

func TestAddLanguageQueryPreservesExistingQuery(t *testing.T) {
	got, err := addLanguageQuery("http://127.0.0.1:43210/?t=secret", "ru")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("t") != "secret" || parsed.Query().Get("lang") != "ru" {
		t.Fatalf("language URL query = %q", parsed.RawQuery)
	}
	if _, err := addLanguageQuery("http://127.0.0.1:43210/", "fr"); err == nil {
		t.Fatal("addLanguageQuery accepted unsupported language")
	}
}

func TestAboutWindowSize(t *testing.T) {
	args := aboutWindowArgs("file:///about.html")
	if len(args) != 2 || args[0] != "--app=file:///about.html" || args[1] != "--window-size=450,545" {
		t.Fatalf("aboutWindowArgs() = %v, want app URL and 450x545 window", args)
	}
	managerArgs := appWindowArgs("http://127.0.0.1:43210/?t=secret", managerWindowSize)
	if len(managerArgs) != 2 || !strings.HasPrefix(managerArgs[0], "--app=http://127.0.0.1:") ||
		managerArgs[1] != "--window-size=980,760" {
		t.Fatalf("manager app-window args = %v", managerArgs)
	}
}
