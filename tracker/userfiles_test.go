package tracker

import (
	"os"
	"path/filepath"
	"testing"
)

func writeUserFile(t *testing.T, elements ...string) {
	t.Helper()
	path := filepath.Join(elements...)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(path), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCopyUserFiles(t *testing.T) {
	const setting = "documents/credentials/config-override.json5"
	for name, folders := range map[string][]string{
		"with plugins":          {"plugins"},
		"version before":        {"local"},
		"settings only":         {"instances"},
		"all":                   {"plugins", "instances", "local"},
		"nothing from the user": {},
	} {
		t.Run(name, func(t *testing.T) {
			source, dest := t.TempDir(), t.TempDir()
			for _, folder := range folders {
				writeUserFile(t, source, folder, setting)
			}
			writeUserFile(t, source, "cache", "flags", "CAN.svg")

			copied, err := copyUserFiles(source, dest, nil)
			if err != nil {
				t.Fatal(err)
			}
			if copied != (len(folders) > 0) {
				t.Fatalf("copied = %v for %v", copied, folders)
			}
			for _, folder := range folders {
				if _, err := os.Stat(filepath.Join(dest, folder, setting)); err != nil {
					t.Fatalf("%s was not copied: %v", folder, err)
				}
			}
			if _, err := os.Stat(filepath.Join(dest, "cache")); !os.IsNotExist(err) {
				t.Fatal("cache must not be copied")
			}
		})
	}
}
