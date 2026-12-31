"""iedit -- write IEDIT macros in Python.

A macro is an executable file NAME.iedit in the macro path (see the
README), for example:

    #!/usr/bin/env python3
    import iedit
    v = iedit.extract("/size/line/")
    iedit.msg("line %s of %s" % (v["line"][0], v["size"][0]))

The editor puts the macro path on PYTHONPATH, so "import iedit" finds this
module.  The macro talks to the editor over its standard input and output,
so print() is sent to standard error instead (shown only if the macro
fails); use msg() to show a message.

    cmd(command)       run an editor command; return the editor's reply
                       as a dict: {"rc": 0, "msgs": [...]}, with "vars"
                       for EXTRACT (cmd("extract/curline/")["vars"])
                       and "key", "line" for READ; iedit.rc and
                       iedit.msgs are its return code and messages
    extract(items)     EXTRACT: "/curline/size/" -> {"curline": [...],
                       "size": ["40"]}, one list of values per item
                       (item.1, item.2, ...); None if an item is invalid
    msg(text)          queue a message (shown when the macro READs or ends)
    read()             show the screen (with the messages queued) and
                       return the command line the user types; the key
                       that ended it (ENTER, PF3, CLEAR ...) is in
                       iedit.read_key
    exit(rc=0)         end the macro with return code rc
    args               the macro's argument string (sys.argv has the words)

Return codes: 0 done, 1 Top or End of File reached, 2 not found, 3 other
error, 5 invalid or missing operand, -3 unknown command, -1 unknown
request.

Author: Cheyenne Wills (AI assisted by Claude)
"""

import json
import os
import sys

# the protocol runs over the editor's pipes, moved off stdin and stdout
# (os.dup's copies are not inherited: a program the macro runs does not
# hold them); stdin is then /dev/null, and anything printed goes to stderr
_in_fd, _out_fd = os.dup(0), os.dup(1)
_nul = os.open(os.devnull, os.O_RDONLY)
os.dup2(_nul, 0)
os.close(_nul)
os.dup2(2, 1)
_in = open(_in_fd, "r", encoding="utf-8",
           errors="surrogateescape", newline="\n")
_out = open(_out_fd, "w", encoding="utf-8",
            errors="surrogateescape", newline="\n")
sys.stdout = sys.stderr

args = os.environ.get("IEDIT_ARGS", "")
msgs = []          # the messages the last command gave
read_key = None    # the key that ended the last read()
read_queue = []   # what the last read() stacked, as XEDIT's READ would
rc = 0             # the return code of the last request


class EditorGone(Exception):
    """The editor closed the pipe (the macro was stopped)."""


# (the editor's lines carry JSON: each request and reply one object --
# PROTOCOL JSON, sent first; bytes that are not UTF-8 go as \udcXX, as
# surrogateescape has them)
def _send(req):
    _out.write(json.dumps(req) + "\n")
    _out.flush()


def _reply():
    """Read the editor's reply: a dict, with "rc"."""
    global rc
    line = _in.readline()
    if not line:
        raise EditorGone("the editor closed the pipe")
    r = json.loads(line)
    rc = r.get("rc", -1)
    return r


_out.write("PROTOCOL JSON\n")
_out.flush()
if _reply().get("rc") != 0:
    # (an editor that does not take it: nothing else would work)
    raise EditorGone("the editor did not take PROTOCOL JSON")


def cmd(command):
    """Run an editor command; return the editor's reply, a dict: "rc",
    and as they apply "msgs", "vars" (EXTRACT however written:
    cmd("extract/curline/")["vars"]["curline"]), "key", "line" and
    "queue" (READ)."""
    global msgs
    _send({"cmd": command})
    r = _reply()
    msgs = r.get("msgs", [])
    return r


def extract(items):
    """EXTRACT /item/item/...: a dict of item -> list of values."""
    global msgs
    _send({"extract": items})
    r = _reply()
    msgs = r.get("msgs", [])
    if rc != 0:
        return None
    return r.get("vars", {})


def msg(text):
    """Show text as a message."""
    _send({"msg": text})
    _reply()


def read(options=""):
    """Show the screen and return the command line the user types.  The
    key pressed is then in read_key, and what READ stacks -- as XEDIT's
    READ with options (ALL, NOCHANGE, NUMBER, TAG ...) has it -- in
    read_queue, a list of lines."""
    global read_key, read_queue
    _send({"read": options})
    r = _reply()
    read_key = r.get("key")
    read_queue = r.get("queue", [])
    return r.get("line", "")


def exit(code=0):
    """End the macro with return code code."""
    _send({"exit": code})
    sys.exit(code)
