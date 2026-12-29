package owlcms

import (
	"controlpanel/shared/i18n"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"controlpanel/shared"
	"controlpanel/shared/portowner"
	"controlpanel/tracker"

	"fyne.io/fyne/v2"
	"github.com/Masterminds/semver/v3"
)

// OWLCMS 70 and later contain a tracker, in the tracker folder of the installed version. It is started and stopped
// with OWLCMS. It has its own connection to OWLCMS, in addition to the connection to a separate or remote tracker
// (OWLCMS_VIDEODATA), and is unrelated to the versions installed in the Tracker tab.
const (
	builtinTrackerSetting     = "CONTROLPANEL_BUILTIN_TRACKER"
	builtinTrackerPortSetting = "CONTROLPANEL_BUILTIN_TRACKER_PORT"
	builtinTrackerEnv         = "OWLCMS_TRACKER"
	builtinTrackerKeyEnv      = "OWLCMS_TRACKERKEY"
	builtinTrackerDir         = "tracker"
	builtinTrackerScript      = "start-with-ws.js"
	builtinTrackerFirstMajor  = 70
)

// builtinTrackerStartupTimeout is generous for slow computers; a tracker that stops early is reported at once.
const builtinTrackerStartupTimeout = 60 * time.Second

// builtinTracker is the connection given to OWLCMS for the built-in tracker of this launch.
type builtinTracker struct {
	Port string
	Key  string
}

func (b *builtinTracker) url() string {
	return trackerConnectionURL(defaultTrackerConnectionURL, b.Port)
}

var (
	builtinTrackerMu sync.Mutex
	// builtinTrackerPID is the tracker started by this control panel, or 0.
	builtinTrackerPID int
	// builtinTrackerNode finds the Node.js program; replaced in tests.
	builtinTrackerNode = findOrInstallNode
)

// hasBuiltinTracker reports whether the installed version contains a tracker.
func hasBuiltinTracker(version string) bool {
	info, err := os.Stat(filepath.Join(installDir, strings.TrimSpace(version), builtinTrackerDir, builtinTrackerScript))
	return err == nil && !info.IsDir()
}

// builtinTrackerDefault returns the setting used by the versions that do not have their own. The built-in tracker runs
// unless the user said otherwise.
func builtinTrackerDefault() (enabled, saved bool) {
	if environment != nil {
		if value, ok := environment.Get(builtinTrackerSetting); ok && strings.TrimSpace(value) != "" {
			return trackerConnectionEnabled(value), true
		}
	}
	return true, false
}

// builtinTrackerCheckedByDefault is what the default dialog shows: as long as nothing was saved, the box is checked when
// the latest installed version is one that comes with a tracker.
func builtinTrackerCheckedByDefault() bool {
	enabled, saved := builtinTrackerDefault()
	if saved {
		return enabled
	}
	latest, err := semver.NewVersion(findLatestInstalled())
	return err == nil && latest.Major() >= builtinTrackerFirstMajor
}

// builtinTrackerOverride returns the version's own setting, if it has one.
func builtinTrackerOverride(version string) (enabled, overridden bool, err error) {
	props, err := loadReleaseProperties(version)
	if err != nil || props == nil {
		return false, false, err
	}
	value, ok := props.Get(builtinTrackerSetting)
	return trackerConnectionEnabled(value), ok, nil
}

// builtinTrackerRunsFor reports whether launching this version starts its built-in tracker.
func builtinTrackerRunsFor(version string) (bool, error) {
	if !hasBuiltinTracker(version) {
		return false, nil
	}
	if err := InitEnv(); err != nil {
		return false, err
	}
	enabled, overridden, err := builtinTrackerOverride(version)
	if err != nil || overridden {
		return enabled, err
	}
	enabled, _ = builtinTrackerDefault()
	return enabled, nil
}

func builtinTrackerPort() string {
	if environment != nil {
		if value, ok := environment.Get(builtinTrackerPortSetting); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return defaultTrackerConnectionPort
}

// findOrInstallNode returns the Node.js program of the control panel, downloading it when there is none that is recent
// enough.
func findOrInstallNode(status func(string)) (string, error) {
	status(i18n.T("Builtin.CheckingNode"))
	return shared.EnsureNode(nil, func() { status(shared.ExtractStage("Node.js").Text) })
}

// startBuiltinTracker starts the tracker contained in the installed version and waits until it answers. It must not run
// on the UI thread. With detached, the tracker keeps running after this program ends.
func startBuiltinTracker(version string, detached bool, status func(string)) (*builtinTracker, error) {
	port := builtinTrackerPort()
	portNum, err := strconv.Atoi(port)
	if err != nil || portNum < 1 || portNum > 65535 {
		return nil, fmt.Errorf("invalid port %q", port)
	}
	if err := freeBuiltinTrackerPort(portNum); err != nil {
		return nil, err
	}
	node, err := builtinTrackerNode(status)
	if err != nil {
		return nil, err
	}

	status(i18n.T("Builtin.Starting"))
	dir := filepath.Join(installDir, version, builtinTrackerDir)
	logPath := filepath.Join(dir, "logs", "tracker.log")
	if err := shared.EnsureDir0755(filepath.Dir(logPath)); err != nil {
		return nil, fmt.Errorf("create the log directory: %w", err)
	}
	logFile, err := os.Create(logPath)
	if err != nil {
		return nil, fmt.Errorf("open the log: %w", err)
	}
	// a new key at each launch; nobody needs to know it, since OWLCMS receives it from us
	connection := &builtinTracker{Port: port, Key: newControlPanelToken()}
	launcher := shared.GetLauncherVersionSemver()
	env := shared.NormalizeChildProcessEnv(os.Environ())
	env = shared.UpsertEnv(env, "NODE_ENV", "production")
	env = shared.UpsertEnv(env, "PORT", port)
	env = shared.UpsertEnv(env, "OWLCMS_UPDATEKEY", connection.Key)
	env = shared.UpsertEnv(env, "TRACKER_LAUNCHER", launcher)
	// the tracker calls itself OWLCMS Plug-ins, as in the OWLCMS menu
	env = shared.UpsertEnv(env, "TRACKER_BUILTIN", "true")
	env = shared.UpsertEnv(env, "OWLCMS_CONTROLPANEL", launcher)

	cmd := exec.Command(node, builtinTrackerScript)
	shared.ConfigureNoConsoleWindow(cmd)
	shared.ConfigureDetachedDaemonProcess(cmd, detached)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, env, logFile, logFile
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return nil, fmt.Errorf("start Node.js: %w", err)
	}
	pid := cmd.Process.Pid
	setBuiltinTrackerPID(pid)
	log.Printf("Built-in tracker of OWLCMS %s started (PID %d, port %s), log in %s", version, pid, port, logPath)

	done := make(chan struct{})
	go func() {
		err := cmd.Wait()
		logFile.Close()
		clearBuiltinTrackerPID(pid)
		log.Printf("Built-in tracker of OWLCMS %s (PID %d) ended: %v", version, pid, err)
		close(done)
	}()

	deadline := time.After(builtinTrackerStartupTimeout)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return nil, i18n.Error("Builtin.StoppedStarting", logPath)
		case <-deadline:
			if err := StopBuiltinTracker(); err != nil {
				log.Printf("Cannot stop the built-in tracker that did not become ready: %v", err)
			}
			return nil, i18n.Error("Builtin.NoAnswer", port, logPath)
		case <-ticker.C:
			if shared.CheckPort(port) == nil {
				return connection, nil
			}
		}
	}
}

// freeBuiltinTrackerPort stops a built-in tracker left behind by an OWLCMS that is no longer running. Anything else on
// the port is left alone.
func freeBuiltinTrackerPort(port int) error {
	listeners, err := portowner.FindListeners(port)
	if err != nil {
		return err
	}
	if len(listeners) == 0 {
		return nil
	}
	left, err := findBuiltinTracker(port)
	if err != nil {
		return err
	}
	if left == nil {
		return i18n.Error("Builtin.PortUsed", port, describePortUser(listeners[0]))
	}
	if running, err := FindRunningOwlcms(); err != nil {
		return err
	} else if running != nil {
		return i18n.Error("Builtin.PortUsedByOwlcms", port, running.Version)
	}
	log.Printf("Stopping the built-in tracker left on port %d (PID %d)", port, left.PID)
	return stopBuiltinTrackerProcess(*left)
}

// offerToFreeBuiltinTrackerPort asks, as for the port of OWLCMS, whether to stop a tracker that prevents the built-in
// one from starting, then calls next on the UI thread whatever the answer: OWLCMS also starts without its tracker.
// Must be called on the UI thread.
func offerToFreeBuiltinTrackerPort(w fyne.Window, next func()) {
	port := builtinTrackerPort()
	go func() {
		ask := otherTrackerUses(port)
		fyne.Do(func() {
			if !ask {
				next()
				return
			}
			freeOwlcmsPort(port, w, func(freed bool) {
				if freed {
					tracker.ForgetStoppedRuntime(w)
				}
				next()
			})
		})
	}()
}

func otherTrackerUses(port string) bool {
	portNum, err := strconv.Atoi(port)
	if err != nil {
		return false
	}
	target, err := findOwlcmsPortTarget(portNum)
	if err != nil {
		log.Printf("Cannot inspect port %s of the built-in tracker: %v", port, err)
		return false
	}
	return target != nil && canOfferToStopTracker(target.assessment.Listener)
}

// canOfferToStopTracker leaves out the built-in trackers of this instance, which freeBuiltinTrackerPort handles, and a
// tracker started by this control panel, which has its own Stop button.
func canOfferToStopTracker(id portowner.Identity) bool {
	return isTracker(id) && !isBuiltinTracker(id) && id.Parent != int32(os.Getpid())
}

func describePortUser(listener portowner.Listener) string {
	id, err := portowner.Inspect(listener.PID)
	if err != nil {
		return fmt.Sprintf("PID %d", listener.PID)
	}
	return fmt.Sprintf("%s, PID %d", portowner.Classify(id), id.PID)
}

// isBuiltinTracker reports whether id runs in the tracker folder of an OWLCMS version of this instance.
func isBuiltinTracker(id portowner.Identity) bool {
	dir := filepath.Clean(strings.TrimSpace(id.Cwd))
	return strings.EqualFold(filepath.Base(dir), builtinTrackerDir) && versionFromWorkingDir(filepath.Dir(dir)) != ""
}

// findBuiltinTracker returns the built-in tracker of this instance that listens on port, or nil. As for OWLCMS, the
// running programs are examined; nothing is recorded on disk.
func findBuiltinTracker(port int) (*portowner.Identity, error) {
	listeners, err := portowner.FindListeners(port)
	if err != nil {
		return nil, err
	}
	for _, listener := range listeners {
		if id, err := portowner.Inspect(listener.PID); err == nil && isBuiltinTracker(id) {
			return &id, nil
		}
	}
	return nil, nil
}

// runningBuiltinTracker returns the connection of the built-in tracker that is running, or nil. The key is not known.
func runningBuiltinTracker() *builtinTracker {
	port := builtinTrackerPort()
	portNum, err := strconv.Atoi(port)
	if err != nil {
		return nil
	}
	if id, err := findBuiltinTracker(portNum); err != nil || id == nil {
		return nil
	}
	return &builtinTracker{Port: port}
}

// StopBuiltinTracker stops the built-in tracker of this instance, whether or not this control panel started it. It does
// nothing when there is none.
func StopBuiltinTracker() error {
	builtinTrackerMu.Lock()
	pid := builtinTrackerPID
	builtinTrackerMu.Unlock()
	if pid != 0 {
		id, err := portowner.Inspect(int32(pid))
		if err != nil {
			if !shared.IsProcessRunning(pid) {
				return nil
			}
			return err
		}
		return stopBuiltinTrackerProcess(id)
	}
	port, err := strconv.Atoi(builtinTrackerPort())
	if err != nil {
		return nil
	}
	id, err := findBuiltinTracker(port)
	if err != nil || id == nil {
		return err
	}
	return stopBuiltinTrackerProcess(*id)
}

func stopBuiltinTrackerProcess(id portowner.Identity) error {
	return portowner.Stop(id, func() error { return portowner.ValidateAlive(id) }, func(line string) {
		log.Printf("Built-in tracker: %s", line)
	})
}

func setBuiltinTrackerPID(pid int) {
	builtinTrackerMu.Lock()
	defer builtinTrackerMu.Unlock()
	builtinTrackerPID = pid
}

func clearBuiltinTrackerPID(pid int) {
	builtinTrackerMu.Lock()
	defer builtinTrackerMu.Unlock()
	if builtinTrackerPID == pid {
		builtinTrackerPID = 0
	}
}

// applyBuiltinTracker gives OWLCMS the address and key of its built-in tracker.
func applyBuiltinTracker(params *owlcmsLaunchParams, connection *builtinTracker) {
	params.BuiltinTracker = connection
	params.Env = setEnvValue(params.Env, builtinTrackerEnv, connection.url())
	params.Env = setEnvValue(params.Env, builtinTrackerKeyEnv, connection.Key)
}

// separateTrackerCanRun reports whether the latest separate tracker can run as well: both use the same port unless one
// was changed, and then the built-in tracker is enough.
func separateTrackerCanRun(params *owlcmsLaunchParams) bool {
	if params.BuiltinTracker == nil {
		return true
	}
	separate, err := tracker.LatestLocalConnection()
	return err == nil && separate.Port != params.BuiltinTracker.Port
}

// skipSeparateTracker removes the saved address of a separate tracker, which is not used when the latest one would have
// been started.
func skipSeparateTracker(params *owlcmsLaunchParams) {
	log.Printf("The separate tracker is not started: the built-in tracker is running on port %s", params.BuiltinTracker.Port)
	params.SeparateTrackerSkipped = true
	params.Env = removeEnvKey(params.Env, trackerConnectionEnv)
	params.Env = removeEnvKey(params.Env, trackerConnectionKeyEnv)
}

// startBuiltinTrackerForCommandLine starts the built-in tracker for a launch without a window. OWLCMS starts even when
// its tracker cannot.
func startBuiltinTrackerForCommandLine(version string, params *owlcmsLaunchParams, detached bool) {
	runs, err := builtinTrackerRunsFor(version)
	if err == nil && !runs {
		return
	}
	var connection *builtinTracker
	if err == nil {
		connection, err = startBuiltinTracker(version, detached, func(text string) { fmt.Fprintln(os.Stderr, text) })
	}
	if err != nil {
		warning := builtinTrackerWarning(version, err)
		log.Print(warning)
		fmt.Fprintln(os.Stderr, warning)
		return
	}
	applyBuiltinTracker(params, connection)
}

func builtinTrackerWarning(version string, err error) string {
	return i18n.T("Builtin.NotStarted", version, err)
}
