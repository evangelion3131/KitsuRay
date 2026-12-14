package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const dashboardWindowWidth = 360
const dashboardWindowHeight = 629
const dashboardContentWidth = 357
const dashboardContentHeight = 603

type windowPosition struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type displayBounds struct {
	x      int
	y      int
	width  int
	height int
}

type trayPanel struct {
	edge         string
	height       int
	monitorIndex int
}

var displayGeometryPattern = regexp.MustCompile(`^(\d+)x(\d+)([+-]\d+)([+-]\d+)$`)

func dashboardWindowPositionArgs() ([]string, error) {
	x, y, err := dashboardWindowPlacement()
	if err != nil {
		return nil, err
	}
	return []string{fmt.Sprintf("--window-position=%d,%d", x, y)}, nil
}

func dashboardWindowPlacement() (int, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	switch runtime.GOOS {
	case "linux":
		return linuxDashboardWindowPlacement(ctx)
	case "windows":
		return windowsDashboardWindowPlacement(ctx)
	case "darwin":
		return macDashboardWindowPlacement(ctx)
	default:
		return 0, 0, fmt.Errorf("tray window positioning is unsupported on %s", runtime.GOOS)
	}
}

func linuxDashboardWindowPlacement(ctx context.Context) (int, int, error) {
	displayOutput, err := exec.CommandContext(ctx, "xrandr", "--query").Output()
	if err != nil {
		return 0, 0, fmt.Errorf("read display geometry with xrandr: %w", err)
	}
	display, err := parseDisplayBounds(string(displayOutput), -1)
	if err != nil {
		return 0, 0, err
	}
	panel := trayPanel{edge: "bottom"}
	if strings.Contains(strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP")), "cinnamon") {
		panel, err = readCinnamonTrayPanel(ctx)
		if err != nil {
			return 0, 0, err
		}
		display, err = parseDisplayBounds(string(displayOutput), panel.monitorIndex)
		if err != nil {
			return 0, 0, err
		}
	} else if workAreaPanel, workAreaErr := readX11WorkArea(ctx, display); workAreaErr == nil {
		panel = workAreaPanel
	}
	x, y := positionTrayPopup(display, panel, dashboardWindowWidth, dashboardWindowHeight)
	return x, y, nil
}

func windowsDashboardWindowPlacement(ctx context.Context) (int, int, error) {
	const command = `Add-Type -AssemblyName System.Windows.Forms; $s=[System.Windows.Forms.Screen]::PrimaryScreen; $b=$s.Bounds; $w=$s.WorkingArea; "$($b.X),$($b.Y),$($b.Width),$($b.Height)|$($w.X),$($w.Y),$($w.Width),$($w.Height)"`
	output, err := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", command).Output()
	if err != nil {
		return 0, 0, fmt.Errorf("read Windows display work area: %w", err)
	}
	parts := strings.Split(strings.TrimSpace(string(output)), "|")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("parse Windows display work area %q", strings.TrimSpace(string(output)))
	}
	display, err := parseBoundsCSV(parts[0])
	if err != nil {
		return 0, 0, err
	}
	workArea, err := parseBoundsCSV(parts[1])
	if err != nil {
		return 0, 0, err
	}
	x, y := positionTrayPopup(display, panelFromWorkArea(display, workArea), dashboardWindowWidth, dashboardWindowHeight)
	return x, y, nil
}

func macDashboardWindowPlacement(ctx context.Context) (int, int, error) {
	output, err := exec.CommandContext(ctx, "osascript", "-e", "tell application \"Finder\" to get bounds of window of desktop").Output()
	if err != nil {
		return 0, 0, fmt.Errorf("read macOS display bounds: %w", err)
	}
	display, err := parseBoundsCSV(strings.TrimSpace(string(output)))
	if err != nil {
		return 0, 0, err
	}
	x, y := positionTrayPopup(display, trayPanel{edge: "top", height: 24}, dashboardWindowWidth, dashboardWindowHeight)
	return x, y, nil
}

func parseBoundsCSV(value string) (displayBounds, error) {
	fields := strings.Split(value, ",")
	if len(fields) != 4 {
		return displayBounds{}, fmt.Errorf("invalid display bounds %q", value)
	}
	values := make([]int, len(fields))
	for index, field := range fields {
		parsed, err := strconv.Atoi(strings.TrimSpace(field))
		if err != nil {
			return displayBounds{}, fmt.Errorf("parse display bounds %q: %w", value, err)
		}
		values[index] = parsed
	}
	if values[2] <= 0 || values[3] <= 0 {
		return displayBounds{}, fmt.Errorf("invalid display dimensions in %q", value)
	}
	return displayBounds{x: values[0], y: values[1], width: values[2], height: values[3]}, nil
}

func panelFromWorkArea(display, workArea displayBounds) trayPanel {
	switch {
	case workArea.y > display.y:
		return trayPanel{edge: "top", height: workArea.y - display.y}
	case workArea.x > display.x:
		return trayPanel{edge: "left", height: workArea.x - display.x}
	case workArea.x+workArea.width < display.x+display.width:
		return trayPanel{edge: "right", height: display.x + display.width - workArea.x - workArea.width}
	default:
		return trayPanel{edge: "bottom", height: display.y + display.height - workArea.y - workArea.height}
	}
}

func readX11WorkArea(ctx context.Context, display displayBounds) (trayPanel, error) {
	output, err := exec.CommandContext(ctx, "xprop", "-root", "_NET_WORKAREA").Output()
	if err != nil {
		return trayPanel{}, fmt.Errorf("read X11 work area: %w", err)
	}
	_, value, ok := strings.Cut(string(output), "=")
	if !ok {
		return trayPanel{}, fmt.Errorf("parse X11 work area %q", strings.TrimSpace(string(output)))
	}
	fields := strings.Split(strings.TrimSpace(value), ",")
	if len(fields) < 4 {
		return trayPanel{}, fmt.Errorf("parse X11 work area %q", strings.TrimSpace(string(output)))
	}
	workArea, err := parseBoundsCSV(strings.Join(fields[:4], ","))
	if err != nil {
		return trayPanel{}, err
	}
	return panelFromWorkArea(display, workArea), nil
}

func dashboardURLWithPosition(rawURL string, x, y int) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	fragment, err := url.ParseQuery(parsed.Fragment)
	if err != nil {
		return "", err
	}
	fragment.Set("x", strconv.Itoa(x))
	fragment.Set("y", strconv.Itoa(y))
	parsed.Fragment = fragment.Encode()
	return parsed.String(), nil
}

func readCinnamonTrayPanel(ctx context.Context) (trayPanel, error) {
	applets, err := cinnamonSetting(ctx, "enabled-applets")
	if err != nil {
		return trayPanel{}, err
	}
	panels, err := cinnamonSetting(ctx, "panels-enabled")
	if err != nil {
		return trayPanel{}, err
	}
	heights, err := cinnamonSetting(ctx, "panels-height")
	if err != nil {
		return trayPanel{}, err
	}

	panel, err := parseCinnamonTrayPanel(applets, panels, heights)
	if err != nil {
		return trayPanel{}, err
	}
	return panel, nil
}

func parseCinnamonTrayPanel(applets, panels, heights string) (trayPanel, error) {
	panelID := 0
	for _, applet := range settingStrings(applets) {
		fields := strings.Split(applet, ":")
		if len(fields) < 4 || (fields[3] != "systray@cinnamon.org" && fields[3] != "xapp-status@cinnamon.org") {
			continue
		}
		id, parseErr := strconv.Atoi(strings.TrimPrefix(fields[0], "panel"))
		if parseErr != nil {
			return trayPanel{}, fmt.Errorf("parse Cinnamon tray panel id %q: %w", fields[0], parseErr)
		}
		panelID = id
		break
	}

	for _, configuredPanel := range settingStrings(panels) {
		fields := strings.Split(configuredPanel, ":")
		if len(fields) != 3 {
			continue
		}
		id, parseErr := strconv.Atoi(fields[0])
		if parseErr != nil || id != panelID {
			continue
		}
		monitorIndex, monitorErr := strconv.Atoi(fields[1])
		if monitorErr != nil || monitorIndex < 0 {
			return trayPanel{}, fmt.Errorf("invalid Cinnamon panel monitor %q", fields[1])
		}
		height, heightErr := cinnamonPanelHeight(heights, panelID)
		if heightErr != nil {
			return trayPanel{}, heightErr
		}
		switch fields[2] {
		case "top", "bottom", "left", "right":
			return trayPanel{edge: fields[2], height: height, monitorIndex: monitorIndex}, nil
		default:
			return trayPanel{}, fmt.Errorf("unsupported Cinnamon panel edge %q", fields[2])
		}
	}
	return trayPanel{}, fmt.Errorf("Cinnamon tray panel is not configured")
}

func cinnamonSetting(ctx context.Context, key string) (string, error) {
	output, err := exec.CommandContext(ctx, "gsettings", "get", "org.cinnamon", key).Output()
	if err != nil {
		return "", fmt.Errorf("read Cinnamon setting %s: %w", key, err)
	}
	return string(output), nil
}

func settingStrings(value string) []string {
	value = strings.Trim(strings.TrimSpace(value), "[]")
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		part = strings.Trim(part, "'\"")
		if part != "" {
			result = append(result, part)
		}
	}
	return result
}

func cinnamonPanelHeight(configuredHeights string, panelID int) (int, error) {
	for _, configuredHeight := range settingStrings(configuredHeights) {
		fields := strings.Split(configuredHeight, ":")
		if len(fields) != 2 {
			continue
		}
		id, idErr := strconv.Atoi(fields[0])
		if idErr != nil || id != panelID {
			continue
		}
		height, heightErr := strconv.Atoi(fields[1])
		if heightErr != nil || height < 0 {
			return 0, fmt.Errorf("invalid Cinnamon panel height %q", fields[1])
		}
		return height, nil
	}
	return 0, fmt.Errorf("Cinnamon panel %d has no configured height", panelID)
}

func parseDisplayBounds(output string, monitorIndex int) (displayBounds, error) {
	type monitor struct {
		bounds  displayBounds
		primary bool
	}
	var monitors []monitor
	for _, line := range strings.Split(output, "\n") {
		if !strings.Contains(line, " connected") {
			continue
		}
		for _, field := range strings.Fields(line) {
			match := displayGeometryPattern.FindStringSubmatch(field)
			if match == nil {
				continue
			}
			values := make([]int, 4)
			valid := true
			for index := range values {
				values[index], _ = strconv.Atoi(match[index+1])
				if index < 2 && values[index] <= 0 {
					valid = false
				}
			}
			if valid {
				monitors = append(monitors, monitor{
					bounds:  displayBounds{x: values[2], y: values[3], width: values[0], height: values[1]},
					primary: strings.Contains(line, " primary "),
				})
				break
			}
		}
	}
	if monitorIndex >= 0 && monitorIndex < len(monitors) {
		return monitors[monitorIndex].bounds, nil
	}
	for _, candidate := range monitors {
		if candidate.primary {
			return candidate.bounds, nil
		}
	}
	return displayBounds{}, fmt.Errorf("no active display geometry found in xrandr output")
}

func positionTrayPopup(display displayBounds, panel trayPanel, windowWidth, windowHeight int) (int, int) {
	const gap = 8
	right := display.x + display.width - windowWidth - gap
	bottom := display.y + display.height - windowHeight - gap
	x, y := right, bottom
	switch panel.edge {
	case "top":
		y = display.y + panel.height + gap
	case "bottom":
		y = display.y + display.height - windowHeight - panel.height - gap
	case "left":
		x = display.x + panel.height + gap
	case "right":
		x = display.x + display.width - windowWidth - panel.height - gap
	}
	maxX := display.x + display.width - windowWidth
	maxY := display.y + display.height - windowHeight
	if maxX < display.x {
		maxX = display.x
	}
	if maxY < display.y {
		maxY = display.y
	}
	if x < display.x {
		x = display.x
	} else if x > maxX {
		x = maxX
	}
	if y < display.y {
		y = display.y
	} else if y > maxY {
		y = maxY
	}
	return x, y
}
