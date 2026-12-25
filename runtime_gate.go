package main

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"controlpanel/cameras"
	"controlpanel/firmata"
	"controlpanel/replays"
	"controlpanel/shared"
	"controlpanel/video"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// installedModuleRuntimes returns the runtimes needed by the modules that are installed.
func installedModuleRuntimes() shared.Runtimes {
	owlcmsInstalled := shared.HasInstalledVersion(shared.GetOwlcmsInstallDir())
	return shared.Runtimes{
		Java: owlcmsInstalled || shared.HasInstalledVersion(firmata.GetInstallDir()),
		Node: owlcmsInstalled || shared.HasInstalledVersion(shared.GetTrackerInstallDir()),
		FFmpeg: shared.HasInstalledVersion(video.GetInstallDir()) ||
			shared.HasInstalledVersion(cameras.GetInstallDir()) ||
			shared.HasInstalledVersion(replays.GetInstallDir()),
	}
}

// startRuntimeGate offers, before the main window is shown, to install what the installed modules need and do not have.
func startRuntimeGate(w fyne.Window, initialWindowSize fyne.Size, start func()) {
	missing := installedModuleRuntimes().Missing()
	if !missing.Any() {
		start()
		return
	}

	w.Resize(initialWindowSize)
	w.SetContent(container.NewCenter(widget.NewLabel("Checking required runtimes...")))
	w.Show()

	message := fmt.Sprintf(
		"The installed modules require %s.\n\nDownload and install now? You may cancel or skip this step.",
		missing.Describe())
	confirm := dialog.NewConfirm("Runtime Update", message, func(install bool) {
		if !install {
			start()
			return
		}
		runRuntimeInstallDialog(w, missing, start)
	}, w)
	confirm.SetConfirmText("Install")
	confirm.SetDismissText("Skip")
	confirm.Show()
}

func runRuntimeInstallDialog(w fyne.Window, missing shared.Runtimes, after func()) {
	content, show := shared.NewStageProgress("Checking the latest releases...")
	progressDialog := dialog.NewCustom("Installing Runtimes", "Cancel", content, w)
	cancel := make(chan bool)
	var cancelOnce sync.Once
	var afterOnce sync.Once
	progressDialog.SetOnClosed(func() {
		cancelOnce.Do(func() { close(cancel) })
		afterOnce.Do(after)
	})
	progressDialog.Resize(fyne.NewSize(430, 180))
	progressDialog.Show()

	go func() {
		err := shared.EnsureRuntimes(missing, func(stage shared.RuntimeStage) {
			fyne.Do(func() { show(stage) })
		}, cancel)
		fyne.Do(func() {
			progressDialog.Hide()
			afterOnce.Do(after)
			if err != nil && !errors.Is(err, context.Canceled) {
				dialog.ShowError(err, w)
			}
		})
	}()
}
