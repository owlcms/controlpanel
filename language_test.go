package main

import (
	"os"
	"slices"
	"testing"

	"controlpanel/shared/i18n"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestLanguageMenuFollowsTheColumnsOfTheFile(t *testing.T) {
	languages := i18n.Languages()
	if want := []string{"en", "en_US", "en_CA"}; !slices.Equal(languages[:3], want) {
		t.Errorf("the languages start with %v, want %v", languages[:3], want)
	}
	// after the language of the computer and a separator
	items := createLanguageMenu(nil, nil).Items[2:]
	if len(items) != len(languages) {
		t.Fatalf("%d items for %d columns", len(items), len(languages))
	}
	for i, code := range languages {
		if items[i].Label != languageName(code) {
			t.Errorf("item %d is %q, want %q", i, items[i].Label, languageName(code))
		}
	}
}

func TestEveryLanguageHasItsOwnName(t *testing.T) {
	named := map[string]string{}
	for _, code := range i18n.Languages() {
		name := languageName(code)
		if name == code || named[name] != "" {
			t.Errorf("%s: the name %q is missing or is also the one of %s", code, name, named[name])
		}
		named[name] = code
	}
}

func TestSavedLanguageIsInherited(t *testing.T) {
	dir := t.TempDir()
	restart := func(environment string) string {
		t.Helper()
		t.Setenv(i18n.LocaleVariable, environment)
		if err := applySavedLanguage(dir); err != nil {
			t.Fatal(err)
		}
		return os.Getenv(i18n.LocaleVariable)
	}
	if got := restart(""); got != "" {
		t.Errorf("nothing saved: got %q", got)
	}
	if err := writeControlPanelEnv(dir, "/runtime", "main"); err != nil {
		t.Fatal(err)
	}
	if err := saveLanguage(dir, "es"); err != nil {
		t.Fatal(err)
	}
	if got := restart(""); got != "es" {
		t.Errorf("after a restart: got %q, want es", got)
	}
	if got := restart("fr"); got != "fr" {
		t.Errorf("with a language in the environment: got %q, want fr", got)
	}
	// the other settings of the file and the language are both kept
	if err := writeControlPanelEnv(dir, "/runtime", "main"); err != nil {
		t.Fatal(err)
	}
	if runtimeDir, err := loadStoredRuntimeDir(dir); err != nil || runtimeDir != "/runtime" {
		t.Errorf("runtime dir: got %q, %v", runtimeDir, err)
	}
	if got := restart(""); got != "es" {
		t.Errorf("after the file was written again: got %q, want es", got)
	}
	if err := saveLanguage(dir, ""); err != nil {
		t.Fatal(err)
	}
	if got := restart(""); got != "" {
		t.Errorf("language of the computer: got %q", got)
	}
}

func TestLanguageMessageOnlyWhenSomethingIsNotChanged(t *testing.T) {
	restart, notDisplayed := i18n.T("Language.Restart"), i18n.T("Language.NotDisplayed")
	for _, tt := range []struct {
		code    string
		running bool
		want    string
	}{
		{"es", false, ""},
		{"es", true, restart},
		{"he", false, notDisplayed},
		{"he", true, restart + "\n\n" + notDisplayed},
	} {
		if got := languageMessage(tt.code, tt.running); got != tt.want {
			t.Errorf("%s, running %v: got %q, want %q", tt.code, tt.running, got, tt.want)
		}
	}
}

func TestChoosingALanguageRedrawsTheWindow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CONTROLPANEL_INSTALLDIR", dir)
	t.Setenv(i18n.LocaleVariable, "")
	t.Cleanup(func() { _ = i18n.SetLanguage("") })
	if err := i18n.SetLanguage("en"); err != nil {
		t.Fatal(err)
	}
	test.NewTempApp(t)
	w := test.NewTempWindow(t, nil)
	var menu *fyne.Menu
	redraw := func() { menu = createLanguageMenu(w, func() {}) }
	first := createLanguageMenu(w, redraw)
	for _, item := range first.Items {
		if item.Label == "español" {
			item.Action()
		}
	}
	if menu == nil {
		t.Fatal("the window was not redrawn")
	}
	if menu.Label != "Idioma" {
		t.Errorf("the menu is %q", menu.Label)
	}
	for _, item := range menu.Items {
		if item.Checked != (item.Label == "español") {
			t.Errorf("%s: checked = %v", item.Label, item.Checked)
		}
	}
	if props, err := loadControlPanelEnv(dir); err != nil || props.GetString(i18n.LocaleVariable, "") != "es" {
		t.Errorf("the language was not saved: %v, %v", props, err)
	}
}
