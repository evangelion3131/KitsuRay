package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

type updaterGTK struct {
	app           *gtk.Application
	window        *gtk.ApplicationWindow
	controller    *uiApplication
	baseURL       string
	token         string
	language      string
	client        *http.Client
	status        uiStatus
	lastResult    uiUpdateResult
	updateReady   bool
	busy          bool
	useUnpacked   *gtk.CheckButton
	unpackedPath  *gtk.Entry
	browse        *gtk.Button
	savePath      *gtk.Button
	check         *gtk.Button
	apply         *gtk.Button
	cancel        *gtk.Button
	progress      *gtk.ProgressBar
	message       *gtk.Label
	installPath   *gtk.Label
	releaseSource *gtk.Label
	permission    *gtk.Label
	notes         *gtk.Label
	logView       *gtk.TextView
	rows          map[string]updaterComponentRow
	logLines      []string
	provider      *gtk.CSSProvider
	mu            sync.Mutex
}

type updaterUITheme struct {
	Name string `json:"name"`
	Mode string `json:"mode"`
}

type updaterComponentRow struct {
	installed *gtk.Label
	available *gtk.Label
	status    *gtk.Label
}

var updaterComponents = []struct {
	key   string
	label string
	ru    string
}{
	{"helper", "Worker", "Worker"},
	{"xray", "Xray", "Xray"},
	{"sing-box", "sing-box", "sing-box"},
	{"mihomo", "Mihomo", "Mihomo"},
	{"geoip", "geoip.dat", "geoip.dat"},
	{"geosite", "geosite.dat", "geosite.dat"},
	{"extension", "Extension", "Расширение"},
}

func runGTKUpdaterUI(controller *uiApplication, host, token, language string, _ updaterUITheme, stdout *os.File) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := configureGTKRuntime(); err != nil {
		return err
	}
	if language != "ru" {
		language = "en"
	}

	ui := &updaterGTK{
		controller: controller,
		baseURL:    "http://" + host,
		token:      token,
		language:   language,
		client:     &http.Client{Timeout: uiOperationTimeout + time.Minute},
		rows:       make(map[string]updaterComponentRow),
	}
	ui.app = gtk.NewApplication("com.kitsuray.updater", gio.ApplicationFlagsNone)
	ui.app.ConnectActivate(func() {
		ui.build()
		ui.connectEvents()
		ui.loadStatus()
		glib.TimeoutAdd(15000, func() bool {
			controller.mu.Lock()
			controller.lastHeartbeat = time.Now()
			controller.mu.Unlock()
			return true
		})
		controller.setWindowCallbacks(
			func() { glib.IdleAdd(func() bool { ui.window.Present(); return false }) },
			func() { glib.IdleAdd(func() bool { ui.window.Close(); return false }) },
		)
		fmt.Fprintln(stdout, `{"ready":true}`)
	})
	if ui.app.Run([]string{os.Args[0]}) != 0 {
		return fmt.Errorf("GTK updater window exited unsuccessfully")
	}
	return nil
}

func configureGTKRuntime() error {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve GTK runtime directory: %w", err)
	}
	prefix := filepath.Dir(executable)
	if runtime.GOOS == "darwin" {
		bundledResources := filepath.Join(prefix, "..", "Resources")
		if _, err := os.Stat(filepath.Join(bundledResources, "share", "gtk-4.0")); err == nil {
			prefix = bundledResources
		}
	}
	schemas := filepath.Join(prefix, "share", "glib-2.0", "schemas")
	if _, err := os.Stat(schemas); err != nil {
		return fmt.Errorf("GTK4 runtime schemas are unavailable: %w", err)
	}
	if err := os.Setenv("GTK_DATA_PREFIX", prefix); err != nil {
		return fmt.Errorf("configure GTK4 data prefix: %w", err)
	}
	if err := os.Setenv("GSETTINGS_SCHEMA_DIR", schemas); err != nil {
		return fmt.Errorf("configure GTK4 schemas: %w", err)
	}
	return nil
}

func validUpdaterTheme(theme updaterUITheme) bool {
	switch theme.Name {
	case "classic":
		return theme.Mode == "dark"
	case "macos", "mono":
		return theme.Mode == "system" || theme.Mode == "light" || theme.Mode == "dark"
	case "gamer-neon":
		return theme.Mode == "dark"
	case "anime":
		return theme.Mode == "light"
	case "midnight", "aurora", "sunset":
		return theme.Mode == "dark"
	default:
		return false
	}
}

func (ui *updaterGTK) tr(en, ru string) string {
	if ui.language == "ru" {
		return ru
	}
	return en
}

func (ui *updaterGTK) build() {
	ui.window = gtk.NewApplicationWindow(ui.app)
	ui.window.SetTitle(ui.tr("Update Manager — KitsuRay", "Менеджер обновлений — KitsuRay"))
	ui.window.SetDefaultSize(940, 760)
	ui.window.SetResizable(true)

	root := gtk.NewBox(gtk.OrientationVertical, 12)
	root.SetMarginTop(20)
	root.SetMarginBottom(20)
	root.SetMarginStart(20)
	root.SetMarginEnd(20)

	header := gtk.NewBox(gtk.OrientationVertical, 3)
	title := gtk.NewLabel(ui.tr("Update Manager", "Менеджер обновлений"))
	title.AddCSSClass("title")
	title.SetHAlign(gtk.AlignStart)
	subtitle := gtk.NewLabel(ui.tr("KitsuRay · Worker, cores and geo files", "KitsuRay · Worker, ядра и geo-файлы"))
	subtitle.AddCSSClass("muted")
	subtitle.SetHAlign(gtk.AlignStart)
	header.Append(title)
	header.Append(subtitle)
	root.Append(header)

	ui.releaseSource = gtk.NewLabel("")
	ui.releaseSource.AddCSSClass("notice")
	ui.releaseSource.SetHAlign(gtk.AlignStart)
	ui.releaseSource.SetWrap(true)
	root.Append(ui.releaseSource)

	extensionNotice := gtk.NewLabel(ui.tr(
		"The browser extension updates automatically through the Chrome Web Store.",
		"Расширение обновляется автоматически через Chrome Web Store.",
	))
	extensionNotice.AddCSSClass("muted")
	extensionNotice.SetHAlign(gtk.AlignStart)
	root.Append(extensionNotice)
	storeLink := gtk.NewLinkButtonWithLabel(
		"https://chromewebstore.google.com/detail/mdilffmfflbgpfoblgbgldgjhimldeff",
		ui.tr("Open Chrome Web Store", "Открыть Chrome Web Store"),
	)
	storeLink.SetHAlign(gtk.AlignStart)
	root.Append(storeLink)

	card := gtk.NewBox(gtk.OrientationVertical, 12)
	card.AddCSSClass("updater-card")
	componentsTitle := gtk.NewLabel(ui.tr("Components", "Компоненты"))
	componentsTitle.AddCSSClass("section-title")
	componentsTitle.SetHAlign(gtk.AlignStart)
	card.Append(componentsTitle)

	grid := gtk.NewGrid()
	grid.SetColumnSpacing(14)
	grid.SetRowSpacing(7)
	for index, heading := range []string{
		ui.tr("Component", "Компонент"),
		ui.tr("Installed", "Установлено"),
		ui.tr("Available", "Доступно"),
		ui.tr("Status", "Статус"),
	} {
		label := gtk.NewLabel(heading)
		label.AddCSSClass("muted")
		label.SetHAlign(gtk.AlignStart)
		grid.Attach(label, index, 0, 1, 1)
	}
	for rowIndex, component := range updaterComponents {
		name := gtk.NewLabel(ui.tr(component.label, component.ru))
		name.SetHAlign(gtk.AlignStart)
		installed := gtk.NewLabel("—")
		available := gtk.NewLabel("—")
		status := gtk.NewLabel(ui.tr("Not checked", "Не проверено"))
		for _, label := range []*gtk.Label{installed, available, status} {
			label.SetHAlign(gtk.AlignStart)
		}
		installed.AddCSSClass("version")
		available.AddCSSClass("version")
		grid.Attach(name, 0, rowIndex+1, 1, 1)
		grid.Attach(installed, 1, rowIndex+1, 1, 1)
		grid.Attach(available, 2, rowIndex+1, 1, 1)
		grid.Attach(status, 3, rowIndex+1, 1, 1)
		ui.rows[component.key] = updaterComponentRow{installed: installed, available: available, status: status}
	}
	card.Append(grid)
	ui.installPath = gtk.NewLabel("")
	ui.installPath.AddCSSClass("muted")
	ui.installPath.SetHAlign(gtk.AlignStart)
	ui.installPath.SetWrap(true)
	card.Append(ui.installPath)

	ui.useUnpacked = gtk.NewCheckButtonWithLabel(ui.tr("Use an unpacked extension", "Использовать распакованное расширение"))
	card.Append(ui.useUnpacked)
	pathRow := gtk.NewBox(gtk.OrientationHorizontal, 8)
	ui.unpackedPath = gtk.NewEntry()
	ui.unpackedPath.SetPlaceholderText(ui.tr("/path/to/unpacked/extension", "/путь/к/распакованному/расширению"))
	ui.unpackedPath.SetHExpand(true)
	ui.browse = gtk.NewButtonWithLabel(ui.tr("Browse…", "Обзор…"))
	ui.savePath = gtk.NewButtonWithLabel(ui.tr("Save path", "Сохранить путь"))
	pathRow.Append(ui.unpackedPath)
	pathRow.Append(ui.browse)
	pathRow.Append(ui.savePath)
	card.Append(pathRow)

	ui.permission = gtk.NewLabel(ui.tr(
		"Updating the system installation directory requires administrator approval.",
		"Для обновления системной папки потребуется подтверждение администратора.",
	))
	ui.permission.AddCSSClass("notice")
	ui.permission.SetHAlign(gtk.AlignStart)
	ui.permission.SetWrap(true)
	card.Append(ui.permission)

	buttons := gtk.NewBox(gtk.OrientationHorizontal, 8)
	ui.check = gtk.NewButtonWithLabel(ui.tr("Check", "Проверить"))
	ui.apply = gtk.NewButtonWithLabel(ui.tr("Update", "Обновить"))
	ui.apply.AddCSSClass("suggested-action")
	ui.cancel = gtk.NewButtonWithLabel(ui.tr("Cancel", "Отмена"))
	ui.cancel.SetVisible(false)
	buttons.Append(ui.check)
	buttons.Append(ui.apply)
	buttons.Append(ui.cancel)
	card.Append(buttons)
	ui.progress = gtk.NewProgressBar()
	ui.progress.SetShowText(true)
	card.Append(ui.progress)
	ui.message = gtk.NewLabel(ui.tr("Loading status…", "Загрузка состояния…"))
	ui.message.SetHAlign(gtk.AlignStart)
	ui.message.SetWrap(true)
	card.Append(ui.message)

	logTitle := gtk.NewLabel(ui.tr("Update log", "Журнал обновления"))
	logTitle.AddCSSClass("section-title")
	logTitle.SetHAlign(gtk.AlignStart)
	card.Append(logTitle)
	ui.logView = gtk.NewTextView()
	ui.logView.SetEditable(false)
	ui.logView.SetMonospace(true)
	ui.logView.SetWrapMode(gtk.WrapWordChar)
	logScroll := gtk.NewScrolledWindow()
	logScroll.SetMinContentHeight(130)
	logScroll.SetVExpand(true)
	logScroll.SetChild(ui.logView)
	card.Append(logScroll)
	root.Append(card)

	notesCard := gtk.NewBox(gtk.OrientationVertical, 7)
	notesCard.AddCSSClass("updater-card")
	notesTitle := gtk.NewLabel(ui.tr("Release notes", "Заметки к релизу"))
	notesTitle.AddCSSClass("section-title")
	notesTitle.SetHAlign(gtk.AlignStart)
	ui.notes = gtk.NewLabel("")
	ui.notes.SetHAlign(gtk.AlignStart)
	ui.notes.SetWrap(true)
	notesCard.Append(notesTitle)
	notesCard.Append(ui.notes)
	root.Append(notesCard)

	ui.check.ConnectClicked(ui.checkUpdates)
	ui.apply.ConnectClicked(ui.applyUpdates)
	ui.useUnpacked.ConnectToggled(func() {
		enabled := ui.useUnpacked.Active()
		ui.unpackedPath.SetSensitive(enabled)
		ui.browse.SetSensitive(enabled)
		ui.savePath.SetSensitive(enabled)
	})
	ui.browse.ConnectClicked(ui.browseForExtension)
	ui.savePath.ConnectClicked(ui.saveExtensionConfig)
	ui.cancel.ConnectClicked(func() {
		ui.cancel.SetVisible(false)
		ui.setMessage(ui.tr("Update cancelled.", "Обновление отменено."), false)
	})
	ui.window.SetChild(root)
	ui.installCSS()
	ui.window.ConnectCloseRequest(func() bool {
		ui.app.Quit()
		return false
	})
	ui.window.Present()
}

func (ui *updaterGTK) installCSS() {
	ui.provider = gtk.NewCSSProvider()
	ui.provider.LoadFromData(`
window { background-color: @theme_bg_color; color: @theme_fg_color; font-family: sans-serif; font-size: 13px; }
.title { color: @theme_fg_color; font-size: 22px; font-weight: 700; }
.section-title { color: @theme_fg_color; font-size: 16px; font-weight: 700; }
.muted { opacity: .72; }
.updater-card { background-color: @theme_base_color; color: @theme_text_color; border: 1px solid alpha(@theme_fg_color, 0.12); border-radius: 12px; padding: 14px; box-shadow: none; }
.notice { background-color: @theme_base_color; border: 1px solid alpha(@theme_fg_color, 0.12); border-radius: 9px; padding: 8px; }
.version { font-family: monospace; }
button { border-radius: 8px; padding: 7px 12px; }
button.suggested-action { font-weight: 700; }
entry { border-radius: 8px; padding: 7px; }
label.success { color: @success_color; font-weight: 600; }
label.warning { color: @warning_color; }
label.error { color: @error_color; font-weight: 600; }
`)
	if display := gdk.DisplayGetDefault(); display != nil {
		gtk.StyleContextAddProviderForDisplay(display, ui.provider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	}
}

func (ui *updaterGTK) request(method, path string, body, result any) error {
	var payload *bytes.Reader
	if body == nil {
		payload = bytes.NewReader(nil)
	} else {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode updater request: %w", err)
		}
		payload = bytes.NewReader(encoded)
	}
	ctx, cancel := context.WithTimeout(context.Background(), ui.client.Timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, ui.baseURL+path, payload)
	if err != nil {
		return fmt.Errorf("create updater request: %w", err)
	}
	request.Header.Set(uiTokenHeader, ui.token)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", ui.baseURL)
	}
	response, err := ui.client.Do(request)
	if err != nil {
		return fmt.Errorf("connect to updater: %w", err)
	}
	defer response.Body.Close()
	if result == nil && response.StatusCode >= 200 && response.StatusCode < 300 {
		return nil
	}
	var responseData struct {
		Error string `json:"error"`
	}
	data := json.NewDecoder(response.Body)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_ = data.Decode(&responseData)
		if responseData.Error != "" {
			return fmt.Errorf("%s", responseData.Error)
		}
		return fmt.Errorf("updater returned HTTP %d", response.StatusCode)
	}
	if result != nil {
		if err := data.Decode(result); err != nil {
			return fmt.Errorf("decode updater response: %w", err)
		}
	}
	return nil
}

func (ui *updaterGTK) loadStatus() {
	go func() {
		var status uiStatus
		err := ui.request(http.MethodGet, "/api/status", nil, &status)
		glib.IdleAdd(func() bool {
			if err != nil {
				ui.setMessage(err.Error(), true)
				ui.appendLog(err.Error())
				return false
			}
			ui.status = status
			ui.useUnpacked.SetActive(status.UseUnpackedExtension)
			ui.unpackedPath.SetText(status.UnpackedExtensionDir)
			ui.unpackedPath.SetSensitive(status.UseUnpackedExtension)
			ui.browse.SetSensitive(status.UseUnpackedExtension)
			ui.savePath.SetSensitive(status.UseUnpackedExtension)
			ui.showReleaseSource(status.ReleaseSource)
			appWritable := true
			for _, name := range []string{"helper", "xray", "sing-box", "mihomo", "geoip", "geosite"} {
				appWritable = appWritable && status.Writable[name]
			}
			message := fmt.Sprintf("Installation directory: %s · %s", status.Directory, ui.tr("writable", "запись доступна"))
			if !appWritable {
				message = fmt.Sprintf("Installation directory: %s · %s", status.Directory, ui.tr("administrator approval will be required to update", "потребуется подтверждение администратора при обновлении"))
			}
			ui.installPath.SetText(message)
			ui.permission.SetVisible(!appWritable)
			ui.renderRows(nil)
			ui.setMessage(ui.tr("Click “Check” to look for updates.", "Нажмите «Проверить», чтобы найти обновления."), false)
			return false
		})
	}()
}

func (ui *updaterGTK) checkUpdates() {
	if ui.busy {
		return
	}
	ui.busy = true
	ui.setSensitive(false)
	ui.setMessage(ui.tr("Checking for updates…", "Проверяю доступные обновления…"), false)
	go func() {
		var result uiUpdateResult
		err := ui.request(http.MethodPost, "/api/check", map[string]bool{}, &result)
		glib.IdleAdd(func() bool {
			ui.busy = false
			ui.setSensitive(true)
			if err != nil {
				ui.appendLog(err.Error())
				ui.setMessage(err.Error(), true)
				return false
			}
			ui.showResult(result)
			return false
		})
	}()
}

func (ui *updaterGTK) applyUpdates() {
	if ui.busy || !ui.updateReady {
		return
	}
	ui.busy = true
	ui.setSensitive(false)
	ui.progress.SetPulseStep(.15)
	ui.progress.Pulse()
	ui.setMessage(ui.tr("Starting update…", "Запускаю обновление…"), false)
	go func() {
		err := ui.request(http.MethodPost, "/api/apply", map[string]bool{}, nil)
		glib.IdleAdd(func() bool {
			if err != nil {
				ui.busy = false
				ui.setSensitive(true)
				ui.setMessage(err.Error(), true)
				ui.appendLog(err.Error())
			}
			return false
		})
	}()
}

func (ui *updaterGTK) saveExtensionConfig() {
	if ui.busy {
		return
	}
	body := UpdaterConfig{
		UseUnpackedExtension: ui.useUnpacked.Active(),
		UnpackedExtensionDir: strings.TrimSpace(ui.unpackedPath.Text()),
	}
	go func() {
		err := ui.request(http.MethodPost, "/api/config", body, nil)
		glib.IdleAdd(func() bool {
			if err != nil {
				ui.setMessage(err.Error(), true)
				ui.appendLog(err.Error())
				return false
			}
			ui.setMessage(ui.tr("Unpacked extension settings saved.", "Настройка распакованного расширения сохранена."), false)
			ui.loadStatus()
			return false
		})
	}()
}

func (ui *updaterGTK) browseForExtension() {
	title := ui.tr("Select unpacked extension folder", "Выберите папку распакованного расширения")
	accept := ui.tr("Select", "Выбрать")
	cancel := ui.tr("Cancel", "Отмена")
	dialog := gtk.NewFileChooserNative(title, &ui.window.Window, gtk.FileChooserActionSelectFolder, accept, cancel)
	dialog.ConnectResponse(func(response int) {
		if response != int(gtk.ResponseAccept) {
			dialog.Hide()
			return
		}
		file := dialog.File()
		if file == nil || file.Path() == "" {
			ui.setMessage(ui.tr("The selected directory is unavailable.", "Не удалось получить выбранную папку."), true)
			dialog.Hide()
			return
		}
		ui.unpackedPath.SetText(file.Path())
		dialog.Hide()
	})
	dialog.Show()
}

func (ui *updaterGTK) connectEvents() {
	_, events, unsubscribe := ui.controller.events.subscribe(0)
	go func() {
		defer unsubscribe()
		for event := range events {
			var data map[string]any
			if err := json.Unmarshal(event.Data, &data); err != nil {
				glib.IdleAdd(func() bool { ui.appendLog(fmt.Sprintf("Invalid updater event: %v", err)); return false })
				continue
			}
			eventName := event.Name
			glib.IdleAdd(func() bool { ui.handleEvent(eventName, data); return false })
		}
	}()
}

func (ui *updaterGTK) handleEvent(name string, data map[string]any) {
	switch name {
	case "progress":
		message, _ := data["message"].(string)
		if message != "" {
			ui.appendLog(message)
			ui.setMessage(message, false)
			ui.progress.Pulse()
		}
	case "log":
		if message, ok := data["message"].(string); ok {
			ui.appendLog(message)
		}
	case "log_error":
		if message, ok := data["error"].(string); ok {
			ui.appendLog("Could not write log: " + message)
		}
	case "error":
		if message, ok := data["error"].(string); ok {
			ui.setMessage(message, true)
			ui.appendLog(message)
		}
	case "complete":
		ui.busy = false
		ui.setSensitive(true)
		ui.progress.SetFraction(0)
		payload, _ := json.Marshal(data["result"])
		var result uiUpdateResult
		if err := json.Unmarshal(payload, &result); err != nil {
			ui.setMessage(fmt.Sprintf("Invalid updater result: %v", err), true)
			return
		}
		ui.showResult(result)
		exitCode, _ := data["exit_code"].(float64)
		if int(exitCode) == exitPermission {
			ui.cancel.SetVisible(true)
			ui.setMessage(ui.tr("Write permission denied. Administrator approval is required.", "Нет прав на запись. Требуется подтверждение администратора."), true)
		} else if int(exitCode) != exitOK && int(exitCode) != exitNoUpdate {
			ui.setMessage(fmt.Sprintf("%s %d", ui.tr("Update finished with exit code", "Обновление завершилось с кодом"), int(exitCode)), true)
		}
		ui.appendLog(ui.tr("Update complete.", "Обновление завершено."))
	}
}

func (ui *updaterGTK) showResult(result uiUpdateResult) {
	ui.lastResult = result
	ui.updateReady = result.UpdateAvailable
	ui.apply.SetSensitive(result.UpdateAvailable && !ui.busy)
	ui.showReleaseSource(result.ReleaseSource)
	ui.renderRows(result.Components)
	ui.notes.SetText(result.ReleaseNotes)
	ui.notes.SetVisible(result.ReleaseNotes != "")
	if result.Error != "" {
		ui.setMessage(result.Error, true)
		ui.appendLog(result.Error)
	} else if result.UpdateAvailable {
		ui.setMessage(ui.tr("Updates are available.", "Доступны обновления."), false)
	} else {
		ui.setMessage(ui.tr("Installed components are up to date.", "Установленные компоненты актуальны."), false)
	}
	for name, component := range result.Components {
		if component.Error != "" {
			ui.appendLog(name + ": " + component.Error)
		}
	}
}

func (ui *updaterGTK) renderRows(components map[string]ComponentStatus) {
	current := map[string]string{
		"helper":   ui.status.Installed["helper"],
		"xray":     ui.status.Installed["xray"],
		"sing-box": ui.status.Installed["sing-box"],
		"mihomo":   ui.status.Installed["mihomo"],
		"geoip":    ui.status.Installed["geoip"],
		"geosite":  ui.status.Installed["geosite"],
	}
	latest := map[string]string{}
	if ui.lastResult.Latest.Helper != "" {
		latest["helper"] = ui.lastResult.Latest.Helper
	}
	for key, value := range ui.lastResult.Latest.Cores {
		latest[key] = value
	}
	for key, value := range ui.lastResult.Latest.Geo {
		latest[key] = value
	}
	for key, row := range ui.rows {
		state := components[key]
		status := state.Status
		if key == "xray" || key == "sing-box" || key == "mihomo" || key == "geoip" || key == "geosite" {
			if cores := components["cores"]; cores.Status == "permission_denied" || cores.Status == "failed" || cores.Status == "updated" {
				status = cores.Status
				if detail := cores.Details[key]; detail != "" {
					status = detail
				}
				if state.Error == "" {
					state.Error = cores.Error
				}
			}
		}
		row.installed.SetText(firstNonempty(state.Current, current[key], "—"))
		row.available.SetText(firstNonempty(state.Latest, latest[key], "—"))
		row.status.SetText(ui.statusLabel(status))
		for _, class := range []string{"success", "warning", "error", "muted"} {
			row.status.RemoveCSSClass(class)
		}
		switch {
		case state.Error != "" || status == "failed" || status == "permission_denied":
			row.status.AddCSSClass("error")
		case status == "up_to_date" || status == "updated":
			row.status.AddCSSClass("success")
		case status == "update_available":
			row.status.AddCSSClass("warning")
		default:
			row.status.AddCSSClass("muted")
		}
	}
}

func (ui *updaterGTK) statusLabel(status string) string {
	switch status {
	case "up_to_date":
		return ui.tr("Up to date", "Актуально")
	case "update_available":
		return ui.tr("Update available", "Доступно обновление")
	case "updated":
		return ui.tr("Updated", "Обновлено")
	case "permission_denied":
		return ui.tr("Write permission denied", "Нет прав на запись")
	case "failed":
		return ui.tr("Error", "Ошибка")
	case "unknown", "":
		return ui.tr("Not checked", "Не проверено")
	default:
		return status
	}
}

func firstNonempty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (ui *updaterGTK) showReleaseSource(source string) {
	if source == "" {
		ui.releaseSource.SetVisible(false)
		return
	}
	ui.releaseSource.SetVisible(true)
	ui.releaseSource.SetText(ui.tr("Test release source: ", "Тестовый источник релизов: ") + source)
}

func (ui *updaterGTK) setMessage(message string, isError bool) {
	ui.message.SetText(message)
	if isError {
		ui.message.AddCSSClass("error")
	} else {
		ui.message.RemoveCSSClass("error")
	}
}

func (ui *updaterGTK) setSensitive(enabled bool) {
	ui.check.SetSensitive(enabled)
	ui.apply.SetSensitive(enabled && ui.updateReady)
	ui.useUnpacked.SetSensitive(enabled)
	ui.unpackedPath.SetSensitive(enabled && ui.useUnpacked.Active())
	ui.browse.SetSensitive(enabled && ui.useUnpacked.Active())
	ui.savePath.SetSensitive(enabled && ui.useUnpacked.Active())
}

func (ui *updaterGTK) appendLog(message string) {
	if message == "" {
		return
	}
	ui.mu.Lock()
	ui.logLines = append(ui.logLines, fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), message))
	if len(ui.logLines) > 200 {
		ui.logLines = append([]string(nil), ui.logLines[len(ui.logLines)-200:]...)
	}
	text := strings.Join(ui.logLines, "\n")
	ui.mu.Unlock()
	if ui.logView != nil {
		ui.logView.Buffer().SetText(text)
	}
}
