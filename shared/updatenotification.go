package shared

import (
	"controlpanel/shared/i18n"
	"image/color"
	"net/url"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// CreateUpdateNotification creates a notification message box with a warning icon,
// message text, and install/release notes links
func CreateUpdateNotification(prerelease bool, releaseVersion string, installLink, releaseNotesLink *widget.Hyperlink) fyne.CanvasObject {
	message := i18n.T("Tab.NewerStable", releaseVersion)
	if prerelease {
		message = i18n.T("Tab.NewerPrerelease", releaseVersion)
	}
	messageLabel := widget.NewLabel(message)
	messageLabel.TextStyle = fyne.TextStyle{Bold: true, Underline: true}
	warningIcon := canvas.NewText("⚠️", color.Black)
	warningIcon.TextSize = 20
	messageBox := container.NewHBox(warningIcon, messageLabel, installLink, releaseNotesLink)
	return messageBox
}

// NewAllReleasesLink opens a GitHub page listing releases.
func NewAllReleasesLink(text, releasesURL string) *widget.Hyperlink {
	parsedURL, _ := url.Parse(releasesURL)
	return widget.NewHyperlink(text, parsedURL)
}

// CreateUpdatesNotification shows one warning line for each announced version, with its install
// and release notes links, and a link to all the releases of its kind.
func CreateUpdatesNotification(updates []string, installLabel string, notesURL func(string) string, install func(string), allReleasesLink func(string) *widget.Hyperlink) fyne.CanvasObject {
	content := container.NewVBox()
	for _, update := range updates {
		installLink := widget.NewHyperlink(installLabel, nil)
		installLink.OnTapped = func() { install(update) }
		parsedURL, _ := url.Parse(notesURL(update))
		line := CreateUpdateNotification(IsPrerelease(ExtractSemver(update)), ExtractSemver(update), installLink, widget.NewHyperlink(i18n.T("Common.ReleaseNotes"), parsedURL)).(*fyne.Container)
		line.Add(allReleasesLink(update))
		content.Add(line)
	}
	return content
}
