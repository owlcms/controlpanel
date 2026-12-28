package dialog

import (
	"controlpanel/shared/i18n"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// ShowWideError displays an error dialog with proper width for long messages
func ShowWideError(err error, w fyne.Window) {
	// Use standard ShowError which blocks until dismissed
	dialog.ShowError(i18n.Localized(err), w)
}

// NewDownloadDialog creates a consistent download dialog with a progress bar and cancel button
func NewDownloadDialog(title string, window fyne.Window, cancel chan bool) (dialog.Dialog, *widget.ProgressBar) {
	progressBar := widget.NewProgressBar()

	content := container.NewVBox(progressBar)
	progressDialog := dialog.NewCustom(title, i18n.T("Fyne.Cancel"), content, window)

	var once sync.Once
	progressDialog.SetOnClosed(func() {
		once.Do(func() {
			close(cancel)
		})
	})

	// Set a consistent width for the dialog
	progressDialog.Resize(fyne.NewSize(400, 200))

	return progressDialog, progressBar
}
