# IEDIT User's Guide

How to do things in IEDIT, task by task.  `HELP GUIDE` shows all of
it, and `HELP GUIDE` with a section's first words shows one section:
`HELP GUIDE FINDING`, `HELP GUIDE BLOCKS`, `HELP GUIDE MACROS`.  `HELP
TOPICS` lists the sections.

This guide explains; the reference says exactly.  `HELP` alone is the
reference -- every command, prefix command, target, SET option, QUERY
item and key, with its operands -- and `HELP name` shows one entry
(`HELP CHANGE`, `HELP SET CLIPBOARD`, `HELP PREFIX X`).  Each section
here ends with the entries to look up.

New to the XEDIT family of editors?  `HELP NEW` is a short first
tour; read it before this guide.  Coming from XEDIT?  IEDIT keeps
XEDIT's commands, abbreviations and initial settings; `HELP
COMPATIBILITY` says what IEDIT adds and where it differs on purpose.

## Starting and leaving

    iedit file ...            # edit one or more files
    iedit file:42:10          # open at line 42, column 10
    iedit +42:10 file         # the same, with +line[:col]
    iedit                     # choose a file, or start a new one
    iedit somedir             # choose one of the files below somedir
    iedit -pick src '*.go'    # choose from the .go files below src
    iedit -p myprofile file   # with another profile
    iedit -noprof file        # with none
    iedit --remote file:42    # in the editor already running (below)
    iedit -help               # the options, in brief

When started with no file named, the editor lists the files in the
current directory and below: type some of a file's letters to narrow
the list (`srlay` finds `src/lib/layout.go`, whose s, r, l, a and y
come in that order), and press Enter to edit it.  The first entry is a
new file with no name, kept only in memory until FILE or SAVE gives it
one.  An entry "(the directory above: ...)" lists the directory above
instead.  Esc leaves.

From other programs, `iedit --remote file:line:col` opens a file in the
IEDIT already running -- the one with that file's project (its git work
tree) open, else the most recently used.  If none is running, it starts
one, opening a new terminal window when the caller has no terminal of
its own (`$TERMINAL`, else the system's default terminal --
xdg-terminal-exec or x-terminal-emulator; `$IEDIT_TERMINAL` chooses one
for IEDIT alone).  Sublime Merge can use it as its editor, and git can
use it for commit messages with `--wait`, which returns once the file
is closed: `git config core.editor "iedit --remote --wait"`.  Under tmux
the editor's window comes to the front; in a terminal of its own,
switch to it.

To leave, `FILE` saves the file and goes on to the next one in the
ring; `QUIT` (F3) does the same without saving, and refuses if the
file has changes -- `QQUIT` discards them.  The editor ends with the
last file.  If the editor or the terminal dies, unsaved changes can be
recovered: see "The journal" under `HELP GUIDE SAVING`.

Reference: `HELP STARTING`, `HELP FILE`, `HELP QUIT`.

## The screen

From the top: the status line (the file, its size, the current line and
column, how many changes), the message lines, the file area with the
prefix area beside it, and the command line (`====>`) at the bottom.
The **current line** is the one marked in the middle of the file area;
most commands work from it.  The **column pointer** (`|` on the scale)
is where the column commands work.

The screen works like an IBM 3270 terminal.  You move about and type
freely; nothing reaches the editor until you press an **attention key**
-- Enter, a function key (F1 to F12), a PA key or Clear.  Then, in
order:

1. what you typed over the file's lines is applied to the file;
2. the prefix commands you typed run;
3. the function key's command, if it has one, runs;
4. the command line runs.

Everything one attention does is one step for UNDO.  So you can
change several lines, type a prefix command and a command, and press
Enter once.

The status line also shows where the cursor is (`line,column`), and
a `^` a little after it while insert mode is on.

Messages that do not fit the message lines come in a box over the
screen, as the help does.  Scroll it with the arrows and PgUp/PgDn;
`/` searches it, whatever the case (the line found is marked, `n` and
`N` go to the next and previous, and `/` with Enter alone searches
again); Esc closes it.  In the help, type `:` followed by a topic
(`:set key`) to jump to that help instead.

Reference: `HELP KEYS`, `HELP SET MSGLINE`, `HELP SET CURLINE`.

## Keys

| Key                       | Does                                          |
|---------------------------|-----------------------------------------------|
| Enter                     | in the text: the next line; else ENTER        |
| Alt-Enter                 | ENTER, from anywhere                          |
| F1-F12, Shift-F1-F12      | function keys 1-24 (XEDIT's PF1-PF24)         |
| Alt-1, Alt-2, Alt-3       | PA1, PA2, PA3 (PA1 also stops a macro)        |
| Ctrl-L                    | CLEAR: forget what was typed, redraw          |
| PgUp, PgDn                | BACKWARD, FORWARD                             |
| Tab, Shift-Tab            | next / previous field (F4: next tab stop)     |
| Alt-Tab, Ctrl-Tab         | type a tab character                          |
| Home, End                 | start / end of the line (scrolling to it)     |
| Insert                    | insert mode on and off (`^` on the status row) |
| Esc                       | clear the command line; in the file, RESET ALL |
| Delete, Backspace         | delete a character, or the one before         |
| Ctrl-E, Ctrl-K            | erase to the end of the line                  |
| Ctrl-Z, Ctrl-Y            | undo file typing, then UNDO / REDO            |
| Ctrl-C, Ctrl-X, Ctrl-V    | copy, cut, paste                              |
| Ctrl-]                    | to the matching bracket                       |
| Ctrl-Space, Alt-S         | complete the word; the call's parameters      |
| arrows                    | move where you can type; scroll at the edges  |

With `SET LINEJOIN ON`, Enter with insert mode on splits the line at
the cursor, Delete at the end of a line joins the next one, and
Backspace at its start joins it to the line above -- as in most other
editors.  Tab and Shift-Tab go field by field, as on a 3270; F4 goes
to the next `SET TABS` column, and Tab can too: see "Tabs and
indentation" below.

The default function keys: F1 HELP, F2 SOS LINEADD (add a line), F3
QUIT, F5 SCHANGE, F7 and F8 BACKWARD and FORWARD, F10 RGTLEFT, F12
CURSOR HOME (to the command line and back).  Any key can be rebound
(see "Your own keys").  `QUERY F5` says what F5 does, and `QUERY PF`
lists them all by XEDIT's names for them (PF keys: `SET PF3` is `SET
F3`).  `SHOWKEY` tells you what each key you press does, until you
press Space.

On the command line, `?` (F6) brings back the last command (again for
the one before), and `=` (F9) runs it again.  Tab after a command that
takes a file name -- IEDIT, GET, FILE, SAVE -- completes the name.

To give keys work of your own, see `HELP GUIDE YOUR OWN KEYS`.

Reference: `HELP KEYS`, `HELP SET F`, `HELP SHOWKEY`.

## Moving around

- **By lines:** `DOWN n` and `UP n` (or just `+n` and `-n`), `TOP`,
  `BOTTOM`, `:n` for line n.  PgDn and PgUp (FORWARD and BACKWARD) move
  a screenful.
- **To a line by name:** `POINT .name` names the current line; `.name`
  goes back to it.
- **Sideways:** `RIGHT n` and `LEFT n`, or move the cursor off the
  screen's edge.  `RGTLEFT` (F10) shows the other half of wide lines.
  Home and End go to the start and end of the line, scrolling if need
  be.
- **The cursor:** `CURSOR HOME` (F12) goes between the command line
  and the file.  `CURSOR FILE line col` puts it on a line and column.
- **Brackets:** with the cursor on a bracket, Ctrl-] (`CMATCH`) jumps
  to its partner and back.

Reference: `HELP TARGETS`, `HELP DOWN`, `HELP CURSOR`, `HELP SET POINT`.

## Finding

A **target** says where a command goes or how far it reaches.  Typed
alone on the command line, a target moves the current line there:

| Target            | Means                                          |
|-------------------|------------------------------------------------|
| `:12`             | line 12                                        |
| `5`, `+5`, `-5`   | 5 lines down, or up                            |
| `*`, `-*`         | the end, or the top, of the file               |
| `.name`           | the line named by POINT                        |
| `/abc/`           | the next line containing abc                   |
| `-/abc/`          | the line before, searching up                  |
| `~/abc/`          | the next line not containing abc               |
| `/a/ & /b/`       | a line containing both                         |
| `/a/ \| /b/`       | a line containing either                       |

Any character that is not a letter, digit, blank or `+ - : . *` can
stand where the slashes are: `LOCATE sxyzzys` finds `xyzzy`.
`SET CASE M I` makes searches ignore case; `SET ZONE` limits the
columns searched; `SET WRAP ON` lets a search wrap around past the
end.

**Regular expressions** go in backticks, after LOCATE (not typed
alone, as other targets may be): `` LOCATE `^int\s+main` ``, alone or
with others (`` LOCATE `^int ` & /main/ ``).  Other commands take one
as their target too (`` DELETE `^$` ``).  The syntax is egrep's, with
`\w \s \d \b`; there are no back references.

To **find a line by a few of its letters**, `FUZZY` lists
the lines with the letters you type, in the same order, best first:
typing `gtrd` finds a line with `git_read` in it.  Enter goes to the
one chosen.

`FIND`, `NFIND` and `FINDUP` search by the start of a line.  `COUNT
/abc/ *` counts how many times abc occurs from here to the end.  To see
only the lines that match, see `HELP GUIDE SHOWING PART`.

Reference: `HELP TARGETS`, `HELP LOCATE`, `HELP FUZZY`, `HELP SET CASE`.

## Typing and changing text

**On the screen.**  Type over the text; Insert switches to inserting
and back (`^` on the status row while it is on).  Inserting and
deleting move the rest of the line, even what is off the screen.
Enter in the text goes to the next line -- at its indentation, or on a
blank line at that of the line above (a step further in after an
opening bracket) -- keeping what you typed until an attention key is
pressed.  With `SET LINEJOIN ON` and insert mode on, Enter splits the
line at the cursor, and Delete and Backspace join lines at their ends.

**Adding lines.**  F2 adds a line after the cursor's.  `INPUT` alone
opens an input zone: type lines, Enter after each, Enter on an empty
one to stop.  `ADD n` adds n blank lines; the `A` and `I` prefix
commands too.

**Changing.**  `C/old/new/` changes the first `old` in the current
line; `C/old/new/ * *` every occurrence in every line to the end;
`C/old/new/ :100 *` up to line 100.  `SCHANGE` (F5) steps through the
matches of a CHANGE on the command line and changes those you choose.
With `SET ARBCHAR ON $`, `C/$=$/$:$/` turns `key=value` into
`key:value`.

**Columns.**  The column commands work at the column pointer:
`CLOCATE :20` moves it, `CINSERT text` inserts there, `CDELETE n`
deletes, `CREPLACE` and `COVERLAY` type over.  `CLOCATE /text/` goes
on to the next line that has it (`SET STREAM OFF`: in
the current line only).

**Lines.**  `SPLIT` and `JOIN` split a line at the cursor (or a column,
or a string) and join it to the next; `UPPERCAS` and `LOWERCAS` change
case; `SHIFT LEFT n` moves text sideways; `SORT` sorts lines; `DUPLICAT`
duplicates them; `DELETE n` deletes them.  `GET file` reads a file in
after the current line, `PUT n file` writes lines to one.

**Tabs and indentation.**  Three settings, each doing one thing:

- `SET TABSIN ON 8`: a tab character is 8 columns wide.  Tabs are kept
  as tabs; Ctrl-Tab types one.
- `SET TABS 1 10 20 30`: the columns `SOS TABF` and `SOS TABB` (and
  F4, TABKEY) go to in the text, as a typewriter's tab stops.
- `SET INDENT 4`: they go by indentation levels of 4 instead, and
  AUTOINDENT indents by 4.

Tab and Shift-Tab go field by field.  For them to go by the stops in
the text, as in other editors, put `SET KEY FILEAREA TAB COMMAND SOS
TABF` and `SET KEY FILEAREA S-TAB COMMAND SOS TABB` in the profile.
With insert mode on, `SOS TABF` pushes the text at the cursor to the
next stop and `SOS TABB` pulls it back; with it off they only move the
cursor.  In
a file indented with tabs, the space inserted uses tabs followed by
blanks -- with `SET TABSIN ON 8` and `SET INDENT 4`, indentation 12 is
a tab and four blanks -- and typing past the end of a line fills the
gap the same way.  `SET TABSIN OFF` makes it blanks for any file.

Reference: `HELP CHANGE`, `HELP SCHANGE`, `HELP INPUT`, `HELP SPLIT`,
`HELP SET ARBCHAR`, `HELP SET AUTOINDENT`, `HELP SET TABS`, `HELP SET
INDENT`, `HELP SET LINEJOIN`.

## Undoing

`UNDO` takes back the last attention's changes, typing and commands
alike; `UNDO n` or `UNDO *` more.  `REDO` puts back what
UNDO took, until you change the file some other way.  Ctrl-Z first
takes back typing in the file area not yet entered, then runs UNDO;
Ctrl-Y is REDO.  They act on the file only: earlier commands come back
on the command line with `?`.

`RECOVER` puts back the last lines deleted -- by DELETE, the D prefix
command, JOIN and others -- before the current line, in any file.

Reference: `HELP UNDO`, `HELP REDO`, `HELP RECOVER`.

## Prefix commands

Type a prefix command over the `=====` beside a line, and press Enter.
A number before or after repeats it.

| Prefix          | Does                                              |
|-----------------|---------------------------------------------------|
| `a`, `i`        | add a line after; `a5` five                       |
| `d`, `dd`       | delete the line; `dd` on two lines: all between   |
| `"`, `""`       | duplicate the line, or a block                    |
| `c`/`cc`, `m`/`mm` | copy or move, with `f` (after) or `p` (before) |
|                 | on the line to go to                              |
| `<`, `>`        | shift left or right; `<<`, `>>` a block           |
| `x`, `xx`       | hide the line, or a block (a shadow line shows)   |
| `s`             | on a shadow line: show the lines again            |
| `/`             | make this the current line                        |
| `.name`         | name the line, for `.name` targets                |
| `scale`, `tabl` | put the scale or tab line there                   |

`d`, `c`, `m` and `x` also take `+n`, `-n`, `*` and `-*`: `d*` deletes
to the end.  A block waiting for its other end stays in the prefix
area, and the arrow shows `P ===>` meanwhile; blank it out (or run
`RESET`) to cancel.  After most prefix commands the cursor stays on the
lines they worked on.  A macro can be a prefix command too: `HELP
MACROS`.

Reference: `HELP PREFIX COMMANDS`, `HELP PREFIX name`.

## Blocks and the clipboard

A **block** is a marked piece of text: whole lines, a
stream of text from one place to another, or a box of columns.

- `MARK LINE`, `MARK STREAM` or `MARK BOX` at one end, then again at
  the other -- or drag with the mouse (hold Ctrl or Alt for a box).
- Or give a target: `MARK LINE 5` marks five lines from the current
  one, `:1 MARK LINE *` the whole file, `MARK STREAM /;/` up to the
  next semicolon (`HELP MARK`).
- `COPY BLOCK :20` and `MOVE BLOCK :20` copy or move it after line 20
  (any target); `DELETE BLOCK`, `UPPERCAS BLOCK`, `SHIFT LEFT n BLOCK`,
  `FILLBOX c` and `OVERLAYBOX` work on it; `RESET BLOCK` unmarks it.
  COPY BLOCK can copy into another file; a move stays in its own file
  (a view of it in another screen too), as a prefix `M` does.

The **clipboard**: Ctrl-C (`CLIPBOARD COPY`) copies the block and
unmarks it, Ctrl-X cuts it, Ctrl-V pastes.  The editor uses your
system's clipboard -- through wl-copy, xclip, xsel, pbcopy or tmux,
whichever is installed -- so what you copy can be pasted elsewhere and
vice versa.  When none is available (such as over SSH), copying uses
the terminal's clipboard via OSC 52 if supported, and pasting uses the
editor's own buffer.  A box copied and pasted stays a box; other text
ending with a newline goes in as lines.  `QUERY CLIPBOARD` says which
clipboard is used, and `SET CLIPBOARD` chooses.  The terminal's own
paste (Shift-Insert, or the mouse) goes in at the cursor -- unless
files are dragged into the terminal, which opens them (or asks whether
to open or paste when the cursor is on a file line).  Dropping files
may not work in every terminal: it needs a terminal emulator that
supports drag and drop.

The **mouse**: a left click puts the cursor there, the wheel scrolls, a
drag marks a block.  `SET MOUSE OFF` gives the mouse back to the
terminal, for its own selecting.  `SET MOUSE` (or `SET KEY`) also lets
you bind mouse buttons and the wheel: `SET MOUSE MIDDLE COMMAND
CLIPBOARD PASTE`, `SET MOUSE C-LEFT COMMAND LSP DEFINITION`.

Reference: `HELP MARK`, `HELP CLIPBOARD`, `HELP SET CLIPBOARD`,
`HELP SET MOUSE`.

## Showing part of a file

- `ALL /abc/` shows only the lines with abc; the others are hidden
  behind shadow lines ("12 line(s) not displayed").  `ALL` alone shows
  everything again.  While they are hidden, commands see only the lines
  shown (`SET SCOPE ALL` lets them see all).
- The `x` prefix command hides lines by hand, `s` shows them.
- `FOLD` hides the lines inside the bracketed block opened
  on the cursor's line, and `FOLD` again shows them; `FOLD ALL` folds
  every outermost block.  With `SET GUTTER ON` a mark beside each line
  that opens a block shows whether it is folded.
- `RANGE :100 :200` limits every command to those lines.
- `SET VERIFY` chooses which columns are shown, even some in
  hexadecimal; `HEXTYPE` shows lines in hexadecimal.

Reference: `HELP ALL`, `HELP FOLD`, `HELP SET SCOPE`, `HELP SET RANGE`,
`HELP SET VERIFY`.

## Several files and the ring

All the files being edited are in a **ring**.  `IEDIT file` adds one
and shows it; `IEDIT` alone goes on to the next.  `XEDIT` is another
name for `IEDIT`, so `X file` works too.  QUIT and FILE go on
to the next file too.

- `IEDIT (PICK` chooses the file from a list of those below
  the current directory, narrowed as you type its letters.  Patterns
  narrow it first: `IEDIT *.c *.h (PICK`, `IEDIT src/** !*.o (PICK`.
  In a git repository the list is git's, so what `.gitignore` names is
  left out.
- `IEDIT name (MEMORY` makes a file that exists only in memory, until
  saved under a name.
- `SCREEN 2` splits the screen in two, one above the other, each with
  its own file or its own view of the same file; `SCREEN 2 V` splits
  side by side; `SCREEN 1` returns to a single screen.

File names may be quoted or have blanks escaped with `\`, and `~` is
your home directory.

Reference: `HELP IEDIT`, `HELP SET SCREEN`.

## Saving

`SAVE` writes the file and stays; `FILE` writes it and leaves it.
`SAVE name` and `FILE name` write a copy under another name -- except
for a file kept only in memory, which then becomes that file on disk.
`SET FNAME`, `SET FTYPE` and `SET FMODE` give the file itself a new
name, extension or directory, for the next SAVE or FILE.  `QUIT`
refuses a file with changes not saved, even one only in memory;
`QQUIT` discards them.

- A file is written in full, then renamed into place, so a crash or a
  full disk never leaves it half written.  Its permissions are kept.
- If something else changed the file since it was read, the editor
  warns immediately, and SAVE refuses once; `SSAVE` and `FFILE` save
  anyway (`SET TIMECHECK`).
- `SET BACKUP ON` keeps the file as first read, as `name.bak`.
- `SET READONLY ON` keeps a file from being changed (the ID line says
  R/O): anything that would change it is refused.  `iedit -readonly` and
  `IEDIT name (READONLY` open files that way; `RELOAD` reads a changed
  file again.
- Files are UTF-8 (or Latin-1), with tabs and trailing blanks kept, and
  unchanged lines written back exactly as read (`SET TRAILING` to drop
  trailing blanks).  A file with CR LF line ends (Windows) keeps them;
  `SET BFSLINE` changes them.

**The journal.**  Every change is also written to a journal after each
attention, so if the editor is killed or the terminal is lost, changes
can be recovered.  When you next edit the file, a message says a
journal is there: `JOURNAL RECOVER` puts the changes back, `JOURNAL
DISCARD` forgets them.  `JOURNAL LIST` shows every journal, and
`JOURNAL CLEAN` deletes old ones left behind.  If the editor crashes,
it saves what it can and says where.

Reference: `HELP SAVE`, `HELP JOURNAL`, `HELP SET TIMECHECK`,
`HELP SET BACKUP`, `HELP SET TRAILING`, `HELP SET BFSLINE`, `HELP SET
FNAME`.

## The layout and colors

- `SET MSGLINE ON 2 7 OVERLAY` puts the message lines at row 2, up to
  7 of them, over the file rather than taking rows of their own.
- `SET CMDLINE TOP` puts the command line at the top; `SET CURLINE ON
  5` puts the current line on row 5; `SET SCALE OFF` hides the scale;
  `SET PREFIX OFF` hides the prefix area; `SET NUMBER ON` shows line
  numbers in it.
- `SET GUTTER ON` adds two columns beside the text: git's
  marks and fold marks (and a third for a language server's marks).
- `SET TEXTWRAP ON` shows long lines over several rows.
- `SET COLOR FILEAREA GREEN` colors an area: color names, 256-color
  numbers and `RGB:rrggbb` all work.  `SET CURSOR INSERT BAR` sets the
  cursor's shape in insert mode.
- The terminal's title bar shows the file being edited (`iedit -
  name` to begin with).  `SET TITLE ON %n%a` shows the name and a `*`
  while it has changes not saved (`%p` is its full path); `SET TITLE
  OFF` leaves the terminal's own title.

Reference: `HELP SET OPTIONS`, `HELP SET COLOR`, `HELP SET MSGLINE`.

## Your own keys

- `SET F5 command` makes F5 run a command (with `BEFORE`, `AFTER`,
  `ONLY`, or `IGNORE`; `SET PF5` is the same).
- `SET KEY C-P COMMAND FUZZY` makes any key run a command -- the
  cursor keys and F keys with Ctrl, Alt or Shift too (`SET KEY C-HOME
  COMMAND TOP`); one given nothing acts as the key without them.  It
  takes the same `BEFORE`, `AFTER`, `ONLY` and `IGNORE`, but without
  one it is `ONLY`: what you have typed on the command line stays.
  `SET KEY A-HOME COMMAND CURSOR HOME` puts F12's jump between the
  command line and the text on Alt-Home.
- Keys -- function and PA keys, ENTER, and those SET KEY and KEYDEF
  give -- are the file's: set in one file, they change only it.  The
  profile runs for each file, so set them there for every file.
- Several commands on one key: `SET KEYDEF C-A ; TOP; LOCATE /TODO/`
  runs them in turn, split at the `;`.  Or give the key the commands
  with LINEND OFF and press it with LINEND ON: they are split at the
  LINEND character then.
- Anything more -- tests, loops -- is a macro: `SET KEY C-A COMMAND
  MACRO MYMACRO`, or just its name.
- **Chords**: `SET KEY A-S,A-1 COMMAND TOP` binds a two-key chord,
  `SET KEY A-L,A-H,A-X COMMAND HEX ON` a three-key one.  Press A-S:
  the status row at the bottom shows `Chord A-S-` and waits; A-1 then
  runs it, Esc forgets it.  Keys that start chords do nothing alone.
- **Contexts**: a word before the key's name binds it in one part of
  the screen only -- `SET KEY CMDLINE A-UP COMMAND ?` on the command
  line, `SET KEY FILEAREA A-UP CURSORUP` in the text; PREFIX, RESERVED,
  SHADOW, GUTTER, IDLINE and STATUS too (for a mouse button, where the
  pointer is: `SET KEY RESERVED MOUSE1 COMMAND MYBAR` makes a reserved
  line a button bar).  Elsewhere the key keeps its global binding.
- `SET KEY TAB AREANEXT` and the like change what a key does on the
  screen; `SET KEY FILEAREA TAB COMMAND SOS TABF` makes Tab in the
  text go to the next tab stop.  `SET KEY name` alone restores a key's
  default.  `QUERY KEY *` lists every key given a function or command;
  `SHOWKEY` names a key as SET KEY expects it.  Mouse buttons
  (`MOUSE1`..`MOUSE5`, `WHEELUP`...) can be set here or with `SET
  MOUSE`.

Put these in your profile to keep them: `HELP GUIDE PROFILE`.

Reference: `HELP SET KEY`, `HELP SET KEYDEF`, `HELP SET F`,
`HELP SET LINEND`.

## The profile and configuration

The **profile** runs when a file is first shown: put your settings in
`~/.config/iedit/profile.iedit`, one command per line.  Lines may be
written as a REXX profile writes them (`'SET CASE M I'`), so a PROFILE
XEDIT's lines can be copied in; a profile that starts with `/*` or `#!`
is a macro (and, like every macro, must be named `.iedit` or `.xedit`),
and can test things (the file's type, say) before setting them.  The
editor comes with `profile.sample`, which sets everything to its
default -- a list of what can be set.

A profile may be in sections.  `[startup]` runs once, when the editor
starts: the settings every file shares (MOUSE, CLIPBOARD, SYNCOLOR ...)
go there, so changing one later is not undone by the next file opened.
`[file *.c *.h]` and `[syntax PYTHON]` hold settings for those files
only, and `[all]` (like anything before the first section) is for
every file.  `[dir ~/work/proj]` holds settings for when the editor's
current directory is that one, or below it.  A profile without
sections runs whole for each file.  A line `INHERIT` runs the next
profile down the search list at that point -- a project's profile can
start with it and then set only what the project wants differently.

Some settings apply per view (each screen of a file may differ), some
per file, and some globally: each entry in `HELP SET OPTIONS` says
which.  View and file settings in the profile initialize each file;
global ones are best placed in `[startup]`.

The editor looks for its profile, macros, grammars and language server
settings in turn in: `.iedit` in the current directory, `.iedit` in the
project (the nearest directory above with one), `~/.config/iedit`, and
the editor's own.  So a project can have settings of its own.  A
project's `.iedit` can run programs, so the editor asks before using
one.  `SET MACROPATH .:*` (in a `[dir]` section, say) looks for macros
in the current directory too.

Reference: `HELP CONFIGURATION`, `HELP STARTING`, `HELP SET MACROPATH`.

## Syntax coloring

Files are colored by their language, chosen by the file's
name, its extension or its `#!` line; the editor comes with grammars
for C, C#, CSS, Go, HTML, Icon, Java, JavaScript, JSON, Lua, Markdown,
Perl, Python, REXX, Ruby, Rust, the shell, SNOBOL, SQL, TOML,
TypeScript, XML, YAML, three assemblers (NASM, GNU as and IBM's
HLASM) and others.

- `SET SYNTAX OFF` turns it off; `SET SYNTAX name` chooses one; `QUERY
  SYNTAX *` lists them.
- `SET SYNCOLOR KEYWORD WHITE HIGH` colors a class of words: KEYWORD,
  TYPE, BUILTIN, COMMENT, STRING, NUMBER, PREPROC, LABEL, FUNCTION,
  CALL.
- A grammar is a file you can write or change: `HELP GRAMMARS` is the
  short introduction, `HELP GRAMMAR-REFERENCE` the full reference.
  `QUERY SYNRULE` says which of its rules colored the place the
  cursor is on, and why -- put it on a key to find what is wrong.
- For a language the editor has no grammar for, `iedit-synconv`
  converts Sublime Text or TextMate (VS Code) grammars: `iedit-synconv
  -o ~/.config/iedit/syntax/foo.syn foo.tmLanguage.json`.

Reference: `HELP SET SYNTAX`, `HELP SET SYNCOLOR`, `HELP GRAMMARS`.

## Macros

A macro is a program that runs editor commands -- to do a job the
built-in commands do not.  It is a file `NAME.iedit` (or `NAME.xedit`)
in `~/.config/iedit/macros`, and any command that is not built in runs
the macro of that name.

**In REXX**, as on CMS (if the editor's REXX support was built):

    /* MYTOP: to the top, then the next TODO */
    'TOP'
    'LOCATE /TODO/'
    if rc <> 0 then 'MSG No TODO'

**In any other language**, the file is a program with a `#!` line,
marked executable.  It writes requests on its output and reads the
answers.  In Python, with the module the editor comes with:

    #!/usr/bin/env python3
    import iedit
    v = iedit.extract("/line/size/")
    iedit.msg("line %s of %s" % (v["line"][0], v["size"][0]))

A macro's changes are one step for UNDO, and PA1 (Alt-1) stops it.  The
editor comes with WHERE, CENTER and RUN.  `RUN make` streams a command's
output in color into an in-memory file while you keep editing; pressing
Alt-X on an error's `file:line` opens that location.  (`!make` does the
same without Alt-X: it is `SHELL -TERMINAL make`.)  Run again from that
output file, a command's output goes on after what is there.  These
macros help with a project:

- `PROJECT` lists the project's files (its git repository's), with
  their git status, date and size; in the list, `PROJECT` again (or
  Alt-X) edits the file the cursor is on, and Alt-R refreshes the list.
  `PROJECT *.go` lists only matching files.
- `PGREP [-flags] text` (project grep) lists matching lines across the
  project with matches highlighted.  Open files are searched with their
  unsaved changes.  In the list, `PGREP` again (or Alt-X) jumps to the
  line under the cursor.  Flags follow grep: `-i` ignore case, `-E`
  regular expression, `-w` whole words, `-C 2` two lines of context
  (`PGREP -iw -C 2 count`); other flags pass through to git grep.
- `PCHANGE /old/new/` lists planned replacements the same way; in the
  list, Alt-C changes the line under the cursor and moves to the next
  (Down skips one), and `PCHANGE ALL` changes the rest.
  `PRCHANGE /(\w+)_old/\1_new/` uses a regular expression, where `\1` in
  new is what its first group matched.  Changed files remain unsaved
  in the ring.

The lists are read-only, with their keys shown on the bottom line.

Bind each to a key, and the same key both opens the list and picks from
it: `SET KEY C-P COMMAND PROJECT`, `SET KEY C-F COMMAND PGREP`.

Reference: `HELP MACROS`, `HELP REXX`, `HELP MACRO`.

## Language servers

A language server is a program that knows a language: it
finds mistakes as you type, and can complete words, go to definitions,
rename and reformat.  The editor comes set up for clangd (C and C++)
and pylsp (Python); others can be added.  Because it runs external
programs, `SET LSP ON` is OFF by default.

- Mistakes show as E, W, I or H beside the line (in the gutter with
  `SET GUTTER ON`, else between the prefix area and the text), and the
  text underlined; `LSP NEXT` goes to the next.
- Ctrl-Space completes the word; Alt-S shows the parameters of the call
  the cursor is in.
- `LSP HOVER` says what the name at the cursor is; `LSP DEFINITION`
  goes to where it is defined, `LSP REFERENCES` lists where it is used.
- `LSP FIX` offers the server's fixes; `LSP RENAME new` renames
  everywhere; `LSP FORMAT` lays out the file.

Reference: `HELP LSP`, `HELP SET LSP`.

## Git

In a git repository, `SET IGIT ON` marks the lines that
differ from git's copy -- added, changed, and where lines were deleted.
A commit or `git add` elsewhere updates the marks at once.

- The status row shows the branch (`main  I E D I T  1 File`).
- `IGIT` shows the branch and how much differs.
- `IGIT NEXT` and `IGIT PREV` go from change to change; `IGIT DIFF` shows
  one; `IGIT REVERT` puts it back as git has it.
- `IGIT BLAME ON` shows who last changed the line the cursor is on (the
  current line's, from the command line).

Reference: `HELP GIT`, `HELP SET IGIT`.

## Spelling

`SET SPELL ON` marks words spelled wrongly, checked by the
system's `aspell` (or `hunspell`) with its own dictionaries; `SET SPELL
ON en_GB` picks the language.  In a program only its comments and
strings are checked; in Markdown, HTML and plain text, the text itself.
`SET SPELL ALL` checks every word.

- `SPELL` shows what the word at the cursor (or the next one spelled
  wrongly) could be, in a pick list; Enter puts it in place.  On a
  function key, it goes from word to word: `SET F9 SPELL`.
- `SPELL NEXT` and `SPELL PREV` go from word to word; `SPELL ADD` puts
  one in your dictionary, `SPELL IGNORE` lets it be for this session.
- Which parts of a file are checked: the grammar's `spell` line, or
  `SET SPELLCLASS GO COMMENT` (only Go's comments, say).

Reference: `HELP SPELL`, `HELP SET SPELL`, `HELP SET SPELLCLASS`.

## For XEDIT users

Most things work as in XEDIT, with XEDIT's minimum abbreviations and
initial settings, so a PROFILE XEDIT runs.  `HELP COMPATIBILITY` is the
one place that lists what IEDIT adds, what goes further than XEDIT, what
differs on purpose (keys, the screen, files) and what is not done.
