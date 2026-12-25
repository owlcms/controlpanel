package main

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"controlpanel/shared"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

func runJavaUpdateFromMenu(w fyne.Window) {
	runJavaUpdateDialog(w, nil, true)
}

func runJavaUpdateDialog(w fyne.Window, after func(), forceLatest bool) {
	progress := widget.NewProgressBar()
	progress.Min = 0
	progress.Max = 1
	status := widget.NewLabel("Checking the latest Java release...")
	progressDialog := dialog.NewCustom("Updating Java", "Cancel", container.NewVBox(status, progress), w)
	cancel := make(chan bool)
	var cancelOnce sync.Once
	progressDialog.SetOnClosed(func() {
		cancelOnce.Do(func() { close(cancel) })
	})
	progressDialog.Resize(fyne.NewSize(430, 180))
	progressDialog.Show()

	go func() {
		report := func(downloaded, total int64) {
			if total <= 0 {
				return
			}
			percentage := float64(downloaded) / float64(total)
			fyne.Do(func() {
				progress.SetValue(percentage)
				status.SetText(fmt.Sprintf("Downloading Java 25... %.0f%%", percentage*100))
			})
		}
		var result *shared.JavaUpdateResult
		var err error
		shared.SerializeJavaUpdate(func() (*shared.JavaUpdateResult, error) {
			if forceLatest {
				result, err = shared.UpdateToLatestJava(report, cancel)
			} else {
				result, err = shared.EnsureMinimumJava(report, cancel)
			}
			return result, err
		})

		fyne.Do(func() {
			progressDialog.Hide()
			if after != nil {
				after()
			}
			switch {
			case errors.Is(err, context.Canceled):
				return
			case err != nil:
				dialog.ShowError(fmt.Errorf("Java update was not installed: %w", err), w)
			case result != nil && result.Updated:
				dialog.ShowInformation("Java Updated",
					fmt.Sprintf("Java was updated from %s to %s.", displayJavaVersion(result.Previous), result.Current), w)
			case result != nil && forceLatest:
				dialog.ShowInformation("Java Up to Date",
					fmt.Sprintf("Java %s is already the latest available Java 25 release.", result.Current), w)
			}
		})
	}()
}

func displayJavaVersion(version string) string {
	if version == "" {
		return "not installed"
	}
	return version
}
