# The REXX host for IEDIT

IEDIT runs a macro as a child process that talks to it over a pipe (see
"Macros" in the top-level README and `macro.go`).  `iedit-rexx` is that
child for macros written in REXX: it runs the macro in a REXX
interpreter through the SAA API, which both ooRexx and Regina provide,
and turns what the macro does into the editor's requests.  It speaks
the protocol's JSON form (`PROTOCOL JSON`, then one JSON object a line
each way: `macrojson.go`), so any text goes through as it is:

| In the macro                                   | To the editor          |
|------------------------------------------------|------------------------|
| a command for the XEDIT (or IEDIT) environment | `{"cmd":...}`, its RC  |
| `'EXTRACT /item/...'`, `'READ [TAG]'` (however written: `'extract/curline/'`, `'COMMAND EXTRACT ...'`) | as a command: the editor does them, and its reply sets the stems or queues the lines |
| SAY, trace output, error messages              | `{"msg":...}`          |
| PULL with the queue empty                      | `{"read":""}`          |
| the end of the macro                           | `{"exit":rc}`          |

The editor's pipes are moved aside before the macro starts: the macro,
and anything it runs, gets `/dev/null` as standard input and standard
error as standard output, so nothing can disturb the requests.

## Building

    make                  # for the interpreter installed
    make REXX=oorexx      # iedit-rexx-oorexx: ooRexx (rexx.h, -lrexx -lrexxapi)
    make REXX=regina      # iedit-rexx-regina: Regina (rexxsaa.h, -lregina)

ooRexx and Regina cannot be installed together, so a plain `make`
builds for the one there: ooRexx if the compiler finds its `rexx.h`,
else Regina.
The Regina build takes its flags from `regina-config` when there is one.
Override `OOREXX_CFLAGS`, `OOREXX_LIBS`, `REGINA_CFLAGS` or `REGINA_LIBS`
for an interpreter installed somewhere unusual.  The editor looks for
`rexx/iedit-rexx-NAME` beside itself, else in `$(PREFIX)/libexec/iedit`,
where the top-level `make install` puts the hosts that have been built.

In an unpacked release tarball this source is in `src/rexx`, and

    make -C /opt/iedit/src/rexx install

puts the host in that tree's `libexec/iedit`, where its `bin/iedit`
looks.  Elsewhere, `make install LIBEXECDIR=dir`.

## Choosing the interpreter

`SET REXX OOREXX|REGINA|AUTO|OFF|path` in the editor, or the first word
of a file `rexx` in the configuration directory (`~/.config/iedit/rexx`).
AUTO, the default, takes ooRexx's host if it is built, else Regina's.  A
path names some other host program that speaks the same protocol.

## Status

Tested with ooRexx 5.3 and Regina 3.9.6.

Regina 3.9.6 sets RC to 1 or 2 for any command that fails, instead of
the return code the host gives.  The Regina host tests for this when it
starts.  Under such a Regina, every command reports success, so RC is
the editor's own return code; but a failing command then raises no
ERROR or FAILURE condition (SIGNAL ON ERROR does not trap it).
