package shared

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckFFmpegVersionOutput(t *testing.T) {
	tests := []struct {
		output string
		ok     bool
	}{
		{"ffmpeg version n9.1-55-g7b14643730-20261219 Copyright (c) 2000-2026 the FFmpeg developers\nbuilt with gcc", true},
		{"ffmpeg version 9.1 Copyright (c) 2000-2026 the FFmpeg developers\r\n", true},
		{"ffmpeg version n9.10.2", true},
		{"ffmpeg version n10.0", true},
		{"ffmpeg version n9.0.1", false},
		{"ffmpeg version 7.1-full_build-www.gyan.dev Copyright (c) 2000-2024", false},
		{"ffmpeg version N-130314-g0fdbea2f63-20261219 Copyright (c) 2000-2026", false},
		{"", false},
	}
	for _, tc := range tests {
		if err := checkFFmpegVersionOutput(tc.output); (err == nil) != tc.ok {
			t.Errorf("checkFFmpegVersionOutput(%q) = %v, want ok=%t", tc.output, err, tc.ok)
		}
	}
}

func TestReplaceDirectory(t *testing.T) {
	write := func(dir, name string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	}

	root := t.TempDir()
	target := filepath.Join(root, "ffmpeg")
	first, second := filepath.Join(root, "first"), filepath.Join(root, "second")

	write(first, "one")
	if err := replaceDirectory(first, target); err != nil {
		t.Fatalf("installing without a previous copy: %v", err)
	}
	write(second, "two")
	if err := replaceDirectory(second, target); err != nil {
		t.Fatalf("replacing a previous copy: %v", err)
	}
	if !exists(filepath.Join(target, "two")) || exists(filepath.Join(target, "one")) || exists(target+".old") {
		t.Fatal("the new copy should fully replace the previous one")
	}

	if err := replaceDirectory(filepath.Join(root, "missing"), target); err == nil {
		t.Fatal("replacing with a missing directory should fail")
	}
	if !exists(filepath.Join(target, "two")) {
		t.Fatal("the previous copy should be restored after a failure")
	}
}
