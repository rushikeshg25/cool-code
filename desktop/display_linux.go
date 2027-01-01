package main

import (
	"os"

	"gioui.org/app"
)

// Gio can fall back from Wayland to X11. An inherited EGL_PLATFORM for
// the other display type can crash Mesa when it receives the native handle.
// Use the actual view before the first frame, preserving automatic selection.
func matchEGLDisplay(view app.ViewEvent) {
	if !view.Valid() {
		return
	}
	platform := os.Getenv("EGL_PLATFORM")
	switch view.(type) {
	case app.X11ViewEvent:
		if platform == "wayland" {
			os.Setenv("EGL_PLATFORM", "x11")
		}
	case app.WaylandViewEvent:
		if platform == "x11" {
			os.Setenv("EGL_PLATFORM", "wayland")
		}
	}
}
