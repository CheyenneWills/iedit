// FIND, FINDUP, NFIND, NFINDUP and SCHANGE.

package commands

import (
    "iedit/internal/editor"
    "iedit/internal/utils"
)

// FIND, FINDUP, NFIND, NFINDUP

func CmdFind(v *editor.View, s string) (string, bool)    { return findFamily(v, s, 1, false) }
func CmdFindup(v *editor.View, s string) (string, bool)  { return findFamily(v, s, -1, false) }
func CmdNfind(v *editor.View, s string) (string, bool)   { return findFamily(v, s, 1, true) }
func CmdNfindup(v *editor.View, s string) (string, bool) { return findFamily(v, s, -1, true) }

// findFamily: FIND, FINDUP, NFIND and NFINDUP -- the next line (dir 1) or
// the one before (-1) that begins with text in column 1 (negate:
// that does not); a blank in text matches any character.
func findFamily(v *editor.View, text string, dir int, negate bool) (string, bool) {
    if text == "" {
        return editor.MissingOperand(v)
    }
    text, ok := hexArg(v, text)
    if !ok {
        return editor.Failed()
    }
    for _, l := range editor.SearchOrder(v, dir) {
        if !editor.InScope(v, l) {
            continue
        }
        if findMatches(v, v.Lt(l), text) != negate {
            v.Cur = l
            return editor.Succeed()
        }
    }
    if !v.Stay && !v.Wrap {
        if dir > 0 {
            v.Cur = editor.Eofl(v)
        } else {
            v.Cur = editor.Tofl(v)
        }
    }
    return editor.Emsg(v, "Target not found")
}

// findMatches: does a line begin with text -- in column 1, as XEDIT's
// FIND has it, whatever ZONE and VERIFY are?
func findMatches(v *editor.View, line, text string) bool {
    seg := line
    if v.CaseIgnore {
        seg = utils.Upper(seg)
        text = utils.Upper(text)
    }
    for i := 0; i < len(text); i++ {
        t := text[i]
        c := byte(' ')
        if i < len(seg) {
            c = seg[i]
        }
        if t == ' ' {
            continue
        }
        if t == '_' {
            if c != ' ' {
                return false
            }
            continue
        }
        if c != t {
            return false
        }
    }
    return true
}

// CmdSchangeCmd: SCHANGE typed as a command.
func CmdSchangeCmd(v *editor.View, s string) (string, bool) { return CmdSchange(v, s, "") }

// CmdSchange: SCHANGE [n].
func CmdSchange(v *editor.View, s, cmdline string) (string, bool) {
    t := utils.TrimBoth(s)
    if t == "" {
        t = "6"
    }
    n, ok := editor.Number(t)
    if !ok {
        return editor.BadOperand(v, s)
    }
    if !(1 <= n && n <= 24) {
        return editor.Emsg(v, "Invalid PFkey number")
    }
    c := ""
    if utils.Trim(cmdline) != "" {
        c = cmdline
    } else if v.Sch == nil {
        c = v.Lastlorc
    }
    if c != "" {
        s1, s2, has2, ok := schangeParse(v, c)
        if !ok {
            return editor.Failed()
        }
        v.Lastlorc = c
        v.Sch = &editor.SChange{S1: s1, S2: s2, HasS2: has2, Line: v.Cur, Col: v.Colptr, Len: 0, Chgkey: "PF" + utils.Itoa(n)}
    }
    if v.Sch == nil {
        return editor.Emsg(v, "No CHANGE or CLOCATE subcommand specified")
    }
    return schangeNext(v)
}

// schangeParse is the strings of CHANGE /s1/s2/ or CLOCATE /s1/.
func schangeParse(v *editor.View, c string) (string, string, bool, bool) {
    sc := utils.Scan(c)
    sc.Blanks()
    verb, _ := sc.Many(utils.CsLetters)
    verb = utils.Upper(verb)
    sc.Blanks()
    bad := utils.CsLetters.Union(utils.CsDigits).Union(utils.Cs("*-+:^"))
    if utils.Abbrev(verb, "CLOCATE", 2) {
        d, _ := sc.Move(1)
        if d == "" || bad.Has(d[0]) {
            editor.Emsg(v, "SCHANGE needs CLOCATE /string/")
            return "", "", false, false
        }
        s1 := sc.FindOrEnd(d)
        if s1 == "" {
            editor.MissingOperand(v)
            return "", "", false, false
        }
        s1, ok := editor.HexOperand(s1)
        if !ok {
            editor.Emsg(v, "Invalid hexadecimal string")
            return "", "", false, false
        }
        return s1, "", false, true
    }
    if utils.Abbrev(verb, "CHANGE", 1) {
        d, _ := sc.Move(1)
        if d == "" || bad.Has(d[0]) {
            editor.Emsg(v, "Invalid delimiter for SCHANGE: "+d)
            return "", "", false, false
        }
        s1 := sc.FindOrEnd(d)
        sc.Move(1)
        s2 := sc.FindOrEnd(d)
        if s1 == "" {
            editor.MissingOperand(v)
            return "", "", false, false
        }
        s1, ok1 := editor.HexOperand(s1)
        s2, ok2 := editor.HexOperand(s2)
        if !ok1 || !ok2 {
            editor.Emsg(v, "Invalid hexadecimal string")
            return "", "", false, false
        }
        return s1, s2, true, true
    }
    editor.Emsg(v, "No CHANGE or CLOCATE subcommand specified")
    return "", "", false, false
}

// schangeNext finds the next occurrence after the one found last.
func schangeNext(v *editor.View) (string, bool) {
    p := v.Sch
    for l := p.Line; l <= editor.Lastl(v); l++ {
        if l < editor.Firstl(v) || !editor.InScope(v, l) {
            continue
        }
        c := 1
        if l == p.Line {
            c = p.Col
            if p.Len > 0 {
                c++
            }
        }
        if r, ok := editor.StrFind(v, v.Lt(l), editor.StrTerm(p.S1), c); ok {
            p.Line = l
            p.Col = r.Col
            p.Len = r.N
            v.Colptr = r.Col
            if _, shown := v.Shown[l]; !shown {
                v.Cur = l
            }
            editor.ShowSpan(v, r.Col, r.N)
            v.Cursor = editor.DataCursor(v, l, r.Col)
            if !p.HasS2 {
                editor.Msg(v, "Target "+p.S1+" found")
            } else {
                editor.Msg(v, "String "+p.S1+" found; --- "+p.Chgkey+" set for selective CHANGE")
            }
            return editor.Succeed()
        }
    }
    v.Sch = nil
    return editor.Emsg(v, "Not found")
}

// SchangeChange: the change key: change the occurrence the cursor is
// under.
func SchangeChange(v *editor.View) (string, bool) {
    p := v.Sch
    if !p.HasS2 {
        return editor.Emsg(v, "CHANGE not valid with CLOCATE")
    }
    if p.Len == 0 {
        return editor.Emsg(v, "No string has been found yet")
    }
    if !(v.Aidpos != nil && v.Aidpos[0] == p.Line && v.Aidpos[1] == p.Col) {
        v.Sch = nil
        return editor.Emsg(v, "CHANGE not valid after cursor movement")
    }
    if v.Fd.Readonly {
        return editor.Emsg(v, editor.RoMessage)
    }
    line := v.Lt(p.Line)
    r, ok := editor.StrFind(v, line, editor.StrTerm(p.S1), p.Col)
    if !ok || r.Col != p.Col {
        return editor.Emsg(v, "Not found")
    }
    nw := editor.ArbSubst(v, p.S2, r.Gaps)
    line = editor.UntabAt(v, line, p.Col)
    // (TRUNC and SPILL as CHANGE has them)
    chg, _, cut := editor.FitLine(v, p.Line, utils.Sub(line, 1, p.Col)+nw+utils.From(line, p.Col+r.N))
    if cut {
        editor.Msg(v, "Truncated")
    }
    if chg {
        v.Fd.Alt++
    }
    p.Col += len(nw) - 1
    p.Len = 1
    if v.Aidscr != nil {
        v.Cursor = editor.AbsCursor(v.Aidscr[0], v.Aidscr[1])
    }
    editor.Msg(v, "String "+p.S1+" changed to "+p.S2)
    return editor.Succeed()
}
