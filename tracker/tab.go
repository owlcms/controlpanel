package tracker

import (
	"controlpanel/shared/i18n"
	"image/color"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"controlpanel/shared"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

var (
	installDir = getInstallDir()
	// TEMPORARY TEST FLAG: when true, treat Tracker as not installed.
	// Keep variable for testing; default to false to use real detection.
	forceUninstalledTracker   = false
	currentProcess            *exec.Cmd
	currentVersion            string
	statusLabel               *widget.Label
	stopButton                *widget.Button
	versionContainer          *fyne.Container
	stopContainer             *fyne.Container
	singleOrMultiVersionLabel *widget.Label
	downloadContainer         *fyne.Container
	downloadsShown            bool
	urlLink                   *widget.Hyperlink
	appDirLink                *widget.Hyperlink
	tailLogLink               *widget.Hyperlink
	mainWindow                fyne.Window
	killedByUs                bool
	topInstallContent         *fyne.Container
	topVersionContent         *fyne.Container
	topRunContent             *fyne.Container
	topModeStack              *fyne.Container
)

// IsRunning returns true if Tracker is currently running
func IsRunning() bool {
	return currentProcess != nil || activeRuntime != nil
}

// IsLocalProcessRunning returns true when the running process should stop with this control panel.
func IsLocalProcessRunning() bool {
	return currentProcess != nil || (activeRuntime != nil && !activeRuntime.Daemon)
}

// IsRecoveredDaemonRunning returns true when the UI reattached to an existing daemon process.
func IsRecoveredDaemonRunning() bool {
	return currentProcess == nil && activeRuntime != nil && activeRuntime.Daemon
}

// OnTabSelected is called when the Tracker tab is selected.
// It refreshes the version list to update the OWLCMS version warning.
func OnTabSelected() {
	if mainWindow != nil && versionContainer != nil && len(getAllInstalledVersions()) > 0 {
		// If tracker is running, don't show the version list
		if IsRunning() {
			return
		}
		recomputeVersionList(mainWindow)
	}
}

// StopRunningProcess stops the running Tracker process
func StopRunningProcess(w fyne.Window) {
	if currentProcess != nil && currentProcess.Process != nil {
		log.Println("Stopping Tracker process")
		stopProcess(currentVersion, stopButton, downloadContainer, versionContainer, statusLabel, w)
		return
	}

	if activeRuntime != nil {
		log.Println("Stopping attached Tracker process")
		stopProcess(currentVersion, stopButton, downloadContainer, versionContainer, statusLabel, w)
	}
}

// HandleSignalCleanup handles cleanup when the application receives a signal
func HandleSignalCleanup() {
	if currentProcess != nil && currentProcess.Process != nil {
		pid := currentProcess.Process.Pid
		log.Printf("Forcefully stopping Tracker (PID: %d)...\n", pid)
		killedByUs = true
		// Use direct kill for fast cleanup
		if err := shared.ForcefullyKillPID(pid); err != nil {
			log.Printf("Failed to kill Tracker process %d: %v\n", pid, err)
		} else {
			log.Printf("Tracker process %d killed\n", pid)
		}
		currentProcess = nil
		clearRuntimeState()
		releaseTrackerLock()
		return
	}

	if activeRuntime != nil {
		killedByUs = true
		if err := shared.ForcefullyKillPID(activeRuntime.PID); err != nil {
			log.Printf("Failed to kill attached Tracker process %d: %v\n", activeRuntime.PID, err)
		}
		clearRuntimeState()
		releaseTrackerLock()
	}
}

// createRunningDisplay creates what the tab shows about a started Tracker. It is created once: when the tab is created
// again in another language, the launch or the stop that is under way still uses it.
func createRunningDisplay(w fyne.Window) {
	// Create stop button and status label
	stopButton = widget.NewButtonWithIcon(i18n.T("Common.Stop"), theme.CancelIcon(), nil)
	stopButton.Importance = widget.SuccessImportance // Dark green, matching Firmata
	statusLabel = widget.NewLabel("")
	statusLabel.Wrapping = fyne.TextWrapWord

	// Create URL hyperlink
	urlLink = widget.NewHyperlink("", nil)
	urlLink.Hide()

	// App directory + log tail links (shown when running)
	appDirLink = widget.NewHyperlink("", nil)
	appDirLink.Hide()
	tailLogLink = widget.NewHyperlink("", nil)
	tailLogLink.Hide()

	stopContainer = container.NewVBox(widget.NewSeparator(), stopButton, statusLabel, urlLink, appDirLink, tailLogLink)

	// Configure stop button behavior (confirm before stopping)
	stopButton.OnTapped = func() {
		log.Println("Stop button tapped")
		confirmDialog := dialog.NewConfirm(
			i18n.T("Program.ConfirmStop"),
			i18n.T("Program.ConfirmStopText", "Tracker"),
			func(confirm bool) {
				if confirm {
					stopProcess(currentVersion, stopButton, downloadContainer, versionContainer, statusLabel, w)
				}
			},
			w,
		)
		confirmDialog.SetConfirmText(i18n.T("Common.Stop"))
		confirmDialog.SetDismissText(i18n.T("Fyne.Cancel"))
		confirmDialog.Show()
	}
	stopButton.Hide()
	stopContainer.Hide()
}

// CreateTab creates and returns the Tracker tab content. It is called again to show the tab in another language.
func CreateTab(w fyne.Window) *fyne.Container {
	// Store main window reference
	mainWindow = w

	log.Println("Creating Tracker tab content")
	if err := InitEnv(); err != nil {
		log.Printf("Failed to initialize Tracker environment: %v", err)
		shared.ShowError(i18n.Error("Error.Load", err), w)
	}

	if stopContainer == nil {
		createRunningDisplay(w)
	}

	// Create containers
	downloadContainer = container.NewVBox()
	versionContainer = container.NewStack()

	// Initialize download titles
	updateTitle = widget.NewRichTextFromMarkdown("")
	updateTitleContainer = container.NewHBox(updateTitle)
	downloadButtonTitle = widget.NewHyperlink(i18n.T("Tab.InstallAdditional"), nil)
	downloadButtonTitle.OnTapped = func() {
		if !downloadsShown {
			ShowDownloadables()
		} else {
			HideDownloadables()
		}
	}
	singleOrMultiVersionLabel = widget.NewLabel("")

	// Create menu bar
	menuBar := createMenuBar(w)

	// Add small spacer under the menu bar to increase top area
	topSpacer := canvas.NewRectangle(color.Transparent)
	topSpacer.SetMinSize(fyne.NewSize(1, 8))
	installTopSpacer := canvas.NewRectangle(color.Transparent)
	installTopSpacer.SetMinSize(fyne.NewSize(1, 8))

	topInstallContent = container.NewVBox(createInstallMenuBar(w), installTopSpacer)
	topVersionContent = container.NewVBox(menuBar, topSpacer)
	topRunContent = container.NewVBox(stopContainer)
	topModeStack = container.NewStack(topInstallContent, topVersionContent, topRunContent)

	mainContent := container.NewBorder(
		topModeStack,
		downloadContainer, // Bottom
		nil,               // Left
		nil,               // Right
		versionContainer,  // Center (expands to fill space)
	)
	if IsRunning() {
		redrawRunningDisplay()
		return mainContent
	}
	statusLabel.SetText(i18n.T("Tab.CheckingInstallation"))
	statusLabel.Refresh()
	statusLabel.Show()
	stopContainer.Show()

	// If the installation directory does not exist, reset the tab to explanation mode
	if forceUninstalledTracker || func() bool { _, err := os.Stat(installDir); return os.IsNotExist(err) }() {
		resetToExplainMode()
		return mainContent
	}

	// Start initialization in a goroutine for installed case
	go initializeTab(w)

	return mainContent
}

func showInstallMode() {
	if topInstallContent != nil {
		topInstallContent.Show()
	}
	if topVersionContent != nil {
		topVersionContent.Hide()
	}
	if topRunContent != nil {
		topRunContent.Hide()
	}
	if stopContainer != nil {
		stopContainer.Hide()
	}
	if versionContainer != nil {
		versionContainer.Show()
		versionContainer.Refresh()
	}
	if downloadContainer != nil {
		downloadContainer.Hide()
		downloadContainer.Refresh()
	}
}

func showVersionListMode() {
	if topInstallContent != nil {
		topInstallContent.Hide()
	}
	if topVersionContent != nil {
		topVersionContent.Show()
	}
	if topRunContent != nil {
		topRunContent.Hide()
	}
	if stopContainer != nil {
		stopContainer.Hide()
	}
	if versionContainer != nil {
		versionContainer.Show()
		versionContainer.Refresh()
	}
	if downloadContainer != nil {
		downloadContainer.Show()
		downloadContainer.Refresh()
	}
}

// redrawRunningDisplay shows the running Tracker after the tab was created again. The texts of a Tracker that is
// starting are left as they are: they change when it is ready.
func redrawRunningDisplay() {
	setTrackerTabModeRunning()
	if activeRuntime != nil && urlLink.Visible() {
		restoreTrackerRunningUI(currentVersion, activeRuntime.Port, activeRuntime.PID)
	}
}

func setTrackerTabModeRunning() {
	if topInstallContent != nil {
		topInstallContent.Hide()
	}
	if topVersionContent != nil {
		topVersionContent.Hide()
	}
	if topRunContent != nil {
		topRunContent.Show()
	}
	if stopContainer != nil {
		stopContainer.Show()
		stopContainer.Refresh()
	}
	if versionContainer != nil {
		versionContainer.Hide()
	}
	if downloadContainer != nil {
		downloadContainer.Hide()
		downloadContainer.Refresh()
	}
}

func createOptionsMenu(w fyne.Window) *widget.Button {
	setPortItem := fyne.NewMenuItem(i18n.T("Tab.DefaultPort"), func() {
		showPortNumberDialog(w)
	})
	sharedKeyItem := fyne.NewMenuItem(i18n.T("Key.DefaultTitle"), func() {
		showSharedKeyDialog(w, "")
	})
	return shared.CreateMenuButton(i18n.T("Common.Options"), []*fyne.MenuItem{setPortItem, sharedKeyItem})
}

// showSharedKeyDialog edits the default key when version is empty, otherwise the key of that version.
func showSharedKeyDialog(w fyne.Window, version string) {
	var keyEntry *widget.Entry
	var keyRow fyne.CanvasObject
	var keyOverride *shared.SharedKeyOverride
	var enabledCheck *widget.Check
	var extra []fyne.CanvasObject
	title := i18n.T("Key.DefaultTitle")
	if version == "" {
		savedKey, loadErr := GetDefaultSharedKey()
		var keyNotice *widget.Label
		keyEntry, keyRow, keyNotice = shared.NewClearableSharedKeyField(savedKey, loadErr, "default Tracker")
		keyEntry.SetPlaceHolder(i18n.T("Key.Optional"))
		enabledCheck = widget.NewCheck(i18n.T("Key.UseOnNew"), nil)
		enabledCheck.SetChecked(GetDefaultSharedKeyEnabled())
		extra = []fyne.CanvasObject{keyNotice}
	} else {
		title = i18n.T("Key.Title")
		ownKey, hasOwnKey, ownKeyErr := GetOwnSharedKeyForRelease(version)
		defaultKey, _ := GetDefaultSharedKey()
		keyOverride = shared.NewSharedKeyOverride(ownKey, hasOwnKey, ownKeyErr, defaultKey, "Tracker "+version)
		keyEntry = keyOverride.Entry
		keyRow = keyOverride.Row
		extra = []fyne.CanvasObject{keyOverride.Status, keyOverride.Notice}
	}
	help := widget.NewLabel("")
	help.Wrapping = fyne.TextWrapWord
	updateHelp := func() {
		effectiveKey := keyEntry.Text
		if keyOverride != nil {
			effectiveKey = keyOverride.EffectiveKey()
		} else if !enabledCheck.Checked {
			effectiveKey = ""
		}
		if shared.IsSecretSet(effectiveKey) {
			help.SetText(i18n.T("Key.OnlyMatching", i18n.T("Common.Options"), i18n.T("Connection.Title"), i18n.T("Key.Clear")))
		} else {
			help.SetText(i18n.T("Key.AcceptAll"))
		}
	}
	if keyOverride != nil {
		keyOverride.OnStateChanged = updateHelp
	} else {
		keyEntry.OnChanged = func(string) { updateHelp() }
		enabledCheck.OnChanged = func(bool) { updateHelp() }
	}
	updateHelp()

	content := container.NewVBox()
	if enabledCheck != nil {
		content.Add(enabledCheck)
	}
	content.Add(widget.NewForm(widget.NewFormItem(i18n.T("Key.Label"), keyRow)))
	for _, object := range extra {
		content.Add(object)
	}
	content.Add(help)

	d := dialog.NewCustomConfirm(
		title,
		i18n.T("Common.Save"),
		i18n.T("Fyne.Cancel"),
		content,
		func(ok bool) {
			if !ok {
				return
			}
			var err error
			switch {
			case version == "":
				err = SaveDefaultSharedKey(keyEntry.Text)
				if err == nil {
					err = SaveDefaultSharedKeyEnabled(enabledCheck.Checked)
				}
			case keyOverride.UseDefault():
				err = UseDefaultSharedKeyForRelease(version)
			default:
				err = SaveSharedKeyForRelease(version, keyEntry.Text)
			}
			if err != nil {
				shared.ShowError(i18n.Error("Error.Save", err), w)
				return
			}
			dialog.ShowInformation(title, i18n.T("Key.Saved"), w)
		},
		w,
	)
	d.Resize(fyne.NewSize(520, 240))
	d.Show()
}

func installVersionFromZip(w fyne.Window) {
	selectLocalZip(w, func(path string, err error) {
		if err != nil {
			shared.ShowError(i18n.Error("Common.SelectionFailed", err), w)
			return
		}
		if path == "" {
			return
		}
		ProcessLocalZipFile(path, w, installDir, updateExplanation, recomputeVersionList, checkForNewerVersion)
	})
}

func createInstallMenuBar(w fyne.Window) *fyne.Container {
	fileMenu := shared.CreateMenuButton(i18n.T("Common.Files"), []*fyne.MenuItem{
		fyne.NewMenuItem(i18n.T("Tab.InstallFromZip", "Tracker"), func() {
			installVersionFromZip(w)
		}),
	})

	return container.NewHBox(fileMenu, createOptionsMenu(w))
}

// createMenuBar creates the menu bar with File and Processes menus
func createMenuBar(w fyne.Window) *fyne.Container {
	// Create the File menu button with popup
	fileMenuItems := []*fyne.MenuItem{
		fyne.NewMenuItem(i18n.T("Tab.OpenInstallDirectory", "Tracker"), func() {
			if err := shared.OpenFileExplorer(installDir); err != nil {
				shared.ShowError(i18n.Error("Error.OpenDirectory", err), w)
			}
		}),
		fyne.NewMenuItem(i18n.T("Tab.RefreshVersions"), func() {
			refreshAvailableVersions(w)
		}),
		fyne.NewMenuItem(i18n.T("Tab.InstallFromZip", "Tracker"), func() {
			installVersionFromZip(w)
		}),
		fyne.NewMenuItem(i18n.T("Tab.SaveAsZip", "Tracker"), func() {
			ZipCurrentSetup(w, installDir, getAllInstalledVersions, selectSaveZip)
		}),
		fyne.NewMenuItemSeparator(),
		// Commented out: remove all versions via Files menu (use Uninstall instead)
		// fyne.NewMenuItem("Remove All Tracker Versions", func() {
		// 	removeAllVersions()
		// }),
		fyne.NewMenuItem(i18n.T("Tab.Uninstall", "Tracker"), func() {
			uninstallAll()
		}),
	}
	fileMenu := shared.CreateMenuButton(i18n.T("Common.Files"), fileMenuItems)

	// Create the Processes menu button with popup
	processMenuItems := []*fyne.MenuItem{
		fyne.NewMenuItem(i18n.T("Tab.KillProcess"), func() {
			if err := killLockingProcess(); err != nil {
				shared.ShowError(i18n.Error("Error.KillProcess", err), w)
			} else {
				dialog.ShowInformation(i18n.T("Common.Success"), i18n.T("Port.ProcessStopped"), w)
			}
		}),
	}
	processMenu := shared.CreateMenuButton(i18n.T("Common.Processes"), processMenuItems)

	optionsMenu := createOptionsMenu(w)

	// Add small vertical padding
	spacer := canvas.NewRectangle(color.Transparent)
	spacer.SetMinSize(fyne.NewSize(1, 5))

	menuRow := container.NewHBox(fileMenu, processMenu, optionsMenu)

	return container.NewVBox(
		spacer,
		menuRow,
	)
}

func showPortNumberDialog(w fyne.Window) {
	portEntry := widget.NewEntry()
	portEntry.SetPlaceHolder("8096")
	portEntry.SetText(GetPort())
	portStatusLabel := widget.NewLabel(i18n.T("Port.FutureInstalls", i18n.T("Common.Options")))
	portStatusLabel.Wrapping = fyne.TextWrapWord

	content := container.NewVBox(
		widget.NewForm(widget.NewFormItem(i18n.T("Port.Number"), portEntry)),
		portStatusLabel,
	)

	d := dialog.NewCustomConfirm(
		i18n.T("Tab.DefaultPort"),
		i18n.T("Common.Save"),
		i18n.T("Fyne.Cancel"),
		content,
		func(ok bool) {
			if !ok {
				return
			}

			newPort := strings.TrimSpace(portEntry.Text)
			if newPort == "" {
				shared.ShowError(i18n.Error("Port.Invalid"), w)
				return
			}

			portNumber, err := strconv.Atoi(newPort)
			if err != nil || portNumber < 1 || portNumber > 65535 {
				shared.ShowError(i18n.Error("Port.Invalid"), w)
				return
			}

			if err := SaveProperty("TRACKER_PORT", newPort); err != nil {
				shared.ShowError(i18n.Error("Error.Save", err), w)
				return
			}
		},
		w,
	)
	d.Resize(fyne.NewSize(520, 200))
	d.Show()
}

func showPortNumberDialogForVersion(w fyne.Window, version string) {
	portEntry := widget.NewEntry()
	portEntry.SetPlaceHolder("8096")
	portEntry.SetText(GetPortForRelease(version))
	portStatusLabel := widget.NewLabel(i18n.T("Port.VersionWillUse", version, portEntry.Text))
	portEntry.OnChanged = func(_ string) {
		portStatusLabel.SetText(i18n.T("Port.VersionWillUse", version, portEntry.Text))
	}

	content := container.NewVBox(
		widget.NewForm(widget.NewFormItem(i18n.T("Port.Number"), portEntry)),
		portStatusLabel,
	)

	d := dialog.NewCustomConfirm(
		i18n.T("Port.Title", "Tracker"),
		i18n.T("Common.Save"),
		i18n.T("Fyne.Cancel"),
		content,
		func(ok bool) {
			if !ok {
				return
			}

			newPort := strings.TrimSpace(portEntry.Text)
			if newPort == "" {
				shared.ShowError(i18n.Error("Port.Invalid"), w)
				return
			}

			portNumber, err := strconv.Atoi(newPort)
			if err != nil || portNumber < 1 || portNumber > 65535 {
				shared.ShowError(i18n.Error("Port.Invalid"), w)
				return
			}

			if err := SavePropertyForRelease(version, "TRACKER_PORT", newPort); err != nil {
				shared.ShowError(i18n.Error("Error.Save", err), w)
				return
			}

			dialog.ShowInformation(i18n.T("Port.Updated"), i18n.T("Port.UpdatedText", "Tracker "+version, newPort), w)
		},
		w,
	)
	d.Show()
}

func refreshAvailableVersions(w fyne.Window) {
	go func() {
		releases, err := fetchReleases()
		fyne.Do(func() {
			if err != nil {
				shared.ShowError(i18n.Error("Error.Refresh", err), w)
				return
			}
			allReleases = releases

			// If the dropdown exists, repopulate it.
			if releaseDropdown != nil {
				for _, obj := range releaseDropdown.Objects {
					if selectWidget, ok := obj.(*widget.Select); ok {
						populateReleaseSelect(selectWidget)
						break
					}
				}
			}

			recomputeVersionList(w)
			checkForNewerVersion()
			if downloadContainer != nil {
				downloadContainer.Refresh()
			}
		})
	}()
}

// initializeTab handles the async initialization of the Tracker tab
func initializeTab(w fyne.Window) {
	fyne.Do(func() {
		if reconnectTrackerRuntime() {
			log.Println("Tracker tab reattached to existing runtime")
			return
		}

		// Set the appropriate mode based on installed versions
		if len(getAllInstalledVersions()) == 0 {
			setTrackerTabModeUninstalled(w)
		} else {
			setTrackerTabModeInstalled(w)
		}
		log.Println("Tracker tab setup done.")
	})
}

// setTrackerTabModeUninstalled shows the install prompt for when no versions are installed.
func setTrackerTabModeUninstalled(_ fyne.Window) {
	showInstallMode()
	resetToExplainMode()
	log.Printf("UI Mode: Uninstalled (0 versions)")
}

// setTrackerTabModeInstalled shows the version list and download section.
func setTrackerTabModeInstalled(w fyne.Window) {
	// If tracker is running, don't switch to version list mode
	if IsRunning() {
		log.Printf("UI Mode: Running - not switching to installed mode")
		return
	}

	// Fetch releases first so update buttons can be computed
	setupReleaseDropdown(w)
	// Now recompute list with release info available
	recomputeVersionList(w)
	checkForNewerVersion()
	showVersionListMode()
	if statusLabel != nil {
		statusLabel.Hide()
	}

	log.Printf("UI Mode: Installed (versions=%d; list+download visible)", len(getAllInstalledVersions()))
}

// setTrackerTabMode is the single switch deciding which mode to show.
func setTrackerTabMode(w fyne.Window) {
	if len(getAllInstalledVersions()) == 0 {
		setTrackerTabModeUninstalled(w)
		return
	}
	setTrackerTabModeInstalled(w)
}

// computeVersionScrollHeight returns a minimum height for the version list scroll
// so it can display up to 4 rows without being too small.
func computeVersionScrollHeight(numVersions int) float32 {
	minHeight := 140 // minimum height to provide adequate vertical space
	rowHeight := 50  // approximate height per row
	return float32(minHeight + (rowHeight * min(numVersions, 4)))
}

// HideDownloadables hides the download dropdown
func HideDownloadables() {
	downloadsShown = false
	if releaseDropdown != nil {
		releaseDropdown.Hide()
	}
	if prereleaseCheckbox != nil {
		prereleaseCheckbox.Hide()
	}
	if downloadButtonTitle != nil {
		downloadButtonTitle.Show()
	}
	if downloadContainer != nil {
		downloadContainer.Refresh()
	}
}

// ShowDownloadables shows the download dropdown
func ShowDownloadables() {
	downloadsShown = true
	if len(allReleases) == 0 {
		if downloadContainer != nil {
			downloadContainer.Objects = []fyne.CanvasObject{
				widget.NewLabel(i18n.T("Tab.NotConnected")),
			}
			downloadContainer.Refresh()
		}
		return
	}
	if releaseDropdown != nil {
		releaseDropdown.Show()
	}
	if prereleaseCheckbox != nil {
		prereleaseCheckbox.Show()
	}
	if downloadButtonTitle != nil {
		downloadButtonTitle.Hide()
	}
	if downloadContainer != nil {
		downloadContainer.Refresh()
	}
}

// resetToExplainMode updates the tab UI to show the explanation and Install button
func resetToExplainMode() {
	if versionContainer == nil {
		return
	}
	// Clear/hide the update and download UI so leftover messages (like "You are using...")
	if updateTitleContainer != nil {
		updateTitleContainer.Objects = []fyne.CanvasObject{}
		updateTitleContainer.Hide()
		updateTitleContainer.Refresh()
	}
	if downloadContainer != nil {
		downloadContainer.Objects = []fyne.CanvasObject{}
		downloadContainer.Hide()
		downloadContainer.Refresh()
	}
	if releaseDropdown != nil {
		releaseDropdown.Hide()
	}
	if prereleaseCheckbox != nil {
		prereleaseCheckbox.Hide()
	}

	// Also hide status/stop UI
	if statusLabel != nil {
		statusLabel.SetText("")
		statusLabel.Hide()
	}
	if stopContainer != nil {
		stopContainer.Hide()
	}
	if appDirLink != nil {
		appDirLink.Hide()
	}
	if tailLogLink != nil {
		tailLogLink.Hide()
	}

	// Now show the uninstalled explanation and Install button
	shared.ShowUninstalledTabContent(versionContainer, i18n.T("Assets.Tracker"), func(usePrerelease bool) { InstallDefault(fyne.CurrentApp().Driver().AllWindows()[0], usePrerelease) }, nil)
	// Ensure the version container is visible after switching to explanation mode
	versionContainer.Show()
	versionContainer.Refresh()
}
