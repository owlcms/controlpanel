package shared

import (
	"controlpanel/shared/i18n"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
)

// ShowError is dialog.ShowError with the text of the error in the language of the user.
func ShowError(err error, w fyne.Window) {
	dialog.ShowError(i18n.Localized(err), w)
}
