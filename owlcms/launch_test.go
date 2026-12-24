package owlcms

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"controlpanel/shared"

	"github.com/magiconair/properties"
)

func TestFollowStartupLogCopiesUntilReady(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "startup.log")
	go func() {
		time.Sleep(30 * time.Millisecond)
		os.WriteFile(logPath, []byte("Starting Web Server on port 80\n"), 0o644)
		time.Sleep(30 * time.Millisecond)
		f, _ := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o644)
		f.WriteString("Starting database.\nOWLCMS Ready.\n")
		f.Close()
	}()

	var out bytes.Buffer
	ready, alive := followStartupLog(logPath, func() bool { return true }, &out, 5*time.Second, 10*time.Millisecond)

	if !ready || !alive {
		t.Fatalf("ready=%v alive=%v, want both true", ready, alive)
	}
	want := "Starting Web Server on port 80\nStarting database.\nOWLCMS Ready.\n"
	if out.String() != want {
		t.Fatalf("copied %q, want %q", out.String(), want)
	}
}

func TestFollowStartupLogStopsWhenProcessExits(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "startup.log")
	os.WriteFile(logPath, []byte("Starting Web Server on port 80\n"), 0o644)
	var running atomic.Bool
	running.Store(true)
	go func() {
		time.Sleep(50 * time.Millisecond)
		running.Store(false)
	}()

	var out bytes.Buffer
	ready, alive := followStartupLog(logPath, running.Load, &out, 5*time.Second, 10*time.Millisecond)

	if ready || alive {
		t.Fatalf("ready=%v alive=%v, want both false", ready, alive)
	}
	if out.String() != "Starting Web Server on port 80\n" {
		t.Fatalf("copied %q", out.String())
	}
}

func TestShouldUseOwlcmsDaemonWrapperForDetachedDaemonMode(t *testing.T) {
	t.Setenv("CONTROLPANEL_RUN_AS_DAEMON", "true")
	withOwlcmsGoos(t, "linux")

	if !shouldUseOwlcmsDaemonWrapper() {
		t.Fatalf("expected detached daemon launches to use MainWrapper")
	}
}

func TestShouldUseOwlcmsDaemonWrapperOnlyOnLinux(t *testing.T) {
	t.Setenv("CONTROLPANEL_RUN_AS_DAEMON", "true")
	withOwlcmsGoos(t, "darwin")

	if shouldUseOwlcmsDaemonWrapper() {
		t.Fatalf("MainWrapper detachment relies on setsid and is Linux only")
	}
}

func withOwlcmsGoos(t *testing.T, goos string) {
	t.Helper()
	previousGoos := owlcmsGoos
	owlcmsGoos = func() string { return goos }
	t.Cleanup(func() {
		owlcmsGoos = previousGoos
	})
}

func TestBuildOwlcmsCommandUsesMainWrapperForDaemonMode(t *testing.T) {
	params := &owlcmsLaunchParams{
		JavaPath: "/tmp/java",
		JarPath:  "/tmp/owlcms.jar",
	}

	cmd := buildOwlcmsCommand(params, true)

	want := []string{"/tmp/java", "-cp", "/tmp/owlcms.jar", "app.owlcms.MainWrapper"}
	if len(cmd.Args) != len(want) {
		t.Fatalf("unexpected args length: got %v want %v", cmd.Args, want)
	}
	for i := range want {
		if cmd.Args[i] != want[i] {
			t.Fatalf("unexpected arg %d: got %q want %q (all args: %v)", i, cmd.Args[i], want[i], cmd.Args)
		}
	}
}

func TestBuildOwlcmsCommandUsesJarEntrypointForNormalMode(t *testing.T) {
	params := &owlcmsLaunchParams{
		JavaPath: "/tmp/java",
		JarPath:  "/tmp/owlcms.jar",
	}

	cmd := buildOwlcmsCommand(params, false)

	want := []string{"/tmp/java", "-jar", "owlcms.jar"}
	if len(cmd.Args) != len(want) {
		t.Fatalf("unexpected args length: got %v want %v", cmd.Args, want)
	}
	for i := range want {
		if cmd.Args[i] != want[i] {
			t.Fatalf("unexpected arg %d: got %q want %q (all args: %v)", i, cmd.Args[i], want[i], want)
		}
	}
}

func TestSetEnvValueAppendsWhenMissing(t *testing.T) {
	env := []string{"A=1", "B=2"}
	env = setEnvValue(env, embeddedMQTTEnv, "false")

	if got := env[len(env)-1]; got != embeddedMQTTEnv+"=false" {
		t.Fatalf("expected appended mqtt env, got %q", got)
	}
}

func TestSetEnvValueReplacesExistingValue(t *testing.T) {
	env := []string{"A=1", embeddedMQTTEnv + "=true", "B=2"}
	env = setEnvValue(env, embeddedMQTTEnv, "false")

	var matches int
	for _, entry := range env {
		if entry == embeddedMQTTEnv+"=false" {
			matches++
		}
		if entry == embeddedMQTTEnv+"=true" {
			t.Fatalf("expected existing mqtt env to be replaced, env=%v", env)
		}
	}
	if matches != 1 {
		t.Fatalf("expected exactly one mqtt env entry, got %d in %v", matches, env)
	}
}

func TestRecoveredInteractiveRuntimeIsClosable(t *testing.T) {
	previousProcess := currentProcess
	previousRuntime := activeRuntime
	currentProcess = nil
	activeRuntime = &shared.RuntimeMetadata{Daemon: false}
	t.Cleanup(func() {
		currentProcess = previousProcess
		activeRuntime = previousRuntime
	})

	if !IsLocalProcessRunning() {
		t.Fatal("expected recovered interactive runtime to be closable")
	}
	if IsRecoveredDaemonRunning() {
		t.Fatal("did not expect recovered interactive runtime to be treated as a daemon")
	}
}

func TestRecoveredDaemonRuntimeIsNotClosable(t *testing.T) {
	previousProcess := currentProcess
	previousRuntime := activeRuntime
	currentProcess = nil
	activeRuntime = &shared.RuntimeMetadata{Daemon: true}
	t.Cleanup(func() {
		currentProcess = previousProcess
		activeRuntime = previousRuntime
	})

	if IsLocalProcessRunning() {
		t.Fatal("did not expect recovered daemon runtime to be closable")
	}
	if !IsRecoveredDaemonRunning() {
		t.Fatal("expected recovered daemon runtime to be identified as a daemon")
	}
}

func TestApplyPropertiesToEnvClearsInheritedTrackerConnection(t *testing.T) {
	env := []string{trackerConnectionEnv + "=ws://127.0.0.1:18123/ws"}
	props := properties.NewProperties()
	props.Set(trackerConnectionEnv, "")

	env = applyOwlcmsPropertiesToEnv(env, props)

	for _, entry := range env {
		if strings.HasPrefix(entry, trackerConnectionEnv+"=") {
			t.Fatalf("expected tracker env to be removed, env=%v", env)
		}
	}
	if len(env) != 0 {
		t.Fatalf("expected tracker env slice to be empty after removal, got %v", env)
	}
}

func TestApplyPropertiesToEnvSkipsControlPanelTrackerSettings(t *testing.T) {
	props := properties.NewProperties()
	props.Set(trackerConnectionURLSetting, "wss://tracker.example.com/ws")
	props.Set(trackerConnectionPortSetting, "443")
	props.Set(trackerConnectionDefaultEnabledKey, "false")
	props.Set(checkpointFolderSetting, "/Users/me/checkpoints")
	props.Set(builtinTrackerSetting, "true")
	props.Set(builtinTrackerPortSetting, "8097")

	env := applyOwlcmsPropertiesToEnv(nil, props)
	if len(env) != 0 {
		t.Fatalf("expected control-panel settings to stay out of OWLCMS environment, got %v", env)
	}
}
