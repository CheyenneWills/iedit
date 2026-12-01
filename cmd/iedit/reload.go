// RELOAD -- read the file being edited from disk again .
//
//	RELOAD [FORCE]
//
// The file as it is on disk now replaces the lines being edited: after
// it has changed on disk under the editor, say.  With changes not saved
// it is refused unless FORCE is given, which drops them.  It is one
// change, and UNDO takes it back -- unless the file's character set
// changed (now Latin-1, or with more characters other than ASCII than
// the editor had room for), when it is read as if anew and UNDO cannot
// go back past it.  Afterward the file is as on disk: no changes, the
// journal begun again, the "changed on disk" notice gone.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import "strings"

// cmdReload: RELOAD [FORCE].
func cmdReload(v *View, s string) (string, bool) {
    force := false
    switch w := upper(trimBoth(s)); {
    case w == "":
    case abbrev(w, "FORCE", 1):
        force = true
    default:
        return badOperand(v, trimBoth(s))
    }
    if v.fd.memory {
        return emsg(v, "This file is only in memory: there is nothing to read again")
    }
    if v.fd.alt > 0 && !force {
        return emsg(v, "File has been changed; type RELOAD FORCE to read it again anyway")
    }
    raws, noeol, ok := readLines(v.fname)
    if !ok {
        return emsgUTF8(v, "Cannot read '"+v.fname+"'"+lastErrText)
    }
    raws, eol, noeol := lineEnds(raws, noeol)
    fd := v.fd
    // (a read-only file is read again all the same: that is not a change
    // to its text)
    if fd.readonly {
        fd.readonly = false
        defer func() { fd.readonly = true }()
    }

    // the lines as the editor holds them: in the file's character set
    // as it is, if the file is still of that kind and every line fits it
    // without loss
    var nw []string
    same := codecFor(raws).kind == v.codec.kind
    if same {
        nw, same = reloadDecode(v, v.codec, raws)
    }
    if !same {
        c := codecFor(raws)
        if c.kind != "UTF8" && strings.Contains(strings.Join(raws, ""), TAB_FILL) {
            fd.tabsin = 0
        }
        c.ff = fd.tabsin == 0
        for _, w := range fd.views {
            w.codec = c
        }
        nw, _ = reloadDecode(v, c, raws)
    }

    // (where each view of the file was, kept as far as the file reaches)
    cur := map[*View]int{}
    for _, w := range fd.views {
        cur[w] = w.cur
    }
    step := v.step
    if !same {
        // (not an undo step: the old lines are in the old character set)
        v.step = nil
    }
    if n := v.nl(); n > 0 {
        deleteLines(v, 1, n)
    }
    if len(nw) > 0 {
        insertLines(v, 0, nw, nil)
    }
    v.step = step
    for w, c := range cur {
        w.cur = imin(c, v.nl())
    }
    fd.eol, fd.noeol = eol, noeol
    fd.noread = false
    if !same {
        fd.undo, fd.redo = nil, nil
        fd.stepalt = map[*Step]int{}
        fd.upos, fd.savepos = 0, 0
    }
    saved(v, v.fname)
    fd.diskNoted = ""
    gitChanged(v)
    msgUTF8(v, "'"+v.fname+"' read again: "+itoa(len(nw))+" line(s)")
    if !same {
        msg(v, "Its characters are not as they were: UNDO cannot take this back")
        switch v.codec.kind {
        case "LATIN1":
            msg(v, "Not UTF-8: shown as Latin-1")
        case "BYTES":
            msg(v, "More than 127 different non-ASCII characters: they are shown as "+nondispChar)
        }
    }
    return succeed()
}

// reloadDecode is lines raws as the editor holds them with character set
// c; false if one of them does not fit it without loss (c is then left
// as it was).
func reloadDecode(v *View, c *Codec, raws []string) ([]string, bool) {
    saved, enc, dec := c.nextb, map[string]byte{}, map[byte]string{}
    for k, x := range c.enc {
        enc[k] = x
    }
    for k, x := range c.dec {
        dec[k] = x
    }
    out := make([]string, 0, len(raws))
    for _, r := range raws {
        t, ok := decodeLine(c, r)
        if !ok || (c.kind == "UTF8" && !utf8Valid(r)) {
            c.nextb, c.enc, c.dec = saved, enc, dec
            return nil, false
        }
        out = append(out, tabExpand(v, t))
    }
    return out, true
}
