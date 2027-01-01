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

package syntax

import (
    "sort"
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

var BhSaved []BhSave

type BhSave struct {
    F    *editor.Field
    Runs []editor.Run
}

var (
    BracketsCs = utils.Cs("()[]{}")
    openersCs  = utils.Cs("([{")
)

func Bkey(l, c int) int { return l*0x100000 + c }

// BracketMap is the brackets of view v's file, matched.
func BracketMap(v *editor.View) *editor.BMap {
    fd := v.Fd
    if fd.Brackets != nil {
        return fd.Brackets
    }
    pt := map[int][]int{}
    fe := map[int]int{}
    type ob struct {
        l, c int
        ch   byte
    }
    var stack []ob
    for l := 1; l <= v.Nl(); l++ {
        t := v.Lt(l)
        if !utils.HasAny(BracketsCs, t) {
            continue
        }
        skip := bracketSkips(v, l)
        for c := utils.Upto(BracketsCs, t, 1); c > 0; c = utils.Upto(BracketsCs, t, c+1) {
            if bracketSkipped(skip, c) {
                continue
            }
            ch := t[c-1]
            if openersCs.Has(ch) {
                stack = append(stack, ob{l, c, ch})
            } else if len(stack) > 0 && stack[len(stack)-1].ch == utils.Imap(string([]byte{ch}), ")]}", "([{")[0] {
                o := stack[len(stack)-1]
                stack = stack[:len(stack)-1]
                pt[Bkey(l, c)] = []int{o.l, o.c}
                pt[Bkey(o.l, o.c)] = []int{l, c}
                if l > o.l+1 {
                    fe[o.l] = utils.Imax(fe[o.l], l)
                }
            } else {
                pt[Bkey(l, c)] = []int{}
            }
        }
    }
    for _, o := range stack {
        pt[Bkey(o.l, o.c)] = []int{}
    }
    fd.Brackets = &editor.BMap{Partner: pt, Foldend: fe}
    return fd.Brackets
}

// bracketSkips is the columns of line l in comments and strings.
func bracketSkips(v *editor.View, l int) [][2]int {
    var out [][2]int
    r, ok := Runs(v, l)
    if !ok {
        return out
    }
    for _, x := range r {
        if x.Cls == "COMMENT" || x.Cls == "STRING" {
            out = append(out, [2]int{x.Col, x.Col + x.N})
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

// BracketAt is the column of the bracket at column c of line l, or of
// the first one after it on the line.
func BracketAt(v *editor.View, l, c int) (int, bool) {
    if l < 1 || l > v.Nl() {
        return 0, false
    }
    t := v.Lt(l)
    if c >= 1 && c <= len(t) && BracketsCs.Has(t[c-1]) {
        return c, true
    }
    p := utils.Upto(BracketsCs, t, c)
    return p, p > 0
}

// FoldLines hides lines a to b.
func FoldLines(v *editor.View, a, b int) {
    for k := a; k <= b; k++ {
        v.Ln(k).Sel = v.DispLo - 1
    }
    if a <= v.Cur && v.Cur <= b {
        v.Cur = a - 1
    }
}

// FoldMark is the gutter's folding mark for line l.
func FoldMark(v *editor.View, l int) (string, bool) {
    if _, ok := BracketMap(v).Foldend[l]; !ok {
        return "", false
    }
    if l < v.Nl() && !editor.InDisplay(v, l+1) {
        return "\xE2\x96\xB8", true
    }
    return "\xE2\x96\xBE", true
}

// Coloring the brackets at the cursor

// BracketHook: the cursor has moved: color the bracket it is on and its
// partner.
func BracketHook() {
    // (last saved first: a field with both brackets in it was saved twice,
    // the second time with the first one colored)
    for i := len(BhSaved) - 1; i >= 0; i-- {
        BhSaved[i].F.Runs = BhSaved[i].Runs
    }
    BhSaved = nil
    // (the lines typed in colored as they now read: live.go)
    liveSyntax()
    i := ScrCurfield()
    if i == 0 {
        return
    }
    f := editor.Scr.Fields[i-1]
    if f.Id.Kind != editor.FkData || f.Id.Has < 3 {
        return
    }
    if f.Scr < 1 || f.Scr > len(editor.Screens) {
        return
    }
    s := f.Scr
    v := editor.Screens[s-1].View
    if v.VerifyAreas != nil {
        return
    }
    l := f.Id.L
    if l < 1 || l > v.Nl() {
        return
    }
    // (the bracket at the cursor, else the one just before it -- one just
    // typed -- as the line reads now)
    t := liveLine(v, s, l)
    c := f.Id.Col + editor.Scr.Ccol - f.Col
    skip := liveSkips(v, s, l)
    isB := func(c int) bool { return c >= 1 && c <= len(t) && BracketsCs.Has(t[c-1]) && !bracketSkipped(skip, c) }
    if !isB(c) {
        if !isB(c - 1) {
            return
        }
        c--
    }
    typed := false
    for _, g := range editor.Scr.Fields {
        if g.Id.Kind == editor.FkData && g.Scr == s && g.Mdt {
            typed = true
            break
        }
    }
    var pl, pc int
    var ok bool
    if typed {
        pl, pc, ok = liveMatch(v, s, l, c)
    } else if p, has := BracketMap(v).Partner[Bkey(l, c)]; has && len(p) == 2 {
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
func bracketColorAt(v *editor.View, s, l, c int, area string) {
    for _, g := range editor.Scr.Fields {
        if g.Id.Kind == editor.FkData && g.Scr == s && g.Id.L == l && g.Id.Has >= 3 &&
            g.Id.Col <= c && c < g.Id.Col+g.Len {
            bracketColor(v, g, c, area)
        }
    }
}

// bracketColor colors column c of the file in field f with area's
// color (view v's).
func bracketColor(v *editor.View, f *editor.Field, c int, area string) {
    BhSaved = append(BhSaved, BhSave{f, f.Runs})
    r := append([]editor.Run(nil), f.Runs...)
    f.Runs = append(r, editor.Run{Off: c - f.Id.Col + 1, N: 1, Attr: editor.AreaAttr(v, area, false)})
}

// indentRef is the nearest line above line l with something on it.
func indentRef(v *editor.View, l int) (int, bool) {
    for {
        l--
        if l < 1 {
            return 0, false
        }
        if utils.Upto(editor.IndentWs.Not(), v.Lt(l), 1) > 0 {
            return l, true
        }
    }
}

// indentWidth is the width of line l's indentation.
func indentWidth(v *editor.View, l int) int {
    m := utils.Many(editor.IndentWs, v.Lt(l), 1)
    if m == 0 {
        return 0
    }
    return m - 1
}

// leadTab: is line l indented with a tab?
func leadTab(v *editor.View, l int) bool {
    if l < 1 || l > v.Nl() {
        return false
    }
    t := v.Lt(l)
    m := utils.Many(editor.IndentWs, t, 1)
    if m == 0 {
        return false
    }
    return strings.Contains(t[:m-1], "\t")
}

// IndentLevel is the size of an indentation level by line l: SET INDENT
// n's, else guessed (indentStep).
func IndentLevel(v *editor.View, l int) int {
    if v.Fd.Indent > 0 {
        return v.Fd.Indent
    }
    return IndentStep(v, l)
}

// IndentStep is the indentation step of view v's file.
func IndentStep(v *editor.View, l int) int {
    if leadTab(v, l) && v.Fd.Tabsin != 0 {
        return v.Fd.Tabsin
    }
    cnt := map[int]int{}
    prev := 0
    for k := 1; k <= utils.Imin(v.Nl(), 2000); k++ {
        if utils.Upto(editor.IndentWs.Not(), v.Lt(k), 1) == 0 {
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

// IndentCol is the column the cursor goes to on line l, which is blank.
func IndentCol(v *editor.View, l int) int {
    r, ok := indentRef(v, l)
    if !ok {
        return 1
    }
    w := indentWidth(v, r)
    t := utils.TrimCBoth(v.Lt(r), editor.IndentWs)
    if t != "" && IndentOpeners(v).Has(t[len(t)-1]) {
        st := IndentLevel(v, r)
        w += st
    }
    return w + 1
}

// IndentOpeners is the characters that open an indented block.
func IndentOpeners(v *editor.View) utils.Cset {
    if Of(v.Fd) != nil && Of(v.Fd).Name == "PYTHON" {
        return openersCs.Union(utils.Cs(":"))
    }
    return openersCs
}

// IndentRetab is line text s typed on line l, which was blank: its
// leading blanks as tabs, if the line indentation follows uses tabs.
func IndentRetab(v *editor.View, l int, s string) string {
    n := 0
    if m := utils.Many(utils.CsBlank, s, 1); m > 0 {
        n = m - 1
    }
    if n == 0 || v.Fd.Tabsin == 0 {
        return s
    }
    r, ok := indentRef(v, l)
    if !ok {
        return s
    }
    if !leadTab(v, r) {
        return s
    }
    return utils.Repl("\t", n/v.Fd.Tabsin) + utils.Repl(" ", n%v.Fd.Tabsin) + utils.From(s, n+1)
}

// IndentCursor is the cursor for a line l just added.
func IndentCursor(v *editor.View, l int) *editor.Cursor {
    if v.Autoindent {
        if c := IndentCol(v, l); c >= v.VerifyL+v.Hshift {
            return editor.DataCursor(v, l, c)
        }
    }
    return editor.FieldCursor(editor.FidL(editor.FkData, l), 1)
}

// GutterSide is the side the gutter is on, or "" if it is OFF.
func GutterSide(v *editor.View) string {
    if v.Gutter == "" {
        return ""
    }
    if v.Gutter == "PREFIX" {
        if v.Prefix == "RIGHT" {
            return "RIGHT"
        }
        return "LEFT"
    }
    return v.Gutter
}

func init() { editor.IndentCol = IndentCol }

func init() { editor.IndentStep = IndentStep }
