package owlcms

import (
	"controlpanel/shared/i18n"
	"fmt"
	"image/color"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"controlpanel/owlcms/installutils"
	"controlpanel/owlcms/javacheck"
	"controlpanel/shared"
	"controlpanel/shared/portowner"
	"controlpanel/tracker"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

var (
	statusLabel      *widget.Label
	statusRow        *fyne.Container
	stopButton       *widget.Button
	versionContainer *fyne.Container
	stopContainer    *fyne.Container
	// TEMPORARY TEST FLAG: when true, treat OWLCMS as not installed.
	// Keep variable for testing; default to false to use real detection.
	forceUninstalledOwlcms    = false
	singleOrMultiVersionLabel *widget.Label
	downloadContainer         *fyne.Container
	downloadsShown            bool
	urlLink                   *widget.Hyperlink
	trackerConnectionLabel    *widget.Label
	trackerURLLink            *widget.Hyperlink
	trackerConnectionRow      *fyne.Container
	separateTrackerRow        *fyne.Container
	builtinTrackerLink        *widget.Hyperlink
	tokenLabel                *widget.Label
	tokenCopyButton           *widget.Button
	tokenRow                  *fyne.Container
	appDirLink                *widget.Hyperlink
	tailLogLink               *widget.Hyperlink
	startupLogText            *widget.Entry
	startupLogContainer       *fyne.Container
	startupLogHost            *fyne.Container
	selectionContent          *fyne.Container
	runningContent            *fyne.Container
	modeStack                 *fyne.Container
	topInstallContent         *fyne.Container
	topVersionContent         *fyne.Container
	topRunContent             *fyne.Container
	topModeStack              *fyne.Container
	mainWindow                fyne.Window
)

// shownLaunchParams is what configureTrackerConnectionUI last showed.
var shownLaunchParams *owlcmsLaunchParams

// createRunningDisplay creates what the tab shows about a started OWLCMS. It is created once: when the tab is created
// again in another language, the launch or the stop that is under way still uses it.
func createRunningDisplay(w fyne.Window) {
	// Create stop button and status label
	stopButton = widget.NewButton(i18n.T("Common.Stop"), nil)
	stopButton.Importance = widget.HighImportance
	statusLabel = widget.NewLabel(i18n.T("Tab.CheckingInstallation"))
	statusLabel.Wrapping = fyne.TextWrapOff

	// Create URL hyperlink
	urlLink = widget.NewHyperlink("", nil)
	urlLink.Hide()
	statusRow = container.NewHBox(statusLabel, urlLink)
	trackerConnectionLabel = widget.NewLabel("")
	trackerURLLink = widget.NewHyperlink("", nil)
	separateTrackerRow = container.NewHBox(trackerConnectionLabel, trackerURLLink)
	separateTrackerRow.Hide()
	builtinTrackerLink = widget.NewHyperlink("", nil)
	builtinTrackerLink.Hide()
	trackerConnectionRow = container.NewVBox(container.NewHBox(builtinTrackerLink), separateTrackerRow)
	trackerConnectionRow.Hide()

	tokenLabel = widget.NewLabel("")
	tokenCopyButton = widget.NewButtonWithIcon("", theme.ContentCopyIcon(), func() {
		if token := runningOwlcmsToken(); token != "" {
			fyne.CurrentApp().Clipboard().SetContent(token)
		}
	})
	tokenCopyButton.Importance = widget.LowImportance
	tokenRow = container.NewHBox(tokenLabel, tokenCopyButton)
	tokenRow.Hide()

	// Create application directory hyperlink
	appDirLink = widget.NewHyperlink("", nil)
	appDirLink.Hide()

	// Create Tail logs hyperlink (only shown when running on Windows)
	tailLogLink = widget.NewHyperlink("", nil)
	tailLogLink.Hide()

	stopContainer = container.NewVBox(widget.NewSeparator(), stopButton, statusRow, tokenRow, trackerConnectionRow, appDirLink, tailLogLink)

	startupLogHost = container.NewStack()
	startupLogHost.Hide()

	// Configure stop button behavior (confirm before stopping)
	stopButton.OnTapped = func() {
		if stopInProgress.Load() {
			log.Println("Stop button tapped while OWLCMS stop is already in progress")
			return
		}
		log.Println("Stop button tapped")
		stopButton.Disable()
		confirmDialog := dialog.NewConfirm(
			i18n.T("Program.ConfirmStop"),
			i18n.T("Owlcms.ConfirmStopText"),
			func(confirm bool) {
				if confirm {
					stopProcess(currentVersion, stopButton, downloadContainer, versionContainer, statusLabel, w)
				} else {
					stopButton.Enable()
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

// CreateTab creates and returns the OWLCMS tab content. It is called again to show the tab in another language.
// This should be called from the main application after the window is created
func CreateTab(w fyne.Window, _ fyne.App) *fyne.Container {
	// Store main window reference
	mainWindow = w

	log.Println("Creating OWLCMS tab content")

	// Initialize environment early
	if err := InitEnv(); err != nil {
		log.Printf("Failed to initialize environment: %v", err)
		shared.ShowError(i18n.Error("Error.Load", err), w)
	}

	if stopContainer == nil {
		createRunningDisplay(w)
	}
	if !startupLogHost.Visible() {
		// created again, with its texts, at the next launch
		startupLogContainer, startupLogText = nil, nil
	}
	builtinTrackerLink.SetText(i18n.T("Program.OpenInBrowser", i18n.T("Builtin.Title")))

	// Initialize containers
	downloadContainer = container.NewVBox()
	versionContainer = container.NewStack()

	// Initialize download titles
	updateTitle = widget.NewRichTextFromMarkdown("")

	// Initialize release notes hyperlink
	releaseNotesLink = widget.NewHyperlink(i18n.T("Common.ReleaseNotes"), nil)
	releaseNotesLink.Hide()

	// Initialize install hyperlink for available version

	// Create container to hold update title and hyperlinks
	updateTitleContainer = container.NewHBox(updateTitle, releaseNotesLink)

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

	// Two different layouts:
	// - Selection mode: version list (center) + download section (bottom)
	// - Running mode: startup log host (center), no bottom section

	selectionContent = container.NewBorder(
		nil,
		downloadContainer,
		nil,
		nil,
		versionContainer,
	)

	runningContent = container.NewStack(startupLogHost)
	runningContent.Hide()

	modeStack = container.NewStack(selectionContent, runningContent)

	topInstallContent = container.NewVBox(createInstallMenuBar(w), installTopSpacer)
	topVersionContent = container.NewVBox(menuBar, topSpacer)
	topRunContent = container.NewVBox(stopContainer)
	topModeStack = container.NewStack(topInstallContent, topVersionContent, topRunContent)

	mainContent := container.NewBorder(
		topModeStack,
		nil,       // Bottom (handled by selectionContent)
		nil,       // Left
		nil,       // Right
		modeStack, // Center switches between selection/running layouts
	)

	if IsRunning() {
		redrawRunningDisplay()
		return mainContent
	}

	// If OWLCMS install directory does not exist, reset tab to explanation mode
	if forceUninstalledOwlcms || func() bool { _, err := os.Stat(installDir); return os.IsNotExist(err) }() {
		setOwlcmsTabModeUninstalled(w)
		return mainContent
	} else {
		// Start initialization in a goroutine
		go initializeOwlcmsTab(w)
	}

	return mainContent
}

func showSelectionLayout() {
	if selectionContent != nil {
		selectionContent.Show()
	}
	if runningContent != nil {
		runningContent.Hide()
	}
	if startupLogHost != nil {
		startupLogHost.Hide()
	}
}

func showRunningLayout() {
	if selectionContent != nil {
		selectionContent.Hide()
	}
	if runningContent != nil {
		runningContent.Show()
	}
}

func showInstallMode() {
	showSelectionLayout()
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
	showSelectionLayout()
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

// setOwlcmsTabModeRunning switches the tab into the running layout (no version picker).
func setOwlcmsTabModeRunning() {
	showRunningLayout()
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
	}
}

func createOptionsMenu(w fyne.Window) *widget.Button {
	trackerToggleItem := fyne.NewMenuItem(i18n.T("Connection.DefaultTitle"), func() {
		showTrackerConnectionDialog(w)
	})

	setPortItem := fyne.NewMenuItem(i18n.T("Port.HostTitle"), func() {
		showPortNumberDialog(w)
	})

	checkpointFolderItem := fyne.NewMenuItem(i18n.T("Checkpoint.SelectFolder"), func() {
		selectCheckpointFolder(w)
	})

	return shared.CreateMenuButton(i18n.T("Common.Options"), []*fyne.MenuItem{setPortItem, trackerToggleItem, checkpointFolderItem})
}

// selectCheckpointFolder saves the folder filled by the tracker's Checkpoints plugin in the OWLCMS settings. When it
// holds an export, each installed version's Options menu offers Launch from Checkpoint.
func selectCheckpointFolder(w fyne.Window) {
	selectFolder(w, i18n.T("Checkpoint.SelectFolder"), GetCheckpointFolder(), func(path string, err error) {
		fyne.Do(func() {
			if err != nil {
				shared.ShowError(i18n.Error("Common.SelectionFailed", err), w)
				return
			}
			if path == "" {
				return
			}
			if err := SetCheckpointFolder(path); err != nil {
				shared.ShowError(err, w)
				return
			}
			message := i18n.T("Checkpoint.Folder", path) + "\n\n"
			if export, err := checkpointExport(path); err != nil {
				message += i18n.Message(err) + ".\n" + i18n.T("Checkpoint.NotYet", i18n.T("Checkpoint.Launch"))
			} else {
				message += i18n.T("Checkpoint.WillLoad", i18n.T("Checkpoint.Launch"), i18n.T("Common.Options"), export)
			}
			dialog.ShowInformation(i18n.T("Checkpoint.Title"), message, w)
			recomputeVersionList(w)
		})
	})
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
		installutils.ProcessLocalZipFile(path, w, installDir, copyFile, updateExplanation, recomputeVersionList, checkForNewerVersion)
	})
}

func createInstallMenuBar(w fyne.Window) *fyne.Container {
	fileMenu := shared.CreateMenuButton(i18n.T("Common.Files"), []*fyne.MenuItem{
		fyne.NewMenuItem(i18n.T("Tab.InstallFromZip", "OWLCMS"), func() {
			installVersionFromZip(w)
		}),
	})

	return container.NewHBox(fileMenu, createOptionsMenu(w))
}

// createMenuBar creates the menu bar with File, Processes, and Options menus
func createMenuBar(w fyne.Window) *fyne.Container {
	// Create the File menu button with popup
	fileMenuItems := []*fyne.MenuItem{
		fyne.NewMenuItem(i18n.T("Tab.OpenInstallDirectory", "OWLCMS"), func() {
			if err := shared.OpenFileExplorer(installDir); err != nil {
				shared.ShowError(i18n.Error("Error.OpenDirectory", err), w)
			}
		}),
		fyne.NewMenuItem(i18n.T("Tab.RefreshVersions"), func() {
			refreshAvailableVersions(w)
		}),
		fyne.NewMenuItem(i18n.T("Tab.InstallFromZip", "OWLCMS"), func() {
			installVersionFromZip(w)
		}),
		fyne.NewMenuItem(i18n.T("Tab.SaveAsZip", "OWLCMS"), func() {
			installutils.ZipCurrentSetup(w, installDir, getAllInstalledVersions, selectSaveZip)
		}),
		fyne.NewMenuItemSeparator(),
		// Commented out: remove all versions via Files menu (use Uninstall instead)
		// fyne.NewMenuItem("Remove All OWLCMS Versions", func() {
		// 	removeAllVersions()
		// }),
		// Commented out: remove bundled Java via Files menu
		// fyne.NewMenuItem("Remove OWLCMS Java", func() {
		// 	removeJava()
		// }),
		fyne.NewMenuItem(i18n.T("Tab.Uninstall", "OWLCMS"), func() {
			uninstallAll()
		}),
	}
	fileMenu := shared.CreateMenuButton(i18n.T("Common.Files"), fileMenuItems)

	// Create the Processes menu button with popup
	processMenuItems := []*fyne.MenuItem{
		fyne.NewMenuItem(i18n.T("Tab.KillProcess"), func() {
			killLockingProcess(w, func(freed bool) {
				if freed {
					dialog.ShowInformation(i18n.T("Common.Success"), i18n.T("Port.NoProcess"), w)
				}
			})
		}),
	}
	processMenu := shared.CreateMenuButton(i18n.T("Common.Processes"), processMenuItems)

	optionsMenu := createOptionsMenu(w)

	// Add small vertical padding
	spacer := canvas.NewRectangle(color.Transparent)
	spacer.SetMinSize(fyne.NewSize(1, 5))

	return container.NewVBox(
		spacer,
		container.NewHBox(fileMenu, processMenu, optionsMenu),
	)
}

func defaultTrackerPort() string {
	return tracker.GetPort()
}

// syncTrackerPortWithScheme locks the port to 443 for wss:// URLs and resets it to 8096 when reverting to ws://.
func syncTrackerPortWithScheme(urlText string, portEntry *widget.Entry) {
	if !isSecureTrackerURL(urlText) {
		if portEntry.Disabled() {
			portEntry.SetText("8096")
			portEntry.Enable()
		}
		return
	}
	if portEntry.Text != secureTrackerPort {
		portEntry.SetText(secureTrackerPort)
	}
	portEntry.Disable()
}

// trackerAddress is the URL and the port of a tracker; wss:// implies the port.
func trackerAddress(urlText, port string) string {
	if isSecureTrackerURL(urlText) {
		return urlText
	}
	return i18n.T("Connection.Address", urlText, port)
}

func syncTrackerKeyPlaceholder(urlText string, keyEntry *widget.Entry) {
	if keyEntry == nil {
		return
	}
	if isSecureTrackerURL(urlText) {
		keyEntry.SetPlaceHolder(i18n.T("Key.Required"))
	} else {
		keyEntry.SetPlaceHolder(i18n.T("Key.Optional"))
	}
}

// effectiveTrackerURL treats a cleared URL as the local Tracker connection.
func effectiveTrackerURL(urlText string) string {
	if strings.TrimSpace(urlText) == "" {
		return defaultTrackerConnectionURL
	}
	return strings.TrimSpace(urlText)
}

// effectiveTrackerPort falls back to the local Tracker port when the URL or port was cleared.
func effectiveTrackerPort(urlText, portText string) string {
	if strings.TrimSpace(urlText) == "" || strings.TrimSpace(portText) == "" {
		return defaultTrackerPort()
	}
	return strings.TrimSpace(portText)
}

// onTrackerURLChanged keeps the port and key hints consistent with the URL; clearing the URL restores the local port.
func onTrackerURLChanged(text string, portEntry, keyEntry *widget.Entry) {
	if strings.TrimSpace(text) == "" {
		portEntry.SetText(defaultTrackerPort())
		portEntry.Enable()
	} else {
		syncTrackerPortWithScheme(text, portEntry)
	}
	syncTrackerKeyPlaceholder(text, keyEntry)
}

func setTrackerControlEnabled(object fyne.CanvasObject, enabled bool) {
	if c, ok := object.(*fyne.Container); ok {
		for _, child := range c.Objects {
			setTrackerControlEnabled(child, enabled)
		}
	}
	if control, ok := object.(fyne.Disableable); ok {
		if enabled {
			control.Enable()
		} else {
			control.Disable()
		}
	}
}

func showTrackerConnectionDialog(w fyne.Window) {
	trackerURL, trackerPort, enabled := GetTrackerConnectionSettings()
	urlEntry := widget.NewEntry()
	urlEntry.SetPlaceHolder(defaultTrackerConnectionURL)
	portEntry := widget.NewEntry()
	portEntry.SetPlaceHolder(defaultTrackerPort())
	urlEntry.SetText(trackerURL)
	portEntry.SetText(trackerPort)
	syncTrackerPortWithScheme(trackerURL, portEntry)
	savedKey, keyErr := GetDefaultTrackerConnectionKey()
	keyEntry, keyRow, keyNotice := shared.NewClearableSharedKeyField(savedKey, keyErr, "default Tracker connection")
	syncTrackerKeyPlaceholder(trackerURL, keyEntry)
	enabledCheck := widget.NewCheck(i18n.T("Connection.UseOnNew"), nil)
	enabledCheck.SetChecked(enabled)
	autoCheck := widget.NewCheck(i18n.T("Connection.AutoLaunch"), nil)
	autoCheck.SetChecked(defaultTrackerAutoLaunch())
	builtinInitial := builtinTrackerCheckedByDefault()
	builtinCheck := widget.NewCheck(i18n.T("Connection.RunBuiltinIfPresent"), nil)
	builtinCheck.SetChecked(builtinInitial)
	statusLabel := widget.NewLabel("")
	statusLabel.Wrapping = fyne.TextWrapWord

	updateStatusText := func() {
		if autoCheck.Checked {
			statusLabel.SetText(i18n.T("Connection.AutoText") + " " + i18n.T("Connection.AutoBuiltinNote"))
			return
		}
		trackerURL := effectiveTrackerURL(urlEntry.Text)
		address := trackerAddress(trackerURL, effectiveTrackerPort(urlEntry.Text, portEntry.Text))
		if !enabledCheck.Checked {
			statusLabel.SetText(i18n.T("Connection.NewNone", address))
		} else {
			if shared.IsSecretSet(keyEntry.Text) {
				statusLabel.SetText(i18n.T("Connection.NewWithKey", address))
			} else {
				statusLabel.SetText(i18n.T("Connection.NewWithoutKey", address))
			}
		}
	}
	keyEntry.OnChanged = func(_ string) {
		updateStatusText()
	}
	enabledCheck.OnChanged = func(_ bool) {
		updateStatusText()
	}
	autoCheck.OnChanged = func(automatic bool) {
		setTrackerControlEnabled(enabledCheck, !automatic)
		setTrackerControlEnabled(urlEntry, !automatic)
		setTrackerControlEnabled(portEntry, !automatic && !isSecureTrackerURL(urlEntry.Text))
		setTrackerControlEnabled(keyRow, !automatic)
		updateStatusText()
	}
	urlEntry.OnChanged = func(text string) {
		onTrackerURLChanged(text, portEntry, keyEntry)
		updateStatusText()
	}
	portEntry.OnChanged = func(_ string) {
		updateStatusText()
	}
	autoCheck.OnChanged(autoCheck.Checked)

	content := container.NewVBox(
		builtinCheck,
		builtinTrackerNote(),
		widget.NewSeparator(),
		autoCheck,
		enabledCheck,
		widget.NewForm(
			widget.NewFormItem("URL", container.NewGridWrap(fyne.NewSize(300, urlEntry.MinSize().Height), urlEntry)),
			widget.NewFormItem(i18n.T("Port.Number"), portEntry),
			widget.NewFormItem(i18n.T("Key.Label"), keyRow),
		),
		keyNotice,
		statusLabel,
	)

	d := dialog.NewCustomConfirm(
		i18n.T("Connection.DefaultTitle"),
		i18n.T("Common.Save"),
		i18n.T("Fyne.Cancel"),
		content,
		func(ok bool) {
			if !ok {
				return
			}
			saveBuiltin := func() bool {
				// saved only when changed: until then, versions that contain a tracker run it
				if builtinCheck.Checked == builtinInitial {
					return true
				}
				if err := SaveProperty(builtinTrackerSetting, strconv.FormatBool(builtinCheck.Checked)); err != nil {
					shared.ShowError(i18n.Error("Error.Save", err), w)
					return false
				}
				return true
			}
			if autoCheck.Checked {
				if !saveBuiltin() {
					return
				}
				if err := SaveProperty(trackerAutoLaunchSetting, "true"); err != nil {
					shared.ShowError(i18n.Error("Error.Save", err), w)
					return
				}
				dialog.ShowInformation(i18n.T("Connection.DefaultTitle"), i18n.T("Connection.AutoEnabled"), w)
				return
			}
			baseURL := effectiveTrackerURL(urlEntry.Text)
			port := effectiveTrackerPort(urlEntry.Text, portEntry.Text)
			if port != "" {
				portNumber, err := strconv.Atoi(port)
				if err != nil || portNumber < 1 || portNumber > 65535 {
					shared.ShowError(i18n.Error("Port.Invalid"), w)
					return
				}
			}
			if _, err := url.Parse(baseURL); err != nil {
				shared.ShowError(i18n.Error("Connection.InvalidURL"), w)
				return
			}
			if enabledCheck.Checked {
				if err := validateTrackerConnectionKey(baseURL, keyEntry.Text); err != nil {
					shared.ShowError(err, w)
					return
				}
			}
			if !saveBuiltin() {
				return
			}
			if err := SaveDefaultTrackerConnection(baseURL, port, enabledCheck.Checked); err != nil {
				shared.ShowError(i18n.Error("Error.Save", err), w)
				return
			}
			if err := SaveDefaultTrackerConnectionKey(keyEntry.Text); err != nil {
				shared.ShowError(i18n.Error("Error.Save", err), w)
				return
			}
			if defaultTrackerAutoLaunch() {
				if err := SaveProperty(trackerAutoLaunchSetting, "false"); err != nil {
					shared.ShowError(i18n.Error("Error.Save", err), w)
					return
				}
			}
			dialog.ShowInformation(i18n.T("Connection.DefaultTitle"), i18n.T("Connection.Updated"), w)
		},
		w,
	)
	d.Show()
}

func builtinTrackerNote() *widget.Label {
	note := widget.NewLabel(i18n.T("Connection.BuiltinNote"))
	note.Wrapping = fyne.TextWrapWord
	return note
}

func showTrackerConnectionDialogForVersion(w fyne.Window, version string) {
	builtin := hasBuiltinTracker(version)
	if !builtin && len(tracker.GetAllInstalledVersions()) == 0 {
		dialog.ShowInformation(i18n.T("Connection.NoTracker"), i18n.T("Connection.NoTrackerText"), w)
		return
	}
	if err := InitEnv(); err != nil {
		shared.ShowError(i18n.Error("Error.Load", err), w)
		return
	}
	autoDefault := defaultTrackerAutoLaunch()
	releaseProps, err := loadReleaseProperties(version)
	if err != nil {
		shared.ShowError(i18n.Error("Error.Load", err), w)
		return
	}
	autoValue, hasAutoOverride := "", false
	if releaseProps != nil {
		autoValue, hasAutoOverride = releaseProps.Get(trackerAutoLaunchSetting)
	}
	initialURL, initialPort, _ := GetTrackerConnectionSettings()
	if savedURL, savedPort, ok := trackerConnectionSettings(GetTrackerConnectionURLForRelease(version)); ok {
		initialURL, initialPort = savedURL, savedPort
	}
	urlEntry := widget.NewEntry()
	urlEntry.SetPlaceHolder(defaultTrackerConnectionURL)
	urlEntry.SetText(initialURL)
	portEntry := widget.NewEntry()
	portEntry.SetPlaceHolder(defaultTrackerPort())
	portEntry.SetText(initialPort)
	syncTrackerPortWithScheme(initialURL, portEntry)
	ownKey, hasOwnKey, ownKeyErr := GetOwnTrackerConnectionKeyForRelease(version)
	defaultKey, _ := GetDefaultTrackerConnectionKey()
	keyOverride := shared.NewSharedKeyOverride(ownKey, hasOwnKey, ownKeyErr, defaultKey, "Tracker connection of OWLCMS "+version)
	keyEntry := keyOverride.Entry
	enabledCheck := widget.NewCheck(i18n.T("Connection.Enable"), nil)
	autoCheck := widget.NewCheck(i18n.T("Connection.AutoLaunch"), nil)
	useDefaultAuto := widget.NewCheck(i18n.T("Connection.UseDefaultAuto"), nil)
	useDefaultAuto.SetChecked(!hasAutoOverride)
	autoCheck.SetChecked((!hasAutoOverride && autoDefault) || (hasAutoOverride && trackerConnectionEnabled(autoValue)))
	statusLabel := widget.NewLabel("")
	statusLabel.Wrapping = fyne.TextWrapWord

	updateStatusText := func() {
		if autoCheck.Checked {
			text := i18n.T("Connection.AutoText")
			if builtin {
				text += " " + i18n.T("Connection.AutoBuiltinNote")
			}
			statusLabel.SetText(text)
			return
		}
		if enabledCheck.Checked {
			trackerURL := effectiveTrackerURL(urlEntry.Text)
			statusLabel.SetText(i18n.T("Connection.VersionWill", version, trackerAddress(trackerURL, effectiveTrackerPort(urlEntry.Text, portEntry.Text))))
		} else {
			statusLabel.SetText(i18n.T("Connection.VersionWillNot", version))
		}
	}
	enabledCheck.OnChanged = func(_ bool) {
		updateStatusText()
	}
	autoCheck.OnChanged = func(automatic bool) {
		setTrackerControlEnabled(enabledCheck, !automatic)
		setTrackerControlEnabled(urlEntry, !automatic)
		setTrackerControlEnabled(portEntry, !automatic && !isSecureTrackerURL(urlEntry.Text))
		setTrackerControlEnabled(keyOverride.Row, !automatic)
		updateStatusText()
	}
	useDefaultAuto.OnChanged = func(useDefault bool) {
		if useDefault {
			autoCheck.SetChecked(autoDefault)
			autoCheck.Disable()
		} else {
			autoCheck.Enable()
		}
		autoCheck.OnChanged(autoCheck.Checked)
	}
	urlEntry.OnChanged = func(text string) {
		// the key field shows (default key)/(empty) placeholders, so it gets no URL-based hint
		onTrackerURLChanged(text, portEntry, nil)
		updateStatusText()
	}
	portEntry.OnChanged = func(_ string) {
		updateStatusText()
	}
	enabledCheck.SetChecked(GetTrackerConnectionPortForRelease(version) != "")
	useDefaultAuto.OnChanged(useDefaultAuto.Checked)

	builtinDefault, _ := builtinTrackerDefault()
	builtinValue, hasBuiltinOverride, err := builtinTrackerOverride(version)
	if err != nil {
		shared.ShowError(i18n.Error("Error.Load", err), w)
		return
	}
	builtinCheck := widget.NewCheck(i18n.T("Connection.RunBuiltin"), nil)
	useDefaultBuiltin := widget.NewCheck(i18n.T("Connection.UseDefaultBuiltin"), nil)
	useDefaultBuiltin.OnChanged = func(useDefault bool) {
		if useDefault {
			builtinCheck.SetChecked(builtinDefault)
			builtinCheck.Disable()
		} else {
			builtinCheck.Enable()
		}
	}
	builtinCheck.SetChecked(builtinValue)
	useDefaultBuiltin.SetChecked(!hasBuiltinOverride)

	builtinOptions := container.NewVBox(useDefaultBuiltin, builtinCheck, builtinTrackerNote(), widget.NewSeparator())
	if !builtin {
		builtinOptions.Hide()
	}

	content := container.NewVBox(
		builtinOptions,
		useDefaultAuto,
		autoCheck,
		enabledCheck,
		widget.NewForm(
			widget.NewFormItem("URL", container.NewGridWrap(fyne.NewSize(300, urlEntry.MinSize().Height), urlEntry)),
			widget.NewFormItem(i18n.T("Port.Number"), portEntry),
			widget.NewFormItem(i18n.T("Key.Label"), keyOverride.Row),
		),
		keyOverride.Status,
		keyOverride.Notice,
		statusLabel,
	)
	d := dialog.NewCustomConfirm(
		i18n.T("Connection.Title"),
		i18n.T("Common.Save"),
		i18n.T("Fyne.Cancel"),
		content,
		func(ok bool) {
			if !ok {
				return
			}
			if builtin {
				var err error
				if useDefaultBuiltin.Checked {
					err = DeletePropertyForRelease(version, builtinTrackerSetting)
				} else {
					err = SavePropertyForRelease(version, builtinTrackerSetting, strconv.FormatBool(builtinCheck.Checked))
				}
				if err != nil {
					shared.ShowError(i18n.Error("Error.Save", err), w)
					return
				}
			}
			saveAuto := func() error {
				if useDefaultAuto.Checked {
					return DeletePropertyForRelease(version, trackerAutoLaunchSetting)
				}
				return SavePropertyForRelease(version, trackerAutoLaunchSetting, strconv.FormatBool(autoCheck.Checked))
			}
			if autoCheck.Checked {
				if err := saveAuto(); err != nil {
					shared.ShowError(i18n.Error("Error.Save", err), w)
					return
				}
				dialog.ShowInformation(i18n.T("Connection.Title"), i18n.T("Connection.AutoEnabled"), w)
				return
			}
			saveKey := func() bool {
				var keyErr error
				if keyOverride.UseDefault() {
					keyErr = UseDefaultTrackerConnectionKeyForRelease(version)
				} else {
					keyErr = SaveTrackerConnectionKeyForRelease(version, keyEntry.Text)
				}
				if keyErr != nil {
					shared.ShowError(i18n.Error("Error.Save", keyErr), w)
					return false
				}
				return true
			}
			if enabledCheck.Checked {
				baseURL := effectiveTrackerURL(urlEntry.Text)
				port := effectiveTrackerPort(urlEntry.Text, portEntry.Text)
				if portNumber, err := strconv.Atoi(port); err != nil || portNumber < 1 || portNumber > 65535 {
					shared.ShowError(i18n.Error("Port.Invalid"), w)
					return
				}
				if _, err := url.Parse(baseURL); err != nil {
					shared.ShowError(i18n.Error("Connection.InvalidURL"), w)
					return
				}
				if err := validateTrackerConnectionKey(baseURL, keyOverride.EffectiveKey()); err != nil {
					shared.ShowError(err, w)
					return
				}
				if err := ConfigureTrackerConnectionForReleaseURL(version, baseURL, port); err != nil {
					shared.ShowError(i18n.Error("Error.Save", err), w)
					return
				}
				if !saveKey() {
					return
				}
				if err := saveAuto(); err != nil {
					shared.ShowError(i18n.Error("Error.Save", err), w)
					return
				}
				dialog.ShowInformation(i18n.T("Connection.Title"), i18n.T("Connection.Enabled", version, trackerAddress(baseURL, port)), w)
				return
			}

			if err := DisableTrackerConnectionForRelease(version); err != nil {
				shared.ShowError(i18n.Error("Error.Save", err), w)
				return
			}
			if !saveKey() {
				return
			}
			if err := saveAuto(); err != nil {
				shared.ShowError(i18n.Error("Error.Save", err), w)
				return
			}
			dialog.ShowInformation(i18n.T("Connection.Title"), i18n.T("Connection.Disabled", version), w)
		},
		w,
	)
	d.Show()
}

func showPortNumberDialog(w fyne.Window) {
	mdnsHostNameEntry := widget.NewEntry()
	mdnsHostNameEntry.SetText(GetMdnsHostName())
	mdnsHostNameInput := container.NewGridWrap(fyne.NewSize(fyne.MeasureText(strings.Repeat("M", 10), theme.TextSize(), fyne.TextStyle{}).Width, mdnsHostNameEntry.MinSize().Height), mdnsHostNameEntry)
	portEntry := widget.NewEntry()
	portEntry.SetPlaceHolder("8080")
	portEntry.SetText(GetPort())
	portInput := container.NewGridWrap(mdnsHostNameInput.MinSize(), portEntry)
	portStatusLabel := widget.NewLabel(i18n.T("Port.FutureInstalls", i18n.T("Common.Options")))
	portStatusLabel.Wrapping = fyne.TextWrapWord

	content := container.NewVBox(
		widget.NewForm(
			widget.NewFormItem(i18n.T("Port.HostName"), container.NewHBox(mdnsHostNameInput, widget.NewLabel(".local"))),
			widget.NewFormItem(i18n.T("Port.Number"), portInput),
		),
		portStatusLabel,
	)

	d := dialog.NewCustomConfirm(
		i18n.T("Port.HostTitle"),
		i18n.T("Common.Save"),
		i18n.T("Fyne.Cancel"),
		content,
		func(ok bool) {
			if !ok {
				return
			}

			mdnsHostName := strings.TrimSpace(mdnsHostNameEntry.Text)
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

			if err := SaveProperty(mdnsEnv, mdnsHostName); err != nil {
				shared.ShowError(i18n.Error("Error.Save", err), w)
				return
			}
			if err := SaveProperty("OWLCMS_PORT", newPort); err != nil {
				shared.ShowError(i18n.Error("Error.Save", err), w)
				return
			}
		},
		w,
	)
	d.Resize(fyne.NewSize(520, 240))
	d.Show()
}

func showPortNumberDialogForVersion(w fyne.Window, version string) {
	portEntry := widget.NewEntry()
	portEntry.SetPlaceHolder("8080")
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
		i18n.T("Port.Title", "OWLCMS"),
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

			if err := SavePropertyForRelease(version, "OWLCMS_PORT", newPort); err != nil {
				shared.ShowError(i18n.Error("Error.Save", err), w)
				return
			}

			dialog.ShowInformation(i18n.T("Port.Updated"), i18n.T("Port.UpdatedText", "OWLCMS "+version, newPort), w)
		},
		w,
	)
	d.Show()
}

func refreshAvailableVersions(w fyne.Window) {
	// Reset release-related state to mirror a fresh app start.
	showPrereleases = false
	allReleases = nil
	if prereleaseCheckbox != nil {
		prereleaseCheckbox.Checked = false
		prereleaseCheckbox.Refresh()
	}

	go func() {
		releases, err := fetchReleases()
		if err != nil {
			fyne.Do(func() {
				shared.ShowError(i18n.Error("Error.Refresh", err), w)
			})
			return
		}

		fyne.Do(func() {
			allReleases = releases
			// Rebuild the download UI as if the app just started.
			setupReleaseDropdown(w)
			recomputeVersionList(w)
			checkForNewerVersion()
			if downloadContainer != nil {
				downloadContainer.Refresh()
			}
		})
	}()
}

// initializeOwlcmsTab handles the async initialization of the OWLCMS tab
func initializeOwlcmsTab(w fyne.Window) {
	running, err := FindRunningOwlcms()
	if err != nil {
		log.Printf("Cannot determine whether OWLCMS is running: %v", err)
	}
	fyne.Do(func() {
		if reconnectOwlcmsRuntime(running) {
			log.Println("OWLCMS tab reattached to existing runtime")
			return
		}

		// Set the appropriate mode based on installed versions
		if len(getAllInstalledVersions()) == 0 {
			setOwlcmsTabModeUninstalled(w)
		} else {
			setOwlcmsTabModeInstalled(w)
		}
		log.Println("OWLCMS tab setup done.")
	})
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

// setOwlcmsTabModeUninstalled is the ONLY way to show the "0 installed versions" UI.
// It must NOT show the download section.
func setOwlcmsTabModeUninstalled(w fyne.Window) {
	showInstallMode()
	resetToExplainMode(w)
	log.Printf("UI Mode: Uninstalled (0 versions)")
}

// setOwlcmsTabModeInstalled is the ONLY way to show the "≥1 installed versions" UI.
// It MUST show BOTH the version list and the download section.
func setOwlcmsTabModeInstalled(w fyne.Window) {
	if IsRunning() {
		log.Printf("UI Mode: Running - not switching to installed mode")
		return
	}

	showVersionListMode()
	// Fetch releases first so update buttons can be computed
	setupReleaseDropdown(w)
	// Now recompute list with release info available
	recomputeVersionList(w)
	checkForNewerVersion()
	if stopButton != nil {
		stopButton.Hide()
	}
	if statusLabel != nil {
		statusLabel.Hide()
	}

	log.Printf("UI Mode: Installed (versions=%d; list+download visible)", len(getAllInstalledVersions()))
}

// setOwlcmsTabMode is the single switch deciding which of the two modes to show.
// This prevents any code path from leaving the version list visible without the
// matching download section.
func setOwlcmsTabMode(w fyne.Window) {
	if len(getAllInstalledVersions()) == 0 {
		setOwlcmsTabModeUninstalled(w)
		return
	}
	setOwlcmsTabModeInstalled(w)
}

func goBackToMainScreen() {
	setOwlcmsTabMode(mainWindow)
}

func restoreOwlcmsRunningUI(version, port string, pid int) {
	currentVersion = version
	showOwlcmsRunning(version, port, pid)
	configureTrackerConnectionUI(version, nil)
	go func() {
		running := runningBuiltinTracker()
		fyne.Do(func() { showBuiltinTrackerLink(running) })
	}()
	hideStartupLogArea()
	stopContainer.Refresh()
}

// redrawRunningDisplay shows the running OWLCMS after the tab was created again. The texts of an OWLCMS that is
// starting or stopping are left as they are: they change when it is ready or stopped.
func redrawRunningDisplay() {
	setOwlcmsTabModeRunning()
	if activeRuntime == nil || !urlLink.Visible() || stopInProgress.Load() {
		return
	}
	showOwlcmsRunning(currentVersion, activeRuntime.Port, activeRuntime.PID)
	configureTrackerConnectionUI(currentVersion, shownLaunchParams)
}

func showOwlcmsRunning(version, port string, pid int) {
	stopButton.SetText(i18n.T("Program.StopVersion", "OWLCMS "+version))
	stopButton.Show()
	statusLabel.SetText(i18n.T("Program.Running", "OWLCMS", pid, port))
	statusLabel.Show()
	stopContainer.Show()
	setOwlcmsTabModeRunning()

	url := fmt.Sprintf("http://localhost:%s", port)
	urlLink.SetURLFromString(url)
	urlLink.SetText(i18n.T("Program.OpenInBrowser", "OWLCMS"))
	urlLink.Show()
	configureTokenUI()

	appDir := filepath.Join(installDir, version)
	appDirLink.SetText(i18n.T("Program.OpenDirectory", "OWLCMS "+version))
	appDirLink.SetURL(nil)
	appDirLink.OnTapped = func() {
		shared.OpenFileExplorer(appDir)
	}
	appDirLink.Show()
	configureTailLogLink(version, appDir)
}

// configureTokenUI offers to copy the token the running OWLCMS expects for maintenance requests (simulation page,
// stop); the token itself is not displayed. The row is hidden when that OWLCMS was launched without one.
func configureTokenUI() {
	if runningOwlcmsToken() == "" {
		tokenRow.Hide()
		return
	}
	tokenLabel.SetText(i18n.T("Owlcms.Token"))
	tokenRow.Show()
}

// configureTrackerConnectionUI shows the trackers OWLCMS is connected to; params is nil for an OWLCMS that was already
// running.
func configureTrackerConnectionUI(version string, params *owlcmsLaunchParams) {
	shownLaunchParams = params
	connectionURL := ""
	if params != nil {
		showBuiltinTrackerLink(params.BuiltinTracker)
		connectionURL = params.TrackerURL
	}
	if connectionURL == "" && (params == nil || !params.SeparateTrackerSkipped) {
		connectionURL = GetTrackerConnectionURLForRelease(version)
	}
	if params != nil && params.BuiltinTracker != nil && connectionURL == params.BuiltinTracker.url() {
		// the saved address is the one of the built-in tracker
		connectionURL = ""
	}
	showSeparateTracker(connectionURL)
}

func showBuiltinTrackerLink(connection *builtinTracker) {
	if connection == nil {
		builtinTrackerLink.Hide()
	} else {
		if err := builtinTrackerLink.SetURLFromString("http://localhost:" + connection.Port); err != nil {
			log.Printf("Invalid built-in tracker address: %v", err)
			return
		}
		builtinTrackerLink.Show()
	}
	refreshTrackerConnectionRow()
}

// refreshTrackerConnectionRow shows the row when it has something to show.
func refreshTrackerConnectionRow() {
	if builtinTrackerLink.Visible() || separateTrackerRow.Visible() {
		trackerConnectionRow.Show()
	} else {
		trackerConnectionRow.Hide()
	}
	trackerConnectionRow.Refresh()
}

func showSeparateTracker(connectionURL string) {
	defer refreshTrackerConnectionRow()
	separateTrackerRow.Hide()
	if connectionURL == "" {
		return
	}
	trackerConnectionLabel.SetText(i18n.T("Connection.Connecting", connectionURL) + "  ")

	browserURL, err := url.Parse(connectionURL)
	if err != nil {
		return
	}
	switch browserURL.Scheme {
	case "ws":
		browserURL.Scheme = "http"
	case "wss":
		browserURL.Scheme = "https"
	default:
		return
	}
	browserURL.Path = ""
	trackerURLLink.SetURL(browserURL)
	trackerURLLink.SetText(i18n.T("Program.OpenInBrowser", "Tracker"))
	separateTrackerRow.Show()
}

// reconnectOwlcmsRuntime attaches the UI to the OWLCMS listening on its port.
// An OWLCMS still supervised by another live Control Panel is left to it; the
// launch then reports the port as in use.
func reconnectOwlcmsRuntime(running *RunningOwlcms) bool {
	if running == nil {
		clearRuntimeState()
		releaseJavaLock()
		return false
	}
	a := running.Assessment
	if a.ParentKind == portowner.ParentSupervisor && portowner.Classify(*a.Parent) == portowner.KindControlPanel {
		log.Printf("OWLCMS PID %d on port %s belongs to Control Panel PID %d; not reattaching",
			a.Listener.PID, running.Port, a.Parent.PID)
		return false
	}

	version := running.Version
	if version == "" {
		version = GetLastRunVersion()
	}
	// A MainWrapper parent means a detached daemon launch; such an OWLCMS must
	// outlive this control panel. Anything else closes with it, as before.
	daemon := a.ParentKind == portowner.ParentSupervisor && portowner.Classify(*a.Parent) == portowner.KindMainWrapper
	log.Printf("Reattaching to OWLCMS PID %d on port %s (version %q, daemon %v)", a.Listener.PID, running.Port, version, daemon)
	activeRuntime = &shared.RuntimeMetadata{PID: int(a.Listener.PID), Version: version, Port: running.Port, Daemon: daemon,
		// read from the process environment so the copy icon and the clean stop keep working
		Token: strings.TrimSpace(portowner.EnvValue(a.Listener.PID, controlPanelTokenEnv))}
	restoreOwlcmsRunningUI(version, running.Port, int(a.Listener.PID))
	return true
}

// checkJava checks for Java and downloads it if not found
func checkJava(statusLabel *widget.Label) error {
	statusLabel.SetText(i18n.T("Java.Checking"))
	statusLabel.Refresh()
	statusLabel.Show()
	if stopButton != nil {
		stopButton.Hide()
	}
	if stopContainer != nil {
		stopContainer.Show()
	}
	if versionContainer != nil {
		versionContainer.Hide()
	}
	// Don't hide downloadContainer during Java check - it will be restored after

	err := javacheck.CheckJava(statusLabel)
	if err != nil {
		statusLabel.SetText(i18n.T("Java.InstallFailed"))
		statusLabel.Refresh()
		return err
	}

	statusLabel.Hide()
	return nil
}

func checkForNewerVersion() {
	latestInstalled := findLatestInstalled()

	if latestInstalled != "" {
		updateExplanation()
	}

	if latestInstalled == "" {
		messageBox := container.NewHBox(
			widget.NewLabel(i18n.T("Tab.NoVersion")),
		)
		updateTitleContainer.Objects = []fyne.CanvasObject{messageBox}
		updateTitleContainer.Refresh()
		updateTitleContainer.Show()
		return
	}

	log.Printf("Latest installed version: %s\n", latestInstalled)

	if updates := shared.SelectUpdates(getAllInstalledVersions(), allReleases); len(updates) > 0 {
		messageBox := shared.CreateUpdatesNotification(updates, i18n.T("Tab.InstallAsNew"),
			GetReleaseTagURL,
			func(version string) { confirmAndDownloadVersion(version, mainWindow) },
			releasesPageLink)
		updateTitleContainer.Objects = []fyne.CanvasObject{messageBox}
		updateTitleContainer.Refresh()
		updateTitleContainer.Show()
		return
	}

	// If we get here, no newer version was found
	// Choose the correct releases repo for prerelease installs
	releaseURL := GetReleaseTagURL(latestInstalled)
	parsedURL, _ := url.Parse(releaseURL)
	releaseNotesLink.SetURL(parsedURL)
	// Ensure the release notes hyperlink is visible for both stable and prerelease cases
	releaseNotesLink.Show()

	// Log what we think is installed for debugging
	log.Printf("OWLCMS:updateTitle - latestInstalled=%q installedVersions=%v", latestInstalled, getAllInstalledVersions())

	messageBox := container.NewHBox(
		widget.NewLabel(func() string {
			if containsPreReleaseTag(latestInstalled) {
				return i18n.T("Tab.LatestPrerelease", latestInstalled)
			}
			return i18n.T("Tab.LatestStable", latestInstalled)
		}()),
		releaseNotesLink,
		releasesPageLink(latestInstalled),
	)
	updateTitleContainer.Objects = []fyne.CanvasObject{messageBox}
	updateTitleContainer.Refresh()
	updateTitleContainer.Show()
	downloadButtonTitle.Show()
	if releaseDropdown != nil {
		// Only auto-hide the dropdown when downloads are not expanded.
		// If the user is interacting with the prerelease toggle, keep it visible.
		if !downloadsShown {
			releaseDropdown.Hide()
		}
	}
	if downloadContainer != nil {
		downloadContainer.Refresh()
	}
}

func updateExplanation() {
	if len(allReleases) == 0 {
		if !downloadsShown {
			return
		}
		downloadContainer.Objects = []fyne.CanvasObject{
			widget.NewLabel(i18n.T("Tab.NotConnected")),
		}
		downloadContainer.Refresh()
		return
	}
	log.Printf("len(allReleases) = %d\n", len(allReleases))
	x := getAllInstalledVersions()
	log.Printf("Updating explanation %d\n", len(x))
	if len(x) == 0 {
		downloadContainer.Remove(singleOrMultiVersionLabel)
		downloadContainer.Refresh()
	} else if len(x) == 1 {
		downloadContainer.Remove(singleOrMultiVersionLabel)

		// Same rule as the Update button, so the message only shows when the button does.
		mostRecent, err := shared.GetMostRecentUpdate(x[0], allReleases)
		if err == nil && shared.CompareVersions(mostRecent, x[0]) {
			if len(downloadContainer.Objects) > 0 {
				downloadContainer.Objects = append(downloadContainer.Objects[:1], append([]fyne.CanvasObject{singleOrMultiVersionLabel}, downloadContainer.Objects[1:]...)...)
			} else {
				downloadContainer.Objects = append([]fyne.CanvasObject{singleOrMultiVersionLabel}, downloadContainer.Objects...)
			}
			singleOrMultiVersionLabel.SetText(i18n.T("Tab.UpdateAboveCopied"))
		}
	} else {
		singleOrMultiVersionLabel.SetText(i18n.T("Tab.SeveralVersionsImport", i18n.T("Common.Import")))
	}
	singleOrMultiVersionLabel.Wrapping = fyne.TextWrapWord
	singleOrMultiVersionLabel.Show()
	singleOrMultiVersionLabel.Refresh()
}

func computeVersionScrollHeight(numVersions int) float32 {
	minHeight := 140 // ensure a reasonable minimum vertical space for the version list
	rowHeight := 50
	return float32(minHeight + (rowHeight * min(numVersions, 4)))
}

func uninstallAll() {
	w := fyne.CurrentApp().Driver().AllWindows()[0]
	dialog.ShowConfirm(i18n.T("Uninstall.Title"), i18n.T("Uninstall.TextOwlcms"), func(confirm bool) {
		if !confirm {
			return
		}
		log.Printf("Removing all data from: %s\n", installDir)
		shared.RunWithBusyDialog(w, i18n.T("Version.Removing", "OWLCMS"),
			func() error { return os.RemoveAll(installDir) },
			func(err error) {
				if err != nil {
					log.Printf("Failed to remove all data: %v\n", err)
					shared.ShowError(i18n.Error("Uninstall.Failed", err), w)
					return
				}
				log.Println("All data removed successfully")
				dialog.ShowInformation(i18n.T("Common.Success"), i18n.T("Uninstall.Done"), w)
				// Do not quit the control panel. Refresh the UI so the uninstalled explanation appears.
				setOwlcmsTabMode(mainWindow)
			})
	}, w)
}

// HandleSignalCleanup handles cleanup when the application receives a signal
func HandleSignalCleanup() {
	if currentProcess != nil && currentProcess.Process != nil {
		pid := currentProcess.Process.Pid
		log.Printf("Stopping OWLCMS %s (PID: %d)...\n", currentVersion, pid)

		// Set the killedByUs flag first so the monitoring goroutine knows this was intentional
		killedByUs = true

		// Use forceful termination since we need to exit quickly
		_ = currentProcess.Process.Kill()
		stopBuiltinTrackerOnExit()
		clearRuntimeState()
		releaseJavaLock()
		return
	}

	if activeRuntime != nil {
		killedByUs = true
		killRunningOwlcmsNow()
		stopBuiltinTrackerOnExit()
		clearRuntimeState()
		releaseJavaLock()
	}
}

func stopBuiltinTrackerOnExit() {
	if err := StopBuiltinTracker(); err != nil {
		log.Printf("Could not stop the built-in tracker on exit: %v", err)
	}
}

// killRunningOwlcmsNow terminates the OWLCMS listening on its port without
// asking it to stop first.
func killRunningOwlcmsNow() {
	running, err := FindRunningOwlcms()
	if err != nil || running == nil {
		log.Printf("No OWLCMS to stop on exit: %v", err)
		return
	}
	listener := running.Assessment.Listener
	portNum, _ := strconv.Atoi(running.Port)
	report := func(line string) { log.Printf("Stopping OWLCMS on exit: %s", line) }
	if err := portowner.Stop(listener, func() error { return portowner.ValidateListener(listener, portNum) }, report); err != nil {
		log.Printf("Could not stop OWLCMS PID %d on exit: %v", listener.PID, err)
	}
}

// IsRunning returns true if OWLCMS is currently running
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

// StopRunningProcess stops the running OWLCMS process
func StopRunningProcess(w fyne.Window) {
	if currentProcess != nil && currentProcess.Process != nil {
		log.Println("Stopping OWLCMS process")
		stopProcess(currentVersion, stopButton, downloadContainer, versionContainer, statusLabel, w)
		return
	}

	if activeRuntime != nil {
		log.Println("Stopping attached OWLCMS process")
		stopProcess(currentVersion, stopButton, downloadContainer, versionContainer, statusLabel, w)
	}
}
