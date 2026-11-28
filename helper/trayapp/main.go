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
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>О программе — vless-eevee</title>
  <style>
    :root { color-scheme: dark; font-family: Inter, "Segoe UI", sans-serif; color: #f4f0ff; background: #100b1b; }
    * { box-sizing: border-box; }
    body { margin: 0; min-width: 360px; min-height: 100vh; display: grid; place-items: center; padding: 32px; }
    main { width: min(680px, 100%); text-align: center; }
    .logo { width: 144px; height: 144px; object-fit: contain; filter: drop-shadow(0 12px 30px #8b5cf677); }
    h1 { margin: 14px 0 6px; font-size: 34px; letter-spacing: -.04em; }
    .tagline { margin: 0; color: #c4b5fd; font-size: 17px; font-weight: 650; }
    .description { max-width: 560px; margin: 16px auto 24px; color: #c5bfd1; line-height: 1.65; }
    .badges { display: flex; flex-wrap: wrap; justify-content: center; gap: 9px; margin: 22px 0 28px; }
    .badge { padding: 8px 12px; border: 1px solid #44365c; border-radius: 999px; background: #1b1429; color: #ddd4f3; font-size: 12px; }
    .actions { display: flex; justify-content: center; flex-wrap: wrap; gap: 12px; }
    a { color: #fff; text-decoration: none; font-weight: 650; }
    .button { display: inline-block; padding: 11px 17px; border: 1px solid #8058d6; border-radius: 10px; background: #7044c7; }
    .button.secondary { background: #1b1429; border-color: #44365c; }
    .version { margin-top: 22px; color: #9c91ac; font-size: 12px; }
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
	page, err := renderAboutPage(appVersion, "about.png")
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
	var page strings.Builder
	if err := aboutPageTemplate.Execute(&page, struct {
		Version string
		IconURL string
	}{Version: version, IconURL: iconURL}); err != nil {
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
	configDir, err := os.UserConfigDir()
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
