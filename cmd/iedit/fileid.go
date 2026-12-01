// A file's name and line ends: SET FNAME, FTYPE and FMODE give the file
// being edited a new name, and SET BFSLINE says what ends its lines.
//
// A fileid's fn ft fm are here the file's base name without its last
// extension, that extension, and its directory.  The new name is used by
// the next SAVE or FILE (which will not write over a file there already
// without being told: FFILE, SSAVE); the file it came from is left as it
// is.
//
// A file's lines are read as ending in LF (BFSLINE NL), unless every line
// ends in CR LF (CRLF), or there is no LF but there are CRs (a CR alone);
// they are written back so, or as SET BFSLINE says.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import "strings"

// fileParts is path p's directory (with its /; "./" for none), its base
// name without its last extension, and that extension ("" if none; a
// name's first character is not one: .profile has none).
func fileParts(p string) (mode, name, typ string) {
    mode = dirPart(p)
    if mode == "" {
        mode = "./"
    }
    b := basePart(p)
    if k := strings.LastIndexByte(b, '.'); k > 0 {
        return mode, b[:k], b[k+1:]
    }
    return mode, b, ""
}

// filePath is the path of directory mode, name and extension typ.
func filePath(mode, name, typ string) string {
    if mode == "./" {
        mode = ""
    }
    if typ != "" {
        return mode + name + "." + typ
    }
    return mode + name
}

// setFname: FName fn -- the file's new name (its extension kept).
func setFname(v *View, s string) (string, bool) {
    n := trimBoth(s)
    if n == "" {
        return missingOperand(v)
    }
    if strings.ContainsAny(n, "/\x00") {
        return badOperand(v, n)
    }
    mode, _, typ := fileParts(v.fname)
    return renameFile(v, filePath(mode, typedName(v, n), typ))
}

// setFtype: FType ft -- the file's new extension.
func setFtype(v *View, s string) (string, bool) {
    t := trimBoth(s)
    if t == "" {
        return missingOperand(v)
    }
    if strings.ContainsAny(t, "/\x00") {
        return badOperand(v, t)
    }
    mode, name, _ := fileParts(v.fname)
    return renameFile(v, filePath(mode, name, typedName(v, t)))
}

// setFmode: FMode directory -- the directory the file is to go in.
func setFmode(v *View, s string) (string, bool) {
    d := trimBoth(s)
    if d == "" {
        return missingOperand(v)
    }
    d = homePath(typedName(v, d))
    if !isDir(d) {
        return emsgUTF8(v, "No such directory: "+d)
    }
    if !strings.HasSuffix(d, "/") {
        d += "/"
    }
    _, name, typ := fileParts(v.fname)
    return renameFile(v, filePath(d, name, typ))
}

// clearExistingJournal sets aside or refuses an existing journal at path p
// for np so a renamed file will not overwrite it.
func clearExistingJournal(v *View, np, p string) bool {
    switch journalSetAside(&JInfo{path: p}) {
    case "LOCKED":
        msgUTF8(v, "File "+np+" is being edited in another editor; no journal is kept for it here")
        return false
    case "FULL":
        msgUTF8(v, "Too many earlier sessions' changes are kept for "+np+" (JOURNAL LIST, JOURNAL CLEAN); no journal is kept for it here")
        return false
    }
    return true
}

// renameFile gives view v's file the name np, in all its views.
func renameFile(v *View, np string) (string, bool) {
    if np == v.fname {
        return succeed()
    }
    if b := basePart(np); b == "" || b == "." || b == ".." {
        return emsgUTF8(v, "Not a file name: "+np)
    }
    if w := ringFind(np); w != nil && w.fd != v.fd {
        return emsgUTF8(v, "File "+np+" is already being edited")
    }
    fd := v.fd
    for _, w := range fd.views {
        w.fname = np
    }
    fd.diskKnown, fd.backedUp, fd.noread, fd.renamed = false, false, false, true
    fd.git = nil
    fd.memory = false // (named: a file on disk now, an UNNAMED one too)
    // its journal, named after the file, goes with it -- written anew with
    // the whole text (Z), since the lines came from the old file, not np,
    // and not over another editor's journal of np nor an earlier session's
    hadChanges := fd.alt > 0
    wasWritten := false
    if j := fd.journal; j != nil {
        if j.file != nil || len(j.pend) > 0 || j.gap {
            hadChanges = true
        }
        wasWritten = j.file != nil
        journalEnd(v)
        j.recover = ""
    }
    if p, ok := journalPath(np); ok {
        if fd.journal == nil {
            fd.journal = &JInfo{}
        }
        j := fd.journal
        oldPath := j.path
        j.path = p
        if p != oldPath && !clearExistingJournal(v, np, p) {
            j.off = true
        } else if p != oldPath {
            j.off = false
        }
        // (an earlier session's journal of np, set aside, is not offered
        // here: its changes are to np's text, not this file's -- it is
        // offered when np itself is opened)
        if !j.off && fd.journalOn && hadChanges {
            j.gap = true
            if wasWritten {
                journalFlush(v)
            }
        }
    }
    // its language server sees it closed, then opened by its new name
    if s := fd.lsp; s != nil {
        if fd.lspOpen {
            lspClose(s, fd, fd.lspURI)
            delete(s.docs, fd.lspURI)
        }
        fd.lsp, fd.lspOpen, fd.lspTried = nil, false, false
    }
    if fd.synAuto {
        setSyntax(v, "auto")
    }
    return succeed()
}

// lineEnds is a file's lines, as read split at LF, with what ends them
// taken off: CR LF if every line ends so, CR if there is no LF but there
// are CRs, else LF (any CRs then kept, as text).  And whether the last
// line has no end.
func lineEnds(raws []string, noeol bool) ([]string, string, bool) {
    if len(raws) == 1 && noeol && strings.Contains(raws[0], "\r") {
        l := strings.Split(raws[0], "\r")
        if l[len(l)-1] == "" {
            return l[:len(l)-1], "\r", false
        }
        return l, "\r", true
    }
    n := len(raws)
    if noeol {
        n-- // (the last has no end of its own)
    }
    if n < 1 {
        return raws, "\n", noeol
    }
    for _, l := range raws[:n] {
        if !strings.HasSuffix(l, "\r") {
            return raws, "\n", noeol
        }
    }
    out := make([]string, len(raws))
    for i, l := range raws {
        if i < n {
            l = l[:len(l)-1]
        }
        out[i] = l
    }
    return out, "\r\n", noeol
}

// eolName is line end e as SET BFSLINE takes it.
func eolName(e string) string {
    switch e {
    case "", "\n":
        return "NL"
    case "\r\n":
        return "CRLF"
    }
    return "/x'" + strings.ToUpper(hexBytes(e)) + "'/"
}

// hexDecode is hexadecimal digits h as bytes.
func hexDecode(h string) (string, bool) {
    if len(h)%2 != 0 || hasAny(csHex.Not(), h) {
        return "", false
    }
    var b strings.Builder
    for i := 0; i < len(h); i += 2 {
        n, _ := integer("16r" + h[i:i+2])
        b.WriteByte(byte(n))
    }
    return b.String(), true
}

func hexBytes(s string) string {
    const h = "0123456789abcdef"
    var b strings.Builder
    for i := 0; i < len(s); i++ {
        b.WriteByte(h[s[i]>>4])
        b.WriteByte(h[s[i]&15])
    }
    return b.String()
}

// setBfsline: BFSline NL|CRLF|CRNL|/string/ -- what ends the file's lines
// when it is written: LF, CR LF, or one or two characters given (as
// /x'0D'/ in hexadecimal).
func setBfsline(v *View, s string) (string, bool) {
    a := trimBoth(s)
    switch upper(a) {
    case "":
        return missingOperand(v)
    case "NL":
        v.fd.eol = "\n"
    case "CRLF", "CRNL":
        v.fd.eol = "\r\n"
    default:
        if len(a) < 3 || a[0] != '/' || a[len(a)-1] != '/' {
            return badOperand(v, a)
        }
        e, ok := a[1:len(a)-1], true
        if h := e; len(h) > 3 && (h[0] == 'x' || h[0] == 'X') && h[1] == '\'' && h[len(h)-1] == '\'' {
            e, ok = hexDecode(h[2 : len(h)-1])
        }
        if !ok || len(e) < 1 || len(e) > 2 || strings.Contains(e, "/") {
            return badOperand(v, a)
        }
        v.fd.eol = e
    }
    return succeed()
}

func qBfsline(v *View, a string) (*QRes, bool) { return qr("BFSLINE", eolName(v.fd.eol)) }

// setStream: STReam ON|OFF -- whether a column target's string is looked
// for past the current line, to the end (or top) of the file.
func setStream(v *View, s string) (string, bool) { return setOnoff(v, s, &v.stream, 0) }

func qStream(v *View, a string) (*QRes, bool) { return qr("STREAM", onOff(v.stream)) }

// setFiller: FILler c -- what EXPAND puts for a tab's blanks (with HEX
// ON, x'nn' too).
func setFiller(v *View, s string) (string, bool) {
    a := s
    if trimBoth(a) != "" {
        a = trimBoth(a)
    }
    if a == "" {
        a = " " // (no operand: a blank)
    }
    c, ok := hexOperand(a)
    if !ok || len(c) != 1 {
        return badOperand(v, a)
    }
    v.filler = c
    return succeed()
}

func qFiller(v *View, a string) (*QRes, bool) { return qr("FILLER", toUTF8(v, v.filler)) }
