// Column commands: these work on the current line at the column pointer
// (Col= on the ID line, | on the scale).
//
//	CLocate coltarget     move the column pointer
//	CFirst / CLAst        to the first / last column of the zone
//	CInsert text          insert text at the column pointer
//	CReplace text         replace text from the column pointer
//	CAppend text          add text to the end of the line
//	CDelete [coltarget]   delete from the column pointer up to the target
//	COVerlay text         overlay from the column pointer
//	Overlay text          the same, from the start of the zone
//	Replace [text]        replace the current line with text
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

// curText is the current line, or fails with a message on Top or End of
// File.
func curText(v *View) (string, bool) {
    if firstl(v) <= v.cur && v.cur <= lastl(v) {
        return v.lt(v.cur), true
    }
    emsg(v, "The current line is Top or End of File")
    return "", false
}

// zoneEnd is the last column of the zone for line.
func zoneEnd(v *View, line string) int {
    if v.zoneR != 0 {
        return v.zoneR
    }
    return imax(len(line), v.zoneL)
}

// colTargetLine is where column target s is, from the column pointer:
// the line and the column.  A string is looked for on the current line,
// and with STREAM ON (the default) on the lines after it (before it,
// backward) to the end (top) of the file or range, and round with WRAP
// ON if wrap allows.
func colTargetLine(v *View, s string, wrap bool) (int, int, bool) {
    tgtCodec = v.codec
    // (XEDIT's behavior: Top and End of File take column targets too:
    // an empty line, the column pointer as free as on any, a string
    // looked for in the lines after it)
    line := ""
    if firstl(v) <= v.cur && v.cur <= lastl(v) {
        line = v.lt(v.cur)
    }
    col := func(n int) (int, bool) { return checkCol(v, line, n) }
    sc := scan(s)
    sc.Blanks()
    if sc.Match(":") {
        d, _ := sc.Many(csDigits)
        n, ok := number(d)
        sc.Blanks()
        if !ok || !sc.AtEnd() {
            emsg(v, "Invalid column target: "+s)
            return 0, 0, false
        }
        c, ok := col(n)
        return v.cur, c, ok
    }
    // (* and +*: one column right of the zone, -*: one left; a
    // sign may have blanks after it: + 3, - *)
    p0 := sc.Pos
    dir, signed := 1, false
    if sc.Match("-") {
        dir, signed = -1, true
    } else if sc.Match("+") {
        signed = true
    }
    if signed {
        sc.Blanks()
    }
    if sc.Match("*") {
        sc.Blanks()
        if sc.AtEnd() {
            if dir < 0 {
                return v.cur, v.zoneL - 1, true
            }
            return v.cur, zoneEnd(v, line) + 1, true
        }
        sc.Pos = p0
        dir, signed = 1, false
    }
    if d, ok := sc.Many(csDigits); ok {
        if n, ok := number(d); ok {
            sc.Blanks()
            if !sc.AtEnd() {
                emsg(v, "Invalid column target: "+s)
                return 0, 0, false
            }
            c, ok := col(v.colptr + dir*n)
            return v.cur, c, ok
        }
    }
    if tgtNot(sc) {
        emsg(v, "Negated column targets are not supported yet")
        return 0, 0, false
    }
    delim, ok := sc.Move(1)
    if !ok {
        missingOperand(v)
        return 0, 0, false
    }
    var nd Needle
    if tgtRxchar != "" && delim == tgtRxchar {
        rx, ok := tgtRegex(sc)
        if !ok {
            emsg(v, "Invalid regular expression")
            return 0, 0, false
        }
        nd.rx = rx
    } else {
        nd.s = sc.UptoOrEnd(cs(delim))
        sc.Match(delim)
        if nd.s, ok = hexOperand(nd.s); !ok {
            emsg(v, "Invalid hexadecimal string")
            return 0, 0, false
        }
    }
    if dir > 0 {
        if r, ok := strFind(v, line, nd, v.colptr+1); ok {
            return v.cur, r.col, true
        }
    } else {
        best := 0
        for _, r := range strFindAll(v, line, nd) {
            if r < v.colptr {
                best = r
            }
        }
        if best > 0 {
            return v.cur, best, true
        }
    }
    if v.stream {
        // on to the end (top) of the file or range, round with WRAP ON
        for _, l := range searchOrder(v, dir) {
            if !inScope(v, l) || l == v.cur && !wrap {
                continue
            }
            if !wrap && (dir > 0 && l < v.cur || dir < 0 && l > v.cur) {
                break
            }
            t := v.lt(l)
            c := 0
            if dir > 0 {
                if r, ok := strFind(v, t, nd, 1); ok {
                    c = r.col
                }
            } else if all := strFindAll(v, t, nd); len(all) > 0 {
                c = all[len(all)-1]
            }
            if c > 0 {
                if dir > 0 && l <= v.cur || dir < 0 && l >= v.cur {
                    msg(v, "Wrapped ....")
                }
                return l, c, true
            }
        }
    }
    emsg(v, "Target not found")
    return 0, 0, false
}

// strFindAll is every column where nd is found in line.
func strFindAll(v *View, line string, nd Needle) []int {
    var cols []int
    c := 1
    for {
        // (an empty string is found at every place: none past the line)
        if c > len(line)+1 {
            return cols
        }
        r, ok := strFind(v, line, nd, c)
        if !ok || r.col < c {
            return cols
        }
        cols = append(cols, r.col)
        c = r.col + 1
    }
}

// checkCol: may the column pointer go to column n?  XEDIT's behavior:
// from the zone's left column to one past its right one -- or, with ZONE
// n *, up to one past the truncation column (with TRUNC *, as far as you
// like), however long the line.
func checkCol(v *View, line string, n int) (int, bool) {
    most := 0 // (0: no limit)
    switch {
    case v.zoneR != 0:
        most = v.zoneR + 1
    case v.trunc != 0:
        most = v.trunc + 1
    }
    if v.zoneL <= n && (most == 0 || n <= most) {
        if tooFar(v, n) {
            return 0, false
        }
        return n, true
    }
    emsg(v, "Column "+itoa(n)+" is outside the zone")
    return 0, false
}

// colText is a column command's operand (with SET HEX ON, X'hh...' as
// the characters: hexArg).
func colText(v *View, s string) (string, bool) {
    if s == "" {
        missingOperand(v)
        return "", false
    }
    return hexArg(v, s)
}

// hexArg is string operand s, but with SET HEX ON one written X'hh...'
// is those characters, as XEDIT has every string operand; fails (said)
// if its digits are not pairs of hexadecimal digits.
func hexArg(v *View, s string) (string, bool) {
    t := trimBoth(s)
    d, ok := hexOperand(t)
    if !ok {
        emsg(v, "Invalid hexadecimal string: "+t)
        return "", false
    }
    if d != t {
        return d, true
    }
    return s, true
}

// setCur replaces the current line with line (respecting TRUNC and SPILL).
func setCur(v *View, line string) (string, bool) {
    fit, cut := fitParts(v, line)
    if cut {
        msg(v, "Truncated")
    }
    // (spilled onto lines of their own, it is a change even if the line
    // itself comes out the same)
    if replaceLine(v, v.cur, fit[0]) || len(fit) > 1 {
        v.fd.alt++
    }
    if len(fit) > 1 {
        insertLines(v, v.cur, fit[1:], nil)
    }
    return succeed()
}

func cmdClocate(v *View, s string) (string, bool) {
    l, c, ok := colTargetLine(v, s, true)
    if !ok {
        return failed()
    }
    v.cur, v.colptr = l, c
    return succeed()
}

func cmdCfirst(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, trimBoth(s))
    }
    if _, ok := curText(v); !ok {
        return failed()
    }
    v.colptr = v.zoneL
    return succeed()
}

func cmdClast(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, trimBoth(s))
    }
    t, ok := curText(v)
    if !ok {
        return failed()
    }
    v.colptr = zoneEnd(v, t)
    return succeed()
}

// colAtZero: the column pointer is at column 0 (CLOCATE -* with the
// left zone at 1): CINSERT, CREPLACE and COVERLAY change nothing there,
// and fail (XEDIT's behavior).
func colAtZero(v *View) bool {
    return v.colptr < 1
}

// colEdit is CINSERT, CREPLACE and COVERLAY: text s (the operand, which
// must be there) put in the current line at the column pointer as edit
// makes the new line from the line, s and the column.
func colEdit(v *View, s string, edit func(line, s string, c int) string) (string, bool) {
    s, ok := colText(v, s)
    if !ok {
        return failed()
    }
    line, ok := curText(v)
    if !ok {
        return failed()
    }
    if colAtZero(v) {
        return emsg(v, "No line(s) changed")
    }
    return setCur(v, edit(line, s, v.colptr))
}

// cmdCinsert: CINSERT text -- text put in the current line at the column
// pointer, what was there moved right.
func cmdCinsert(v *View, s string) (string, bool) {
    return colEdit(v, s, func(line, s string, c int) string {
        line = untabAt(v, line, c) // (inside a tab: at that column still)
        return left(line, c-1) + s + from(line, c)
    })
}

// cmdCreplace: CREPLACE text -- text put over the current line at the
// column pointer.
func cmdCreplace(v *View, s string) (string, bool) {
    return colEdit(v, s, func(line, s string, c int) string {
        // (a tab replaced in part is blanks first)
        for p := c; p < c+len(s); p++ {
            line = untabCover(v, line, p)
        }
        line = untabAt(v, line, c+len(s))
        return left(line, c-1) + s + from(line, c+len(s))
    })
}

func cmdCappend(v *View, s string) (string, bool) {
    s, ok := colText(v, s)
    if !ok {
        return failed()
    }
    line, ok := curText(v)
    if !ok {
        return failed()
    }
    v.colptr = len(line) + 1
    return setCur(v, line+s)
}

// cmdCdelete: CDELETE [n|*|coltarget] -- characters taken out of the current
// line from the column pointer (one, n, to the end, or up to a column
// target).
func cmdCdelete(v *View, s string) (string, bool) {
    line, ok := curText(v)
    if !ok {
        return failed()
    }
    c := v.colptr
    var e int
    if trim(s) == "" {
        e = c + 1
    } else {
        var l int
        l, e, ok = colTargetLine(v, s, false)
        if !ok {
            return failed()
        }
        if l != v.cur {
            return cdeleteLines(v, l, e)
        }
    }
    back := e < c
    if back {
        c, e = e, c
    }
    // (from column c to e, not including it: c may be left of the zone,
    // -*; a column 0 is not the end of the line here)
    if c > 1 && c <= len(line) {
        line = untabAt(v, line, c)
    }
    if e > 1 && e <= len(line) {
        line = untabAt(v, line, e)
    }
    a := ""
    if c > 1 {
        a = sub(line, 1, imin(c, len(line)+1))
    }
    rest := ""
    if e <= len(line) {
        rest = from(line, imax(e, 1))
    }
    r, ok := setCur(v, a+rest)
    if ok && back {
        // (backward: the column pointer stays on the character it was
        // on, which is now where the deleting began)
        v.colptr = imax(c, v.zoneL-1)
    }
    return r, ok
}

// overlayText overlays text on line from column c: blanks leave what is
// there, _ puts a blank (unless plain).
func overlayText(v *View, line, text string, c int, plain bool) string {
    // (a tab written over in part is blanks first)
    for i := 0; i < len(text); i++ {
        if text[i] != ' ' {
            line = untabCover(v, line, c+i)
        }
    }
    b := []byte(left(line, imax(len(line), c+len(text)-1)))
    for i := 0; i < len(text); i++ {
        x := text[i]
        if x == ' ' {
            continue
        }
        if x == '_' && !plain {
            x = ' '
        }
        if c+i-1 >= 0 && c+i-1 < len(b) {
            b[c+i-1] = x
        }
    }
    return string(b)
}

func cmdCoverlay(v *View, s string) (string, bool) {
    return colEdit(v, s, func(line, s string, c int) string {
        return overlayText(v, line, s, c, false)
    })
}

func cmdOverlay(v *View, s string) (string, bool) {
    s, ok := colText(v, s)
    if !ok {
        return failed()
    }
    line, ok := curText(v)
    if !ok {
        return failed()
    }
    return setCur(v, overlayText(v, line, s, v.zoneL, false))
}

func cmdReplace(v *View, s string) (string, bool) {
    if _, ok := curText(v); !ok {
        return failed()
    }
    s, ok := hexArg(v, s)
    if !ok {
        return failed()
    }
    return setCur(v, maskText(v, s))
}

// cdeleteLines: CDELETE to column e of line l, another line (STREAM ON):
// from the column pointer to there, the lines between too, what is left
// of the two lines one line.
func cdeleteLines(v *View, l, e int) (string, bool) {
    a, b, ca, cb := v.cur, l, v.colptr, e
    if l < v.cur {
        a, b, ca, cb = l, v.cur, e, v.colptr
    }
    first, last := untabAt(v, v.lt(a), ca), untabAt(v, v.lt(b), cb)
    head, ok := subOK(first, 1, ca)
    if !ok {
        head = first
    }
    v.cur, v.colptr = a, ca
    deleteLines(v, a+1, b-a)
    alt := v.fd.alt
    if _, ok := setCur(v, head+from(last, cb)); !ok {
        return failed()
    }
    if v.fd.alt == alt && b > a {
        v.fd.alt++ // (lines deleted, the current one as it was)
    }
    msg(v, itoa(b-a)+" line(s) deleted")
    return succeed()
}
