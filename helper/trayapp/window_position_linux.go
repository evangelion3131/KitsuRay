//go:build linux && cgo

package main

/*
#cgo pkg-config: gtk4 x11 xcb
#include <gtk/gtk.h>
#include <gdk/x11/gdkx.h>
#include <X11/Xlib.h>

static void kitsuray_move_window(gpointer window, gint x, gint y) {
	GdkSurface *surface = gtk_native_get_surface(GTK_NATIVE(window));
	if (!GDK_IS_X11_SURFACE(surface)) {
		return;
	}
	Display *display = gdk_x11_display_get_xdisplay(gdk_surface_get_display(surface));
	XEvent event = {0};
	event.xclient.type = ClientMessage;
	event.xclient.window = gdk_x11_surface_get_xid(surface);
	event.xclient.message_type = XInternAtom(display, "_NET_MOVERESIZE_WINDOW", False);
	event.xclient.format = 32;
	event.xclient.data.l[0] = NorthWestGravity | (1L << 8) | (1L << 9) | (1L << 12);
	event.xclient.data.l[1] = x;
	event.xclient.data.l[2] = y;
	XSendEvent(display, DefaultRootWindow(display), False,
		SubstructureRedirectMask | SubstructureNotifyMask, &event);
	XFlush(display);
}
*/
import "C"

import "unsafe"

func moveDashboardWindow(nativeWindow uintptr, x, y int) {
	C.kitsuray_move_window(C.gpointer(unsafe.Pointer(nativeWindow)), C.gint(x), C.gint(y))
}
