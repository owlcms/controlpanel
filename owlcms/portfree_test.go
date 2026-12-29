package owlcms

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"controlpanel/shared/portowner"
	"controlpanel/tracker"
)

func trackerIn(dir string) portowner.Identity {
	return portowner.Identity{PID: 4321, Parent: 1, Executable: "/usr/local/bin/node", Cmdline: "node start-with-ws.js", Cwd: dir}
}

func TestStoppingIsOfferedForTheOtherTrackersOnly(t *testing.T) {
	dir := withInstalledVersions(t, "70.0.0")
	separate := trackerIn(filepath.Join("/somewhere", "tracker", "4.0.0"))
	startedHere := separate
	startedHere.Parent = int32(os.Getpid())
	other := separate
	other.Cwd = "/somewhere/else"
	for name, test := range map[string]struct {
		id   portowner.Identity
		want bool
	}{
		"separate tracker":                     {separate, true},
		"tracker of another OWLCMS folder":     {trackerIn("/somewhere/owlcms/70.0.0/tracker"), true},
		"built-in tracker of this instance":    {trackerIn(filepath.Join(dir, "70.0.0", builtinTrackerDir)), false},
		"tracker started by this program":      {startedHere, false},
		"a Node.js program that is no tracker": {other, false},
	} {
		if got := canOfferToStopTracker(test.id); got != test.want {
			t.Errorf("%s: got %v, want %v", name, got, test.want)
		}
	}
}

func TestTheDialogShowsTheTrackerAndItsSupervisor(t *testing.T) {
	supervisor := portowner.Identity{PID: 4000, Executable: "/usr/local/bin/controlpanel"}
	text := describeOwlcmsPortTarget(&owlcmsPortTarget{port: 8096, assessment: portowner.Assessment{
		Listener:   trackerIn("/somewhere/tracker/4.0.0"),
		Parent:     &supervisor,
		ParentKind: portowner.ParentSupervisor,
	}})
	for _, want := range []string{"8096", "PID 4321", "PID 4000", portowner.KindTracker} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing in:\n%s", want, text)
		}
	}
	if strings.ContainsAny(text, "{}") {
		t.Errorf("a placeholder is shown:\n%s", text)
	}
}

func TestTheBuiltinTrackerOfTheRunningOwlcmsIsNamed(t *testing.T) {
	dir := withInstalledVersions(t, "70.0.0")
	got := ownTrackerError(trackerIn(filepath.Join(dir, "70.0.0", builtinTrackerDir)), 8096).Error()
	if want := "port 8096 is used by the tracker of OWLCMS 70.0.0, which is running"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTheTrackerTabUsesTheSameDialog(t *testing.T) {
	if tracker.FreePort == nil {
		t.Fatal("the Tracker tab cannot ask before freeing its port")
	}
}
