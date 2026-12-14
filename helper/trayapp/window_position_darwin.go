//go:build darwin && cgo

package main

/*
#cgo pkg-config: gtk4
#cgo LDFLAGS: -framework AppKit
#include <gtk/gtk.h>
void kitsuray_move_window(gpointer window, gint x, gint y);
*/
import "C"

import "unsafe"

func moveDashboardWindow(nativeWindow uintptr, x, y int) {
	C.kitsuray_move_window(C.gpointer(unsafe.Pointer(nativeWindow)), C.gint(x), C.gint(y))
}
