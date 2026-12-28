package shared

import (
	"controlpanel/shared/i18n"
	"log"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// ShowUninstalledTabContent updates the provided `versionContainer` to show an
// markdown explanation, an optional "Use latest pre-release" checkbox, and an
// Install button.
// `installAction` receives the checkbox state (true = pre-release requested).
// `backgroundInit` is executed in a new goroutine so the caller can prepare
// downloads or other async initialization while the UI stays responsive.
func ShowUninstalledTabContent(versionContainer *fyne.Container, explanation string, installAction func(usePrerelease bool), backgroundInit func()) {
	explLabel := widget.NewRichTextFromMarkdown(explanation)

	usePrerelease := false
	prereleaseCheck := widget.NewCheck(i18n.T("Install.UsePrerelease"), func(checked bool) {
		usePrerelease = checked
	})

	installBtn := widget.NewButton(i18n.T("Common.Install"), func() {
		log.Printf("Install button pressed (prerelease=%v)", usePrerelease)
		if installAction == nil {
			log.Printf("Install action is nil")
			// Provide user feedback instead of doing nothing
			if w := fyne.CurrentApp().Driver().AllWindows(); len(w) > 0 {
				dialog.ShowInformation(i18n.T("Install.Unavailable"), i18n.T("Install.UnavailableText", i18n.T("Common.Files")), w[0])
			}
			return
		}
		installAction(usePrerelease)
	})

	// Replace the container contents and refresh
	if versionContainer != nil {
		versionContainer.Objects = []fyne.CanvasObject{container.NewVBox(explLabel, prereleaseCheck, installBtn)}
		versionContainer.Refresh()
	}

	if backgroundInit != nil {
		go backgroundInit()
	}
}
