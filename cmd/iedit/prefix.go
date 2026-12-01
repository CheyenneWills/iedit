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

package main

import (
    "sort"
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

// prefixSyns is SET PREFIX SYNONYM's names: the ring's
// (new name -> the prefix command or macro it stands for)
var prefixSyns = map[string]string{}

var prefixNamesTbl = func() map[string]string {
    m := map[string]string{}
    for _, n := range []string{"A", "I", "D", "C", "M", "F", "P", "\"", "<", ">", "X", "S", "/", "SCALE", "TABL"} {
        m[n] = "line"
    }
    for _, n := range []string{"DD", "CC", "MM", "\"\"", "<<", ">>", "XX"} {
        m[n] = "block"
    }
    return m
}()

// prefixInput merges prefix input from one attention into the pending
// entries, then (if run) runs what can be run.
func prefixInput(v *View, inputs []PrefixIn, run bool) {
    for _, in := range inputs {
        for _, k := range sortedPendKeys(v) {
            if m, ok := v.marks[k]; ok && m == in.l {
                e, hasE := prefixMacro(v, k)
                delete(v.pending, k)
                delete(v.marks, k)
                if hasE {
                    prefixCall(v, e, "CLEAR", in.l)
                }
            }
        }
        if in.text != "" {
            k := newMark(v, in.l)
            v.pending[k] = &Pending{text: in.text, shadow: in.shadow, row: in.row}
        }
    }
    if run {
        prefixRun(v)
    }
}

// prefixTyped is the command text typed in a prefix field.
func prefixTyped(f *Field) string {
    last := 0
    for k := 1; k <= f.len; k++ {
        if ch(f.text, k) != ch(f.orig, k) {
            last = k
        }
    }
    s := trimCBoth(sub(f.text, 1, last+1), cs(" ="))
    return upper(trimLeft(s))
}

// prefixRun runs the pending prefix commands and prefix macros of view v
// that can run: errors dropped, blocks paired, copies and moves with their
// destination, the rest in order.
func prefixRun(v *View) {
    for _, k := range sortedPendKeys(v) {
        if v.pending[k].kind == "ERROR" {
            delete(v.pending, k)
            delete(v.marks, k)
        }
    }

    var entries, macros []*PCmd
    for _, k := range sortedPendKeys(v) {
        if _, ok := v.marks[k]; !ok {
            delete(v.pending, k)
            continue
        }
        macroOn := false
        if m, ok := v.misc["MACRO"]; ok && upper(m) == "ON" {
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
            if v.pending[k].kind != "BLOCK" {
                macros = append(macros, e)
            }
        } else if !v.pending[k].reported {
            v.pending[k].reported = true
            if s, ok := prefixSyns[prefixWordOr(v.pending[k].text)]; ok {
                msg(v, "Prefix macro not found: "+s)
            } else {
                msg(v, "Invalid prefix subcommand: "+v.pending[k].text)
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
        if v.pending[e.key] == nil {
            continue
        }
        switch prefixNamesTbl[e.name] {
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
func prefixMacros(v *View, es []*PCmd) {
    cur0 := v.cur
    for _, e := range sortByLine(v, es) {
        if v.pending[e.key] == nil {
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
    v.cur = imin(cur0, eofl(v))
    for _, k := range sortedPendKeys(v) {
        if e, ok := prefixParse(v, k); ok && (e.name == "/" || e.name == "SCALE" || e.name == "TABL") {
            prefixDo(v, []*PCmd{e})
        }
    }
}

// prefixMacro is pending entry k as a prefix macro, or fails.
func prefixMacro(v *View, k string) (*PCmd, bool) {
    p := v.pending[k]
    if p == nil {
        return nil, false
    }
    text := p.text
    sc := scan(text)
    n, hasN := sc.Many(csDigits)
    word, ok := sc.Many(csDigits.Union(cs("+-*")).Not())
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
    if s, ok := prefixSyns[word]; ok {
        name = s
    }
    if _, ok := prefixNamesTbl[name]; ok {
        if m, ok := v.misc["MACRO"]; !(ok && upper(m) == "ON") {
            return nil, false
        }
    }
    if _, ok := macroFile(toUTF8(v, name)); !ok {
        return nil, false
    }
    return &PCmd{key: k, name: name, arg: op, shadow: p.shadow, row: p.row, text: text}, true
}

// prefixCall calls the prefix macro of entry e for line l.
func prefixCall(v *View, e *PCmd, fn string, l int) bool {
    path, ok := macroFile(toUTF8(v, e.name))
    if !ok {
        return false
    }
    name, ok := prefixWord(e.text)
    if !ok {
        name = e.name
    }
    args := "PREFIX " + fn + " " + itoa(l)
    if fn != "CLEAR" && e.arg != "" {
        args += " " + e.arg
    }
    _, ok = runMacro(v, path, name, args)
    return ok
}

// prefixWord is the command word of prefix text (without its count).
func prefixWord(text string) (string, bool) {
    sc := scan(text)
    sc.Many(csDigits)
    return sc.Many(csDigits.Union(cs("+-*")).Not())
}

func prefixWordOr(text string) string {
    if w, ok := prefixWord(text); ok {
        return w
    }
    return text
}

// sortByLine sorts entries by the line they are on.
func sortByLine(v *View, entries []*PCmd) []*PCmd {
    r := append([]*PCmd(nil), entries...)
    sort.SliceStable(r, func(i, j int) bool { return v.marks[r[i].key] < v.marks[r[j].key] })
    return r
}

// prefixParse parses pending entry k into a PCmd, or fails.
func prefixParse(v *View, k string) (*PCmd, bool) {
    p := v.pending[k]
    text := p.text
    sc := scan(text)
    if sc.Match(".") {
        arg, ok := sc.Many(csLetters.Union(csDigits))
        if !ok || !sc.AtEnd() {
            return nil, false
        }
        return &PCmd{key: k, name: ".", arg: arg, shadow: p.shadow, row: p.row, text: text}, true
    }
    n, hasN := 0, false
    if d, ok := sc.Many(csDigits); ok {
        n, hasN = number(d)
    }
    name, ok := sc.Many(csDigits.Union(cs("+-*")).Not())
    if !ok {
        return nil, false
    }
    sign, _ := sc.Any(cs("+-"))
    n2, hasN2 := 0, false
    star := false
    if d, ok := sc.Many(csDigits); ok {
        n2, hasN2 = number(d)
    } else if sc.Match("*") {
        star = true
        n2, hasN2 = MAX_NUMBER, true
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
    if s, ok := prefixSyns[name]; ok {
        name = s
    }
    if _, ok := prefixNamesTbl[name]; !ok {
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
    return &PCmd{key: k, name: name, n: n, hasN: hasN, sign: sign, shadow: p.shadow, row: p.row, text: text}, true
}

// prefixDone removes pending entry e.
func prefixDone(v *View, e *PCmd) {
    delete(v.pending, e.key)
    delete(v.marks, e.key)
}

// pline is the line of entry e, or fails if it has gone.
func pline(v *View, e *PCmd) (int, bool) {
    l, ok := v.marks[e.key]
    return l, ok
}

// prefixSpan is the lines covered by a line command or a block.
func prefixSpan(v *View, op []*PCmd) (int, int, bool) {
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
            return imax(firstl(v), a-n+1), a, true
        }
        return a, imin(a+n-1, lastl(v)), true
    }
    b, ok := pline(v, op[1])
    if !ok {
        return 0, 0, false
    }
    // (an end on Top or End of File: from the first line, or to the last)
    lo, hi := imax(imin(a, b), firstl(v)), imin(imax(a, b), lastl(v))
    if lo > hi {
        return 0, 0, false
    }
    return lo, hi, true
}

// prefixCopymove: copy or move: src holds the C, M, CC and MM entries in
// line order, d is the F or P.
func prefixCopymove(v *View, src []*PCmd, d *PCmd) bool {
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
            emsg(v, "Only S can be used on a shadow line")
            return false
        }
    }
    if !ok {
        done()
        return false
    }
    if s1 <= tofl(v) || s2 >= eofl(v) || s1 > s2 {
        // (M or C alone on Top or End of File -- a span of no lines --
        // ignored)
        done()
        if other == nil {
            return true
        }
        emsg(v, "Invalid prefix subcommand on Top or End of File")
        return false
    }
    l, _ := pline(v, d)
    after := l - 1
    if d.name == "F" {
        after = l
    }
    if !(tofl(v) <= after && after <= lastl(v)) {
        prefixDone(v, d)
        emsg(v, "Invalid destination: "+d.text)
        return false
    }
    var nw int
    if s.name == "C" || s.name == "CC" {
        copyLines(v, s1, s2, after)
        nw = after + 1
        done()
    } else {
        if s1 <= after && after < s2 {
            prefixDone(v, d)
            emsg(v, "Cannot move lines into themselves")
            return false
        }
        done()
        nw, _ = moveLines(v, s1, s2, after)
    }
    v.fd.alt++
    v.cursor = fieldCursor(fidL(fkData, nw), 1)
    return true
}

// shiftLine is line shifted n columns left (dir "<") or right at the
// start of the zone: the whole line from there, not only what is in the
// zone (XEDIT's behavior: SHIFT RIGHT 3 with ZONE 1 10 moves all of it;
// TRUNC and SPILL then say what happens past the truncation column).
func shiftLine(v *View, line string, n int, dir string) string {
    z := v.zoneL
    if len(line) < z {
        return line
    }
    line = untabAt(v, line, z)
    if dir == "<" {
        line = untabAt(v, line, z+n)
        return sub(line, 1, z) + from(line, z+n)
    }
    return sub(line, 1, z) + repl(" ", n) + from(line, z)
}

// prefixDo runs one prefix command.
func prefixDo(v *View, op []*PCmd) bool {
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
            if xl, ok := pline(v, x); ok && (xl == tofl(v) || xl >= eofl(v)) {
                allDone()
                if len(op) == 1 {
                    return true // (ignored)
                }
                emsg(v, "Invalid prefix subcommand on Top or End of File: "+x.text)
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
            emsg(v, "Only S can be used on a shadow line")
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
        if l >= eofl(v) {
            prefixDone(v, e)
            emsg(v, "Cannot add after End of File")
            return false
        }
        if n > MAX_ADD {
            n = MAX_ADD
        }
        nw := make([]string, n)
        t := maskText(v, "")
        for i := range nw {
            nw[i] = t
        }
        insertLines(v, l, nw, nil)
        v.fd.alt++
        v.cursor = indentCursor(v, l+1)
    case "D", "DD":
        a, b, ok := prefixSpan(v, op)
        if !ok {
            allDone()
            return true
        }
        deleteSaved(v, a, b-a+1)
        v.fd.alt++
    case "\"", "\"\"":
        a, b := l, l
        if len(op) > 1 {
            if a, b, ok = prefixSpan(v, op); !ok {
                allDone()
                return true
            }
        }
        // (no more lines added than A adds: MAX_ADD)
        n = imin(opN(), imax(1, MAX_ADD/(b-a+1)))
        if n == 0 {
            allDone()
            return true
        }
        // (all the copies put in at once)
        texts, sels := lineTexts(v, a, b), lineSels(v, a, b)
        var all []string
        var allSels []int
        for i := 0; i < n; i++ {
            all = append(all, texts...)
            allSels = append(allSels, sels...)
        }
        insertLines(v, b, all, allSels)
        v.fd.alt++
        v.cursor = fieldCursor(fidL(fkData, b+1), 1)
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
            if inScope(v, i) {
                chg, k, c := fitLine(v, i, shiftLine(v, v.lt(i), n, e.name[:1]))
                changed = changed || chg
                i += k
                b += k
                cut = cut || c
            }
        }
        if cut {
            msg(v, "Truncated")
        }
        if changed {
            v.fd.alt++
        }
        v.cursor = fieldCursor(fidL(fkData, a), 1)
    case "X", "XX":
        newsel := 0
        has := false
        if v.dispLo > 0 {
            newsel, has = v.dispLo-1, true
        } else if v.dispHi >= 0 {
            newsel, has = v.dispHi+1, true
        }
        if !has {
            allDone()
            emsg(v, "Lines cannot be excluded with DISPLAY "+itoa(v.dispLo)+" *")
            return false
        }
        a, b, ok := prefixSpan(v, op)
        if !ok {
            allDone()
            return true
        }
        for i := a; i <= b; i++ {
            v.ln(i).sel = newsel
        }
        k := b + 1
        for k <= lastl(v) && !inDisplay(v, k) {
            k++
        }
        if k <= lastl(v) {
            v.cursor = fieldCursor(fidL(fkData, k), 1)
        }
    case "S":
        if !e.shadow {
            prefixDone(v, e)
            emsg(v, "S can only be used on a shadow line")
            return false
        }
        first := l
        k := l
        for k <= lastl(v) && !inDisplay(v, k) {
            k++
        }
        lo, hi := first, k-1
        if e.hasN {
            if e.sign == "-" {
                lo = imax(first, hi-e.n+1)
            } else {
                hi = imin(hi, first+e.n-1)
            }
        }
        for i := lo; i <= hi; i++ {
            v.ln(i).sel = v.dispLo
        }
        v.cursor = fieldCursor(fidL(fkData, lo), 1)
    case "/":
        v.cur = l
        v.cursor = fieldCursor(fidL(fkData, l), 1)
    case ".":
        v.points[upper(e.arg)] = l
    case "SCALE":
        if e.row != 0 {
            v.scale = itoa(e.row)
            v.scalePos = v.scale
        }
    case "TABL":
        if e.row != 0 {
            v.tabline = itoa(e.row)
            v.tablinePos = v.tabline
        }
    }
    prefixDone(v, e)
    if len(op) == 2 {
        prefixDone(v, op[1])
    }
    return true
}

// SET and QUERY PENDING (for prefix macros)

// setPending: PENDing ON string | BLOCK string | ERROR string | OFF.
func setPending(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    a, ok := sc.Many(csLetters)
    if !ok {
        return missingOperand(v)
    }
    a = upper(a)
    sc.Blanks()
    str := upper(trimBoth(sc.TabEnd()))
    if !(tofl(v) <= v.cur && v.cur <= lastl(v)) {
        return emsg(v, "SET PENDING is not valid on End of File")
    }
    if a == "OFF" {
        if str != "" {
            return badOperand(v, str)
        }
        for _, k := range sortedPendKeys(v) {
            if m, ok := v.marks[k]; ok && m == v.cur {
                prefixDone(v, &PCmd{key: k})
            }
        }
        return succeed()
    }
    kind := ""
    switch a {
    case "ON":
    case "BLOCK", "ERROR":
        kind = a
    default:
        return badOperand(v, a)
    }
    if str == "" {
        return missingOperand(v)
    }
    for _, k := range sortedPendKeys(v) {
        if m, ok := v.marks[k]; ok && m == v.cur {
            prefixDone(v, &PCmd{key: k})
        }
    }
    k := newMark(v, v.cur)
    v.pending[k] = &Pending{text: str, reported: kind != "", kind: kind}
    return succeed()
}

// qPending: QUERY/EXTRACT PENDing [BLOCK] [OLDNAME] name|* [target1
// [target2]].
func qPending(v *View, a string) (*QRes, bool) {
    sc := scan(a)
    block, old := false, false
    w := ""
    for {
        sc.Blanks()
        w = upper(sc.UptoOrEnd(csBlank))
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
        missingOperand(v)
        return nil, false
    }
    sc.Blanks()
    var t1, t2 *Target
    if !sc.AtEnd() {
        var ok bool
        t1, ok = tgtScan(sc)
        if !ok {
            emsg(v, tgtError)
            return nil, false
        }
        t2, _ = tgtScan(sc)
        sc.Blanks()
        if !sc.AtEnd() {
            badOperand(v, sc.TabEnd())
            return nil, false
        }
    }
    l1 := tofl(v)
    l2 := eofl(v)
    if t1 != nil {
        ok1, ok2 := true, true
        cur0 := v.cur
        v.cur = tofl(v)
        r := findTarget(v, t1)
        if r.rc != 2 {
            l1 = r.line
            v.cur = l1
            if t2 != nil {
                r2 := findTarget(v, t2)
                if r2.rc != 2 {
                    l2 = r2.line
                } else {
                    ok2 = false
                }
            }
        } else {
            ok1 = false
        }
        v.cur = cur0
        if !ok1 || !ok2 {
            emsg(v, "Target not found")
            return nil, false
        }
        if l1 > l2 {
            l1, l2 = l2, l1
        }
    }
    best := ""
    for _, k := range sortedPendKeys(v) {
        m, ok := v.marks[k]
        if !ok || !(l1 <= m && m <= l2) {
            continue
        }
        p := v.pending[k]
        if p.kind == "ERROR" {
            continue
        }
        if block && p.kind != "BLOCK" {
            continue
        }
        word := prefixWordOr(p.text)
        oldname := word
        if s, ok := prefixSyns[word]; ok {
            oldname = s
        }
        cmp := word
        if old {
            cmp = oldname
        }
        if name != "*" && name != cmp {
            continue
        }
        if best == "" || m < v.marks[best] {
            best = k
        }
    }
    if best == "" {
        return &QRes{title: "PENDING", vals: []string{}}, true
    }
    text := v.pending[best].text
    sc = scan(text)
    // (the operands as XEDIT gives them: a number before the name first,
    // then what follows it -- 3WW57: 3 and 57)
    n, hasN := sc.Many(csDigits)
    sc.Many(csDigits.Union(cs("+-*")).Not())
    var ops []string
    if hasN {
        ops = append(ops, n)
    }
    ops = append(ops, wordList(sc.TabEnd())...)
    for len(ops) < 3 {
        ops = append(ops, "")
    }
    word := prefixWordOr(text)
    syn := word
    if s, ok := prefixSyns[word]; ok {
        syn = s
    }
    b := ""
    if v.pending[best].kind == "BLOCK" {
        b = "BLOCK"
    }
    return &QRes{title: "PENDING", vals: []string{itoa(v.marks[best]), word, syn, b, ops[0], ops[1], ops[2]}}, true
}
