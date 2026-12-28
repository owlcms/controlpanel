package owlcms

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"controlpanel/shared"
	"controlpanel/tracker"
)

const builtinTrackerHelperEnv = "CONTROLPANEL_TEST_BUILTIN_TRACKER"

// withInstalledVersions uses a temporary installation holding these versions; those from 70 on contain a tracker.
func withInstalledVersions(t *testing.T, versions ...string) string {
	t.Helper()
	// the operating system reports working directories without symbolic links
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	previousDir := GetInstallDir()
	SetInstallDir(dir)
	t.Cleanup(func() { SetInstallDir(previousDir) })
	for _, version := range versions {
		writeTestFile(t, filepath.Join(dir, version, "owlcms.jar"), "")
		if version >= "70" {
			writeTestFile(t, filepath.Join(dir, version, "tracker", builtinTrackerScript), "")
		}
	}
	if err := InitEnv(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertBuiltinRuns(t *testing.T, version string, want bool) {
	t.Helper()
	if runs, err := builtinTrackerRunsFor(version); err != nil || runs != want {
		t.Fatalf("built-in tracker of %s: runs=%v err=%v, want %v", version, runs, err, want)
	}
}

func TestBuiltinTrackerSettingIsADefaultThatAVersionCanChange(t *testing.T) {
	withInstalledVersions(t, "69.2.0", "70.0.0", "70.1.0")

	assertBuiltinRuns(t, "69.2.0", false) // contains no tracker
	assertBuiltinRuns(t, "70.0.0", true)

	if err := SaveProperty(builtinTrackerSetting, "false"); err != nil {
		t.Fatal(err)
	}
	if err := SavePropertyForRelease("70.1.0", builtinTrackerSetting, "true"); err != nil {
		t.Fatal(err)
	}
	assertBuiltinRuns(t, "69.2.0", false)
	assertBuiltinRuns(t, "70.0.0", false)
	assertBuiltinRuns(t, "70.1.0", true)

	if err := DeletePropertyForRelease("70.1.0", builtinTrackerSetting); err != nil {
		t.Fatal(err)
	}
	assertBuiltinRuns(t, "70.1.0", false)
}

func TestBuiltinTrackerBoxFollowsTheLatestVersionUntilSaved(t *testing.T) {
	dir := withInstalledVersions(t, "69.2.0")
	if builtinTrackerCheckedByDefault() {
		t.Fatal("the box must not be checked when the latest version is 69")
	}
	writeTestFile(t, filepath.Join(dir, "70.0.0-beta01", "owlcms.jar"), "")
	if !builtinTrackerCheckedByDefault() {
		t.Fatal("the box must be checked when the latest version is 70")
	}
	if err := SaveProperty(builtinTrackerSetting, "false"); err != nil {
		t.Fatal(err)
	}
	if builtinTrackerCheckedByDefault() {
		t.Fatal("the saved value must be shown")
	}
}

func TestBuiltinTrackerConnectionIsAddedToTheExternalOne(t *testing.T) {
	params := &owlcmsLaunchParams{Env: []string{
		"OWLCMS_VIDEODATA=wss://remote.example:443/ws",
		"OWLCMS_VIDEODATAKEY=remote-key",
	}}
	applyBuiltinTracker(params, &builtinTracker{Port: "8096", Key: "new-key"})
	want := "OWLCMS_VIDEODATA=wss://remote.example:443/ws\nOWLCMS_VIDEODATAKEY=remote-key\n" +
		"OWLCMS_TRACKER=ws://localhost:8096/ws\nOWLCMS_TRACKERKEY=new-key"
	if got := strings.Join(params.Env, "\n"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSeparateTrackerRunsBesideTheBuiltinOneOnlyOnAnotherPort(t *testing.T) {
	previousDir := tracker.GetInstallDir()
	dir := t.TempDir()
	tracker.SetInstallDir(dir)
	t.Cleanup(func() { tracker.SetInstallDir(previousDir) })
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))

	params := &owlcmsLaunchParams{Env: []string{"OWLCMS_VIDEODATA=ws://localhost:8096/ws", "OWLCMS_VIDEODATAKEY=old"}}
	if !separateTrackerCanRun(params) {
		t.Fatal("without the built-in tracker, the separate one is launched as before")
	}
	params.BuiltinTracker = &builtinTracker{Port: "8096"}
	if separateTrackerCanRun(params) {
		t.Fatal("no separate tracker is installed")
	}
	if err := os.MkdirAll(filepath.Join(dir, "3.5.1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if separateTrackerCanRun(params) {
		t.Fatal("both trackers would use port 8096")
	}
	skipSeparateTracker(params)
	if len(params.Env) != 0 {
		t.Fatalf("the address of the separate tracker must not be used: %v", params.Env)
	}
	if err := tracker.SavePropertyForRelease("3.5.1", "TRACKER_PORT", "8097"); err != nil {
		t.Fatal(err)
	}
	if !separateTrackerCanRun(params) {
		t.Fatal("the separate tracker has its own port")
	}
}

func TestImportCopiesThePluginsOfTheBuiltinTracker(t *testing.T) {
	dir := withInstalledVersions(t, "69.2.0", "70.0.0", "70.1.0")
	writeTestFile(t, filepath.Join(dir, "70.0.0", "tracker", "plugins", "team", "config.js"), "mine")
	writeTestFile(t, filepath.Join(dir, "70.0.0", "tracker", "instances", "team", "default", "config-override.json5"), "mine")
	writeTestFile(t, filepath.Join(dir, "70.0.0", "tracker", "build", "old.js"), "old")
	for _, version := range []string{"69.2.0", "70.0.0", "70.1.0"} {
		writeTestJar(t, filepath.Join(dir, version, "owlcms.jar"), map[string]string{})
	}

	if _, err := ImportDataAndConfig("70.0.0", "70.1.0", nil); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "70.1.0", "tracker", "plugins", "team", "config.js")); err != nil || string(got) != "mine" {
		t.Fatalf("the user's plugin was not copied: %q %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "70.1.0", "tracker", "instances", "team", "default", "config-override.json5")); err != nil || string(got) != "mine" {
		t.Fatalf("the user's settings were not copied: %q %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "70.1.0", "tracker", "build", "old.js")); !os.IsNotExist(err) {
		t.Fatalf("the program of the old tracker must not be copied: %v", err)
	}

	// cancelling the choice of the plugins leaves the version as it was
	writeTestFile(t, filepath.Join(dir, "70.1.0", "tracker", "plugins", "team", "config.js"), "delivered")
	writeTestFile(t, filepath.Join(dir, "70.0.0", "database", "owlcms.db"), "old")
	cancel := func([]string) ([]string, error) { return nil, shared.ErrTrackerPluginsCancelled }
	if _, err := ImportDataAndConfig("70.0.0", "70.1.0", cancel); !errors.Is(err, shared.ErrTrackerPluginsCancelled) {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "70.1.0", "database")); !os.IsNotExist(err) {
		t.Fatalf("nothing must be copied when the import is cancelled: %v", err)
	}

	if _, err := ImportDataAndConfig("70.0.0", "69.2.0", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "69.2.0", "tracker")); !os.IsNotExist(err) {
		t.Fatalf("a version without a tracker must not get a tracker folder: %v", err)
	}
}

// useTestTracker replaces Node.js by a script that runs TestBuiltinTrackerHelper, on a free port.
func useTestTracker(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	t.Setenv(builtinTrackerHelperEnv, "serve")
	script := filepath.Join(t.TempDir(), "node")
	if err := os.WriteFile(script, []byte(fmt.Sprintf("#!/bin/sh\nexec '%s' '-test.run=^TestBuiltinTrackerHelper$'\n", os.Args[0])), 0o755); err != nil {
		t.Fatal(err)
	}
	previous := builtinTrackerNode
	builtinTrackerNode = func(func(string)) (string, error) { return script, nil }
	t.Cleanup(func() {
		_ = StopBuiltinTracker()
		builtinTrackerNode = previous
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := fmt.Sprint(listener.Addr().(*net.TCPAddr).Port)
	listener.Close()
	if err := SaveProperty(builtinTrackerPortSetting, port); err != nil {
		t.Fatal(err)
	}
	return port
}

func ignoreStatus(string) {}

func TestBuiltinTrackerStartsWithItsKeyAndStops(t *testing.T) {
	withInstalledVersions(t, "70.0.0")
	port := useTestTracker(t)

	first, err := startBuiltinTracker("70.0.0", false, ignoreStatus)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Get("http://localhost:" + port)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if got := response.Header.Get("key"); first.Key == "" || got != first.Key {
		t.Fatalf("the tracker does not have the key given to OWLCMS (key given: %v)", first.Key != "")
	}
	if response.Header.Get("builtin") != "true" {
		t.Fatal("the tracker was not told that it is the built-in one")
	}
	if runningBuiltinTracker() == nil {
		t.Fatal("the running tracker was not recognized")
	}
	if err := StopBuiltinTracker(); err != nil {
		t.Fatal(err)
	}
	if shared.CheckPort(port) == nil {
		t.Fatal("the tracker is still running")
	}
	if err := StopBuiltinTracker(); err != nil {
		t.Fatalf("stopping twice must do nothing: %v", err)
	}
}

func TestBuiltinTrackerLeftBehindIsReplaced(t *testing.T) {
	withInstalledVersions(t, "70.0.0", "70.1.0")
	useTestTracker(t)

	if _, err := startBuiltinTracker("70.0.0", false, ignoreStatus); err != nil {
		t.Fatal(err)
	}
	left := builtinTrackerPID
	// as seen by a control panel that did not start it
	setBuiltinTrackerPID(0)
	if _, err := startBuiltinTracker("70.1.0", false, ignoreStatus); err != nil {
		t.Fatal(err)
	}
	if shared.IsProcessRunning(left) {
		t.Fatal("the tracker left behind is still running")
	}
	setBuiltinTrackerPID(0)
	if err := StopBuiltinTracker(); err != nil {
		t.Fatal(err)
	}
	if runningBuiltinTracker() != nil {
		t.Fatal("a tracker started by another control panel must be stopped with OWLCMS")
	}
}

func TestBuiltinTrackerLeavesOtherProgramsAlone(t *testing.T) {
	withInstalledVersions(t, "70.0.0")
	port := useTestTracker(t)

	other := exec.Command(os.Args[0], "-test.run=^TestBuiltinTrackerHelper$")
	other.Dir = t.TempDir()
	other.Env = shared.UpsertEnv(os.Environ(), "PORT", port)
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Process.Kill(); _ = other.Wait() })
	if !waitForTestPort(port) {
		t.Fatal("the other program did not start")
	}

	params := &owlcmsLaunchParams{}
	startBuiltinTrackerForCommandLine("70.0.0", params, false)
	if params.BuiltinTracker != nil || len(params.Env) != 0 {
		t.Fatalf("OWLCMS must start without its tracker: %v", params.Env)
	}
	if _, err := startBuiltinTracker("70.0.0", false, ignoreStatus); err == nil || !strings.Contains(err.Error(), "already used") {
		t.Fatalf("expected a port conflict: %v", err)
	}
	if err := StopBuiltinTracker(); err != nil {
		t.Fatal(err)
	}
	if shared.CheckPort(port) != nil {
		t.Fatal("the other program was stopped")
	}
}

func TestBuiltinTrackerThatFailsIsReportedAtOnce(t *testing.T) {
	withInstalledVersions(t, "70.0.0")
	useTestTracker(t)
	t.Setenv(builtinTrackerHelperEnv, "fail")
	if _, err := startBuiltinTracker("70.0.0", false, ignoreStatus); err == nil || !strings.Contains(err.Error(), "stopped while starting") {
		t.Fatalf("unexpected result: %v", err)
	}
}

func waitForTestPort(port string) bool {
	for range 100 {
		if shared.CheckPort(port) == nil {
			return true
		}
		if err := exec.Command("sleep", "0.05").Run(); err != nil {
			return false
		}
	}
	return false
}

// TestBuiltinTrackerHelper is the program started in place of the tracker.
func TestBuiltinTrackerHelper(t *testing.T) {
	switch os.Getenv(builtinTrackerHelperEnv) {
	case "serve":
		if os.Getenv("PORT") == "" {
			return
		}
		_ = http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("key", os.Getenv("OWLCMS_UPDATEKEY"))
			w.Header().Set("builtin", os.Getenv("TRACKER_BUILTIN"))
		}))
		os.Exit(1)
	case "fail":
		os.Exit(3)
	}
}
