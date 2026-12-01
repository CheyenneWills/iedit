---
name: iedit-screen-test
description: Write, run and re-record IEDIT's screen tests (tests/*.vt scripts driven by tools/vt.py). Use when adding a test for something visible on the screen, when a change makes screen tests fail, or when re-recording expected output.
---

# IEDIT screen tests

A screen test runs the real editor in a pseudo-terminal, sends it keys
from a script, and compares the rendered screens with recorded output.

- Script: `tests/NAME.vt`; expected output: `tests/NAME.out`.
- Runner: `tools/runtests.sh`; driver: `tools/vt.py`.
- The runner uses `./iedit` as built: **run `make` first.**

## Running

    tools/runtests.sh NAME ...        # these tests
    ALL=1 tools/runtests.sh           # every test (long ones too)
    UPDATE=1 tools/runtests.sh NAME   # re-record NAME.out
    IEDIT_BIN=path tools/runtests.sh  # another build

After re-recording, always read `git diff tests/NAME.out` and check that
only what your change should change has changed.  `helpsearch` shows the
help's line count, so it changes whenever `docs/iedit.help` grows or
shrinks.

## Writing a test

Start from a similar test in `tests/`.  The first lines are headers:

    # vt: -r 14 -c 60          screen rows and columns (-a: record colors)
    # covers: cmd/iedit/x.go   the sources it tests (long tests run only
                               when one of them changed, or with ALL=1)
    # files: a.txt b.txt       copied from tests/ into the run directory
    # edit: a.txt              edit this file instead of sample.txt
    # setup: shell command     run first, in the run directory
    # env: NAME=value          ($root is the top of the tree)
    # home: yes                the run directory is $HOME
    # cwd: dir                 start in that directory
    # needs: path              skip if that file is missing
    # iedit: options           editor options (default -noprof)

Then comment lines saying what the test shows, then the script:

    text set number on        type text (the rest of the line)
    keys enter                named keys: enter tab btab esc bs up down
                              left right home end ins del pgup pgdn
                              f1..f12 s-f1 c-a..c-z a-a..a-z a-1 a-enter
    screen                    record the screen (and colors, with -a)
    cursor                    record the cursor position
    wait 0.5                  pause
    resize 20 80              change the window size
    shell touch go            run a shell command in the run directory
    mouse press 9 12          mouse: press, drag, release ROW COL [MOD]
    paste text                a bracketed paste
    clipboard / title         record the clipboard (OSC 52) / title
    status                    wait for the editor to end; record status

## Rules that keep tests reliable

- The editor always runs with `-nosys` here: the host's `/etc/iedit` is
  never read.  Language servers come from `tests/config`
  (`tests/fakelsp.py` answers with fixed data).
- Never race the editor.  For anything asynchronous (SHELL -TERMINAL
  output, `--remote`, a language server) make the job wait for a file
  the script creates (`shell touch go`), and `wait` only as a margin.
- After a failed command the command line keeps it (as XEDIT does):
  `keys esc` clears it before the next command.  After a list macro
  (PGREP, PROJECT) the cursor is in the file: `keys f12` first.
- Record a screen after each step a reader should see; keep screens
  small (`-r`/`-c`) so the .out file stays readable.
- Use `-a` only when colors are what is being tested; attribute maps
  make the .out file large.
