package main

import (
	"bytes"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDashboardPreferencesUsePrivateAtomicState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "tray-dashboard.json")
	state, err := loadDashboardPreferences(path)
	if err != nil {
		t.Fatal(err)
	}
	if state.ClientID == "" || !state.AutoTest || state.IntervalMinutes != 15 {
		t.Fatalf("new dashboard preferences = %+v", state)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("preferences permissions = %o, want private file", info.Mode().Perm())
	}
	if state.Results == nil {
		t.Fatal("new dashboard preferences have no measurement cache")
	}
}

func TestDashboardAPIIsLoopbackBoundAndRequiresToken(t *testing.T) {
	controller := &dashboardController{
		loopStop: make(chan struct{}),
		actionFn: func(string) error { return nil },
	}
	dashboardURL, _, closeServer, err := serveDashboard(controller)
	if err != nil {
		t.Fatal(err)
	}
	defer closeServer()
	parsed, err := url.Parse(dashboardURL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Hostname() != "127.0.0.1" || parsed.Fragment == "" {
		t.Fatalf("dashboard URL %q does not use a loopback listener and fragment token", dashboardURL)
	}
	page, err := http.Get("http://" + parsed.Host + "/")
	if err != nil {
		t.Fatal(err)
	}
	page.Body.Close()
	if page.StatusCode != http.StatusNotFound {
		t.Fatalf("dashboard root status = %d, want 404 because GTK owns the UI", page.StatusCode)
	}
	api, err := http.Get("http://" + parsed.Host + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	api.Body.Close()
	if api.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated dashboard API status = %d, want 401", api.StatusCode)
	}
	token, err := url.QueryUnescape(strings.TrimPrefix(parsed.Fragment, "t="))
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, "http://"+parsed.Host+"/api/action", bytes.NewBufferString(`{"action":"about"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-KitsuRay-Token", token)
	request.Header.Set("Content-Type", "application/json")
	authorized, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	authorized.Body.Close()
	if authorized.StatusCode != http.StatusOK {
		t.Fatalf("authenticated dashboard API status = %d, want 200", authorized.StatusCode)
	}
}

func TestDashboardIntervalIsBounded(t *testing.T) {
	workerDir := t.TempDir()
	stateDir := t.TempDir()
	controller := &dashboardController{
		dataDir: workerDir, stateDir: stateDir, state: dashboardPreferences{IntervalMinutes: 15},
	}
	invalid := 241
	if err := controller.setPreferences(nil, &invalid); err == nil {
		t.Fatal("interval above the supported maximum was accepted")
	}
	if controller.state.IntervalMinutes != 15 {
		t.Fatalf("invalid interval changed state to %d", controller.state.IntervalMinutes)
	}
	valid := 30
	if err := controller.setPreferences(nil, &valid); err != nil {
		t.Fatalf("set valid interval: %v", err)
	}
	if controller.state.IntervalMinutes != valid {
		t.Fatalf("interval = %d, want %d", controller.state.IntervalMinutes, valid)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "tray-dashboard.json")); err != nil {
		t.Fatalf("dashboard preferences were not saved in the user state directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workerDir, "tray-dashboard.json")); !os.IsNotExist(err) {
		t.Fatalf("dashboard preferences were unexpectedly saved in the worker directory: %v", err)
	}
}

func TestDashboardUsesNativeGTKWidgets(t *testing.T) {
	source, err := os.ReadFile("dashboard_gtk.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	for _, expected := range []string{
		"gtk.NewApplicationWindow",
		"gtk.NewSwitch",
		"gtk.NewDropDownFromStrings",
		"dashboard.window.SetDefaultSize(dashboardContentWidth, dashboardContentHeight)",
		"dashboard.position",
		"metrics.Append(metricRow)",
		"metrics.Append(checkedRow)",
		"button.AddCSSClass(\"suggested-action\")",
		"application.IsRemote()",
		"activateExistingGTKDashboard()",
		"org.gtk.Application.Activate",
		"dashboard.window.Present()",
		"window.SetDefaultSize(470, 350)",
		"label.AddCSSClass(\"badge\")",
		"Update manager",
		"Exit all services",
		"func dashboardCSSForTheme",
	} {
		if !strings.Contains(text, expected) {
			t.Errorf("native GTK dashboard is missing %q", expected)
		}
	}
	if strings.Contains(text, "notify::is-active") {
		t.Fatal("dashboard still closes or reacts when it loses focus")
	}
}

func TestDashboardCSSIncludesReferenceMetricAndActionStyles(t *testing.T) {
	css := dashboardCSSForTheme(uiThemePreference{Name: "macos", Mode: "light"})
	darkCSS := dashboardCSSForTheme(uiThemePreference{Name: "midnight", Mode: "dark"})
	for _, expected := range []string{
		".dashboard-card",
		".metric-card",
		".badge",
		"button.suggested-action",
		"border-radius: 12px",
		"@theme_bg_color",
		"@accent_color",
		"@success_color",
		"@warning_color",
		"@error_color",
		".pill.status-connected",
		".pill.status-disconnected",
		".pill.status-busy",
	} {
		if !strings.Contains(css, expected) {
			t.Errorf("dashboard CSS is missing %q", expected)
		}
	}
	if css != darkCSS {
		t.Fatal("GTK dashboard palette should follow the system theme rather than extension theme colors")
	}
	for _, fixedColor := range []string{"#2ecc8f", "#0c0e12", "#f5f5f7"} {
		if strings.Contains(css, fixedColor) {
			t.Errorf("dashboard CSS still hardcodes color %s", fixedColor)
		}
	}
	if strings.Contains(css, "max-width") || strings.Contains(css, "max-height") {
		t.Fatal("dashboard CSS uses unsupported GTK maximum-size properties")
	}
	if strings.Contains(css, "%!") {
		t.Fatal("dashboard CSS has an unresolved format placeholder")
	}
}

func TestDashboardTrayActivationDoesNotIgnoreOpenWindow(t *testing.T) {
	source, err := os.ReadFile("dashboard.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(source), "lastUIActivity") || strings.Contains(string(source), "lastOpenAttempt") {
		t.Fatal("tray click is still suppressed by activity or launch throttling")
	}
}

func TestLinuxTrayIconAvoidsPartialAlpha(t *testing.T) {
	data, err := os.ReadFile("icon_linux.png")
	if err != nil {
		t.Fatal(err)
	}
	iconImage, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode Linux tray icon: %v", err)
	}
	bounds := iconImage.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, alpha := iconImage.At(x, y).RGBA()
			if alpha != 0 && alpha != 0xffff {
				t.Fatalf("Linux tray icon pixel (%d,%d) has partial alpha %d", x, y, alpha)
			}
			if alpha == 0xffff && (byte(r) != byte(r>>8) || byte(g) != byte(g>>8) || byte(b) != byte(b>>8)) {
				t.Fatalf("Linux tray icon pixel (%d,%d) is not safe for the StatusNotifier converter", x, y)
			}
		}
	}
}
