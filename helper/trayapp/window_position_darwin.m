#include <AppKit/AppKit.h>
#include <gtk/gtk.h>
#include <gdk/macos/gdkmacossurface.h>

void kitsuray_move_window(gpointer window, gint x, gint y) {
	GdkSurface *surface = gtk_native_get_surface(GTK_NATIVE(window));
	if (!GDK_IS_MACOS_SURFACE(surface)) {
		return;
	}
	NSWindow *nativeWindow = gdk_macos_surface_get_native(GDK_MACOS_SURFACE(surface));
	NSScreen *screen = nativeWindow.screen ?: NSScreen.mainScreen;
	[nativeWindow setFrameTopLeftPoint:NSMakePoint(x, NSHeight(screen.frame) - y)];
}
