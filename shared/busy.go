package shared

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// RunWithBusyDialog acknowledges a long operation, such as a removal, while it runs in the background. done runs on the
// UI thread once the dialog is closed.
func RunWithBusyDialog(w fyne.Window, message string, work func() error, done func(error)) {
	busy := dialog.NewCustomWithoutButtons(message,
		container.NewVBox(widget.NewProgressBarInfinite()), w)
	busy.Resize(fyne.NewSize(380, 120))
	busy.Show()
	go func() {
		err := work()
		fyne.Do(func() {
			busy.Hide()
			done(err)
		})
	}()
}
