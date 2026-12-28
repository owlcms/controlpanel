# Development Guidance

## Shell

Development is on macOS, and the shell is zsh, not bash. Commands that work in bash can fail in zsh:

- A glob that matches nothing is an error (`no matches found`) instead of being passed through. Quote patterns meant for the command, such as `git ls-files '*.go'` or `find . -name '*.go'`.
- Unquoted variables are not split into words. Use an array when a variable holds several arguments.
- Put text containing `!` in single quotes.

For anything longer than a one-liner, write a script with a bash shebang and run it with `bash script.sh`.

## Git Commits

- Never add a Copilot `Co-authored-by` trailer to a commit message.

## Translations

- Never hard-code a new text of the user interface. Use `i18n.T("Some.Key")` and follow the `update-translations` skill, which edits `translations.xlsx`. Log messages stay in English.

## Fyne UI Concurrency

- Perform UI changes from background work through `fyne.Do(...)`, or `fyne.DoAndWait(...)` when the worker needs the update finished before it continues, so they run on the Fyne UI thread. Do not mutate Fyne widgets directly from a worker. Event callbacks such as button taps already run on the UI thread and need no dispatch.
- Keep the closure passed to `fyne.Do(...)` short: perform network requests, process execution, file I/O, and other blocking work before dispatching the UI update.
- Do not use `RunOnMain`; it is obsolete. `fyne.Do(...)` is the supported dispatch mechanism.