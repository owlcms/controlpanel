package owlcms

import (
	"controlpanel/shared/i18n"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"controlpanel/owlcms/javacheck"
	"controlpanel/shared"
	"controlpanel/tracker"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"github.com/Masterminds/semver/v3"
	"github.com/magiconair/properties"
)

func configureTailLogLink(version, appDir string) {
	if tailLogLink == nil {
		return
	}

	logPath := filepath.Join(appDir, "logs", "owlcms.log")
	tailLogLink.SetText(i18n.T("Program.TailLogs", "OWLCMS "+version))
	tailLogLink.SetURL(nil)
	tailLogLink.OnTapped = func() {
		if err := shared.TailLogFile(logPath); err != nil {
			log.Printf("Failed to tail owlcms logs: %v", err)
			if statusLabel != nil {
				statusLabel.SetText(i18n.T("Program.TailLogsFailed", err))
			}
		}
	}

	tailLogLink.Show()
}

var (
	controlPanelDir = shared.GetControlPanelInstallDir()
	lockFilePath    = filepath.Join(controlPanelDir, "java.lock")
	pidFilePath     = filepath.Join(controlPanelDir, "java.pid")
	javaPID         int
	currentProcess  *exec.Cmd
	currentVersion  string
	activeRuntime   *shared.RuntimeMetadata
)

func refreshRuntimePaths() {
	controlPanelDir = shared.GetControlPanelInstallDir()
	lockFilePath = filepath.Join(controlPanelDir, "java.lock")
	pidFilePath = filepath.Join(controlPanelDir, "java.pid")
}

func runtimeMetadataPath() string {
	return filepath.Join(controlPanelDir, "owlcms-run.json")
}

// RuntimeMetadataPath returns the path to the OWLCMS runtime metadata file.
func RuntimeMetadataPath() string {
	return runtimeMetadataPath()
}

// PIDFilePath returns the path to the OWLCMS child process PID file.
func PIDFilePath() string {
	return pidFilePath
}

func clearRuntimeState() {
	activeRuntime = nil
	// older control panels wrote this file; it is no longer used
	if err := shared.ClearRuntimeMetadata(runtimeMetadataPath()); err != nil {
		log.Printf("Failed to remove legacy OWLCMS runtime metadata: %v", err)
	}
}

func restoreOwlcmsStoppedUI(stopBtn, launchButton *widget.Button, message string) {
	currentProcess = nil
	killedByUs = false
	stopInProgress.Store(false)
	clearRuntimeState()
	releaseJavaLock()
	hideStartupLogArea()

	fyne.Do(func() {
		if statusLabel != nil {
			statusLabel.SetText(message)
		}
		if stopBtn != nil {
			stopBtn.Enable()
			stopBtn.Hide()
		}
		if stopContainer != nil {
			stopContainer.Hide()
		}
		if launchButton != nil {
			launchButton.Show()
		}
		setOwlcmsTabMode(mainWindow)

		if urlLink != nil {
			urlLink.Hide()
		}
		if tokenRow != nil {
			tokenRow.Hide()
		}
		if appDirLink != nil {
			appDirLink.Hide()
		}
		if tailLogLink != nil {
			tailLogLink.Hide()
		}
	})
}

func logRestartDecision(version string, pid int, waitErr error, env []string, restartCount int) (bool, []string) {
	restartable, nextEnv := restartDecision(env, waitErr)
	willRestart := !killedByUs && restartable

	details := []string{
		fmt.Sprintf("killedByUs=%t", killedByUs),
		fmt.Sprintf("restartsSinceLaunch=%d", restartCount),
		fmt.Sprintf("waitErrNil=%t", waitErr == nil),
		fmt.Sprintf("restartable=%t", restartable),
		fmt.Sprintf("willRestart=%t", willRestart),
		fmt.Sprintf("startupImport=%t", launchesStartupImport(env)),
		fmt.Sprintf("startupImportDropped=%t", launchesStartupImport(env) && !launchesStartupImport(nextEnv)),
	}

	if waitErr == nil {
		details = append(details, "waitErr=<nil>")
	} else {
		details = append(details, fmt.Sprintf("waitErr=%v", waitErr))
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			details = append(details,
				"waitErrType=*exec.ExitError",
				fmt.Sprintf("exitCode=%d", exitErr.ExitCode()),
				fmt.Sprintf("sysType=%T", exitErr.Sys()),
			)
			if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
				details = append(details,
					fmt.Sprintf("signaled=%t", ws.Signaled()),
					fmt.Sprintf("signal=%v", ws.Signal()),
					fmt.Sprintf("status=%d", ws.ExitStatus()),
				)
			}
		} else {
			details = append(details, fmt.Sprintf("waitErrType=%T", waitErr))
		}
	}

	log.Printf("OWLCMS restart decision for %s (PID: %d): %s", version, pid, strings.Join(details, ", "))
	return willRestart, nextEnv
}

type owlcmsLaunchParams struct {
	VersionDir string
	JarPath    string
	JavaPath   string
	TargetPort string
	Env        []string
	// TrackerKeyWarning is set when the saved Tracker shared key could not be used.
	TrackerKeyWarning string
	AutoTracker       *tracker.LocalConnection
	TrackerURL        string
	// BuiltinTracker is the tracker contained in this version, when it was started.
	BuiltinTracker *builtinTracker
	// SeparateTrackerSkipped is set when the built-in tracker replaces the automatic launch of a separate one.
	SeparateTrackerSkipped bool
}

const daemonMainClass = "app.owlcms.MainWrapper"
const embeddedMQTTEnv = "OWLCMS_ENABLEEMBEDDEDMQTT"

var owlcmsGoos = shared.GetGoos

// shouldUseOwlcmsDaemonWrapper reports whether a detached launch goes through
// MainWrapper, which babysits OWLCMS after this process exits. Linux only: it
// relies on setsid, and Windows and macOS do not detach a daemon.
func shouldUseOwlcmsDaemonWrapper() bool {
	return owlcmsGoos() == "linux" && shared.IsRunAsDaemonEnabled()
}

func setEnvValue(env []string, key, value string) []string {
	return shared.UpsertEnv(env, key, value)
}

func removeEnvKey(env []string, key string) []string {
	prefix := key + "="
	filtered := env[:0]
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}

func applyOwlcmsPropertiesToEnv(env []string, props *properties.Properties) []string {
	if props == nil {
		return env
	}

	skipKeys := map[string]struct{}{
		trackerConnectionURLSetting:        {},
		trackerConnectionPortSetting:       {},
		trackerConnectionDefaultEnabledKey: {},
		trackerAutoLaunchSetting:           {},
		builtinTrackerSetting:              {},
		builtinTrackerPortSetting:          {},
		trackerConnectionKeyEnv:            {},
		checkpointFolderSetting:            {},
	}
	if value, ok := props.Get(trackerConnectionEnv); ok && strings.TrimSpace(value) == "" {
		env = removeEnvKey(env, trackerConnectionEnv)
		skipKeys[trackerConnectionEnv] = struct{}{}
	}

	existingKeys := make(map[string]struct{}, len(env))
	for _, entry := range env {
		if key, _, ok := strings.Cut(entry, "="); ok {
			existingKeys[key] = struct{}{}
		}
	}

	for _, key := range props.Keys() {
		if _, skip := skipKeys[key]; skip {
			continue
		}
		if _, exists := existingKeys[key]; exists {
			continue
		}
		value, _ := props.Get(key)
		env = setEnvValue(env, key, value)
	}

	return env
}

func logEffectiveOwlcmsEnvironment(version string, props *properties.Properties) {
	if props == nil {
		return
	}

	keys := append([]string(nil), props.Keys()...)
	sort.Strings(keys)

	log.Printf("Effective env for OWLCMS %s:", version)
	for _, key := range keys {
		value, _ := props.Get(key)
		log.Printf("   %s=%s", key, value)
	}
}

// prepareOwlcmsLaunch resolves paths, verifies the jar exists, finds Java,
// loads the release environment, and builds the process env slice.
// Callers must ensure InitEnv() has been called before this.
func prepareOwlcmsLaunch(version string, embeddedMQTTOverride *bool, automaticTracker bool) (*owlcmsLaunchParams, error) {
	if _, err := os.Stat(installDir); os.IsNotExist(err) {
		if err := shared.EnsureDir0755(installDir); err != nil {
			return nil, fmt.Errorf("creating owlcms directory: %w", err)
		}
	}

	versionDir := filepath.Join(installDir, version)
	jarPath := filepath.Join(versionDir, "owlcms.jar")
	if _, err := os.Stat(jarPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("owlcms.jar not found in %s", versionDir)
	}

	mergedEnv, err := loadEnvironmentForReleaseProps(version)
	if err != nil {
		return nil, fmt.Errorf("failed to load environment: %w", err)
	}

	temurinVersion := getTemurinVersionFromProperties(mergedEnv)
	localJava, err := javacheck.FindLocalJavaForVersion(temurinVersion)
	if err != nil {
		return nil, fmt.Errorf("java not found for %s: %w", temurinVersion, err)
	}

	targetPort := getPortFromProperties(mergedEnv)

	env := shared.NormalizeChildProcessEnv(os.Environ())
	lv := shared.GetLauncherVersionSemver()
	env = shared.UpsertEnv(env, "OWLCMS_LAUNCHER", lv)
	env = shared.UpsertEnv(env, "OWLCMS_CONTROLPANEL", lv)
	effectiveEnv := cloneProperties(mergedEnv)
	if embeddedMQTTOverride != nil {
		value := "false"
		if *embeddedMQTTOverride {
			value = "true"
		}
		effectiveEnv.Set(embeddedMQTTEnv, value)
	}
	logEffectiveOwlcmsEnvironment(version, effectiveEnv)
	env = applyOwlcmsPropertiesToEnv(env, mergedEnv)
	trackerKeyWarning := ""
	if !automaticTracker {
		env, trackerKeyWarning = applyTrackerConnectionKeyToEnv(env, mergedEnv, version)
	}
	if embeddedMQTTOverride != nil {
		value := "false"
		if *embeddedMQTTOverride {
			value = "true"
		}
		log.Printf("   %s=%s (command-line override)", embeddedMQTTEnv, value)
		env = setEnvValue(env, embeddedMQTTEnv, value)
	}

	return &owlcmsLaunchParams{
		VersionDir:        versionDir,
		JarPath:           jarPath,
		JavaPath:          localJava,
		TargetPort:        targetPort,
		Env:               env,
		TrackerKeyWarning: trackerKeyWarning,
	}, nil
}

// applyTrackerConnectionKeyToEnv passes the decrypted shared key to OWLCMS; the process environment wins if already set.
func applyTrackerConnectionKeyToEnv(env []string, props *properties.Properties, version string) ([]string, string) {
	for _, entry := range env {
		if strings.HasPrefix(entry, trackerConnectionKeyEnv+"=") {
			return env, ""
		}
	}
	if props == nil {
		return env, ""
	}
	value, _ := props.Get(trackerConnectionKeyEnv)
	if !shared.IsSecretSet(value) {
		return env, ""
	}
	plain, err := shared.DecryptSecret(value)
	if err != nil {
		log.Printf("The Tracker shared key for version %s must be re-entered: %v", version, err)
		warning := i18n.T("Key.MustReenter", version, i18n.T("Common.Options"), i18n.T("Connection.Title"))
		return env, warning
	}
	return setEnvValue(env, trackerConnectionKeyEnv, plain), ""
}

func buildOwlcmsCommand(params *owlcmsLaunchParams, useDaemonWrapper bool) *exec.Cmd {
	if useDaemonWrapper {
		return exec.Command(params.JavaPath, "-cp", params.JarPath, daemonMainClass)
	}
	return exec.Command(params.JavaPath, "-jar", filepath.Base(params.JarPath))
}

// recordOwlcmsStart keeps the launch in memory after a successful cmd.Start(). Nothing is written to disk: a
// running OWLCMS is later found from the process inventory, and the token is never persisted.
func recordOwlcmsStart(pid int, version, port string, daemon bool, token string) *shared.RuntimeMetadata {
	SaveLastRunVersion(version)
	return &shared.RuntimeMetadata{
		PID:       pid,
		Version:   version,
		Port:      strings.TrimSpace(port),
		Daemon:    daemon,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		Token:     token,
	}
}

// SaveLastRunVersion persists the version selected for the last launch.
func SaveLastRunVersion(version string) {
	p := filepath.Join(installDir, "last-version.txt")
	if err := os.WriteFile(p, []byte(version), 0644); err != nil {
		log.Printf("Failed to save OWLCMS last-run version: %v", err)
	}
}

// GetLastRunVersion returns the previously launched OWLCMS version, or empty string.
func GetLastRunVersion() string {
	p := filepath.Join(installDir, "last-version.txt")
	data, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// LaunchDaemon starts OWLCMS headlessly (no UI) in daemon mode: it detaches
// the child and returns once OWLCMS reports it is ready, copying its
// startup.log to out meanwhile. On Linux the child is MainWrapper, which
// relaunches OWLCMS on a restartable exit after this process is gone.
func LaunchDaemon(version string, out io.Writer) error {
	log.Printf("LaunchDaemon: starting OWLCMS %s headlessly", version)

	params, err := prepareOwlcmsLaunch(version, nil, false)
	if err != nil {
		return err
	}
	if params.TrackerKeyWarning != "" {
		fmt.Fprintln(os.Stderr, params.TrackerKeyWarning)
	}

	if shared.CheckPort(params.TargetPort) == nil {
		log.Printf("LaunchDaemon: port %s is in use, attempting to free it...", params.TargetPort)
		if err := shared.EnsurePortFree(params.TargetPort); err != nil {
			return fmt.Errorf("port %s is in use and could not be freed: %w", params.TargetPort, err)
		}
		if shared.CheckPort(params.TargetPort) == nil {
			return fmt.Errorf("port %s is still in use after cleanup", params.TargetPort)
		}
		log.Printf("LaunchDaemon: port %s successfully freed", params.TargetPort)
	}

	startBuiltinTrackerForCommandLine(version, params, true)
	err = launchDaemonDetached(version, params, out)
	if err != nil && params.BuiltinTracker != nil {
		// a slow OWLCMS may still be starting: keep its tracker
		if running, findErr := FindRunningOwlcms(); findErr == nil && running == nil {
			if stopErr := StopBuiltinTracker(); stopErr != nil {
				log.Printf("Failed to stop the built-in tracker: %v", stopErr)
			}
		}
	}
	return err
}

// LaunchForeground starts OWLCMS from the command line and blocks until it exits.
func LaunchForeground(version string) error {
	log.Printf("LaunchForeground: starting OWLCMS %s", version)
	params, err := prepareOwlcmsLaunch(version, nil, false)
	if err != nil {
		return err
	}
	if params.TrackerKeyWarning != "" {
		fmt.Fprintln(os.Stderr, params.TrackerKeyWarning)
	}
	if shared.CheckPort(params.TargetPort) == nil {
		log.Printf("LaunchForeground: port %s is in use, attempting to free it...", params.TargetPort)
		if err := shared.EnsurePortFree(params.TargetPort); err != nil {
			return fmt.Errorf("port %s is in use and could not be freed: %w", params.TargetPort, err)
		}
		if shared.CheckPort(params.TargetPort) == nil {
			return fmt.Errorf("port %s is still in use after cleanup", params.TargetPort)
		}
	}
	startBuiltinTrackerForCommandLine(version, params, false)
	defer func() {
		if params.BuiltinTracker == nil {
			return
		}
		if err := StopBuiltinTracker(); err != nil {
			log.Printf("Failed to stop the built-in tracker: %v", err)
		}
	}()
	return launchSupervisedForeground(version, params)
}

// launchSupervisedForeground starts OWLCMS, waits for readiness, then blocks
// on cmd.Wait(). It is used by command-line foreground launches (owlcms run).
func launchSupervisedForeground(version string, params *owlcmsLaunchParams) error {
	for {
		waitErr, err := runSupervisedOnce(version, params)
		if err != nil {
			return err
		}
		if waitErr == nil {
			log.Printf("LaunchSupervisedForeground: OWLCMS %s exited normally (code 0)", version)
			return nil
		}
		restartable, nextEnv := restartDecision(params.Env, waitErr)
		if restartable && launchesStartupImport(params.Env) && !launchesStartupImport(nextEnv) {
			// OWLCMS asked for a restart after its startup load: relaunch here, without OWLCMS_LOADJSON, so that
			// a supervisor restarting this process does not load the startup file again
			log.Printf("LaunchSupervisedForeground: OWLCMS %s restart after its startup load; relaunching without %s", version, loadJSONEnv)
			params.Env = nextEnv
			continue
		}
		if !restartable {
			log.Printf("LaunchSupervisedForeground: OWLCMS %s exited, not restarted: %v", version, waitErr)
			return nil
		}
		log.Printf("LaunchSupervisedForeground: OWLCMS %s exited with restartable failure: %v", version, waitErr)
		return waitErr
	}
}

// runSupervisedOnce starts OWLCMS, waits for readiness, then blocks until it exits.
// It returns the cmd.Wait() result, or an error if OWLCMS could not be started.
func runSupervisedOnce(version string, params *owlcmsLaunchParams) (error, error) {
	cmd := buildOwlcmsCommand(params, false)
	shared.ConfigureNoConsoleWindow(cmd)
	env, token := withNewControlPanelToken(params.Env)
	cmd.Env = env
	cmd.Dir = params.VersionDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	log.Printf("LaunchSupervisedForeground: command %v in %s", cmd.Args, params.VersionDir)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start OWLCMS %s: %w", version, err)
	}

	pid := cmd.Process.Pid
	activeRuntime = recordOwlcmsStart(pid, version, params.TargetPort, false, token)
	log.Printf("LaunchSupervisedForeground: OWLCMS %s (PID %d), waiting for port %s...", version, pid, params.TargetPort)

	// Wait for the port to come up before declaring success.
	deadline := time.Now().Add(60 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		if shared.CheckPort(params.TargetPort) == nil {
			ready = true
			break
		}
		if !shared.IsProcessRunning(pid) {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}

	if ready {
		log.Printf("LaunchSupervisedForeground: OWLCMS %s ready on port %s (PID %d)", version, params.TargetPort, pid)
		fmt.Printf("owlcms %s started successfully\n", version)
	}

	// Block until the process exits.
	waitErr := cmd.Wait()
	clearRuntimeState()
	log.Printf("LaunchSupervisedForeground: OWLCMS %s (PID %d) exited: %v", version, pid, waitErr)
	return waitErr, nil
}

// launchDaemonDetached starts OWLCMS detached using MainWrapper and setsid.
// It is used by CLI daemon launches where the Java child must survive after
// the command exits. It is not used by GUI launches.
func launchDaemonDetached(version string, params *owlcmsLaunchParams, out io.Writer) error {
	useDaemonWrapper := shouldUseOwlcmsDaemonWrapper()
	cmd := buildOwlcmsCommand(params, useDaemonWrapper)
	shared.ConfigureNoConsoleWindow(cmd)
	shared.ConfigureDetachedDaemonProcess(cmd, useDaemonWrapper)
	env, token := withNewControlPanelToken(params.Env)
	cmd.Env = env
	cmd.Dir = params.VersionDir

	withStartupLog := owlcmsSupportsStartupLog(version)
	startupLogPath := filepath.Join(params.VersionDir, "logs", "startup.log")
	if withStartupLog {
		if err := os.Remove(startupLogPath); err != nil && !os.IsNotExist(err) {
			log.Printf("Warning: Failed to remove old startup.log: %v", err)
		}
	}

	log.Printf("LaunchDaemon: command %v in %s", cmd.Args, params.VersionDir)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start OWLCMS %s: %w", version, err)
	}

	pid := cmd.Process.Pid
	activeRuntime = recordOwlcmsStart(pid, version, params.TargetPort, true, token)

	if withStartupLog {
		// the port opens long before OWLCMS can serve requests: wait for its own ready report
		log.Printf("LaunchDaemon: OWLCMS %s (PID %d), following %s", version, pid, startupLogPath)
		ready, alive := followStartupLog(startupLogPath, func() bool { return shared.IsProcessRunning(pid) },
			out, daemonStartupTimeout, 250*time.Millisecond)
		switch {
		case ready:
			log.Printf("LaunchDaemon: OWLCMS %s ready (PID %d)", version, pid)
			return nil
		case !alive:
			return fmt.Errorf("OWLCMS %s (PID %d) exited before becoming ready", version, pid)
		case shared.CheckPort(params.TargetPort) == nil:
			fmt.Fprintf(out, "OWLCMS %s did not report ready within %s; it is still starting (see %s)\n",
				version, daemonStartupTimeout, filepath.Dir(startupLogPath))
			return nil
		default:
			return fmt.Errorf("timed out waiting for OWLCMS %s on port %s", version, params.TargetPort)
		}
	}

	log.Printf("LaunchDaemon: OWLCMS %s (PID %d), waiting for port %s...", version, pid, params.TargetPort)
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if shared.CheckPort(params.TargetPort) == nil {
			log.Printf("LaunchDaemon: OWLCMS %s ready on port %s (PID %d)", version, params.TargetPort, pid)
			return nil
		}
		if !shared.IsProcessRunning(pid) {
			return fmt.Errorf("OWLCMS %s (PID %d) exited before becoming ready", version, pid)
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for OWLCMS %s on port %s", version, params.TargetPort)
}

// daemonStartupTimeout bounds how long a headless start follows startup.log.
const daemonStartupTimeout = 180 * time.Second

// followStartupLog copies what OWLCMS appends to logPath to out until OWLCMS
// reports it is ready, alive reports that it exited, or timeout expires. The
// file may not exist yet. It returns whether OWLCMS reported ready and whether
// it was still alive at the end.
func followStartupLog(logPath string, alive func() bool, out io.Writer, timeout, poll time.Duration) (ready, running bool) {
	var seen strings.Builder
	var offset int64
	readNew := func() {
		file, err := os.Open(logPath)
		if err != nil {
			return
		}
		defer file.Close()
		if stat, err := file.Stat(); err == nil && stat.Size() < offset {
			offset = 0 // recreated, for example by a MainWrapper restart
		}
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			return
		}
		data, err := io.ReadAll(file)
		if len(data) == 0 || err != nil {
			return
		}
		offset += int64(len(data))
		out.Write(data)
		seen.Write(data)
	}
	isReady := func() bool {
		text := seen.String()
		return strings.Contains(text, "OWLCMS Ready.") || strings.Contains(text, "owlcms Ready.")
	}

	deadline := time.Now().Add(timeout)
	for {
		readNew()
		if isReady() {
			return true, true
		}
		if !alive() {
			readNew()
			return isReady(), false
		}
		if time.Now().After(deadline) {
			return false, true
		}
		time.Sleep(poll)
	}
}

var (
	startupLogMu       sync.Mutex
	startupLogStopCh   chan struct{}
	startupLogUpdating bool
	startupLogLastText string
	startupLogHeader   *widget.Label
	// set once the readiness probe reports OWLCMS is serving requests; used by
	// tailStartupLog so it doesn't warn about a missing "OWLCMS Ready." line.
	startupReadyReported atomic.Bool
)

func releaseJavaLock() {
	// Older control panels wrote these files; occupancy is now decided from the port listener.
	os.Remove(lockFilePath)
	os.Remove(pidFilePath)
}

func killLockingProcess(w fyne.Window, onDone func(freed bool)) {
	port := GetPort()
	freeOwlcmsPort(port, w, func(freed bool) {
		if freed {
			releaseJavaLock()
			log.Printf("Freed port %s\n", port)
		}
		onDone(freed)
	})
}

// launchOwlcms is the interactive (GUI) launcher.  It shares the same
// supervision contract as launchSupervisedForeground — start, wait, restart
// on non-zero exit — but the wait/restart loop runs inside goroutines so
// the Fyne UI thread stays responsive.  See launchSupervisedForeground for
// the synchronous headless equivalent used by `owlcms run`.
func launchOwlcms(version string, launchButton, stopBtn *widget.Button) error {
	return launchOwlcmsLoading(version, "", launchButton, stopBtn)
}

// launchOwlcmsLoading launches OWLCMS; a non-empty loadJSON is passed as OWLCMS_LOADJSON for this launch only, so
// OWLCMS replaces its database with that export (or the newest one in that folder). It is never saved.
func launchOwlcmsLoading(version, loadJSON string, launchButton, stopBtn *widget.Button) error {
	currentVersion = version
	// still set after stopping an OWLCMS that this control panel had not launched: no restart would follow an import
	killedByUs = false

	automatic, err := TrackerAutoLaunchForRelease(version)
	if err != nil {
		goBackToMainScreen()
		releaseJavaLock()
		return fmt.Errorf("load automatic Tracker setting: %w", err)
	}
	builtin, err := builtinTrackerRunsFor(version)
	if err != nil {
		goBackToMainScreen()
		releaseJavaLock()
		return fmt.Errorf("load built-in tracker setting: %w", err)
	}
	params, err := prepareOwlcmsLaunch(version, nil, automatic)
	if err != nil {
		goBackToMainScreen()
		releaseJavaLock()
		return err
	}
	if loadJSON != "" {
		log.Printf("   %s=%s (launch from checkpoint)", loadJSONEnv, loadJSON)
		params.Env = setEnvValue(params.Env, loadJSONEnv, loadJSON)
	}
	if params.TrackerKeyWarning != "" && !automatic {
		dialog.ShowInformation(i18n.T("Key.Title"), params.TrackerKeyWarning, mainWindow)
	}
	start := func() {
		if !automatic && !builtin {
			continueOwlcmsLaunch(version, params, launchButton, stopBtn)
			return
		}
		launchButton.Disable()
		status := func(text string) {
			fyne.Do(func() {
				statusLabel.SetText(text)
				statusLabel.Show()
			})
		}
		go func() {
			if builtin {
				builtinConnection, err := startBuiltinTracker(version, false, status)
				if err != nil {
					warning := builtinTrackerWarning(version, err)
					log.Print(warning)
					fyne.Do(func() {
						dialog.ShowInformation(i18n.T("Builtin.Title"), warning, mainWindow)
					})
				} else {
					applyBuiltinTracker(params, builtinConnection)
				}
			}
			if automatic && !separateTrackerCanRun(params) {
				skipSeparateTracker(params)
			}
			if !automatic || params.SeparateTrackerSkipped {
				fyne.Do(func() {
					launchButton.Enable()
					continueOwlcmsLaunch(version, params, launchButton, stopBtn)
				})
				return
			}
			status(i18n.T("Builtin.StartingLatest"))
			connection, err := tracker.StartLatestForOwlcms()
			fyne.Do(func() {
				launchButton.Enable()
				if err != nil {
					go stopTrackers(params)
					releaseJavaLock()
					goBackToMainScreen()
					shared.ShowError(i18n.Error("Program.StartError", "Tracker", err), mainWindow)
					return
				}
				applyAutomaticTrackerConnection(params, connection)
				continueOwlcmsLaunch(version, params, launchButton, stopBtn)
			})
		}()
	}

	startWithTracker := func() {
		if !builtin {
			start()
			return
		}
		launchButton.Disable()
		offerToFreeBuiltinTrackerPort(mainWindow, start)
	}

	targetPort := params.TargetPort
	if shared.CheckPort(targetPort) == nil {
		log.Printf("Port %s is in use; asking before freeing it", targetPort)
		freeOwlcmsPort(targetPort, mainWindow, func(freed bool) {
			if !freed {
				releaseJavaLock()
				goBackToMainScreen()
				return
			}
			log.Printf("Port %s successfully freed", targetPort)
			startWithTracker()
		})
		return nil
	}

	startWithTracker()
	return nil
}

// startedTracker reports whether a tracker was started for this launch and must stop with OWLCMS.
func (params *owlcmsLaunchParams) startedTracker() bool {
	return params.AutoTracker != nil || params.BuiltinTracker != nil
}

// stopTrackers stops the trackers started for this OWLCMS launch.
func stopTrackers(params *owlcmsLaunchParams) {
	if params.BuiltinTracker != nil {
		if err := StopBuiltinTracker(); err != nil {
			log.Printf("Failed to stop the built-in tracker: %v", err)
			fyne.Do(func() {
				shared.ShowError(i18n.Error("Program.StopFailed", i18n.T("Builtin.Title"), err), mainWindow)
			})
		}
	}
	if params.AutoTracker == nil {
		return
	}
	if err := params.AutoTracker.Stop(); err != nil {
		log.Printf("Failed to stop automatically launched Tracker: %v", err)
		fyne.Do(func() {
			shared.ShowError(i18n.Error("Program.StopFailed", "Tracker", err), mainWindow)
		})
	}
}

func applyAutomaticTrackerConnection(params *owlcmsLaunchParams, connection *tracker.LocalConnection) {
	params.AutoTracker = connection
	params.TrackerURL = trackerConnectionURL(defaultTrackerConnectionURL, connection.Port)
	params.Env = setEnvValue(params.Env, trackerConnectionEnv, params.TrackerURL)
	if connection.Key == "" {
		params.Env = removeEnvKey(params.Env, trackerConnectionKeyEnv)
	} else {
		params.Env = setEnvValue(params.Env, trackerConnectionKeyEnv, connection.Key)
	}
}

func continueOwlcmsLaunch(version string, params *owlcmsLaunchParams, launchButton, stopBtn *widget.Button) {
	const restartDelay = 1 * time.Second
	targetPort := params.TargetPort

	statusLabel.SetText(i18n.T("Program.Starting", "OWLCMS "+version))
	statusLabel.Refresh()
	statusLabel.Show()

	originalDir, err := os.Getwd()
	if err != nil {
		go stopTrackers(params)
		shared.ShowError(i18n.Error("Error.OpenDirectory", err), mainWindow)
		goBackToMainScreen()
		return
	}

	if err := os.Chdir(params.VersionDir); err != nil {
		go stopTrackers(params)
		launchButton.Show()
		shared.ShowError(i18n.Error("Error.OpenDirectory", err), mainWindow)
		return
	}
	defer os.Chdir(originalDir)

	var launchAttempt func(restartCount int)
	launchAttempt = func(restartCount int) {
		cmd := buildOwlcmsCommand(params, false)
		shared.ConfigureNoConsoleWindow(cmd)
		// a new token at each launch, restarts included
		env, token := withNewControlPanelToken(params.Env)
		cmd.Env = env
		cmd.Dir = params.VersionDir

		// Remove startup.log if it exists to ensure fresh log output
		// (Only versions >= 64.0.0-rc08 generate this file.)
		if owlcmsSupportsStartupLog(version) {
			startupLogPath := filepath.Join(params.VersionDir, "logs", "startup.log")
			if err := os.Remove(startupLogPath); err != nil && !os.IsNotExist(err) {
				log.Printf("Warning: Failed to remove old startup.log: %v", err)
			}
		}

		log.Printf("Starting OWLCMS %s with command: %v\n", version, cmd.Args)
		if err := cmd.Start(); err != nil {
			go stopTrackers(params)
			statusLabel.SetText(i18n.T("Program.StartFailed", "OWLCMS "+version))
			releaseJavaLock()
			launchButton.Show()
			goBackToMainScreen()
			log.Printf("Failed to start OWLCMS %s: %v\n", version, err)
			return
		}

		javaPID = cmd.Process.Pid
		activeRuntime = recordOwlcmsStart(javaPID, version, targetPort, false, token)

		log.Printf("Launching OWLCMS %s (PID: %d), waiting for port %s...\n", version, javaPID, targetPort)
		statusLabel.SetText(i18n.T("Program.StartingWait", "OWLCMS "+version, javaPID, targetPort, 30))
		currentProcess = cmd
		stopBtn.SetText(i18n.T("Program.StopVersion", "OWLCMS "+version))
		stopBtn.Enable()
		stopBtn.Show()
		stopContainer.Show()
		downloadContainer.Hide()
		versionContainer.Hide()
		setOwlcmsTabModeRunning()

		appDir := filepath.Join(installDir, version)
		appDirLink.SetText(i18n.T("Program.OpenDirectory", "OWLCMS "+version))
		appDirLink.SetURL(nil)
		appDirLink.OnTapped = func() {
			shared.OpenFileExplorer(appDir)
		}
		appDirLink.Show()
		configureTokenUI()
		configureTrackerConnectionUI(version, params)
		configureTailLogLink(version, appDir)

		// Start monitoring for startup.log (when supported by the OWLCMS version)
		startupReadyReported.Store(false)
		go monitorStartupLog(appDir, version)

		done := make(chan error, 1)
		go func() {
			done <- cmd.Wait()
		}()

		monitorChan := monitorProcess(done, targetPort)

		go func(restartCount int, pid int) {
			if err := <-monitorChan; err != nil {
				if params.startedTracker() && shared.IsProcessRunning(pid) {
					log.Printf("OWLCMS %d did not become ready; waiting for it to exit before stopping Tracker: %v", pid, err)
					fyne.Do(func() {
						statusLabel.SetText(i18n.T("Program.NotReady", "OWLCMS", pid))
					})
					<-done
					stopTrackers(params)
					restoreOwlcmsStoppedUI(stopBtn, launchButton, i18n.T("Program.Stopped", "OWLCMS "+version))
					return
				}
				if !shared.IsProcessRunning(pid) {
					stopTrackers(params)
				}
				if killedByUs || stopInProgress.Load() {
					log.Printf("OWLCMS process %d stopped before readiness during intentional stop: %v", pid, err)
					restoreOwlcmsStoppedUI(stopBtn, launchButton, i18n.T("Program.StoppedBeforeReady", "OWLCMS "+version, pid))
					return
				}

				log.Printf("OWLCMS process %d failed to start properly: %v\n", pid, err)
				currentProcess = nil
				clearRuntimeState()
				fyne.Do(func() {
					statusLabel.SetText(i18n.T("Program.StartedBadly", "OWLCMS", pid))
					stopBtn.Hide()
					stopContainer.Hide()
					launchButton.Show()
					setOwlcmsTabMode(mainWindow)
				})

				releaseJavaLock()
				return
			}

			log.Printf("OWLCMS process %d is ready (port %s responding)\n", pid, targetPort)
			url := fmt.Sprintf("http://localhost:%s", targetPort)
			fyne.Do(func() {
				statusLabel.SetText(i18n.T("Program.Running", "OWLCMS", pid, targetPort))
				urlLink.SetURLFromString(url)
				urlLink.SetText(i18n.T("Program.OpenInBrowser", "OWLCMS"))
				urlLink.Show()

				appDir := filepath.Join(installDir, version)
				appDirLink.SetText(i18n.T("Program.OpenDirectory", "OWLCMS "+version))
				appDirLink.SetURL(nil)
				appDirLink.OnTapped = func() {
					shared.OpenFileExplorer(appDir)
				}
				appDirLink.Show()
				configureTokenUI()
				configureTrackerConnectionUI(version, params)
				configureTailLogLink(version, appDir)
			})

			// The readiness probe goes through HTTP, so it only succeeds once OWLCMS
			// serves requests. When the version writes startup.log, let tailStartupLog
			// close the area after it has displayed the final lines.
			startupReadyReported.Store(true)
			if !owlcmsSupportsStartupLog(version) {
				hideStartupLogArea()
			}

			err := <-done

			// Restart decision uses the same rules as Docker and MainWrapper:
			//   exit 0                   → don't restart (clean shutdown)
			//   exit non-zero (e.g. 1)   → restart (database import, or unexpected error)
			//   SIGTERM / SIGINT          → don't restart (intentional stop by user)
			//   abnormal signal (SIGSEGV) → restart (JVM native crash)
			// plus the startup-load rules of restartDecision (exit 75, OWLCMS_LOADJSON).
			// No limit on the number of restarts: each import requests one. OWLCMS gets here only
			// after it was ready; a failure to start is handled above and is not restarted.
			if restart, nextEnv := logRestartDecision(version, pid, err, params.Env, restartCount); restart {
				params.Env = nextEnv
				log.Printf("OWLCMS %s (PID: %d) exited (%v), requested restart or failure; restarting in %s (restart %d since launch)\n", version, pid, err, restartDelay, restartCount+1)
				currentProcess = nil
				fyne.Do(func() {
					setOwlcmsTabModeRunning()
					stopBtn.Hide()
					stopContainer.Hide()
					launchButton.Hide()
					urlLink.Hide()
					trackerConnectionRow.Hide()
					tokenRow.Hide()
					appDirLink.Hide()
					if tailLogLink != nil {
						tailLogLink.Hide()
					}
				})
				showStartupLogArea(i18n.T("Owlcms.Restarting"))
				setStartupLogText("")
				time.Sleep(restartDelay)
				fyne.Do(func() {
					launchAttempt(restartCount + 1)
				})
				return
			}

			exitMessage := ""
			if killedByUs {
				log.Printf("OWLCMS %s (PID: %d) was stopped by user\n", version, pid)
				exitMessage = i18n.T("Program.StoppedByUser", "OWLCMS "+version, pid)
			} else if err != nil {
				log.Printf("OWLCMS %s (PID: %d) terminated with error: %v\n", version, pid, err)
				exitMessage = i18n.T("Program.TerminatedWithError", "OWLCMS "+version, pid)
			} else {
				log.Printf("OWLCMS %s (PID: %d) exited normally\n", version, pid)
				exitMessage = i18n.T("Program.ExitedNormally", "OWLCMS "+version, pid)
			}

			currentProcess = nil
			stopTrackers(params)
			killedByUs = false
			stopInProgress.Store(false)
			clearRuntimeState()
			fyne.Do(func() {
				statusLabel.SetText(exitMessage)
				stopBtn.Hide()
				stopContainer.Hide()
				launchButton.Show()
				setOwlcmsTabMode(mainWindow)

				urlLink.Hide()
				trackerConnectionRow.Hide()
				tokenRow.Hide()
				appDirLink.Hide()
				if tailLogLink != nil {
					tailLogLink.Hide()
				}
			})
			hideStartupLogArea()
			releaseJavaLock()
		}(restartCount, javaPID)
	}

	launchAttempt(0)
}

// showStartupLogArea creates and shows the startup log text area
func showStartupLogArea(headerText string) {
	// Reset/initialize stop channel for this run
	startupLogMu.Lock()
	if startupLogStopCh != nil {
		select {
		case <-startupLogStopCh:
			// already closed
		default:
			close(startupLogStopCh)
		}
	}
	startupLogStopCh = make(chan struct{})
	stopCh := startupLogStopCh
	startupLogMu.Unlock()

	fyne.Do(func() {
		if startupLogText == nil {
			startupLogText = widget.NewMultiLineEntry()
			startupLogText.SetPlaceHolder(i18n.T("StartupLog.Waiting"))
			startupLogText.Wrapping = fyne.TextWrapWord
			startupLogText.OnChanged = func(s string) {
				// Keep it non-editable while remaining visually enabled.
				if startupLogUpdating {
					return
				}
				if s != startupLogLastText {
					startupLogUpdating = true
					startupLogText.SetText(startupLogLastText)
					startupLogUpdating = false
				}
			}
		}

		if startupLogContainer == nil {
			startupLogHeader = widget.NewLabel(i18n.T("StartupLog.Title"))

			// Use a Border layout so the text area expands to fill remaining space.
			// VBox would size children to MinSize and leave unused space below.
			header := container.NewVBox(
				widget.NewSeparator(),
				startupLogHeader,
			)
			scroller := container.NewScroll(startupLogText)
			startupLogContainer = container.NewBorder(header, nil, nil, nil, scroller)
		}

		if startupLogHeader != nil {
			if headerText == "" {
				headerText = i18n.T("StartupLog.Title")
			}
			startupLogHeader.SetText(headerText)
			startupLogHeader.Refresh()
		}

		// Show within the running layout center so it can expand.
		if startupLogHost != nil {
			log.Printf("showStartupLogArea: Showing startup log container")
			startupLogHost.Objects = []fyne.CanvasObject{startupLogContainer}
			startupLogHost.Show()
			startupLogHost.Refresh()
		} else {
			log.Printf("showStartupLogArea: WARNING - startupLogHost is nil!")
		}
	})

	// Auto-close after 60 seconds unless OWLCMS becomes ready first.
	go func(stopCh chan struct{}) {
		select {
		case <-time.After(60 * time.Second):
			hideStartupLogArea()
		case <-stopCh:
			return
		}
	}(stopCh)
}

// appendStartupLogText adds text to the startup log display
func appendStartupLogText(text string) {
	fyne.Do(func() {
		if startupLogText != nil {
			startupLogUpdating = true
			currentText := startupLogText.Text
			startupLogLastText = currentText + text
			startupLogText.SetText(startupLogLastText)
			// Move cursor to end so the latest text is visible
			startupLogText.CursorRow = len(strings.Split(startupLogLastText, "\n")) - 1
			startupLogUpdating = false
		}
	})
}

// setStartupLogText sets the complete text in the startup log display
func setStartupLogText(text string) {
	fyne.Do(func() {
		if startupLogText != nil {
			startupLogUpdating = true
			startupLogLastText = text
			startupLogText.SetText(text)
			// Move cursor to end so the latest text is visible
			startupLogText.CursorRow = len(strings.Split(startupLogLastText, "\n")) - 1
			startupLogUpdating = false
		}
	})
}

// hideStartupLogArea removes and hides the startup log display
func hideStartupLogArea() {
	startupLogMu.Lock()
	if startupLogStopCh != nil {
		select {
		case <-startupLogStopCh:
			// already closed
		default:
			close(startupLogStopCh)
		}
		startupLogStopCh = nil
	}
	startupLogMu.Unlock()

	fyne.Do(func() {
		if startupLogHost != nil {
			startupLogHost.Objects = nil
			startupLogHost.Hide()
			startupLogHost.Refresh()
		}
	})
}

func owlcmsSupportsStartupLog(version string) bool {
	// Brutal normalization: ensure "-SNAPSHOT" prerelease compares correctly.
	// (ASCII sorting would treat 'S' differently; lowercase makes snapshot sort after rc.)
	normalized := strings.ReplaceAll(version, "-SNAPSHOT", "-snapshot")
	v, err := semver.NewVersion(normalized)
	if err != nil {
		log.Printf("Invalid OWLCMS version for semver comparison (%q): %v", version, err)
		return false
	}

	min, err := semver.NewVersion("64.0.0-rc08")
	if err != nil {
		// This should never happen; if it does, fail safe by disabling startup log.
		log.Printf("Internal error parsing minimum startup.log version: %v", err)
		return false
	}

	return !v.LessThan(min)
}

func monitorStartupLog(appDir, version string) {
	if !owlcmsSupportsStartupLog(version) {
		// Older OWLCMS versions don't generate logs/startup.log; don't poll for it.
		// Keep UI consistent: show an informational startup area while we wait for port readiness.
		showStartupLogArea(i18n.T("StartupLog.Title"))
		setStartupLogText(i18n.T("StartupLog.NotGenerated", "OWLCMS "+version, GetPort()) + "\n")
		return
	}

	startupLogPath := filepath.Join(appDir, "logs", "startup.log")
	log.Printf("Monitoring for startup.log at: %s\n", startupLogPath)

	// Show the startup log area immediately
	showStartupLogArea(i18n.T("StartupLog.Title"))
	setStartupLogText(i18n.T("StartupLog.Waiting") + "\n")

	// For testing: simulate dummy data
	// Toggle this to true only when doing UI-only testing.
	const startupLogTestMode = false
	if startupLogTestMode {
		log.Println("Testing mode: generating dummy startup log data")
		setStartupLogText("=== OWLCMS Test Startup Log ===\n")

		// Generate dummy data for up to 60 seconds, every 5 seconds,
		// or stop early if the startup log area is closed.
		startupLogMu.Lock()
		stopCh := startupLogStopCh
		startupLogMu.Unlock()
		go func() {
			for i := range 12 {
				select {
				case <-stopCh:
					return
				default:
				}
				appendStartupLogText(fmt.Sprintf("[%02d:00] Initializing component %d...\n", i*5, i+1))
				select {
				case <-stopCh:
					return
				case <-time.After(5 * time.Second):
				}
			}
			appendStartupLogText("\n=== Startup dummy output complete (waiting for close/timeout) ===\n")
		}()
		return
	}

	// Real file monitoring
	// Check every 500ms for up to 60 seconds
	for range 120 {
		if _, err := os.Stat(startupLogPath); err == nil {
			log.Printf("Found startup.log, starting to tail it\n")
			// Tail the file for 60 seconds
			go tailStartupLog(startupLogPath)
			return
		}
		time.Sleep(500 * time.Millisecond)
	}

	log.Printf("startup.log not found after monitoring period\n")
	setStartupLogText(i18n.T("StartupLog.NotFound") + "\n")
}

func tailStartupLog(logPath string) {
	log.Printf("Tailing startup log: %s\n", logPath)
	startupLogMu.Lock()
	stopCh := startupLogStopCh
	startupLogMu.Unlock()

	file, err := os.Open(logPath)
	if err != nil {
		log.Printf("Failed to open startup.log: %v\n", err)
		return
	}
	defer file.Close()

	// Read initial content
	content, err := os.ReadFile(logPath)
	if err == nil {
		setStartupLogText(string(content))
	}

	// Monitor for changes for 60 seconds (or until OWLCMS becomes ready)
	startTime := time.Now()
	lastSize := int64(0)
	if stat, err := file.Stat(); err == nil {
		lastSize = stat.Size()
	}

	foundReady := false
	for {
		select {
		case <-stopCh:
			return
		default:
		}

		if time.Since(startTime) > 60*time.Second {
			log.Println("Stopping startup log tail after 60 seconds")
			break
		}

		// Check for new content
		if stat, err := os.Stat(logPath); err == nil {
			if stat.Size() > lastSize {
				// Read the entire file again
				content, err := os.ReadFile(logPath)
				if err == nil {
					contentStr := string(content)
					setStartupLogText(contentStr)
					lastSize = stat.Size()

					// Check if OWLCMS is ready
					if !foundReady && (strings.Contains(contentStr, "OWLCMS Ready.") || strings.Contains(contentStr, "owlcms Ready.")) {
						foundReady = true
						log.Println("Found 'OWLCMS Ready.' in startup log")
					}
				}
			}
		}

		if foundReady || startupReadyReported.Load() {
			break
		}

		time.Sleep(500 * time.Millisecond)
	}

	// If we didn't find "OWLCMS Ready." after timeout, show error dialog
	if !foundReady && !startupReadyReported.Load() {
		logsDir := filepath.Dir(logPath)
		fyne.Do(func() {
			dialog.ShowCustomConfirm(i18n.T("StartupLog.IssueTitle", "OWLCMS"), i18n.T("StartupLog.OpenFolder"), i18n.T("Common.Close"),
				widget.NewLabel(i18n.T("StartupLog.IssueText", "OWLCMS")),
				func(ok bool) {
					if ok {
						shared.OpenFileExplorer(logsDir)
					}
				}, mainWindow)
		})
		// Keep the log display visible so user can see what went wrong
	} else {
		// Close the startup log display only if startup was successful
		hideStartupLogArea()
	}
}
