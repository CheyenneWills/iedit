// SET CURDIR: the editor's current directory.
//
// SET CURDIR dir makes dir the directory the editor is in: names typed
// after it (IEDIT, GET, PUT, SAVE ...), SHELL, the pick list and the
// macros (PROJECT, PGREP) are taken from it.  ~ is the home directory,
// - the directory before the last SET CURDIR.  The files being edited
// stay where they are; their names are shown relative to the new
// directory when below it, else in full.  The
// configuration read at the start (the project's .iedit) and the
// language servers running are as they were.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "os"
    "path/filepath"
    "strings"
)

// curdirPrev is the directory before the last SET CURDIR ("" if none).
var curdirPrev string

// setCurdir: SET CURDIR dir|~|- -- the editor's current directory (see the
// top of the file).
func setCurdir(v *View, s string) (string, bool) {
    sc := scan(s)
    d, ok := fileidArg(sc)
    if !ok {
        return noCloseQuote(v)
    }
    // (a quoted name is all there is: "/tmp" junk is not a directory)
    sc.Blanks()
    if !sc.AtEnd() {
        return badOperand(v, sc.TabEnd())
    }
    if d == "" {
        return missingOperand(v)
    }
    old, err := os.Getwd()
    if err != nil {
        return emsgUTF8(v, "The current directory is not known: "+err.Error())
    }
    if d == "-" {
        if curdirPrev == "" {
            return emsg(v, "No directory before this one")
        }
        d = curdirPrev
    } else {
        d = typedName(v, d)
    }
    // (the names of the files being edited, absolute while the
    // directory changes)
    abs := map[*View]string{}
    for _, w := range ring {
        for _, x := range w.fd.views {
            if x.fd.memory {
                continue
            }
            if a, err := filepath.Abs(x.fname); err == nil {
                abs[x] = a
            }
        }
    }
    if err := os.Chdir(d); err != nil {
        return emsgUTF8(v, "Directory not changed: "+chdirWhy(d, err))
    }
    now, err := os.Getwd()
    if err != nil {
        now = d
    }
    for x, a := range abs {
        if r, err := filepath.Rel(now, a); err == nil && r != ".." && !strings.HasPrefix(r, "../") {
            x.fname = r
        } else {
            x.fname = a
        }
    }
    if old != now {
        curdirPrev = old
    }
    // (what was worked out from the old directory)
    canonCache = map[string]string{}
    watcher.pathCache = map[string]fsPaths{}
    remote.start = now
    return succeed()
}

// chdirWhy is why directory d could not be made the current one.
func chdirWhy(d string, err error) string {
    switch {
    case os.IsNotExist(err):
        return d + " does not exist"
    case os.IsPermission(err):
        return d + ": not allowed"
    }
    if fi, e := os.Stat(d); e == nil && !fi.IsDir() {
        return d + " is not a directory"
    }
    return d + ": " + err.Error()
}

func qCurdir(v *View, a string) (*QRes, bool) {
    d, err := os.Getwd()
    if err != nil {
        d = "?"
    }
    return qr("CURDIR", d)
}
