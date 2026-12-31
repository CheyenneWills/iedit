// The commands that change lines: CHANGE, INPUT, ADD, DELETE, ALL,
// COMPRESS and EXPAND, UNDO, REDO and RECOVER.

package commands

import (
    "iedit/internal/editor"
    "iedit/internal/utils"
)

// CmdRecover: RECover [n|*].
func CmdRecover(v *editor.View, s string) (string, bool) {
    if editor.RefuseReadonly(v) {
        return editor.Failed()
    }
    s = utils.TrimBoth(s)
    var n int
    if s == "" {
        n = 1
    } else if s == "*" {
        n = len(editor.RecoverBuf)
    } else {
        x, ok := utils.Integer(s)
        if !ok || x <= 0 {
            return editor.BadOperand(v, s)
        }
        n = x
    }
    if len(editor.RecoverBuf) == 0 {
        return editor.Emsg(v, "No line(s) to recover")
    }
    if n > len(editor.RecoverBuf) {
        n = len(editor.RecoverBuf)
    }
    // (the last n, in the order they were in)
    nw := make([]string, 0, n)
    for _, l := range editor.RecoverBuf[len(editor.RecoverBuf)-n:] {
        nw = append(nw, editor.FromUTF8Or(v, l))
    }
    editor.RecoverBuf = editor.RecoverBuf[:len(editor.RecoverBuf)-n]
    at := utils.Imax(editor.Tofl(v), utils.Imin(v.Cur, editor.Eofl(v))-1) // (within SET RANGE)
    editor.InsertLines(v, at, nw, nil)
    v.Fd.Alt++
    v.Cur = at + 1
    editor.Msg(v, utils.Itoa(n)+" line(s) recovered")
    return editor.Succeed()
}

// CmdUndo: UNDO [n|*].
func CmdUndo(v *editor.View, s string) (string, bool) {
    return editor.UndoRedo(v, s, true)
}

// CmdRedo: REDO [n|*].
func CmdRedo(v *editor.View, s string) (string, bool) {
    return editor.UndoRedo(v, s, false)
}

// CmdChange: CHANGE /old/new/ [target [n [m]]] -- old changed to new in the
// target's lines (n times on each, from the m-th; * for all), within the
// zone, as CASE and ARBCHAR have it.
func CmdChange(v *editor.View, s string) (string, bool) {
    pc, ok := editor.ParseChange(v, s)
    if !ok {
        return editor.Failed()
    }
    s1, s2, t, n, m := pc.S1, pc.S2, pc.T, pc.N, pc.M
    rg, ok := editor.RangeOf(v, t)
    if !ok {
        return editor.Failed()
    }
    total, nlines := 0, 0
    l := rg.First - 1
    last := rg.Last
    truncated := false
    nd := editor.StrTerm(s1)
    nd.Exact = editor.ChangeExact
    for {
        l++
        if l > last {
            break
        }
        if !editor.InScope(v, l) {
            continue
        }
        line := v.Lt(l)
        p := 1
        occ, nchg := 0, 0
        for n == 0 || nchg < n {
            r, ok := editor.StrFind(v, line, nd, p)
            if !ok {
                break
            }
            occ++
            if occ >= m {
                rep := editor.ArbSubst(v, s2, r.Gaps)
                line = editor.UntabAt(v, line, r.Col)
                line = utils.Sub(line, 1, r.Col) + rep + utils.From(line, r.Col+r.N)
                p = r.Col + len(rep)
                nchg++
                if s1 == "" {
                    break
                }
            } else {
                p = r.Col + r.N
            }
            if r.N == 0 {
                p++
            }
        }
        if nchg == 0 {
            continue
        }
        chg, added, cut := editor.FitLine(v, l, line)
        if chg {
            total += nchg
            nlines++
        }
        if cut {
            truncated = true
        }
        if added > 0 {
            if rg.Stayline > l {
                rg.Stayline += added
            }
            l += added
            last += added
        }
    }
    if truncated {
        editor.Msg(v, "Truncated")
    }
    if !v.Stay {
        v.Cur = rg.Stayline
    }
    if total == 0 {
        return editor.Emsg(v, "No line(s) changed")
    }
    v.Fd.Alt++
    if rg.Last > rg.First {
        editor.Msg(v, utils.Itoa(total)+" occurrence(s) changed on "+utils.Itoa(nlines)+" line(s)")
    }
    return editor.Succeed()
}

// CmdAdd: Add [n].
func CmdAdd(v *editor.View, s string) (string, bool) {
    n, ok := editor.CountArg(v, s)
    if !ok {
        return editor.Failed()
    }
    if n == 0 {
        return editor.Succeed()
    }
    if n > editor.MAX_ADD {
        return editor.TooMany(v, n)
    }
    after := utils.Imin(v.Cur, editor.Lastl(v))
    nw := make([]string, n)
    t := editor.MaskText(v, "")
    for i := range nw {
        nw[i] = t
    }
    editor.InsertLines(v, after, nw, nil)
    v.Fd.Alt++
    v.Cursor = editor.FieldCursor(editor.FidL(editor.FkData, after+1), 1)
    return editor.Succeed()
}

// CmdInput: Input [text].
func CmdInput(v *editor.View, s string) (string, bool) {
    if s == "" && v.Fd.Readonly {
        return editor.Emsg(v, editor.RoMessage)
    }
    if s == "" {
        if v.Cur >= editor.Eofl(v) {
            v.Cur = editor.Lastl(v)
        }
        v.Inputmode = "INPUT"
        v.Cmdtext = ""
        editor.Msg(v, "Input mode:")
        return editor.Succeed()
    }
    s, ok := editor.HexOperand(s)
    if !ok {
        return editor.Emsg(v, "Invalid hexadecimal string")
    }
    after := utils.Imin(v.Cur, editor.Lastl(v))
    text := editor.TabExpand(v, editor.MaskText(v, s))
    nw, cut := editor.FitParts(v, text)
    editor.InsertLines(v, after, nw, nil)
    v.Fd.Alt++
    v.Cur = after + len(nw)
    if cut {
        editor.Msg(v, "Truncated")
    }
    return editor.Succeed()
}

// CmdPowerinp: POWerinp.
func CmdPowerinp(v *editor.View, s string) (string, bool) {
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, s)
    }
    if v.Fd.Readonly {
        return editor.Emsg(v, editor.RoMessage)
    }
    if v.Cur >= editor.Eofl(v) {
        v.Cur = editor.Lastl(v)
    }
    v.Inputmode = "POWER"
    v.Cmdtext = ""
    return editor.Succeed()
}

// CmdCompress: COMPress [target|*].
func CmdCompress(v *editor.View, s string) (string, bool) { return editor.CompressExpand(v, s, true) }

// CmdExpand: EXPand [target|*].
func CmdExpand(v *editor.View, s string) (string, bool) { return editor.CompressExpand(v, s, false) }

// CmdDelete: DELete [target].
func CmdDelete(v *editor.View, s string) (string, bool) {
    if r, ok := BlockOperand(s); ok {
        if r == "" {
            return BlockDelete(v, false)
        }
        return editor.BadOperand(v, r)
    }
    sc := utils.Scan(s)
    t, ok := editor.TgtOptional(v, sc)
    if !ok {
        return editor.Failed()
    }
    rg, ok := editor.RangeOf(v, t)
    if !ok {
        return editor.Failed()
    }
    if rg.First > rg.Last {
        return editor.Emsg(v, "No line(s) deleted")
    }
    backward := editor.FindTarget(v, t).Line < v.Cur
    n := 0
    // (deleted from the bottom, in runs; kept for RECOVER in the file's
    // order)
    var gone []string
    for l := rg.First; l <= rg.Last; l++ {
        if editor.InScope(v, l) {
            gone = append(gone, editor.ToUTF8(v, v.Lt(l)))
        }
    }
    l := rg.Last
    for l >= rg.First {
        if !editor.InScope(v, l) {
            l--
            continue
        }
        run := 0
        for l-run >= rg.First && editor.InScope(v, l-run) {
            run++
        }
        editor.DeleteLines(v, l-run+1, run)
        n += run
        l -= run
    }
    if v.Fd.Readonly {
        return editor.Failed() // (refused: nothing kept for RECOVER)
    }
    editor.KeepForRecover(gone)
    if backward {
        v.Cur = editor.NextInScope(v, rg.First, -1)
    }
    v.Fd.Alt++
    editor.Msg(v, utils.Itoa(n)+" line(s) deleted")
    return editor.Succeed()
}

// CmdAll: ALL [target].
func CmdAll(v *editor.View, s string) (string, bool) {
    if utils.Trim(s) == "" {
        for _, l := range v.Fd.Lines {
            l.Sel = 0
        }
        v.DispLo, v.DispHi = 0, 0
        return editor.Succeed()
    }
    sc := utils.Scan(s)
    t, ok := editor.TgtOptional(v, sc)
    if !ok {
        return editor.Failed()
    }
    if t.Kind != editor.TkString {
        return editor.Emsg(v, "ALL needs a string target")
    }
    n, first := 0, 0
    for l := editor.Firstl(v); l <= editor.Lastl(v); l++ {
        if editor.LineMatches(v, l, t.Terms) {
            if n == 0 {
                first = l
            }
            n++
        }
    }
    if n == 0 {
        return editor.Emsg(v, "Target not found") // (the current line as it was)
    }
    for l := editor.Firstl(v); l <= editor.Lastl(v); l++ {
        if editor.LineMatches(v, l, t.Terms) {
            v.Ln(l).Sel = 1
        } else {
            v.Ln(l).Sel = 0
        }
    }
    v.DispLo, v.DispHi = 1, 1
    // (as XEDIT's: the first line that matches is current)
    v.Cur = first
    editor.Msg(v, utils.Itoa(n)+" line(s) selected")
    return editor.Succeed()
}
