package main

import (
	"os"
	"runtime"
)

// displayAvailable reports whether a graphical session can be expected. Only
// Linux can run without one: Windows and macOS always have a desktop.
func displayAvailable() bool {
	return displayAvailableFor(runtime.GOOS, os.Getenv)
}

// displayAvailableFor looks for an X11 or Wayland session in the environment.
// The sockets are not probed: a display that is advertised but unusable is
// caught later, when the window cannot be created.
func displayAvailableFor(goos string, getenv func(string) string) bool {
	if goos != "linux" {
		return true
	}
	return getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != ""
}
