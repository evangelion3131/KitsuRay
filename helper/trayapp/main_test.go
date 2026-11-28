package main

import (
	"strings"
	"testing"
)

func TestTrayMenuHasExactlyThreeItems(t *testing.T) {
	want := []string{"Менеджер обновлений", "О программе", "Выход"}
	if len(trayMenuLabels) != len(want) {
		t.Fatalf("tray menu has %d items, want %d", len(trayMenuLabels), len(want))
	}
	for index, label := range want {
		if trayMenuLabels[index] != label {
			t.Errorf("tray menu item %d = %q, want %q", index, trayMenuLabels[index], label)
		}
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
		"vless-eevee 🦊",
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
