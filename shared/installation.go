package shared

import (
	"controlpanel/shared/i18n"
	"log"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// ModulePresence represents whether each module is installed and the
// filesystem paths that were checked.
type ModulePresence struct {
	OWLCMS      bool
	Tracker     bool
	Firmata     bool
	Video       bool
	OWLCMSPath  string
	TrackerPath string
	FirmataPath string
	VideoPath   string
}

// DetectInstalledModules checks for presence of module installation
// directories using the exact paths provided by each package. It logs
// each path checked and whether it was found.
func DetectInstalledModules(owlcmsPath, trackerPath, firmataPath, videoPath string) ModulePresence {
	owlexists := dirExists(owlcmsPath)
	trackerexists := dirExists(trackerPath)
	firmataexists := dirExists(firmataPath)
	videoexists := dirExists(videoPath)

	log.Printf("DetectInstalledModules: checked OWLCMS path=%s exists=%v", owlcmsPath, owlexists)
	log.Printf("DetectInstalledModules: checked Tracker path=%s exists=%v", trackerPath, trackerexists)
	log.Printf("DetectInstalledModules: checked Firmata path=%s exists=%v", firmataPath, firmataexists)
	log.Printf("DetectInstalledModules: checked Video path=%s exists=%v", videoPath, videoexists)

	return ModulePresence{
		OWLCMS:      owlexists,
		Tracker:     trackerexists,
		Firmata:     firmataexists,
		Video:       videoexists,
		OWLCMSPath:  owlcmsPath,
		TrackerPath: trackerPath,
		FirmataPath: firmataPath,
		VideoPath:   videoPath,
	}
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	if err != nil {
		return false
	}
	return info.IsDir()
}

// ProcessLocalZipFile handles a ZIP file selected from the file system.
// installFunc is called with (zipPath, version) to perform the actual installation.
// versionPlaceholder is the example version shown in the manual entry dialog (e.g., "1.2.3" or "4.24.1").
func ProcessLocalZipFile(zipPath string, w fyne.Window, versionPlaceholder string,
	installFunc func(zipPath, version string)) {
	// Extract version number from filename if possible
	fileName := filepath.Base(zipPath)
	version, err := ExtractVersionFromFilename(fileName)

	// If version couldn't be determined, ask the user
	if err != nil {
		content := widget.NewEntry()
		content.SetPlaceHolder(versionPlaceholder)

		message := widget.NewLabel(i18n.T("Version.EnterText"))
		message.Wrapping = fyne.TextWrapWord

		formContent := container.NewVBox(message, content)

		versionDialog := dialog.NewCustomConfirm(
			i18n.T("Version.EnterTitle"),
			i18n.T("Common.Install"),
			i18n.T("Fyne.Cancel"),
			formContent,
			func(confirmed bool) {
				if !confirmed || content.Text == "" {
					return
				}

				if IsValidSemVer(content.Text) {
					installFunc(zipPath, content.Text)
				} else {
					ShowError(i18n.Error("Version.EnterInvalid", versionPlaceholder), w)
				}
			},
			w,
		)
		versionDialog.Show()
		return
	}

	// We have a valid version, proceed with installation
	installFunc(zipPath, version)
}
