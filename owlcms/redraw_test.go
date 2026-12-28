package owlcms

import (
	"testing"

	"controlpanel/shared"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// A language change creates the tab again.
func TestCreateTabAgainKeepsTheRunningDisplay(t *testing.T) {
	test.NewTempApp(t)
	w := test.NewTempWindow(t, nil)
	previousDir, previousRuntime, previousVersion := installDir, activeRuntime, currentVersion
	SetInstallDir(t.TempDir())
	t.Cleanup(func() {
		SetInstallDir(previousDir)
		activeRuntime, currentVersion, shownLaunchParams = previousRuntime, previousVersion, nil
	})
	activeRuntime = &shared.RuntimeMetadata{PID: 4242, Version: "70.0.0", Port: "18080", Token: "secret"}
	currentVersion = "70.0.0"

	w.SetContent(CreateTab(w, nil))
	if urlLink.Visible() {
		t.Error("an OWLCMS that is starting must not have a link yet")
	}

	showOwlcmsRunning("70.0.0", "18080", 4242)
	configureTrackerConnectionUI("70.0.0", &owlcmsLaunchParams{TrackerURL: "ws://localhost:18096/ws"})
	stop, status := stopButton, statusLabel.Text
	stop.SetText("in the previous language")

	tab := CreateTab(w, nil)
	w.SetContent(tab)
	if stopButton != stop {
		t.Error("the launch under way no longer has the stop button")
	}
	if stop.Text != "Stop OWLCMS 70.0.0" || statusLabel.Text != status {
		t.Errorf("got %q and %q", stop.Text, statusLabel.Text)
	}
	for name, object := range map[string]fyne.CanvasObject{
		"stop button": stop, "link": urlLink, "token": tokenCopyButton, "tracker": trackerURLLink, "directory": appDirLink,
	} {
		if !isShownIn(tab, object) {
			t.Errorf("%s is not shown", name)
		}
	}
	if isShownIn(tab, versionContainer) {
		t.Error("the versions are shown while OWLCMS is running")
	}
}

func isShownIn(root, object fyne.CanvasObject) bool {
	if !root.Visible() {
		return false
	}
	if root == object {
		return true
	}
	if parent, ok := root.(*fyne.Container); ok {
		for _, child := range parent.Objects {
			if isShownIn(child, object) {
				return true
			}
		}
	}
	return false
}
