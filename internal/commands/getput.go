// GET, PUT and PUTD.
//
// PUT and PUTD without a fileid keep the lines in a buffer shared by all
// the files being edited (each PUT replaces it); GET without a fileid
// inserts that buffer.  The buffer holds UTF-8 text.  A file read by GET
// is taken as UTF-8 if it is valid UTF-8, else as Latin-1.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package commands

import (
    "os"
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

var PutBuffer []string // lines from the last PUT or PUTD (nil: none)

// putArgs parses "[target [fileid]]" for PUT and PUTD.
func putArgs(v *editor.View, s string) (*editor.Target, string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    if sc.AtEnd() {
        return editor.RelTarget(1), "", true
    }
    p := sc.Pos
    if name, ok := editor.FileidArgStop(sc, utils.Cs(" ")); ok {
        w := utils.Sub(sc.S, p, sc.Pos)
        sc.Blanks()
        if sc.AtEnd() {
            isFile := false
            rx := editor.TgtRxchar != "" && strings.HasPrefix(w, editor.TgtRxchar)
            if w != "" && (w[0] == '\'' || w[0] == '"') {
                isFile = true
            } else if !rx && !(w != "" && utils.Cs("/+-:.~^*").Union(utils.CsDigits).Has(w[0])) && !editor.TgtNot(utils.Scan(w)) {
                isFile = true
            } else if len(w) > 1 && w[0] == '/' && w[len(w)-1] != '/' && utils.Upto(utils.Cs("/"), utils.Sub(w, 2, -1), 1) > 0 {
                isFile = true
            }
            if isFile {
                return editor.RelTarget(1), name, true
            }
        }
    }
    sc.Pos = p
    if !sc.AtEnd() && (sc.Peek() == '\'' || sc.Peek() == '"') {
        if _, ok := editor.FileidArgStop(sc, utils.Cs(" ")); !ok {
            editor.NoCloseQuote(v)
            return nil, "", false
        }
    }
    sc.Pos = 1
    t, ok := editor.TgtScan(sc)
    if !ok {
        editor.Emsg(v, editor.TgtError)
        return nil, "", false
    }
    // (the rest of the line is the file's name, blanks and all, unless
    // quoted: nothing follows a closing quote)
    sc.Blanks()
    quoted := !sc.AtEnd() && (sc.Peek() == '\'' || sc.Peek() == '"')
    name, ok := editor.FileidArg(sc)
    if !ok {
        editor.NoCloseQuote(v)
        return nil, "", false
    }
    if quoted {
        sc.Blanks()
        if !sc.AtEnd() {
            editor.Emsg(v, "Invalid operand: "+sc.TabEnd())
            return nil, "", false
        }
    }
    return t, name, true
}

func CmdPut(v *editor.View, s string) (string, bool)  { return putLines(v, s, false) }
func CmdPutd(v *editor.View, s string) (string, bool) { return putLines(v, s, true) }

// putLines: PUT and PUTD (del) [target [fileid]] -- the target's lines
// added to fileid, or to the buffer GET takes them from; PUTD then deletes
// them.
func putLines(v *editor.View, s string, del bool) (string, bool) {
    t, name, ok := putArgs(v, s)
    if !ok {
        return editor.Failed()
    }
    name = editor.TypedName(v, name)
    rg, ok := editor.RangeOf(v, t)
    if !ok {
        return editor.Failed()
    }
    if rg.First > rg.Last {
        return editor.Emsg(v, "No line(s) to put")
    }
    lines := editor.ScopeLines(v, rg)
    if len(lines) == 0 {
        return editor.Emsg(v, "No line(s) to put")
    }
    // (PUTD of a read-only file refused before the lines are put: the
    // put file and buffer are not to have lines the file still has)
    if del && v.Fd.Readonly {
        editor.RoRefused = true
        return editor.Failed()
    }
    if name != "" {
        f, err := os.OpenFile(name, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0666)
        if err != nil {
            return editor.EmsgUTF8(v, "Unable to write '"+name+"'"+editor.ErrnoText(err))
        }
        // (lines ended as the file's are: SET BFSLINE)
        eol := v.Fd.Eol
        if eol == "" {
            eol = "\n"
        }
        for _, l := range lines {
            if _, err := f.WriteString(RawLine(v, l) + eol); err != nil {
                f.Close()
                return editor.EmsgUTF8(v, "Error writing '"+name+"'"+editor.ErrnoText(err))
            }
        }
        // (a write that fails only at the close fails: PUTD deletes the
        // lines after)
        if err := f.Close(); err != nil {
            return editor.EmsgUTF8(v, "Error writing '"+name+"'"+editor.ErrnoText(err))
        }
    } else {
        PutBuffer = []string{}
        for _, l := range lines {
            PutBuffer = append(PutBuffer, editor.ToUTF8(v, v.Lt(l)))
        }
    }
    n := len(lines)
    if del {
        // (the lines kept for RECOVER in the file's order)
        var gone []string
        for _, l := range lines {
            gone = append(gone, editor.ToUTF8(v, v.Lt(l)))
        }
        for i := len(lines) - 1; i >= 0; i-- {
            editor.DeleteLines(v, lines[i], 1)
        }
        editor.KeepForRecover(gone)
        v.Fd.Alt++
        v.Cur = utils.Imin(rg.First, editor.Eofl(v))
    } else if !v.Stay {
        v.Cur = rg.Last
    }
    w := "copied"
    if del {
        w = "moved"
    }
    to := ""
    if name != "" {
        to = " to '" + name + "'"
    }
    editor.MsgUTF8(v, utils.Itoa(n)+" line(s) "+w+to)
    return editor.Succeed()
}

// CmdGet: GET [fileid [first [count|*]]].
func CmdGet(v *editor.View, s string) (string, bool) {
    if editor.RefuseReadonly(v) {
        return editor.Failed()
    }
    sc := utils.Scan(s)
    sc.Blanks()
    quoted := !sc.AtEnd() && (sc.Peek() == '\'' || sc.Peek() == '"')
    name, ok := editor.FileidArgStop(sc, utils.Cs(" "))
    if !ok {
        return editor.NoCloseQuote(v)
    }
    name = editor.TypedName(v, name)
    if quoted && name == "" {
        return editor.Emsg(v, "No file name given")
    }
    w := append([]string{name}, editor.WordList(sc.TabEnd())...)
    var lines []string
    if name != "" {
        first := 1
        if len(w) >= 2 {
            k, ok := editor.Number(w[1])
            if !ok || k <= 0 {
                return editor.BadOperand(v, w[1])
            }
            first = k
        }
        count := -1
        if len(w) >= 3 && w[2] != "*" {
            k, ok := editor.Number(w[2])
            if !ok || k <= 0 {
                return editor.BadOperand(v, w[2])
            }
            count = k
        }
        if len(w) > 3 {
            return editor.BadOperand(v, w[3])
        }
        r, noeol, ok := editor.ReadLines(name)
        if !ok {
            return editor.EmsgUTF8(v, "File '"+name+"' not found"+editor.LastErrText)
        }
        // (its lines' ends off as a file's are when it is read: CRLF)
        r, _, _ = editor.LineEnds(r, noeol)
        lines = []string{}
        for k, l := range r {
            if k+1 < first {
                continue
            }
            if count >= 0 && len(lines) >= count {
                break
            }
            if editor.Utf8Valid(l) {
                lines = append(lines, l)
            } else {
                lines = append(lines, editor.Latin1ToUTF8(l))
            }
        }
    } else {
        if PutBuffer == nil {
            return editor.Emsg(v, "Nothing has been PUT")
        }
        lines = append([]string{}, PutBuffer...)
    }
    if len(lines) == 0 {
        return editor.Emsg(v, "No lines to get")
    }
    for k := range lines {
        t, ok := editor.FromUTF8(v, lines[k])
        if !ok {
            return editor.Emsg(v, "Too many different characters for this file")
        }
        lines[k] = t
    }
    after := utils.Imin(v.Cur, editor.Lastl(v))
    editor.InsertLines(v, after, lines, nil)
    v.Fd.Alt++
    v.Cur = after + len(lines)
    return editor.Succeed()
}
