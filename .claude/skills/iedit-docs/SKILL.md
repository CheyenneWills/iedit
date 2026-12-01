---
name: iedit-docs
description: Edit IEDIT's help files (docs/*.help), user's guide (docs/guide.md) and other docs without breaking how the editor reads them. Use for any change to docs/, README.md or INSTALL, including adding help for a new command, SET option or QUERY item.
---

# Editing IEDIT's documentation

The help files are read by the editor: HELP finds entries and sections
by their layout, and the help box colors lines by it.  Wording can change
freely; layout must follow these rules.

## Layout of a .help file

    SECTION TITLE                    capitals at column 1

      Prose paragraph, indented 2.

      DELete [target]                entry header: indent 2
          Description, indented 6.   description: indent 6
            table rows               tables: indent 8 or more

- Nothing but a section title starts at column 1 with a capital.
- **The capitals in an entry's name are its shortest abbreviation**, and
  HELP matches on them (`DELete` is DEL).  Never change their case.
- Alternative names in one header are separated by ` / `
  (`Fn / PFn`, `PREServe / RESTore`).
- A header whose syntax wraps continues at indent 6 (see `CTLchar`).
- A prose line at indent 2 must not be followed directly by a line at
  indent 6, or it is taken for an entry.
- Lines are at most 72 columns; two spaces after a sentence's full stop.
- Section titles are looked up by name (`HELP SET OPTIONS`): don't
  rename them.

## The guide (docs/guide.md)

- Rendered by the editor's own Markdown code (`markdown.go`): `#`
  headings, paragraphs, `-` and `1.` lists, `|` tables, `>` quotes,
  fenced and indented code, `` `code` ``, `**bold**`, `_emphasis_`,
  `[links](url)`.  Nothing else.
- `##` headings are found by `HELP GUIDE <words>` and referred to by name
  in other help: don't rename them.

## Conventions

- US English.  The editor is IEDIT.
- Name XEDIT only where it matters (compatibility, `.xedit` files,
  PROFILE XEDIT, ADDRESS XEDIT, PF key names).
- Function keys are F1..F24 first; XEDIT's PFn names second.
- Every example must work: try it in the editor (`./iedit -nosys file`).
- Never copy text from IBM's manuals or help files; describe behavior in
  your own words.
- Say where IEDIT differs from XEDIT in `docs/compatibility.help` only.

## Adding help for something new

- Command: an entry under COMMANDS in `docs/iedit.help`.
- SET option: an entry under SET OPTIONS, beginning `(view)`, `(file)`
  or `(global)` for whose setting it is; and its default in
  `docs/profile.sample`.
- QUERY item: an entry under QUERY AND EXTRACT (or the SET entry covers
  it).
- `go test -run TestHelpEntries ./cmd/iedit` checks every command, SET
  option and QUERY item has an entry.

## Checking

    go test -count=1 ./cmd/iedit      # help entries, guide sections,
                                      # the sample profile
    make && ALL=1 tools/runtests.sh   # screen tests

Help screens in the screen tests (`helpnav`, `helpsearch`, `showkey`,
`query`) change with the text: re-record them
(`UPDATE=1 tools/runtests.sh NAME`) and check that the diff is only text.
