#!/usr/bin/env python3
"""Reads and changes a translations.xlsx file.

  translations.py FILE show [PATTERN]      the rows whose key or English text has PATTERN
  translations.py FILE apply ROWS.tsv      adds or revises rows
  translations.py FILE delete KEY...       deletes rows

The first line of ROWS.tsv is "key" and the languages, in any order. A cell that
is empty leaves the workbook as it is. \\n in a cell is a line break. Every
change is printed. This script does not translate.
"""
import re
import sys

import openpyxl
from openpyxl.styles import Alignment


def text(value):
    return "" if value is None else str(value)


def main():
    if len(sys.argv) < 3 or sys.argv[2] not in ("show", "apply", "delete"):
        sys.exit(__doc__)
    file, command, arguments = sys.argv[1], sys.argv[2], sys.argv[3:]
    workbook = openpyxl.load_workbook(file)
    sheet = workbook.worksheets[0]
    columns = {text(cell.value).strip(): cell.column for cell in sheet[1] if cell.value}
    rows = {text(row[0].value).strip(): row[0].row for row in sheet.iter_rows(min_row=2) if row[0].value}

    if command == "show":
        pattern = re.compile(arguments[0] if arguments else "", re.IGNORECASE)
        for key, number in rows.items():
            if pattern.search(key) or pattern.search(text(sheet.cell(number, columns["en"]).value)):
                print(key)
                for language, column in columns.items():
                    if language != "key" and sheet.cell(number, column).value:
                        print(f"    {language}: {sheet.cell(number, column).value}")
        return

    if command == "delete":
        unknown = [key for key in arguments if key not in rows]
        if unknown:
            sys.exit(f"not in the file: {', '.join(unknown)}")
        for key in sorted(arguments, key=rows.get, reverse=True):
            sheet.delete_rows(rows[key])
            print(f"deleted {key}")
        workbook.save(file)
        return

    with open(arguments[0], encoding="utf-8") as source:
        lines = [line.rstrip("\r\n").split("\t") for line in source if line.strip()]
    header = [name.strip() for name in lines[0]]
    unknown = [name for name in header if name not in columns]
    if header[0] != "key" or unknown:
        sys.exit(f"the first line must be key and the languages of the file; not in the file: {unknown}")
    for line in lines[1:]:
        if len(line) > len(header):
            sys.exit(f"{line[0]}: {len(line)} cells, but the header has {len(header)}")
    changes = 0
    for line in lines[1:]:
        key = line[0].strip()
        if key not in rows:
            # after the last key; max_row also counts rows that only have a format
            rows[key] = max(rows.values(), default=1) + 1
            sheet.cell(rows[key], columns["key"], key)
            print(f"added {key}")
        for language, value in zip(header[1:], line[1:]):
            value = value.strip().replace("\\n", "\n")
            cell = sheet.cell(rows[key], columns[language])
            if value and value != text(cell.value):
                print(f"{key} {language}: {text(cell.value)!r} -> {value!r}")
                cell.value = value
                cell.alignment = Alignment(wrap_text=True, vertical="top")
                changes += 1
    workbook.save(file)
    print(f"{changes} cells changed in {file}")


main()
