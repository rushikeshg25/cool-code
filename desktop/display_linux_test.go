package main

import (
	"os"
	"testing"
	"unsafe"

	"gioui.org/app"
)

func TestEGLPlatformFollowsNativeView(t *testing.T) {
	x11 := app.X11ViewEvent{Window: 1}
	wayland := app.WaylandViewEvent{Display: unsafe.Pointer(new(byte))}
	for _, tc := range []struct {
		view     app.ViewEvent
		in, want string
	}{
		{x11, "wayland", "x11"},
		{wayland, "x11", "wayland"},
		{wayland, "wayland", "wayland"},
		{x11, "", ""},
		{x11, "surfaceless", "surfaceless"},
		{app.X11ViewEvent{}, "wayland", "wayland"},
	} {
		t.Setenv("EGL_PLATFORM", tc.in)
		matchEGLDisplay(tc.view)
		if got := os.Getenv("EGL_PLATFORM"); got != tc.want {
			t.Errorf("%T with %q: got %q, want %q", tc.view, tc.in, got, tc.want)
		}
	}
}
