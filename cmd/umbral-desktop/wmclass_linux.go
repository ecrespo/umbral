//go:build linux && !wayland

package main

/*
#cgo LDFLAGS: -lX11
#include <stdlib.h>
#include <X11/Xlib.h>
#include <X11/Xutil.h>

static void setX11WMClass(unsigned long win, const char *name, const char *cls) {
	Display *dpy = XOpenDisplay(NULL);
	if (dpy == NULL) {
		return;
	}
	XClassHint *hint = XAllocClassHint();
	if (hint != NULL) {
		hint->res_name = (char *)name;
		hint->res_class = (char *)cls;
		XSetClassHint(dpy, (Window)win, hint);
		XFree(hint);
	}
	XFlush(dpy);
	XCloseDisplay(dpy);
}
*/
import "C"

import (
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"
)

// applyWindowClass sets ICCCM WM_CLASS (both instance and class) on X11 windows so desktops
// and docks match the window to io.github.ecrespo.Umbral.desktop (REQ-PKG-004).
func applyWindowClass(w fyne.Window, appID string) {
	nw, ok := w.(driver.NativeWindow)
	if !ok {
		return
	}
	nw.RunNative(func(ctx any) {
		x11Ctx, ok := ctx.(driver.X11WindowContext)
		if !ok || x11Ctx.WindowHandle == 0 {
			return
		}
		cID := C.CString(appID)
		defer C.free(unsafe.Pointer(cID))
		C.setX11WMClass(C.ulong(x11Ctx.WindowHandle), cID, cID)
	})
}
