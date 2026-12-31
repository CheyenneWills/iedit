// COPY, MOVE, DUPLICAT, SPLIT, JOIN and SPLTJOIN.

package commands

import (
    "strings"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

// twoTargets parses "target1 target2" (COPY, MOVE).
func twoTargets(v *editor.View, s string) (*editor.Target, *editor.Target, bool) {
    sc := utils.Scan(s)
    t1, t2, ok := editor.TgtTwo(v, sc)
    if !ok {
        return nil, nil, false
    }
    if !sc.AtEnd() {
        editor.BadOperand(v, sc.TabEnd())
        return nil, nil, false
    }
    return t1, t2, true
}

func CmdCopy(v *editor.View, s string) (string, bool) { return copyOrMove(v, s, "COPY") }

func CmdMove(v *editor.View, s string) (string, bool) { return copyOrMove(v, s, "MOVE") }

// copyOrMove: COPY and MOVE (which says which) -- the lines of the first
// target, those in the scope, put after the line of the second; or the
// marked block (COPY BLOCK, MOVE BLOCK).
func copyOrMove(v *editor.View, s, which string) (string, bool) {
    if editor.RefuseReadonly(v) {
        return editor.Failed()
    }
    if r, ok := BlockOperand(s); ok {
        return BlockCopy(v, r, which)
    }
    t1, t2, ok := twoTargets(v, s)
    if !ok {
        return editor.Failed()
    }
    rg, ok := editor.RangeOf(v, t1)
    if !ok {
        return editor.Failed()
    }
    if rg.First > rg.Last {
        return editor.Emsg(v, "No line(s) to "+utils.Lower(which))
    }
    d := editor.FindTarget(v, t2)
    if d.Rc == 2 {
        return editor.Emsg(v, "Target not found")
    }
    dl := utils.Imin(d.Line, editor.Lastl(v))
    // (the lines in the scope only: with SCOPE DISPLAY, those shown)
    runs := editor.ScopeRuns(v, rg)
    if len(runs) == 0 {
        return editor.Emsg(v, "No line(s) to "+utils.Lower(which))
    }
    n := 0
    for _, r := range runs {
        n += r[1] - r[0] + 1
    }
    // (STAY ON: the current line goes with the lines moved if it is one
    // of them -- its place among them -- else it stays)
    movedAt := -1
    {
        k := 0
        for _, r := range runs {
            if r[0] <= v.Cur && v.Cur <= r[1] {
                movedAt = k + v.Cur - r[0]
            }
            k += r[1] - r[0] + 1
        }
    }
    var first int
    if which == "COPY" {
        var texts []string
        var sels []int
        for _, r := range runs {
            texts = append(texts, editor.LineTexts(v, r[0], r[1])...)
            sels = append(sels, editor.LineSels(v, r[0], r[1])...)
        }
        editor.InsertLines(v, dl, texts, sels)
        first = dl + 1
    } else {
        f, ok := editor.MoveRuns(v, runs, dl)
        if !ok {
            return editor.Emsg(v, "Cannot move lines into themselves")
        }
        first = f
    }
    v.Fd.Alt++
    // (STAY OFF: the last line moved or copied current; STAY ON: COPY
    // leaves the current line where it is -- the same line -- and MOVE
    // too, unless it moved it)
    switch {
    case !v.Stay:
        v.Cur = first + n - 1
    case which == "MOVE" && movedAt >= 0:
        v.Cur = first + movedAt
    }
    w := "moved"
    if which == "COPY" {
        w = "copied"
    }
    editor.Msg(v, utils.Itoa(n)+" line(s) "+w)
    return editor.Succeed()
}

// CmdDuplicat: DUPlicat [n [target]].
func CmdDuplicat(v *editor.View, s string) (string, bool) {
    if editor.RefuseReadonly(v) {
        return editor.Failed()
    }
    sc := utils.Scan(s)
    sc.Blanks()
    n := 1
    p := sc.Pos
    if d, ok := sc.Many(utils.CsDigits); ok {
        if k, ok := editor.Number(d); ok {
            n = k
        } else {
            sc.Pos = p
        }
    }
    t, ok := editor.TgtOptional(v, sc)
    if !ok {
        return editor.Failed()
    }
    rg, ok := editor.RangeOf(v, t)
    if !ok {
        return editor.Failed()
    }
    if rg.First > rg.Last {
        return editor.Emsg(v, "No line(s) to duplicate")
    }
    // (the lines in the scope only: with SCOPE DISPLAY, those shown)
    var texts []string
    var sels []int
    end := 0 // (the copies go after the last of them)
    for _, r := range editor.ScopeRuns(v, rg) {
        texts = append(texts, editor.LineTexts(v, r[0], r[1])...)
        sels = append(sels, editor.LineSels(v, r[0], r[1])...)
        end = r[1]
    }
    if len(texts) == 0 {
        return editor.Emsg(v, "No line(s) to duplicate")
    }
    if n*len(texts) > editor.MAX_ADD {
        return editor.TooMany(v, n*len(texts))
    }
    if n == 0 {
        return editor.Succeed() // (DUPLICAT 0: nothing, and no change)
    }
    var alltexts []string
    var allsels []int
    for i := 0; i < n; i++ {
        alltexts = append(alltexts, texts...)
        allsels = append(allsels, sels...)
    }
    editor.InsertLines(v, end, alltexts, allsels)
    v.Fd.Alt++
    if !v.Stay {
        v.Cur = end + n*len(texts)
    }
    return editor.Succeed()
}

// SPLIT, JOIN, SPLTJOIN

// cursorPos is the file line and column the cursor was on.
func cursorPos(v *editor.View) ([]int, bool) {
    if v.Aidpos != nil && v.Aidpos[1] != 0 && editor.Firstl(v) <= v.Aidpos[0] && v.Aidpos[0] <= editor.Lastl(v) {
        return v.Aidpos, true
    }
    editor.Emsg(v, "The cursor is not on a line of the file")
    return nil, false
}

// sjOp is a SPLIT or JOIN operand: a column, or a string.
type sjOp struct {
    kind  string // "COL" or "STR"
    col   int
    str   string
    after bool
}

type sjArgs struct {
    aligned bool
    line    int
    ops     []sjOp
    cursor  bool
}

// splitJoinArgs parses the operands of SPLIT or JOIN.
func splitJoinArgs(v *editor.View, s string, join bool) (*sjArgs, bool) {
    aligned := false
    where := ""
    after := false
    var ops []sjOp
    sc := utils.Scan(s)
    for {
        sc.Blanks()
        if sc.AtEnd() {
            break
        }
        if utils.CsDigits.Has(sc.Peek()) {
            d, _ := sc.Many(utils.CsDigits)
            c, _ := editor.Number(d)
            if editor.TooFar(v, c) {
                return nil, false
            }
            ops = append(ops, sjOp{kind: "COL", col: c})
            continue
        }
        if utils.CsLetters.Has(sc.Peek()) {
            w, _ := sc.Many(utils.CsLetters)
            uw := utils.Upper(w)
            if utils.Abbrev(uw, "ALIGNED", 2) {
                aligned = true
                continue
            }
            if utils.Abbrev(uw, "COLUMN", 1) {
                where = "COLUMN"
                continue
            }
            if utils.Abbrev(uw, "CURSOR", 3) {
                where = "CURSOR"
                continue
            }
            if !join && (strings.HasPrefix("BEFORE", uw) || strings.HasPrefix("AFTER", uw)) {
                after = uw[0] == 'A'
                sc.Blanks()
                if sc.AtEnd() || utils.CsLetters.Union(utils.CsDigits).Has(sc.Peek()) {
                    editor.MissingOperand(v)
                    return nil, false
                }
            } else {
                editor.BadOperand(v, w)
                return nil, false
            }
        }
        d, _ := sc.Move(1)
        ops = append(ops, sjOp{kind: "STR", str: sc.FindOrEnd(d), after: after})
        sc.Move(1)
        after = false
    }
    if where != "" && len(ops) > 0 {
        editor.BadOperand(v, s)
        return nil, false
    }
    if where == "CURSOR" {
        p, ok := cursorPos(v)
        if !ok {
            return nil, false
        }
        return &sjArgs{aligned, p[0], []sjOp{{kind: "COL", col: p[1]}}, true}, true
    }
    if !(editor.Firstl(v) <= v.Cur && v.Cur <= editor.Lastl(v)) {
        editor.Emsg(v, "The current line is Top or End of File")
        return nil, false
    }
    if len(ops) == 0 {
        if join && where == "" {
            ops = append(ops, sjOp{kind: "STR", str: " "})
        } else {
            ops = append(ops, sjOp{kind: "COL", col: v.Colptr})
        }
    }
    return &sjArgs{aligned, v.Cur, ops, false}, true
}

// indentOf is the number of leading blanks in s.
func indentOf(s string) int {
    if m := utils.Many(utils.CsBlank, s, 1); m > 0 {
        return m - 1
    }
    return 0
}

// inZone: is column c inside the zones?
func inZone(v *editor.View, c int) bool {
    return v.ZoneL <= c && (v.ZoneR == 0 || c <= v.ZoneR)
}

// splitOps splits line l at each of ops; returns the number of lines it
// became.
func splitOps(v *editor.View, l int, ops []sjOp, aligned bool, which string) (int, bool) {
    line := v.Lt(l)
    hay := line
    if v.CaseIgnore {
        hay = utils.Upper(line)
    }
    var cuts []int
    last := 0
    for _, op := range ops {
        var c int
        if op.kind == "COL" {
            c = op.col
        } else {
            str := op.str
            if v.CaseIgnore {
                str = utils.Upper(str)
            }
            if str == "" {
                editor.MissingOperand(v)
                return 0, false
            }
            k := utils.Find(str, hay, utils.Imax(v.ZoneL, last+1))
            if k == 0 {
                editor.Emsg(v, "Not found")
                return 0, false
            }
            if !inZone(v, k+len(str)-1) {
                editor.Emsg(v, "Not found")
                return 0, false
            }
            c = k
            if op.after {
                c = k + len(str)
            }
        }
        if c <= last || !inZone(v, c) {
            editor.Emsg(v, "Invalid "+which+" column(s) defined")
            return 0, false
        }
        cuts = append(cuts, c)
        last = c
    }
    // (a cut past the end of the line is at its end: sub of columns
    // past it would be nothing, and the line lost)
    end := len(line) + 1
    for _, c := range cuts {
        if c < end {
            line = editor.UntabAt(v, line, c)
        }
    }
    var pieces []string
    end = len(line) + 1
    last = 1
    for _, c := range cuts {
        pieces = append(pieces, utils.Sub(line, utils.Imin(last, end), utils.Imin(c, end)))
        last = c
    }
    pieces = append(pieces, utils.From(line, utils.Imin(last, end)))
    pieces[0] = utils.Trim(pieces[0])
    for i := 2; i <= len(pieces); i++ {
        if i < len(pieces) {
            pieces[i-1] = utils.Trim(pieces[i-1])
        }
        if aligned {
            pieces[i-1] = utils.Repl(" ", indentOf(line)) + utils.TrimLeft(pieces[i-1])
        }
    }
    editor.ReplaceLine(v, l, pieces[0])
    editor.InsertLines(v, l, pieces[1:], nil)
    v.Fd.Alt++
    return len(pieces), true
}

// joinOps joins the lines after line l onto it, one for each of ops.
func joinOps(v *editor.View, l int, ops []sjOp, aligned bool, which string) bool {
    if l+len(ops) > editor.Lastl(v) {
        editor.Emsg(v, "There is no line to join")
        return false
    }
    for _, op := range ops {
        if op.kind == "COL" && !inZone(v, op.col) {
            editor.Emsg(v, "Invalid "+which+" column(s) defined")
            return false
        }
    }
    line := v.Lt(l)
    var keep []string
    for i, op := range ops {
        nxt := v.Lt(l + i + 1)
        if v.ZoneL > 1 {
            nxt = editor.UntabAt(v, nxt, v.ZoneL)
            pre, ok := utils.SubOK(nxt, 1, v.ZoneL)
            if !ok {
                pre = nxt
            }
            if utils.Trim(pre) != "" {
                keep = append(keep, utils.Trim(pre))
            }
        }
        nxt = utils.From(nxt, v.ZoneL)
        if aligned {
            cut := 1 + utils.Imax(0, indentOf(nxt)-indentOf(line))
            nxt = utils.From(editor.UntabAt(v, nxt, cut), cut)
        }
        if op.kind == "COL" {
            c := op.col
            line = utils.Left(line, utils.Imax(len(line), c-1))
            line = editor.UntabAt(v, line, c)
            line = editor.UntabAt(v, line, c+len(nxt))
            line = utils.Sub(line, 1, c) + nxt + utils.From(line, c+len(nxt))
        } else {
            line = utils.Trim(line) + op.str + nxt
        }
    }
    // (as XEDIT's: JOIN does not truncate -- SPILL OFF works as SPILL ON)
    sv := v.Spill
    if v.Spill == "" {
        v.Spill = "ON"
    }
    pieces := editor.TruncFit(v, line)
    v.Spill = sv
    editor.ReplaceLine(v, l, pieces[0])
    editor.DeleteSaved(v, l+1, len(ops))
    editor.InsertLines(v, l, append(append([]string(nil), pieces[1:]...), keep...), nil)
    v.Fd.Alt++
    return true
}

// CmdSplit: SPlit [ALigned] [Column|CURSOR] or {colno|[B|A]/string/}...
func CmdSplit(v *editor.View, s string) (string, bool) {
    if editor.RefuseReadonly(v) {
        return editor.Failed()
    }
    a, ok := splitJoinArgs(v, s, false)
    if !ok {
        return editor.Failed()
    }
    n, ok := splitOps(v, a.line, a.ops, a.aligned, "SPLIT")
    if !ok {
        return editor.Failed()
    }
    if !a.cursor {
        v.Cur = a.line + n - 1
    }
    if v.Aidscr != nil {
        v.Cursor = editor.AbsCursor(v.Aidscr[0], v.Aidscr[1])
    }
    return editor.Succeed()
}

// CmdJoin: Join [ALigned] [Column|CURSOR|{colno|/string/}...].
func CmdJoin(v *editor.View, s string) (string, bool) {
    a, ok := splitJoinArgs(v, s, true)
    if !ok {
        return editor.Failed()
    }
    if !joinOps(v, a.line, a.ops, a.aligned, "JOIN") {
        return editor.Failed()
    }
    if v.Aidscr != nil {
        v.Cursor = editor.AbsCursor(v.Aidscr[0], v.Aidscr[1])
    }
    return editor.Succeed()
}

// CmdSpltjoin: SPLTJOIN.
func CmdSpltjoin(v *editor.View, s string) (string, bool) {
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    p, ok := cursorPos(v)
    if !ok {
        return editor.Failed()
    }
    l, c := p[0], p[1]
    if c > len(utils.Trim(v.Lt(l))) {
        if !joinOps(v, l, []sjOp{{kind: "COL", col: c}}, true, "JOIN") {
            return editor.Failed()
        }
    } else if _, ok := splitOps(v, l, []sjOp{{kind: "COL", col: c}}, true, "SPLIT"); !ok {
        return editor.Failed()
    }
    if v.Aidscr != nil {
        v.Cursor = editor.AbsCursor(v.Aidscr[0], v.Aidscr[1])
    }
    return editor.Succeed()
}

func init() { screen.IeditOpenSpec = IeditOpenSpec }
