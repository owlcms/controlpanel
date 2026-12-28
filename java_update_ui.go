package main

import (
	"context"
	"controlpanel/shared/i18n"
	"errors"
	"sync"

	"controlpanel/shared"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
)

func runJavaUpdateFromMenu(w fyne.Window) {
	runJavaUpdateDialog(w, nil, true)
}

func runJavaUpdateDialog(w fyne.Window, after func(), forceLatest bool) {
	content, show := shared.NewStageProgress(i18n.T("Java.CheckingRelease"))
	progressDialog := dialog.NewCustom(i18n.T("Java.Updating"), i18n.T("Fyne.Cancel"), content, w)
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
			fyne.Do(func() { show(shared.DownloadStage("Java 25", downloaded, total)) })
		}
		extracting := func() {
			fyne.Do(func() { show(shared.ExtractStage("Java 25")) })
		}
		var result *shared.JavaUpdateResult
		var err error
		shared.SerializeJavaUpdate(func() (*shared.JavaUpdateResult, error) {
			if forceLatest {
				result, err = shared.UpdateToLatestJava(report, extracting, cancel)
			} else {
				result, err = shared.EnsureMinimumJava(report, extracting, cancel)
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
				shared.ShowError(i18n.Error("Java.NotUpdated", err), w)
			case result != nil && result.Updated:
				dialog.ShowInformation(i18n.T("Java.Updated"),
					i18n.T("Java.UpdatedText", displayJavaVersion(result.Previous), result.Current), w)
			case result != nil && forceLatest:
				dialog.ShowInformation(i18n.T("Java.UpToDate"),
					i18n.T("Java.UpToDateText", result.Current), w)
			}
		})
	}()
}

func displayJavaVersion(version string) string {
	if version == "" {
		return i18n.T("Java.NotInstalled")
	}
	return version
}
