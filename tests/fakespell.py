#!/usr/bin/env python3
"""A fake spelling program for the tests ($IEDIT_SPELLER), speaking the
pipe mode aspell and hunspell have from ispell (-a).

It knows every word but the few below, which it gives suggestions for.
"^word" is checked: "*" if it knows it, else "& word n 0: s1, s2"; then
an empty line.  "*word" adds it to the personal dictionary (appended to
$FAKESPELL_DICT, if set, at "#"); "@word" accepts it.  With the language
"xx" (--lang=xx, or -d xx) it says it has no word lists for it and ends,
as aspell does.
"""
import os
import sys

BAD = {
    "wrold": ["world", "word", "wold"],
    "teh": ["the", "ten", "tea"],
    "speling": ["spelling", "spieling"],
    "recieve": ["receive"],
    "cafe": ["café"],
}

args = sys.argv[1:]
lang = ""
for i, a in enumerate(args):
    if a.startswith("--lang="):
        lang = a[len("--lang="):]
    elif a == "-d" and i + 1 < len(args):
        lang = args[i + 1]
if lang == "xx":
    sys.stderr.write('Error: No word lists can be found for the language "xx".\n')
    sys.exit(1)

added = []
out = sys.stdout
out.write("@(#) International Ispell Version 3.1.20 (but really fakespell)\n")
out.flush()
for line in sys.stdin:
    line = line.rstrip("\n")
    if line.startswith("*") or line.startswith("@"):
        added.append(line[1:])
        BAD.pop(line[1:], None)
        continue
    if line == "#":
        path = os.environ.get("FAKESPELL_DICT")
        if path:
            with open(path, "a") as f:
                for w in added:
                    f.write(w + "\n")
        added = []
        continue
    if line.startswith("^"):
        line = line[1:]
    for w in line.split():
        s = BAD.get(w)
        if s is None:
            out.write("*\n")
        else:
            out.write("& %s %d 0: %s\n" % (w, len(s), ", ".join(s)))
    out.write("\n")
    out.flush()
