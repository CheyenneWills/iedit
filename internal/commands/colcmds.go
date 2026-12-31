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

package commands

import (
    "iedit/internal/editor"
    "iedit/internal/utils"
)

// curText is the current line, or fails with a message on Top or End of
// File.
func curText(v *editor.View) (string, bool) {
    if editor.Firstl(v) <= v.Cur && v.Cur <= editor.Lastl(v) {
        return v.Lt(v.Cur), true
    }
    editor.Emsg(v, "The current line is Top or End of File")
    return "", false
}

// zoneEnd is the last column of the zone for line.
func zoneEnd(v *editor.View, line string) int {
    if v.ZoneR != 0 {
        return v.ZoneR
    }
    return utils.Imax(len(line), v.ZoneL)
}

// colTargetLine is where column target s is, from the column pointer:
// the line and the column.  A string is looked for on the current line,
// and with STREAM ON (the default) on the lines after it (before it,
// backward) to the end (top) of the file or range, and round with WRAP
// ON if wrap allows; only in lines in the scope.
func colTargetLine(v *editor.View, s string, wrap bool) (int, int, bool) {
    editor.TgtCodec = v.Codec
    // (XEDIT's behavior: Top and End of File take column targets too:
    // an empty line, the column pointer as free as on any, a string
    // looked for in the lines after it)
    line := ""
    if editor.Firstl(v) <= v.Cur && v.Cur <= editor.Lastl(v) {
        line = v.Lt(v.Cur)
    }
    col := func(n int) (int, bool) { return checkCol(v, n) }
    sc := utils.Scan(s)
    sc.Blanks()
    if sc.Match(":") {
        d, _ := sc.Many(utils.CsDigits)
        n, ok := editor.Number(d)
        sc.Blanks()
        if !ok || !sc.AtEnd() {
            editor.Emsg(v, "Invalid column target: "+s)
            return 0, 0, false
        }
        c, ok := col(n)
        return v.Cur, c, ok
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
                return v.Cur, v.ZoneL - 1, true
            }
            return v.Cur, zoneEnd(v, line) + 1, true
        }
        sc.Pos = p0
        dir, signed = 1, false
    }
    if d, ok := sc.Many(utils.CsDigits); ok {
        if n, ok := editor.Number(d); ok {
            sc.Blanks()
            if !sc.AtEnd() {
                editor.Emsg(v, "Invalid column target: "+s)
                return 0, 0, false
            }
            c, ok := col(v.Colptr + dir*n)
            return v.Cur, c, ok
        }
    }
    if editor.TgtNot(sc) {
        editor.Emsg(v, "Negated column targets are not supported yet")
        return 0, 0, false
    }
    delim, ok := sc.Move(1)
    if !ok {
        editor.MissingOperand(v)
        return 0, 0, false
    }
    var nd editor.Needle
    if editor.TgtRxchar != "" && delim == editor.TgtRxchar {
        rx, ok := editor.TgtRegex(sc)
        if !ok {
            editor.Emsg(v, "Invalid regular expression")
            return 0, 0, false
        }
        nd.Rx = rx
    } else {
        nd.S = sc.UptoOrEnd(utils.Cs(delim))
        sc.Match(delim)
        if nd.S, ok = editor.HexOperand(nd.S); !ok {
            editor.Emsg(v, "Invalid hexadecimal string")
            return 0, 0, false
        }
    }
    // (a string is not found in a line outside the scope -- SCOPE
    // DISPLAY: one not shown -- the current line either)
    if c := colFindCur(v, line, nd, dir); c > 0 && editor.InScope(v, v.Cur) {
        return v.Cur, c, true
    }
    if v.Stream {
        if l, c := colFindOn(v, nd, dir, wrap); c > 0 {
            return l, c, true
        }
    }
    editor.Emsg(v, "Target not found")
    return 0, 0, false
}

// colFindOn: STREAM ON, nd looked for in the lines after the current
// one (before it, dir -1), those in the scope, to the end (top) of the
// file or range, round with WRAP ON if wrap allows: the line and column
// of the first found (the last in its line, backward); 0, 0 if none is.
func colFindOn(v *editor.View, nd editor.Needle, dir int, wrap bool) (int, int) {
    for _, l := range editor.SearchOrder(v, dir) {
        if !editor.InScope(v, l) || l == v.Cur && !wrap {
            continue
        }
        if !wrap && (dir > 0 && l < v.Cur || dir < 0 && l > v.Cur) {
            break
        }
        t := v.Lt(l)
        c := 0
        if dir > 0 {
            if r, ok := editor.StrFind(v, t, nd, 1); ok {
                c = r.Col
            }
        } else if all := strFindAll(v, t, nd); len(all) > 0 {
            c = all[len(all)-1]
        }
        if c > 0 {
            if dir > 0 && l <= v.Cur || dir < 0 && l >= v.Cur {
                editor.Msg(v, "Wrapped ....")
            }
            return l, c
        }
    }
    return 0, 0
}

// colFindCur is where nd is in the current line (line) from the column
// pointer, forward or back (dir), or 0.
func colFindCur(v *editor.View, line string, nd editor.Needle, dir int) int {
    if dir > 0 {
        if r, ok := editor.StrFind(v, line, nd, v.Colptr+1); ok {
            return r.Col
        }
        return 0
    }
    best := 0
    for _, r := range strFindAll(v, line, nd) {
        if r < v.Colptr {
            best = r
        }
    }
    return best
}

// strFindAll is every column where nd is found in line.
func strFindAll(v *editor.View, line string, nd editor.Needle) []int {
    var cols []int
    c := 1
    for {
        // (an empty string is found at every place: none past the line)
        if c > len(line)+1 {
            return cols
        }
        r, ok := editor.StrFind(v, line, nd, c)
        if !ok || r.Col < c {
            return cols
        }
        cols = append(cols, r.Col)
        c = r.Col + 1
    }
}

// checkCol: may the column pointer go to column n?  XEDIT's behavior:
// from the zone's left column to one past its right one -- or, with ZONE
// n *, up to one past the truncation column (with TRUNC *, as far as you
// like), however long the line.
func checkCol(v *editor.View, n int) (int, bool) {
    most := 0 // (0: no limit)
    switch {
    case v.ZoneR != 0:
        most = v.ZoneR + 1
    case v.Trunc != 0:
        most = v.Trunc + 1
    }
    if v.ZoneL <= n && (most == 0 || n <= most) {
        if editor.TooFar(v, n) {
            return 0, false
        }
        return n, true
    }
    editor.Emsg(v, "Column "+utils.Itoa(n)+" is outside the zone")
    return 0, false
}

// colText is a column command's operand (with SET HEX ON, X'hh...' as
// the characters: hexArg).
func colText(v *editor.View, s string) (string, bool) {
    if s == "" {
        editor.MissingOperand(v)
        return "", false
    }
    return hexArg(v, s)
}

// hexArg is string operand s, but with SET HEX ON one written X'hh...'
// is those characters, as XEDIT has every string operand; fails (said)
// if its digits are not pairs of hexadecimal digits.
func hexArg(v *editor.View, s string) (string, bool) {
    t := utils.TrimBoth(s)
    d, ok := editor.HexOperand(t)
    if !ok {
        editor.Emsg(v, "Invalid hexadecimal string: "+t)
        return "", false
    }
    if d != t {
        return d, true
    }
    return s, true
}

// setCur replaces the current line with line (respecting TRUNC and SPILL).
func setCur(v *editor.View, line string) (string, bool) {
    fit, cut := editor.FitParts(v, line)
    if cut {
        editor.Msg(v, "Truncated")
    }
    // (spilled onto lines of their own, it is a change even if the line
    // itself comes out the same)
    if editor.ReplaceLine(v, v.Cur, fit[0]) || len(fit) > 1 {
        v.Fd.Alt++
    }
    if len(fit) > 1 {
        editor.InsertLines(v, v.Cur, fit[1:], nil)
    }
    return editor.Succeed()
}

func CmdClocate(v *editor.View, s string) (string, bool) {
    l, c, ok := colTargetLine(v, s, true)
    if !ok {
        return editor.Failed()
    }
    v.Cur, v.Colptr = l, c
    return editor.Succeed()
}

func CmdCfirst(v *editor.View, s string) (string, bool) {
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    if _, ok := curText(v); !ok {
        return editor.Failed()
    }
    v.Colptr = v.ZoneL
    return editor.Succeed()
}

func CmdClast(v *editor.View, s string) (string, bool) {
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    t, ok := curText(v)
    if !ok {
        return editor.Failed()
    }
    v.Colptr = zoneEnd(v, t)
    return editor.Succeed()
}

// colAtZero: the column pointer is at column 0 (CLOCATE -* with the
// left zone at 1): CINSERT, CREPLACE and COVERLAY change nothing there,
// and fail (XEDIT's behavior).
func colAtZero(v *editor.View) bool {
    return v.Colptr < 1
}

// colEdit is CINSERT, CREPLACE and COVERLAY: text s (the operand, which
// must be there) put in the current line at the column pointer as edit
// makes the new line from the line, s and the column.
func colEdit(v *editor.View, s string, edit func(line, s string, c int) string) (string, bool) {
    s, ok := colText(v, s)
    if !ok {
        return editor.Failed()
    }
    line, ok := curText(v)
    if !ok {
        return editor.Failed()
    }
    if colAtZero(v) {
        return editor.Emsg(v, "No line(s) changed")
    }
    return setCur(v, edit(line, s, v.Colptr))
}

// CmdCinsert: CINSERT text -- text put in the current line at the column
// pointer, what was there moved right.
func CmdCinsert(v *editor.View, s string) (string, bool) {
    return colEdit(v, s, func(line, s string, c int) string {
        line = editor.UntabAt(v, line, c) // (inside a tab: at that column still)
        return utils.Left(line, c-1) + s + utils.From(line, c)
    })
}

// CmdCreplace: CREPLACE text -- text put over the current line at the
// column pointer.
func CmdCreplace(v *editor.View, s string) (string, bool) {
    return colEdit(v, s, func(line, s string, c int) string {
        // (a tab replaced in part is blanks first)
        for p := c; p < c+len(s); p++ {
            line = editor.UntabCover(v, line, p)
        }
        line = editor.UntabAt(v, line, c+len(s))
        return utils.Left(line, c-1) + s + utils.From(line, c+len(s))
    })
}

func CmdCappend(v *editor.View, s string) (string, bool) {
    s, ok := colText(v, s)
    if !ok {
        return editor.Failed()
    }
    line, ok := curText(v)
    if !ok {
        return editor.Failed()
    }
    v.Colptr = len(line) + 1
    return setCur(v, line+s)
}

// CmdCdelete: CDELETE [n|*|coltarget] -- characters taken out of the current
// line from the column pointer (one, n, to the end, or up to a column
// target).
func CmdCdelete(v *editor.View, s string) (string, bool) {
    line, ok := curText(v)
    if !ok {
        return editor.Failed()
    }
    c := v.Colptr
    var e int
    if utils.Trim(s) == "" {
        e = c + 1
    } else {
        var l int
        l, e, ok = colTargetLine(v, s, false)
        if !ok {
            return editor.Failed()
        }
        if l != v.Cur {
            return CdeleteLines(v, l, e)
        }
    }
    back := e < c
    if back {
        c, e = e, c
    }
    // (from column c to e, not including it: c may be left of the zone,
    // -*; a column 0 is not the end of the line here)
    if c > 1 && c <= len(line) {
        line = editor.UntabAt(v, line, c)
    }
    if e > 1 && e <= len(line) {
        line = editor.UntabAt(v, line, e)
    }
    a := ""
    if c > 1 {
        a = utils.Sub(line, 1, utils.Imin(c, len(line)+1))
    }
    rest := ""
    if e <= len(line) {
        rest = utils.From(line, utils.Imax(e, 1))
    }
    r, ok := setCur(v, a+rest)
    if ok && back {
        // (backward: the column pointer stays on the character it was
        // on, which is now where the deleting began)
        v.Colptr = utils.Imax(c, v.ZoneL-1)
    }
    return r, ok
}

// overlayText overlays text on line from column c: blanks leave what is
// there, _ puts a blank (unless plain).
func overlayText(v *editor.View, line, text string, c int, plain bool) string {
    // (a tab written over in part is blanks first)
    for i := 0; i < len(text); i++ {
        if text[i] != ' ' {
            line = editor.UntabCover(v, line, c+i)
        }
    }
    b := []byte(utils.Left(line, utils.Imax(len(line), c+len(text)-1)))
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

func CmdCoverlay(v *editor.View, s string) (string, bool) {
    return colEdit(v, s, func(line, s string, c int) string {
        return overlayText(v, line, s, c, false)
    })
}

func CmdOverlay(v *editor.View, s string) (string, bool) {
    s, ok := colText(v, s)
    if !ok {
        return editor.Failed()
    }
    line, ok := curText(v)
    if !ok {
        return editor.Failed()
    }
    return setCur(v, overlayText(v, line, s, v.ZoneL, false))
}

func CmdReplace(v *editor.View, s string) (string, bool) {
    if _, ok := curText(v); !ok {
        return editor.Failed()
    }
    s, ok := hexArg(v, s)
    if !ok {
        return editor.Failed()
    }
    return setCur(v, editor.MaskText(v, s))
}

// CdeleteLines: CDELETE to column e of line l, another line (STREAM ON):
// from the column pointer to there, the lines between too, what is left
// of the two lines one line.  Lines outside the scope (SCOPE DISPLAY:
// those not shown) are not deleted: they stay, after the joined line.
func CdeleteLines(v *editor.View, l, e int) (string, bool) {
    a, b, ca, cb := v.Cur, l, v.Colptr, e
    if l < v.Cur {
        a, b, ca, cb = l, v.Cur, e, v.Colptr
    }
    first, last := editor.UntabAt(v, v.Lt(a), ca), editor.UntabAt(v, v.Lt(b), cb)
    head, ok := utils.SubOK(first, 1, ca)
    if !ok {
        head = first
    }
    v.Cur, v.Colptr = a, ca
    // (from the last up: each deleted moves those after it)
    gone := 0
    for k := b; k > a; k-- {
        if editor.InScope(v, k) {
            editor.DeleteLines(v, k, 1)
            gone++
        }
    }
    alt := v.Fd.Alt
    if _, ok := setCur(v, head+utils.From(last, cb)); !ok {
        return editor.Failed()
    }
    if v.Fd.Alt == alt && gone > 0 {
        v.Fd.Alt++ // (lines deleted, the current one as it was)
    }
    editor.Msg(v, utils.Itoa(gone)+" line(s) deleted")
    return editor.Succeed()
}
