// GET, PUT and PUTD.
//
// PUT and PUTD without a fileid keep the lines in a buffer shared by all
// the files being edited (each PUT replaces it); GET without a fileid
// inserts that buffer.  The buffer holds UTF-8 text.  A file read by GET
// is taken as UTF-8 if it is valid UTF-8, else as Latin-1.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "os"
    "strings"
)

var putBuffer []string // lines from the last PUT or PUTD (nil: none)

// putArgs parses "[target [fileid]]" for PUT and PUTD.
func putArgs(v *View, s string) (*Target, string, bool) {
    sc := scan(s)
    sc.Blanks()
    if sc.AtEnd() {
        return relTarget(1), "", true
    }
    p := sc.Pos
    if name, ok := fileidArgStop(sc, cs(" ")); ok {
        w := sub(sc.S, p, sc.Pos)
        sc.Blanks()
        if sc.AtEnd() {
            isFile := false
            rx := tgtRxchar != "" && strings.HasPrefix(w, tgtRxchar)
            if w != "" && (w[0] == '\'' || w[0] == '"') {
                isFile = true
            } else if !rx && !(w != "" && cs("/+-:.~^*").Union(csDigits).Has(w[0])) && !tgtNot(scan(w)) {
                isFile = true
            } else if len(w) > 1 && w[0] == '/' && w[len(w)-1] != '/' && upto(cs("/"), sub(w, 2, -1), 1) > 0 {
                isFile = true
            }
            if isFile {
                return relTarget(1), name, true
            }
        }
    }
    sc.Pos = p
    if !sc.AtEnd() && (sc.Peek() == '\'' || sc.Peek() == '"') {
        if _, ok := fileidArgStop(sc, cs(" ")); !ok {
            noCloseQuote(v)
            return nil, "", false
        }
    }
    sc.Pos = 1
    t, ok := tgtScan(sc)
    if !ok {
        emsg(v, tgtError)
        return nil, "", false
    }
    // (the rest of the line is the file's name, blanks and all, unless
    // quoted: nothing follows a closing quote)
    sc.Blanks()
    quoted := !sc.AtEnd() && (sc.Peek() == '\'' || sc.Peek() == '"')
    name, ok := fileidArg(sc)
    if !ok {
        noCloseQuote(v)
        return nil, "", false
    }
    if quoted {
        sc.Blanks()
        if !sc.AtEnd() {
            emsg(v, "Invalid operand: "+sc.TabEnd())
            return nil, "", false
        }
    }
    return t, name, true
}

func cmdPut(v *View, s string) (string, bool)  { return putLines(v, s, false) }
func cmdPutd(v *View, s string) (string, bool) { return putLines(v, s, true) }

// putLines: PUT and PUTD (del) [target [fileid]] -- the target's lines
// added to fileid, or to the buffer GET takes them from; PUTD then deletes
// them.
func putLines(v *View, s string, del bool) (string, bool) {
    t, name, ok := putArgs(v, s)
    if !ok {
        return failed()
    }
    name = typedName(v, name)
    rg, ok := rangeOf(v, t)
    if !ok {
        return failed()
    }
    if rg.first > rg.last {
        return emsg(v, "No line(s) to put")
    }
    lines := scopeLines(v, rg)
    if len(lines) == 0 {
        return emsg(v, "No line(s) to put")
    }
    // (PUTD of a read-only file refused before the lines are put: the
    // put file and buffer are not to have lines the file still has)
    if del && v.fd.readonly {
        roRefused = true
        return failed()
    }
    if name != "" {
        f, err := os.OpenFile(name, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0666)
        if err != nil {
            return emsgUTF8(v, "Unable to write '"+name+"'"+errnoText(err))
        }
        // (lines ended as the file's are: SET BFSLINE)
        eol := v.fd.eol
        if eol == "" {
            eol = "\n"
        }
        for _, l := range lines {
            if _, err := f.WriteString(rawLine(v, l) + eol); err != nil {
                f.Close()
                return emsgUTF8(v, "Error writing '"+name+"'"+errnoText(err))
            }
        }
        f.Close()
    } else {
        putBuffer = []string{}
        for _, l := range lines {
            putBuffer = append(putBuffer, toUTF8(v, v.lt(l)))
        }
    }
    n := len(lines)
    if del {
        // (the lines kept for RECOVER in the file's order)
        var gone []string
        for _, l := range lines {
            gone = append(gone, toUTF8(v, v.lt(l)))
        }
        for i := len(lines) - 1; i >= 0; i-- {
            deleteLines(v, lines[i], 1)
        }
        keepForRecover(gone)
        v.fd.alt++
        v.cur = imin(rg.first, eofl(v))
    } else if !v.stay {
        v.cur = rg.last
    }
    w := "copied"
    if del {
        w = "moved"
    }
    to := ""
    if name != "" {
        to = " to '" + name + "'"
    }
    msgUTF8(v, itoa(n)+" line(s) "+w+to)
    return succeed()
}

// cmdGet: GET [fileid [first [count|*]]].
func cmdGet(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    quoted := !sc.AtEnd() && (sc.Peek() == '\'' || sc.Peek() == '"')
    name, ok := fileidArgStop(sc, cs(" "))
    if !ok {
        return noCloseQuote(v)
    }
    name = typedName(v, name)
    if quoted && name == "" {
        return emsg(v, "No file name given")
    }
    w := append([]string{name}, wordList(sc.TabEnd())...)
    var lines []string
    if name != "" {
        first := 1
        if len(w) >= 2 {
            k, ok := number(w[1])
            if !ok || k <= 0 {
                return badOperand(v, w[1])
            }
            first = k
        }
        count := -1
        if len(w) >= 3 && w[2] != "*" {
            k, ok := number(w[2])
            if !ok || k <= 0 {
                return badOperand(v, w[2])
            }
            count = k
        }
        if len(w) > 3 {
            return badOperand(v, w[3])
        }
        r, noeol, ok := readLines(name)
        if !ok {
            return emsgUTF8(v, "File '"+name+"' not found"+lastErrText)
        }
        // (its lines' ends off as a file's are when it is read: CRLF)
        r, _, _ = lineEnds(r, noeol)
        lines = []string{}
        for k, l := range r {
            if k+1 < first {
                continue
            }
            if count >= 0 && len(lines) >= count {
                break
            }
            if utf8Valid(l) {
                lines = append(lines, l)
            } else {
                lines = append(lines, latin1ToUTF8(l))
            }
        }
    } else {
        if putBuffer == nil {
            return emsg(v, "Nothing has been PUT")
        }
        lines = append([]string{}, putBuffer...)
    }
    if len(lines) == 0 {
        return emsg(v, "No lines to get")
    }
    for k := range lines {
        t, ok := fromUTF8(v, lines[k])
        if !ok {
            return emsg(v, "Too many different characters for this file")
        }
        lines[k] = t
    }
    after := imin(v.cur, lastl(v))
    insertLines(v, after, lines, nil)
    v.fd.alt++
    v.cur = after + len(lines)
    return succeed()
}
