//go:build !linux || wayland

package main

import "fyne.io/fyne/v2"

// applyWindowClass is a no-op outside X11: Wayland sets xdg_toplevel app_id from
// fyne.CurrentApp().UniqueID() in Fyne's GLFW driver, while macOS/Windows use bundle/PE icons.
func applyWindowClass(fyne.Window, string) {}
