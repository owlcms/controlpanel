package owlcms

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"controlpanel/shared"
	"controlpanel/shared/i18n"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// These tests launch a real process in place of Java: a copy of the test program, which TestMain turns into a small
// web server that ends like OWLCMS does, with code 1 after an import and code 0 after a stop.
//
// They take about 15 seconds, so they only run on request, after a change to how OWLCMS is launched, stopped or restarted:
//
//	CONTROLPANEL_RESTART_TESTS=true go test ./owlcms -run FollowedByARestart -v

const (
	restartTestsEnv   = "CONTROLPANEL_RESTART_TESTS"
	fakeOwlcmsEnv     = "CONTROLPANEL_TEST_FAKE_OWLCMS"
	fakeOwlcmsVersion = "69.2.0"
)

func runFakeOwlcms() {
	exitSoon := func(code int) {
		time.AfterFunc(50*time.Millisecond, func() { os.Exit(code) })
	}
	http.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, os.Getpid()) })
	http.HandleFunc("/import", func(http.ResponseWriter, *http.Request) { exitSoon(1) })
	http.HandleFunc(controlPanelStopPath, func(http.ResponseWriter, *http.Request) { exitSoon(0) })
	_ = os.MkdirAll("logs", 0o755)
	_ = os.WriteFile(filepath.Join("logs", "startup.log"), []byte("OWLCMS Ready.\n"), 0o644)
	fmt.Fprintln(os.Stderr, http.ListenAndServe("127.0.0.1:"+os.Getenv("OWLCMS_PORT"), nil))
	os.Exit(3)
}

type fakeInstallation struct {
	t          *testing.T
	java, port string
}

func installFakeOwlcms(t *testing.T) *fakeInstallation {
	t.Helper()
	if os.Getenv(restartTestsEnv) == "" {
		t.Skipf("slow; set %s=true to run it", restartTestsEnv)
	}
	if runtime.GOOS == "windows" {
		t.Skip("a running program cannot be removed from the temporary folder")
	}
	test.NewTempApp(t)
	w := test.NewTempWindow(t, nil)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	listener.Close()

	panelDir := t.TempDir()
	t.Setenv("CONTROLPANEL_INSTALLDIR", panelDir)
	t.Setenv("RUNTIME_DIR", panelDir)
	t.Setenv(fakeOwlcmsEnv, "true")
	home := filepath.Join(panelDir, "java", "jdk-25", "fake.jre")
	writeTestFile(t, filepath.Join(home, "release"), "JAVA_VERSION=\"25.0.1\"\n")
	java := filepath.Join(home, "bin", "java")
	copyProgram(t, java)

	previousReleases, previousVersion := allReleases, currentVersion
	allReleases = []string{fakeOwlcmsVersion} // nothing is read from GitHub
	killedByUs = false
	t.Cleanup(func() {
		allReleases, currentVersion = previousReleases, previousVersion
		killedByUs, currentProcess, activeRuntime = false, nil, nil
	})
	dir := withInstalledVersions(t, fakeOwlcmsVersion)
	writeTestFile(t, filepath.Join(dir, "env.properties"), "OWLCMS_PORT="+port+"\n")
	environment = nil
	w.SetContent(CreateTab(w, nil))
	if GetPort() != port {
		t.Fatalf("the test uses port %s instead of %s", GetPort(), port)
	}
	return &fakeInstallation{t: t, java: java, port: port}
}

func copyProgram(t *testing.T, target string) {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, content, 0o755); err != nil {
		t.Fatal(err)
	}
}

func (f *fakeInstallation) get(path string) (string, error) {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + f.port + path)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return string(body), err
}

func (f *fakeInstallation) launch() {
	f.t.Helper()
	if err := launchOwlcms(fakeOwlcmsVersion, widget.NewButton("", nil), stopButton); err != nil {
		f.t.Fatal(err)
	}
}

// waitUntilRunning returns the process that answers once the control panel shows it as running, or "" if there is no
// process other than previous after a while.
func (f *fakeInstallation) waitUntilRunning(previous string) string {
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		answer, err := f.get("/")
		if err != nil || answer == previous {
			continue
		}
		if pid, err := strconv.Atoi(answer); err == nil && statusLabel.Text == i18n.T("Program.Running", "OWLCMS", pid, f.port) {
			return answer
		}
	}
	return ""
}

func (f *fakeInstallation) stop() {
	f.t.Helper()
	StopRunningProcess(mainWindow)
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if !stopInProgress.Load() && !IsRunning() && shared.CheckPort(f.port) != nil {
			return
		}
	}
	f.t.Fatal("OWLCMS was not stopped")
}

func TestEveryImportIsFollowedByARestart(t *testing.T) {
	f := installFakeOwlcms(t)
	f.launch()
	running := f.waitUntilRunning("")
	if running == "" {
		t.Fatal("OWLCMS was not started")
	}
	for i := 1; i <= 5; i++ {
		_, _ = f.get("/import")
		next := f.waitUntilRunning(running)
		if next == "" {
			t.Fatalf("OWLCMS was not restarted after import %d: %s", i, statusLabel.Text)
		}
		running = next
	}

	f.stop()
	time.Sleep(1500 * time.Millisecond) // longer than the delay before a restart
	if answer, err := f.get("/"); err == nil {
		t.Errorf("OWLCMS was restarted after a stop (PID %s)", answer)
	}
}

// An OWLCMS left running by a previous control panel has no goroutine that waits for its end.
func TestAnImportIsFollowedByARestartAfterStoppingAReattachedOwlcms(t *testing.T) {
	f := installFakeOwlcms(t)
	cmd := exec.Command(f.java, "-jar", "owlcms.jar")
	cmd.Dir = filepath.Join(installDir, fakeOwlcmsVersion)
	cmd.Env = append(os.Environ(), "OWLCMS_PORT="+f.port)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	go func() { _ = cmd.Wait() }()
	for deadline := time.Now().Add(10 * time.Second); shared.CheckPort(f.port) != nil; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the first OWLCMS was not started")
		}
	}

	found, err := FindRunningOwlcms()
	if err != nil || !reconnectOwlcmsRuntime(found) {
		t.Fatalf("not reattached to %v: %v", found, err)
	}
	f.stop()

	f.launch()
	running := f.waitUntilRunning(strconv.Itoa(cmd.Process.Pid))
	if running == "" {
		t.Fatal("OWLCMS was not launched again")
	}
	_, _ = f.get("/import")
	if f.waitUntilRunning(running) == "" {
		t.Fatalf("OWLCMS was not restarted after the import: %s", strings.TrimSpace(statusLabel.Text))
	}
	f.stop()
}
