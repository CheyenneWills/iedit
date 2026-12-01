// Live coloring: the screen kept colored while it is typed on, before an
// attention key sends what was typed to the file.
//
// After each key, the lines of a screen that have been typed in are
// colored again by the file's grammar, as they now read on the screen;
// what that changes -- a comment or string opened or closed -- is carried
// down the lines below, as far as the bottom of the screen, until the
// states agree with the file's again.  (A line's state as it starts comes
// from the file, so what was opened above the top of the screen counts.)
// The bracket at the cursor (or just before it) and its partner are
// matched the same way: in the text as typed.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import "sort"

// liveOrig is the colors layout gave the fields live coloring changed, to
// put back when a line is as the file has it again; liveHL, the classes
// of the lines lexed as typed (screen -> line -> runs), for brackets.
var (
    liveOrig = map[*Field][]Run{}
    liveHL   = map[int]map[int][]Run{}
)

// liveReset: a new layout -- nothing changed yet.
func liveReset() {
    liveOrig = map[*Field][]Run{}
    liveHL = map[int]map[int][]Run{}
}

// liveFields is the DATA fields of line l on screen s, by column.
func liveFields(s, l int) []*Field {
    var fs []*Field
    for _, f := range scr.fields {
        if f.id.kind == fkData && f.scr == s && f.id.l == l && f.id.has >= 3 {
            fs = append(fs, f)
        }
    }
    sort.Slice(fs, func(i, j int) bool { return fs[i].id.col < fs[j].id.col })
    return fs
}

// liveText is line l of view v as it reads on screen s (fields fs): the
// file's text with what is typed over it, and whether anything is.
func liveText(v *View, fs []*Field, l int) (string, bool) {
    t := v.lt(l)
    mod := false
    for i, f := range fs {
        mod = mod || f.mdt
        rest := from(t, f.id.col+len(f.text))
        if i == len(fs)-1 && f.tail != nil {
            rest = *f.tail
        }
        t = left(t, f.id.col-1) + f.text + rest
    }
    return trim(t), mod // (as the file would have it)
}

// liveColor colors fields fs (line l of view v) with the grammar's runs
// rs for the line, the colors layout gave them kept to put back.
func liveColor(v *View, fs []*Field, l int, rs []Run) {
    area := lineArea(v, l)
    for _, f := range fs {
        if _, ok := liveOrig[f]; !ok {
            liveOrig[f] = f.runs
        }
        var out []Run
        for _, x := range rs {
            a := imax(x.off, f.id.col)
            b := imin(x.off+x.n, f.id.col+f.len)
            if a < b {
                out = append(out, Run{a - f.id.col + 1, b - a, synAttr(v, x.attr, area)})
            }
        }
        f.runs = out
    }
}

// liveRestore puts back the colors layout gave fields fs.
func liveRestore(fs []*Field) {
    for _, f := range fs {
        if r, ok := liveOrig[f]; ok {
            f.runs = r
            delete(liveOrig, f)
        }
    }
}

// liveSyntax colors each screen's lines as typed (see the top).
func liveSyntax() {
    for s := 1; s <= len(screens); s++ {
        v := screens[s-1].view
        syn := v.fd.syntax
        if syn == nil && v.fd.synAuto {
            syn = synPlainSpec()
        }
        delete(liveHL, s)
        if syn == nil || v.verifyAreas != nil {
            continue
        }
        // the lines this screen shows, in order, and the first typed in
        var ls []int
        seen := map[int]bool{}
        first := 0
        for _, f := range scr.fields {
            if f.id.kind == fkData && f.scr == s && f.id.has >= 3 && !seen[f.id.l] &&
                firstl(v) <= f.id.l && f.id.l <= lastl(v) {
                seen[f.id.l] = true
                ls = append(ls, f.id.l)
                if f.mdt && (first == 0 || f.id.l < first) {
                    first = f.id.l
                }
            }
        }
        sort.Ints(ls)
        if first == 0 {
            for _, l := range ls {
                liveRestore(liveFields(s, l))
            }
            continue
        }
        // (the file's states up to there: what is above the screen too)
        synRuns(v, first)
        st := "INIT"
        if first > 1 {
            st = v.ln(first - 1).state
        }
        hl := map[int][]Run{}
        liveHL[s] = hl
        prev := 0
        for _, l := range ls {
            fs := liveFields(s, l)
            if l < first {
                liveRestore(fs)
                continue
            }
            // (lines not shown between -- excluded, say -- carry it on)
            for k := prev + 1; prev != 0 && k < l; k++ {
                if synRuns(v, k); st == v.ln(k).start {
                    st = v.ln(k).state
                } else {
                    _, st, _ = synLine(syn, v.lt(k), st)
                }
            }
            prev = l
            text, mod := liveText(v, fs, l)
            synRuns(v, l)
            if !mod && st == v.ln(l).start {
                // as the file has it: its own colors (and their marks)
                liveRestore(fs)
                st = v.ln(l).state
                continue
            }
            rs, end, _ := synLine(syn, text, st)
            hl[l] = rs
            liveColor(v, fs, l, rs)
            st = end
        }
    }
}

// liveSkips is the columns of line l in comments and strings: as lexed
// typed (screen s), else as the file has them.
func liveSkips(v *View, s, l int) [][2]int {
    rs, ok := liveHL[s][l]
    if !ok {
        return bracketSkips(v, l)
    }
    var out [][2]int
    for _, x := range rs {
        if x.attr == "COMMENT" || x.attr == "STRING" {
            out = append(out, [2]int{x.off, x.off + x.n})
        }
    }
    return out
}

// liveLine is line l of view v as screen s shows it (typed or not).
func liveLine(v *View, s, l int) string {
    t, _ := liveText(v, liveFields(s, l), l)
    return t
}

// liveMatchMax is how many lines a bracket's partner is looked for in.
const liveMatchMax = 5000

// liveMatch is the partner of the bracket at column c of line l (view v,
// screen s), in the text as typed: its line and column, ok false if it
// has none (or a bracket of another kind closes it first).
func liveMatch(v *View, s, l, c int) (int, int, bool) {
    t := liveLine(v, s, l)
    open := openersCs.Has(t[c-1])
    dir := 1
    if !open {
        dir = -1
    }
    pair := func(b byte) byte { return imap(string([]byte{b}), "([{)]}", ")]}([{")[0] }
    stack := []byte{t[c-1]}
    k := l
    col := c
    for n := 0; n < liveMatchMax && k >= firstl(v) && k <= lastl(v); n++ {
        if k != l {
            t = liveLine(v, s, k)
            col = 1
            if dir < 0 {
                col = len(t)
            }
        } else {
            col += dir
        }
        skip := liveSkips(v, s, k)
        for ; col >= 1 && col <= len(t); col += dir {
            b := t[col-1]
            if !bracketsCs.Has(b) || bracketSkipped(skip, col) {
                continue
            }
            if openersCs.Has(b) == open {
                stack = append(stack, b)
                continue
            }
            if pair(b) != stack[len(stack)-1] {
                return 0, 0, false
            }
            stack = stack[:len(stack)-1]
            if len(stack) == 0 {
                return k, col, true
            }
        }
        k += dir
    }
    return 0, 0, false
}

// SET SHOWCLASS ON: the syntax class at the cursor on the status row, as
// the line reads on the screen (typed or not).
var showClass bool

func setShowclass(v *View, s string) (string, bool) { return setOnoff(v, s, &showClass, 0) }

func qShowclass(v *View, a string) (*QRes, bool) { return qr("SHOWCLASS", onOff(showClass)) }

// classAt is the syntax class at column c of the line field f shows ("" if
// no rule colors it).
func classAt(f *Field, c int) string {
    s := f.scr
    if s < 1 || s > len(screens) {
        return ""
    }
    v := screens[s-1].view
    l := f.id.l
    if rs, ok := liveHL[s][l]; ok {
        for _, x := range rs {
            if x.off <= c && c < x.off+x.n {
                return x.attr
            }
        }
        return ""
    }
    rs, ok := synRuns(v, l)
    if !ok {
        return ""
    }
    for _, x := range rs {
        if x.col <= c && c < x.col+x.n {
            return x.cls
        }
    }
    return ""
}
