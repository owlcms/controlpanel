package owlcms

import (
	"reflect"
	"testing"
)

func TestSelectPanelUpdates(t *testing.T) {
	cases := []struct {
		name     string
		current  string
		releases []string
		want     []string
	}{
		{"newer release and newer prerelease", "4.0.0-beta01", []string{"4.1.0-beta01", "4.0.0", "3.12.0"}, []string{"4.0.0", "4.1.0-beta01"}},
		{"prerelease older than the newer release", "4.0.0-alpha02", []string{"4.0.0", "4.0.0-beta01"}, []string{"4.0.0"}},
		{"only a newer prerelease", "4.0.0-alpha02", []string{"4.0.0-beta01", "3.12.0"}, []string{"4.0.0-beta01"}},
		{"release user is not proposed a prerelease", "3.12.0", []string{"4.0.0-beta01", "3.12.0"}, nil},
		{"beta user is not proposed an alpha", "v4.0.0-beta01", []string{"4.1.0-alpha01", "4.0.0-beta01"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var releases []panelRelease
			for _, tag := range c.releases {
				releases = append(releases, panelRelease{TagName: tag})
			}
			updates, _, err := selectPanelUpdates(c.current, releases)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, update := range updates {
				got = append(got, update.TagName)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("selectPanelUpdates(%q) = %v, want %v", c.current, got, c.want)
			}
		})
	}
}
