# IEDIT

IEDIT is a terminal-based text editor in the style of IBM's XEDIT, for
Linux, macOS and FreeBSD.  It follows XEDIT's commands, prefix
commands, targets, SET and QUERY options and function (PF) keys, so an
XEDIT user can sit down and work, and it adds what a modern editor is
expected to have.

IEDIT is not a full IDE; it is a text editor.  With the macro facility,
though, it might be possible to add IDE-like features.

What IEDIT adds to XEDIT, and where it differs on purpose, is in one
place: `HELP COMPATIBILITY` in the editor (`docs/compatibility.help`).

Ready-to-run tarballs of each release, for Linux (amd64, arm64,
s390x), macOS (arm64, amd64) and FreeBSD (amd64, arm64), are on the
[Releases page](https://github.com/CheyenneWills/iedit/releases): take
the one for your system and follow the `INSTALL` file inside it.  No
Go or C compiler is needed.

## What it has

- XEDIT's commands with their minimum abbreviations, prefix commands
  (`DD`, `CC`, `"`, `>` ...), targets, ALL and selective display, SET,
  QUERY, EXTRACT and STATUS, function (PF) keys and a PROFILE XEDIT,
  with the screen behaving like a 3270 in block mode.
- UNDO and REDO to any depth; a journal that recovers unsaved changes
  after a crash or killed session; SAVE that never leaves a half-written
  file.
- UTF-8 (and Latin-1) files, tabs and trailing blanks kept as they are.
- Blocks (line, box and stream), the system's clipboard, the mouse.
- Syntax coloring from grammar files you can write yourself, with
  grammars for:
  - **programming languages:** C and C++, C#, Go, Icon, Java,
    JavaScript, Lua, m4, Perl, Python, REXX, Ruby, Rust, SNOBOL4 and
    SPITBOL, SQL, the shell, TypeScript;
  - **markup and data:** CSS, HTML, JSON, Markdown, TOML, XML, YAML,
    INI files;
  - **assemblers:** NASM, the GNU assembler (gas), IBM's High Level
    Assembler (HLASM);
  - **others:** Dockerfiles, makefiles, diffs and patches.

  `iedit-synconv` converts Sublime Text and TextMate grammars to
  IEDIT's format.
- Brackets matched, folding, auto-indent.
- Macros in any language (a library for Python), and in REXX with
  ooRexx or Regina; PROJECT, PGREP, PCHANGE and PRCHANGE, macros for
  a project's files.
- Language servers: diagnostics, completion, definitions, hover,
  renaming, semantic coloring.
- Git: what has changed shown beside the lines, blame, diffs.
- `iedit --remote file:line`: a file opened in the IEDIT already
  running (for Sublime Merge, git and the like; `--wait` for commit
  messages).
- Spelling: marks misspelled words (in comments and strings, or in
  prose, as the grammar specifies) and offers corrections from a pick
  list using the system's aspell or hunspell.
- FUZZY: find a line by typing some of its letters.

## Getting started

    iedit file ...            # edit one or more files
    iedit file:42:10          # open file at line 42, column 10
    iedit +42:10 file         # the same, with +line[:col]
    iedit                     # choose a file, or start a new one
    iedit -pick src '*.go'    # choose from the .go files below src
    iedit -p myprofile file   # with another profile
    iedit -noprof file        # with none
    iedit -help               # the options, in brief

The help has two starting points.  If you are new to the XEDIT family
of editors, run `HELP NEW` for a quick tour of the screen and basic
commands (`docs/new.help`), then read `HELP GUIDE`, the task-by-task
user's guide (`HELP GUIDE FINDING`, `HELP GUIDE BLOCKS` ...; also
readable directly as `docs/guide.md`).  If you are coming from XEDIT,
`HELP COMPATIBILITY` lists what IEDIT adds and where it differs.
`HELP` alone is the reference -- every command, prefix command, target,
SET option (each marked as view, file, or global), QUERY item, and key
-- and `HELP name` shows one entry.  `HELP TOPICS` lists the longer
help files: grammars, macros, configuration, language servers, and git.

`docs/profile.sample` sets every setting and key to its default, so it
also shows them all: copy it to `~/.config/iedit/profile.iedit` and
change what you like.

## Building

You need Go (1.27 or later).  Python 3 is needed for the tests and for
macros written in Python; git and language servers are optional.  The
REXX hosts need a C compiler and ooRexx or Regina.

It runs on Linux, macOS and the BSDs (on the BSDs, use `gmake` for
`make`).  It is used on Linux and verified to start on FreeBSD; `make
test` checks that it builds for the other platforms.  Outside Linux,
`SHELL -TERMINAL` runs its command over a pipe rather than a
pseudo-terminal.  Changes made to files and repositories by other
programs are detected immediately (inotify on Linux, kqueue on macOS
and the BSDs), or within two seconds for remote filesystems (NFS, AFS).

    make                      # builds ./iedit and ./iedit-synconv
    make -C rexx              # the REXX host for ooRexx (optional)
    make -C rexx REXX=regina  # ... or for Regina
    make test                 # go vet, unit and screen tests

When run from its build directory, the editor finds its grammars,
macros, language server configurations and help beside the binary.

The build records the version shown by `QUERY VERSION`: the output of
`git describe` (the latest tag and commits since, plus `-dirty` for
uncommitted changes), or the value passed via `make VERSION=1.2`.

## Installing

    make install                        # into /usr/local
    make PREFIX=/usr install            # elsewhere (pass PREFIX to make too)
    make PREFIX=/usr DESTDIR=/tmp/pkg install   # staged, for a package
    make uninstall

| What                                        | Where                     |
|---------------------------------------------|---------------------------|
| the program and the grammar converter       | `$PREFIX/bin`             |
| grammars, macros, LSP configurations, help  | `$PREFIX/share/iedit`     |
| README, license, sample profile             | `$PREFIX/share/doc/iedit` |
| the REXX hosts, if built (`make -C rexx`)   | `$PREFIX/libexec/iedit`   |

The editor locates its files relative to its executable (following
symlinks): beside the binary when run from a build tree, or in
`../share/iedit` and `../libexec/iedit` when installed.  An installed
tree can therefore be copied or unpacked anywhere, with a symlink to
`bin/iedit` in your PATH.  The directories set by PREFIX at build time
are checked last.

System-wide macros, grammars, language server configurations and a
profile (separate from the editor's own shipped files) go in
`/etc/iedit` (`make SYSCONFDIR=...` to choose another path).  IEDIT
searches it after your `~/.config/iedit` and before its own directory
(`HELP CONFIGURATION`).

### A release tarball

Each release's tarballs are on the
[Releases page](https://github.com/CheyenneWills/iedit/releases), built
by GitHub when the release is tagged (DEVELOPERS.md, "Releases"), with
a `SHA256SUMS` file to check them.  INSTALL (at the top of the tarball)
explains how to install one.  `make dist` builds `dist/iedit-VERSION-DATE-OS-ARCH.tar.gz` (DATE is
the commit date, YYYYMMDD) for copying to another machine or one
without a build environment.  The archive holds `iedit-VERSION/` --
`bin` (static binaries needing no C library), `share`, and the REXX
host source in `src/rexx` -- plus an `iedit` symlink pointing to it:

    cd /opt
    tar -xzf iedit-2.0-20261226-linux-amd64.tar.gz  # /opt/iedit-2.0, /opt/iedit
    ln -s /opt/iedit/bin/iedit /usr/local/bin/iedit
    make -C /opt/iedit/src/rexx install       # the REXX host (optional)

The next version's tarball unpacks beside it and updates the `iedit`
symlink to point to itself, leaving the old version until you remove
it.  Go can cross-compile for any supported target (`go tool dist
list`):

    make dist                             # for this system
    make dist GOOS=linux GOARCH=s390x     # for Linux on IBM Z
    make dist GOOS=darwin GOARCH=arm64    # for macOS on Apple silicon
    make dist-all                         # each of DIST_TARGETS

## Developing

How the source is laid out, how it works and how it is tested:
`DEVELOPERS.md`.

## License

IEDIT is under the Zero-Clause BSD license (0BSD): use, copy, modify
and distribute it for any purpose, with no conditions; see `LICENSE`.
The programs built from it include the Go standard library and a few Go
modules, whose licenses require that their notices accompany the binaries:
`THIRD-PARTY-NOTICES` has them, and `make install` and `make dist` ship
it beside `LICENSE`.

IBM, z/VM, CMS and XEDIT are trademarks of International Business
Machines Corporation.  IEDIT is not affiliated with or endorsed by IBM;
the names are used only to say what it is compatible with.

## Brief history

IEDIT started as an experiment in AI "vibe coding", with two goals:

- To see whether current AI could work in a programming language
  outside the mainstream: the Icon programming language, in its
  [Unicon](https://github.com/uniconproject/unicon) implementation.
- To see whether an XEDIT-like editor could be written that brings in
  modern editor features such as git integration, language servers
  (LSP) and syntax coloring.

The experiment went beyond my initial expectations.  The AIs were able
to use Icon to implement a very decent, modern interpretation of XEDIT.
However, the Icon implementation (Unicon) has some limitations in its
system interfaces: lower-level file management, handling critical
errors (that is, catching run-time errors), and some lower-level screen
management.  In addition, because Icon is not readily available on many
platforms, building and installing the editor also meant building and
installing the Icon language and its run-time.

To resolve these deficiencies, the editor was rewritten in Go, and
enhanced further afterward.  The rewrite is version 2.0.

## Author, and who did what

**Cheyenne Wills -- the architect.**  The design of IEDIT and the ideas
behind it:

- Directing the AIs through the design and coding process: describing
  how XEDIT works, and defining which new features fit the spirit of
  XEDIT.
- The split between the editor and the screen: the screen works like a
  3270 in block mode, a set of fields the editor lays out, edited on
  the screen without the editor seeing it, and handed back to the
  editor as a whole when Enter or a function key is pressed.
- How macros are run: as programs of their own, in any language, that
  talk to the editor over a pipe one line at a time (CMD, EXTRACT, MSG,
  READ), with a host program for REXX (ooRexx or Regina).
- The syntax grammars and how coloring works: grammars written as
  SNOBOL-style patterns (`span`, `break`, `any`, `pos` ...) with named
  productions and states, matched by backtracking in SNOBOL's order;
  coloring kept line by line, and after a change done again only
  until it settles.
- Everything IEDIT adds beyond XEDIT: UNDO and REDO to any depth; the
  journal that recovers unsaved changes after a crash or killed
  session, and saving that never leaves a half-written file; UTF-8 and
  Latin-1 files; line, box and stream blocks, the system's clipboard
  and the mouse; bracket matching, folding and auto-indent; the grammar
  converter for other editors' grammars; language servers; git; spell
  checking; FUZZY and the pick list (`-pick`); PROJECT, PGREP, PCHANGE
  and PRCHANGE; RELOAD; `iedit --remote`; key chords and KEYDEF; the
  terminal's title; the configuration path, with `/etc/iedit` for a
  whole system.
- Deciding what to keep, revise, and release, and under which license.

**Claude** (Anthropic) -- most of the code: the Unicon version first,
then the Go version and the features since, the tests and the help;
addressing review findings and checking incoming fixes before they were
kept.

**Gemini** (Google) -- code review and development: several rounds of
review, and fixes and improvements across the editor and the grammar
converter.
