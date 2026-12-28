package shared

import (
	"context"
	"controlpanel/shared/i18n"
	"errors"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// NewStageProgress shows the stages of an installation: a progress bar while downloading, and a moving bar while
// extracting. The returned function must be called on the UI thread.
func NewStageProgress(initialText string) (fyne.CanvasObject, func(RuntimeStage)) {
	label := widget.NewLabel(initialText)
	bar := widget.NewProgressBar()
	busy := widget.NewProgressBarInfinite()
	busy.Hide()
	show := func(stage RuntimeStage) {
		label.SetText(stage.Text)
		if stage.Fraction < 0 {
			bar.Hide()
			busy.Show()
			return
		}
		busy.Hide()
		bar.Show()
		bar.SetValue(stage.Fraction)
	}
	return container.NewVBox(label, bar, busy), show
}

// EnsureRuntimesDialog installs the missing runtimes while showing the stages. It returns context.Canceled when the user
// cancels. It must not run on the UI thread. Without a window, it installs silently.
func EnsureRuntimesDialog(w fyne.Window, needed Runtimes) error {
	if !needed.Missing().Any() {
		return nil
	}
	if w == nil {
		return EnsureRuntimes(needed, func(RuntimeStage) {}, nil)
	}

	cancel := make(chan bool)
	var cancelled, finished atomic.Bool
	var progressDialog dialog.Dialog
	var show func(RuntimeStage)
	fyne.DoAndWait(func() {
		var content fyne.CanvasObject
		content, show = NewStageProgress(i18n.T("Runtime.CheckingReleases"))
		progressDialog = dialog.NewCustom(i18n.T("Runtime.Installing"), i18n.T("Fyne.Cancel"), content, w)
		progressDialog.SetOnClosed(func() {
			if !finished.Load() && cancelled.CompareAndSwap(false, true) {
				close(cancel)
			}
		})
		progressDialog.Resize(fyne.NewSize(430, 180))
		progressDialog.Show()
	})

	err := EnsureRuntimes(needed, func(stage RuntimeStage) {
		fyne.Do(func() { show(stage) })
	}, cancel)

	finished.Store(true)
	fyne.DoAndWait(progressDialog.Hide)
	if cancelled.Load() {
		return context.Canceled
	}
	return err
}

// EnsureRuntimesThen continues with then once the needed runtimes are present, installing them first if necessary. It
// must be called on the UI thread, and then also runs on it.
func EnsureRuntimesThen(w fyne.Window, needed Runtimes, then func()) {
	if !needed.Missing().Any() {
		then()
		return
	}
	go func() {
		err := EnsureRuntimesDialog(w, needed)
		fyne.Do(func() {
			switch {
			case errors.Is(err, context.Canceled):
			case err != nil:
				ShowError(i18n.Error("Runtime.InstallFailed", err), w)
			default:
				then()
			}
		})
	}()
}
