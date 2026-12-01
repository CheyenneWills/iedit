// Matching brackets, folding, the gutter, auto-indent.
//
// Brackets are ( ) [ ] and { }, except in what the file's syntax colors
// as a COMMENT or a STRING.  Each file's brackets are matched in one pass
// (a stack), worked out again when it changes and something needs them.
//
// CMATCH moves to the partner of the bracket at the cursor.  FOLD hides
// the lines inside the block opened on the line at the cursor, or shows
// them again.  SET GUTTER ON shows two columns beside the text, for git's
// markers and folding.  SET AUTOINDENT ON: Enter in the text goes to the
// next line's first non-blank character, or the indentation of the line
// it left.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "sort"
    "strings"
)

// BMap is a file's brackets, matched.
type BMap struct {
    partner map[int][]int // bkey(line, column) -> [line, column], or empty: none
    foldend map[int]int   // line -> the line closing the longest block opened on it
}

var bhSaved []bhSave

type bhSave struct {
    f    *Field
    runs []Run
}

var (
    bracketsCs = cs("()[]{}")
    openersCs  = cs("([{")
)

func bkey(l, c int) int { return l*0x100000 + c }

// bracketMap is the brackets of view v's file, matched.
func bracketMap(v *View) *BMap {
    fd := v.fd
    if fd.brackets != nil {
        return fd.brackets
    }
    pt := map[int][]int{}
    fe := map[int]int{}
    type ob struct {
        l, c int
        ch   byte
    }
    var stack []ob
    for l := 1; l <= v.nl(); l++ {
        t := v.lt(l)
        if !hasAny(bracketsCs, t) {
            continue
        }
        skip := bracketSkips(v, l)
        for c := upto(bracketsCs, t, 1); c > 0; c = upto(bracketsCs, t, c+1) {
            if bracketSkipped(skip, c) {
                continue
            }
            ch := t[c-1]
            if openersCs.Has(ch) {
                stack = append(stack, ob{l, c, ch})
            } else if len(stack) > 0 && stack[len(stack)-1].ch == imap(string([]byte{ch}), ")]}", "([{")[0] {
                o := stack[len(stack)-1]
                stack = stack[:len(stack)-1]
                pt[bkey(l, c)] = []int{o.l, o.c}
                pt[bkey(o.l, o.c)] = []int{l, c}
                if l > o.l+1 {
                    fe[o.l] = imax(fe[o.l], l)
                }
            } else {
                pt[bkey(l, c)] = []int{}
            }
        }
    }
    for _, o := range stack {
        pt[bkey(o.l, o.c)] = []int{}
    }
    fd.brackets = &BMap{pt, fe}
    return fd.brackets
}

// bracketSkips is the columns of line l in comments and strings.
func bracketSkips(v *View, l int) [][2]int {
    var out [][2]int
    r, ok := synRuns(v, l)
    if !ok {
        return out
    }
    for _, x := range r {
        if x.cls == "COMMENT" || x.cls == "STRING" {
            out = append(out, [2]int{x.col, x.col + x.n})
        }
    }
    return out
}

func bracketSkipped(skip [][2]int, c int) bool {
    for _, x := range skip {
        if x[0] <= c && c < x[1] {
            return true
        }
    }
    return false
}

// bracketAt is the column of the bracket at column c of line l, or of
// the first one after it on the line.
func bracketAt(v *View, l, c int) (int, bool) {
    if l < 1 || l > v.nl() {
        return 0, false
    }
    t := v.lt(l)
    if c >= 1 && c <= len(t) && bracketsCs.Has(t[c-1]) {
        return c, true
    }
    p := upto(bracketsCs, t, c)
    return p, p > 0
}

// CMATCH and FOLD

// cmdCmatch: CMATCH.
func cmdCmatch(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, s)
    }
    bykey := v.bykey && v.aidpos != nil && v.aidpos[1] != 0
    l, c := v.cur, v.colptr
    if bykey {
        l, c = v.aidpos[0], v.aidpos[1]
    }
    c, ok := bracketAt(v, l, c)
    if !ok {
        return emsg(v, "No bracket here")
    }
    p, ok := bracketMap(v).partner[bkey(l, c)]
    if !ok {
        return emsg(v, "The bracket is in a comment or string")
    }
    if len(p) == 0 {
        return emsg(v, "No matching bracket")
    }
    if bykey {
        if _, shown := v.shown[p[0]]; !shown {
            v.cur = p[0]
        }
        showSpan(v, p[1], 1)
        v.cursor = dataCursor(v, p[0], p[1])
    } else {
        v.cur = p[0]
        v.colptr = p[1]
    }
    return succeed()
}

// cmdFold: FOLD [ALL].
func cmdFold(v *View, s string) (string, bool) {
    a := upper(trimBoth(s))
    if a == "ALL" {
        n := 0
        l := 1
        for l <= v.nl() {
            if e, ok := bracketMap(v).foldend[l]; ok {
                foldLines(v, l+1, e-1)
                n++
                l = e
            } else {
                l++
            }
        }
        msg(v, itoa(n)+" block(s) folded")
        return succeed()
    }
    if a != "" {
        return badOperand(v, s)
    }
    l := v.cur
    if v.bykey && v.aidpos != nil {
        l = v.aidpos[0]
    }
    if !(1 <= l && l <= v.nl()) {
        return emsg(v, "No block to fold here")
    }
    if l < v.nl() && !inDisplay(v, l+1) {
        e := v.nl()
        if x, ok := bracketMap(v).foldend[l]; ok {
            e = x - 1
        }
        for k := l + 1; k <= e; k++ {
            if inDisplay(v, k) {
                break
            }
            v.ln(k).sel = v.dispLo
        }
        return succeed()
    }
    e, ok := bracketMap(v).foldend[l]
    if !ok {
        return emsg(v, "No block to fold here")
    }
    foldLines(v, l+1, e-1)
    return succeed()
}

// foldLines hides lines a to b.
func foldLines(v *View, a, b int) {
    for k := a; k <= b; k++ {
        v.ln(k).sel = v.dispLo - 1
    }
    if a <= v.cur && v.cur <= b {
        v.cur = a - 1
    }
}

// foldMark is the gutter's folding mark for line l.
func foldMark(v *View, l int) (string, bool) {
    if _, ok := bracketMap(v).foldend[l]; !ok {
        return "", false
    }
    if l < v.nl() && !inDisplay(v, l+1) {
        return "\xE2\x96\xB8", true
    }
    return "\xE2\x96\xBE", true
}

// Coloring the brackets at the cursor

// bracketHook: the cursor has moved: color the bracket it is on and its
// partner.
func bracketHook() {
    // (last saved first: a field with both brackets in it was saved twice,
    // the second time with the first one colored)
    for i := len(bhSaved) - 1; i >= 0; i-- {
        bhSaved[i].f.runs = bhSaved[i].runs
    }
    bhSaved = nil
    // (the lines typed in colored as they now read: live.go)
    liveSyntax()
    i := scrCurfield()
    if i == 0 {
        return
    }
    f := scr.fields[i-1]
    if f.id.kind != fkData || f.id.has < 3 {
        return
    }
    if f.scr < 1 || f.scr > len(screens) {
        return
    }
    s := f.scr
    v := screens[s-1].view
    if v.verifyAreas != nil {
        return
    }
    l := f.id.l
    if l < 1 || l > v.nl() {
        return
    }
    // (the bracket at the cursor, else the one just before it -- one just
    // typed -- as the line reads now)
    t := liveLine(v, s, l)
    c := f.id.col + scr.ccol - f.col
    skip := liveSkips(v, s, l)
    isB := func(c int) bool { return c >= 1 && c <= len(t) && bracketsCs.Has(t[c-1]) && !bracketSkipped(skip, c) }
    if !isB(c) {
        if !isB(c - 1) {
            return
        }
        c--
    }
    typed := false
    for _, g := range scr.fields {
        if g.id.kind == fkData && g.scr == s && g.mdt {
            typed = true
            break
        }
    }
    var pl, pc int
    var ok bool
    if typed {
        pl, pc, ok = liveMatch(v, s, l, c)
    } else if p, has := bracketMap(v).partner[bkey(l, c)]; has && len(p) == 2 {
        pl, pc, ok = p[0], p[1], true
    }
    if !ok {
        bracketColorAt(v, s, l, c, "BRACKETERR")
        return
    }
    bracketColorAt(v, s, l, c, "BRACKET")
    bracketColorAt(v, s, pl, pc, "BRACKET")
}

// bracketColorAt colors column c of line l, where screen s shows it, with
// area's color (view v's).
func bracketColorAt(v *View, s, l, c int, area string) {
    for _, g := range scr.fields {
        if g.id.kind == fkData && g.scr == s && g.id.l == l && g.id.has >= 3 &&
            g.id.col <= c && c < g.id.col+g.len {
            bracketColor(v, g, c, area)
        }
    }
}

// bracketColor colors column c of the file in field f with area's
// color (view v's).
func bracketColor(v *View, f *Field, c int, area string) {
    bhSaved = append(bhSaved, bhSave{f, f.runs})
    r := append([]Run(nil), f.runs...)
    f.runs = append(r, Run{c - f.id.col + 1, 1, areaAttr(v, area, false)})
}

// Auto-indent

var indentWs = cs(" \t\xFF")

// indentRef is the nearest line above line l with something on it.
func indentRef(v *View, l int) (int, bool) {
    for {
        l--
        if l < 1 {
            return 0, false
        }
        if upto(indentWs.Not(), v.lt(l), 1) > 0 {
            return l, true
        }
    }
}

// indentWidth is the width of line l's indentation.
func indentWidth(v *View, l int) int {
    m := many(indentWs, v.lt(l), 1)
    if m == 0 {
        return 0
    }
    return m - 1
}

// leadTab: is line l indented with a tab?
func leadTab(v *View, l int) bool {
    if l < 1 || l > v.nl() {
        return false
    }
    t := v.lt(l)
    m := many(indentWs, t, 1)
    if m == 0 {
        return false
    }
    return strings.Contains(t[:m-1], "\t")
}

// indentLevel is the size of an indentation level by line l: SET INDENT
// n's, else guessed (indentStep).
func indentLevel(v *View, l int) int {
    if v.fd.indent > 0 {
        return v.fd.indent
    }
    return indentStep(v, l)
}

// indentStep is the indentation step of view v's file.
func indentStep(v *View, l int) int {
    if leadTab(v, l) && v.fd.tabsin != 0 {
        return v.fd.tabsin
    }
    cnt := map[int]int{}
    prev := 0
    for k := 1; k <= imin(v.nl(), 2000); k++ {
        if upto(indentWs.Not(), v.lt(k), 1) == 0 {
            continue
        }
        w := indentWidth(v, k)
        if d := w - prev; d > 0 {
            cnt[d]++
        }
        prev = w
    }
    best := 4
    var ks []int
    for d := range cnt {
        ks = append(ks, d)
    }
    sort.Ints(ks)
    for _, d := range ks {
        if cnt[d] > cnt[best] {
            best = d
        }
    }
    return best
}

// indentCol is the column the cursor goes to on line l, which is blank.
func indentCol(v *View, l int) int {
    r, ok := indentRef(v, l)
    if !ok {
        return 1
    }
    w := indentWidth(v, r)
    t := trimCBoth(v.lt(r), indentWs)
    if t != "" && indentOpeners(v).Has(t[len(t)-1]) {
        st := indentLevel(v, r)
        w += st
    }
    return w + 1
}

// indentOpeners is the characters that open an indented block.
func indentOpeners(v *View) Cset {
    if v.fd.syntax != nil && v.fd.syntax.name == "PYTHON" {
        return openersCs.Union(cs(":"))
    }
    return openersCs
}

// indentRetab is line text s typed on line l, which was blank: its
// leading blanks as tabs, if the line indentation follows uses tabs.
func indentRetab(v *View, l int, s string) string {
    n := 0
    if m := many(csBlank, s, 1); m > 0 {
        n = m - 1
    }
    if n == 0 || v.fd.tabsin == 0 {
        return s
    }
    r, ok := indentRef(v, l)
    if !ok {
        return s
    }
    if !leadTab(v, r) {
        return s
    }
    return repl("\t", n/v.fd.tabsin) + repl(" ", n%v.fd.tabsin) + from(s, n+1)
}

// indentCursor is the cursor for a line l just added.
func indentCursor(v *View, l int) *Cursor {
    if v.autoindent {
        if c := indentCol(v, l); c >= v.verifyL+v.hshift {
            return dataCursor(v, l, c)
        }
    }
    return fieldCursor(fidL(fkData, l), 1)
}

// SET and QUERY

func setAutoindent(v *View, s string) (string, bool) { return setOnoff(v, s, &v.autoindent, 0) }

func qAutoindent(v *View, a string) (*QRes, bool) {
    return qr("AUTOINDENT", onOff(v.autoindent))
}

// setGutter: GUTTER ON [LEFT|RIGHT] | OFF.
func setGutter(v *View, s string) (string, bool) {
    w := wordList(upper(s))
    if len(w) > 0 {
        switch w[0] {
        case "OFF":
            if len(w) == 1 {
                v.gutter = ""
                return succeed()
            }
        case "ON":
            if len(w) == 1 {
                v.gutter = "PREFIX"
                return succeed()
            }
            if len(w) == 2 {
                for _, x := range []string{"LEFT", "RIGHT"} {
                    if abbrev(w[1], x, 1) {
                        v.gutter = x
                        return succeed()
                    }
                }
            }
        }
    }
    if len(w) == 0 {
        return missingOperand(v)
    }
    return badOperand(v, s)
}

func qGutter(v *View, a string) (*QRes, bool) {
    if v.gutter == "" {
        return qr("GUTTER", "OFF")
    }
    return qr("GUTTER", "ON", gutterSide(v))
}

// gutterSide is the side the gutter is on, or "" if it is OFF.
func gutterSide(v *View) string {
    if v.gutter == "" {
        return ""
    }
    if v.gutter == "PREFIX" {
        if v.prefix == "RIGHT" {
            return "RIGHT"
        }
        return "LEFT"
    }
    return v.gutter
}
