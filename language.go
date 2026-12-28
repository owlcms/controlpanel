package main

import (
	"log"
	"os"
	"strings"

	"controlpanel/owlcms"
	"controlpanel/shared"
	"controlpanel/shared/i18n"
	"controlpanel/tracker"
	"controlpanel/video"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"github.com/magiconair/properties"
)

// languageName names a language in that language, with its region if it has one.
// The names are those of Java, which OWLCMS shows: français (Canada).
func languageName(code string) string {
	if name := i18n.Cell(code, "Language.Name"); name != "" {
		return name
	}
	return code
}

// applySavedLanguage puts the language chosen in the menu in the environment of
// this process. The Control Panel uses it, and the programs that it starts
// inherit it. A language that is already in the environment is kept.
func applySavedLanguage(controlPanelDir string) error {
	if strings.TrimSpace(os.Getenv(i18n.LocaleVariable)) != "" {
		return nil
	}
	props, err := loadControlPanelEnv(controlPanelDir)
	if err != nil || props == nil {
		return err
	}
	return i18n.SetLanguage(strings.TrimSpace(props.GetString(i18n.LocaleVariable, "")))
}

// saveLanguage remembers the language for the next start of this instance of the
// Control Panel.
func saveLanguage(controlPanelDir, code string) error {
	props, err := loadControlPanelEnv(controlPanelDir)
	if err != nil {
		return err
	}
	if props == nil {
		props = properties.NewProperties()
	}
	if code == "" {
		props.Delete(i18n.LocaleVariable)
	} else if _, _, err := props.Set(i18n.LocaleVariable, code); err != nil {
		return err
	}
	return saveControlPanelEnv(controlPanelDir, props)
}

// createLanguageMenu creates the menu to choose the language of the Control Panel
// and of the programs that it starts. redraw shows the window in the language
// that was just chosen. The languages are the columns of translations.xlsx, in
// the same order.
func createLanguageMenu(w fyne.Window, redraw func()) *fyne.Menu {
	menu := fyne.NewMenu(i18n.T("Menu.Language"))
	selected := strings.TrimSpace(os.Getenv(i18n.LocaleVariable))
	addItem := func(code, name string) {
		item := fyne.NewMenuItem(name, func() {
			if err := chooseLanguage(code); err != nil {
				log.Printf("Failed to save the language %q: %v", code, err)
				dialog.ShowError(i18n.Localized(err), w)
				return
			}
			redraw()
			translatedProgramRunning := owlcms.IsRunning() || tracker.IsRunning() || video.IsRunning()
			if message := languageMessage(code, translatedProgramRunning); message != "" {
				dialog.ShowInformation(i18n.T("Menu.Language"), message, w)
			}
		})
		item.Checked = code == selected
		menu.Items = append(menu.Items, item)
	}
	addItem("", i18n.T("Language.Computer"))
	menu.Items = append(menu.Items, fyne.NewMenuItemSeparator())
	for _, code := range i18n.Languages() {
		addItem(code, languageName(code))
	}
	return menu
}

func chooseLanguage(code string) error {
	if err := saveLanguage(shared.GetControlPanelInstallDir(), code); err != nil {
		return i18n.Error("Language.SaveFailed", err)
	}
	log.Printf("Language of the control panel and of the programs started from now on: %q", code)
	if err := i18n.SetLanguage(code); err != nil {
		return i18n.Error("Language.SaveFailed", err)
	}
	if err := i18n.TranslateFyne(); err != nil {
		log.Printf("Failed to translate the texts of Fyne: %v", err)
	}
	return nil
}

// languageMessage tells what the chosen language does not change; empty when it
// changes everything.
func languageMessage(code string, programRunning bool) string {
	var messages []string
	if programRunning {
		messages = append(messages, i18n.T("Language.Restart"))
	}
	if !i18n.IsDisplayed(code) {
		messages = append(messages, i18n.T("Language.NotDisplayed"))
	}
	return strings.Join(messages, "\n\n")
}
