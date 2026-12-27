package shared

import (
	"reflect"
	"testing"
)

func TestShouldProposeUpdate(t *testing.T) {
	cases := []struct {
		installed string
		candidate string
		want      bool
	}{
		{"68.0.2", "68.0.3", true},
		{"68.0.2", "69.0.0-rc01", false},
		{"68.0.2", "69.0.0-alpha00", false},
		{"68.0.0-rc16", "69.0.0-alpha00", false},
		{"68.0.0-beta03", "69.0.0-alpha00", false},
		{"68.0.0-rc16", "68.0.2-rc01", true},
		{"68.0.0-beta03", "68.0.0-rc01", true},
		{"68.0.0-rc16", "68.0.0", true},
		{"69.0.0-alpha00", "69.0.0-alpha01", true},
		{"69.0.0-alpha00", "69.0.0-beta01", true},
		{"69.0.0-alpha00", "69.0.0", true},
		{"68.0.0-SNAPSHOT", "69.0.0-alpha00", false},
		{"firmata-v1.2.0-rc01", "firmata-v1.3.0-alpha01", false},
		{"firmata-v1.2.0-alpha01", "firmata-v1.3.0-alpha01", true},
		{"v3.3.5", "v3.3.6-alpha02", false},
	}
	for _, c := range cases {
		if got := ShouldProposeUpdate(c.installed, c.candidate); got != c.want {
			t.Errorf("ShouldProposeUpdate(%q, %q) = %v, want %v", c.installed, c.candidate, got, c.want)
		}
	}
}

func TestIsAlpha(t *testing.T) {
	for _, v := range []string{"69.0.0-alpha00", "v3.3.6-alpha02", "firmata-v1.3.0-alpha01", "69.0.0-ALPHA01"} {
		if !IsAlpha(v) {
			t.Errorf("IsAlpha(%q) = false, want true", v)
		}
	}
	for _, v := range []string{"69.0.0", "69.0.0-beta01", "69.0.0-rc01", "69.0.0-SNAPSHOT"} {
		if IsAlpha(v) {
			t.Errorf("IsAlpha(%q) = true, want false", v)
		}
	}
}

func TestGetMostRecentUpdate(t *testing.T) {
	releases := []string{"71.0.0-alpha01", "70.0.0-beta01", "70.0.0-alpha02", "69.2.0", "69.1.0"}
	cases := []struct {
		version string
		want    string
	}{
		{"69.1.0", "69.2.0"},
		{"69.2.0-rc01", "70.0.0-beta01"},
		{"70.0.0-beta01", "70.0.0-beta01"},
		{"70.0.0-alpha01", "71.0.0-alpha01"},
	}
	for _, c := range cases {
		if got, err := GetMostRecentUpdate(c.version, releases); err != nil || got != c.want {
			t.Errorf("GetMostRecentUpdate(%q) = %q, %v, want %q", c.version, got, err, c.want)
		}
	}
	if got, err := GetMostRecentUpdate("70.0.0-beta01", []string{"71.0.0-alpha01", "69.2.0"}); err == nil {
		t.Errorf("GetMostRecentUpdate proposed %q to a beta when only an alpha is newer", got)
	}
}

func TestSelectUpdates(t *testing.T) {
	available := []string{"71.0.0-alpha01", "70.0.0-beta01", "70.0.0-alpha01", "69.2.0", "69.1.0"}
	cases := []struct {
		name      string
		installed []string
		want      []string
	}{
		{"older release and older prerelease", []string{"69.1.0", "70.0.0-alpha01"}, []string{"69.2.0", "71.0.0-alpha01"}},
		{"any prerelease keeps prereleases announced", []string{"69.2.0", "69.1.0-rc01"}, []string{"70.0.0-beta01"}},
		{"no prerelease once they are all removed", []string{"69.2.0"}, nil},
		{"only releases installed", []string{"69.1.0"}, []string{"69.2.0"}},
		{"beta is not told about alphas", []string{"69.2.0", "70.0.0-beta01"}, nil},
		{"any alpha keeps alphas announced", []string{"70.0.0-beta01", "69.0.0-alpha01", "69.2.0"}, []string{"71.0.0-alpha01"}},
		{"nothing installed", nil, nil},
	}
	for _, c := range cases {
		if got := SelectUpdates(c.installed, available); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: SelectUpdates(%v) = %v, want %v", c.name, c.installed, got, c.want)
		}
	}
}
