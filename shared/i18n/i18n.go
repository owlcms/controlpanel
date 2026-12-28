// Package i18n gives the texts of the user interface in the language of the
// user. They come from translations.xlsx, which is built into the program and
// has the format of the translation sheet of OWLCMS and of the
// translations.xlsx of the tracker plugins: the keys in the first column, then
// one column per language (en, fr, fr_CA...). An empty cell is completed by the
// base language (fr for fr_CA), then by English.
//
// Fyne has its own translation package, fyne.io/fyne/v2/lang. It is used here
// to find the language of the system, but not for the texts: it does not
// complete fr_CA with fr, and once a program adds fr_CA or en_CA, Fyne no
// longer finds its own texts for that language.
package i18n

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"fyne.io/fyne/v2/lang"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/language"
)

// LocaleVariable is the environment variable that selects a language other than
// that of the system. It is the one OWLCMS uses, with the same values: fr, fr_CA...
const LocaleVariable = "OWLCMS_LOCALE"

const english = "en"

// notDisplayed lists the languages that are in the file but are not used by this
// program. Fyne does not order the text of right-to-left languages correctly
// when it contains Latin words or numbers.
var notDisplayed = map[string]bool{"he": true, "ar": true}

//go:embed translations.xlsx
var workbook []byte

// table has the texts by language, then by key. Empty cells are left out.
type table map[string]map[string]string

// columns has the languages in the order of the file; loaded sets it.
var columns []string

var loaded = sync.OnceValue(func() table {
	translations, languages, err := readWorkbook(workbook)
	if err != nil {
		// the file is part of the program, and the tests read it
		panic(fmt.Sprintf("translations.xlsx: %v", err))
	}
	columns = languages
	return translations
})

// selected has the texts of the current language once they have been used.
var selected atomic.Pointer[map[string]string]

func current() map[string]string {
	if texts := selected.Load(); texts != nil {
		return *texts
	}
	texts := textsIn(os.Getenv(LocaleVariable))
	selected.Store(&texts)
	return texts
}

// SetLanguage changes the language of this program and of the programs that it
// starts, given as in LocaleVariable; empty means the language of the system.
// The texts that are already displayed do not change; TranslateFyne must be
// called for those of Fyne.
func SetLanguage(requested string) error {
	err := os.Unsetenv(LocaleVariable)
	if requested != "" {
		err = os.Setenv(LocaleVariable, requested)
	}
	selected.Store(nil)
	return err
}

// T returns the text for a key. {0}, {1}... in the text are replaced by the
// arguments; an error made by Error is translated too. The key must be a string
// literal, so that the tests can check that it is in the file.
func T(key string, args ...any) string {
	return textFor(current(), key, args)
}

func textsIn(requested string) map[string]string {
	translations := loaded()
	return translations.textsFor(translations.chooseLanguage(requested, lang.SystemLocale().LanguageString()))
}

func textFor(texts map[string]string, key string, args []any) string {
	text, ok := texts[key]
	if !ok {
		log.Printf("No translation for key %s", key)
		return key
	}
	translated := make([]any, len(args))
	for i, arg := range args {
		if err, isError := arg.(error); isError {
			arg = Message(err)
		}
		translated[i] = arg
	}
	return format(text, translated)
}

// Languages returns the languages of the file, with the names that
// LocaleVariable takes, in the order of the columns.
func Languages() []string {
	loaded()
	return slices.Clone(columns)
}

// Cell returns the text of a key in the column of a language, without completing
// it with another language: it is empty when the cell is empty.
func Cell(language, key string) string {
	return loaded()[language][key]
}

// IsDisplayed tells whether this program can show its texts in a language.
func IsDisplayed(name string) bool {
	return !notDisplayed[name]
}

// TranslateFyne gives Fyne our translations of the texts that it adds itself,
// such as Yes and No in the dialogs. Fyne always uses the language of the
// system, and does not have all our languages.
func TranslateFyne() error {
	return translateFyne(current())
}

func translateFyne(texts map[string]string) error {
	data, err := json.Marshal(map[string]string{
		"Yes":        texts["Fyne.Yes"],
		"No":         texts["Fyne.No"],
		"OK":         texts["Fyne.OK"],
		"Cancel":     texts["Fyne.Cancel"],
		"Error":      texts["Fyne.Error"],
		"Cut":        texts["Fyne.Cut"],
		"Copy":       texts["Fyne.Copy"],
		"Paste":      texts["Fyne.Paste"],
		"Select all": texts["Fyne.SelectAll"],
		"Undo":       texts["Fyne.Undo"],
		"Redo":       texts["Fyne.Redo"],
	})
	if err != nil {
		return err
	}
	return lang.AddTranslationsForLocale(data, lang.SystemLocale())
}

// message is an error with a translated text.
type message struct {
	key  string
	args []any
}

// Error returns an error to show to the user. Its Error method gives the
// English text, for the log; Message and T give the text in the language of the
// user. The rules for the key and the arguments are those of T.
func Error(key string, args ...any) error {
	return &message{key: key, args: args}
}

func (m *message) Error() string {
	text, ok := loaded()[english][m.key]
	if !ok {
		return m.key
	}
	return format(text, m.args)
}

// Unwrap gives the errors that are arguments to errors.Is and errors.As.
func (m *message) Unwrap() []error {
	var causes []error
	for _, arg := range m.args {
		if err, ok := arg.(error); ok {
			causes = append(causes, err)
		}
	}
	return causes
}

// Message returns the text of an error in the language of the user, if it was
// made by Error, and the text it has otherwise.
func Message(err error) string {
	if m, ok := err.(*message); ok {
		return T(m.key, m.args...)
	}
	return err.Error()
}

// Localized is for the functions that show an error themselves, such as
// dialog.ShowError: the text of the error it returns is Message(err).
func Localized(err error) error {
	return errors.New(Message(err))
}

func format(text string, args []any) string {
	if len(args) == 0 {
		return text
	}
	pairs := make([]string, 0, 2*len(args))
	for i, arg := range args {
		pairs = append(pairs, "{"+strconv.Itoa(i)+"}", fmt.Sprint(arg))
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// readWorkbook reads the first sheet of the file. It also returns the languages,
// in the order of the columns.
func readWorkbook(data []byte) (table, []string, error) {
	file, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	rows, err := file.GetRows(file.GetSheetName(0))
	if err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 {
		return nil, nil, fmt.Errorf("the first sheet is empty")
	}
	header := rows[0]
	translations := table{}
	var languages []string
	for _, name := range header[1:] {
		if name = strings.TrimSpace(name); name != "" {
			translations[name] = map[string]string{}
			languages = append(languages, name)
		}
	}
	if translations[english] == nil {
		return nil, nil, fmt.Errorf("there is no column %s", english)
	}
	for _, row := range rows[1:] {
		if len(row) == 0 || strings.TrimSpace(row[0]) == "" {
			continue
		}
		key := strings.TrimSpace(row[0])
		// GetRows leaves out the empty cells at the end of a row
		for column := 1; column < len(row) && column < len(header); column++ {
			name, text := strings.TrimSpace(header[column]), strings.TrimSpace(row[column])
			if name != "" && text != "" {
				translations[name][key] = text
			}
		}
	}
	return translations, languages, nil
}

// chooseLanguage returns the name of the column to use: the one that was
// requested if it exists, otherwise the one for the language of the
// system, otherwise English.
func (t table) chooseLanguage(requested, system string) string {
	if requested = strings.TrimSpace(requested); requested != "" {
		if name, ok := t.closest(requested); ok {
			return name
		}
		log.Printf("%s=%s: this program cannot use this language", LocaleVariable, requested)
	}
	if name, ok := t.closest(system); ok {
		return name
	}
	return english
}

// closest looks for the column of a language as Java does for its bundles: with
// the region (fr_CA), with the script (zh_HANT), then the base language (fr).
func (t table) closest(locale string) (string, bool) {
	tag, err := language.Parse(locale)
	if err != nil {
		return "", false
	}
	base, _ := tag.Base()
	script, _ := tag.Script()
	region, regionConfidence := tag.Region()
	name := base.String()
	if name == "nb" || name == "nn" {
		// the systems name the two forms of Norwegian
		name = "no"
	}
	if notDisplayed[name] {
		return "", false
	}
	candidates := []string{name + "_" + strings.ToUpper(script.String()), name}
	if regionConfidence == language.Exact {
		// it is given, not deduced from the language
		candidates = append([]string{name + "_" + region.String()}, candidates...)
	}
	for _, candidate := range candidates {
		if t[candidate] != nil {
			return candidate, true
		}
	}
	return "", false
}

// textsFor returns the texts of a language, completed by its base language and
// by English.
func (t table) textsFor(name string) map[string]string {
	base, _, _ := strings.Cut(name, "_")
	texts := map[string]string{}
	for _, source := range []string{english, base, name} {
		for key, text := range t[source] {
			texts[key] = text
		}
	}
	return texts
}
