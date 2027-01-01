# Working on IEDIT -- notes for AI assistants

IEDIT is a full-screen text editor in the style of IBM's z/VM CMS XEDIT,
written in Go, for terminals on Linux, macOS and FreeBSD.  It keeps
XEDIT's commands, prefix commands, targets, SET/QUERY/EXTRACT, profiles
and macros, and adds what a modern editor is expected to have.

Read these first:

- `DEVELOPERS.md` -- the source tree, what each file holds, how the
  editor works inside (one byte per character, 1-based columns, the
  three edit primitives, the event loop), and the tests.
- `README.md` -- what IEDIT is; `INSTALL` -- installing a release.
- `docs/compatibility.help` -- the one place that says where IEDIT
  differs from XEDIT.

Tool-specific entry points (`CLAUDE.md`, `GEMINI.md`) import this file;
Claude Code skills for repeated tasks are in `.claude/skills/`.

## Build and test

    make                      # builds ./iedit and ./iedit-synconv
    make fmt                  # format the Go source (4-space indent)
    go vet ./...
    go test -count=1 ./...    # unit tests
    ALL=1 tools/runtests.sh   # every screen test (about 130)
    tools/runtests.sh NAME    # one screen test
    UPDATE=1 tools/runtests.sh NAME   # re-record its expected output

- Without network access, set `GOPROXY=off` (the dependencies are in
  `go.sum`; a module cache must already hold them) and a writable
  `GOCACHE`.
- The screen tests run `./iedit` as built: run `make` first, or they
  test an old binary.
- After `UPDATE=1`, read `git diff tests/` and make sure only what you
  meant changed.  `helpsearch` shows the reference's line count in its
  footer, so any change in `docs/iedit.help`'s length changes it.
- Check the other systems compile: `CGO_ENABLED=0 GOOS=darwin go vet
  ./cmd/...` and the same with `GOOS=freebsd`.  Linux-only calls go in
  `*_linux.go` files.
- How much to run: for a small change, the unit tests and the screen
  tests that cover it; for anything touching layout, keys, the screen,
  or many files, everything.  Goroutine-related changes: also
  `go test -race` and a `-race` build under the screen tests.

### Writing tests

- A package's unit tests are beside it, in its external test package
  (`package editor_test`, ...); tests of no one package are with
  `commands`.  They share global state; start each with `testkit.Ut(t)`.
  Helpers in `internal/testkit`: `Aview(t, lines)` makes a view,
  `Bc(v, "command")` runs a command, `Q(v, "item")` queries,
  `Check(t, desc, got, want)` compares.  Try `go test -shuffle=on`
  after adding tests.
- Screen tests are `tests/NAME.vt` scripts driven by `tools/vt.py`
  (keys, text, wait, screen, cursor, resize, shell); header lines are
  explained at the top of `tools/runtests.sh`.  The `iedit-screen-test`
  skill has the details.
- Tests run with `-nosys`, so a host's `/etc/iedit` is never read.
- Anything asynchronous (SHELL -TERMINAL, --remote, language servers)
  must not race the script: make it wait for a file the test creates
  (`shell touch go`), not only on `wait`.

## Code conventions

- Format with `make fmt` (`tools/gofmt4`: gofmt's layout, 4-space
  indents).  Plain `gofmt`, or an editor's format-on-save, puts tabs
  back -- don't.
- Columns and string positions are 1-based, as in XEDIT; use the
  helpers in `internal/utils/icon.go` (`Sub`, `From`, `Subn`, `At`,
  `Ch`), which do not fail out of range.
- A command is `func(v *View, s string) (string, bool)`: "QUIT",
  "CANCEL" or "", and false when it fails (`Succeed()`, `Failed()`,
  `Emsg(v, text)`).
- Every change to a file's lines goes through the primitives in
  `internal/editor/edit.go`, which keep UNDO, line names and selection
  levels right.
- Only the main goroutine changes the editor's state; other goroutines
  hand news over (see `internal/screen/events.go`) and start with
  `defer editor.CrashGuard()`.
- The editor is packages in `internal/`, lowest first: `utils`,
  `config`, `editor` (the core), `syntax`, `screen`, `commands`, then
  `git`, `fuzzy`, `remote`, `macro`, `lsp`, `spell`; a package imports
  only lower ones.  Where a lower package must call a higher, it goes
  through a function variable the higher sets (`hooks.go`).
  DEVELOPERS.md says what each holds.
- Comments say what a function is or does, in the style already there.
  Keep functions short enough to read; split long ones into named steps.
- A new SET option, QUERY item or command needs an entry in
  `docs/iedit.help` (a unit test checks every one has one) and, if it
  has a default, a line in `docs/profile.sample` (which sets every
  default; a unit test runs it).

## The documentation is data

The editor reads its help files, so their layout matters (the
`iedit-docs` skill has a checklist):

- In `.help` files, section titles are capitals at column 1; nothing
  else starts at column 1 with a capital.  Entry headers are indented
  2 (`  DELete [target]`), descriptions 6, tables 8 or more.  The
  capitals in a name are its shortest abbreviation and are what HELP
  matches -- never change their case.  Alternative names: ` / `.
- `docs/guide.md` is shown by the editor's own Markdown renderer
  (`internal/syntax/markdown.go`): headings, paragraphs, lists, tables,
  quotes, code, bold, emphasis and links only.  Its `##` headings are
  looked up by `HELP GUIDE <words>` and referred to by name; don't
  rename them.
- Lines at most 72 columns; two spaces after a sentence's full stop.
- US English (color, behavior, license).  The editor is called IEDIT.
- Name XEDIT only where it matters (compatibility, `.xedit` files,
  PROFILE XEDIT, REXX's ADDRESS XEDIT, PF key names), not "as in
  XEDIT" in passing.
- Function keys are F1 to F24 first (`SET F3`); XEDIT's PF names are
  the alternative (`SET PF3` is the same).  `QUERY PF` still lists
  PF01..PF24 and a macro's READ returns PF names, as XEDIT macros expect.
- Every example in the help must be true: try it in the editor.

## Behavior and compatibility

- XEDIT's behavior is the reference.  Where its manuals are silent,
  IEDIT does what XEDIT does; where unsure, ask the maintainer, who can
  check on a real z/VM system.  Deliberate differences go in
  `docs/compatibility.help`.
- Do not copy text from IBM's manuals or help files, or code or text
  from other XEDIT-like editors: IEDIT is 0BSD.  Describe behavior in
  your own words.
- New Go dependencies need their license notices in
  `THIRD-PARTY-NOTICES`; prefer none.

## Commits and releases

- Since the 2.0 release the history is kept: each change is a commit of
  its own, with a message that says what it does and why.  Commits are
  squashed only when they are work in progress toward one change (for
  example fixes to a change not yet pushed).  Never rewrite pushed
  history; do not tag or push unless asked.
- Credit AI help in the commit message with trailers, e.g.
  `Co-Authored-By: Claude <noreply@anthropic.com>` or
  `Co-Authored-By: Gemini <noreply@google.com>`.
- Releases are an annotated tag (`iedit-2.0`, `iedit-2.1` ...); pushing
  it makes GitHub build the tarballs and publish the release
  (`.github/workflows/release.yml`; DEVELOPERS.md, "Releases", and the
  `iedit-release` skill).  `QUERY VERSION` comes from
  `git describe`; an alpha, beta or rc version also shows the commit's
  short hash.
- When several assistants work in turn, they leave notes for each other
  in `HANDOFF.md` at the top of the tree (git-ignored): each writes its
  own "reply (round n)" section and never edits the other's.
