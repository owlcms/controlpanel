---
name: update-translations
description: "Use when: adding or revising a text of the user interface of this program, translating a hard-coded string, or editing translations.xlsx. Keywords: translation, translations.xlsx, i18n, i18n.T, localization, add translation key, update translation text, language."
---

# Update Translations

The texts of this program are in `shared/i18n/translations.xlsx`, which is built into the program. It has the format of the translation sheet of OWLCMS: `key`, then one column per language. Unlike OWLCMS, there is no Google sheet and no TSV proposal to import: change the workbook directly.

## Workflow

1. In the code, use `i18n.T("Some.Key")`, or `i18n.T("Some.Key", a, b)` for a text with `{0}` and `{1}`. The key must be a string literal. The package is `shared/i18n`.
   - For an error that the user can see, return `i18n.Error("Some.Key", args...)`: it is in English in the log. Show it with `dialog.ShowError(i18n.Localized(err), window)`, or give it as an argument of `i18n.T`, which translates it.
2. Look for an existing key first: `python3 .github/skills/update-translations/translations.py shared/i18n/translations.xlsx show "pattern"`.
3. Write the rows in a temporary TSV file outside the repository. The first line is `key` and the languages, tab-delimited, without quotes. For a revision, only the languages that change are needed.
4. Apply it: `python3 .github/skills/update-translations/translations.py shared/i18n/translations.xlsx apply rows.tsv`. It prints every change. Use `delete KEY` for a key that is no longer used.
5. Run `go test ./shared/i18n`. It checks that every language is complete, that the placeholders match, and that the code and the file have the same keys.
6. Report the keys that were added or revised: a change to an xlsx file cannot be read in a git diff.

A git conflict in the workbook cannot be merged: take one version, and apply the rows of the other again.

## Columns

- Fill all the base languages: `en`, `es`, `fr`, `pt`, `ru`, `de`, `sv`, `da`, `fi`, `no`, `fo`, `hu`, `ro`, `pl`, `hy`, `he`, `ar`, `el`, `ja`, `zh_HANT`, `et`.
- Leave a regional column (`en_CA`, `es_EC`, `fr_CA`...) empty when it would be the same as its base language, which is used instead.
- Fill `fr_CA` when Canada uses another term: France `plateau`, Canada `session`; also `disques`/`plaques`, `modèle`/`gabarit`, `replay`/`reprise`, `score`/`pointage`.
- `he` and `ar` are filled, but the program uses the language of the computer, or English, instead: Fyne does not order right-to-left text correctly when it has Latin words or numbers. See `notDisplayed` in the package.

## Writing the Translations

- Claude (or the AI agent doing the task) is the translator. Translate the meaning, from your knowledge of each language and of how Olympic Weightlifting competitions are managed. No literal translation, no dictionary, no translation service. A script only applies or checks the rows.
- Use the terms that the workbook already has, then those of OWLCMS, in `shared/src/main/resources/i18n/translation4.csv` of the OWLCMS repository.
- Follow the capitalization rules of each language.
- Do not build a sentence from translated pieces: the grammar differs between languages. Use a text with placeholders.
- `OWLCMS`, `Tracker` and `OBS` are not translated.
- Do not translate the log, nor compare a displayed text in the code: it changes with the language.

## Trying a Language

Start the program with `OWLCMS_LOCALE=fr` (or `fr_CA`, `de`...). The keys `Fyne.*` replace the texts of Fyne itself, such as Yes and No. The control panel has a Language menu, and the programs that it starts inherit `OWLCMS_LOCALE` from it. The menu lists the columns of the workbook, in the same order.

Choosing a language calls `CreateTab` again for each tab, so a text must be read with `i18n.T` when it is displayed, never kept in a package variable. The widgets of `createRunningDisplay` are created only once: set their texts in `CreateTab` or in the function that shows the running program.
