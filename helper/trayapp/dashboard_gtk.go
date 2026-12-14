package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/godbus/dbus/v5"
)

const gtkWindowArgument = "--gtk-window"
const gtkWindowReady = "KITSURAY_GTK_READY"
const dashboardApplicationID = "com.kitsuray.tray-dashboard"
const dashboardApplicationPath = "/com/kitsuray/tray_dashboard"

type gtkWindowLaunch struct {
	Mode     string            `json:"mode"`
	URL      string            `json:"url,omitempty"`
	Language string            `json:"language,omitempty"`
	Theme    uiThemePreference `json:"theme,omitempty"`
	Position *windowPosition   `json:"position,omitempty"`
}

type dashboardGTKState struct {
	Servers         []dashboardServerOption         `json:"servers"`
	SelectedKey     string                          `json:"selectedKey"`
	Enabled         bool                            `json:"enabled"`
	AutoTest        bool                            `json:"autoTest"`
	IntervalMinutes int                             `json:"intervalMinutes"`
	Results         map[string]dashboardMeasurement `json:"results"`
	Test            dashboardTestStatus             `json:"test"`
	Language        string                          `json:"language"`
	Theme           uiThemePreference               `json:"theme"`
	Version         string                          `json:"version"`
	WorkerAvailable bool                            `json:"workerAvailable"`
	WorkerError     string                          `json:"workerError"`
}

type gtkDashboard struct {
	baseURL       string
	token         string
	position      *windowPosition
	app           *gtk.Application
	window        *gtk.ApplicationWindow
	state         dashboardGTKState
	busy          bool
	refreshing    bool
	updating      bool
	serverKeys    []string
	httpClient    *http.Client
	cssProvider   *gtk.CSSProvider
	titleLabel    *gtk.Label
	proxyTitle    *gtk.Label
	serverLabel   *gtk.Label
	measureTitle  *gtk.Label
	pingTitle     *gtk.Label
	speedTitle    *gtk.Label
	checkedTitle  *gtk.Label
	testAllLabel  *gtk.Button
	managerButton *gtk.Button
	aboutButton   *gtk.Button
	logsButton    *gtk.Button
	exitButton    *gtk.Button
	versionLabel  *gtk.Label
	autoTestLabel *gtk.CheckButton
	everyLabel    *gtk.Label
	minutesLabel  *gtk.Label
	notice        *gtk.Label
	status        *gtk.Label
	description   *gtk.Label
	switcher      *gtk.Switch
	servers       *gtk.DropDown
	ping          *gtk.Label
	speed         *gtk.Label
	checked       *gtk.Label
	progress      *gtk.Label
	autoTest      *gtk.CheckButton
	interval      *gtk.SpinButton
	testAll       *gtk.Button
	exit          *gtk.Button
}

func runGTKWindow(input *os.File) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := configureGTKRuntime(); err != nil {
		return err
	}
	var launch gtkWindowLaunch
	if err := json.NewDecoder(input).Decode(&launch); err != nil {
		return fmt.Errorf("read GTK window request: %w", err)
	}

	switch launch.Mode {
	case "dashboard":
		baseURL, token, err := dashboardAPIFromURL(launch.URL)
		if err != nil {
			return err
		}
		return runGTKDashboard(baseURL, token, launch.Position)
	case "about":
		return runGTKAbout(launch.Language, launch.Theme)
	default:
		return fmt.Errorf("unsupported GTK window mode %q", launch.Mode)
	}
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

func launchGTKWindow(launch gtkWindowLaunch) error {
	data, err := json.Marshal(launch)
	if err != nil {
		return fmt.Errorf("encode GTK window request: %w", err)
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve tray executable for GTK window: %w", err)
	}
	command := exec.Command(executable, gtkWindowArgument)
	command.Stdin = bytes.NewReader(data)
	command.Stderr = os.Stderr
	stdout, err := command.StdoutPipe()
	if err != nil {
		return fmt.Errorf("capture GTK window startup: %w", err)
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("start GTK window: %w", err)
	}
	type startupResult struct {
		line string
		err  error
	}
	started := make(chan startupResult, 1)
	go func() {
		line, readErr := bufio.NewReader(stdout).ReadString('\n')
		if readErr != nil {
			started <- startupResult{err: readErr}
			return
		}
		started <- startupResult{line: strings.TrimSpace(line)}
	}()
	select {
	case result := <-started:
		if result.err != nil || result.line != gtkWindowReady {
			_ = command.Process.Kill()
			_ = command.Wait()
			if result.err != nil {
				return fmt.Errorf("GTK window did not start: %w", result.err)
			}
			return fmt.Errorf("GTK window returned invalid startup response %q", result.line)
		}
	case <-time.After(15 * time.Second):
		_ = command.Process.Kill()
		_ = command.Wait()
		return fmt.Errorf("GTK window did not become ready")
	}
	go func() {
		if err := command.Wait(); err != nil {
			setErrorTooltip(fmt.Errorf("GTK window exited with an error: %w", err))
		}
	}()
	return nil
}

func dashboardAPIFromURL(raw string) (string, string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" || parsed.Path != "/" ||
		parsed.User != nil || parsed.RawQuery != "" {
		return "", "", fmt.Errorf("invalid local dashboard address")
	}
	host, port, err := net.SplitHostPort(parsed.Host)
	if err != nil || host != "127.0.0.1" {
		return "", "", fmt.Errorf("dashboard must use a loopback address")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return "", "", fmt.Errorf("invalid dashboard port")
	}
	fragment, err := url.ParseQuery(parsed.Fragment)
	if err != nil {
		return "", "", fmt.Errorf("invalid dashboard launch token")
	}
	token := fragment.Get("t")
	if len(token) != 64 {
		return "", "", fmt.Errorf("invalid dashboard launch token")
	}
	for _, char := range token {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f')) {
			return "", "", fmt.Errorf("invalid dashboard launch token")
		}
	}
	return "http://" + net.JoinHostPort(host, port), token, nil
}

func runGTKDashboard(baseURL, token string, position *windowPosition) error {
	application := gtk.NewApplication(dashboardApplicationID, gio.ApplicationFlagsNone)
	dashboard := &gtkDashboard{
		baseURL:    baseURL,
		token:      token,
		app:        application,
		httpClient: &http.Client{Timeout: 7 * time.Minute},
		position:   position,
	}
	application.ConnectActivate(func() {
		if dashboard.window != nil {
			dashboard.window.Present()
			return
		}
		dashboard.build()
		dashboard.refresh()
		glib.TimeoutAdd(2500, func() bool {
			dashboard.refresh()
			return true
		})
	})
	if err := application.Register(context.Background()); err != nil {
		return fmt.Errorf("register GTK dashboard application: %w", err)
	}
	if application.IsRemote() {
		if err := activateExistingGTKDashboard(); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, gtkWindowReady)
		return nil
	}
	if application.Run([]string{os.Args[0]}) != 0 {
		return fmt.Errorf("GTK dashboard exited unsuccessfully")
	}
	return nil
}

func activateExistingGTKDashboard() error {
	connection, err := dbus.SessionBus()
	if err != nil {
		return fmt.Errorf("connect to GTK dashboard session bus: %w", err)
	}
	defer connection.Close()
	call := connection.Object(dashboardApplicationID, dashboardApplicationPath).
		Call("org.gtk.Application.Activate", 0, map[string]dbus.Variant{})
	if call.Err != nil {
		return fmt.Errorf("activate existing GTK dashboard: %w", call.Err)
	}
	return nil
}

func (dashboard *gtkDashboard) build() {
	dashboard.window = gtk.NewApplicationWindow(dashboard.app)
	dashboard.window.SetTitle("KitsuRay")
	dashboard.window.SetDefaultSize(dashboardContentWidth, dashboardContentHeight)
	dashboard.window.SetResizable(false)

	root := gtk.NewBox(gtk.OrientationVertical, 8)
	root.SetMarginTop(10)
	root.SetMarginBottom(10)
	root.SetMarginStart(10)
	root.SetMarginEnd(10)

	header := gtk.NewBox(gtk.OrientationHorizontal, 10)
	titleBox := gtk.NewBox(gtk.OrientationVertical, 2)
	eyebrow := gtk.NewLabel("KITSURAY")
	eyebrow.AddCSSClass("eyebrow")
	dashboard.titleLabel = gtk.NewLabel("Proxy dashboard")
	dashboard.titleLabel.AddCSSClass("title")
	dashboard.titleLabel.SetHAlign(gtk.AlignStart)
	titleBox.Append(eyebrow)
	titleBox.Append(dashboard.titleLabel)
	dashboard.status = gtk.NewLabel("Checking")
	dashboard.status.AddCSSClass("pill")
	dashboard.status.SetHAlign(gtk.AlignEnd)
	titleBox.SetHExpand(true)
	header.Append(titleBox)
	header.Append(dashboard.status)
	root.Append(header)

	connection := gtk.NewBox(gtk.OrientationVertical, 8)
	connection.AddCSSClass("dashboard-card")
	heading := gtk.NewBox(gtk.OrientationHorizontal, 8)
	textBox := gtk.NewBox(gtk.OrientationVertical, 3)
	dashboard.proxyTitle = gtk.NewLabel("System proxy")
	dashboard.proxyTitle.AddCSSClass("section-title")
	dashboard.proxyTitle.SetHAlign(gtk.AlignStart)
	dashboard.description = gtk.NewLabel("Route system traffic through the selected server.")
	dashboard.description.AddCSSClass("muted")
	dashboard.description.SetHAlign(gtk.AlignStart)
	dashboard.description.SetWrap(true)
	textBox.Append(dashboard.proxyTitle)
	textBox.Append(dashboard.description)
	textBox.SetHExpand(true)
	dashboard.switcher = gtk.NewSwitch()
	dashboard.switcher.SetHAlign(gtk.AlignEnd)
	dashboard.switcher.ConnectStateSet(func(enabled bool) bool {
		if !dashboard.updating {
			dashboard.runAction("/api/proxy", map[string]bool{"enabled": enabled})
		}
		return true
	})
	heading.Append(textBox)
	heading.Append(dashboard.switcher)
	connection.Append(heading)

	dashboard.serverLabel = gtk.NewLabel("Server")
	dashboard.serverLabel.AddCSSClass("muted")
	dashboard.serverLabel.SetHAlign(gtk.AlignStart)
	connection.Append(dashboard.serverLabel)
	dashboard.servers = gtk.NewDropDownFromStrings([]string{"Loading servers…"})
	dashboard.servers.Connect("notify::selected", func() {
		if dashboard.updating {
			return
		}
		selected := dashboard.servers.Selected()
		if int(selected) >= len(dashboard.serverKeys) {
			return
		}
		dashboard.runAction("/api/select", map[string]string{"looseKey": dashboard.serverKeys[selected]})
	})
	connection.Append(dashboard.servers)

	metrics := gtk.NewBox(gtk.OrientationVertical, 8)
	metricRow := gtk.NewBox(gtk.OrientationHorizontal, 8)
	dashboard.ping, dashboard.pingTitle = metric(metricRow, "Ping", "—")
	dashboard.speed, dashboard.speedTitle = metric(metricRow, "Speed", "—")
	checkedRow := gtk.NewBox(gtk.OrientationHorizontal, 8)
	dashboard.checked, dashboard.checkedTitle = metric(checkedRow, "Last checked", "—")
	metrics.Append(metricRow)
	metrics.Append(checkedRow)
	connection.Append(metrics)
	dashboard.notice = gtk.NewLabel("")
	dashboard.notice.AddCSSClass("notice")
	dashboard.notice.SetHAlign(gtk.AlignStart)
	dashboard.notice.SetWrap(true)
	connection.Append(dashboard.notice)
	root.Append(connection)

	measurements := gtk.NewBox(gtk.OrientationVertical, 6)
	measurements.AddCSSClass("dashboard-card")
	dashboard.measureTitle = gtk.NewLabel("Measurements")
	dashboard.measureTitle.AddCSSClass("section-title")
	dashboard.measureTitle.SetHAlign(gtk.AlignStart)
	dashboard.testAll = gtk.NewButtonWithLabel("Test all")
	dashboard.testAllLabel = dashboard.testAll
	dashboard.testAll.ConnectClicked(func() {
		dashboard.runAction("/api/test", map[string]bool{"all": true})
	})
	measureHeader := gtk.NewBox(gtk.OrientationHorizontal, 8)
	dashboard.measureTitle.SetHExpand(true)
	measureHeader.Append(dashboard.measureTitle)
	measureHeader.Append(dashboard.testAll)
	measurements.Append(measureHeader)
	dashboard.progress = gtk.NewLabel("Selected server is checked automatically.")
	dashboard.progress.AddCSSClass("muted")
	dashboard.progress.SetHAlign(gtk.AlignStart)
	dashboard.progress.SetWrap(true)
	measurements.Append(dashboard.progress)
	prefs := gtk.NewBox(gtk.OrientationVertical, 4)
	dashboard.autoTest = gtk.NewCheckButtonWithLabel("Automatic checks")
	dashboard.autoTestLabel = dashboard.autoTest
	dashboard.autoTest.ConnectToggled(func() {
		if !dashboard.updating {
			dashboard.runAction("/api/preferences", map[string]bool{"autoTest": dashboard.autoTest.Active()})
		}
	})
	prefs.Append(dashboard.autoTest)
	intervalRow := gtk.NewBox(gtk.OrientationHorizontal, 6)
	dashboard.interval = gtk.NewSpinButtonWithRange(5, 240, 5)
	dashboard.interval.SetValue(15)
	dashboard.interval.SetSizeRequest(56, 30)
	dashboard.interval.ConnectValueChanged(func() {
		if !dashboard.updating {
			dashboard.runAction("/api/preferences", map[string]int{"intervalMinutes": dashboard.interval.ValueAsInt()})
		}
	})
	dashboard.everyLabel = gtk.NewLabel("Every")
	dashboard.everyLabel.AddCSSClass("muted")
	intervalRow.Append(dashboard.everyLabel)
	intervalRow.Append(dashboard.interval)
	dashboard.minutesLabel = gtk.NewLabel("min")
	dashboard.minutesLabel.AddCSSClass("muted")
	intervalRow.Append(dashboard.minutesLabel)
	prefs.Append(intervalRow)
	measurements.Append(prefs)
	actions := gtk.NewBox(gtk.OrientationHorizontal, 6)
	for _, action := range []struct {
		title string
		name  string
	}{
		{"Update manager", "manager"},
		{"About", "about"},
		{"Logs", "logs"},
	} {
		button := gtk.NewButtonWithLabel(action.title)
		name := action.name
		button.ConnectClicked(func() {
			dashboard.runAction("/api/action", map[string]string{"action": name})
		})
		actions.Append(button)
		switch name {
		case "manager":
			button.AddCSSClass("suggested-action")
			dashboard.managerButton = button
		case "about":
			dashboard.aboutButton = button
		case "logs":
			dashboard.logsButton = button
		}
	}
	measurements.Append(actions)
	root.Append(measurements)

	footer := gtk.NewBox(gtk.OrientationHorizontal, 8)
	dashboard.versionLabel = gtk.NewLabel("KitsuRay")
	dashboard.versionLabel.AddCSSClass("muted")
	dashboard.versionLabel.SetHExpand(true)
	dashboard.versionLabel.SetHAlign(gtk.AlignStart)
	footer.Append(dashboard.versionLabel)
	dashboard.exit = gtk.NewButtonWithLabel("Exit all services")
	dashboard.exitButton = dashboard.exit
	dashboard.exit.AddCSSClass("destructive-action")
	dashboard.exit.ConnectClicked(func() {
		dashboard.runAction("/api/exit", map[string]string{})
	})
	footer.Append(dashboard.exit)
	root.Append(footer)

	dashboard.window.SetChild(root)
	dashboard.installCSS()
	dashboard.window.ConnectCloseRequest(func() bool {
		dashboard.app.Quit()
		return false
	})
	dashboard.window.Present()
	if dashboard.position != nil {
		position := *dashboard.position
		glib.TimeoutAdd(200, func() bool {
			moveDashboardWindow(dashboard.window.Object.Native(), position.X, position.Y)
			return false
		})
	}
	fmt.Fprintln(os.Stdout, gtkWindowReady)
}

func metric(container *gtk.Box, title, initial string) (*gtk.Label, *gtk.Label) {
	box := gtk.NewBox(gtk.OrientationVertical, 3)
	box.SetHExpand(true)
	box.AddCSSClass("metric-card")
	titleLabel := gtk.NewLabel(title)
	titleLabel.AddCSSClass("muted")
	titleLabel.SetHAlign(gtk.AlignStart)
	value := gtk.NewLabel(initial)
	value.AddCSSClass("metric")
	value.SetHAlign(gtk.AlignStart)
	box.Append(titleLabel)
	box.Append(value)
	container.Append(box)
	return value, titleLabel
}

func (dashboard *gtkDashboard) refresh() {
	if dashboard.refreshing || dashboard.busy {
		return
	}
	dashboard.refreshing = true
	go func() {
		var next dashboardGTKState
		err := dashboard.request(http.MethodGet, "/api/state", nil, &next)
		glib.IdleAdd(func() bool {
			dashboard.refreshing = false
			if err != nil {
				dashboard.setNotice(err.Error(), true)
				return false
			}
			dashboard.state = next
			dashboard.render()
			return false
		})
	}()
}

func (dashboard *gtkDashboard) runAction(path string, body any) {
	if dashboard.busy {
		return
	}
	dashboard.busy = true
	dashboard.updateStatusStyle()
	dashboard.setSensitive(false)
	dashboard.setNotice("", false)
	go func() {
		err := dashboard.request(http.MethodPost, path, body, nil)
		glib.IdleAdd(func() bool {
			dashboard.busy = false
			dashboard.setSensitive(true)
			if err != nil {
				dashboard.render()
				dashboard.setNotice(err.Error(), true)
				return false
			}
			if path == "/api/exit" && err == nil {
				dashboard.window.Close()
				return false
			}
			dashboard.refresh()
			return false
		})
	}()
}

func (dashboard *gtkDashboard) request(method, path string, body, result any) error {
	var payload *bytes.Reader
	if body == nil {
		payload = bytes.NewReader(nil)
	} else {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode dashboard request: %w", err)
		}
		payload = bytes.NewReader(encoded)
	}
	ctx, cancel := context.WithTimeout(context.Background(), dashboard.httpClient.Timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, dashboard.baseURL+path, payload)
	if err != nil {
		return fmt.Errorf("create dashboard request: %w", err)
	}
	request.Header.Set("X-KitsuRay-Token", dashboard.token)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := dashboard.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("connect to tray dashboard: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var apiError struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(response.Body).Decode(&apiError)
		if apiError.Error == "" {
			return fmt.Errorf("tray dashboard returned HTTP %d", response.StatusCode)
		}
		return fmt.Errorf("%s", apiError.Error)
	}
	if result != nil {
		if err := json.NewDecoder(response.Body).Decode(result); err != nil {
			return fmt.Errorf("decode tray dashboard response: %w", err)
		}
	}
	return nil
}

func (dashboard *gtkDashboard) render() {
	state := dashboard.state
	ru := state.Language == "ru"
	title := "Proxy dashboard"
	status := "Disconnected"
	description := "Route system traffic through the selected server."
	if ru {
		title = "Панель прокси"
		status = "Отключено"
		description = "Весь трафик системы через выбранный сервер."
	}
	if state.Enabled {
		status = "Connected"
		description = "System traffic is routed through the selected server."
		if ru {
			status = "Подключено"
			description = "Системный трафик проходит через выбранный сервер."
		}
	}
	if dashboard.window != nil {
		dashboard.window.SetTitle(title)
	}
	dashboard.titleLabel.SetText(title)
	if ru {
		dashboard.proxyTitle.SetText("Системный прокси")
		dashboard.serverLabel.SetText("Сервер")
		dashboard.measureTitle.SetText("Проверка соединения")
		dashboard.pingTitle.SetText("Пинг")
		dashboard.speedTitle.SetText("Скорость")
		dashboard.checkedTitle.SetText("Последняя проверка")
		dashboard.testAllLabel.SetLabel("Проверить все")
		dashboard.autoTestLabel.SetLabel("Автопроверка")
		dashboard.everyLabel.SetText("Интервал:")
		dashboard.minutesLabel.SetText("мин")
		dashboard.managerButton.SetLabel("Обновления")
		dashboard.aboutButton.SetLabel("О проекте")
		dashboard.logsButton.SetLabel("Логи")
		dashboard.exitButton.SetLabel("Остановить все службы")
	} else {
		dashboard.proxyTitle.SetText("System proxy")
		dashboard.serverLabel.SetText("Server")
		dashboard.measureTitle.SetText("Measurements")
		dashboard.pingTitle.SetText("Ping")
		dashboard.speedTitle.SetText("Speed")
		dashboard.checkedTitle.SetText("Last checked")
		dashboard.testAllLabel.SetLabel("Test all")
		dashboard.autoTestLabel.SetLabel("Automatic checks")
		dashboard.everyLabel.SetText("Every")
		dashboard.minutesLabel.SetText("min")
		dashboard.managerButton.SetLabel("Update manager")
		dashboard.aboutButton.SetLabel("About")
		dashboard.logsButton.SetLabel("Logs")
		dashboard.exitButton.SetLabel("Exit all services")
	}
	dashboard.status.SetText(status)
	dashboard.updateStatusStyle()
	dashboard.description.SetText(description)
	if state.Version == "" {
		dashboard.versionLabel.SetText("KitsuRay")
	} else {
		dashboard.versionLabel.SetText("KitsuRay · " + state.Version)
	}
	dashboard.updating = true
	dashboard.switcher.SetActive(state.Enabled)
	dashboard.switcher.SetSensitive(!dashboard.busy && (state.Enabled || (len(state.Servers) > 0 && state.WorkerAvailable)))
	dashboard.autoTest.SetActive(state.AutoTest)
	dashboard.interval.SetValue(float64(state.IntervalMinutes))
	dashboard.autoTest.SetSensitive(!dashboard.busy)
	dashboard.interval.SetSensitive(!dashboard.busy)
	dashboard.testAll.SetSensitive(!dashboard.busy && len(state.Servers) > 0 && state.WorkerAvailable)
	dashboard.exit.SetSensitive(!dashboard.busy)

	names := make([]string, len(state.Servers))
	keys := make([]string, len(state.Servers))
	selected := uint(0)
	for index, server := range state.Servers {
		keys[index] = server.LooseKey
		names[index] = server.Name
		measurement := state.Results[server.LooseKey]
		details := make([]string, 0, 2)
		if measurement.PingMS > 0 {
			details = append(details, fmt.Sprintf("%d ms", measurement.PingMS))
		}
		if measurement.SpeedMbps > 0 {
			details = append(details, fmt.Sprintf("%.1f Mbps", measurement.SpeedMbps))
		}
		if len(details) > 0 {
			names[index] += " · " + strings.Join(details, " · ")
		}
		if server.LooseKey == state.SelectedKey {
			selected = uint(index)
		}
	}
	if len(names) == 0 {
		if ru {
			names = []string{"Сначала синхронизируйте серверы из расширения"}
		} else {
			names = []string{"Sync servers from the browser extension first"}
		}
	}
	if !equalStrings(dashboard.serverKeys, keys) || dashboard.servers == nil {
		dashboard.servers.SetModel(gtk.NewStringList(names))
		dashboard.serverKeys = append(dashboard.serverKeys[:0], keys...)
	}
	dashboard.servers.SetSelected(selected)
	dashboard.servers.SetSensitive(!dashboard.busy && len(state.Servers) > 0)
	dashboard.updating = false

	selectedMeasurement := state.Results[state.SelectedKey]
	dashboard.ping.SetText(measurementValue(selectedMeasurement.PingMS, " ms"))
	dashboard.speed.SetText(speedValue(selectedMeasurement.SpeedMbps))
	dashboard.checked.SetText(checkedAt(selectedMeasurement.UpdatedAt, ru))
	if state.Test.Running {
		if ru {
			dashboard.progress.SetText(fmt.Sprintf("Проверено серверов: %d/%d", state.Test.Completed, state.Test.Total))
		} else {
			dashboard.progress.SetText(fmt.Sprintf("%d/%d servers checked", state.Test.Completed, state.Test.Total))
		}
	} else if state.Test.Error != "" {
		dashboard.progress.SetText(state.Test.Error)
	} else if state.Test.Total > 0 && state.Test.Completed >= state.Test.Total {
		if ru {
			dashboard.progress.SetText(fmt.Sprintf("Проверено серверов: %d/%d", state.Test.Completed, state.Test.Total))
		} else {
			dashboard.progress.SetText(fmt.Sprintf("%d/%d servers checked", state.Test.Completed, state.Test.Total))
		}
	} else if ru {
		dashboard.progress.SetText("Автопроверка выбранного сервера.")
	} else {
		dashboard.progress.SetText("Selected server is checked automatically.")
	}
	dashboard.setNotice("", false)
	if state.WorkerError != "" {
		dashboard.setNotice(state.WorkerError, true)
	} else if selectedMeasurement.Error != "" {
		dashboard.setNotice(selectedMeasurement.Error, true)
	} else if state.Test.Error != "" {
		dashboard.setNotice(state.Test.Error, true)
	}
}

func (dashboard *gtkDashboard) updateStatusStyle() {
	for _, class := range []string{"status-connected", "status-disconnected", "status-busy"} {
		dashboard.status.RemoveCSSClass(class)
	}
	switch {
	case dashboard.busy:
		if dashboard.state.Language == "ru" {
			dashboard.status.SetText("Выполняется…")
		} else {
			dashboard.status.SetText("Working…")
		}
		dashboard.status.AddCSSClass("status-busy")
	case dashboard.state.Enabled:
		dashboard.status.AddCSSClass("status-connected")
	default:
		dashboard.status.AddCSSClass("status-disconnected")
	}
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func measurementValue(value int, suffix string) string {
	if value <= 0 {
		return "—"
	}
	return strconv.Itoa(value) + suffix
}

func speedValue(value float64) string {
	if value <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f Mbps", value)
}

func checkedAt(value time.Time, ru bool) string {
	if value.IsZero() {
		return "—"
	}
	if ru {
		return value.Local().Format("02.01.2006 15:04")
	}
	return value.Local().Format("Jan 2, 15:04")
}

func (dashboard *gtkDashboard) setNotice(message string, isError bool) {
	if dashboard.notice == nil {
		return
	}
	dashboard.notice.SetText(message)
	if isError {
		dashboard.notice.AddCSSClass("error")
	} else {
		dashboard.notice.RemoveCSSClass("error")
	}
}

func (dashboard *gtkDashboard) setSensitive(enabled bool) {
	dashboard.switcher.SetSensitive(enabled)
	dashboard.servers.SetSensitive(enabled)
	dashboard.testAll.SetSensitive(enabled)
	dashboard.autoTest.SetSensitive(enabled)
	dashboard.interval.SetSensitive(enabled)
	dashboard.exit.SetSensitive(enabled)
	dashboard.managerButton.SetSensitive(enabled)
	dashboard.aboutButton.SetSensitive(enabled)
	dashboard.logsButton.SetSensitive(enabled)
}

func (dashboard *gtkDashboard) installCSS() {
	if dashboard.cssProvider != nil {
		return
	}
	dashboard.cssProvider = gtk.NewCSSProvider()
	if display := gdk.DisplayGetDefault(); display != nil {
		gtk.StyleContextAddProviderForDisplay(display, dashboard.cssProvider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	}
	dashboard.cssProvider.LoadFromData(dashboardCSSForTheme(uiThemePreference{}))
}

func dashboardCSSForTheme(_ uiThemePreference) string {
	return `
window { background-color: @theme_bg_color; color: @theme_fg_color; font-family: sans-serif; font-size: 12px; }
.eyebrow { color: @accent_color; font-size: 10px; font-weight: 700; letter-spacing: 1.4px; }
.title { color: @theme_fg_color; font-size: 20px; font-weight: 700; }
.section-title { color: @theme_fg_color; font-size: 15px; font-weight: 700; }
.accent { color: @accent_color; font-weight: 700; }
.muted { opacity: .72; }
.pill { color: @theme_fg_color; background-color: @theme_base_color; border: 1px solid alpha(@theme_fg_color, 0.12); border-radius: 999px; padding: 4px 8px; font-weight: 700; }
.pill.status-connected { color: @success_color; border-color: @success_color; }
.pill.status-disconnected { color: @theme_fg_color; background-color: @theme_bg_color; }
.pill.status-busy { color: @warning_color; border-color: @warning_color; }
.dashboard-card { background-color: @theme_base_color; color: @theme_text_color; border: 1px solid alpha(@theme_fg_color, 0.12); border-radius: 12px; padding: 10px; box-shadow: none; }
.badge { background-color: @theme_bg_color; border: 1px solid alpha(@theme_fg_color, 0.12); border-radius: 999px; padding: 6px 8px; font-size: 11px; }
.metric-card { background-color: @theme_bg_color; border-radius: 8px; padding: 6px; }
.metric { color: @theme_fg_color; font-size: 12px; font-weight: 700; }
button { border-radius: 8px; min-height: 28px; padding: 3px 8px; }
button:disabled { opacity: .55; }
button.suggested-action { font-weight: 700; }
button.destructive-action { font-weight: 600; }
switch { min-width: 36px; min-height: 22px; padding: 0; }
switch slider { min-width: 16px; min-height: 16px; }
entry, spinbutton, dropdown { min-width: 0; min-height: 30px; }
spinbutton { min-width: 56px; min-height: 30px; padding: 0; }
spinbutton button { min-width: 16px; min-height: 22px; padding: 0; }
spinbutton entry { min-width: 22px; padding: 0; }
label.notice { color: @theme_fg_color; }
label.error { color: @error_color; }
`
}

func runGTKAbout(language string, theme uiThemePreference) error {
	if language != "ru" {
		language = "en"
	}
	if !validUITheme(theme.Name, theme.Mode) {
		theme = uiThemePreference{Name: "classic", Mode: "dark"}
	}
	application := gtk.NewApplication("com.kitsuray.about", gio.ApplicationFlagsNone)
	application.ConnectActivate(func() {
		window := gtk.NewApplicationWindow(application)
		title := "About KitsuRay"
		taglineText := "Private proxy. Just for your browser."
		descriptionText := "A lightweight VLESS proxy for Chrome, Brave, and Chromium. Connect to your servers in the browser while your other apps continue using their regular connection."
		badges := []string{"Windows · macOS · Linux", "Chrome · Brave · Chromium", "VLESS"}
		downloadLabel := "Download the latest version"
		projectLabel := "Project on GitHub"
		versionLabel := "Helper version: " + appVersion
		if language == "ru" {
			title = "О проекте — KitsuRay"
			taglineText = "Приватный прокси. Только для браузера."
			descriptionText = "Лёгкий VLESS-прокси для Chrome, Brave и Chromium. Подключайтесь к серверам в браузере, пока остальные приложения используют обычное соединение."
			badges = []string{"Windows · macOS · Linux", "Chrome · Brave · Chromium", "VLESS"}
			downloadLabel = "Скачать последнюю версию"
			projectLabel = "Проект на GitHub"
			versionLabel = "Версия helper: " + appVersion
		}
		window.SetTitle(title)
		window.SetDefaultSize(470, 350)
		root := gtk.NewBox(gtk.OrientationVertical, 12)
		root.SetMarginTop(24)
		root.SetMarginBottom(24)
		root.SetMarginStart(24)
		root.SetMarginEnd(24)
		header := gtk.NewBox(gtk.OrientationVertical, 4)
		logo := gtk.NewLabel("KitsuRay")
		logo.AddCSSClass("title")
		logo.SetHAlign(gtk.AlignStart)
		header.Append(logo)
		tagline := gtk.NewLabel(taglineText)
		tagline.AddCSSClass("accent")
		tagline.SetHAlign(gtk.AlignStart)
		header.Append(tagline)
		root.Append(header)
		descriptionCard := gtk.NewBox(gtk.OrientationVertical, 0)
		descriptionCard.AddCSSClass("dashboard-card")
		description := gtk.NewLabel(descriptionText)
		description.SetWrap(true)
		description.SetHAlign(gtk.AlignStart)
		description.AddCSSClass("muted")
		descriptionCard.Append(description)
		root.Append(descriptionCard)
		badgeRow := gtk.NewBox(gtk.OrientationHorizontal, 8)
		for _, badge := range badges {
			label := gtk.NewLabel(badge)
			label.AddCSSClass("badge")
			label.SetHExpand(true)
			label.SetHAlign(gtk.AlignCenter)
			badgeRow.Append(label)
		}
		root.Append(badgeRow)
		version := gtk.NewLabel(versionLabel)
		version.AddCSSClass("muted")
		version.SetHAlign(gtk.AlignStart)
		root.Append(version)
		actions := gtk.NewBox(gtk.OrientationHorizontal, 8)
		for _, link := range []struct {
			label string
			url   string
		}{
			{downloadLabel, "https://github.com/evangelion3131/KitsuRay/releases"},
			{projectLabel, "https://github.com/evangelion3131/KitsuRay"},
		} {
			button := gtk.NewButtonWithLabel(link.label)
			button.SetHExpand(true)
			target := link.url
			button.ConnectClicked(func() {
				if err := openExternalURL(target); err != nil {
					fmt.Fprintln(os.Stderr, err)
				}
			})
			if target == "https://github.com/evangelion3131/KitsuRay/releases" {
				button.AddCSSClass("suggested-action")
			}
			actions.Append(button)
		}
		root.Append(actions)
		window.SetChild(root)
		provider := gtk.NewCSSProvider()
		provider.LoadFromData(dashboardCSSForTheme(theme))
		if display := gdk.DisplayGetDefault(); display != nil {
			gtk.StyleContextAddProviderForDisplay(display, provider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
		}
		window.ConnectCloseRequest(func() bool {
			application.Quit()
			return false
		})
		window.Present()
		fmt.Fprintln(os.Stdout, gtkWindowReady)
	})
	if application.Run([]string{os.Args[0]}) != 0 {
		return fmt.Errorf("GTK About window exited unsuccessfully")
	}
	return nil
}

func openExternalURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return fmt.Errorf("invalid external link")
	}
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", raw)
	case "darwin":
		command = exec.Command("open", raw)
	default:
		command = exec.Command("xdg-open", raw)
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("open external link: %w", err)
	}
	go command.Wait()
	return nil
}
