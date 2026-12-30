package main

import (
	"bufio"
	"fmt"
	"image/color"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"controlpanel/firmata"
	"controlpanel/owlcms"
	"controlpanel/owlcms/javacheck"
	"controlpanel/shared"
	"controlpanel/shared/i18n"
	"controlpanel/tracker"
	"controlpanel/video"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

var exitInProgress bool
var controlPanelLogPath string

const (
	moduleOWLCMSPreference  = "modules.owlcms.visible"
	moduleTrackerPreference = "modules.tracker.visible"
	moduleFirmataPreference = "modules.firmata.visible"
	moduleVideoPreference   = "modules.video.visible"
)

type moduleVisibility struct {
	owlcms  bool
	tracker bool
	firmata bool
	video   bool
}

type myTheme struct {
	fyne.Theme
}

var checkboxOutlineIcon = fyne.NewStaticResource("checkbox-outline.svg", []byte(`
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">
	<rect x="2.5" y="2.5" width="19" height="19" rx="2" fill="none" stroke="currentColor" stroke-width="0.5"/>
</svg>`))

func newMyTheme() *myTheme {
	return &myTheme{Theme: theme.DefaultTheme()}
}

func (m myTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	if name == theme.ColorNameBackground {
		return color.White
	}
	if name == theme.ColorNameForeground {
		return color.Black
	}
	if name == theme.ColorNameShadow {
		return color.NRGBA{R: 0, G: 0, B: 0, A: 40}
	}
	if name == theme.ColorNameSuccess {
		// Much darker green for Firmata buttons
		return color.RGBA{R: 15, G: 80, B: 15, A: 255}
	}
	if name == theme.ColorNameError {
		// Much darker red for Firmata buttons
		return color.RGBA{R: 100, G: 10, B: 10, A: 255}
	}
	// The panel always renders with a light background, so resolve remaining
	// colors against the light variant regardless of the user preference.
	return m.Theme.Color(name, theme.VariantLight)
}

func (m myTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	if name == theme.IconNameCheckButton {
		return checkboxOutlineIcon
	}
	return m.Theme.Icon(name)
}

func getInstanceIdentity() (string, string) {
	instance := strings.TrimSpace(os.Getenv("CONTROLPANEL_INSTANCE"))
	if instance == "" {
		return "app.owlcms.controlpanel", "OWLCMS Control Panel"
	}

	return "app.owlcms.controlpanel." + instance, fmt.Sprintf("OWLCMS Control Panel (%s)", instance)
}

func hasInstalledVersions(installDir string) bool {
	entries, err := os.ReadDir(installDir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			return true
		}
	}
	return false
}

func loadModuleVisibility(preferences fyne.Preferences, defaults moduleVisibility) moduleVisibility {
	return moduleVisibility{
		owlcms:  preferences.BoolWithFallback(moduleOWLCMSPreference, defaults.owlcms),
		tracker: preferences.BoolWithFallback(moduleTrackerPreference, defaults.tracker),
		firmata: preferences.BoolWithFallback(moduleFirmataPreference, defaults.firmata),
		video:   preferences.BoolWithFallback(moduleVideoPreference, defaults.video),
	}
}

func saveModuleVisibility(preferences fyne.Preferences, visibility moduleVisibility) {
	preferences.SetBool(moduleOWLCMSPreference, visibility.owlcms)
	preferences.SetBool(moduleTrackerPreference, visibility.tracker)
	preferences.SetBool(moduleFirmataPreference, visibility.firmata)
	preferences.SetBool(moduleVideoPreference, visibility.video)
}

func main() {
	args := os.Args[1:]
	cliOptions := parseCLIOptions(args)
	replInvocation, replFound, replErr := parseREPLInvocation(args)
	cliOptionsErr := validateCLIOptions(args)
	if cliOptions.help {
		printUsage()
		return
	}
	if replErr != nil {
		fmt.Fprintf(os.Stderr, "command line: %v\n", replErr)
		os.Exit(1)
	}
	if cliOptionsErr != nil {
		fmt.Fprintf(os.Stderr, "command line: %v\n", cliOptionsErr)
		os.Exit(1)
	}
	if err := applyCLIInstanceOptions(cliOptions); err != nil {
		fmt.Fprintf(os.Stderr, "instance setup: %v\n", err)
		os.Exit(1)
	}
	if cliOptions.init {
		initializedInstance := strings.TrimSpace(os.Getenv("CONTROLPANEL_INSTANCE"))
		if initializedInstance == "" {
			initializedInstance = strings.TrimSpace(cliOptions.instanceArg)
		}
		fmt.Printf("Initialized instance %q\n", initializedInstance)
		fmt.Printf("control panel dir: %s\n", shared.GetControlPanelInstallDir())
		fmt.Printf("owlcms dir:        %s\n", shared.GetOwlcmsInstallDir())
		fmt.Printf("tracker dir:       %s\n", shared.GetTrackerInstallDir())
		fmt.Printf("runtime dir:       %s\n", shared.GetRuntimeDir())
		return
	}

	javacheck.InitJavaCheck(shared.GetOwlcmsInstallDir(), owlcms.GetTemurinVersion)

	// Set up logging to file (and stderr if available)
	controlPanelDir := shared.GetControlPanelInstallDir()
	_ = shared.EnsureDir0755(controlPanelDir) // ignore error, can't log yet
	controlPanelLogPath = filepath.Join(controlPanelDir, "control-panel.log")
	logFile, err := os.OpenFile(controlPanelLogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		// Fall back to stderr only if file open fails
		log.SetOutput(shared.NewLogPathShorteningWriter(os.Stderr))
	} else {
		// On Windows GUI apps without console, stderr may be invalid
		// Test if stderr is usable by checking if Stat succeeds
		stderrUsable := false
		if fi, err := os.Stderr.Stat(); err == nil && fi != nil {
			stderrUsable = true
		}
		if stderrUsable {
			multiWriter := io.MultiWriter(os.Stderr, logFile)
			log.SetOutput(shared.NewLogPathShorteningWriter(multiWriter))
		} else {
			log.SetOutput(shared.NewLogPathShorteningWriter(logFile))
		}
	}
	log.SetFlags(log.LstdFlags | log.Lmicroseconds | log.Llongfile)
	log.Printf("Starting OWLCMS Control Panel %s", shared.GetLauncherVersion())
	if err := applySavedLanguage(controlPanelDir); err != nil {
		log.Printf("Failed to read the saved language: %v", err)
	}

	if replFound {
		if err := runCommandLine(replInvocation); err != nil {
			log.Printf("ERROR: %v", err)
			fmt.Fprintf(os.Stderr, "%v\n", err)
			os.Exit(1)
		}
		return
	}

	if !displayAvailable() {
		log.Printf("No display available (DISPLAY and WAYLAND_DISPLAY are not set)")
		fallBackToCommandLine("no display is available")
		return
	}

	if err := runGUI(); err != nil {
		log.Printf("ERROR: %v", err)
		fallBackToCommandLine(err.Error())
	}
}

// runCommandLine runs the REPL, interactively or from a batch file.
func runCommandLine(invocation replInvocation) error {
	input := io.Reader(os.Stdin)
	if invocation.interactive {
		bufferedInput := bufio.NewReader(os.Stdin)
		checkRuntimesAtHeadlessStartup(bufferedInput, true, os.Stdout, os.Stderr)
		input = bufferedInput
	} else {
		checkRuntimesAtHeadlessStartup(nil, false, os.Stdout, os.Stderr)
	}
	return runREPL(invocation, replSession{}, input, os.Stdout, os.Stderr)
}

// fallBackToCommandLine enters the interactive REPL when the graphical
// interface cannot be used, typically on a Linux server without a desktop.
func fallBackToCommandLine(reason string) {
	fmt.Fprintf(os.Stderr, "The graphical interface is not available (%s).\n", reason)
	fmt.Fprintln(os.Stderr, "Starting the command-line interface; type help for the commands.")
	if err := runCommandLine(replInvocation{interactive: true}); err != nil {
		log.Printf("ERROR: %v", err)
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
}

// runGUI runs the Fyne application until it quits. Fyne panics when the
// display cannot be opened (GLFW fails to initialize and window creation then
// panics), so a panic is returned as an error to let the caller recover.
func runGUI() (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Graphical interface panic: %v\n%s", r, debug.Stack())
			err = fmt.Errorf("the window could not be created: %v", r)
		}
	}()

	configureProcessDPIAwareness()

	shared.NormalizeLocaleEnvironment()
	if err := i18n.TranslateFyne(); err != nil {
		log.Printf("Failed to translate the texts of Fyne: %v", err)
	}

	appID, windowTitle := getInstanceIdentity()
	a := app.NewWithID(appID)
	a.Settings().SetTheme(newMyTheme())
	w := a.NewWindow(windowTitle)
	initialWindowSize := fyne.NewSize(1000, 600)
	if !startControlPanelRuntimeGate(a, w, initialWindowSize, func() {
		startRuntimeGate(w, initialWindowSize, func() {
			startControlPanelUI(w, a, initialWindowSize)
		})
	}) {
		return nil
	}
	a.Run()
	return nil
}

// createWindowContent creates the menus and the tabs. It is called again to show them in another language; the tabs
// keep the display of the programs that are running.
func createWindowContent(w fyne.Window, a fyne.App) (*fyne.MainMenu, *container.AppTabs) {
	// Create tab contents - owlcms.CreateTab handles its own initialization
	owlcmsTabContent := owlcms.CreateTab(w, a)
	trackerTabContent := tracker.CreateTab(w)
	firmataTabContent := firmata.CreateTab(w)
	videoTabContent := video.CreateTab(w)
	owlcmsTab := container.NewTabItem("OWLCMS", owlcmsTabContent)
	trackerTab := container.NewTabItem("Tracker", trackerTabContent)
	firmataTab := container.NewTabItem(i18n.T("Module.Devices"), firmataTabContent)
	videoTab := container.NewTabItem(i18n.T("Module.Video"), videoTabContent)
	mainContent := container.NewAppTabs()

	// Refresh tracker version list when its tab is selected (to update OWLCMS version warning)
	mainContent.OnSelected = func(tab *container.TabItem) {
		if tab == trackerTab {
			tracker.OnTabSelected()
		}
	}

	selection := loadModuleVisibility(a.Preferences(), moduleVisibility{
		owlcms:  true,
		tracker: hasInstalledVersions(tracker.GetInstallDir()),
		firmata: hasInstalledVersions(firmata.GetInstallDir()),
		video:   hasInstalledVersions(video.GetInstallDir()),
	})
	var modulesMenu *fyne.Menu
	// whether the module of each item of the menu is shown
	moduleItems := map[*fyne.MenuItem]*bool{}
	refreshTabs := func() {
		visible := make([]*container.TabItem, 0, 4)
		if selection.owlcms {
			visible = append(visible, owlcmsTab)
		}
		if selection.tracker {
			visible = append(visible, trackerTab)
		}
		if selection.firmata {
			visible = append(visible, firmataTab)
		}
		if selection.video {
			visible = append(visible, videoTab)
		}
		if len(visible) == 0 {
			selection.owlcms = true
			visible = append(visible, owlcmsTab)
		}
		mainContent.SetItems(visible)
		mainContent.Select(visible[0])
		for _, item := range modulesMenu.Items {
			item.Checked = *moduleItems[item]
		}
		modulesMenu.Refresh()
	}
	newModuleItem := func(label string, selected *bool) *fyne.MenuItem {
		item := fyne.NewMenuItem(label, func() {
			*selected = !*selected
			refreshTabs()
			saveModuleVisibility(a.Preferences(), selection)
		})
		moduleItems[item] = selected
		return item
	}
	modulesMenu = fyne.NewMenu(i18n.T("Menu.Modules"),
		newModuleItem("OWLCMS", &selection.owlcms),
		newModuleItem("Tracker", &selection.tracker),
		newModuleItem(i18n.T("Module.Devices"), &selection.firmata),
		newModuleItem(i18n.T("Module.Video"), &selection.video),
	)
	refreshTabs()

	mainMenu := setupMenus(w, modulesMenu, func() {
		selected := mainContent.SelectedIndex()
		menu, tabs := createWindowContent(w, a)
		tabs.SelectIndex(selected)
		w.SetContent(withInWindowMainMenu(menu, tabs))
	})
	return mainMenu, mainContent
}

// withInWindowMainMenu adds the menu to the content where it appears outside the window.
func withInWindowMainMenu(mainMenu *fyne.MainMenu, content fyne.CanvasObject) fyne.CanvasObject {
	if shared.GetGoos() != "darwin" {
		return content
	}
	return container.NewBorder(createInWindowMainMenu(mainMenu), nil, nil, nil, content)
}

func startControlPanelUI(w fyne.Window, a fyne.App, initialWindowSize fyne.Size) {
	// Setup menus before content so Fyne initializes the menu canvas before
	// the first content layout pass.
	mainMenu, mainContent := createWindowContent(w, a)

	// Create dummy/loading content with the correct sizing to anchor window dimensions upfront
	dummyBackground := canvas.NewRectangle(color.Transparent)
	dummyBackground.SetMinSize(initialWindowSize)
	dummyLabel := widget.NewLabelWithStyle(i18n.T("Common.PleaseWait"), fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	dummyContent := container.NewStack(dummyBackground, dummyLabel)

	// Combine into a stack so that dummyContent is initially visible, layout doesn't break,
	// and we avoid swapping the root content in a way that causes rendering failures.
	mainContent.Hide()
	rootContainer := container.NewStack(dummyContent, mainContent)
	w.SetContent(withInWindowMainMenu(mainMenu, rootContainer))

	// Show installed modules popup
	// Query the actual install directories from each package
	owlp := owlcms.GetInstallDir()
	tp := tracker.GetInstallDir()
	fp := firmata.GetInstallDir()
	vp := video.GetInstallDir()

	mods := shared.DetectInstalledModules(owlp, tp, fp, vp)

	owlcmsCheck := widget.NewCheck("OWLCMS", nil)
	owlcmsCheck.SetChecked(mods.OWLCMS)
	trackerCheck := widget.NewCheck("Tracker", nil)
	trackerCheck.SetChecked(mods.Tracker)
	firmataCheck := widget.NewCheck("Firmata", nil)
	firmataCheck.SetChecked(mods.Firmata)
	videoCheck := widget.NewCheck("Video", nil)
	videoCheck.SetChecked(mods.Video)
	checks := container.NewVBox(owlcmsCheck, trackerCheck, firmataCheck, videoCheck)

	// The initial installed-modules popup is kept in code for future use
	// but is not shown by default. To re-enable, call `dialog.ShowCustom(...)`.
	_ = checks // keep variable referenced

	// Set up signal handling
	setupSignalHandling()

	// Setup cleanup on exit
	setupCleanupOnExit(w)

	setInitialWindowGeometry(w, initialWindowSize)
	w.Show()
	// Re-apply Resize after Show so that GLFW/Fyne can compute window geometry with resolved DPI scaling
	w.Resize(initialWindowSize)

	// Keep dummy content visible for a brief moment to let OS DPI scaling/framebuffer sync settle,
	// then transition smoothly to main tab menu without causing layout artifacts
	time.AfterFunc(150*time.Millisecond, func() {
		fyne.Do(func() {
			dummyContent.Hide()
			mainContent.Show()
			rootContainer.Refresh()
		})
	})

	// Check for updates after the main window is shown and sized
	go owlcms.CheckForUpdates(w, false)
	scheduleStartupRepaint(w)
	scheduleWindowDiagnostics(w)
}

func setInitialWindowGeometry(w fyne.Window, size fyne.Size) {
	// This is the earliest point where Fyne has both the real main menu and
	// the real root content, so Resize can record the intended canvas geometry
	// before Show starts GLFW native window creation.
	logFyneWindowDiagnostics("before-initial-geometry", w)
	w.Resize(size)
	logFyneWindowDiagnostics("after-initial-geometry", w)
}

func scheduleStartupRepaint(w fyne.Window) {
	for _, delay := range []time.Duration{250 * time.Millisecond, time.Second} {
		time.AfterFunc(delay, func() {
			fyne.Do(func() {
				log.Printf("window diagnostics [startup-repaint-%s]: refreshing Fyne content and native window", delay)
				if content := w.Content(); content != nil {
					content.Refresh()
					w.Canvas().Refresh(content)
				}
				forceNativeWindowRedraw(w)
				logWindowDiagnostics(fmt.Sprintf("startup-repaint-%s", delay), w)
			})
		})
	}
}

func logFyneWindowDiagnostics(label string, w fyne.Window) {
	canvasSize := w.Canvas().Size()
	contentSize := fyne.Size{}
	contentPos := fyne.Position{}
	if content := w.Content(); content != nil {
		contentSize = content.Size()
		contentPos = content.Position()
	}
	menuCount := 0
	if menu := w.MainMenu(); menu != nil {
		menuCount = len(menu.Items)
	}
	log.Printf(
		"window diagnostics [%s]: fyne canvas=%0.2fx%0.2f contentPos=%0.2f,%0.2f content=%0.2fx%0.2f contentBR=%0.2f,%0.2f mainMenuItems=%d",
		label,
		canvasSize.Width,
		canvasSize.Height,
		contentPos.X,
		contentPos.Y,
		contentSize.Width,
		contentSize.Height,
		contentPos.X+contentSize.Width,
		contentPos.Y+contentSize.Height,
		menuCount,
	)
}

func scheduleWindowDiagnostics(w fyne.Window) {
	for _, delay := range []time.Duration{250 * time.Millisecond, time.Second, 3 * time.Second} {
		time.AfterFunc(delay, func() {
			fyne.Do(func() {
				logWindowDiagnostics(fmt.Sprintf("post-show-%s", delay), w)
			})
		})
	}
}

func anyDaemonRunning() bool {
	return owlcms.IsRecoveredDaemonRunning() || tracker.IsRecoveredDaemonRunning()
}

func closableProgramNames() []string {
	programs := make([]string, 0, 4)
	if owlcms.IsLocalProcessRunning() {
		programs = append(programs, "OWLCMS")
	}
	if tracker.IsLocalProcessRunning() {
		programs = append(programs, "Tracker")
	}
	if firmata.IsRunning() {
		programs = append(programs, "Firmata")
	}
	if video.IsRunning() {
		programs = append(programs, i18n.T("Module.Video"))
	}
	return programs
}

func recoveredDaemonProgramNames() []string {
	programs := make([]string, 0, 2)
	if owlcms.IsRecoveredDaemonRunning() {
		programs = append(programs, "OWLCMS")
	}
	if tracker.IsRecoveredDaemonRunning() {
		programs = append(programs, "Tracker")
	}
	return programs
}

func anyClosableProgramRunning() bool {
	return len(closableProgramNames()) > 0
}

func joinProgramNames(programs []string) string {
	switch len(programs) {
	case 0:
		return ""
	case 1:
		return programs[0]
	default:
		return i18n.T("Common.And", strings.Join(programs[:len(programs)-1], ", "), programs[len(programs)-1])
	}
}

func stopClosableRunningProcesses(w fyne.Window) {
	if owlcms.IsLocalProcessRunning() {
		owlcms.StopRunningProcess(w)
		// not left to the end of the OWLCMS stop: the window closes before that
		if err := owlcms.StopBuiltinTracker(); err != nil {
			log.Printf("Failed to stop the built-in tracker: %v", err)
		}
	}
	if tracker.IsLocalProcessRunning() {
		tracker.StopRunningProcess(w)
	}
	firmata.StopRunningProcess(w)
	video.StopRunningProcess(w)
}

func stopClosableRunningProcessesForSignal() {
	if owlcms.IsLocalProcessRunning() {
		log.Println("Signal cleanup: forcefully stopping OWLCMS process")
		owlcms.HandleSignalCleanup()
	}
	if tracker.IsLocalProcessRunning() {
		log.Println("Signal cleanup: forcefully stopping Tracker process")
		tracker.HandleSignalCleanup()
	}
	if firmata.IsRunning() {
		log.Println("Signal cleanup: forcefully stopping Firmata process")
		firmata.HandleSignalCleanup()
	}
	if video.IsRunning() {
		log.Println("Signal cleanup: forcefully stopping Video process")
		video.HandleSignalCleanup()
	}
}

func cleanupJavaVersions(w fyne.Window) {
	dialog.ShowConfirm(
		"Cleanup Java Versions",
		"This will:\n• Scan env.properties files to find the highest required Java version\n• Download and install that version if not present\n• Remove all older Java versions from the control panel\n• Remove all legacy Java installations from owlcms and firmata directories\n\nContinue?",
		func(confirm bool) {
			if !confirm {
				return
			}

			// Create a status label for progress updates
			statusLabel := widget.NewLabel("Scanning for Java versions...")
			progressDialog := dialog.NewCustom("Cleaning Up Java", "Close", statusLabel, w)
			progressDialog.Show()

			// Run cleanup in goroutine to allow UI updates
			go func() {
				// Pass legacy directories for bundled cleanup, but scanning happens in control panel
				removed, err := shared.CleanupObsoleteJavaVersions(owlcms.GetInstallDir(), firmata.GetInstallDir(), statusLabel, w)
				fyne.Do(func() {
					showCleanupResult(progressDialog, removed, err, "No obsolete Java versions found.", w)
				})
			}()
		},
		w,
	)
}

func cleanupNodeVersions(w fyne.Window) {
	dialog.ShowConfirm(
		"Cleanup Node.js Versions",
		"This will:\n• Keep only the latest Node.js version in the control panel\n• Remove all older Node.js versions from the control panel\n• Remove all bundled Node.js from tracker version directories\n\nContinue?",
		func(confirm bool) {
			if !confirm {
				return
			}

			// Create a status label for progress updates
			statusLabel := widget.NewLabel("Scanning for Node.js versions...")
			progressDialog := dialog.NewCustom("Cleaning Up Node.js", "Close", statusLabel, w)
			progressDialog.Show()

			// Run cleanup in goroutine to allow UI updates
			go func() {
				removed, err := shared.CleanupObsoleteNodeVersions(statusLabel, w)
				fyne.Do(func() {
					showCleanupResult(progressDialog, removed, err, "No obsolete Node.js versions found.", w)
				})
			}()
		},
		w,
	)
}

func showCleanupResult(progressDialog dialog.Dialog, removed []string, err error, nothingRemovedMessage string, w fyne.Window) {
	progressDialog.Hide()

	if err != nil {
		dialog.ShowError(fmt.Errorf("cleanup failed: %w", err), w)
		return
	}

	if len(removed) == 0 {
		dialog.ShowInformation("Cleanup Complete", nothingRemovedMessage, w)
		return
	}

	var message strings.Builder
	message.WriteString("Cleanup results:\n\n")
	for _, v := range removed {
		message.WriteString("• ")
		message.WriteString(v)
		message.WriteString("\n")
	}
	dialog.ShowInformation("Cleanup Complete", message.String(), w)
}

func requestExit(w fyne.Window) {
	if exitInProgress {
		return
	}

	daemonPrograms := recoveredDaemonProgramNames()
	closablePrograms := closableProgramNames()
	message := i18n.T("Exit.Question")
	confirmText := i18n.T("Exit.Exit")
	if len(daemonPrograms) > 0 && len(closablePrograms) > 0 {
		message = i18n.T("Exit.ContinueRunning", joinProgramNames(daemonPrograms)) + " " + i18n.T("Exit.WillStop", joinProgramNames(closablePrograms))
		confirmText = i18n.T("Exit.StopAndExit")
	} else if len(daemonPrograms) > 0 {
		message = i18n.T("Exit.ContinueRunning", joinProgramNames(daemonPrograms))
	} else if len(closablePrograms) > 0 {
		message = i18n.T("Exit.WillStop", joinProgramNames(closablePrograms))
		confirmText = i18n.T("Exit.StopAndExit")
	}

	confirmDialog := dialog.NewConfirm(
		i18n.T("Exit.Title"),
		message,
		func(confirm bool) {
			if !confirm {
				return
			}

			exitInProgress = true
			if len(closablePrograms) > 0 {
				log.Printf("Exiting launcher - stopping %s", joinProgramNames(closablePrograms))
				stopClosableRunningProcesses(w)
			}
			if len(daemonPrograms) > 0 {
				log.Printf("Exiting launcher - leaving %s running in background", joinProgramNames(daemonPrograms))
			}

			// Avoid re-triggering our close intercept (especially when Quit is from the menu).
			w.SetCloseIntercept(nil)
			w.Close()
		},
		w,
	)
	confirmDialog.SetConfirmText(confirmText)
	confirmDialog.SetDismissText(i18n.T("Fyne.Cancel"))
	confirmDialog.Show()
}

// setupMenus sets up the application menu bar.
func setupMenus(w fyne.Window, modulesMenu *fyne.Menu, redraw func()) *fyne.MainMenu {
	quitItem := fyne.NewMenuItem(i18n.T("Menu.Quit"), func() {
		requestExit(w)
	})
	// Fyne adds its own item, which exits without confirmation, unless the last
	// item is marked or has the label that Fyne uses in the language of the system.
	quitItem.IsQuit = true
	fileMenu := fyne.NewMenu(
		i18n.T("Menu.File"),
		fyne.NewMenuItem(i18n.T("Menu.OpenInstallDirectory"), func() {
			controlPanelDir := shared.GetControlPanelInstallDir()
			if err := shared.OpenFile(controlPanelDir); err != nil {
				shared.ShowError(i18n.Error("Error.OpenDirectory", err), w)
			}
		}),
		fyne.NewMenuItem(i18n.T("Menu.UpdateJava"), func() {
			runJavaUpdateFromMenu(w)
		}),
		// fyne.NewMenuItem("Cleanup Obsolete Node.js Versions", func() {
		// 	cleanupNodeVersions(w)
		// }),
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem(i18n.T("Menu.Refresh"), func() {
			owlcms.RefreshVersionList(w)
			tracker.RefreshVersionList(w)
			firmata.RefreshVersionList(w)
			video.RefreshVersionList(w)
		}),
		fyne.NewMenuItemSeparator(),
		quitItem,
	)
	helpMenu := fyne.NewMenu(i18n.T("Menu.Help"),
		fyne.NewMenuItem(i18n.T("Menu.Documentation"), func() {
			linkURL, _ := url.Parse("https://owlcms.github.io/prereleases/#/010-RunningLocally/010-LocalControlPanel")
			link := widget.NewHyperlink(i18n.T("Documentation.Link"), linkURL)
			dialog.ShowCustom(i18n.T("Menu.Documentation"), i18n.T("Common.Close"), link, w)
		}),
		fyne.NewMenuItem(i18n.T("Menu.ShowLog"), func() {
			if controlPanelLogPath == "" {
				shared.ShowError(i18n.Error("Log.NotAvailable"), w)
				return
			}
			if _, err := os.Stat(controlPanelLogPath); os.IsNotExist(err) {
				shared.ShowError(i18n.Error("Log.NotFound", controlPanelLogPath), w)
				return
			}
			if err := shared.OpenFile(controlPanelLogPath); err != nil {
				shared.ShowError(i18n.Error("Error.OpenFile", err), w)
			}
		}),
		fyne.NewMenuItem(i18n.T("Menu.CheckForUpdates"), func() {
			// Show confirmation dialog when checking from menu
			go owlcms.CheckForUpdates(w, true)
		}),
		fyne.NewMenuItem(i18n.T("Menu.About"), func() {
			dialog.ShowInformation(i18n.T("Menu.About"), i18n.T("About.Version", shared.GetLauncherVersion()), w)
		}),
	)
	menu := fyne.NewMainMenu(fileMenu, modulesMenu, createLanguageMenu(w, redraw), helpMenu)
	w.SetMainMenu(menu)
	return menu
}

// createInWindowMainMenu mirrors the native menu bar for platforms where it
// appears outside the application window.
func createInWindowMainMenu(mainMenu *fyne.MainMenu) fyne.CanvasObject {
	buttons := make([]fyne.CanvasObject, 0, len(mainMenu.Items))
	for _, menu := range mainMenu.Items {
		buttons = append(buttons, shared.CreateMenuBarButton(menu.Label, menu.Items))
	}

	return container.NewVBox(container.NewHBox(buttons...), widget.NewSeparator())
}

// setupCleanupOnExit sets up cleanup when the window is closed
func setupCleanupOnExit(w fyne.Window) {
	w.SetCloseIntercept(func() {
		if exitInProgress {
			// Allow close to proceed without re-confirming.
			w.SetCloseIntercept(nil)
			w.Close()
			return
		}

		// Check if any program is running
		requestExit(w)
	})
}

// setupSignalHandling sets up OS signal handlers for graceful shutdown
func setupSignalHandling() {
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	if shared.GetGoos() == "linux" {
		signal.Notify(sigChan, syscall.SIGHUP)
	}

	go func() {
		sig := <-sigChan
		log.Printf("Signal %v caught, cleaning up.\n", sig)

		// Start a hard exit timer in case cleanup hangs
		go func() {
			time.Sleep(5 * time.Second)
			log.Println("Cleanup timeout reached, forcing exit...")
			os.Exit(1)
		}()

		if anyClosableProgramRunning() {
			log.Printf("Stopping %s due to signal...", joinProgramNames(closableProgramNames()))
			stopClosableRunningProcessesForSignal()
			log.Println("Closable processes stopped.")
		}
		if anyDaemonRunning() {
			log.Printf("Leaving %s running after terminal signal", joinProgramNames(recoveredDaemonProgramNames()))
		}

		log.Println("Exiting Control Panel...")
		os.Exit(0)
	}()
}

type runningModuleProcess struct {
	Label        string
	Version      string
	PID          int
	Port         string
	Source       string
	MetadataPath string
	PIDFilePath  string
}

func resolveRunningModuleProcess(label, metadataPath, pidFilePath, port, fallbackVersion string) (*runningModuleProcess, error) {
	if label == "owlcms" {
		// OWLCMS is identified by the process listening on its port, never by a recorded PID.
		running, err := owlcms.FindRunningOwlcms()
		if err != nil || running == nil {
			return nil, err
		}
		version := running.Version
		if version == "" {
			version = fallbackVersion
		}
		return &runningModuleProcess{
			Label:        label,
			Version:      version,
			PID:          int(running.Assessment.Listener.PID),
			Port:         running.Port,
			Source:       "port listener",
			MetadataPath: metadataPath,
			PIDFilePath:  pidFilePath,
		}, nil
	}

	if meta, running := shared.CheckDaemonRunning(metadataPath); running {
		return &runningModuleProcess{
			Label:        label,
			Version:      meta.Version,
			PID:          meta.PID,
			Port:         meta.Port,
			Source:       "runtime metadata",
			MetadataPath: metadataPath,
			PIDFilePath:  pidFilePath,
		}, nil
	}

	_ = shared.ClearRuntimeMetadata(metadataPath)

	pid, source, err := shared.ResolvePIDFromFileOrPort(pidFilePath, port)
	if err != nil {
		return nil, err
	}
	if pid == 0 {
		return nil, nil
	}

	return &runningModuleProcess{
		Label:        label,
		Version:      fallbackVersion,
		PID:          pid,
		Port:         port,
		Source:       source,
		MetadataPath: metadataPath,
		PIDFilePath:  pidFilePath,
	}, nil
}

// stopHeadlessDaemons stops running OWLCMS and/or Tracker modules from the command line.
func stopHeadlessDaemons(stopOwlcms, stopTracker bool) error {
	var failed bool

	if stopOwlcms {
		if err := owlcms.InitEnv(); err != nil {
			log.Printf("ERROR: failed to load owlcms environment: %v", err)
			fmt.Fprintf(os.Stderr, "owlcms: failed to load environment: %v\n", err)
			failed = true
		} else {
			failed = stopOneModule("owlcms", owlcms.RuntimeMetadataPath(), owlcms.PIDFilePath(), owlcms.GetPort(), owlcms.GetLastRunVersion()) || failed
		}
	}

	if stopTracker {
		if err := tracker.InitEnv(); err != nil {
			log.Printf("ERROR: failed to load tracker environment: %v", err)
			fmt.Fprintf(os.Stderr, "tracker: failed to load environment: %v\n", err)
			failed = true
		} else {
			failed = stopOneModule("tracker", tracker.RuntimeMetadataPath(), tracker.PIDFilePath(), tracker.GetPort(), tracker.GetLastRunVersion()) || failed
		}
	}

	if failed {
		return fmt.Errorf("failed to stop one or more modules")
	}
	return nil
}

// stopOneModule stops a single module identified by runtime metadata, PID file, or configured port.
// Returns true on failure.
func stopOneModule(label, metadataPath, pidFilePath, port, fallbackVersion string) bool {
	running, err := resolveRunningModuleProcess(label, metadataPath, pidFilePath, port, fallbackVersion)
	if err != nil {
		log.Printf("ERROR: failed to resolve %s process: %v", label, err)
		fmt.Fprintf(os.Stderr, "%s: failed to resolve running process: %v\n", label, err)
		return true
	}
	if running == nil {
		log.Printf("%s is not running", label)
		fmt.Printf("%s is not running\n", label)
		if label == "owlcms" {
			// left behind when OWLCMS ended by itself
			if err := owlcms.StopBuiltinTracker(); err != nil {
				log.Printf("Failed to stop the built-in tracker: %v", err)
			}
		}
		_ = shared.ClearRuntimeMetadata(metadataPath)
		return false
	}

	versionText := strings.TrimSpace(running.Version)
	if versionText == "" {
		versionText = "unknown version"
	}

	log.Printf("Stopping %s %s (PID %d, port %s, source %s)...", label, versionText, running.PID, running.Port, running.Source)
	fmt.Printf("Stopping %s %s (PID %d)...\n", label, versionText, running.PID)

	var stopErr error
	if label == "owlcms" {
		_, stopErr = owlcms.StopRunningOwlcms()
	} else {
		stopErr = shared.StopPIDFileOrPortProcess(pidFilePath, running.Port)
	}
	if stopErr != nil {
		log.Printf("ERROR: failed to stop %s PID %d on port %s: %v", label, running.PID, running.Port, stopErr)
		fmt.Fprintf(os.Stderr, "%s: failed to stop PID %d on port %s: %v\n", label, running.PID, running.Port, stopErr)
		return true
	}

	_ = shared.ClearRuntimeMetadata(metadataPath)
	log.Printf("%s %s (PID %d) stopped", label, versionText, running.PID)
	fmt.Printf("%s %s stopped\n", label, versionText)
	return false
}
