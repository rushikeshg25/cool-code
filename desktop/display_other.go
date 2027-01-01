//go:build !linux

package main

import "gioui.org/app"

func matchEGLDisplay(app.ViewEvent) {}
