package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	_ "embed"

	"github.com/getlantern/systray"
)

//go:embed icon.png
var icon []byte

//go:embed icon-template.png
var templateIcon []byte

//go:embed icon.ico
var windowsIcon []byte

//go:embed assets/about.png
var aboutImage []byte

var appVersion = "0.0.0"

const aboutWindowSize = "450,545"
const managerWindowSize = "980,760"

var trayMenuLabels = [...]string{"Менеджер обновлений", "О программе", "Выход"}

var aboutPageTemplate = template.Must(template.New("about").Parse(`<!doctype html>
<html lang="ru" data-theme="{{.Theme.Name}}" data-theme-mode="{{.Theme.Mode}}">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>О программе — vless-eevee</title>
  <style>
    :root { font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "SF Pro Display", system-ui, "Helvetica Neue", sans-serif; font-size: 13px; font-feature-settings: "kern" 1, "liga" 1; font-variant-numeric: tabular-nums; color: var(--text); background: var(--bg); --bg: #f5f5f7; --panel: #fff; --text: #1d1d1f; --muted: #636366; --line: rgba(0,0,0,.1); --accent: #2ecc8f; --accent-text: #06192d; --accent-foreground: #2ecc8f; --soft: rgba(10,132,255,.12); --logo-shadow: 0 12px 30px rgba(28,35,50,.12); }
    :root[data-theme="classic"] { color-scheme: dark; --bg: #0c0e12; --panel: #151922; --text: #eef0f4; --muted: #7d8594; --line: #252b37; --accent: #2ecc8f; --accent-text: #06281b; --accent-foreground: #2ecc8f; --soft: rgba(46,204,143,.12); --logo-shadow: 0 12px 30px rgba(0,0,0,.4); }
    :root[data-theme="gamer-neon"] { color-scheme: dark; --bg: #0b0614; --panel: #160d27; --text: #f7f0ff; --muted: #c1afd6; --line: #38244f; --accent: #7c3aed; --accent-text: #fff; --accent-foreground: #d49aff; --soft: rgba(168,85,247,.18); --logo-shadow: 0 12px 30px rgba(168,85,247,.4); }
    :root[data-theme="anime"] { --bg: #fff7fb; --panel: #fff; --text: #38263f; --muted: #695876; --line: #ead9ea; --accent: #a82068; --accent-text: #fff; --accent-foreground: #a82068; --soft: rgba(232,123,177,.2); --logo-shadow: 0 12px 30px rgba(118,79,133,.18); }
    :root[data-theme="mono"] { --bg: #fff; --panel: #fff; --text: #111; --muted: #555; --line: #bdbdbd; --accent: #111; --accent-text: #fff; --accent-foreground: #111; --soft: #eee; --logo-shadow: none; }
    :root[data-theme="mono"][data-theme-mode="dark"] { color-scheme: dark; --bg: #111; --panel: #171717; --text: #f5f5f5; --muted: #c0c0c0; --line: #555; --accent: #f5f5f5; --accent-text: #111; --accent-foreground: #f5f5f5; --soft: #292929; }
    :root[data-theme="macos"][data-theme-mode="dark"] { color-scheme: dark; --bg: #1e1e1e; --panel: #2c2c2e; --text: #f5f5f7; --muted: #aeaeb2; --line: rgba(255,255,255,.12); --accent: #2ecc8f; --accent-text: #06192d; --accent-foreground: #2ecc8f; --soft: rgba(10,132,255,.18); --logo-shadow: 0 12px 30px rgba(0,0,0,.3); }
    @media (prefers-color-scheme: dark) {
      :root[data-theme="macos"][data-theme-mode="system"] { color-scheme: dark; --bg: #1e1e1e; --panel: #2c2c2e; --text: #f5f5f7; --muted: #aeaeb2; --line: rgba(255,255,255,.12); --accent: #0a84ff; --accent-text: #06192d; --accent-foreground: #69b4ff; --soft: rgba(10,132,255,.18); --logo-shadow: 0 12px 30px rgba(0,0,0,.3); }
      :root[data-theme="mono"][data-theme-mode="system"] { color-scheme: dark; --bg: #111; --panel: #171717; --text: #f5f5f5; --muted: #c0c0c0; --line: #555; --accent: #f5f5f5; --accent-text: #111; --accent-foreground: #f5f5f5; --soft: #292929; }
    }
    :root[data-theme="mono"][data-theme-mode="light"], :root[data-theme="macos"][data-theme-mode="light"] { color-scheme: light; }
    * { box-sizing: border-box; }
    body { margin: 0; min-width: 360px; min-height: 100vh; display: grid; place-items: center; padding: 32px; }
    :root[data-theme="anime"] body { background: linear-gradient(145deg, #fff7fb, #eff6ff 55%, #f6f0ff); }
    main { width: min(680px, 100%); text-align: center; }
    .logo { width: 144px; height: 144px; object-fit: contain; filter: drop-shadow(var(--logo-shadow)); }
    h1 { margin: 14px 0 6px; font-size: 34px; letter-spacing: -.04em; }
    .tagline { margin: 0; color: var(--accent-foreground); font-size: 17px; font-weight: 650; }
    .description { max-width: 560px; margin: 16px auto 24px; color: var(--muted); line-height: 1.65; }
    .badges { display: flex; flex-wrap: wrap; justify-content: center; gap: 9px; margin: 22px 0 28px; }
    .badge { padding: 8px 12px; border: 1px solid var(--line); border-radius: 999px; background: var(--panel); color: var(--text); font-size: 12px; }
    .actions { display: flex; justify-content: center; flex-wrap: wrap; gap: 12px; }
    a { color: var(--accent-foreground); text-decoration: none; font-weight: 650; }
    .button { display: inline-block; padding: 11px 17px; border: 1px solid var(--accent); border-radius: 10px; background: var(--accent); }
    a.button { color: var(--accent-text); }
    .button.secondary { background: var(--panel); color: var(--text); border-color: var(--line); }
    .version { margin-top: 22px; color: var(--muted); font-size: 12px; }
    :root[data-theme="gamer-neon"] .button { box-shadow: 0 0 16px rgba(168,85,247,.25); }
    :root[data-theme="mono"] .button, :root[data-theme="mono"] .badge { box-shadow: none; border-radius: 0; }
  </style>
</head>
<body>
  <main>
    <img class="logo" src="{{.IconURL}}" alt="vless-eevee">
    <h1>vless-eevee 🦊</h1>
    <p class="tagline">Private proxy. Just for your browser.</p>
    <p class="description">Лёгкий VLESS-прокси для Chrome, Brave и Chromium. Подключайтесь к своим серверам прямо в браузере — остальные приложения продолжают работать через обычное соединение.</p>
    <div class="badges">
      <span class="badge">Windows · macOS · Linux</span>
      <span class="badge">Chrome · Brave · Chromium</span>
      <span class="badge">VLESS</span>
      <span class="badge">Только для браузера</span>
    </div>
    <div class="actions">
      <a class="button" href="https://github.com/evangelion3131/vless-extension/releases">Скачать последнюю версию</a>
      <a class="button secondary" href="https://github.com/evangelion3131/vless-extension">Проект на GitHub</a>
    </div>
    <p class="version">Версия helper: {{.Version}}</p>
  </main>
  <script>
    window.addEventListener("load", () => {
      window.moveTo(
        Math.round(screen.availLeft + (screen.availWidth - window.outerWidth) / 2),
        Math.round(screen.availTop + (screen.availHeight - window.outerHeight) / 2)
      );
    });
  </script>
</body>
</html>`))

func main() {
	acquired, err := acquireInstance()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if !acquired {
		return
	}
	defer releaseInstance()

	dataDir := parseDataDir(os.Args[1:])
	systray.Run(func() {
		setTrayIcon()
		systray.SetTitle("vless-eevee")
		systray.SetTooltip("vless-eevee")
		managerItem := systray.AddMenuItem(trayMenuLabels[0], "Открыть менеджер обновлений")
		aboutItem := systray.AddMenuItem(trayMenuLabels[1], "Информация о vless-eevee")
		exitItem := systray.AddMenuItem(trayMenuLabels[2], "Закрыть значок в трее")
		go func() {
			for {
				select {
				case <-managerItem.ClickedCh:
					go func() {
						if err := showManagerWindow(dataDir); err != nil {
							setErrorTooltip(err)
						}
					}()
				case <-aboutItem.ClickedCh:
					go func() {
						if err := showAboutWindow(); err != nil {
							setErrorTooltip(err)
						}
					}()
				case <-exitItem.ClickedCh:
					systray.Quit()
					return
				}
			}
		}()
	}, func() {})
}

func parseDataDir(args []string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-data-dir" {
			return args[i+1]
		}
	}
	return ""
}

func showAboutWindow() error {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return fmt.Errorf("получение каталога окна «О программе»: %w", err)
	}
	aboutDir := filepath.Join(cacheDir, "vless-eevee", "about")
	if err := os.MkdirAll(aboutDir, 0700); err != nil {
		return fmt.Errorf("создание каталога окна «О программе»: %w", err)
	}
	iconPath := filepath.Join(aboutDir, "about.png")
	if err := os.WriteFile(iconPath, aboutImage, 0600); err != nil {
		return fmt.Errorf("сохранение иконки окна «О программе»: %w", err)
	}
	theme, err := readUIThemePreference()
	if err != nil {
		return fmt.Errorf("чтение оформления окна «О программе»: %w", err)
	}
	page, err := renderAboutPageWithTheme(appVersion, "about.png", theme)
	if err != nil {
		return fmt.Errorf("подготовка окна «О программе»: %w", err)
	}
	pagePath := filepath.Join(aboutDir, "index.html")
	if err := os.WriteFile(pagePath, page, 0600); err != nil {
		return fmt.Errorf("сохранение страницы окна «О программе»: %w", err)
	}
	if err := openAppWindow(fileURL(pagePath), pagePath, aboutWindowSize); err != nil {
		return fmt.Errorf("открытие окна «О программе»: %w", err)
	}
	return nil
}

func renderAboutPage(version, iconURL string) ([]byte, error) {
	return renderAboutPageWithTheme(version, iconURL, uiThemePreference{Name: "classic", Mode: "dark"})
}

func renderAboutPageWithTheme(version, iconURL string, theme uiThemePreference) ([]byte, error) {
	if !validUITheme(theme.Name, theme.Mode) {
		return nil, fmt.Errorf("invalid UI theme %q with mode %q", theme.Name, theme.Mode)
	}
	var page strings.Builder
	if err := aboutPageTemplate.Execute(&page, struct {
		Version string
		IconURL string
		Theme   uiThemePreference
	}{Version: version, IconURL: iconURL, Theme: theme}); err != nil {
		return nil, err
	}
	return []byte(page.String()), nil
}

func fileURL(filePath string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(filePath)}).String()
}

func aboutWindowArgs(pageURL string) []string {
	return appWindowArgs(pageURL, aboutWindowSize)
}

func appWindowArgs(pageURL, windowSize string) []string {
	return []string{"--app=" + pageURL, "--window-size=" + windowSize}
}

func openAppWindow(pageURL, fallbackPath, windowSize string) error {
	if browser := findAppBrowser(); browser != "" {
		command := exec.Command(browser, appWindowArgs(pageURL, windowSize)...)
		if err := command.Start(); err == nil {
			go command.Wait()
			return nil
		}
	}
	var command *exec.Cmd
	target := fallbackPath
	if target == "" {
		target = pageURL
	}
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", target)
	case "darwin":
		command = exec.Command("open", target)
	case "linux":
		command = exec.Command("xdg-open", target)
	default:
		return fmt.Errorf("открытие окна не поддерживается на %s", runtime.GOOS)
	}
	if err := command.Start(); err != nil {
		return err
	}
	go command.Wait()
	return nil
}

func findAppBrowser() string {
	switch runtime.GOOS {
	case "linux":
		for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "brave-browser", "microsoft-edge"} {
			if browser, err := exec.LookPath(name); err == nil {
				return browser
			}
		}
	case "darwin":
		for _, browser := range []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		} {
			if _, err := os.Stat(browser); err == nil {
				return browser
			}
		}
	case "windows":
		for _, directory := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
			if directory == "" {
				continue
			}
			for _, relative := range []string{
				"Google/Chrome/Application/chrome.exe",
				"BraveSoftware/Brave-Browser/Application/brave.exe",
				"Chromium/Application/chrome.exe",
				"Microsoft/Edge/Application/msedge.exe",
			} {
				browser := filepath.Join(directory, relative)
				if _, err := os.Stat(browser); err == nil {
					return browser
				}
			}
		}
	}
	return ""
}

func updaterInstallDirectory(executableDirectory string) string {
	if runtime.GOOS == "darwin" {
		for _, directory := range []string{
			"/Library/Application Support/vless-eevee",
			filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "vless-eevee"),
		} {
			if directory != "" {
				if _, err := os.Stat(filepath.Join(directory, "vless-eevee-updater")); err == nil {
					return directory
				}
			}
		}
	}
	return executableDirectory
}

func resolvedConfigDirectory() string {
	configDir, err := uiThemeConfigDirectory()
	if err != nil {
		return ""
	}
	return filepath.Join(configDir, "vless-eevee")
}

type updaterUIURL struct {
	URL string `json:"url"`
}

func showManagerWindow(dataDir string) error {
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("получение пути трея: %w", err)
	}
	applicationDirectory := updaterInstallDirectory(filepath.Dir(executable))
	updaterName := "vless-eevee-updater"
	if runtime.GOOS == "windows" {
		updaterName += ".exe"
	}
	updaterPath := filepath.Join(applicationDirectory, updaterName)
	if _, err := os.Stat(updaterPath); err != nil {
		return fmt.Errorf("updater не найден рядом с треем: %w", err)
	}
	configDir := resolvedConfigDirectory()
	if configDir == "" {
		return fmt.Errorf("не удалось определить пользовательский каталог конфигурации")
	}
	arguments := []string{
		"ui", "--dir", applicationDirectory,
		"--config-dir", configDir,
	}
	if dataDir != "" {
		arguments = append(arguments, "--data-dir", dataDir)
	}
	command := exec.Command(updaterPath, arguments...)
	stdout, err := command.StdoutPipe()
	if err != nil {
		return fmt.Errorf("подключение вывода updater: %w", err)
	}
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		return fmt.Errorf("запуск менеджера обновлений: %w", err)
	}
	type uiReadResult struct {
		address string
		err     error
	}
	lineResult := make(chan uiReadResult, 1)
	go func() {
		line, readErr := bufio.NewReader(stdout).ReadString('\n')
		if readErr != nil {
			lineResult <- uiReadResult{err: readErr}
			return
		}
		address, parseErr := parseUpdaterUIURL([]byte(line))
		lineResult <- uiReadResult{address: address, err: parseErr}
	}()
	var managerURL string
	select {
	case result := <-lineResult:
		if result.err != nil {
			_ = command.Process.Kill()
			if processErr := command.Wait(); processErr != nil {
				return fmt.Errorf("updater ui: %w (%v)", result.err, processErr)
			}
			return fmt.Errorf("updater ui: %w", result.err)
		}
		managerURL = result.address
	case <-time.After(15 * time.Second):
		_ = command.Process.Kill()
		<-lineResult
		_ = command.Wait()
		return fmt.Errorf("updater ui не ответил за 15 секунд")
	}
	go func() {
		if err := command.Wait(); err != nil {
			setErrorTooltip(fmt.Errorf("updater UI завершился с ошибкой: %w", err))
		}
	}()
	theme, err := readUIThemePreference()
	if err != nil {
		return fmt.Errorf("чтение оформления менеджера обновлений: %w", err)
	}
	managerURL, err = addThemeQuery(managerURL, theme)
	if err != nil {
		return fmt.Errorf("передача оформления менеджеру обновлений: %w", err)
	}
	if err := openAppWindow(managerURL, "", managerWindowSize); err != nil {
		return fmt.Errorf("открытие менеджера обновлений: %w", err)
	}
	return nil
}

func parseUpdaterUIURL(data []byte) (string, error) {
	var response updaterUIURL
	if err := json.Unmarshal(data, &response); err != nil {
		return "", fmt.Errorf("некорректный ответ updater: %w", err)
	}
	parsed, err := url.Parse(response.URL)
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" ||
		parsed.Hostname() != "127.0.0.1" || parsed.Port() == "" || parsed.Query().Get("t") == "" ||
		parsed.User != nil || parsed.Path != "/" {
		return "", fmt.Errorf("updater вернул небезопасный URL менеджера")
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("updater вернул небезопасный URL менеджера")
	}
	return response.URL, nil
}

func setErrorTooltip(err error) {
	systray.SetTooltip("Ошибка обновления: " + err.Error())
}
