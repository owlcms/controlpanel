//go:build !linux

package tracker

import (
	"controlpanel/shared/i18n"
	"fyne.io/fyne/v2"
	"github.com/sqweek/dialog"
)

// selectLocalZip shows a native sqweek file chooser on Windows and macOS.
func selectLocalZip(_ fyne.Window, cb func(path string, err error)) {
	// Run in a goroutine because sqweek blocks the thread.
	go func() {
		path, err := dialog.File().Filter(i18n.T("Zip.Filter"), "zip").Title(i18n.T("Zip.ChooseOpen", "Tracker")).Load()
		if err != nil {
			// If user cancelled, return nil error and empty path
			if err == dialog.ErrCancelled {
				cb("", nil)
				return
			}
			cb("", err)
			return
		}
		cb(path, nil)
	}()
}

// selectSaveZip shows a native sqweek file save dialog on Windows and macOS.
func selectSaveZip(_ fyne.Window, defaultFilename string, cb func(path string, err error)) {
	// Run in a goroutine because sqweek blocks the thread.
	go func() {
		path, err := dialog.File().Filter(i18n.T("Zip.Filter"), "zip").Title(i18n.T("Zip.ChooseSave", "Tracker")).SetStartFile(defaultFilename).Save()
		if err != nil {
			// If user cancelled, return nil error and empty path
			if err == dialog.ErrCancelled {
				cb("", nil)
				return
			}
			cb("", err)
			return
		}
		cb(path, nil)
	}()
}
