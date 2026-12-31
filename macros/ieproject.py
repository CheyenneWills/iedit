"""ieproject -- what the PROJECT and PGREP macros share: finding the
project, listing its files, filling a file kept in memory, and opening a
file the user points at.

A project is the git repository the current file is in, else the
nearest directory above it with a .iedit directory (not above the home
directory), else the file's own directory.  What PROJECT and PGREP
list is relative to it; the root of the last list made is noted for each
editor (in $XDG_STATE_HOME/iedit/macros), so that pointing at a line of
it later finds the file.

Author: Cheyenne Wills (AI assisted by Claude)
"""

import json
import os
import re
import subprocess
import tempfile
import time

import iedit


def current_dir():
    """The directory of the file being edited (the current one, for a
    file kept only in memory)."""
    v = iedit.extract("/fmode/")
    d = v["fmode"][0] if v else "./"
    d = os.path.abspath(os.path.expanduser(d))
    return d if os.path.isdir(d) else os.getcwd()


def git(root, *args, text=True):
    """git -C root args: its output, or None if it fails."""
    try:
        # (names git gives that are not UTF-8 do not stop it)
        r = subprocess.run(["git", "-C", root] + list(args), stdin=subprocess.DEVNULL,
                           capture_output=True, text=text,
                           **({"encoding": "utf-8", "errors": "surrogateescape"} if text else {}))
    except OSError:
        return None
    return r.stdout if r.returncode == 0 else None


_roots = {}     # (project_root's answers, by directory: for this run)


def project_root(start=None):
    """The project the current file (or directory start) is in."""
    d = start or current_dir()
    if d not in _roots:
        _roots[d] = _project_root(d)
    return _roots[d]


def _project_root(d):
    top = git(d, "rev-parse", "--show-toplevel")
    if top:
        return top.strip()
    home = os.path.expanduser("~")
    p = d
    while True:
        if os.path.isdir(os.path.join(p, ".iedit")):
            return p
        up = os.path.dirname(p)
        if up == p or p == home:
            break
        p = up
    return d


def is_git(root):
    return git(root, "rev-parse", "--git-dir") is not None


def project_files(root, limit=50000):
    """The project's files, relative to root, sorted: git's (what
    .gitignore names left out), else those below root, hidden
    directories left out."""
    if is_git(root):
        out = git(root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
        if out is not None:
            files = sorted(set(f for f in out.split("\0") if f))
            return [f for f in files if os.path.isfile(os.path.join(root, f))][:limit]
    files = []
    for d, dirs, names in os.walk(root):
        dirs[:] = sorted(x for x in dirs if not x.startswith(".") and x != "__pycache__")
        for n in names:
            files.append(os.path.relpath(os.path.join(d, n), root))
            if len(files) >= limit:
                return sorted(files)
    return sorted(files)


def git_status(root):
    """path -> git's two-letter status (M, A, ??) for changed files."""
    out = git(root, "status", "--porcelain", "-z")
    st = {}
    if out:
        parts = out.split("\0")
        i = 0
        while i < len(parts):
            p = parts[i]
            if len(p) > 3:
                st[p[3:]] = p[:2].strip() or "M"
                if p[0] in "RC":    # (renamed: the old name follows)
                    i += 1
            i += 1
    return st


# The root each editor's lists were made for.

def _state_file():
    d = os.environ.get("XDG_STATE_HOME") or os.path.expanduser("~/.local/state")
    d = os.path.join(d, "iedit", "macros")
    os.makedirs(d, mode=0o700, exist_ok=True)
    return os.path.join(d, "project-%d.json" % os.getppid())


def remember(kind, root, args=None):
    """Note that list kind (project, pgrep) was made for root (and with
    args, for its REFRESH)."""
    p = _state_file()
    try:
        with open(p) as f:
            s = json.load(f)
    except (OSError, ValueError):
        s = {}
    s[kind] = root
    if args is not None:
        s[kind + " args"] = args
    with open(p, "w") as f:
        json.dump(s, f)
    # (those of editors long gone)
    d = os.path.dirname(p)
    for n in os.listdir(d):
        if not re.fullmatch(r"project-\d+\.json", n):
            continue  # (not one of these: left alone)
        q = os.path.join(d, n)
        try:
            if time.time() - os.path.getmtime(q) > 30 * 86400:
                os.remove(q)
        except OSError:
            pass


def recall(kind, what=""):
    """The root list kind was made for (what "args": its arguments), or
    None."""
    try:
        with open(_state_file()) as f:
            return json.load(f).get(kind + (" " + what if what else ""))
    except (OSError, ValueError):
        return None


def keys_line(text):
    """Show text -- the list's keys -- on a reserved line at the bottom
    of the list's screen."""
    iedit.cmd("set reserved -3 " + text)  # (above the command line)


# Files kept in memory.

def quoted(name):
    """A file name as a command takes it: in quotes (\\ and " escaped)."""
    return '"' + name.replace("\\", "\\\\").replace('"', '\\"') + '"'


def show(name, lines):
    """Fill the file kept in memory called name with lines (emptied
    first if it is there already), and make it the one shown -- read-only,
    as a list to choose from."""
    if iedit.cmd("iedit " + quoted(name) + " (memory")["rc"] != 0:
        iedit.msg("cannot make the file " + name)
        iedit.exit(3)
    v = iedit.extract("/size/msgmode/scope/")
    iedit.cmd("set msgmode off")
    iedit.cmd("set readonly off")
    if int(v["size"][0]) > 0:
        # (every line, those an ALL left out too)
        iedit.cmd("set scope all")
        iedit.cmd("top")
        iedit.cmd("delete *")
        iedit.cmd("set scope " + v["scope"][0])
    if lines:
        fd, path = tempfile.mkstemp(prefix="iedit-project-")
        try:
            with os.fdopen(fd, "w", encoding="utf-8", errors="surrogateescape") as f:
                f.write("\n".join(lines) + "\n")
            iedit.cmd("get " + quoted(path))
        finally:
            os.remove(path)
    if lines:
        iedit.cmd(":1")
    iedit.cmd("set alt 0 0")    # (a list made, not changes to lose: QUIT asks nothing)
    iedit.cmd("set readonly on")
    iedit.cmd("set msgmode " + v["msgmode"][0])


def in_list(name):
    """Is the current file the one kept in memory called name (not a
    file on disk called that)?"""
    v = iedit.extract("/fname/fmode/memory/")
    return (v is not None and v["fname"][0] == name and v["fmode"][0] in ("./", "")
            and v["memory"][0] == "ON")


def pointed_line():
    """The text of the line the user points at: where the cursor was in
    the file, else the current line (which it becomes)."""
    v = iedit.extract("/cursor/line/")
    n = int(v["cursor"][2])
    if n < 1:
        n = int(v["line"][0])
    if n < 1:
        return None
    iedit.cmd(":%d" % n)
    c = iedit.extract("/curline/")
    return c["curline"][2] if c else None


def open_files(root):
    """The files below root being edited: (the name the ring gives,
    path relative to root) for each."""
    v = iedit.extract("/ring/")
    ring = re.compile(r"^(.*) Size=\d+ Line=-?\d+ Col=\d+ Alt=\d+$")
    out = []
    for r in (v["ring"] if v else []):
        m = ring.match(r)
        if not m:
            continue
        path = os.path.abspath(os.path.expanduser(m.group(1)))
        rel = os.path.relpath(path, root)
        if not outside(rel) and os.path.isfile(path):
            out.append((m.group(1), rel))
    return out


def search_open(name, text, ignore=False, regex=False):
    """The lines of the file being edited called name (as the ring names
    it) that have text, as they are being edited: (line, column, text)
    for each.  The editor finds them (EXTRACT ,SEARCH target,), with
    CASE as ignore says, ARBCHAR off and the whole line as the zone --
    put back after."""
    if regex:
        if "`" in text:
            return []
        target = "`" + text + "`"
    else:
        d = next((c for c in "/!|,;:#%~^" if c not in text), None)
        if d is None:
            return []
        target = d + text + d
    iedit.cmd("iedit " + quoted(name))
    keep = iedit.extract("/case/arbchar/zone/msgmode/regex/")
    iedit.cmd("set msgmode off")
    if regex:
        iedit.cmd("set regex on `")
    iedit.cmd("set case mixed " + ("ignore" if ignore else "respect"))
    iedit.cmd("set arbchar off")
    iedit.cmd("set zone 1 *")
    v = iedit.extract("\x01search " + target + "\x01")
    if keep:
        iedit.cmd("set case " + " ".join(keep["case"]))
        iedit.cmd("set arbchar " + " ".join(keep["arbchar"]))
        iedit.cmd("set zone " + " ".join(keep["zone"]))
        r = keep["regex"]  # (ON c, or OFF: SET REGEX OFF takes no c)
        iedit.cmd("set regex " + (" ".join(r) if r[0].upper() == "ON" else "off"))
        iedit.cmd("set msgmode " + keep["msgmode"][0])
    out = []
    for h in (v["search"] if v else []):
        n, c, t = (h.split(" ", 2) + ["", ""])[:3]
        out.append((int(n), int(c), t))
    return out


def outside(rel):
    """Is relative path rel outside the directory it is from (.. or
    ../...)?  A name ..foo is inside."""
    return rel == os.pardir or rel.startswith(os.pardir + os.sep)


def shown(path):
    """path as it is best shown: relative to the current directory if it
    is below it, else with ~ for the home directory."""
    rel = os.path.relpath(path)
    if not outside(rel):
        return rel
    home = os.path.expanduser("~")
    if path == home or path.startswith(home + os.sep):
        return "~" + path[len(home):]
    return path


def edit(path, line=0, col=0):
    """Edit path (going to it if it is being edited already), at line
    and column."""
    # (relative to the current directory if that is in the project --
    # ../a.txt -- else the whole path; not shown()'s ~, which in quotes is
    # not the home directory)
    root = project_root(os.path.dirname(path))
    here = os.getcwd()
    inside = os.path.commonpath([root, here]) == root
    name = os.path.relpath(path) if inside else os.path.abspath(path)
    if iedit.cmd("iedit " + quoted(name))["rc"] != 0:
        for m in iedit.msgs:
            iedit.msg(m)
        iedit.exit(3)
    if line > 0:
        iedit.cmd(":%d" % line)
        iedit.cmd("cursor file %d %d" % (line, max(col, 1)))
