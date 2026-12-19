package shared

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckFFmpegVersionOutput(t *testing.T) {
	tests := []struct {
		output string
		ok     bool
	}{
		{"ffmpeg version n9.1-55-g7b14643730-20261219 Copyright (c) 2000-2026 the FFmpeg developers\nbuilt with gcc", true},
		{"ffmpeg version 9.1 Copyright (c) 2000-2026 the FFmpeg developers\r\n", true},
		{"ffmpeg version 9.1-https://www.martin-riedl.de Copyright (c) 2000-2026 the FFmpeg developers", true},
		{"ffmpeg version 8.0.git-https://www.martin-riedl.de Copyright (c) 2000-2026 the FFmpeg developers", false},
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

func TestGetFFmpegDownloads(t *testing.T) {
	tests := []struct {
		goos, goarch string
		archives     []string
	}{
		{"windows", "amd64", []string{"win64"}},
		{"linux", "amd64", []string{"linux64"}},
		{"linux", "arm64", []string{"linuxarm64"}},
		{"darwin", "arm64", []string{"macos/arm64/1795207104_9.1/ffmpeg.zip", "ffprobe.zip", "ffplay.zip"}},
		{"darwin", "amd64", []string{"macos/amd64/1795212433_9.1/ffmpeg.zip", "ffprobe.zip", "ffplay.zip"}},
	}
	for _, tc := range tests {
		downloads, err := getFFmpegDownloads(tc.goos, tc.goarch)
		if err != nil || len(downloads) != len(tc.archives) {
			t.Errorf("%s/%s: got %v, %v", tc.goos, tc.goarch, downloads, err)
			continue
		}
		for i, download := range downloads {
			if !strings.Contains(download.url, tc.archives[i]) || !strings.Contains(download.url, ffmpegReleaseBranch) {
				t.Errorf("%s/%s: unexpected URL %s", tc.goos, tc.goarch, download.url)
			}
			if tc.goos == "darwin" && (len(download.sha256) != 64 || filepath.Base(download.subdir) != "bin") {
				t.Errorf("%s/%s: incomplete download %+v", tc.goos, tc.goarch, download)
			}
		}
	}
	if _, err := getFFmpegDownloads("linux", "386"); err == nil {
		t.Error("an unsupported platform should be refused")
	}
}

func TestVerifySHA256(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("abc"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := verifySHA256(file, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"); err != nil {
		t.Error(err)
	}
	if err := verifySHA256(file, strings.Repeat("0", 64)); err == nil {
		t.Error("a wrong checksum should be refused")
	}
}
