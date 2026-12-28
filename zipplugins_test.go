package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"controlpanel/owlcms"
	"controlpanel/shared"
	"controlpanel/tracker"
)

// A federation saves an installation as a zip, with an automedals plugin that is not part of the tracker. NY uses it as is;
// Ohio has its own automedals. Both install the zip, then import from the version they had.
func TestZipWithAPluginThatAUserHasModified(t *testing.T) {
	for module, trackerDir := range map[string]string{"owlcms": "tracker", "tracker": ""} {
		// the code of the plugin is in plugins/, and what the user saved for it is in instances/
		fileOf := func(dir, name string) string {
			if name == "config-override.json5" {
				return filepath.Join(dir, trackerDir, "instances", "automedals", "default", name)
			}
			return filepath.Join(dir, trackerDir, "plugins", "automedals", name)
		}
		// a version with these files in the automedals plugin; without files, as released
		makeVersion := func(t *testing.T, dir string, files map[string]string) {
			t.Helper()
			writeScenarioFile(t, filepath.Join(dir, "tracker", "start-with-ws.js"), "")
			jar, err := os.Create(filepath.Join(dir, "owlcms.jar"))
			if err != nil {
				t.Fatal(err)
			}
			defer jar.Close()
			if err := zip.NewWriter(jar).Close(); err != nil {
				t.Fatal(err)
			}
			for name, content := range files {
				writeScenarioFile(t, fileOf(dir, name), content)
			}
		}
		federation := filepath.Join(t.TempDir(), "federation")
		makeVersion(t, federation, map[string]string{"config.js": "USAW 2", "helpers.data.js": "USAW 2", "config-override.json5": "USAW"})
		zipPath := filepath.Join(t.TempDir(), "usaw_70.1.0.zip")
		if err := shared.CreateZipArchive(federation, zipPath, nil); err != nil {
			t.Fatal(err)
		}

		for name, tc := range map[string]struct {
			before         map[string]string
			answer         string
			code, settings string
		}{
			"first installation":  {nil, "", "USAW 2", "USAW"},
			"NY had the last one": {map[string]string{"config.js": "USAW 1", "config-override.json5": "NY"}, "", "USAW 2", "NY"},
			"Ohio has its own":    {map[string]string{"config.js": "Ohio", "config-override.json5": "Ohio"}, "n", "Ohio", "Ohio"},
		} {
			t.Run(module+" "+name, func(t *testing.T) {
				installDir := t.TempDir()
				t.Setenv("CONTROLPANEL_INSTALLDIR", t.TempDir())
				t.Setenv("OWLCMS_INSTALLDIR", installDir)
				t.Setenv("TRACKER_INSTALLDIR", installDir)
				owlcms.SetInstallDir(installDir)
				tracker.SetInstallDir(installDir)
				t.Cleanup(resetInstallDirsForTest)
				if err := owlcms.InitEnv(); err != nil {
					t.Fatal(err)
				}
				importFrom := func(from, to, answer string) string {
					t.Helper()
					var output bytes.Buffer
					readLine := func() (string, bool) { return answer, true }
					cmd := moduleCLICommand{Module: module, Action: "import", FromVersion: from, ToVersion: to}
					if err := executeModuleCommand(cmd, askTrackerPlugins(readLine, &output), &output); err != nil {
						t.Fatalf("%v\n%s", err, output.String())
					}
					return output.String()
				}
				check := func(version string, want map[string]string) {
					t.Helper()
					for name, content := range want {
						if got, err := os.ReadFile(fileOf(filepath.Join(installDir, version), name)); err != nil || string(got) != content {
							t.Errorf("%s %s: got %q %v, want %q", version, name, got, err, content)
						}
					}
				}

				makeVersion(t, filepath.Join(installDir, "70.0.0"), tc.before)
				if err := extractLocalZipArchive(zipPath, filepath.Join(installDir, "70.1.0"), installDir, func(src, dest string) error { return shared.ExtractZip(src, dest) }); err != nil {
					t.Fatal(err)
				}
				output := importFrom("70.0.0", "70.1.0", tc.answer)
				if asked := strings.Contains(output, "automedals: use the new version?"); asked != (tc.before != nil) {
					t.Fatalf("asked = %v\n%s", asked, output)
				}
				want := map[string]string{"config.js": tc.code, "config-override.json5": tc.settings}
				check("70.1.0", want)
				if helpers := fileOf(filepath.Join(installDir, "70.1.0"), "helpers.data.js"); tc.code == "Ohio" {
					if _, err := os.Stat(helpers); !os.IsNotExist(err) {
						t.Errorf("the code of the zip must not be mixed with that of Ohio: %v", err)
					}
				}

				// then the official release, which does not have the plugin: it follows, without a question
				makeVersion(t, filepath.Join(installDir, "70.2.0"), nil)
				if output := importFrom("70.1.0", "70.2.0", ""); strings.Contains(output, "use the new version?") {
					t.Fatalf("nothing to ask\n%s", output)
				}
				check("70.2.0", want)
			})
		}
	}
}

func writeScenarioFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
