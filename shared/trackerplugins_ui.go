package shared

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// AskTrackerPlugins returns a function that asks the user which version to keep of each plugin that is in both
// versions but differs. The new version is checked by default. The answer is remembered, for an update or import that is retried.
func AskTrackerPlugins(w fyne.Window, oldVersion, newVersion string) ChooseTrackerPlugins {
	var answered bool
	var answer []string
	return func(plugins []string) ([]string, error) {
		if answered {
			return answer, nil
		}
		type reply struct {
			ok      bool
			keepOld []string
		}
		replies := make(chan reply, 1)
		fyne.Do(func() {
			showTrackerPluginsDialog(w, oldVersion, newVersion, plugins, func(ok bool, keepOld []string) {
				replies <- reply{ok, keepOld}
			})
		})
		r := <-replies
		if !r.ok {
			return nil, ErrTrackerPluginsCancelled
		}
		answered, answer = true, r.keepOld
		return answer, nil
	}
}

func showTrackerPluginsDialog(w fyne.Window, oldVersion, newVersion string, plugins []string, done func(ok bool, keepOld []string)) {
	content, keepOld := trackerPluginsChoice(oldVersion, newVersion, plugins, 280)
	d := dialog.NewCustomConfirm("Plugins That Differ", "Continue", "Cancel", content,
		func(ok bool) { done(ok, keepOld()) }, w)
	d.Resize(fyne.NewSize(620, 0))
	d.Show()
}

// ConfirmImport shows what an import replaces and, when there are plugins to choose (see TrackerPluginsToChoose), which
// version of each to keep. onConfirm receives the choice, to give to the import.
func ConfirmImport(w fyne.Window, warning, oldVersion, newVersion string, plugins []string, onConfirm func(ChooseTrackerPlugins)) {
	warningLabel := widget.NewLabel(warning)
	warningLabel.Wrapping = fyne.TextWrapWord
	content := container.NewVBox(warningLabel)
	keepOld := func() []string { return nil }
	if len(plugins) > 0 {
		var choice fyne.CanvasObject
		choice, keepOld = trackerPluginsChoice(oldVersion, newVersion, plugins, 150) // to fit in the window with the warning
		content.Add(widget.NewSeparator())
		content.Add(choice)
	}
	d := dialog.NewCustomConfirm("Confirm Import", "Import", "Cancel", content, func(ok bool) {
		if ok {
			chosen := keepOld()
			onConfirm(func([]string) ([]string, error) { return chosen, nil })
		}
	}, w)
	d.Resize(fyne.NewSize(620, 0))
	d.Show()
}

// trackerPluginsChoice builds the explanation and the table of the plugins; the function returns those for which the old
// version is selected. The table scrolls when it is higher than maxHeight.
func trackerPluginsChoice(oldVersion, newVersion string, plugins []string, maxHeight float32) (fyne.CanvasObject, func() []string) {
	explanation := widget.NewLabel("These tracker plugins are in both versions, but differ. Select the old version only for a plugin that you modified and want to keep.\n\n" +
		"The settings and files of the old version, and the templates that you added, are always copied.")
	explanation.Wrapping = fyne.TextWrapWord

	rows, keepOld := trackerPluginRows(oldVersion, newVersion, plugins)
	scroll := container.NewVScroll(rows)
	scroll.SetMinSize(fyne.NewSize(560, min(rows.MinSize().Height, maxHeight)))
	return container.NewVBox(explanation, scroll), keepOld
}

// trackerPluginRows builds one row per plugin, with a column for each version; exactly one of the two is checked.
func trackerPluginRows(oldVersion, newVersion string, plugins []string) (*fyne.Container, func() []string) {
	header := func(text string) *widget.Label {
		return widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	}
	// apart from the rows, which would all be as high as its two lines
	titles := container.NewGridWithColumns(3,
		header("Plugin"),
		header(fmt.Sprintf("New version\n%s", newVersion)),
		header(fmt.Sprintf("Old version\n%s", oldVersion)))
	rows := container.NewGridWithColumns(3)
	oldChecks := make([]*widget.Check, len(plugins))
	for i, plugin := range plugins {
		newCheck, oldCheck := widget.NewCheck("", nil), widget.NewCheck("", nil)
		newCheck.Checked = true
		newCheck.OnChanged = func(checked bool) { oldCheck.SetChecked(!checked) }
		oldCheck.OnChanged = func(checked bool) { newCheck.SetChecked(!checked) }
		oldChecks[i] = oldCheck
		rows.Add(widget.NewLabel(plugin))
		rows.Add(newCheck)
		rows.Add(oldCheck)
	}
	return container.NewVBox(titles, rows), func() []string {
		var keepOld []string
		for i, check := range oldChecks {
			if check.Checked {
				keepOld = append(keepOld, plugins[i])
			}
		}
		return keepOld
	}
}
