# Developing IEDIT

## Source

The tree:

| Directory            | What is in it                                       |
|----------------------|-----------------------------------------------------|
| `cmd/iedit/`         | the editor: one Go package, `main`                  |
| `cmd/iedit-synconv/` | the grammar converter (its own program)             |
| `syntax/`, `macros/` | grammars and macros the editor comes with (the Python macros share `iedit.py`, `iegrep.py`, `ieproject.py`) |
| `lsp/`, `docs/`      | language server configurations; the help            |
| `rexx/`              | the REXX host program, in C (its own README)        |
| `tests/`             | the screen tests, and their files                   |
| `tools/`             | the screen test runner; `gofmt4`                    |

Built with `make`, the programs are put at the top of the tree, where
they find `syntax/`, `macros/`, `lsp/` and `docs/` beside them (as
installed, in `share/iedit`).  The editor's dependencies are
`golang.org/x/term` and `golang.org/x/sys`; the converter's,
`gopkg.in/yaml.v3`.

The Go source is formatted as gofmt formats it, but indented with 4
spaces: `make fmt` (`tools/gofmt4`) formats it, and `make test` checks
it.  gofmt itself would put tabs back, so leave it (and an editor's
format-on-save with it) off.

The editor's files, in `cmd/iedit/`:

| File          | What is in it                                              |
|---------------|------------------------------------------------------------|
| `iedit.go`    | the main loop                                              |
| `events.go`   | the event loop: keys, window size, and the wakes           |
| `crash.go`    | a panic or a signal: the files saved aside, a crash report |
| `core.go`     | views and files, the command table, the attention handler  |
| `types.go`    | the records: views, files, lines, fields ...               |
| `edit.go`     | the change primitives, UNDO and REDO, CHANGE, DELETE ...   |
| `cmds.go`     | most other commands                                        |
| `target.go`   | targets and searching                                      |
| `prefix.go`   | prefix commands and prefix macros                          |
| `brackets.go` | matching brackets, folding, the gutter, auto-indent        |
| `set.go`, `query.go` | SET; QUERY, EXTRACT and STATUS                      |
| `readonly.go`, `curdir.go` | SET READONLY; SET CURDIR                      |
| `fileid.go`, `reload.go` | SET FNAME/FTYPE/FMODE, line ends; RELOAD        |
| `showmatch.go`, `title.go` | SET SHOWMATCH; the terminal's title (SET TITLE) |
| `screen.go`, `keys.go` | the 3270-style screen and the keyboard            |
| `keyctx.go`, `keyline.go` | key contexts; a key's commands and the current line |
| `complete.go`, `drop.go` | Tab completion; file:line arguments, dropped files |
| `layout.go`, `screens.go` | what goes on the screen; logical screens       |
| `save.go`, `charset.go` | saving; UTF-8 and Latin-1                        |
| `block.go`, `colcmds.go`, `getput.go` | blocks; column commands; GET/PUT   |
| `config.go`, `profile.go` | the configuration path; the profile            |
| `macro.go`, `macrojson.go` | macros; their replies, and the JSON protocol  |
| `syntax.go`, `synquery.go` | grammar files and the lexer; QUERY SYNRULE    |
| `spell.go`    | SET SPELL and SPELL (aspell or hunspell)                   |
| `output.go`, `pty_*.go` | SHELL -TERMINAL: a command's output as it comes  |
| `remote.go`, `remote_term.go` | iedit --remote; a terminal opened for it   |
| `pipe.go`     | writing to the servers and programs without blocking       |
| `watch*.go`   | files changed on disk: inotify, kqueue, polling            |
| `clip.go`     | the system's clipboard                                     |
| `markdown.go` | markdown help (the user's guide) shown as text             |
| `lsp.go`, `json.go` | language servers                                     |
| `git.go`, `journal.go`, `fuzzy.go` | git; the journal; FUZZY               |
| `icon.go`     | helpers for Icon-style strings, character sets, scanning   |

Every change to a file goes through three primitives in `edit.go`
(replace, insert and delete lines), which keep line names and selection
levels in step and log what UNDO needs.

The lexer matches a grammar with a backtracking matcher written with
continuations: each kind of pattern calls on to what follows with each
way it matches, and the first way the whole rule matches wins, in
SNOBOL's order.  Coloring is kept per line, and a change colors again
only from the changed line until the line states settle.

Text is held one byte per character -- the file's non-ASCII characters
are mapped to bytes 128-254 by its codec -- with each tab followed by
`\xFF` fillers to its width.  Columns are 1-based throughout, as XEDIT
counts them; `sub`, `from`, `subn`, `at` and `ch` in `icon.go` take
such positions and do not fail out of range.  Commands are
`func(v *View, s string) (string, bool)`: the string is "QUIT",
"CANCEL" or "", and false means the command failed.

## Tests

    make test                     # go vet, unit tests, short screen tests
    ALL=1 tools/runtests.sh       # every screen test
    tools/runtests.sh name ...    # some of them
    UPDATE=1 tools/runtests.sh x  # rewrite a test's expected output
    IEDIT_BIN=/path/iedit tools/runtests.sh   # another build
    make fuzz FUZZTIME=2m         # each fuzz test, for that long

- `tools/vt.py` runs the editor in a pseudo-terminal, sends keys from a
  script and renders the screen; `tools/runtests.sh` runs each
  `tests/*.vt` and compares it with `tests/*.out`, several at a time.
  Long tests run only when the files they cover have changed.
- The screen tests use `tests/config`, where `tests/fakelsp.py` is a
  small language server with fixed answers.
- The unit tests are the `*_test.go` files (`go test`), most of them
  ported from the Unicon version's unit tests.
- The fuzz tests (`fuzz_test.go` in each program) give made-up input
  to what reads it from people and files -- commands, targets, JSON,
  grammar files, journals, other character sets; the converter's
  regular expressions and grammars -- looking for crashes, hangs and
  broken views.  `make test` runs only their seeds and what they once
  found (`testdata/fuzz`).  The command fuzzer runs only built-in
  commands that touch no files, screen or programs, and runs them in a
  directory and HOME of the test's own all the same.

## Releases

A release is an annotated tag, `iedit-2.1` and so on, whose message
says what the release adds and fixes.  Pushing the tag
(`git push origin iedit-2.1`) starts `.github/workflows/release.yml`,
which on GitHub:

1. checks out the tag with its whole history (the version comes from
   `git describe`, and the tarballs' names carry the commit's date);
2. runs `go vet` and the unit tests;
3. builds the tarballs with `make dist` for linux amd64, arm64 and
   s390x, darwin arm64 and amd64, and freebsd amd64 and arm64, and
   writes their `SHA256SUMS`;
4. publishes them as a GitHub Release named for the tag, with the
   tag's message as its notes (an alpha, beta or rc tag as a
   pre-release).

The workflow can also be run by hand from the Actions tab for a tag
that already exists: it builds that tag and replaces the release's
files.  The same tarballs can be built locally with `make dist` (as
above, `GOOS=... GOARCH=...`) to check them before tagging.

## Notes

- Keys, window-size changes (SIGWINCH) and news -- the language
  servers' messages, `iedit --remote`, files changed on disk, SHELL
  -TERMINAL output, the speller -- are waited for in one `select`
  (`events.go`); news wakes it as the key "LSP".  Only the files' disk
  state is polled while idle, every 2 seconds, for what the watching
  does not see (NFS and AFS from another machine, or no watching).  A
  goroutine reads the terminal; SHELL pauses it so that it does not
  take what is typed to the command.  Other goroutines: one reading
  each language server, one per `--remote` connection and the one
  accepting them, the file watcher, the pipe writers, the speller's,
  the SHELL -TERMINAL readers and the signal catcher.  They hand over
  their news; only the main goroutine changes the editor's state.
  Each starts with `defer crashGuard()`.  The one blocking wait on the
  main goroutine is a speller's answer, at most `SPELL_WAIT`.
- Regular-expression targets use Go's `regexp` (RE2): back references
  (`\1`) are not taken.
- Tested on Linux; it builds for macOS and the BSDs (`go vet` is clean
  for them), has been started on FreeBSD, and has not been run on
  macOS.  Changes made to files by other programs are seen at once:
  inotify on Linux (`watch_linux.go`), kqueue on macOS and the BSDs
  (`watch_kqueue.go`, little tried); else, or if the watching stops,
  by the polling.  Whether another editor has a journal is known from
  its lock (`flock`).  On macOS the Alt keys need
  the terminal's "Option as Meta".  The tests use `timeout`, else
  `gtimeout`, else no time limit.
