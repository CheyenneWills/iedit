// Changing the file: primitives, undo, and the commands that change
// lines.
//
// Every change to a file's lines goes through a primitive here, and each
// primitive logs what is needed to reverse it in the view's open undo
// step.  One attention (Enter, a PF key, ...) is one undo step: the main
// loop calls beginStep() before handling it and endStep() after.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "sort"
    "strings"
)

const (
    UNDO_MAX    = 100
    RECOVER_MAX = 10000 // deleted lines kept for RECOVER
)

var recoverBuf []string // lines deleted, for RECOVER (UTF-8; last last)

// lineTexts is the texts of lines a..b.
func lineTexts(v *View, a, b int) []string {
    var l []string
    for i := a; i <= b; i++ {
        l = append(l, v.lt(i))
    }
    return l
}

// lineSels is the selection levels of lines a..b.
func lineSels(v *View, a, b int) []int {
    var l []int
    for i := a; i <= b; i++ {
        l = append(l, v.ln(i).sel)
    }
    return l
}

// lineChanged: line l's text has changed: what syntax coloring had for
// it, and for the lines after it, may be out of date.
func lineChanged(v *View, l int) {
    ln := v.ln(l)
    ln.hl = nil
    ln.hlOK = false
    ln.sem = nil
    ln.semSet = false
    v.fd.brackets = nil
    if v.fd.synFrom == 0 || l < v.fd.synFrom {
        v.fd.synFrom = l
    }
    v.fd.lspDirty = true
    gitChanged(v)
}

// setLineAttrs gives line l selection level sel and tag (as TAG), logging
// what it had (an A entry).
func setLineAttrs(v *View, l, sel int, tag bool) {
    r := v.ln(l)
    if r.sel == sel && r.tag == tag {
        return
    }
    if v.step != nil {
        v.step.e = append(v.step.e, UEntry{kind: "A", l: l, n: r.sel, tag: r.tag})
    }
    r.sel, r.tag = sel, tag
}

// setNames puts line names (or marks) at places, logging where they were
// (an N entry; place 0 takes the name away).
func setNames(v *View, names []PtSave) {
    var old []PtSave
    for _, p := range names {
        old = append(old, PtSave{p.t, p.k, p.t[p.k]})
        if p.p == 0 {
            delete(p.t, p.k)
        } else {
            p.t[p.k] = p.p
        }
    }
    if v.step != nil && len(old) > 0 {
        v.step.e = append(v.step.e, UEntry{kind: "N", pts: old})
    }
}

// replaceLine replaces line l with text, logging the old text.  False if
// unchanged.
func replaceLine(v *View, l int, text string) bool {
    if v.fd.readonly {
        roRefused = true
        return false
    }
    text = tabNormalize(v, text)
    if v.lt(l) == text {
        return false
    }
    if v.step != nil {
        v.step.e = append(v.step.e, UEntry{kind: "R", l: l, text: v.lt(l), tabs: v.fd.tabsin != 0})
    }
    v.fd.savedIn = false // (a change after a SAVE in the same step is not saved)
    v.ln(l).text = text
    v.ln(l).alt = true
    v.ln(l).chg = true
    lineChanged(v, l)
    journalNote(v, []string{"R " + itoa(l), rawText(v, text)})
    return true
}

// insertLines inserts the strings in nw after line after (0: at the top).
// New lines get the low DISPLAY selection level, unless sels gives their
// levels.
func insertLines(v *View, after int, nw []string, sels []int) bool {
    if len(nw) == 0 {
        return false
    }
    if v.fd.readonly {
        roRefused = true
        return false
    }
    recs := make([]*Line, len(nw))
    for i, t := range nw {
        sel := v.dispLo
        if sels != nil && i < len(sels) {
            sel = sels[i]
        }
        recs[i] = &Line{text: tabNormalize(v, t), sel: sel, alt: true, added: true}
    }
    return insertRecs(v, after, recs)
}

// insertRecs inserts the line records recs after line after.
func insertRecs(v *View, after int, recs []*Line) bool {
    n := len(recs)
    if n == 0 {
        return false
    }
    old := v.fd.lines
    nl := make([]*Line, 0, len(old)+n)
    nl = append(nl, old[:after]...)
    nl = append(nl, recs...)
    nl = append(nl, old[after:]...)
    v.fd.lines = nl
    for k := after + 1; k <= after+n; k++ {
        lineChanged(v, k)
    }
    for _, t := range []map[string]int{v.points, v.marks} {
        for k, p := range t {
            if p > after {
                t[k] = p + n
            }
        }
    }
    // every view of the file keeps its place
    for _, w := range v.fd.views {
        if w.cur > after {
            w.cur += n
        }
        if w.rangeLo != 0 {
            if after < w.rangeLo-1 {
                w.rangeLo += n
                w.rangeHi += n
            } else if after <= w.rangeHi {
                w.rangeHi += n
            }
        }
    }
    if v.step != nil {
        v.step.e = append(v.step.e, UEntry{kind: "I", l: after, n: n})
    }
    v.fd.savedIn = false // (a change after a SAVE in the same step is not saved)
    j := []string{"I " + itoa(after) + " " + itoa(n)}
    for _, r := range recs {
        j = append(j, rawText(v, r.text))
    }
    journalNote(v, j)
    return true
}

// deleteSaved deletes n lines from line first as deleteLines does,
// keeping them for RECOVER.
func deleteSaved(v *View, first, n int) bool {
    if v.fd.readonly {
        roRefused = true // (refused: nothing kept for RECOVER)
        return false
    }
    var gone []string
    for l := first; l <= imin(first+n-1, v.nl()); l++ {
        gone = append(gone, toUTF8(v, v.lt(l)))
    }
    keepForRecover(gone)
    return deleteLines(v, first, n)
}

// keepForRecover adds lines deleted (in the file's order) to what
// RECOVER brings back.
func keepForRecover(lines []string) {
    recoverBuf = append(recoverBuf, lines...)
    if len(recoverBuf) > RECOVER_MAX {
        recoverBuf = recoverBuf[len(recoverBuf)-RECOVER_MAX:]
    }
}

// cmdRecover: RECover [n|*].
func cmdRecover(v *View, s string) (string, bool) {
    s = trimBoth(s)
    var n int
    if s == "" {
        n = 1
    } else if s == "*" {
        n = len(recoverBuf)
    } else {
        x, ok := integer(s)
        if !ok || x <= 0 {
            return badOperand(v, s)
        }
        n = x
    }
    if len(recoverBuf) == 0 {
        return emsg(v, "No line(s) to recover")
    }
    if n > len(recoverBuf) {
        n = len(recoverBuf)
    }
    nw := make([]string, 0, n)
    for i := 0; i < n; i++ {
        l := recoverBuf[len(recoverBuf)-1]
        recoverBuf = recoverBuf[:len(recoverBuf)-1]
        nw = append([]string{fromUTF8Or(v, l)}, nw...)
    }
    at := imax(tofl(v), imin(v.cur, eofl(v))-1) // (within SET RANGE)
    insertLines(v, at, nw, nil)
    v.fd.alt++
    v.cur = at + 1
    msg(v, itoa(n)+" line(s) recovered")
    return succeed()
}

// deleteLines deletes n lines starting at line first.
func deleteLines(v *View, first, n int) bool {
    n = imin(n, v.nl()-first+1)
    if n <= 0 {
        return false
    }
    if v.fd.readonly {
        roRefused = true
        return false
    }
    removed := append([]*Line(nil), v.fd.lines[first-1:first-1+n]...)
    var pts []PtSave
    for _, t := range []map[string]int{v.points, v.marks} {
        for _, k := range sortedKeys(t) {
            p := t[k]
            if first <= p && p < first+n {
                pts = append(pts, PtSave{t, k, p})
                delete(t, k)
            } else if p >= first+n {
                t[k] = p - n
            }
        }
    }
    old := v.fd.lines
    nl := make([]*Line, 0, len(old)-n)
    nl = append(nl, old[:first-1]...)
    nl = append(nl, old[first-1+n:]...)
    v.fd.lines = nl
    if first <= v.nl() {
        lineChanged(v, first)
    } else {
        if v.fd.synFrom == 0 || first < v.fd.synFrom {
            v.fd.synFrom = first
        }
        v.fd.brackets = nil
        v.fd.lspDirty = true
        gitChanged(v)
    }
    for _, w := range v.fd.views {
        if w.cur >= first+n {
            w.cur -= n
        } else if w.cur >= first {
            w.cur = first
        }
        if w.rangeLo != 0 {
            w.rangeHi -= imax(0, imin(first+n-1, w.rangeHi)-first+1)
            w.rangeLo -= imax(0, imin(first+n-1, w.rangeLo-1)-first+1)
            if w.rangeLo > w.rangeHi {
                w.rangeLo, w.rangeHi = 0, 0
            }
        }
    }
    if v.step != nil {
        v.step.e = append(v.step.e, UEntry{kind: "D", l: first, recs: removed, pts: pts, tabs: v.fd.tabsin != 0})
    }
    v.fd.savedIn = false // (a change after a SAVE in the same step is not saved)
    journalNote(v, []string{"D " + itoa(first) + " " + itoa(n)})
    return true
}

func sortedKeys(t map[string]int) []string {
    k := make([]string, 0, len(t))
    for x := range t {
        k = append(k, x)
    }
    sort.Strings(k)
    return k
}

// Tabs
//
// A tab is kept as a real tab character, so it is saved exactly as it was
// read.  For display and editing it is followed by TAB_FILL bytes out to
// the next tab stop (TABSIN n, default 8).  Every changed line is
// normalized.  Saving drops the fillers.  With TABSIN OFF a tab is just
// one column.

func tabCompress(s string) string {
    if !strings.Contains(s, TAB_FILL) {
        return s
    }
    return strings.ReplaceAll(s, TAB_FILL, "")
}

func tabExpand(v *View, s string) string {
    return tabExpandAt(v, s, 1)
}

// tabExpandAt is text s with each tab followed by its TAB_FILL bytes to
// the next tab stop, s starting in column col; s with TABSIN OFF.
func tabExpandAt(v *View, s string, col int) string {
    if v.fd.tabsin == 0 || !strings.Contains(s, "\t") {
        return s
    }
    var out strings.Builder
    n := imax(0, col-1)
    for i := 0; i < len(s); i++ {
        if s[i] == '\t' {
            w := v.fd.tabsin - n%v.fd.tabsin
            out.WriteByte('\t')
            out.WriteString(repl(TAB_FILL, w-1))
            n += w
        } else {
            out.WriteByte(s[i])
            n++
        }
    }
    return out.String()
}

func tabNormalize(v *View, s string) string {
    // (with TABSIN OFF there are no fillers: byte FF is a character, ÿ
    // in Latin-1)
    if v.fd.tabsin == 0 {
        return s
    }
    return tabExpand(v, tabCompress(s))
}

// rawText is line text s of view v as the file would have it.
func rawText(v *View, s string) string {
    if v.fd.tabsin != 0 {
        s = tabCompress(s)
    }
    return encodeLine(v.codec, s)
}

func beginStep(v *View) {
    v.step = &Step{}
    v.fd.alt0 = v.fd.alt
    v.fd.savedIn = false
}

// endStep ends the step: if it changed anything, it becomes an undo
// step.
func endStep(v *View) {
    fd := v.fd
    if v.step != nil && len(v.step.e) > 0 {
        d := fd.alt - fd.alt0
        if d <= 0 {
            d = 1
        }
        fd.stepalt[v.step] = d
        fd.undo = append([]*Step{v.step}, fd.undo...)
        for len(fd.undo) > UNDO_MAX {
            delete(fd.stepalt, fd.undo[len(fd.undo)-1])
            fd.undo = fd.undo[:len(fd.undo)-1]
        }
        for _, s := range fd.redo {
            delete(fd.stepalt, s)
        }
        fd.redo = nil
        if fd.savepos >= 0 && fd.savepos > fd.upos {
            fd.savepos = -1
        }
        fd.upos++
        if fd.savedIn {
            fd.savepos = fd.upos
            fd.alt = 0
        }
    }
    v.step = nil
    fd.savedIn = false
}

// cmdUndo: UNDO [n|*].
func cmdUndo(v *View, s string) (string, bool) {
    return undoRedo(v, s, true)
}

// cmdRedo: REDO [n|*].
func cmdRedo(v *View, s string) (string, bool) {
    return undoRedo(v, s, false)
}

// undoRedo reverses n steps taken from the undo (or redo) list.
func undoRedo(v *View, s string, isUndo bool) (string, bool) {
    if v.fd.readonly {
        return emsg(v, roMessage)
    }
    // (changes made earlier in this step -- DELETE 5#UNDO -- become a
    // step of their own first: what is undone is reversed on the lines
    // as they are now)
    if v.step != nil && len(v.step.e) > 0 {
        endStep(v)
        beginStep(v)
    }
    fd := v.fd
    from, onto := &fd.undo, &fd.redo
    what, doneWord := "undo", "undone"
    if !isUndo {
        from, onto = &fd.redo, &fd.undo
        what, doneWord = "redo", "redone"
    }
    s = trimBoth(s)
    var n int
    if s == "" {
        n = 1
    } else if s == "*" {
        n = len(*from)
    } else {
        x, ok := number(s)
        if !ok || x <= 0 {
            return badOperand(v, s)
        }
        n = x
    }
    if len(*from) == 0 {
        return emsg(v, "Nothing to "+what)
    }
    done := 0
    saved := v.step
    fd.brackets = nil
    // (the first line changed back or again, of the last step)
    at := -1
    note := func(l int) {
        if at < 0 || l < at {
            at = l
        }
    }
    for done < n && len(*from) > 0 {
        step := (*from)[0]
        *from = (*from)[1:]
        d, ok := fd.stepalt[step]
        if !ok {
            d = 1
        }
        delete(fd.stepalt, step)
        v.step = &Step{}
        at = -1
        for i := len(step.e) - 1; i >= 0; i-- {
            e := step.e[i]
            switch e.kind {
            case "R":
                note(e.l)
                v.step.e = append(v.step.e, UEntry{kind: "R", l: e.l, text: v.lt(e.l), tabs: v.fd.tabsin != 0})
                text := e.text
                if e.tabs && v.fd.tabsin == 0 {
                    text = tabCompress(text)
                }
                text = tabNormalize(v, text)
                v.ln(e.l).text = text
                v.ln(e.l).alt = true
                lineChanged(v, e.l)
                journalNote(v, []string{"R " + itoa(e.l), rawText(v, text)})
            case "I":
                note(e.l + 1)
                deleteLines(v, e.l+1, e.n)
            case "D":
                recs := e.recs
                if e.tabs || v.fd.tabsin != 0 {
                    recs = make([]*Line, len(e.recs))
                    for i, r := range e.recs {
                        c := *r
                        if e.tabs && v.fd.tabsin == 0 {
                            c.text = tabCompress(c.text)
                        } else if v.fd.tabsin != 0 {
                            c.text = tabNormalize(v, c.text)
                        }
                        recs[i] = &c
                    }
                }
                note(e.l)
                insertRecs(v, e.l-1, recs)
                for _, p := range e.pts {
                    p.t[p.k] = p.p
                }
            case "A":
                note(e.l)
                setLineAttrs(v, e.l, e.n, e.tag)
            case "N":
                setNames(v, e.pts)
            }
        }
        *onto = append([]*Step{v.step}, *onto...)
        fd.stepalt[v.step] = d
        for len(*onto) > UNDO_MAX {
            delete(fd.stepalt, (*onto)[len(*onto)-1])
            *onto = (*onto)[:len(*onto)-1]
        }
        dir := 1
        if isUndo {
            dir = -1
        }
        undoAlt(fd, d, dir)
        done++
    }
    v.step = saved
    v.cur = imax(tofl(v), imin(v.cur, eofl(v)))
    // (the line changed back, or again, becomes current)
    if at >= 0 && v.nl() > 0 {
        v.cur = imax(firstl(v), imin(at, lastl(v)))
    }
    msg(v, itoa(done)+" change(s) "+doneWord)
    return succeed()
}

// undoAlt: ALT after a step that added d to it is undone (dir -1) or
// redone (dir 1).
func undoAlt(fd *FData, d, dir int) {
    toward := false
    if fd.savepos < 0 {
        if dir < 0 {
            toward = true
        }
    } else if (dir < 0 && fd.upos > fd.savepos) || (dir > 0 && fd.upos < fd.savepos) {
        toward = true
    }
    fd.upos += dir
    if fd.savepos >= 0 && fd.upos == fd.savepos {
        fd.alt = 0
    } else if toward {
        fd.alt = imax(1, fd.alt-d)
    } else {
        fd.alt = fd.alt + d
    }
}

// ChangeOp is the parsed operands of CHANGE.
type ChangeOp struct {
    s1, s2 string
    t      *Target
    n      int // 0 for *
    m      int
}

// parseChange parses CHANGE operands.
func parseChange(v *View, s string) (*ChangeOp, bool) {
    sc := scan(s)
    sc.Blanks()
    delim, ok := sc.Move(1)
    if !ok {
        missingOperand(v)
        return nil, false
    }
    dc := cs(delim)
    s1 := sc.UptoOrEnd(dc)
    var s2 string
    if sc.Match(delim) {
        s2 = sc.UptoOrEnd(dc)
        sc.Match(delim)
    } else {
        s2 = ""
    }
    s1, ok = hexOperand(s1)
    if !ok {
        emsg(v, "Invalid hexadecimal string")
        return nil, false
    }
    s2, ok = hexOperand(s2)
    if !ok {
        emsg(v, "Invalid hexadecimal string")
        return nil, false
    }
    sc.Blanks()
    var t *Target
    if sc.AtEnd() {
        t = relTarget(1)
    } else {
        t, ok = tgtScan(sc)
        if !ok {
            emsg(v, tgtError)
            return nil, false
        }
    }
    w := wordList(sc.TabEnd())
    if len(w) > 2 {
        badOperand(v, w[2])
        return nil, false
    }
    n, m := 1, 1
    if len(w) >= 1 {
        if w[0] == "*" {
            n = 0
        } else {
            x, ok := number(w[0])
            if !ok || x <= 0 {
                badOperand(v, w[0])
                return nil, false
            }
            n = x
        }
    }
    if len(w) >= 2 {
        x, ok := number(w[1])
        if !ok || x <= 0 {
            badOperand(v, w[1])
            return nil, false
        }
        m = x
    }
    return &ChangeOp{s1, s2, t, n, m}, true
}

// changeExact: CHANGE's string is matched as written, not as CASE,
// ARBCHAR and VARBLANK say (ALTER), though its target is as they say.
var changeExact bool

// cmdChange: CHANGE /old/new/ [target [n [m]]] -- old changed to new in the
// target's lines (n times on each, from the m-th; * for all), within the
// zone, as CASE, ARBCHAR and regular expressions have it.
func cmdChange(v *View, s string) (string, bool) {
    pc, ok := parseChange(v, s)
    if !ok {
        return failed()
    }
    s1, s2, t, n, m := pc.s1, pc.s2, pc.t, pc.n, pc.m
    rg, ok := rangeOf(v, t)
    if !ok {
        return failed()
    }
    total, nlines := 0, 0
    l := rg.first - 1
    last := rg.last
    truncated := false
    nd := strTerm(s1)
    nd.exact = changeExact
    for {
        l++
        if l > last {
            break
        }
        if !inScope(v, l) {
            continue
        }
        line := v.lt(l)
        p := 1
        occ, nchg := 0, 0
        for n == 0 || nchg < n {
            r, ok := strFind(v, line, nd, p)
            if !ok {
                break
            }
            occ++
            if occ >= m {
                rep := arbSubst(v, s2, r.gaps)
                line = untabAt(v, line, r.col)
                line = sub(line, 1, r.col) + rep + from(line, r.col+r.n)
                p = r.col + len(rep)
                nchg++
                if s1 == "" {
                    break
                }
            } else {
                p = r.col + r.n
            }
            if r.n == 0 {
                p++
            }
        }
        if nchg == 0 {
            continue
        }
        chg, added, cut := fitLine(v, l, line)
        if chg {
            total += nchg
            nlines++
        }
        if cut {
            truncated = true
        }
        if added > 0 {
            if rg.stayline > l {
                rg.stayline += added
            }
            l += added
            last += added
        }
    }
    if truncated {
        msg(v, "Truncated")
    }
    if !v.stay {
        v.cur = rg.stayline
    }
    if total == 0 {
        return emsg(v, "No line(s) changed")
    }
    v.fd.alt++
    if rg.last > rg.first {
        msg(v, itoa(total)+" occurrence(s) changed on "+itoa(nlines)+" line(s)")
    }
    return succeed()
}

// showSpan scrolls the file area sideways, as little as it can, so that
// columns col to col+n-1 are on the screen (from the first, if they do not
// all fit).
func showSpan(v *View, col, n int) {
    if v.textwrap {
        return
    }
    left := v.verifyL + v.hshift
    if col < left {
        v.hshift = imax(0, col-v.verifyL)
    } else if v.dataLen > 0 && col+n-1 > left+v.dataLen-1 {
        v.hshift = imax(0, imin(col-v.verifyL, col+n-1-(v.verifyL+v.dataLen-1)))
    }
}

// fitParts breaks text according to TRUNC and SPILL; returns the
// resulting lines and whether text was truncated.
func fitParts(v *View, text string) ([]string, bool) {
    fit := truncFit(v, text)
    cut := len(fit) == 1 && len(fit[0]) < len(trim(text))
    parts := []string{fit[0]}
    for len(fit) > 1 {
        rest := fit[1]
        fit = truncFit(v, rest)
        if len(fit) > 1 && len(fit[1]) >= len(rest) {
            // (what is left would not get shorter: cut instead)
            fit, cut = fit[:1], true
        }
        parts = append(parts, fit[0])
    }
    return parts, cut
}

// fitLine puts text on line l as TRUNC and SPILL have it: cut at the
// truncation column, or (SPILL ON, WORD) what goes past it put on lines
// of its own after l, as many as it takes.  Returns whether the file
// changed, how many lines were added, and whether text was cut off.
func fitLine(v *View, l int, text string) (bool, int, bool) {
    parts, cut := fitParts(v, text)
    chg := replaceLine(v, l, parts[0])
    if len(parts) > 1 {
        insertLines(v, l, parts[1:], nil)
        chg = true
    }
    return chg, len(parts) - 1, cut
}

// truncFit fits a changed line into TRUNC.
func truncFit(v *View, line string) []string {
    if v.trunc == 0 || len(trim(line)) <= v.trunc {
        return []string{line}
    }
    line = untabAt(v, line, v.trunc+1)
    kept := sub(line, 1, v.trunc+1)
    over := from(line, v.trunc+1)
    if v.spill == "" {
        return []string{kept}
    }
    if v.spill == "WORD" {
        if k := upto(csBlank, kept, v.zoneL); k > 0 {
            // the last blank in kept from the zone
            last := k
            for {
                k2 := upto(csBlank, kept, last+1)
                if k2 == 0 {
                    break
                }
                last = k2
            }
            k = last
            over = from(kept, k+1) + over
            kept = sub(kept, 1, k)
        }
    }
    return []string{trim(kept), repl(" ", v.zoneL-1) + trimBoth(over)}
}

// arbSubst: with ARBCHAR ON, replace each arbitrary character in s2 by
// the text the matching one in string1 matched.
func arbSubst(v *View, s2 string, gaps []string) string {
    if !v.arbOn || gaps == nil {
        return s2
    }
    out := ""
    k := 0
    sc := scan(s2)
    for {
        t, ok := sc.Find(v.arbChar)
        if !ok {
            break
        }
        out += t
        sc.Move(len(v.arbChar))
        if k < len(gaps) {
            out += gaps[k]
        }
        k++
    }
    out += sc.TabEnd()
    return out
}

// cmdAdd: Add [n].
func cmdAdd(v *View, s string) (string, bool) {
    n, ok := countArg(v, s)
    if !ok {
        return failed()
    }
    if n == 0 {
        return succeed()
    }
    if n > MAX_ADD {
        return tooMany(v, n)
    }
    after := imin(v.cur, lastl(v))
    nw := make([]string, n)
    t := maskText(v, "")
    for i := range nw {
        nw[i] = t
    }
    insertLines(v, after, nw, nil)
    v.fd.alt++
    v.cursor = fieldCursor(fidL(fkData, after+1), 1)
    return succeed()
}

// cmdInput: Input [text].
func cmdInput(v *View, s string) (string, bool) {
    if s == "" && v.fd.readonly {
        return emsg(v, roMessage)
    }
    if s == "" {
        if v.cur >= eofl(v) {
            v.cur = lastl(v)
        }
        v.inputmode = "INPUT"
        v.cmdtext = ""
        msg(v, "Input mode:")
        return succeed()
    }
    s, ok := hexOperand(s)
    if !ok {
        return emsg(v, "Invalid hexadecimal string")
    }
    after := imin(v.cur, lastl(v))
    text := tabExpand(v, maskText(v, s))
    nw, cut := fitParts(v, text)
    insertLines(v, after, nw, nil)
    v.fd.alt++
    v.cur = after + len(nw)
    if cut {
        msg(v, "Truncated")
    }
    return succeed()
}

// cmdPowerinp: POWerinp.
func cmdPowerinp(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, s)
    }
    if v.fd.readonly {
        return emsg(v, roMessage)
    }
    if v.cur >= eofl(v) {
        v.cur = lastl(v)
    }
    v.inputmode = "POWER"
    v.cmdtext = ""
    return succeed()
}

func inputEnd(v *View) { v.inputmode = "" }

// maskText is text typed over the MASK.
func maskText(v *View, s string) string {
    // (blanks typed at the end are the text's; the mask's are dropped)
    return s + trim(from(v.mask, len(s)+1))
}

// inputAdd adds the rows typed in the input zone.
func inputAdd(v *View, rows map[int]InputRow) bool {
    n := 0
    for k := range rows {
        if k > n {
            n = k
        }
    }
    if n == 0 {
        return false
    }
    var nw []string
    for k := 1; k <= n; k++ {
        if r, ok := rows[k]; ok {
            nw = append(nw, tabExpand(v, trim(maskText(v, left(v.mask, r.col-1)+r.text))))
        } else {
            nw = append(nw, maskText(v, ""))
        }
    }
    after := imin(v.cur, lastl(v))
    insertLines(v, after, nw, nil)
    v.cur = after + len(nw)
    return true
}

// powerAdd adds what was typed in power typing.
func powerAdd(v *View, s string, width int) bool {
    if trimBoth(s) == "" {
        return false
    }
    var parts []string
    if v.linend != "" {
        sc := scan(s)
        for {
            t, ok := sc.Find(v.linend)
            if !ok {
                break
            }
            parts = append(parts, t)
            sc.Move(len(v.linend))
        }
        parts = append(parts, sc.TabEnd())
    } else {
        parts = []string{s}
    }
    if trim(parts[len(parts)-1]) == "" && len(parts) > 1 {
        parts = parts[:len(parts)-1]
    }
    var nw []string
    for i, p := range parts {
        p = trim(p)
        if i > 0 {
            p = trimLeft(p)
        }
        line := ""
        sc := scan(p)
        sep := sc.Blanks()
        for {
            w := sc.UptoOrEnd(csBlank)
            if line != "" && len(line)+len(sep)+len(w) > width {
                nw = append(nw, line)
                line, sep = "", ""
            }
            line += sep + w
            for len(line) > width {
                nw = append(nw, line[:width])
                line = line[width:]
            }
            sep = sc.Blanks()
            if sc.AtEnd() {
                break
            }
        }
        nw = append(nw, line)
    }
    insertLines(v, imin(v.cur, lastl(v)), nw, nil)
    v.cur = imin(v.cur, lastl(v)) + len(nw)
    return true
}

// cmdCompress: COMPress [target|*].
func cmdCompress(v *View, s string) (string, bool) { return compressExpand(v, s, true) }

// cmdExpand: EXPand [target|*].
func cmdExpand(v *View, s string) (string, bool) { return compressExpand(v, s, false) }

// compressExpand: COMPRESS (comp) and EXPAND -- the target's lines with
// blanks to the tab columns made tabs, or tabs made blanks.
func compressExpand(v *View, s string, comp bool) (string, bool) {
    t, ok := optTarget(v, s)
    if !ok {
        return failed()
    }
    rg, ok := rangeOf(v, t)
    if !ok {
        return failed()
    }
    tabs := append([]int(nil), v.tabs...)
    sort.Ints(tabs)
    var stops []int
    for _, x := range tabs {
        if x > 1 {
            stops = append(stops, x)
        }
    }
    lines := scopeLines(v, rg)
    n, added, shift := 0, 0, 0
    cut := false
    for i := len(lines) - 1; i >= 0; i-- {
        l := lines[i]
        text := v.lt(l)
        if v.fd.tabsin != 0 {
            text = tabCompress(text)
        }
        if comp {
            text = compressText(text, stops)
            if replaceLine(v, l, tabExpand(v, text)) {
                n++
            }
        } else {
            text = detab(text, stops, v.filler)
            fit, c1 := fitParts(v, text)
            cut = cut || c1
            fit[0] = trim(fit[0])
            for k := range fit {
                fit[k] = tabExpand(v, fit[k])
            }
            if replaceLine(v, l, fit[0]) {
                n++
            }
            if len(fit) > 1 {
                insertLines(v, l, fit[1:], nil)
                added += len(fit) - 1
                // (lines added below where the current line goes do not
                // move it: EXPAND -*)
                if l <= rg.stayline {
                    shift += len(fit) - 1
                }
            }
        }
    }
    if n+added > 0 {
        v.fd.alt++
    }
    if !v.stay {
        v.cur = rg.stayline + shift
    }
    if cut {
        msg(v, "Truncated")
    }
    return succeed()
}

// detab is Icon's detab(s, stops...): tabs expanded to the given stops,
// the interval between the last two repeated past them.
func detab(s string, stops []int, fill string) string {
    f := byte(' ')
    if fill != "" {
        f = fill[0]
    }
    if !strings.Contains(s, "\t") {
        return s
    }
    st := stops
    if len(st) == 0 {
        st = []int{9}
    }
    var out strings.Builder
    col := 1
    for i := 0; i < len(s); i++ {
        c := s[i]
        switch c {
        case '\t':
            next := nextStop(col, st)
            for col < next {
                out.WriteByte(f)
                col++
            }
        case '\b':
            out.WriteByte(c)
            col--
        case '\r', '\n':
            out.WriteByte(c)
            col = 1
        default:
            out.WriteByte(c)
            col++
        }
    }
    return out.String()
}

// tabStyle: is whitespace the editor makes in view v's file to be tabs?
// With TABSIN ON, when the file is indented with tabs: more of its first
// 2000 lines start with a tab than with a blank.
func tabStyle(v *View) bool {
    if v.fd.tabsin == 0 {
        return false
    }
    tabs, blanks := 0, 0
    for k := 1; k <= imin(v.nl(), 2000); k++ {
        if t := v.lt(k); t != "" {
            switch t[0] {
            case '\t':
                tabs++
            case ' ':
                blanks++
            }
        }
    }
    return tabs > blanks
}

// tabGap is the whitespace from column a up to column b of a line (b
// not included): in the tab style (tabStyle), tab characters (with their
// TAB_FILL) as far as the last tab column at or before b, then blanks;
// else blanks.
func tabGap(v *View, a, b int) string {
    n := v.fd.tabsin
    if b <= a || !tabStyle(v) {
        return repl(" ", imax(0, b-a))
    }
    var sb strings.Builder
    col := a
    for {
        next := ((col-1)/n+1)*n + 1
        if next > b {
            break
        }
        sb.WriteString("\t" + repl(TAB_FILL, next-col-1))
        col = next
    }
    sb.WriteString(repl(" ", b-col))
    return sb.String()
}

// indentSize is SET INDENT's size of a level in view v's file, by line l
// for AUTO (as AUTOINDENT guesses it); 0 for OFF.
func indentSize(v *View, l int) int {
    switch {
    case v.fd.indent > 0:
        return v.fd.indent
    case v.fd.indent < 0:
        return indentStep(v, l)
    }
    return 0
}

// tabTarget is the column the tab keys (TABKEY, SOS TABF and TABB) go
// to from column c of line l, dir 1 forward, -1 back: with INDENT, the
// next (previous) level -- a multiple of its size, plus one -- else the
// next (previous) TABS column; 0 if there is none.
func tabTarget(v *View, l, c, dir int) int {
    if n := indentSize(v, l); n > 0 {
        if dir > 0 {
            return ((c-1)/n+1)*n + 1
        }
        if c <= 1 {
            return 0
        }
        return ((c-2)/n)*n + 1
    }
    if dir > 0 {
        return tabAfter(v, c)
    }
    for j := len(v.tabs) - 1; j >= 0; j-- {
        if v.tabs[j] < c {
            return v.tabs[j]
        }
    }
    return 0
}

// tabPull: a tab back with insert mode on -- the blanks (and tabs) just
// before column c of line l, as far back as column p, taken out, the text
// from c pulled left; in the indentation of a file indented with tabs,
// the indentation made again at its new width.  Nothing but whitespace
// is taken.  The column the text (the cursor) goes to.
func tabPull(v *View, l, c, p int) int {
    if !(firstl(v) <= l && l <= lastl(v)) || p >= c {
        return p
    }
    text := v.lt(l)
    k := 0
    for k < c-p && strings.IndexByte(" \t\xFF", ch(text, c-1-k)) >= 0 {
        k++
    }
    if k == 0 || c > len(trim(text)) {
        return p // (no whitespace before it, or past the text: a move)
    }
    if e := many(indentWs, text, 1); tabStyle(v) && e > 0 && c <= e {
        if replaceLine(v, l, tabGap(v, 1, e-k)+from(text, e)) {
            v.fd.alt++
        }
        return c - k
    }
    text = untabAt(v, untabAt(v, text, c), c-k) // (no tab cut in two)
    if replaceLine(v, l, left(text, c-k-1)+from(text, c)) {
        v.fd.alt++
    }
    return c - k
}

// newlineAt: Enter with insert mode on -- line l split at column c, what
// is from c on a new line after it: with AUTOINDENT at the indentation it
// gives a new line there, in the file's style (tabGap).  At the start of
// the line or in its indentation, a blank line above instead, the line
// moved down whole.  The column the cursor goes to on the new line;
// false if nothing was done (a read-only file).
func newlineAt(v *View, l, c int) (int, bool) {
    text := v.lt(l)
    if c <= many(indentWs, text, 1) || c == 1 {
        if !insertLines(v, l-1, []string{""}, nil) {
            return 0, false
        }
        v.fd.alt++
        return c, true
    }
    text = untabAt(v, text, c) // (not inside a tab)
    head, tail := text, ""
    if c <= len(text) {
        head, tail = left(text, c-1), from(text, c)
    }
    if !insertLines(v, l, []string{""}, nil) {
        return 0, false
    }
    replaceLine(v, l, trim(head))
    col := 1
    if v.autoindent {
        col = indentCol(v, l+1)
        tail = strings.TrimLeft(tail, " \t\xff")
        if tail != "" {
            tail = tabGap(v, 1, col) + tail
        }
    }
    replaceLine(v, l+1, tail)
    v.fd.alt++
    return col, true
}

// joinAt: Del at or past the end of line l's text (Backspace at the start
// of the line after it) -- the next line joined to l at column c, its
// leading whitespace left out (as Enter's split made it, with
// AUTOINDENT); a gap before c in the file's style (tabGap).  Whether it
// was done (not in a read-only file).
func joinAt(v *View, l, c int) bool {
    text := v.lt(l)
    next := strings.TrimLeft(v.lt(l+1), " \t\xff")
    nw := trim(text)
    if next != "" {
        end := len(nw)
        if c-1 > end {
            nw = nw + tabGap(v, end+1, c)
        }
        nw += next
    }
    if v.fd.readonly {
        roRefused = true
        return false
    }
    replaceLine(v, l, nw)
    deleteLines(v, l+1, 1)
    v.fd.alt++
    return true
}

// tabAfter is the first TABS column after column c (0 if none).
func tabAfter(v *View, c int) int {
    for _, x := range v.tabs {
        if x > c {
            return x
        }
    }
    return 0
}

// tabPush: a tab forward with insert mode on -- the text of line l from
// column c pushed right to column t, what is put in between as tabGap
// has it.  Nothing past the end of the line's text (the cursor just
// moves there).
func tabPush(v *View, l, c, t int) {
    if !(firstl(v) <= l && l <= lastl(v)) || t <= c {
        return
    }
    text := v.lt(l)
    if c > len(trim(text)) {
        return
    }
    // (in the line's indentation, in a file indented with tabs: the
    // indentation made again at its new width -- tabs, then blanks; no
    // blanks left before a tab)
    if e := many(indentWs, text, 1); tabStyle(v) && e > 0 && c <= e {
        w := e - 1 + t - c
        if replaceLine(v, l, tabGap(v, 1, w+1)+from(text, e)) {
            v.fd.alt++
        }
        return
    }
    text = untabAt(v, text, c) // (not inside a tab)
    if replaceLine(v, l, left(text, c-1)+tabGap(v, c, t)+from(text, c)) {
        v.fd.alt++
    }
}

// nextStop is the tab stop after column col.
func nextStop(col int, st []int) int {
    for _, x := range st {
        if x > col {
            return x
        }
    }
    // past the last: repeat the last interval
    last := st[len(st)-1]
    iv := last - 1
    if len(st) > 1 {
        iv = last - st[len(st)-2]
    }
    if iv <= 0 {
        iv = 1
    }
    x := last
    for x <= col {
        x += iv
    }
    return x
}

// compressText is s with each run of blanks just before a column of
// stops made a tab.
func compressText(s string, stops []int) string {
    r := ""
    p := 1
    for _, c := range stops {
        if c > len(s) {
            break
        }
        if c-1 >= p && s[c-2] == ' ' {
            b := c - 1
            for b > p && s[b-2] == ' ' {
                b--
            }
            r += sub(s, p, b) + "\t"
            p = c
        }
    }
    return r + from(s, p)
}

// cmdDelete: DELete [target].
func cmdDelete(v *View, s string) (string, bool) {
    if r, ok := blockOperand(s); ok {
        if r == "" {
            return blockDelete(v, false)
        }
        return badOperand(v, r)
    }
    sc := scan(s)
    t, ok := tgtOptional(v, sc)
    if !ok {
        return failed()
    }
    rg, ok := rangeOf(v, t)
    if !ok {
        return failed()
    }
    if rg.first > rg.last {
        return emsg(v, "No line(s) deleted")
    }
    backward := findTarget(v, t).line < v.cur
    n := 0
    // (deleted from the bottom, in runs; kept for RECOVER in the file's
    // order)
    var gone []string
    for l := rg.first; l <= rg.last; l++ {
        if inScope(v, l) {
            gone = append(gone, toUTF8(v, v.lt(l)))
        }
    }
    l := rg.last
    for l >= rg.first {
        if !inScope(v, l) {
            l--
            continue
        }
        run := 0
        for l-run >= rg.first && inScope(v, l-run) {
            run++
        }
        deleteLines(v, l-run+1, run)
        n += run
        l -= run
    }
    if v.fd.readonly {
        return failed() // (refused: nothing kept for RECOVER)
    }
    keepForRecover(gone)
    if backward {
        v.cur = nextInScope(v, rg.first, -1)
    }
    v.fd.alt++
    msg(v, itoa(n)+" line(s) deleted")
    return succeed()
}

// cmdAll: ALL [target].
func cmdAll(v *View, s string) (string, bool) {
    if trim(s) == "" {
        for _, l := range v.fd.lines {
            l.sel = 0
        }
        v.dispLo, v.dispHi = 0, 0
        return succeed()
    }
    sc := scan(s)
    t, ok := tgtOptional(v, sc)
    if !ok {
        return failed()
    }
    if t.kind != tkString {
        return emsg(v, "ALL needs a string target")
    }
    n, first := 0, 0
    for l := firstl(v); l <= lastl(v); l++ {
        if lineMatches(v, l, t.terms) {
            if n == 0 {
                first = l
            }
            n++
        }
    }
    if n == 0 {
        return emsg(v, "Target not found") // (the current line as it was)
    }
    for l := firstl(v); l <= lastl(v); l++ {
        if lineMatches(v, l, t.terms) {
            v.ln(l).sel = 1
        } else {
            v.ln(l).sel = 0
        }
    }
    v.dispLo, v.dispHi = 1, 1
    // (as XEDIT's: the first line that matches is current)
    v.cur = first
    msg(v, itoa(n)+" line(s) selected")
    return succeed()
}

// Copying and moving lines

// copyLines copies lines first..last to after line after.
func copyLines(v *View, first, last, after int) bool {
    if first > last {
        return false
    }
    return insertLines(v, after, lineTexts(v, first, last), lineSels(v, first, last))
}

// moveLines moves lines first..last to after line after.  Returns the
// line number of the first moved line.
func moveLines(v *View, first, last, after int) (int, bool) {
    if first <= after && after < last {
        return 0, false
    }
    n := last - first + 1
    // (the lines' names and tags go with them, logged so UNDO and REDO
    // move them too)
    type nm struct {
        t   map[string]int
        k   string
        off int
    }
    var names []nm
    for _, t := range []map[string]int{v.points, v.marks} {
        for k, p := range t {
            if first <= p && p <= last {
                names = append(names, nm{t, k, p - first})
            }
        }
    }
    var tags []bool
    for l := first; l <= last; l++ {
        tags = append(tags, v.ln(l).tag)
    }
    if !copyLines(v, first, last, after) {
        return 0, false
    }
    var nw int
    if after < first {
        deleteLines(v, first+n, n)
        nw = after + 1
    } else {
        deleteLines(v, first, n)
        nw = after - n + 1
    }
    var put []PtSave
    for _, e := range names {
        put = append(put, PtSave{e.t, e.k, nw + e.off})
    }
    setNames(v, put)
    for i, tg := range tags {
        if tg {
            setLineAttrs(v, nw+i, v.ln(nw+i).sel, true)
        }
    }
    return nw, true
}

// moveRuns moves the runs of lines (first and last of each, in order)
// to after line after, one after another; the line number of the first
// moved line.
func moveRuns(v *View, runs [][2]int, after int) (int, bool) {
    if len(runs) == 1 {
        return moveLines(v, runs[0][0], runs[0][1], after)
    }
    if runs[0][0] <= after && after < runs[len(runs)-1][1] {
        return 0, false
    }
    // (lines found again by what they are: each move shifts the rest)
    type run struct{ a, b *Line }
    var rs []run
    for _, r := range runs {
        rs = append(rs, run{v.ln(r[0]), v.ln(r[1])})
    }
    var to *Line
    if after > 0 {
        to = v.ln(after)
    }
    // (a moved line is a new one: the moved lines are found by those)
    var first *Line
    near := after
    for i, r := range rs {
        at := 0
        if to != nil {
            at = lineIndex(v, to, after)
        }
        a := lineIndex(v, r.a, runs[i][0])
        b := lineIndex(v, r.b, runs[i][1])
        nw, ok := moveLines(v, a, b, at)
        if !ok {
            return 0, false
        }
        if i == 0 {
            first = v.ln(nw)
            near = nw
        }
        after = nw + b - a
        to = v.ln(after)
    }
    return lineIndex(v, first, near), true
}

// newMark marks line l with a new internal mark; returns its key.
func newMark(v *View, l int) string {
    v.fd.markseq++
    k := "M" + itoa(v.fd.markseq)
    v.marks[k] = l
    return k
}
