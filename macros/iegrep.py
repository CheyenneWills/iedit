"""iegrep -- what PGREP, PCHANGE and PRCHANGE share: searching the project's files
(those being edited as they are being edited), the list of what was
found -- with lines of context, the matches shown -- going to a line of
it, and changing what was found.

The list is the file kept in memory *pgrep*:

    PGREP -i count: 3 lines in 2 files, ~/src/proj
    cmd/a.go:12:5:   n := count(x)
    cmd/a.go-13-     return n
    --
    lib/b.go:40:9:   // count them

a line found (path:line:column:), a line of context (path-line-), and
-- between groups.  The texts start in one column, the list's ZONE, and
SET SHOWMATCH shows the matches in them.  What each line of the list
is (its file, line and column) is noted with the list's root, so that
going there does not depend on reading a path that may hold : or -.

Author: Cheyenne Wills (AI assisted by Claude)
"""
import os
import re
import shutil
import subprocess

import iedit
import ieproject

LIST = "*pgrep*"
MAXHITS = 5000
PREFIXMAX = 60      # (a longer path: its text further right)


class Opts:
    """A search: the text, how it is matched, and what else is asked."""

    def __init__(self):
        self.ignore = self.regex = self.word = False
        self.before = self.after = 0
        self.passed = []        # flags for git grep (or rg) as they are
        self.text = ""
        self.flagtext = ""      # the flags as given, for the header


def parse(args, name):
    """The flags at the start of args, and what follows them (the text
    for PGREP, /old/new/ for PCHANGE): Opts and the rest.

    -i -E -F -w (together or apart), -A n -B n -C n (or -C2, --context=2
    ...), and any other flag of one word, passed to git grep or rg; --
    ends them."""
    o = Opts()
    given = []
    args = args.strip()

    def number(s, flag):
        if not s.isdigit():
            iedit.msg("%s: %s needs a number of lines" % (name, flag))
            iedit.exit(5)
        return int(s)
    while args.startswith("-"):
        flag, _, rest = args.partition(" ")
        rest = rest.lstrip()
        if flag == "--":
            args = rest
            break
        m = re.fullmatch(r"-([ABC])(\d*)", flag)
        if m:
            n = m.group(2)
            if not n:
                n, _, rest = rest.partition(" ")
                rest = rest.lstrip()
                given.append("%s %s" % (flag, n))
            else:
                given.append(flag)
            n = number(n, flag)
            if m.group(1) in "BC":
                o.before = n
            if m.group(1) in "AC":
                o.after = n
        elif flag.startswith("--") and re.fullmatch(r"--((after|before)-)?context=\d+", flag):
            n = int(flag.split("=", 1)[1])
            if "after" not in flag:
                o.before = n
            if "before" not in flag:
                o.after = n
            given.append(flag)
        elif re.fullmatch(r"-[iEFw]+", flag):
            for c in flag[1:]:
                if c == "i":
                    o.ignore = True
                elif c in "EF":
                    o.regex = c == "E"
                else:
                    o.word = True
            given.append(flag)
        elif flag == "-":
            iedit.msg("%s: - alone is not a flag (-- before text that starts with -)" % name)
            iedit.exit(5)
        else:
            o.passed.append(flag)
            given.append(flag)
        args = rest
    o.flagtext = " ".join(given)
    return o, args


def word_bounds(o, expr):
    """expr as a whole word for SHOWMATCH (Go's expressions have no
    look-behind): as git grep -w has it, no word character just before or
    after.  For plain text, \\b where it starts (ends) with a word
    character, else \\B; a regular expression gets \\b."""
    def edge(c):
        if o.regex or not c:
            return r"\b"
        return r"\b" if (c.isalnum() or c == "_") else r"\B"
    return "%s(?:%s)%s" % (edge(o.text[:1]), expr, edge(o.text[-1:]))


def compile_pattern(o):
    """The search as a Python regular expression (whole words for -w)."""
    expr = o.text if o.regex else re.escape(o.text)
    if o.word:
        expr = r"(?<!\w)(?:%s)(?!\w)" % expr
    try:
        return re.compile(expr, re.I if o.ignore else 0)
    except re.error as e:
        iedit.msg("not a regular expression: %s" % e)
        iedit.exit(5)


def open_lines(name):
    """The lines of the file being edited called name (as the ring names
    it), as they are being edited -- hidden ones too."""
    iedit.cmd("iedit " + ieproject.quoted(name))
    keep = iedit.extract("/scope/size/")
    iedit.cmd("set scope all")
    hits = ieproject.search_open(name, "^", False, True)
    if keep:
        iedit.cmd("set scope " + keep["scope"][0])
    size = int(keep["size"][0]) if keep else 0
    lines = [""] * size
    for n, _, t in hits:
        if 1 <= n <= size:
            lines[n - 1] = t
    return lines


def disk_lines(path):
    """The lines of the file at path ([] for one not text)."""
    try:
        with open(path, "rb") as fh:
            data = fh.read()
    except OSError:
        return []
    # (binary as the editor judges it: a NUL in the first 8000 bytes)
    if b"\0" in data[:8000]:
        return []
    return data.decode("utf-8", "replace").splitlines()


def run(cmd, root):
    """What grep command cmd finds (its output); on an error -- not
    nothing found, which is 1 -- what it said, and the macro ends."""
    try:
        # (names that are not UTF-8 kept as they are, as ieproject does)
        r = subprocess.run(cmd, cwd=root, capture_output=True, text=True,
                           encoding="utf-8", errors="surrogateescape",
                           stdin=subprocess.DEVNULL)
    except OSError as e:
        iedit.msg("cannot run %s: %s" % (cmd[0], e))
        iedit.exit(3)
    # (killed by a signal, < 0, is not "nothing found" either)
    if r.returncode > 1 or r.returncode < 0:
        why = (r.stderr.strip().splitlines() or ["exit %d" % r.returncode])[0]
        iedit.msg("%s: %s" % (cmd[0] if cmd[0] != "git" else "git grep", why))
        iedit.exit(5)
    return r.stdout


def search(o, root):
    """The hits: {path relative to root: [(line, column)]}, and the
    lines of each file with one (as they are being edited, for those
    being edited); and a note if some were left out."""
    pat = compile_pattern(o)
    opened = {rel: name for name, rel in ieproject.open_files(root)}
    hits, texts, note = {}, {}, ""
    count = 0

    def add(rel, n, col):
        nonlocal count
        hits.setdefault(rel, []).append((n, col))
        count += 1

    # the files on disk (not those being edited): git grep's, rg's, or
    # every one below the root
    if ieproject.is_git(root):
        cmd = ["git", "-C", root, "grep", "-n", "--column", "-I", "--untracked", "--full-name",
               "-E" if o.regex else "-F"] + (["-i"] if o.ignore else []) + \
            (["-w"] if o.word else []) + o.passed + ["-e", o.text]
        out = run(cmd, root)
        for l in out.splitlines():
            m = re.match(r"^(.*?):(\d+):(\d+):", l)
            if m and m.group(1) not in opened:
                add(m.group(1), int(m.group(2)), int(m.group(3)))
    elif shutil.which("rg"):
        cmd = ["rg", "--vimgrep", "--no-heading", "--color", "never"] + \
            (["-i"] if o.ignore else []) + ([] if o.regex else ["-F"]) + \
            (["-w"] if o.word else []) + o.passed + ["-e", o.text, "."]
        for l in run(cmd, root).splitlines():
            m = re.match(r"^(.*?):(\d+):(\d+):", l)
            if m:
                rel = os.path.normpath(m.group(1))
                if rel not in opened:
                    add(rel, int(m.group(2)), int(m.group(3)))
    else:
        if o.passed:
            note = " (%s: not git grep or rg, left out)" % " ".join(o.passed)
        for rel in ieproject.project_files(root):
            if rel in opened:
                continue
            for n, t in enumerate(disk_lines(os.path.join(root, rel)), 1):
                m = pat.search(t)
                if m:
                    add(rel, n, m.start() + 1)
            if count > MAXHITS:
                break
    # the files being edited: as they are now
    for rel, name in opened.items():
        lines = open_lines(name)
        texts[rel] = lines
        for n, t in enumerate(lines, 1):
            m = pat.search(t)
            if m:
                add(rel, n, m.start() + 1)
    if count > MAXHITS:
        note += " (the first %d)" % MAXHITS
    for rel in hits:
        if rel not in texts:
            texts[rel] = disk_lines(os.path.join(root, rel))
    return hits, texts, note


def listing(o, hits, texts):
    """The list's lines (after the header) and what each is: (path, line,
    column, hit) or None."""
    rows = []           # (prefix, text, entry)
    total = 0
    for rel in sorted(hits):
        lines = texts.get(rel, [])
        found = sorted(set(hits[rel]))[:max(0, MAXHITS - total)]
        total += len(found)
        cols = dict(found)
        want = set()
        for n, _ in found:
            want.update(range(max(1, n - o.before), n + o.after + 1))
        last = None
        for n in sorted(want):
            if n > len(lines) and n not in cols:
                continue
            if last is not None and n != last + 1 or last is None and rows:
                if o.before or o.after:
                    rows.append(("--", "", None))
            text = lines[n - 1] if n <= len(lines) else ""
            if n in cols:
                rows.append(("%s:%d:%d:" % (rel, n, cols[n]), text, (rel, n, cols[n], True)))
            else:
                rows.append(("%s-%d-" % (rel, n), text, (rel, n, 1, False)))
            last = n
    w = max([len(p) for p, _, e in rows if e] + [0])
    w = min(w, PREFIXMAX)
    out, entries = [], []
    for p, t, e in rows:
        out.append(p if e is None else p.ljust(w) + " " + t)
        entries.append(list(e) if e else None)
    return out, entries, w + 2


def showmatch(o, zone):
    """In the list: its texts the zone, and their matches shown."""
    iedit.cmd("set msgmode off")
    iedit.cmd("set case mixed " + ("ignore" if o.ignore else "respect"))
    iedit.cmd("set arbchar off")
    iedit.cmd("set zone %d *" % zone)
    if o.regex or o.word:
        expr = o.text if o.regex else re.escape(o.text)
        if o.word:
            expr = word_bounds(o, expr)
        if "`" not in expr:
            iedit.cmd("set regex on `")
            iedit.cmd("set showmatch `%s`" % expr)
    else:
        d = next((c for c in "/!|,;:#%~^" if c not in o.text), None)
        if d:
            iedit.cmd("set regex off")
            iedit.cmd("set showmatch %s%s%s" % (d, o.text, d))
    iedit.cmd("set msgmode on")


def show(name, o, argtext, change=None):
    """Search the project for o.text and show the list (name: PGREP,
    PCHANGE or PRCHANGE, argtext the arguments for the header); the
    state noted.  change: what to change to (PCHANGE, PRCHANGE)."""
    root = ieproject.project_root()
    hits, texts, note = search(o, root)
    rows, entries, zone = listing(o, hits, texts)
    nhits = sum(1 for e in entries if e and e[3])
    if nhits:
        head = "%s %s: %d line(s) in %d file(s), %s%s" % (
            name, argtext, nhits, len(hits), ieproject.shown(root), note)
    else:
        head = "%s %s: not found in %s%s" % (name, argtext, ieproject.shown(root), note)
    ieproject.show(LIST, [head] + rows)
    ieproject.remember("pgrep", root, {
        "lines": [None] + entries, "zone": zone, "change": change,
        "ignore": o.ignore, "regex": o.regex, "word": o.word, "text": o.text})
    showmatch(o, zone)
    iedit.cmd("set key a-x command macro pgrep")
    if change is not None:
        iedit.cmd("set key a-c command macro " + name.lower())
        ieproject.keys_line("Alt-X go to the line   Alt-C change it (and on)   "
                            "%s ALL: every one" % name)
    else:
        ieproject.keys_line("Alt-X go to the line")
    if nhits:
        iedit.cmd("cursor file 2 %d" % zone)
    else:
        iedit.cmd("cursor cmdline")
    iedit.msg(head)
    return nhits


def state():
    """The root and the state of the list (exits if there is none)."""
    root = ieproject.recall("pgrep")
    st = ieproject.recall("pgrep", "args")
    if not root or not isinstance(st, dict) or "lines" not in st:
        iedit.msg("PGREP: the list is not PGREP's (PGREP text makes it again)")
        iedit.exit(2)
    return root, st


def pointed():
    """The line of the list pointed at (the cursor's, else the current
    one), which becomes current."""
    ieproject.pointed_line()
    v = iedit.extract("/line/")
    return int(v["line"][0]) if v else 0


def goto():
    """Go to the line of a file the list's line pointed at is."""
    root, st = state()
    k = pointed()
    lines = st["lines"]
    e = lines[k - 1] if 1 <= k <= len(lines) else None
    if not e:
        iedit.msg("PGREP: not a line of a file")
        iedit.exit(2)
    ieproject.edit(os.path.join(root, e[0]), e[1], e[2])


def back_to_list():
    """Back to the list (a file kept in memory: so named, as show() made
    it, and not a file on disk of that name)."""
    iedit.cmd("iedit " + ieproject.quoted(LIST) + " (memory")


def change_at(root, st, k, pat, new):
    """Change what was found on line k of the list, in its file; the
    list's line shows the line changed.  True if it changed."""
    lines = st["lines"]
    e = lines[k - 1] if 1 <= k <= len(lines) else None
    if not e or not e[3]:
        return False
    rel, n = e[0], e[1]
    ieproject.edit(os.path.join(root, rel), n, 1)
    c = iedit.extract("/curline/")
    old = c["curline"][2] if c else ""
    text = pat.sub(new, old)
    if text == old:
        back_to_list()
        return False
    iedit.cmd("replace " + text)
    # (the list's line: the line as it is now)
    back_to_list()
    iedit.cmd("set readonly off")
    iedit.cmd(":%d" % k)
    prefix = "%s:%d:%d:" % (rel, n, e[2])
    iedit.cmd("replace " + prefix.ljust(st["zone"] - 2) + " " + text)
    iedit.cmd("set alt 0 0")    # (the list's, not changes to lose)
    iedit.cmd("set readonly on")
    e[3] = False        # (done: not changed again)
    return True


def template(new):
    """PRCHANGE's new text as Python's re.sub takes it: \\1 to \\9 the
    groups, \\0 all that matched, \\\\ a backslash; any other backslash
    is itself."""
    out, i = [], 0
    while i < len(new):
        c = new[i]
        nxt = new[i + 1] if i + 1 < len(new) else ""
        if c == "\\" and nxt.isdigit():
            out.append("\\g<%s>" % nxt)
            i += 2
        elif c == "\\":
            out.append("\\\\")
            i += 2 if nxt == "\\" else 1
        else:
            out.append(c)
            i += 1
    return "".join(out)


def change(name, all_of_them):
    """PCHANGE (PRCHANGE) in the list: change what was found on the line
    pointed at and go on to the next (or, with ALL, every one left)."""
    root, st = state()
    ch = st.get("change")
    if ch is None:
        iedit.msg("%s: the list is PGREP's (%s [-flags] /old/new/ makes one to change)" % (name, name))
        iedit.exit(2)
    o = Opts()
    o.ignore, o.regex, o.word, o.text = st["ignore"], st["regex"], st["word"], st["text"]
    pat = compile_pattern(o)
    # (PRCHANGE: new may use the groups; PCHANGE: it is as it is)
    new = template(ch) if o.regex else (lambda m: ch)
    lines = st["lines"]
    if all_of_them:
        done = 0
        for k in range(1, len(lines) + 1):
            if change_at(root, st, k, pat, new):
                done += 1
        ieproject.remember("pgrep", root, st)
        iedit.cmd("cursor cmdline")
        iedit.msg("%s: %d line(s) changed (not saved yet)" % (name, done))
        return
    k = pointed()
    e = lines[k - 1] if 1 <= k <= len(lines) else None
    if not e or not e[3]:
        iedit.msg("%s: not a line found to change (or changed already)" % name)
    elif change_at(root, st, k, pat, new):
        iedit.msg("%s: %s line %d changed (not saved yet)" % (name, e[0], e[1]))
    else:
        iedit.msg("%s: %s line %d: nothing to change now" % (name, e[0], e[1]))
    ieproject.remember("pgrep", root, st)
    # on to the next line found
    nxt = next((j for j in range(k + 1, len(lines) + 1)
                if lines[j - 1] and lines[j - 1][3]), 0)
    if nxt:
        iedit.cmd("cursor file %d %d" % (nxt, st["zone"]))
    else:
        iedit.cmd("cursor cmdline")
        iedit.msg("%s: no more lines found to change" % name)


def delimited(s):
    """/old/new/ (any delimiter but a letter, a digit or a blank; the
    last may be left off): old, new, ok."""
    s = s.strip()
    if not s or s[0].isalnum() or s[0].isspace():
        return "", "", False
    d = s[0]
    parts = s[1:].split(d)
    if len(parts) < 2 or parts[0] == "":
        return "", "", False
    if len(parts) > 3 or len(parts) == 3 and parts[2].strip():
        return "", "", False
    return parts[0], parts[1], True
