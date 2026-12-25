package shared

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHasInstalledVersion(t *testing.T) {
	dir := t.TempDir()
	if HasInstalledVersion(filepath.Join(dir, "absent")) {
		t.Error("an absent directory has no version")
	}
	if err := os.Mkdir(filepath.Join(dir, "runtime"), 0o755); err != nil {
		t.Fatal(err)
	}
	if HasInstalledVersion(dir) {
		t.Error("a directory that is not a version does not count")
	}
	if err := os.Mkdir(filepath.Join(dir, "70.0.0-alpha01+2"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !HasInstalledVersion(dir) {
		t.Error("the installed version was not seen")
	}
}

func TestDescribeRuntimes(t *testing.T) {
	got := Runtimes{Java: true, Node: true}.Describe()
	want := "Java " + MinimumJavaVersion + " and Node.js " + MinimumNodeVersion
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
