package shared

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// AskTrackerPlugins returns a function that asks the user which version to keep of each plugin present in both
// versions. The new version is checked by default. The answer is remembered, for an update or import that is retried.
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
	explanation := widget.NewLabel("These tracker plugins are in both versions. Select the old version only for a plugin that you modified.\n\n" +
		"The settings and files of the old version, and the templates that you added, are always copied.")
	explanation.Wrapping = fyne.TextWrapWord

	rows, keepOld := trackerPluginRows(oldVersion, newVersion, plugins)
	scroll := container.NewVScroll(rows)
	scroll.SetMinSize(fyne.NewSize(560, min(rows.MinSize().Height, 280)))

	d := dialog.NewCustomConfirm("Plugins in Both Versions", "Continue", "Cancel",
		container.NewVBox(explanation, scroll),
		func(ok bool) { done(ok, keepOld()) }, w)
	d.Resize(fyne.NewSize(620, 0))
	d.Show()
}

// trackerPluginRows builds one row per plugin, with a column for each version; exactly one of the two is checked.
func trackerPluginRows(oldVersion, newVersion string, plugins []string) (*fyne.Container, func() []string) {
	header := func(text string) *widget.Label {
		return widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	}
	rows := container.NewGridWithColumns(3,
		header("Plugin"),
		header(fmt.Sprintf("New version\n%s", newVersion)),
		header(fmt.Sprintf("Old version\n%s", oldVersion)))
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
	return rows, func() []string {
		var keepOld []string
		for i, check := range oldChecks {
			if check.Checked {
				keepOld = append(keepOld, plugins[i])
			}
		}
		return keepOld
	}
}
