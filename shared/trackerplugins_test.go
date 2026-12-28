package shared

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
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
	names, err := pluginFiles(folder, func(string) bool { return true })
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

func oldPlugins(t *testing.T) string {
	return pluginsFolder(t, map[string]string{
		"README.md":                                    "old",
		"mine/config.js":                               "old",
		"mine/files/photo.png":                         "old",
		"credentials/templates/card.html":              "old",
		"pages/clock.js":                               "old",
		"OBS/core/config.js":                           "old",
		"OBS/core/dropped.js":                          "old",
		"OBS/core/config-override.json5":               "old",
		"OBS/core/private/key.txt":                     "old",
		"OBS/core/templates/Obs.json":                  "old",
		"OBS/core/templates/mine.json":                 "old",
		"OBS/instances/Generic/config-override.json5":  "old",
		"OBS/instances/Generic/files/logo.png":         "old",
		"OBS/instances/ccjr2026/config-override.json5": "old",
	})
}

func newPlugins(t *testing.T) string {
	return pluginsFolder(t, map[string]string{
		"README.md":                                "new",
		"added/config.js":                          "new",
		"pages/clock.js":                           "new",
		"OBS/core/config.js":                       "new",
		"OBS/core/added.js":                        "new",
		"OBS/core/templates/Obs.json":              "new",
		"OBS/core/node_modules/lib/files/index.js": "new",
		"OBS/instances/Generic/files/logo.svg":     "new",
		"OBS/instances/ccjr2027/files/logo.svg":    "new",
	})
}

// what is expected whichever version of OBS is kept
func expectedPlugins(others map[string]string) map[string]string {
	expected := map[string]string{
		"README.md":                                    "new",
		"added/config.js":                              "new",
		"mine/config.js":                               "old",
		"mine/files/photo.png":                         "old",
		"credentials/templates/card.html":              "old",
		"pages/clock.js":                               "old",
		"OBS/core/config-override.json5":               "old",
		"OBS/core/private/key.txt":                     "old",
		"OBS/instances/Generic/config-override.json5":  "old",
		"OBS/instances/Generic/files/logo.png":         "old",
		"OBS/instances/ccjr2026/config-override.json5": "old",
		"OBS/instances/ccjr2027/files/logo.svg":        "new",
		"OBS/core/templates/mine.json":                 "old",
	}
	for name, content := range others {
		expected[name] = content
	}
	return expected
}

func TestCopyTrackerPlugins(t *testing.T) {
	for name, tc := range map[string]struct {
		keepOld  []string
		expected map[string]string
	}{
		"new version kept": {nil, expectedPlugins(map[string]string{
			"OBS/core/config.js":                       "new",
			"OBS/core/added.js":                        "new",
			"OBS/core/templates/Obs.json":              "new",
			"OBS/core/node_modules/lib/files/index.js": "new",
		})},
		"old version kept": {[]string{"OBS"}, expectedPlugins(map[string]string{
			"OBS/core/config.js":          "old",
			"OBS/core/dropped.js":         "old",
			"OBS/core/templates/Obs.json": "old",
		})},
	} {
		t.Run(name, func(t *testing.T) {
			source, dest := oldPlugins(t), newPlugins(t)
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
			if got := contentOf(t, dest); !reflect.DeepEqual(got, tc.expected) {
				t.Fatalf("got  %v\nwant %v", got, tc.expected)
			}
		})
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
