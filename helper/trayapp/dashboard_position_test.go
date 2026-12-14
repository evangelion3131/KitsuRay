package main

import (
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestParseDisplayBoundsUsesRequestedMonitor(t *testing.T) {
	output := `Screen 0: minimum 320 x 200, current 2560 x 1080, maximum 16384 x 16384
DP-1 connected 1280x1024+0+0 (normal)
eDP-1 connected primary 1920x1080+1280+0 (normal)`

	got, err := parseDisplayBounds(output, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := displayBounds{x: 1280, y: 0, width: 1920, height: 1080}
	if got != want {
		t.Fatalf("parseDisplayBounds() = %+v, want %+v", got, want)
	}
}

func TestParseCinnamonTrayPanel(t *testing.T) {
	got, err := parseCinnamonTrayPanel(
		"['panel1:right:5:xapp-status@cinnamon.org:4', 'panel1:right:4:systray@cinnamon.org:3']",
		"['1:0:top']",
		"['1:21', '2:40']",
	)
	if err != nil {
		t.Fatal(err)
	}
	want := trayPanel{edge: "top", height: 21, monitorIndex: 0}
	if got != want {
		t.Fatalf("parseCinnamonTrayPanel() = %+v, want %+v", got, want)
	}
}

func TestPositionTrayPopupBesideTopPanel(t *testing.T) {
	display := displayBounds{x: 0, y: 0, width: 1920, height: 1080}
	panel := trayPanel{edge: "top", height: 21}
	x, y := positionTrayPopup(display, panel, 360, 560)
	if x != 1552 || y != 29 {
		t.Fatalf("positionTrayPopup() = (%d, %d), want (1552, 29)", x, y)
	}
}

func TestPositionTrayPopupClampsToSmallDisplay(t *testing.T) {
	display := displayBounds{x: 100, y: 50, width: 320, height: 200}
	panel := trayPanel{edge: "top", height: 28}
	x, y := positionTrayPopup(display, panel, 360, 560)
	if x != display.x || y != display.y {
		t.Fatalf("positionTrayPopup() = (%d, %d), want display origin (%d, %d)", x, y, display.x, display.y)
	}
}

func TestPanelFromWorkAreaFindsTopRightAndBottomEdges(t *testing.T) {
	display := displayBounds{x: 0, y: 0, width: 1920, height: 1080}
	tests := []struct {
		name     string
		workArea displayBounds
		want     trayPanel
	}{
		{name: "top", workArea: displayBounds{x: 0, y: 26, width: 1920, height: 1054}, want: trayPanel{edge: "top", height: 26}},
		{name: "bottom", workArea: displayBounds{x: 0, y: 0, width: 1920, height: 1040}, want: trayPanel{edge: "bottom", height: 40}},
		{name: "right", workArea: displayBounds{x: 0, y: 0, width: 1880, height: 1080}, want: trayPanel{edge: "right", height: 40}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := panelFromWorkArea(display, test.workArea); got != test.want {
				t.Fatalf("panelFromWorkArea() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestParseBoundsCSV(t *testing.T) {
	got, err := parseBoundsCSV(" 0, 0, 1920, 1080 ")
	if err != nil {
		t.Fatal(err)
	}
	want := displayBounds{width: 1920, height: 1080}
	if got != want {
		t.Fatalf("parseBoundsCSV() = %+v, want %+v", got, want)
	}
}

func TestDashboardURLWithPositionPreservesToken(t *testing.T) {
	got, err := dashboardURLWithPosition("http://127.0.0.1:43210/#t=secret", 1552, 29)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	fragment, err := url.ParseQuery(parsed.Fragment)
	if err != nil {
		t.Fatal(err)
	}
	if fragment.Get("t") != "secret" || fragment.Get("x") != "1552" || fragment.Get("y") != "29" {
		t.Fatalf("dashboard URL fragment = %q, want token and tray coordinates", parsed.Fragment)
	}
}

func TestGTKLaunchPreservesWindowPosition(t *testing.T) {
	want := &windowPosition{X: 1552, Y: 29}
	data, err := json.Marshal(gtkWindowLaunch{Mode: "dashboard", Position: want})
	if err != nil {
		t.Fatal(err)
	}
	var launch gtkWindowLaunch
	if err := json.Unmarshal(data, &launch); err != nil {
		t.Fatal(err)
	}
	if launch.Position == nil || *launch.Position != *want {
		t.Fatalf("GTK launch position = %+v, want %+v", launch.Position, want)
	}
}

func TestDashboardWindowPositionArgsOnCinnamon(t *testing.T) {
	if !strings.Contains(strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP")), "cinnamon") || os.Getenv("DISPLAY") == "" {
		t.Skip("requires an active Cinnamon desktop session")
	}
	args, err := dashboardWindowPositionArgs()
	if err != nil {
		t.Fatal(err)
	}
	if len(args) != 1 || !strings.HasPrefix(args[0], "--window-position=") {
		t.Fatalf("dashboardWindowPositionArgs() = %v, want a window position argument", args)
	}
	t.Logf("Cinnamon tray dashboard placement: %s", args[0])
}
