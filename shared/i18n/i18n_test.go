package i18n

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/lang"
	"github.com/xuri/excelize/v2"
)

// moduleRoot is the folder of go.mod, seen from this package.
const moduleRoot = "../.."

// completedByBase lists the columns that can stay empty: the base language is used.
var completedByBase = []string{"en_US", "en_CA", "en_AU", "es_419", "es_ES", "es_SV", "es_EC", "fr_CA", "fr_FR"}

// shownInEnglish lists the columns that are left empty, so that English is used:
// Fyne does not order the text of right-to-left languages correctly when it
// contains Latin words or numbers.
var shownInEnglish = []string{"he", "ar"}

var (
	callPattern         = regexp.MustCompile(`\bi18n\.(?:T|Error|Cell)\(`)
	literalPattern      = regexp.MustCompile(`\bi18n\.(?:(?:T|Error)\(|Cell\([^,()]+,)\s*"([^"\\]+)"`)
	fynePattern         = regexp.MustCompile(`texts\["(Fyne\.[^"]+)"\]`)
	templateCallPattern = regexp.MustCompile(`\{\{\s*T\b`)
	templatePattern     = regexp.MustCompile(`\{\{\s*T\s+"([^"]+)"`)
	placeholderPattern  = regexp.MustCompile(`\{\d+\}`)
)

func readTranslations(t *testing.T) table {
	t.Helper()
	translations, _, err := readWorkbook(workbook)
	if err != nil {
		t.Fatal(err)
	}
	return translations
}

func TestEveryLanguageIsComplete(t *testing.T) {
	translations := readTranslations(t)
	for name, texts := range translations {
		for key, text := range texts {
			if translations[english][key] == "" {
				t.Errorf("%s has a text in %s but not in English", key, name)
				continue
			}
			if got, want := placeholders(text), placeholders(translations[english][key]); !slices.Equal(got, want) {
				t.Errorf("%s in %s has %v, English has %v", key, name, got, want)
			}
		}
		if slices.Contains(completedByBase, name) || slices.Contains(shownInEnglish, name) {
			continue
		}
		for key := range translations[english] {
			if texts[key] == "" {
				t.Errorf("%s is not translated in %s", key, name)
			}
		}
	}
}

func placeholders(text string) []string {
	found := placeholderPattern.FindAllString(text, -1)
	slices.Sort(found)
	return slices.Compact(found)
}

func TestKeysAreUnique(t *testing.T) {
	file, err := excelize.OpenFile("translations.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := file.GetRows(file.GetSheetName(0))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, row := range rows[1:] {
		if len(row) == 0 || row[0] == "" {
			continue
		}
		if seen[row[0]] {
			t.Errorf("%s is there twice", row[0])
		}
		seen[row[0]] = true
	}
}

// TestSourceAndFileHaveTheSameKeys reads the source code of the program and its
// HTML templates, where the function is named T.
func TestSourceAndFileHaveTheSameKeys(t *testing.T) {
	texts := readTranslations(t)[english]
	used := map[string]bool{}
	err := filepath.WalkDir(moduleRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != moduleRoot && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		isTemplate := strings.HasSuffix(path, ".html") && filepath.Base(filepath.Dir(path)) == "templates"
		if !isTemplate && (!strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go")) {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, key := range fynePattern.FindAllSubmatch(source, -1) {
			used[string(key[1])] = true
		}
		call, pattern := callPattern, literalPattern
		if isTemplate {
			call, pattern = templateCallPattern, templatePattern
		}
		keys := pattern.FindAllSubmatch(source, -1)
		if calls := call.FindAll(source, -1); len(calls) != len(keys) {
			t.Errorf("%s: a key given to i18n.T is not a string literal", path)
		}
		for _, key := range keys {
			used[string(key[1])] = true
			if texts[string(key[1])] == "" {
				t.Errorf("%s: %s is not in translations.xlsx", path, key[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key := range texts {
		if !used[key] {
			t.Errorf("%s is in translations.xlsx but is not used", key)
		}
	}
}

// TestCallsGiveAValueToEveryPlaceholder finds the calls that would show {0} to
// the user because the value was not given to T or Error.
func TestCallsGiveAValueToEveryPlaceholder(t *testing.T) {
	texts := readTranslations(t)[english]
	files := token.NewFileSet()
	err := filepath.WalkDir(moduleRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != moduleRoot && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		source, err := parser.ParseFile(files, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(source, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			function, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || (function.Sel.Name != "T" && function.Sel.Name != "Error") {
				return true
			}
			if name, ok := function.X.(*ast.Ident); !ok || name.Name != "i18n" {
				return true
			}
			// TestSourceAndFileHaveTheSameKeys rejects the other forms of the key
			literal, ok := call.Args[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			key, err := strconv.Unquote(literal.Value)
			if err != nil {
				return true
			}
			needed := 0
			for _, placeholder := range placeholders(texts[key]) {
				index, err := strconv.Atoi(strings.Trim(placeholder, "{}"))
				if err != nil {
					t.Fatal(err)
				}
				needed = max(needed, index+1)
			}
			if given := len(call.Args) - 1; given < needed {
				t.Errorf("%s: %s needs %d values, the call gives %d", files.Position(call.Pos()), key, needed, given)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestChooseLanguage(t *testing.T) {
	translations := readTranslations(t)
	for _, test := range []struct{ requested, system, want string }{
		{"", "fr-CA", "fr_CA"},
		{"", "fr-CH", "fr"},
		{"", "nb-NO", "no"},
		{"", "pt-BR", "pt"},
		{"", "nn-NO", "no"},
		{"", "no", "no"},
		{"", "da-DK", "da"},
		{"", "zh-Hant-TW", "zh_HANT"},
		{"", "zh-TW", "zh_HANT"},
		{"", "zh-CN", "en"},
		{"", "es-MX", "es"},
		{"", "es-EC", "es_EC"},
		{"", "cs-CZ", "en"},
		{"", "he-IL", "he"},
		{"", "ar-EG", "ar"},
		{"", "", "en"},
		{"fr", "de-DE", "fr"},
		{"fr_CA", "de-DE", "fr_CA"},
		{"zh_HANT", "de-DE", "zh_HANT"},
		{"he", "de-DE", "he"},
		{"ar", "", "ar"},
		{"xx", "de-DE", "de"},
	} {
		if got := translations.chooseLanguage(test.requested, test.system); got != test.want {
			t.Errorf("requested %q, system %q: got %s, want %s", test.requested, test.system, got, test.want)
		}
	}
}

// TestSystemLocaleForm checks the form that Fyne gives to the language of the system.
func TestSystemLocaleForm(t *testing.T) {
	translations := readTranslations(t)
	for locale, want := range map[fyne.Locale]string{"zh-TW-Hant": "zh_HANT", "fr-CA": "fr_CA", "fr-CA-Latn": "fr_CA", "nb-NO": "no"} {
		if got := translations.chooseLanguage("", locale.LanguageString()); got != want {
			t.Errorf("%s: got %s, want %s", locale, got, want)
		}
	}
}

func TestTextsAreCompletedByBaseThenEnglish(t *testing.T) {
	translations := table{
		"en":    {"a": "a en", "b": "b en", "c": "c en"},
		"fr":    {"a": "a fr", "b": "b fr"},
		"fr_CA": {"a": "a fr_CA"},
	}
	texts := translations.textsFor("fr_CA")
	if texts["a"] != "a fr_CA" || texts["b"] != "b fr" || texts["c"] != "c en" {
		t.Errorf("got %v", texts)
	}
}

func TestRightToLeftLanguagesAreShownInEnglish(t *testing.T) {
	translations := readTranslations(t)
	for _, name := range shownInEnglish {
		texts := translations.textsFor(translations.chooseLanguage(name, "de-DE"))
		for key, want := range translations[english] {
			if got := texts[key]; got != want && key != "Language.Name" {
				t.Errorf("%s in %s: got %q, want %q", key, name, got, want)
			}
		}
	}
}

func TestFormat(t *testing.T) {
	if got := format("{1}: {0}'s", []any{"{1}", 7}); got != "7: {1}'s" {
		t.Errorf("got %q", got)
	}
}

func TestErrorIsEnglishInTheLogAndTranslatedForTheUser(t *testing.T) {
	// About.Version is only a text with one placeholder, which both programs have
	cause := errors.New("disk full")
	err := Error("About.Version", cause)
	english := loaded()[english]["About.Version"]
	if got, want := err.Error(), format(english, []any{cause}); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(err, cause) {
		t.Error("the cause is lost")
	}
	nested := Error("About.Version", Error("About.Version", cause))
	inner := format(current()["About.Version"], []any{cause})
	if got, want := Message(nested), format(current()["About.Version"], []any{inner}); got != want {
		t.Errorf("Message() = %q, want %q", got, want)
	}
	if got := Message(cause); got != "disk full" {
		t.Errorf("Message() = %q for another error", got)
	}
}

func TestFyneUsesOurTranslations(t *testing.T) {
	for _, test := range []struct{ language, yes, cancel string }{
		{"es", "Sí", "Cancelar"},
		{"fi", "Kyllä", "Peruuta"},
		{"en", "Yes", "Cancel"},
	} {
		if err := translateFyne(loaded().textsFor(test.language)); err != nil {
			t.Fatal(err)
		}
		if yes, cancel := lang.L("Yes"), lang.L("Cancel"); yes != test.yes || cancel != test.cancel {
			t.Errorf("%s: got %q and %q, want %q and %q", test.language, yes, cancel, test.yes, test.cancel)
		}
	}
}

func TestSetLanguageChangesTheTexts(t *testing.T) {
	t.Setenv(LocaleVariable, "")
	t.Cleanup(func() { selected.Store(nil) })
	for _, test := range []struct{ language, yes string }{{"es", "Sí"}, {"fi", "Kyllä"}, {"es", "Sí"}} {
		if err := SetLanguage(test.language); err != nil {
			t.Fatal(err)
		}
		if got := T("Fyne.Yes"); got != test.yes {
			t.Errorf("%s: got %q, want %q", test.language, got, test.yes)
		}
		if got := os.Getenv(LocaleVariable); got != test.language {
			t.Errorf("the programs inherit %q, want %q", got, test.language)
		}
	}
}
