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

package syntax

import (
    "sort"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// liveOrig is the colors layout gave the fields live coloring changed, to
// put back when a line is as the file has it again; liveHL, the classes
// of the lines lexed as typed (screen -> line -> runs), for brackets.
var (
    liveOrig = map[*editor.Field][]editor.Run{}
    liveHL   = map[int]map[int][]editor.Run{}
)

// LiveReset: a new layout -- nothing changed yet.
func LiveReset() {
    liveOrig = map[*editor.Field][]editor.Run{}
    liveHL = map[int]map[int][]editor.Run{}
}

// liveFields is the DATA fields of line l on screen s, by column.
func liveFields(s, l int) []*editor.Field {
    var fs []*editor.Field
    for _, f := range editor.Scr.Fields {
        if f.Id.Kind == editor.FkData && f.Scr == s && f.Id.L == l && f.Id.Has >= 3 {
            fs = append(fs, f)
        }
    }
    sort.Slice(fs, func(i, j int) bool { return fs[i].Id.Col < fs[j].Id.Col })
    return fs
}

// liveText is line l of view v as it reads on screen s (fields fs): the
// file's text with what is typed over it, and whether anything is.
func liveText(v *editor.View, fs []*editor.Field, l int) (string, bool) {
    t := v.Lt(l)
    mod := false
    for i, f := range fs {
        mod = mod || f.Mdt
        rest := utils.From(t, f.Id.Col+len(f.Text))
        if i == len(fs)-1 && f.Tail != nil {
            rest = *f.Tail
        }
        t = utils.Left(t, f.Id.Col-1) + f.Text + rest
    }
    return utils.Trim(t), mod // (as the file would have it)
}

// liveColor colors fields fs (line l of view v) with the grammar's runs
// rs for the line, the colors layout gave them kept to put back.
func liveColor(v *editor.View, fs []*editor.Field, l int, rs []editor.Run) {
    area := editor.LineArea(v, l)
    for _, f := range fs {
        if _, ok := liveOrig[f]; !ok {
            liveOrig[f] = f.Runs
        }
        var out []editor.Run
        for _, x := range rs {
            a := utils.Imax(x.Off, f.Id.Col)
            b := utils.Imin(x.Off+x.N, f.Id.Col+f.Len)
            if a < b {
                out = append(out, editor.Run{Off: a - f.Id.Col + 1, N: b - a, Attr: Attr(v, x.Attr, area)})
            }
        }
        f.Runs = out
    }
}

// liveRestore puts back the colors layout gave fields fs.
func liveRestore(fs []*editor.Field) {
    for _, f := range fs {
        if r, ok := liveOrig[f]; ok {
            f.Runs = r
            delete(liveOrig, f)
        }
    }
}

// liveSyntax colors each screen's lines as typed (see the top).
func liveSyntax() {
    for s := 1; s <= len(editor.Screens); s++ {
        v := editor.Screens[s-1].View
        syn := Of(v.Fd)
        if syn == nil && v.Fd.SynAuto {
            syn = synPlainSpec()
        }
        delete(liveHL, s)
        if syn == nil || v.VerifyAreas != nil {
            continue
        }
        // the lines this screen shows, in order, and the first typed in
        var ls []int
        seen := map[int]bool{}
        first := 0
        for _, f := range editor.Scr.Fields {
            if f.Id.Kind == editor.FkData && f.Scr == s && f.Id.Has >= 3 && !seen[f.Id.L] &&
                editor.Firstl(v) <= f.Id.L && f.Id.L <= editor.Lastl(v) {
                seen[f.Id.L] = true
                ls = append(ls, f.Id.L)
                if f.Mdt && (first == 0 || f.Id.L < first) {
                    first = f.Id.L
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
        Runs(v, first)
        st := "INIT"
        if first > 1 {
            st = v.Ln(first - 1).State
        }
        hl := map[int][]editor.Run{}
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
                if Runs(v, k); st == v.Ln(k).Start {
                    st = v.Ln(k).State
                } else {
                    _, st, _ = Line(syn, v.Lt(k), st)
                }
            }
            prev = l
            text, mod := liveText(v, fs, l)
            Runs(v, l)
            if !mod && st == v.Ln(l).Start {
                // as the file has it: its own colors (and their marks)
                liveRestore(fs)
                st = v.Ln(l).State
                continue
            }
            rs, end, _ := Line(syn, text, st)
            hl[l] = rs
            liveColor(v, fs, l, rs)
            st = end
        }
    }
}

// liveSkips is the columns of line l in comments and strings: as lexed
// typed (screen s), else as the file has them.
func liveSkips(v *editor.View, s, l int) [][2]int {
    rs, ok := liveHL[s][l]
    if !ok {
        return bracketSkips(v, l)
    }
    var out [][2]int
    for _, x := range rs {
        if x.Attr == "COMMENT" || x.Attr == "STRING" {
            out = append(out, [2]int{x.Off, x.Off + x.N})
        }
    }
    return out
}

// liveLine is line l of view v as screen s shows it (typed or not).
func liveLine(v *editor.View, s, l int) string {
    t, _ := liveText(v, liveFields(s, l), l)
    return t
}

// liveMatchMax is how many lines a bracket's partner is looked for in.
const liveMatchMax = 5000

// liveMatch is the partner of the bracket at column c of line l (view v,
// screen s), in the text as typed: its line and column, ok false if it
// has none (or a bracket of another kind closes it first).
func liveMatch(v *editor.View, s, l, c int) (int, int, bool) {
    t := liveLine(v, s, l)
    open := openersCs.Has(t[c-1])
    dir := 1
    if !open {
        dir = -1
    }
    pair := func(b byte) byte { return utils.Imap(string([]byte{b}), "([{)]}", ")]}([{")[0] }
    stack := []byte{t[c-1]}
    k := l
    col := c
    for n := 0; n < liveMatchMax && k >= editor.Firstl(v) && k <= editor.Lastl(v); n++ {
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
            if !BracketsCs.Has(b) || bracketSkipped(skip, col) {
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
var ShowClass bool

// ClassAt is the syntax class at column c of the line field f shows ("" if
// no rule colors it).
func ClassAt(f *editor.Field, c int) string {
    s := f.Scr
    if s < 1 || s > len(editor.Screens) {
        return ""
    }
    v := editor.Screens[s-1].View
    l := f.Id.L
    if rs, ok := liveHL[s][l]; ok {
        for _, x := range rs {
            if x.Off <= c && c < x.Off+x.N {
                return x.Attr
            }
        }
        return ""
    }
    rs, ok := Runs(v, l)
    if !ok {
        return ""
    }
    for _, x := range rs {
        if x.Col <= c && c < x.Col+x.N {
            return x.Cls
        }
    }
    return ""
}
