package owlcms

import (
	"os"
	"testing"

	"controlpanel/shared/i18n"
)

// TestMain fixes the language: the tests read English texts.
func TestMain(m *testing.M) {
	if os.Getenv(fakeOwlcmsEnv) != "" {
		runFakeOwlcms()
	}
	if err := i18n.SetLanguage("en"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}
