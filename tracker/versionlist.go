package tracker

import (
	"controlpanel/shared/i18n"
	"errors"
	"fmt"
	"image/color"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"controlpanel/shared"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"github.com/Masterminds/semver/v3"
)

var (
	versionList     *widget.List
	latestInstalled string
)

func getAllInstalledVersions() []string {
	trackerDir := installDir
	entries, err := os.ReadDir(trackerDir)
	if err != nil {
		return nil
	}

	type versionWithMeta struct {
		semver   *semver.Version
		original string
	}

	var versions []versionWithMeta
	for _, entry := range entries {
		if entry.IsDir() {
			// Try to parse the directory name, stripping build metadata for comparison
			baseVersion, _ := shared.ParseVersionWithBuild(entry.Name())
			v, err := semver.NewVersion(baseVersion)
			if err == nil {
				versions = append(versions, versionWithMeta{
					semver:   v,
					original: entry.Name(),
				})
			}
		}
	}

	// Sort by semver (build metadata is ignored in comparison)
	sort.Slice(versions, func(i, j int) bool {
		return versions[j].semver.LessThan(versions[i].semver)
	})

	var versionStrings []string
	for _, v := range versions {
		versionStrings = append(versionStrings, v.original)
	}

	return versionStrings
}

// GetAllInstalledVersions returns all installed versions sorted by semver descending.
func GetAllInstalledVersions() []string {
	return getAllInstalledVersions()
}

func shouldShowOwlcmsVersionWarning() bool {
	owlcmsDir := shared.GetOwlcmsInstallDir()
	entries, err := os.ReadDir(owlcmsDir)
	if err != nil {
		return false
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		// Use semver parsing, but only enforce major version >= 64.
		v, err := semver.NewVersion(entry.Name())
		if err != nil {
			continue
		}
		if v.Major() < 64 {
			return true
		}
	}

	return false
}

func createVersionList(w fyne.Window, stopBtn *widget.Button) *widget.List {
	versions := getAllInstalledVersions()

	versionList = widget.NewList(
		func() int { return len(versions) },
		func() fyne.CanvasObject {
			// Template item for the version list
			label := widget.NewLabelWithStyle("LabelTemplate", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			launchButton := widget.NewButton("ButtonTemplate", nil)
			launchButton.Resize(fyne.NewSize(80, 25))
			launchButton.Importance = widget.HighImportance
			buttonContainer := container.NewHBox(
				container.NewPadded(launchButton),
				layout.NewSpacer(),
			)
			grid := container.New(layout.NewHBoxLayout(), container.NewGridWrap(fyne.NewSize(250, 25), label), buttonContainer)
			return grid
		},
		func(index widget.ListItemID, item fyne.CanvasObject) {
			version := versions[index]

			grid := item.(*fyne.Container)

			label := grid.Objects[0].(*fyne.Container).Objects[0].(*widget.Label)
			label.SetText(version)
			label.TextStyle = fyne.TextStyle{Bold: true}
			label.Refresh()

			buttonContainer := grid.Objects[1].(*fyne.Container)
			buttonContainer.RemoveAll()

			createLaunchButton(w, version, stopBtn, buttonContainer)
			createVersionOptionsButton(w, version, buttonContainer)
			createFilesButton(version, w, buttonContainer)
			if len(allReleases) > 0 {
				createUpdateButton(version, w, buttonContainer)
			}
			if len(versions) > 1 {
				createImportButton(versions, version, w, buttonContainer)
			}
			shared.CreateDuplicateButton(installDir, version, w, buttonContainer, func(newVersion string) {
				recomputeVersionList(w)
			})
			shared.CreateRenameButton(installDir, version, w, buttonContainer, func(newVersion string) {
				recomputeVersionList(w)
			})
			createRemoveButton(version, w, buttonContainer)
			buttonContainer.Add(layout.NewSpacer())
			buttonContainer.Refresh()
		},
	)

	versionList.OnSelected = func(id widget.ListItemID) {
		if id < len(versions) {
			log.Printf("Selected version: %s\n", versions[id])
		}
	}

	if len(versions) > 0 {
		versionList.Select(0)
	}

	if latest := findLatestInstalled(); latest != "" {
		for i, v := range versions {
			if v == latest {
				versionList.Select(i)
				break
			}
		}
	}

	return versionList
}

func createVersionOptionsButton(w fyne.Window, version string, buttonContainer *fyne.Container) {
	menuItems := []*fyne.MenuItem{
		fyne.NewMenuItem(i18n.T("Port.Number"), func() {
			showPortNumberDialogForVersion(w, version)
		}),
		fyne.NewMenuItem(i18n.T("Key.Label"), func() {
			showSharedKeyDialog(w, version)
		}),
	}

	buttonContainer.Add(container.NewPadded(shared.CreateMenuButton("Options", menuItems)))
}

func createImportButton(versions []string, version string, w fyne.Window, buttonContainer *fyne.Container) {
	importButton := widget.NewButton(i18n.T("Common.Import"), nil)
	importButton.Show()
	importButton.OnTapped = func() {
		sourceVersions := filterVersions(versions, version)
		sourceVersionDropdown := widget.NewSelect(sourceVersions, func(selected string) {})

		label := widget.NewLabel(i18n.T("Import.CopyText"))
		label.Wrapping = fyne.TextWrapWord
		selectContainer := container.NewGridWrap(fyne.NewSize(420, 35), sourceVersionDropdown)
		content := container.NewVBox(label, selectContainer)

		d := dialog.NewCustomConfirm(i18n.T("Import.Title"),
			i18n.T("Common.Import"),
			i18n.T("Fyne.Cancel"),
			content,
			func(ok bool) {
				if !ok {
					return
				}

				sourceVersion := sourceVersionDropdown.Selected
				if sourceVersion == "" {
					shared.ShowError(i18n.Error("Import.SourceRequired"), w)
					return
				}

				sourceDir := filepath.Join(installDir, sourceVersion)
				destDir := filepath.Join(installDir, version)

				if _, err := os.Stat(sourceDir); os.IsNotExist(err) {
					shared.ShowError(i18n.Error("Version.NotFound", sourceVersion), w)
					return
				}

				performImport := func(allowMismatchedCustomBuilds bool) {
					choosePlugins := shared.AskTrackerPlugins(w, sourceVersion, version)
					go func() {
						_, err := importDataAndConfig(sourceVersion, version, allowMismatchedCustomBuilds, choosePlugins)
						fyne.Do(func() {
							if errors.Is(err, shared.ErrTrackerPluginsCancelled) {
								return
							}
							if err != nil {
								shared.ShowError(i18n.Error("Import.Failed", err), w)
								return
							}
							dialog.ShowInformation(i18n.T("Import.Complete"), i18n.T("Import.CompleteText", sourceVersion, version), w)
						})
					}()
				}

				sourcePlugins, sourceIsCustom := readCustomBuildPlugins(sourceDir)
				destPlugins, destIsCustom := readCustomBuildPlugins(destDir)

				switch {
				case !sourceIsCustom && !destIsCustom:
					// Neither is custom — proceed normally
					performImport(false)

				case sourceIsCustom && destIsCustom && customBuildPluginsEqual(sourcePlugins, destPlugins):
					// Same custom plugins on both sides — warn then allow
					showCustomBuildWarning(
						w,
						importMatchedCustomBuildWarning(sourceVersion, version, sourcePlugins),
						i18n.T("Import.ContinueImport"),
						i18n.T("Import.AbandonImport"),
						func() { performImport(false) },
					)

				case sourceIsCustom && destIsCustom:
					// Both custom but different plugin lists — warn strongly, allow if user is sure
					showCustomBuildWarning(
						w,
						importMismatchedCustomBuildWarning(sourceVersion, version, sourcePlugins, destPlugins),
						i18n.T("Import.ContinueImport"),
						i18n.T("Import.AbandonImport"),
						func() { performImport(true) },
					)

				default:
					// One side custom, one side standard — hard block
					msg := importBlockMessage(sourceVersion, version, sourcePlugins, sourceIsCustom, destPlugins, destIsCustom)
					dialog.ShowError(errors.New(msg), w)
				}
			},
			w)
		d.Show()
	}
	buttonContainer.Add(container.NewPadded(importButton))
}

func createUpdateButton(version string, w fyne.Window, buttonContainer *fyne.Container) {
	// Only the installed versions that could be an update of this one matter: having the
	// latest stable release installed must not hide the update of a prerelease, and vice versa.
	mostRecent, err := shared.GetMostRecentUpdate(version, allReleases)
	if err != nil {
		log.Printf("no update for %s: %v", version, err)
		return
	}
	latestInstalled, _ := shared.GetMostRecentUpdate(version, getAllInstalledVersions())
	if latestInstalledBase, _ := shared.ParseVersionWithBuild(latestInstalled); latestInstalledBase == mostRecent {
		// there is no point in updating since the most recent version is already installed
		return
	}

	updateButton := widget.NewButton("", nil)
	if adjustUpdateButton(mostRecent, version, updateButton, buttonContainer, w) {
		buttonContainer.Add(container.NewPadded(updateButton))
	}
}

func createRemoveButton(version string, w fyne.Window, buttonContainer *fyne.Container) {
	removeButton := widget.NewButton(i18n.T("Common.Remove"), nil)
	removeButton.OnTapped = func() {
		dialog.ShowConfirm(i18n.T("Version.RemoveTitle"),
			i18n.T("Version.RemoveText", "Tracker "+version),
			func(ok bool) {
				if !ok {
					return
				}

				log.Printf("Removing version %s\n", version)
				shared.RunWithBusyDialog(w, i18n.T("Version.Removing", "Tracker "+version),
					func() error { return RemoveInstalledVersion(version) },
					func(err error) {
						if err != nil {
							shared.ShowError(i18n.Error("Version.RemoveFailed", "Tracker "+version, err), w)
							return
						}

						log.Print("Reinitializing version list")
						recomputeVersionList(w)

						latestInstalled = findLatestInstalled()
						log.Printf("latestInstalled: %s\n", latestInstalled)
						checkForNewerVersion()
						downloadContainer.Refresh()
					})
			},
			w)
	}
	buttonContainer.Add(container.NewPadded(removeButton))
}

func createFilesButton(version string, w fyne.Window, buttonContainer *fyne.Container) *widget.Button {
	filesButton := widget.NewButton(i18n.T("Common.Files"), nil)
	filesButton.Resize(fyne.NewSize(80, 25))
	filesButton.SetText(i18n.T("Common.Files"))
	filesButton.OnTapped = func() {
		versionDir := filepath.Join(installDir, version)
		if err := shared.OpenFileExplorer(versionDir); err != nil {
			shared.ShowError(i18n.Error("Error.OpenDirectory", err), w)
		}
	}
	buttonContainer.Add(container.NewPadded(filesButton))
	return filesButton
}

// NewGreenButton creates a green-styled button
func NewGreenButton(label string, tapped func()) *widget.Button {
	btn := widget.NewButton(label, tapped)
	btn.Importance = widget.SuccessImportance
	return btn
}

func createLaunchButton(w fyne.Window, version string, stopBtn *widget.Button, buttonContainer *fyne.Container) {
	launchButton := NewGreenButton(i18n.T("Common.Launch"), nil)
	launchButton.OnTapped = func() {
		if currentProcess != nil || automaticStarting.Load() {
			shared.ShowError(i18n.Error("Program.AlreadyRunning", "Tracker"), w)
			return
		}

		shared.EnsureRuntimesThen(w, shared.Runtimes{Node: true}, func() {
			log.Printf("Launching version %s\n", version)

			if err := launchTracker(version, launchButton, stopBtn); err != nil {
				shared.ShowError(err, w)
				return
			}
		})
	}
	buttonContainer.Add(container.NewPadded(launchButton))
}

func adjustUpdateButton(mostRecent string, version string, updateButton *widget.Button, buttonContainer *fyne.Container, w fyne.Window) bool {
	if shared.CompareVersions(mostRecent, version) {
		updateButton.SetText(i18n.T("Version.UpdateTo", mostRecent))
		updateButton.OnTapped = func() {
			confirmUpdateVersion(version, mostRecent, w)
		}
		updateButton.Refresh()
		return true
	} else {
		buttonContainer.Refresh()
		return false
	}
}

func confirmUpdateVersion(existingVersion string, targetVersion string, w fyne.Window) {
	currentVersionDir := filepath.Join(installDir, existingVersion)
	_, isCustom := readCustomBuildPlugins(currentVersionDir)
	if !isCustom {
		updateVersion(existingVersion, targetVersion, w)
		return
	}

	dialog.ShowError(errors.New(updateCustomBuildBlockMessage(existingVersion, targetVersion)), w)
}

func showCustomBuildWarning(w fyne.Window, message, continueLabel, abandonLabel string, onContinue func()) {
	label := widget.NewLabel(message)
	label.Wrapping = fyne.TextWrapWord

	d := dialog.NewCustomConfirm(
		i18n.T("Custom.Title"),
		abandonLabel,
		continueLabel,
		container.NewPadded(label),
		func(ok bool) {
			if ok {
				// "Abandon" (the default) was clicked — do nothing
				return
			}

			// "Continue" was explicitly chosen by the user
			onContinue()
		},
		w,
	)
	d.Show()
}

func updateVersion(existingVersion string, targetVersion string, w fyne.Window) {
	var actionProgressBar *widget.ProgressBar
	var actionMessageLabel *widget.Label
	var actionProgressDialog dialog.Dialog
	if w != nil {
		actionProgressBar = widget.NewProgressBar()
		actionProgressBar.SetValue(0.01)
		actionMessageLabel = widget.NewLabel(i18n.T("Install.Downloading", "Tracker "+targetVersion))
		actionProgressDialog = dialog.NewCustom(
			i18n.T("Install.Updating", "Tracker"),
			i18n.T("Common.PleaseWait"),
			container.NewVBox(actionMessageLabel, actionProgressBar),
			w)
		actionProgressDialog.Show()
	}

	runActionUpdate := func() {
		downloadProgress := func(downloaded, total int64) {
			if total > 0 && actionProgressBar != nil {
				value := float64(downloaded) / float64(total)
				fyne.Do(func() { actionProgressBar.SetValue(value) })
			}
		}
		extractProgress := func(extracted, total int64) {
			if total > 0 && actionProgressBar != nil {
				value := float64(extracted) / float64(total)
				fyne.Do(func() {
					if actionMessageLabel != nil {
						actionMessageLabel.SetText(i18n.T("Install.ExtractingFiles"))
					}
					actionProgressBar.SetValue(value)
				})
			}
		}

		var choosePlugins shared.ChooseTrackerPlugins
		if w != nil {
			choosePlugins = shared.AskTrackerPlugins(w, existingVersion, targetVersion)
		}
		actionResult, actionErr := UpdateRelease(existingVersion, targetVersion, downloadProgress, extractProgress, choosePlugins)
		if w == nil {
			if actionErr != nil {
				log.Printf("Error: %v", actionErr)
				return
			}
			log.Printf("Successfully updated to version %s\n", actionResult.Version)
			fmt.Printf("Successfully updated to version %s\n", actionResult.Version)
			return
		}

		fyne.Do(func() {
			actionProgressDialog.Hide()
			if errors.Is(actionErr, shared.ErrTrackerPluginsCancelled) {
				return
			}
			if actionErr != nil {
				shared.ShowError(actionErr, w)
				return
			}
			dialog.ShowInformation(i18n.T("Install.UpdateComplete"), i18n.T("Install.UpdateCompleteText", "Tracker", actionResult.Version), w)
			recomputeVersionList(w)
			latestInstalled = findLatestInstalled()
			checkForNewerVersion()
		})
	}
	if w != nil {
		go runActionUpdate()
	} else {
		runActionUpdate()
	}
}

func filterVersions(versions []string, currentVer string) []string {
	var filtered []string
	for _, version := range versions {
		if version != currentVer {
			filtered = append(filtered, version)
		}
	}
	return filtered
}

func copyFiles(srcDir, destDir string, alwaysCopy bool) error {
	var localDirModTime time.Time
	if !alwaysCopy {
		srcLocalDir := srcDir
		info, err := os.Stat(srcLocalDir)
		if err != nil {
			return err
		}
		localDirModTime = info.ModTime()
	}

	return filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		relPath, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}

		destPath := filepath.Join(destDir, relPath)

		if info.IsDir() {
			return shared.EnsureDir0755(destPath)
		}

		if !alwaysCopy {
			log.Printf("Comparing file timestamps: %s %s %s %s\n", path, info.ModTime(), destPath, localDirModTime)
			if info.ModTime().Before(localDirModTime) {
				return nil
			}
		}

		log.Printf("Copying file: %s to %s\n", path, destPath)

		srcFile, err := os.Open(path)
		if err != nil {
			return err
		}
		defer srcFile.Close()

		if err := shared.EnsureDir0755(filepath.Dir(destPath)); err != nil {
			return err
		}
		destFile, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode())
		if err != nil {
			return err
		}
		defer destFile.Close()

		_, err = io.Copy(destFile, srcFile)
		return err
	})
}

// RefreshVersionList refreshes the version list display
func RefreshVersionList(w fyne.Window) {
	recomputeVersionList(w)
}

func recomputeVersionList(w fyne.Window) {
	log.Println("Reinitializing version list")
	versionContainer.Objects = nil
	newVersionList := createVersionList(w, stopButton)

	numVersions := len(getAllInstalledVersions())
	versionScroll := container.NewVScroll(newVersionList)
	// Ensure the version scroll has enough height to display up to 4 rows
	versionScroll.SetMinSize(fyne.NewSize(0, computeVersionScrollHeight(numVersions)))
	center := container.NewStack(versionScroll)

	if numVersions == 0 {
		setTrackerTabModeUninstalled(w)
		return
	} else {
		versionScroll.Show()
		versionContainer.Show()
	}

	spacer := canvas.NewRectangle(color.Transparent)
	spacer.SetMinSize(fyne.NewSize(1, 8))
	contentObjects := []fyne.CanvasObject{spacer}
	if shouldShowOwlcmsVersionWarning() {
		warningLabel := widget.NewLabelWithStyle(i18n.T("Tab.OwlcmsRequired"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		warningLabel.Wrapping = fyne.TextWrapWord
		warningSpacer := canvas.NewRectangle(color.Transparent)
		warningSpacer.SetMinSize(fyne.NewSize(1, 6))
		contentObjects = append(contentObjects, warningLabel, warningSpacer)
	}
	contentObjects = append(contentObjects, center)
	content := container.NewVBox(contentObjects...)

	versionContainer.Objects = nil
	versionContainer.Add(content)

	// Update the explanation/status label
	updateExplanation()

	log.Println("Version list reinitialized")
}

func uninstallAll() {
	w := mainWindow
	dialog.ShowConfirm(i18n.T("Uninstall.Title"), i18n.T("Uninstall.Text"), func(confirm bool) {
		if !confirm {
			return
		}
		log.Printf("Removing all data from: %s\n", installDir)
		shared.RunWithBusyDialog(w, i18n.T("Version.Removing", "Tracker"),
			func() error { return os.RemoveAll(installDir) },
			func(err error) {
				if err != nil {
					log.Printf("Failed to remove all data: %v\n", err)
					shared.ShowError(i18n.Error("Uninstall.Failed", err), w)
					return
				}
				log.Println("All data removed successfully")
				dialog.ShowInformation(i18n.T("Common.Success"), i18n.T("Uninstall.Done"), w)
				// Refresh the tab so the uninstalled explanation appears
				recomputeVersionList(mainWindow)
			})
	}, w)
}
