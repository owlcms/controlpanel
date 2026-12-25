package shared

import (
	"archive/zip"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCreateZipArchiveLeavesOutGitData(t *testing.T) {
	source := t.TempDir()
	for _, name := range []string{
		"owlcms.jar",
		"tracker/plugins/clone/.git/HEAD",
		"tracker/plugins/clone/.gitignore",
		"tracker/plugins/clone/.gitmodules",
		"tracker/plugins/clone/config.js",
		"tracker/plugins/submodule/.git",
		"tracker/plugins/submodule/config.js",
	} {
		path := filepath.Join(source, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	zipPath := filepath.Join(t.TempDir(), "saved.zip")
	progress := 0.0
	if err := CreateZipArchive(source, zipPath, func(value float64) { progress = value }); err != nil {
		t.Fatal(err)
	}
	if progress != 1 {
		t.Errorf("progress ends at %v", progress)
	}

	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var files []string
	for _, file := range reader.File {
		if !file.FileInfo().IsDir() {
			files = append(files, file.Name)
		}
	}
	want := []string{
		"owlcms.jar",
		"tracker/plugins/clone/.gitignore",
		"tracker/plugins/clone/config.js",
		"tracker/plugins/submodule/config.js",
	}
	if !slices.Equal(files, want) {
		t.Errorf("files = %v, want %v", files, want)
	}
}
