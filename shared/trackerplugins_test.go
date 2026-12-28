package shared

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// pluginsFolder creates a plugins folder with the given files.
func pluginsFolder(t *testing.T, files map[string]string) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "plugins")
	for name, content := range files {
		path := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

func contentOf(t *testing.T, folder string) map[string]string {
	t.Helper()
	names, err := filesUnder(folder, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, name := range names {
		content, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.ToSlash(name)] = string(content)
	}
	return files
}

func TestCopyTrackerPlugins(t *testing.T) {
	oldFiles := map[string]string{
		"README.md":                   "old",
		"categories.json":             "old",
		"mine/config.js":              "old",
		"mine/template/photo.png":     "old",
		"pages/clock.js":              "old",
		"OBS/core/config.js":          "old",
		"OBS/core/dropped.js":         "old",
		"OBS/core/templates/Obs.json": "old",
	}
	newFiles := map[string]string{
		"README.md":                                "new",
		"added/config.js":                          "new",
		"pages/clock.js":                           "new",
		"pages/map.js":                             "new",
		"OBS/core/config.js":                       "new",
		"OBS/core/added.js":                        "new",
		"OBS/core/templates/Obs.json":              "new",
		"OBS/core/node_modules/lib/files/index.js": "new",
	}
	// whichever version of OBS is kept
	common := map[string]string{
		"README.md": "new", "categories.json": "old", "added/config.js": "new", "mine/config.js": "old", "mine/template/photo.png": "old",
		"pages/clock.js": "old", "pages/map.js": "new",
	}
	for name, tc := range map[string]struct {
		keepOld []string
		kept    map[string]string
	}{
		"new version kept": {nil, newFiles},
		"old version kept": {[]string{"OBS"}, oldFiles},
	} {
		t.Run(name, func(t *testing.T) {
			source, dest := pluginsFolder(t, oldFiles), pluginsFolder(t, newFiles)
			want := map[string]string{}
			for file, content := range common {
				want[file] = content
			}
			for file, content := range tc.kept {
				if strings.HasPrefix(file, "OBS/") {
					want[file] = content
				}
			}
			var asked []string
			keepOld, err := SelectOldTrackerPlugins(source, dest, func(plugins []string) ([]string, error) {
				asked = plugins
				return tc.keepOld, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(asked, []string{"OBS"}) {
				t.Fatalf("asked about %v", asked)
			}
			if err := CopyTrackerPlugins(source, dest, keepOld); err != nil {
				t.Fatal(err)
			}
			if got := contentOf(t, dest); !reflect.DeepEqual(got, want) {
				t.Fatalf("got  %v\nwant %v", got, want)
			}
		})
	}
}

func TestCopyTrackerInstances(t *testing.T) {
	source := pluginsFolder(t, map[string]string{
		"credentials/vwf1-meet/config-override.json5": "old",
		"credentials/vwf1-meet/files/logo.png":        "old",
		"credentials/.vwf3-meet.tmp/files/logo.png":   "not complete",
		"automedals/default/config-override.json5":    "old",
	})
	dest := pluginsFolder(t, map[string]string{
		"credentials/vwf1-meet/files/logo.svg": "new",
		"credentials/vwf2-meet/files/logo.svg": "new",
	})
	want := map[string]string{
		"credentials/vwf1-meet/config-override.json5": "old",
		"credentials/vwf1-meet/files/logo.png":        "old",
		"credentials/vwf2-meet/files/logo.svg":        "new",
		"automedals/default/config-override.json5":    "old",
	}
	if err := CopyTrackerInstances(source, dest); err != nil {
		t.Fatal(err)
	}
	if got := contentOf(t, dest); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
	if err := CopyTrackerInstances(filepath.Join(t.TempDir(), "none"), dest); err != nil {
		t.Fatal(err)
	}
}

func TestSelectOldTrackerPlugins(t *testing.T) {
	never := func([]string) ([]string, error) {
		t.Fatal("nothing to ask")
		return nil, nil
	}
	same := map[string]string{"a/config.js": "1", "b/config.js": "1"}
	source := pluginsFolder(t, same)
	if _, err := SelectOldTrackerPlugins(source, pluginsFolder(t, same), never); err != nil {
		t.Fatal(err)
	}
	if _, err := SelectOldTrackerPlugins(source, filepath.Join(t.TempDir(), "none"), never); err != nil {
		t.Fatal(err)
	}
	if _, err := SelectOldTrackerPlugins(filepath.Join(t.TempDir(), "none"), source, never); err != nil {
		t.Fatal(err)
	}

	// one plugin differs: only that one is listed
	dest := pluginsFolder(t, map[string]string{"a/config.js": "1", "b/config.js": "2"})
	_, err := SelectOldTrackerPlugins(source, dest, func(plugins []string) ([]string, error) {
		if !reflect.DeepEqual(plugins, []string{"b"}) {
			t.Fatalf("asked about %v", plugins)
		}
		return nil, ErrTrackerPluginsCancelled
	})
	if !errors.Is(err, ErrTrackerPluginsCancelled) {
		t.Fatalf("got %v", err)
	}
}

func TestCopyTrackerPluginsWithLinks(t *testing.T) {
	repository := filepath.Join(pluginsFolder(t, map[string]string{"OBS/config.js": "repository", "OBS/files/a.png": "repository"}), "OBS")
	linked := filepath.Join(t.TempDir(), "plugins")
	if err := os.MkdirAll(linked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(repository, filepath.Join(linked, "OBS")); err != nil {
		t.Skip("links are not available:", err)
	}

	dest := pluginsFolder(t, nil)
	if err := CopyTrackerPlugins(linked, dest, nil); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"OBS/config.js": "repository", "OBS/files/a.png": "repository"}
	if got := contentOf(t, dest); !reflect.DeepEqual(got, want) {
		t.Fatalf("the content of a linked plugin must be copied: %v", got)
	}

	// the repository behind a link is never written to
	source := pluginsFolder(t, map[string]string{"OBS/config.js": "old", "OBS/files/a.png": "old"})
	for _, keepOld := range [][]string{nil, {"OBS"}} {
		if err := CopyTrackerPlugins(source, linked, keepOld); err != nil {
			t.Fatal(err)
		}
		if got := contentOf(t, repository)["files/a.png"]; got != "repository" {
			t.Fatalf("keepOld=%v wrote to the repository", keepOld)
		}
	}
	if got := contentOf(t, filepath.Join(linked, "OBS"))["config.js"]; got != "old" {
		t.Fatalf("the old plugin must replace the link: %q", got)
	}
}

func TestTrackerPluginRows(t *testing.T) {
	test.NewTempApp(t)
	rows, keepOld := trackerPluginRows("70.0.0", "70.1.0", []string{"OBS", "books"})
	if got := keepOld(); got != nil {
		t.Fatalf("the new versions are checked by default, got %v", got)
	}
	// the titles, then name, new and old for each plugin
	cells := rows.Objects[1].(*fyne.Container).Objects
	newCheck, oldCheck := cells[4].(*widget.Check), cells[5].(*widget.Check)
	oldCheck.SetChecked(true)
	if newCheck.Checked || !reflect.DeepEqual(keepOld(), []string{"books"}) {
		t.Fatalf("new=%v keepOld=%v", newCheck.Checked, keepOld())
	}
	oldCheck.SetChecked(false)
	if !newCheck.Checked || keepOld() != nil {
		t.Fatalf("new=%v keepOld=%v", newCheck.Checked, keepOld())
	}
}

func TestConfirmImport(t *testing.T) {
	test.NewTempApp(t)
	for name, plugins := range map[string][]string{"without plugins": nil, "with plugins": {"OBS", "books"}} {
		t.Run(name, func(t *testing.T) {
			w := test.NewTempWindow(t, widget.NewLabel(""))
			w.Resize(fyne.NewSize(1000, 600))
			var choose ChooseTrackerPlugins
			ConfirmImport(w, "warning", "70.0.0", "70.1.0", plugins, func(chosen ChooseTrackerPlugins) { choose = chosen })
			var checks []*widget.Check
			var confirm *widget.Button
			for _, object := range test.LaidOutObjects(w.Canvas().Overlays().Top()) {
				switch object := object.(type) {
				case *widget.Check:
					checks = append(checks, object)
				case *widget.Button:
					if object.Text == "Import" {
						confirm = object
					}
				}
			}
			if len(checks) != 2*len(plugins) || confirm == nil {
				t.Fatalf("%d boxes, button %v", len(checks), confirm)
			}
			var want []string
			if len(plugins) > 0 {
				checks[3].SetChecked(true) // the old version of the second plugin
				want = []string{"books"}
			}
			test.Tap(confirm)
			if choose == nil {
				t.Fatal("the import was not confirmed")
			}
			if got, err := choose(plugins); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v %v, want %v", got, err, want)
			}
		})
	}
}
