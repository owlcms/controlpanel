package main

import "testing"

func TestDisplayAvailableFor(t *testing.T) {
	tests := []struct {
		name string
		goos string
		env  map[string]string
		want bool
	}{
		{"linux without session", "linux", map[string]string{}, false},
		{"linux with empty values", "linux", map[string]string{"DISPLAY": "", "WAYLAND_DISPLAY": ""}, false},
		{"linux x11", "linux", map[string]string{"DISPLAY": ":0"}, true},
		{"linux wayland", "linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, true},
		{"windows without variables", "windows", map[string]string{}, true},
		{"darwin without variables", "darwin", map[string]string{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := displayAvailableFor(tt.goos, func(key string) string { return tt.env[key] })
			if got != tt.want {
				t.Errorf("displayAvailableFor(%q) = %v, want %v", tt.goos, got, tt.want)
			}
		})
	}
}
