package firmata

import (
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// updateButtonText returns the text of the update button shown on the line of a version, "" if none.
func updateButtonText(version string) string {
	line := container.NewHBox()
	createUpdateButton(version, nil, line)
	for _, padded := range line.Objects {
		for _, object := range padded.(*fyne.Container).Objects {
			if button, ok := object.(*widget.Button); ok {
				return button.Text
			}
		}
	}
	return ""
}

func TestUpdateButtonDependsOnKindOfVersion(t *testing.T) {
	test.NewTempApp(t)
	previousDir, previousReleases := installDir, allReleases
	t.Cleanup(func() { installDir, allReleases = previousDir, previousReleases })
	releases := []string{"70.0.0-beta01", "70.0.0-alpha02", "70.0.0-alpha01", "69.2.0", "69.1.0", "68.0.8"}
	withNewerAlpha := append([]string{"71.0.0-alpha01"}, releases...)

	cases := []struct {
		name      string
		releases  []string
		installed []string
		want      map[string]string
	}{
		{
			name:      "latest stable and older prerelease",
			releases:  releases,
			installed: []string{"70.0.0-alpha01", "69.2.0", "68.0.8"},
			want:      map[string]string{"70.0.0-alpha01": "Update to 70.0.0-beta01", "69.2.0": "", "68.0.8": ""},
		},
		{
			name:      "latest prerelease and older stable",
			releases:  releases,
			installed: []string{"70.0.0-beta01", "70.0.0-alpha01", "69.1.0"},
			want:      map[string]string{"70.0.0-beta01": "", "70.0.0-alpha01": "", "69.1.0": "Update to 69.2.0"},
		},
		{
			name:      "prerelease newer than the published ones",
			releases:  releases,
			installed: []string{"70.0.0-rc01", "69.2.0"},
			want:      map[string]string{"70.0.0-rc01": "", "69.2.0": ""},
		},
		{
			name:      "alpha is only proposed to an alpha",
			releases:  withNewerAlpha,
			installed: []string{"70.0.0-beta01", "70.0.0-alpha02", "69.2.0"},
			want:      map[string]string{"70.0.0-beta01": "", "70.0.0-alpha02": "Update to 71.0.0-alpha01", "69.2.0": ""},
		},
		{
			name:      "newer alpha does not hide the beta proposed to a release candidate",
			releases:  withNewerAlpha,
			installed: []string{"71.0.0-alpha01", "69.2.0-rc01"},
			want:      map[string]string{"71.0.0-alpha01": "", "69.2.0-rc01": "Update to 70.0.0-beta01"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			installDir, allReleases = t.TempDir(), c.releases
			for _, version := range c.installed {
				if err := os.Mkdir(filepath.Join(installDir, version), 0755); err != nil {
					t.Fatal(err)
				}
			}
			for _, version := range c.installed {
				if got := updateButtonText(version); got != c.want[version] {
					t.Errorf("update button for %s = %q, want %q", version, got, c.want[version])
				}
			}
		})
	}
}
