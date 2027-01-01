// UPPERCAS, LOWERCAS, SHIFT, REFRESH and REPEAT.

package commands

import (
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

func CmdUppercas(v *editor.View, s string) (string, bool) { return changeCase(v, s, utils.Upper) }

func CmdLowercas(v *editor.View, s string) (string, bool) { return changeCase(v, s, utils.Lower) }

// changeCase: UPPERCAS and LOWERCAS -- fn applied to the target's lines
// (within the zone), or to the marked block (BLOCK).
func changeCase(v *editor.View, s string, fn func(string) string) (string, bool) {
    if r, ok := BlockOperand(s); ok {
        if r == "" {
            return blockApply(v, fn)
        }
        return editor.BadOperand(v, r)
    }
    t, ok := editor.OptTarget(v, s)
    if !ok {
        return editor.Failed()
    }
    rg, ok := editor.RangeOf(v, t)
    if !ok {
        return editor.Failed()
    }
    n := 0
    for _, l := range editor.ScopeLines(v, rg) {
        line := v.Lt(l)
        zr := len(line)
        if v.ZoneR != 0 {
            zr = utils.Imin(v.ZoneR, len(line))
        }
        if v.ZoneL <= zr {
            if editor.ReplaceLine(v, l, utils.Sub(line, 1, v.ZoneL)+fn(utils.Sub(line, v.ZoneL, zr+1))+utils.From(line, zr+1)) {
                n++
            }
        }
    }
    if n > 0 {
        v.Fd.Alt++
    }
    if !v.Stay {
        v.Cur = rg.Stayline
    }
    return editor.Succeed()
}

// CmdShift: SHift Left|Right [n [target]].
func CmdShift(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    a, ok := sc.Many(utils.CsLetters)
    if !ok {
        return editor.MissingOperand(v)
    }
    a = utils.Upper(a)
    var dir string
    if utils.Abbrev(a, "LEFT", 1) {
        dir = "<"
    } else if utils.Abbrev(a, "RIGHT", 1) {
        dir = ">"
    } else {
        return editor.BadOperand(v, a)
    }
    sc.Blanks()
    n := 1
    p := sc.Pos
    if d, ok := sc.Many(utils.CsDigits); ok {
        if k, ok := editor.Number(d); ok {
            if editor.TooFar(v, k) {
                return editor.Failed()
            }
            n = k
        } else {
            sc.Pos = p
        }
    }
    var t *editor.Target
    r, isBlock := BlockOperand(sc.Rest())
    if !isBlock {
        t, ok = editor.TgtOptional(v, sc)
        if !ok {
            return editor.Failed()
        }
    }
    if isBlock {
        if r == "" {
            return blockShift(v, n, dir)
        }
        return editor.BadOperand(v, r)
    }
    rg, ok := editor.RangeOf(v, t)
    if !ok {
        return editor.Failed()
    }
    if n == 0 {
        return editor.Succeed() // (SHIFT LEFT 0: nothing, and no change)
    }
    // (past TRUNC: cut, or spilled onto lines of their own, as SPILL says)
    changed, added, cut := false, 0, false
    for _, l := range editor.ScopeLines(v, rg) {
        l += added
        chg, a, c := editor.FitLine(v, l, ShiftLine(v, v.Lt(l), n, dir))
        changed = changed || chg
        added += a
        cut = cut || c
        if rg.Stayline > l {
            rg.Stayline += a
        }
    }
    if cut {
        editor.Msg(v, "Truncated")
    }
    if changed {
        v.Fd.Alt++
    }
    if !v.Stay {
        v.Cur = rg.Stayline
    }
    return editor.Succeed()
}

func CmdRefresh(v *editor.View, s string) (string, bool) {
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    screen.Invalidate()
    return editor.Succeed()
}

// CmdRepeat: REPeat [target|*].
func CmdRepeat(v *editor.View, s string) (string, bool) {
    last := ""
    has := false
    for _, c := range v.Fd.History {
        if !(IsRepeat(c) || utils.Trim(c) == "=" || utils.Trim(c) == "?") {
            last = c
            has = true
            break
        }
    }
    if !has {
        return editor.Emsg(v, "No command to repeat")
    }
    t, ok := editor.OptTarget(v, s)
    if !ok {
        return editor.Failed()
    }
    r := editor.FindTarget(v, t)
    if r.Rc == 2 {
        return editor.Emsg(v, "Target not found")
    }
    dir := 1
    if r.Line < v.Cur {
        dir = -1
    }
    count := 0
    l := v.Cur
    for l != r.Line {
        l = editor.NextInScope(v, l, dir)
        if l == editor.Tofl(v) || l == editor.Eofl(v) {
            break
        }
        count++
    }
    // (up to the line before the target, as other commands stop -- REPEAT
    // 3 runs on the next two lines; REPEAT alone runs on the next line)
    // (a target past the end: as far as End of File)
    if utils.TrimBoth(s) != "" && !t.Star && r.Line == l && l != editor.Tofl(v) && l != editor.Eofl(v) && count > 0 {
        count--
    }
    // (STAY ON: the line it started on is current after)
    if v.Stay {
        start := v.Cur
        defer func() { v.Cur = utils.Imin(start, editor.Eofl(v)) }()
    }
    for i := 0; i < count; i++ {
        v.Cur = editor.NextInScope(v, v.Cur, dir)
        if v.Cur == editor.Tofl(v) || v.Cur == editor.Eofl(v) {
            if dir > 0 {
                return editor.Emsg(v, "EOF reached")
            }
            return editor.Emsg(v, "TOF reached")
        }
        if _, ok := editor.RunLines(v, last); !ok {
            return editor.Failed()
        }
    }
    // (a target past the end: repeated to End of File, with no message --
    // XEDIT's behavior, checked on a real one)
    return editor.Succeed()
}

func IsRepeat(c string) bool {
    sc := utils.Scan(c)
    sc.Blanks()
    w, ok := sc.Many(utils.CsLetters)
    if !ok {
        return false
    }
    return utils.Abbrev(utils.Upper(w), "REPEAT", 4) // (as the command table has it: REP is REPLACE)
}
