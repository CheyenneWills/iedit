// Prefix commands.
//
// Prefix commands are taken in at each attention, after the changes in
// the file area have been applied and before the PF key's command and the
// command line run.  Each command becomes a pending entry tied to its line
// by a line mark (so it follows the line as lines are inserted and
// deleted).  Entries that can run do; the others -- the first half of a
// block, a C or M waiting for its F or P -- stay pending and are shown in
// the prefix area until they can, or are blanked out.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package commands

import (
    "sort"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

// PCmd is a parsed prefix command.
type PCmd struct {
    key    string // the pending entry's mark key
    name   string // the command, in upper case
    n      int    // its count
    hasN   bool
    sign   string // "+", "-" or ""
    arg    string // the name for .name, a macro's operand
    shadow bool
    row    int // the screen row it was typed on (0: none)
    text   string
}

// PrefixSyns is SET PREFIX SYNONYM's names: the ring's
// (new name -> the prefix command or macro it stands for)
var PrefixSyns = map[string]string{}

var PrefixNamesTbl = func() map[string]string {
    m := map[string]string{}
    for _, n := range []string{"A", "I", "D", "C", "M", "F", "P", "\"", "<", ">", "X", "S", "/", "SCALE", "TABL"} {
        m[n] = "line"
    }
    for _, n := range []string{"DD", "CC", "MM", "\"\"", "<<", ">>", "XX"} {
        m[n] = "block"
    }
    return m
}()

// PrefixInput merges prefix input from one attention into the pending
// entries, then (if run) runs what can be run.
func PrefixInput(v *editor.View, inputs []editor.PrefixIn, run bool) {
    for _, in := range inputs {
        for _, k := range screen.SortedPendKeys(v) {
            if m, ok := v.Marks[k]; ok && m == in.L {
                e, hasE := prefixMacro(v, k)
                delete(v.Pending, k)
                delete(v.Marks, k)
                if hasE {
                    prefixCall(v, e, "CLEAR", in.L)
                }
            }
        }
        if in.Text != "" {
            k := editor.NewMark(v, in.L)
            v.Pending[k] = &editor.Pending{Text: in.Text, Shadow: in.Shadow, Row: in.Row}
        }
    }
    if run {
        PrefixRun(v)
    }
}

// PrefixTyped is the command text typed in a prefix field.
func PrefixTyped(f *editor.Field) string {
    last := 0
    for k := 1; k <= f.Len; k++ {
        if utils.Ch(f.Text, k) != utils.Ch(f.Orig, k) {
            last = k
        }
    }
    s := utils.TrimCBoth(utils.Sub(f.Text, 1, last+1), utils.Cs(" ="))
    return utils.Upper(utils.TrimLeft(s))
}

// PrefixRun runs the pending prefix commands and prefix macros of view v
// that can run: errors dropped, blocks paired, copies and moves with their
// destination, the rest in order.
func PrefixRun(v *editor.View) {
    for _, k := range screen.SortedPendKeys(v) {
        if v.Pending[k].Kind == "ERROR" {
            delete(v.Pending, k)
            delete(v.Marks, k)
        }
    }

    var entries, macros []*PCmd
    for _, k := range screen.SortedPendKeys(v) {
        if _, ok := v.Marks[k]; !ok {
            delete(v.Pending, k)
            continue
        }
        macroOn := false
        if m, ok := v.Misc["MACRO"]; ok && utils.Upper(m) == "ON" {
            if _, ok := prefixMacro(v, k); ok {
                macroOn = true
            }
        }
        if !macroOn {
            if e, ok := prefixParse(v, k); ok {
                entries = append(entries, e)
                continue
            }
        }
        if e, ok := prefixMacro(v, k); ok {
            if v.Pending[k].Kind != "BLOCK" {
                macros = append(macros, e)
            }
        } else if !v.Pending[k].Reported {
            v.Pending[k].Reported = true
            if s, ok := PrefixSyns[prefixWordOr(v.Pending[k].Text)]; ok {
                editor.Msg(v, "Prefix macro not found: "+s)
            } else {
                editor.Msg(v, "Invalid prefix subcommand: "+v.Pending[k].Text)
            }
        }
    }
    entries = sortByLine(v, entries)

    var src, dest []*PCmd
    for _, e := range entries {
        switch e.name {
        case "C", "M", "CC", "MM":
            src = append(src, e)
        case "F", "P":
            dest = append(dest, e)
        }
    }
    if len(dest) > 0 && len(src) > 0 {
        prefixCopymove(v, src, dest[0])
    }

    blocks := map[string]*PCmd{}
    var ops [][]*PCmd
    for _, e := range entries {
        if v.Pending[e.key] == nil {
            continue
        }
        switch PrefixNamesTbl[e.name] {
        case "block":
            if e.name == "CC" || e.name == "MM" {
                continue
            }
            if blocks[e.name] == nil {
                blocks[e.name] = e
            } else {
                ops = append(ops, []*PCmd{blocks[e.name], e})
                blocks[e.name] = nil
            }
        default:
            switch e.name {
            case "C", "M", "F", "P":
            default:
                ops = append(ops, []*PCmd{e})
            }
        }
    }
    for k := len(ops) - 1; k >= 0; k-- {
        prefixDo(v, ops[k])
    }
    if len(macros) > 0 {
        prefixMacros(v, macros)
    }
}

// prefixMacros runs the prefix macros of entries es, from the top of the
// file down, until one fails.
func prefixMacros(v *editor.View, es []*PCmd) {
    cur0 := v.Cur
    for _, e := range sortByLine(v, es) {
        if v.Pending[e.key] == nil {
            continue
        }
        l, ok := pline(v, e)
        if !ok {
            prefixDone(v, e)
            continue
        }
        prefixDone(v, e)
        f := "SET"
        if e.shadow {
            f = "SHADOW"
        }
        if !prefixCall(v, e, f, l) {
            break
        }
    }
    v.Cur = utils.Imin(cur0, editor.Eofl(v))
    for _, k := range screen.SortedPendKeys(v) {
        if e, ok := prefixParse(v, k); ok && (e.name == "/" || e.name == "SCALE" || e.name == "TABL") {
            prefixDo(v, []*PCmd{e})
        }
    }
}

// prefixMacro is pending entry k as a prefix macro, or fails.
func prefixMacro(v *editor.View, k string) (*PCmd, bool) {
    p := v.Pending[k]
    if p == nil {
        return nil, false
    }
    text := p.Text
    sc := utils.Scan(text)
    n, hasN := sc.Many(utils.CsDigits)
    word, ok := sc.Many(utils.CsDigits.Union(utils.Cs("+-*")).Not())
    if !ok {
        return nil, false
    }
    op := sc.TabEnd()
    if hasN {
        if op != "" {
            return nil, false
        }
        op = n
    }
    name := word
    if s, ok := PrefixSyns[word]; ok {
        name = s
    }
    if _, ok := PrefixNamesTbl[name]; ok {
        if m, ok := v.Misc["MACRO"]; !(ok && utils.Upper(m) == "ON") {
            return nil, false
        }
    }
    if _, ok := editor.MacroFile(editor.ToUTF8(v, name)); !ok {
        return nil, false
    }
    return &PCmd{key: k, name: name, arg: op, shadow: p.Shadow, row: p.Row, text: text}, true
}

// prefixCall calls the prefix macro of entry e for line l.
func prefixCall(v *editor.View, e *PCmd, fn string, l int) bool {
    path, ok := editor.MacroFile(editor.ToUTF8(v, e.name))
    if !ok {
        return false
    }
    name, ok := prefixWord(e.text)
    if !ok {
        name = e.name
    }
    args := "PREFIX " + fn + " " + utils.Itoa(l)
    if fn != "CLEAR" && e.arg != "" {
        args += " " + e.arg
    }
    _, ok = editor.RunMacro(v, path, name, args)
    return ok
}

// prefixWord is the command word of prefix text (without its count).
func prefixWord(text string) (string, bool) {
    sc := utils.Scan(text)
    sc.Many(utils.CsDigits)
    return sc.Many(utils.CsDigits.Union(utils.Cs("+-*")).Not())
}

func prefixWordOr(text string) string {
    if w, ok := prefixWord(text); ok {
        return w
    }
    return text
}

// sortByLine sorts entries by the line they are on.
func sortByLine(v *editor.View, entries []*PCmd) []*PCmd {
    r := append([]*PCmd(nil), entries...)
    sort.SliceStable(r, func(i, j int) bool { return v.Marks[r[i].key] < v.Marks[r[j].key] })
    return r
}

// prefixParse parses pending entry k into a PCmd, or fails.
func prefixParse(v *editor.View, k string) (*PCmd, bool) {
    p := v.Pending[k]
    text := p.Text
    sc := utils.Scan(text)
    if sc.Match(".") {
        arg, ok := sc.Many(utils.CsLetters.Union(utils.CsDigits))
        if !ok || !sc.AtEnd() {
            return nil, false
        }
        return &PCmd{key: k, name: ".", arg: arg, shadow: p.Shadow, row: p.Row, text: text}, true
    }
    n, hasN := 0, false
    if d, ok := sc.Many(utils.CsDigits); ok {
        n, hasN = editor.Number(d)
    }
    name, ok := sc.Many(utils.CsDigits.Union(utils.Cs("+-*")).Not())
    if !ok {
        return nil, false
    }
    sign, _ := sc.Any(utils.Cs("+-"))
    n2, hasN2 := 0, false
    star := false
    if d, ok := sc.Many(utils.CsDigits); ok {
        n2, hasN2 = editor.Number(d)
    } else if sc.Match("*") {
        star = true
        n2, hasN2 = editor.MAX_NUMBER, true
    }
    if !sc.AtEnd() {
        return nil, false
    }
    if hasN && hasN2 {
        return nil, false
    }
    if !hasN {
        n, hasN = n2, hasN2
    }
    if s, ok := PrefixSyns[name]; ok {
        name = s
    }
    if _, ok := PrefixNamesTbl[name]; !ok {
        return nil, false
    }
    if (sign != "" || star) && !(name == "S" || name == "D" || name == "C" || name == "M" || name == "X") {
        return nil, false
    }
    if sign != "" && !hasN {
        return nil, false
    }
    if star && name == "S" {
        return nil, false
    }
    if hasN && n < 0 {
        return nil, false
    }
    return &PCmd{key: k, name: name, n: n, hasN: hasN, sign: sign, shadow: p.Shadow, row: p.Row, text: text}, true
}

// prefixDone removes pending entry e.
func prefixDone(v *editor.View, e *PCmd) {
    delete(v.Pending, e.key)
    delete(v.Marks, e.key)
}

// pline is the line of entry e, or fails if it has gone.
func pline(v *editor.View, e *PCmd) (int, bool) {
    l, ok := v.Marks[e.key]
    return l, ok
}

// prefixSpan is the lines covered by a line command or a block.
func prefixSpan(v *editor.View, op []*PCmd) (int, int, bool) {
    a, ok := pline(v, op[0])
    if !ok {
        return 0, 0, false
    }
    if len(op) == 1 {
        n := 1
        if op[0].hasN {
            n = op[0].n
        }
        if op[0].sign == "-" {
            return utils.Imax(editor.Firstl(v), a-n+1), a, true
        }
        return a, utils.Imin(a+n-1, editor.Lastl(v)), true
    }
    b, ok := pline(v, op[1])
    if !ok {
        return 0, 0, false
    }
    // (an end on Top or End of File: from the first line, or to the last)
    lo, hi := utils.Imax(utils.Imin(a, b), editor.Firstl(v)), utils.Imin(utils.Imax(a, b), editor.Lastl(v))
    if lo > hi {
        return 0, 0, false
    }
    return lo, hi, true
}

// prefixCopymove: copy or move: src holds the C, M, CC and MM entries in
// line order, d is the F or P.
func prefixCopymove(v *editor.View, src []*PCmd, d *PCmd) bool {
    s := src[0]
    var other *PCmd
    var s1, s2 int
    var ok bool
    if s.name == "CC" || s.name == "MM" {
        if len(src) < 2 {
            return false
        }
        other = src[1]
        if other.name != s.name {
            return false
        }
        s1, s2, ok = prefixSpan(v, []*PCmd{s, other})
    } else {
        s1, s2, ok = prefixSpan(v, []*PCmd{s})
    }
    done := func() {
        prefixDone(v, s)
        if other != nil {
            prefixDone(v, other)
        }
        prefixDone(v, d)
    }
    for _, x := range []*PCmd{s, other, d} {
        if x != nil && x.shadow {
            done()
            editor.Emsg(v, "Only S can be used on a shadow line")
            return false
        }
    }
    if !ok {
        done()
        return false
    }
    if s1 <= editor.Tofl(v) || s2 >= editor.Eofl(v) || s1 > s2 {
        // (M or C alone on Top or End of File -- a span of no lines --
        // ignored)
        done()
        if other == nil {
            return true
        }
        editor.Emsg(v, "Invalid prefix subcommand on Top or End of File")
        return false
    }
    l, _ := pline(v, d)
    after := l - 1
    if d.name == "F" {
        after = l
    }
    if !(editor.Tofl(v) <= after && after <= editor.Lastl(v)) {
        prefixDone(v, d)
        editor.Emsg(v, "Invalid destination: "+d.text)
        return false
    }
    var nw int
    if s.name == "C" || s.name == "CC" {
        editor.CopyLines(v, s1, s2, after)
        nw = after + 1
        done()
    } else {
        if s1 <= after && after < s2 {
            prefixDone(v, d)
            editor.Emsg(v, "Cannot move lines into themselves")
            return false
        }
        done()
        // (to where they are already -- after their last line, or the
        // one before them: nothing moved, nothing changed)
        if after == s2 || after == s1-1 {
            v.Cursor = editor.FieldCursor(editor.FidL(editor.FkData, s1), 1)
            return true
        }
        nw, _ = editor.MoveLines(v, s1, s2, after)
    }
    v.Fd.Alt++
    v.Cursor = editor.FieldCursor(editor.FidL(editor.FkData, nw), 1)
    return true
}

// ShiftLine is line shifted n columns left (dir "<") or right at the
// start of the zone: the whole line from there, not only what is in the
// zone (XEDIT's behavior: SHIFT RIGHT 3 with ZONE 1 10 moves all of it;
// TRUNC and SPILL then say what happens past the truncation column).
func ShiftLine(v *editor.View, line string, n int, dir string) string {
    z := v.ZoneL
    if len(line) < z {
        return line
    }
    line = editor.UntabAt(v, line, z)
    if dir == "<" {
        line = editor.UntabAt(v, line, z+n)
        return utils.Sub(line, 1, z) + utils.From(line, z+n)
    }
    return utils.Sub(line, 1, z) + utils.Repl(" ", n) + utils.From(line, z)
}

// prefixDo runs one prefix command.
func prefixDo(v *editor.View, op []*PCmd) bool {
    e := op[0]
    allDone := func() {
        for _, x := range op {
            prefixDone(v, x)
        }
    }
    l, ok := pline(v, e)
    if !ok {
        allDone()
        return true
    }
    n := 1
    if e.hasN {
        n = e.n
    }
    // (DD, XX, "", << and >> may start or end on Top or End of
    // File -- the block is the file's lines between; D, X, ", < and >
    // alone there are ignored)
    switch e.name {
    case "A", "I", "/", ".", "SCALE", "S", "DD", "XX", "\"\"", "<<", ">>":
    default:
        for _, x := range op {
            if xl, ok := pline(v, x); ok && (xl == editor.Tofl(v) || xl >= editor.Eofl(v)) {
                allDone()
                if len(op) == 1 {
                    return true // (ignored)
                }
                editor.Emsg(v, "Invalid prefix subcommand on Top or End of File: "+x.text)
                return false
            }
        }
    }
    // (a count of 0 does nothing: A0, D0, "0, <0)
    if e.hasN && e.n == 0 && len(op) == 1 {
        prefixDone(v, e)
        return true
    }
    for _, x := range op {
        if x.shadow && e.name != "S" {
            allDone()
            editor.Emsg(v, "Only S can be used on a shadow line")
            return false
        }
    }
    opN := func() int {
        if e.hasN {
            return e.n
        }
        if len(op) > 1 && op[1].hasN {
            return op[1].n
        }
        return 1
    }
    switch e.name {
    case "A", "I":
        if l >= editor.Eofl(v) {
            prefixDone(v, e)
            editor.Emsg(v, "Cannot add after End of File")
            return false
        }
        if n > editor.MAX_ADD {
            n = editor.MAX_ADD
        }
        nw := make([]string, n)
        t := editor.MaskText(v, "")
        for i := range nw {
            nw[i] = t
        }
        editor.InsertLines(v, l, nw, nil)
        v.Fd.Alt++
        v.Cursor = syntax.IndentCursor(v, l+1)
    case "D", "DD":
        a, b, ok := prefixSpan(v, op)
        if !ok {
            allDone()
            return true
        }
        editor.DeleteSaved(v, a, b-a+1)
        v.Fd.Alt++
    case "\"", "\"\"":
        a, b := l, l
        if len(op) > 1 {
            if a, b, ok = prefixSpan(v, op); !ok {
                allDone()
                return true
            }
        }
        // (no more lines added than A adds: MAX_ADD)
        n = utils.Imin(opN(), utils.Imax(1, editor.MAX_ADD/(b-a+1)))
        if n == 0 {
            allDone()
            return true
        }
        // (all the copies put in at once)
        texts, sels := editor.LineTexts(v, a, b), editor.LineSels(v, a, b)
        var all []string
        var allSels []int
        for i := 0; i < n; i++ {
            all = append(all, texts...)
            allSels = append(allSels, sels...)
        }
        editor.InsertLines(v, b, all, allSels)
        v.Fd.Alt++
        v.Cursor = editor.FieldCursor(editor.FidL(editor.FkData, b+1), 1)
    case "<", "<<", ">", ">>":
        a, b := l, l
        if len(op) > 1 {
            if a, b, ok = prefixSpan(v, op); !ok {
                allDone()
                return true
            }
        }
        n = opN()
        changed, cut := false, false
        for i := a; i <= b; i++ {
            if editor.InScope(v, i) {
                chg, k, c := editor.FitLine(v, i, ShiftLine(v, v.Lt(i), n, e.name[:1]))
                changed = changed || chg
                i += k
                b += k
                cut = cut || c
            }
        }
        if cut {
            editor.Msg(v, "Truncated")
        }
        if changed {
            v.Fd.Alt++
        }
        v.Cursor = editor.FieldCursor(editor.FidL(editor.FkData, a), 1)
    case "X", "XX":
        newsel := 0
        has := false
        if v.DispLo > 0 {
            newsel, has = v.DispLo-1, true
        } else if v.DispHi >= 0 {
            newsel, has = v.DispHi+1, true
        }
        if !has {
            allDone()
            editor.Emsg(v, "Lines cannot be excluded with DISPLAY "+utils.Itoa(v.DispLo)+" *")
            return false
        }
        a, b, ok := prefixSpan(v, op)
        if !ok {
            allDone()
            return true
        }
        for i := a; i <= b; i++ {
            v.Ln(i).Sel = newsel
        }
        k := b + 1
        for k <= editor.Lastl(v) && !editor.InDisplay(v, k) {
            k++
        }
        if k <= editor.Lastl(v) {
            v.Cursor = editor.FieldCursor(editor.FidL(editor.FkData, k), 1)
        }
    case "S":
        if !e.shadow {
            prefixDone(v, e)
            editor.Emsg(v, "S can only be used on a shadow line")
            return false
        }
        first := l
        k := l
        for k <= editor.Lastl(v) && !editor.InDisplay(v, k) {
            k++
        }
        lo, hi := first, k-1
        if e.hasN {
            if e.sign == "-" {
                lo = utils.Imax(first, hi-e.n+1)
            } else {
                hi = utils.Imin(hi, first+e.n-1)
            }
        }
        for i := lo; i <= hi; i++ {
            v.Ln(i).Sel = v.DispLo
        }
        v.Cursor = editor.FieldCursor(editor.FidL(editor.FkData, lo), 1)
    case "/":
        v.Cur = l
        v.Cursor = editor.FieldCursor(editor.FidL(editor.FkData, l), 1)
    case ".":
        v.Points[utils.Upper(e.arg)] = l
    case "SCALE":
        if e.row != 0 {
            v.Scale = utils.Itoa(e.row)
            v.ScalePos = v.Scale
        }
    case "TABL":
        if e.row != 0 {
            v.Tabline = utils.Itoa(e.row)
            v.TablinePos = v.Tabline
        }
    }
    prefixDone(v, e)
    if len(op) == 2 {
        prefixDone(v, op[1])
    }
    return true
}

// SET and QUERY PENDING (for prefix macros)

// SetPending: PENDing ON string | BLOCK string | ERROR string | OFF.
func SetPending(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    a, ok := sc.Many(utils.CsLetters)
    if !ok {
        return editor.MissingOperand(v)
    }
    a = utils.Upper(a)
    sc.Blanks()
    str := utils.Upper(utils.TrimBoth(sc.TabEnd()))
    if !(editor.Tofl(v) <= v.Cur && v.Cur <= editor.Lastl(v)) {
        return editor.Emsg(v, "SET PENDING is not valid on End of File")
    }
    if a == "OFF" {
        if str != "" {
            return editor.BadOperand(v, str)
        }
        for _, k := range screen.SortedPendKeys(v) {
            if m, ok := v.Marks[k]; ok && m == v.Cur {
                prefixDone(v, &PCmd{key: k})
            }
        }
        return editor.Succeed()
    }
    kind := ""
    switch a {
    case "ON":
    case "BLOCK", "ERROR":
        kind = a
    default:
        return editor.BadOperand(v, a)
    }
    if str == "" {
        return editor.MissingOperand(v)
    }
    for _, k := range screen.SortedPendKeys(v) {
        if m, ok := v.Marks[k]; ok && m == v.Cur {
            prefixDone(v, &PCmd{key: k})
        }
    }
    k := editor.NewMark(v, v.Cur)
    v.Pending[k] = &editor.Pending{Text: str, Reported: kind != "", Kind: kind}
    return editor.Succeed()
}

// QPending: QUERY/EXTRACT PENDing [BLOCK] [OLDNAME] name|* [target1
// [target2]].
func QPending(v *editor.View, a string) (*editor.QRes, bool) {
    sc := utils.Scan(a)
    block, old := false, false
    w := ""
    for {
        sc.Blanks()
        w = utils.Upper(sc.UptoOrEnd(utils.CsBlank))
        if w == "BLOCK" && !block {
            block = true
        } else if w == "OLDNAME" && !old {
            old = true
        } else {
            break
        }
    }
    name := w
    if name == "" {
        editor.MissingOperand(v)
        return nil, false
    }
    sc.Blanks()
    var t1, t2 *editor.Target
    if !sc.AtEnd() {
        var ok bool
        t1, ok = editor.TgtScan(sc)
        if !ok {
            editor.Emsg(v, editor.TgtError)
            return nil, false
        }
        t2, _ = editor.TgtScan(sc)
        sc.Blanks()
        if !sc.AtEnd() {
            editor.BadOperand(v, sc.TabEnd())
            return nil, false
        }
    }
    l1 := editor.Tofl(v)
    l2 := editor.Eofl(v)
    if t1 != nil {
        ok1, ok2 := true, true
        cur0 := v.Cur
        v.Cur = editor.Tofl(v)
        r := editor.FindTarget(v, t1)
        if r.Rc != 2 {
            l1 = r.Line
            v.Cur = l1
            if t2 != nil {
                r2 := editor.FindTarget(v, t2)
                if r2.Rc != 2 {
                    l2 = r2.Line
                } else {
                    ok2 = false
                }
            }
        } else {
            ok1 = false
        }
        v.Cur = cur0
        if !ok1 || !ok2 {
            editor.Emsg(v, "Target not found")
            return nil, false
        }
        if l1 > l2 {
            l1, l2 = l2, l1
        }
    }
    best := ""
    for _, k := range screen.SortedPendKeys(v) {
        m, ok := v.Marks[k]
        if !ok || !(l1 <= m && m <= l2) {
            continue
        }
        p := v.Pending[k]
        if p.Kind == "ERROR" {
            continue
        }
        if block && p.Kind != "BLOCK" {
            continue
        }
        word := prefixWordOr(p.Text)
        oldname := word
        if s, ok := PrefixSyns[word]; ok {
            oldname = s
        }
        cmp := word
        if old {
            cmp = oldname
        }
        if name != "*" && name != cmp {
            continue
        }
        if best == "" || m < v.Marks[best] {
            best = k
        }
    }
    if best == "" {
        return &editor.QRes{Title: "PENDING", Vals: []string{}}, true
    }
    text := v.Pending[best].Text
    sc = utils.Scan(text)
    // (the operands as XEDIT gives them: a number before the name first,
    // then what follows it -- 3WW57: 3 and 57)
    n, hasN := sc.Many(utils.CsDigits)
    sc.Many(utils.CsDigits.Union(utils.Cs("+-*")).Not())
    var ops []string
    if hasN {
        ops = append(ops, n)
    }
    ops = append(ops, editor.WordList(sc.TabEnd())...)
    for len(ops) < 3 {
        ops = append(ops, "")
    }
    word := prefixWordOr(text)
    syn := word
    if s, ok := PrefixSyns[word]; ok {
        syn = s
    }
    b := ""
    if v.Pending[best].Kind == "BLOCK" {
        b = "BLOCK"
    }
    return &editor.QRes{Title: "PENDING", Vals: []string{utils.Itoa(v.Marks[best]), word, syn, b, ops[0], ops[1], ops[2]}}, true
}
