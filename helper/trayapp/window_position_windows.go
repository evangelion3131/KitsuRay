//go:build windows && cgo

package main

/*
#cgo pkg-config: gtk4
#cgo LDFLAGS: -luser32
#include <gtk/gtk.h>
#include <gdk/win32/gdkwin32.h>
#include <windows.h>

static void kitsuray_move_window(gpointer window, gint x, gint y) {
	GdkSurface *surface = gtk_native_get_surface(GTK_NATIVE(window));
	if (!GDK_IS_WIN32_SURFACE(surface)) {
		return;
	}
	HWND handle = gdk_win32_surface_get_handle(GDK_WIN32_SURFACE(surface));
	SetWindowPos(handle, NULL, x, y, 0, 0, SWP_NOSIZE | SWP_NOZORDER | SWP_NOACTIVATE);
}
*/
import "C"

import "unsafe"

func moveDashboardWindow(nativeWindow uintptr, x, y int) {
	C.kitsuray_move_window(C.gpointer(unsafe.Pointer(nativeWindow)), C.gint(x), C.gint(y))
}
