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

package editor

import (
    "strings"

    "iedit/internal/utils"
)

// FileParts is path p's directory (with its /; "./" for none), its base
// name without its last extension, and that extension ("" if none; a
// name's first character is not one: .profile has none).
func FileParts(p string) (mode, name, typ string) {
    mode = DirPart(p)
    if mode == "" {
        mode = "./"
    }
    b := BasePart(p)
    if k := strings.LastIndexByte(b, '.'); k > 0 {
        return mode, b[:k], b[k+1:]
    }
    return mode, b, ""
}

// FilePath is the path of directory mode, name and extension typ.
func FilePath(mode, name, typ string) string {
    if mode == "./" {
        mode = ""
    }
    if typ != "" {
        return mode + name + "." + typ
    }
    return mode + name
}

// clearExistingJournal sets aside or refuses an existing journal at path p
// for np so a renamed file will not overwrite it.
func clearExistingJournal(v *View, np, p string) bool {
    switch JournalSetAside(&JInfo{Path: p}) {
    case "LOCKED":
        MsgUTF8(v, "File "+np+" is being edited in another editor; no journal is kept for it here")
        return false
    case "FULL":
        MsgUTF8(v, "Too many earlier sessions' changes are kept for "+np+" (JOURNAL LIST, JOURNAL CLEAN); no journal is kept for it here")
        return false
    case "FAILED":
        MsgUTF8(v, "Unable to set aside the journal "+p+"; no journal is kept for "+np+" here")
        return false
    }
    return true
}

// RenameFile gives view v's file the name np, in all its views.
func RenameFile(v *View, np string) (string, bool) {
    if np == v.Fname {
        return Succeed()
    }
    if b := BasePart(np); b == "" || b == "." || b == ".." {
        return EmsgUTF8(v, "Not a file name: "+np)
    }
    if w := RingFind(np); w != nil && w.Fd != v.Fd {
        return EmsgUTF8(v, "File "+np+" is already being edited")
    }
    fd := v.Fd
    for _, w := range fd.Views {
        w.Fname = np
    }
    fd.diskKnown, fd.backedUp, fd.Noread, fd.renamed = false, false, false, true
    fd.Git = nil
    fd.Memory = false // (named: a file on disk now, an UNNAMED one too)
    // its journal, named after the file, goes with it -- written anew with
    // the whole text (Z), since the lines came from the old file, not np,
    // and not over another editor's journal of np nor an earlier session's
    hadChanges := fd.Alt > 0
    wasWritten := false
    if j := fd.Journal; j != nil {
        if j.File != nil || len(j.pend) > 0 || j.Gap {
            hadChanges = true
        }
        wasWritten = j.File != nil
        JournalEnd(v)
        j.Recover = ""
    }
    if p, ok := JournalPath(np); ok {
        if fd.Journal == nil {
            fd.Journal = &JInfo{}
        }
        j := fd.Journal
        oldPath := j.Path
        j.Path = p
        if p != oldPath && !clearExistingJournal(v, np, p) {
            j.Off = true
        } else if p != oldPath {
            j.Off = false
        }
        // (an earlier session's journal of np, set aside, is not offered
        // here: its changes are to np's text, not this file's -- it is
        // offered when np itself is opened)
        if !j.Off && fd.JournalOn && hadChanges {
            j.Gap = true
            if wasWritten {
                JournalFlush(v)
            }
        }
    }
    // its language server sees it closed, then opened by its new name
    LspRenamed(fd)
    if fd.SynAuto {
        SetSyntax(v, "auto")
    }
    return Succeed()
}

// LineEnds is a file's lines, as read split at LF, with what ends them
// taken off: CR LF if every line ends so, CR if there is no LF but there
// are CRs, else LF (any CRs then kept, as text).  And whether the last
// line has no end.
func LineEnds(raws []string, noeol bool) ([]string, string, bool) {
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

// EolName is line end e as SET BFSLINE takes it.
func EolName(e string) string {
    switch e {
    case "", "\n":
        return "NL"
    case "\r\n":
        return "CRLF"
    }
    return "/x'" + strings.ToUpper(hexBytes(e)) + "'/"
}

// HexDecode is hexadecimal digits h as bytes.
func HexDecode(h string) (string, bool) {
    if len(h)%2 != 0 || utils.HasAny(utils.CsHex.Not(), h) {
        return "", false
    }
    var b strings.Builder
    for i := 0; i < len(h); i += 2 {
        n, _ := utils.Integer("16r" + h[i:i+2])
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
