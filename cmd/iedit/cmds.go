// COPY, MOVE, DUPLICAT, SPLIT, JOIN, SPLTJOIN, SOS, RESET,
// FIND/FINDUP/NFIND/NFINDUP, SCHANGE and IEDIT (the ring), and more.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "os"
    "os/exec"
    "os/signal"
    "path/filepath"
    "regexp"
    "sort"
    "strings"
    "syscall"
    "unicode/utf8"
)

// twoTargets parses "target1 target2" (COPY, MOVE).
func twoTargets(v *View, s string) (*Target, *Target, bool) {
    sc := scan(s)
    t1, t2, ok := tgtTwo(v, sc)
    if !ok {
        return nil, nil, false
    }
    if !sc.AtEnd() {
        badOperand(v, sc.TabEnd())
        return nil, nil, false
    }
    return t1, t2, true
}

func cmdCopy(v *View, s string) (string, bool) { return copyOrMove(v, s, "COPY") }

func cmdMove(v *View, s string) (string, bool) { return copyOrMove(v, s, "MOVE") }

// copyOrMove: COPY and MOVE (which says which) -- the lines of the first
// target, those in the scope, put after the line of the second; or the
// marked block (COPY BLOCK, MOVE BLOCK).
func copyOrMove(v *View, s, which string) (string, bool) {
    if r, ok := blockOperand(s); ok {
        return blockCopy(v, r, which)
    }
    t1, t2, ok := twoTargets(v, s)
    if !ok {
        return failed()
    }
    rg, ok := rangeOf(v, t1)
    if !ok {
        return failed()
    }
    if rg.first > rg.last {
        return emsg(v, "No line(s) to "+lower(which))
    }
    d := findTarget(v, t2)
    if d.rc == 2 {
        return emsg(v, "Target not found")
    }
    dl := imin(d.line, lastl(v))
    // (the lines in the scope only: with SCOPE DISPLAY, those shown)
    runs := scopeRuns(v, rg)
    if len(runs) == 0 {
        return emsg(v, "No line(s) to "+lower(which))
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
            if r[0] <= v.cur && v.cur <= r[1] {
                movedAt = k + v.cur - r[0]
            }
            k += r[1] - r[0] + 1
        }
    }
    var first int
    if which == "COPY" {
        var texts []string
        var sels []int
        for _, r := range runs {
            texts = append(texts, lineTexts(v, r[0], r[1])...)
            sels = append(sels, lineSels(v, r[0], r[1])...)
        }
        insertLines(v, dl, texts, sels)
        first = dl + 1
    } else {
        f, ok := moveRuns(v, runs, dl)
        if !ok {
            return emsg(v, "Cannot move lines into themselves")
        }
        first = f
    }
    v.fd.alt++
    // (STAY OFF: the last line moved or copied current; STAY ON: COPY
    // leaves the current line where it is -- the same line -- and MOVE
    // too, unless it moved it)
    switch {
    case !v.stay:
        v.cur = first + n - 1
    case which == "MOVE" && movedAt >= 0:
        v.cur = first + movedAt
    }
    w := "moved"
    if which == "COPY" {
        w = "copied"
    }
    msg(v, itoa(n)+" line(s) "+w)
    return succeed()
}

// cmdDuplicat: DUPlicat [n [target]].
func cmdDuplicat(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    n := 1
    p := sc.Pos
    if d, ok := sc.Many(csDigits); ok {
        if k, ok := number(d); ok {
            n = k
        } else {
            sc.Pos = p
        }
    }
    t, ok := tgtOptional(v, sc)
    if !ok {
        return failed()
    }
    rg, ok := rangeOf(v, t)
    if !ok {
        return failed()
    }
    if rg.first > rg.last {
        return emsg(v, "No line(s) to duplicate")
    }
    // (the lines in the scope only: with SCOPE DISPLAY, those shown)
    var texts []string
    var sels []int
    end := 0 // (the copies go after the last of them)
    for _, r := range scopeRuns(v, rg) {
        texts = append(texts, lineTexts(v, r[0], r[1])...)
        sels = append(sels, lineSels(v, r[0], r[1])...)
        end = r[1]
    }
    if len(texts) == 0 {
        return emsg(v, "No line(s) to duplicate")
    }
    if n*len(texts) > MAX_ADD {
        return tooMany(v, n*len(texts))
    }
    if n == 0 {
        return succeed() // (DUPLICAT 0: nothing, and no change)
    }
    var alltexts []string
    var allsels []int
    for i := 0; i < n; i++ {
        alltexts = append(alltexts, texts...)
        allsels = append(allsels, sels...)
    }
    insertLines(v, end, alltexts, allsels)
    v.fd.alt++
    if !v.stay {
        v.cur = end + n*len(texts)
    }
    return succeed()
}

// SPLIT, JOIN, SPLTJOIN

// cursorPos is the file line and column the cursor was on.
func cursorPos(v *View) ([]int, bool) {
    if v.aidpos != nil && v.aidpos[1] != 0 && firstl(v) <= v.aidpos[0] && v.aidpos[0] <= lastl(v) {
        return v.aidpos, true
    }
    emsg(v, "The cursor is not on a line of the file")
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
func splitJoinArgs(v *View, s string, join bool) (*sjArgs, bool) {
    aligned := false
    where := ""
    after := false
    var ops []sjOp
    sc := scan(s)
    for {
        sc.Blanks()
        if sc.AtEnd() {
            break
        }
        if csDigits.Has(sc.Peek()) {
            d, _ := sc.Many(csDigits)
            c, _ := number(d)
            if tooFar(v, c) {
                return nil, false
            }
            ops = append(ops, sjOp{kind: "COL", col: c})
            continue
        }
        if csLetters.Has(sc.Peek()) {
            w, _ := sc.Many(csLetters)
            uw := upper(w)
            if abbrev(uw, "ALIGNED", 2) {
                aligned = true
                continue
            }
            if abbrev(uw, "COLUMN", 1) {
                where = "COLUMN"
                continue
            }
            if abbrev(uw, "CURSOR", 3) {
                where = "CURSOR"
                continue
            }
            if !join && (strings.HasPrefix("BEFORE", uw) || strings.HasPrefix("AFTER", uw)) {
                after = uw[0] == 'A'
                sc.Blanks()
                if sc.AtEnd() || csLetters.Union(csDigits).Has(sc.Peek()) {
                    missingOperand(v)
                    return nil, false
                }
            } else {
                badOperand(v, w)
                return nil, false
            }
        }
        d, _ := sc.Move(1)
        ops = append(ops, sjOp{kind: "STR", str: sc.FindOrEnd(d), after: after})
        sc.Move(1)
        after = false
    }
    if where != "" && len(ops) > 0 {
        badOperand(v, s)
        return nil, false
    }
    if where == "CURSOR" {
        p, ok := cursorPos(v)
        if !ok {
            return nil, false
        }
        return &sjArgs{aligned, p[0], []sjOp{{kind: "COL", col: p[1]}}, true}, true
    }
    if !(firstl(v) <= v.cur && v.cur <= lastl(v)) {
        emsg(v, "The current line is Top or End of File")
        return nil, false
    }
    if len(ops) == 0 {
        if join && where == "" {
            ops = append(ops, sjOp{kind: "STR", str: " "})
        } else {
            ops = append(ops, sjOp{kind: "COL", col: v.colptr})
        }
    }
    return &sjArgs{aligned, v.cur, ops, false}, true
}

// indentOf is the number of leading blanks in s.
func indentOf(s string) int {
    if m := many(csBlank, s, 1); m > 0 {
        return m - 1
    }
    return 0
}

// inZone: is column c inside the zones?
func inZone(v *View, c int) bool {
    return v.zoneL <= c && (v.zoneR == 0 || c <= v.zoneR)
}

// splitOps splits line l at each of ops; returns the number of lines it
// became.
func splitOps(v *View, l int, ops []sjOp, aligned bool, which string) (int, bool) {
    line := v.lt(l)
    hay := line
    if v.caseIgnore {
        hay = upper(line)
    }
    var cuts []int
    last := 0
    for _, op := range ops {
        var c int
        if op.kind == "COL" {
            c = op.col
        } else {
            str := op.str
            if v.caseIgnore {
                str = upper(str)
            }
            if str == "" {
                missingOperand(v)
                return 0, false
            }
            k := find(str, hay, imax(v.zoneL, last+1))
            if k == 0 {
                emsg(v, "Not found")
                return 0, false
            }
            if !inZone(v, k+len(str)-1) {
                emsg(v, "Not found")
                return 0, false
            }
            c = k
            if op.after {
                c = k + len(str)
            }
        }
        if c <= last || !inZone(v, c) {
            emsg(v, "Invalid "+which+" column(s) defined")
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
            line = untabAt(v, line, c)
        }
    }
    var pieces []string
    end = len(line) + 1
    last = 1
    for _, c := range cuts {
        pieces = append(pieces, sub(line, imin(last, end), imin(c, end)))
        last = c
    }
    pieces = append(pieces, from(line, imin(last, end)))
    pieces[0] = trim(pieces[0])
    for i := 2; i <= len(pieces); i++ {
        if i < len(pieces) {
            pieces[i-1] = trim(pieces[i-1])
        }
        if aligned {
            pieces[i-1] = repl(" ", indentOf(line)) + trimLeft(pieces[i-1])
        }
    }
    replaceLine(v, l, pieces[0])
    insertLines(v, l, pieces[1:], nil)
    v.fd.alt++
    return len(pieces), true
}

// joinOps joins the lines after line l onto it, one for each of ops.
func joinOps(v *View, l int, ops []sjOp, aligned bool, which string) bool {
    if l+len(ops) > lastl(v) {
        emsg(v, "There is no line to join")
        return false
    }
    for _, op := range ops {
        if op.kind == "COL" && !inZone(v, op.col) {
            emsg(v, "Invalid "+which+" column(s) defined")
            return false
        }
    }
    line := v.lt(l)
    var keep []string
    for i, op := range ops {
        nxt := v.lt(l + i + 1)
        if v.zoneL > 1 {
            nxt = untabAt(v, nxt, v.zoneL)
            pre, ok := subOK(nxt, 1, v.zoneL)
            if !ok {
                pre = nxt
            }
            if trim(pre) != "" {
                keep = append(keep, trim(pre))
            }
        }
        nxt = from(nxt, v.zoneL)
        if aligned {
            cut := 1 + imax(0, indentOf(nxt)-indentOf(line))
            nxt = from(untabAt(v, nxt, cut), cut)
        }
        if op.kind == "COL" {
            c := op.col
            line = left(line, imax(len(line), c-1))
            line = untabAt(v, line, c)
            line = untabAt(v, line, c+len(nxt))
            line = sub(line, 1, c) + nxt + from(line, c+len(nxt))
        } else {
            line = trim(line) + op.str + nxt
        }
    }
    // (as XEDIT's: JOIN does not truncate -- SPILL OFF works as SPILL ON)
    sv := v.spill
    if v.spill == "" {
        v.spill = "ON"
    }
    pieces := truncFit(v, line)
    v.spill = sv
    replaceLine(v, l, pieces[0])
    deleteSaved(v, l+1, len(ops))
    insertLines(v, l, append(append([]string(nil), pieces[1:]...), keep...), nil)
    v.fd.alt++
    return true
}

// cmdSplit: SPlit [ALigned] [Column|CURSOR] or {colno|[B|A]/string/}...
func cmdSplit(v *View, s string) (string, bool) {
    a, ok := splitJoinArgs(v, s, false)
    if !ok {
        return failed()
    }
    n, ok := splitOps(v, a.line, a.ops, a.aligned, "SPLIT")
    if !ok {
        return failed()
    }
    if !a.cursor {
        v.cur = a.line + n - 1
    }
    if v.aidscr != nil {
        v.cursor = absCursor(v.aidscr[0], v.aidscr[1])
    }
    return succeed()
}

// cmdJoin: Join [ALigned] [Column|CURSOR|{colno|/string/}...].
func cmdJoin(v *View, s string) (string, bool) {
    a, ok := splitJoinArgs(v, s, true)
    if !ok {
        return failed()
    }
    if !joinOps(v, a.line, a.ops, a.aligned, "JOIN") {
        return failed()
    }
    if v.aidscr != nil {
        v.cursor = absCursor(v.aidscr[0], v.aidscr[1])
    }
    return succeed()
}

// cmdSpltjoin: SPLTJOIN.
func cmdSpltjoin(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, trimBoth(s))
    }
    p, ok := cursorPos(v)
    if !ok {
        return failed()
    }
    l, c := p[0], p[1]
    if c > len(trim(v.lt(l))) {
        if !joinOps(v, l, []sjOp{{kind: "COL", col: c}}, true, "JOIN") {
            return failed()
        }
    } else if _, ok := splitOps(v, l, []sjOp{{kind: "COL", col: c}}, true, "SPLIT"); !ok {
        return failed()
    }
    if v.aidscr != nil {
        v.cursor = absCursor(v.aidscr[0], v.aidscr[1])
    }
    return succeed()
}

// SOS

var sosStack [][]int

// consoleStack is the PF keys SOS PFn pressed, the last the next done
// (CMS's console stack, as XEDIT reads it before the screen).
var consoleStack []string

// consoleRun does the keys stacked, last first, in view v, each as when
// pressed (pfRun) with what is on the command line; "QUIT" or "CANCEL"
// if a command gave it (what is left is forgotten).
func consoleRun(v *View) string {
    for n := 0; len(consoleStack) > 0 && n < 100; n++ {
        k := consoleStack[len(consoleStack)-1]
        consoleStack = consoleStack[:len(consoleStack)-1]
        if ringSwitch != nil {
            v = ringSwitch
        }
        d := keysOf(v)[k]
        if d == nil {
            continue
        }
        cmd := v.cmdtext
        v.cmdtext = ""
        if r, _ := pfRun(v, d, cmd); endsEditing(r) {
            consoleStack = nil
            return r
        }
    }
    consoleStack = nil // (one stacking itself again and again: stopped)
    return ""
}

// cmdSos: SOS subcommand ...
func cmdSos(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 0 {
        return missingOperand(v)
    }
    i := 0
    for i < len(w) {
        i++
        op := upper(w[i-1])
        var p []int
        if v.aidpos != nil && tofl(v) <= v.aidpos[0] && v.aidpos[0] <= eofl(v) {
            p = v.aidpos
        }
        l := v.cur
        if p != nil {
            l = p[0]
        }
        n := 1
        if op == "TABF" || op == "TABB" || op == "TABCMDF" || op == "TABCMDB" {
            if i < len(w) {
                if k, ok := integer(w[i]); ok && k > 0 {
                    n = k
                    i++
                }
            }
        }
        switch {
        case abbrev(op, "LINEADD", 5):
            l = imin(l, lastl(v))
            // (the current line moves down a number wherever the cursor
            // is, so the lines above the new one scroll up and it comes
            // in on the cursor's row: XEDIT's behavior, checked on a real one)
            cur := v.cur
            insertLines(v, l, []string{maskText(v, "")}, nil) // (as A: SET MASK)
            v.cur = imin(cur+1, eofl(v))
            v.fd.alt++
            v.cursor = indentCursor(v, l+1)
        case abbrev(op, "LINEDEL", 5):
            if !(firstl(v) <= l && l <= lastl(v)) {
                return emsg(v, "There is no line to delete")
            }
            // (a line above the current line: the current line keeps its
            // number, so the lines below move up into the gap (XEDIT's
            // behavior) -- not the lines above (Top of File) down)
            cur := v.cur
            deleteSaved(v, l, 1)
            if l < cur {
                v.cur = imin(cur, eofl(v))
            }
            v.fd.alt++
            if v.aidscr != nil {
                v.cursor = absCursor(v.aidscr[0], v.aidscr[1])
            }
        case abbrev(op, "MAKECURR", 5):
            v.cur = l
            if p != nil && p[1] != 0 {
                v.cursor = dataCursor(v, l, p[1])
            } else {
                v.cursor = fieldCursor(fidL(fkData, l), 1)
            }
        case op == "TABCMDF":
            v.cursor = nil
            screenMove = n
        case op == "TABCMDB":
            v.cursor = nil
            screenMove = -n
        case abbrev(op, "TABCMD", 4):
            v.cursor = nil
        case op == "TABF" || op == "TABB":
            if p == nil || p[1] == 0 {
                // (a key on Top or End of File: nothing; typed: said)
                if v.bykey {
                    if v.aidscr != nil {
                        v.cursor = absCursor(v.aidscr[0], v.aidscr[1])
                    }
                    return succeed()
                }
                return emsg(v, "The cursor is not on a line of the file")
            }
            // (INDENT's levels, else the TABS columns: tabTarget)
            dir := 1
            if op == "TABB" {
                dir = -1
            }
            c := p[1]
            for k := 0; k < n; k++ {
                t := tabTarget(v, l, c, dir)
                if t == 0 {
                    break
                }
                c = t
            }
            // (insert mode on: the text pushed to the stop, or pulled
            // back over the whitespace before it -- not past it)
            if scr.insert && c != p[1] {
                if op == "TABF" {
                    tabPush(v, l, p[1], c)
                } else {
                    c = tabPull(v, l, p[1], c)
                }
            }
            // (as far as the tab stops go, when there are fewer than n)
            if c != p[1] && c >= v.verifyL+v.hshift {
                v.cursor = dataCursor(v, l, c)
            } else if v.aidscr != nil {
                v.cursor = absCursor(v.aidscr[0], v.aidscr[1])
            }
        case (strings.HasPrefix(op, "PF") && len(op) > 2 && allIn(csDigits, op[2:])) ||
            (op[0] == 'F' && len(op) > 1 && allIn(csDigits, op[1:])):
            // (SOS F5, or XEDIT's SOS PF5)
            k, _ := integer(strings.TrimLeft(op, "PF"))
            if !(1 <= k && k <= 24) {
                return emsg(v, "Invalid function key: "+op)
            }
            d := keysOf(v)["PF"+itoa(k)]
            if d == nil {
                return emsg(v, "F"+itoa(k)+" is undefined")
            }
            // (as XEDIT's: the key is pressed -- stacked, last in first
            // out, and done once this attention's commands are, with its
            // BEFORE, AFTER, ONLY or IGNORE and what is on the command
            // line then)
            t := d.str
            if t == "TABKEY" || t == "NULLKEY" || t == "COPYKEY" {
                continue
            }
            consoleStack = append(consoleStack, "PF"+itoa(k))
        case abbrev(op, "PUSH", 2):
            if v.aidscr != nil {
                sosStack = append([][]int{v.aidscr}, sosStack...)
            }
            for len(sosStack) > 5 {
                sosStack = sosStack[:len(sosStack)-1]
            }
        case op == "POP":
            if len(sosStack) > 0 {
                x := sosStack[0]
                sosStack = sosStack[1:]
                v.cursor = absCursor(x[0], x[1])
            } else {
                v.cursor = absCursor(1, 1)
            }
        case op == "CLEAR":
            scrInvalidate()
        case abbrev(op, "NULLS", 2):
            if i < len(w) {
                if u := upper(w[i]); u == "ON" || u == "OFF" {
                    i++
                }
            }
        case abbrev(op, "ALARM", 1):
            scrBeep()
        default:
            return emsg(v, "Invalid SOS subcommand: "+op)
        }
    }
    return succeed()
}

// MSG, EMSG, CMSG

func cmdMsg(v *View, s string) (string, bool) {
    msg(v, s)
    return succeed()
}

// cmdEmsg: EMSG [mmmnnns] [text].
func cmdEmsg(v *View, s string) (string, bool) {
    sev := ""
    sc := scan(s)
    if _, ok := sc.Any(csLetters); ok {
        if _, ok := sc.Any(csLetters); ok {
            if _, ok := sc.Any(csLetters); ok {
                if _, ok := sc.Many(csDigits); ok {
                    if d := sc.Pos - 4; d >= 3 && d <= 4 {
                        if x, ok := sc.Any(csLetters); ok && (sc.AtEnd() || sc.Peek() == ' ') {
                            sev = upper(x)
                        }
                    }
                }
            }
        }
    }
    if !(sev == "R" || sev == "I") {
        scrBeep()
    }
    msg(v, s)
    return succeed()
}

func cmdCmsg(v *View, s string) (string, bool) {
    v.cmdtext = s
    return succeed()
}

// cmdReset: RESet [Block|Prefix|All].
func cmdReset(v *View, s string) (string, bool) {
    a := upper(trimBoth(s))
    if a != "" {
        if abbrev(a, "BLOCK", 1) {
            return resetBlock()
        }
        if abbrev(a, "ALL", 1) {
            resetBlock()
        } else if !abbrev(a, "PREFIX", 1) {
            return badOperand(v, s)
        }
    }
    for _, k := range sortedPendKeys(v) {
        e, hasE := prefixMacro(v, k)
        l, hasL := v.marks[k]
        delete(v.pending, k)
        delete(v.marks, k)
        if hasE && hasL {
            prefixCall(v, e, "CLEAR", l)
        }
    }
    v.sch = nil
    return succeed()
}

// FIND, FINDUP, NFIND, NFINDUP

func cmdFind(v *View, s string) (string, bool)    { return findFamily(v, s, 1, false) }
func cmdFindup(v *View, s string) (string, bool)  { return findFamily(v, s, -1, false) }
func cmdNfind(v *View, s string) (string, bool)   { return findFamily(v, s, 1, true) }
func cmdNfindup(v *View, s string) (string, bool) { return findFamily(v, s, -1, true) }

// findFamily: FIND, FINDUP, NFIND and NFINDUP -- the next line (dir 1) or
// the one before (-1) that begins with text at the zone's start (negate:
// that does not); a blank in text matches any character.
func findFamily(v *View, text string, dir int, negate bool) (string, bool) {
    if text == "" {
        return missingOperand(v)
    }
    text, ok := hexArg(v, text)
    if !ok {
        return failed()
    }
    for _, l := range searchOrder(v, dir) {
        if !inScope(v, l) {
            continue
        }
        if findMatches(v, v.lt(l), text) != negate {
            v.cur = l
            return succeed()
        }
    }
    if !v.stay && !v.wrap {
        if dir > 0 {
            v.cur = eofl(v)
        } else {
            v.cur = tofl(v)
        }
    }
    return emsg(v, "Target not found")
}

// findMatches: does a line begin with text -- in column 1, as XEDIT's
// FIND has it, whatever ZONE and VERIFY are?
func findMatches(v *View, line, text string) bool {
    seg := line
    if v.caseIgnore {
        seg = upper(seg)
        text = upper(text)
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

// SCHANGE

// SChange is a selective change in progress.
type SChange struct {
    s1     string
    s2     string
    hasS2  bool
    line   int
    col    int
    len    int
    chgkey string
}

// cmdSchangeCmd: SCHANGE typed as a command.
func cmdSchangeCmd(v *View, s string) (string, bool) { return cmdSchange(v, s, "") }

// cmdSchange: SCHANGE [n].
func cmdSchange(v *View, s, cmdline string) (string, bool) {
    t := trimBoth(s)
    if t == "" {
        t = "6"
    }
    n, ok := number(t)
    if !ok {
        return badOperand(v, s)
    }
    if !(1 <= n && n <= 24) {
        return emsg(v, "Invalid PFkey number")
    }
    c := ""
    if trim(cmdline) != "" {
        c = cmdline
    } else if v.sch == nil {
        c = v.lastlorc
    }
    if c != "" {
        s1, s2, has2, ok := schangeParse(v, c)
        if !ok {
            return failed()
        }
        v.lastlorc = c
        v.sch = &SChange{s1, s2, has2, v.cur, v.colptr, 0, "PF" + itoa(n)}
    }
    if v.sch == nil {
        return emsg(v, "No CHANGE or CLOCATE subcommand specified")
    }
    return schangeNext(v)
}

// schangeParse is the strings of CHANGE /s1/s2/ or CLOCATE /s1/.
func schangeParse(v *View, c string) (string, string, bool, bool) {
    sc := scan(c)
    sc.Blanks()
    verb, _ := sc.Many(csLetters)
    verb = upper(verb)
    sc.Blanks()
    bad := csLetters.Union(csDigits).Union(cs("*-+:^"))
    if abbrev(verb, "CLOCATE", 2) {
        d, _ := sc.Move(1)
        if d == "" || bad.Has(d[0]) {
            emsg(v, "SCHANGE needs CLOCATE /string/")
            return "", "", false, false
        }
        s1 := sc.FindOrEnd(d)
        if s1 == "" {
            missingOperand(v)
            return "", "", false, false
        }
        s1, ok := hexOperand(s1)
        if !ok {
            emsg(v, "Invalid hexadecimal string")
            return "", "", false, false
        }
        return s1, "", false, true
    }
    if abbrev(verb, "CHANGE", 1) {
        d, _ := sc.Move(1)
        if d == "" || bad.Has(d[0]) {
            emsg(v, "Invalid delimiter for SCHANGE: "+d)
            return "", "", false, false
        }
        s1 := sc.FindOrEnd(d)
        sc.Move(1)
        s2 := sc.FindOrEnd(d)
        if s1 == "" {
            missingOperand(v)
            return "", "", false, false
        }
        s1, ok1 := hexOperand(s1)
        s2, ok2 := hexOperand(s2)
        if !ok1 || !ok2 {
            emsg(v, "Invalid hexadecimal string")
            return "", "", false, false
        }
        return s1, s2, true, true
    }
    emsg(v, "No CHANGE or CLOCATE subcommand specified")
    return "", "", false, false
}

// schangeNext finds the next occurrence after the one found last.
func schangeNext(v *View) (string, bool) {
    p := v.sch
    for l := p.line; l <= lastl(v); l++ {
        if l < firstl(v) || !inScope(v, l) {
            continue
        }
        c := 1
        if l == p.line {
            c = p.col
            if p.len > 0 {
                c++
            }
        }
        if r, ok := strFind(v, v.lt(l), strTerm(p.s1), c); ok {
            p.line = l
            p.col = r.col
            p.len = r.n
            v.colptr = r.col
            if _, shown := v.shown[l]; !shown {
                v.cur = l
            }
            showSpan(v, r.col, r.n)
            v.cursor = dataCursor(v, l, r.col)
            if !p.hasS2 {
                msg(v, "Target "+p.s1+" found")
            } else {
                msg(v, "String "+p.s1+" found; --- "+p.chgkey+" set for selective CHANGE")
            }
            return succeed()
        }
    }
    v.sch = nil
    return emsg(v, "Not found")
}

// schangeChange: the change key: change the occurrence the cursor is
// under.
func schangeChange(v *View) (string, bool) {
    p := v.sch
    if !p.hasS2 {
        return emsg(v, "CHANGE not valid with CLOCATE")
    }
    if p.len == 0 {
        return emsg(v, "No string has been found yet")
    }
    if !(v.aidpos != nil && v.aidpos[0] == p.line && v.aidpos[1] == p.col) {
        v.sch = nil
        return emsg(v, "CHANGE not valid after cursor movement")
    }
    line := v.lt(p.line)
    r, ok := strFind(v, line, strTerm(p.s1), p.col)
    if !ok || r.col != p.col {
        return emsg(v, "Not found")
    }
    nw := arbSubst(v, p.s2, r.gaps)
    line = untabAt(v, line, p.col)
    // (TRUNC and SPILL as CHANGE has them)
    chg, _, cut := fitLine(v, p.line, sub(line, 1, p.col)+nw+from(line, p.col+r.n))
    if cut {
        msg(v, "Truncated")
    }
    if chg {
        v.fd.alt++
    }
    p.col += len(nw) - 1
    p.len = 1
    if v.aidscr != nil {
        v.cursor = absCursor(v.aidscr[0], v.aidscr[1])
    }
    msg(v, "String "+p.s1+" changed to "+p.s2)
    return succeed()
}

// IEDIT -- the ring of files being edited

// cmdIedit: IEdit [fileid [(options]] (XEDIT is another name for it), as
// typed: the file's name in view v's character set.
func cmdIedit(v *View, s string) (string, bool) {
    return ieditArgs(v, s, true)
}

// ieditPath is IEDIT with a file name the editor has (a path, in UTF-8,
// quoted with fileidQuote): from the pick list, or a language server.
func ieditPath(v *View, s string) (string, bool) {
    return ieditArgs(v, s, false)
}

func setSwitchPos(nv *View, line, col int) {
    ringSwitchPos = []int{line, col}
    if len(screens) == 0 || !shownElsewhere(nv, curScr) {
        gotoFilePos(nv, line, col)
    }
}

// ieditArgs: IEDIT fileid [(options] -- the file named opened (or switched
// to) in the ring, with the options; typed: the name was typed in v's
// character set (not already UTF-8).
func ieditArgs(v *View, s string, typed bool) (string, bool) {
    sc := scan(s)
    name, ok := fileidArgStop(sc, cs("("))
    if !ok {
        return noCloseQuote(v)
    }
    if typed {
        name = typedName(v, name)
    }
    sc.Blanks()
    opts := ""
    if sc.Match("(") {
        opts = sc.TabEnd()
    } else if !sc.AtEnd() {
        return badOperand(v, sc.TabEnd())
    }
    prof := profOpt
    ws := wordList(opts)
    var rest []string
    np, ns, mem, pick, ro := false, false, false, false, false
    for len(ws) > 0 {
        w := upper(ws[0])
        ws = ws[1:]
        if abbrev(w, "PICK", 4) {
            pick = true
            continue
        }
        rest = append(rest, w)
        if abbrev(w, "NOPROFILE", 6) {
            np = true
        } else if abbrev(w, "NOSYS", 5) {
            ns = true
        } else if abbrev(w, "READONLY", 5) {
            ro = true
        } else if abbrev(w, "MEMORY", 3) {
            mem = true
        } else if abbrev(w, "PROFILE", 4) {
            if len(ws) == 0 {
                return missingOperand(v)
            }
            prof = homePath(typedName(v, ws[0]))
            ws = ws[1:]
            rest = append(rest, prof)
        } else {
            return emsg(v, "Invalid option: "+w)
        }
    }
    pos := fileSpec{name: name}
    if !pick && !mem && name != "" {
        pos = splitFileLineCol(name)
    }
    r, ok := ieditOpenSpec(v, pos, trimBoth(s), prof, rest, np, ns, mem, pick)
    // ((READONLY: the file opened, or switched to, not to be changed)
    if ok && ro && ringSwitch != nil {
        ringSwitch.fd.readonly = true
    }
    return r, ok
}

// ieditOpenSpec opens file pos (its name, and the line and column to go
// to) into the ring for IEDIT: orig is the name as given, prof the
// profile; np NOPROFILE, ns NOSYS, mem MEMORY (a file only in memory),
// pick the pick list instead.
func ieditOpenSpec(v *View, pos fileSpec, orig, prof string, rest []string, np, ns, mem, pick bool) (string, bool) {
    name := pos.name
    if pick {
        if mem {
            return emsg(v, "PICK and MEMORY cannot go together")
        }
        if name != "" && isDir(name) {
            return fuzzyFiles(v, "", strings.Join(rest, " "), name)
        }
        return fuzzyFiles(v, name, strings.Join(rest, " "), "")
    }
    if !mem && name != "" && isDir(name) {
        return fuzzyFiles(v, "", strings.Join(rest, " "), name)
    }
    if mem && name == "" {
        return missingOperand(v)
    }
    if name == "" {
        if len(ring) > 1 {
            ringSwitch = ringAfter(v)
        }
        return succeed()
    }
    var nv *View
    if mem {
        nv = ringFindMemory(name)
    } else {
        nv = ringFind(name)
    }
    if nv != nil {
        ringSwitch = nv
        if pos.hasPos {
            setSwitchPos(nv, pos.line, pos.col)
        }
        return succeed()
    }
    nv = loadFile(name, mem)
    at := len(ring)
    if i := ringIndex(v); i >= 0 {
        at = i + 1
    }
    ring = append(ring[:at], append([]*View{nv}, ring[at:]...)...)
    res := ""
    if !noprof && !np {
        // ((NOSYS: the profile not from /etc/iedit)
        pn := ""
        if ns && !nosys {
            nosys = true
            pn = profileName(prof)
            nosys = false
        } else {
            pn = profileName(prof)
        }
        res, _ = runProfileArgs(nv, pn, orig)
    }
    if res == "QUIT" {
        ringRemove(nv)
        return succeed()
    }
    if res == "CANCEL" {
        return res, true
    }
    ringSwitch = nv
    if pos.hasPos {
        setSwitchPos(nv, pos.line, pos.col)
    }
    return succeed()
}

// fileidQuote is file name p as a fileid operand.
func fileidQuote(p string) string {
    var o strings.Builder
    for i := 0; i < len(p); i++ {
        if strings.IndexByte(" '\"(\\", p[i]) >= 0 {
            o.WriteByte('\\')
        }
        o.WriteByte(p[i])
    }
    return o.String()
}

func noCloseQuote(v *View) (string, bool) {
    return emsg(v, "No closing quote in the file name")
}

// ringAfter is the view in the ring after v.
func ringAfter(v *View) *View {
    if i := ringIndex(v); i >= 0 {
        return ring[(i+1)%len(ring)]
    }
    return nil
}

// ringIndex is where view v's file is in the ring, or -1.  (A file has
// one view in the ring; another screen showing it has a view of its own,
// so the file, not the view, is looked for.)
func ringIndex(v *View) int {
    for i, w := range ring {
        if w.fd == v.fd {
            return i
        }
    }
    return -1
}

func ringFind(name string) *View {
    c := canonical(name)
    for _, v := range ring {
        if !v.fd.memory && canonical(v.fname) == c {
            return v
        }
    }
    return nil
}

// ringFindMemory is the view of the memory-only file called name.
func ringFindMemory(name string) *View {
    for _, v := range ring {
        if v.fd.memory && v.fname == name {
            return v
        }
    }
    return nil
}

// typedName is file name s, typed in view v's character set, as the
// file system has it: UTF-8.  (Not the editor's own codes for the
// characters: SAVE zé.txt was written as z\200.txt.)
func typedName(v *View, s string) string {
    return toUTF8(v, s)
}

// fileidArg scans a file name operand to the end.
func fileidArg(sc *Scanner) (string, bool) { return fileidArgStop(sc, Cset{}) }

// fileidArgStop scans a file name at the scanner's position: in quotes,
// else up to a character in stop, without trailing blanks.
func fileidArgStop(sc *Scanner, stop Cset) (string, bool) {
    sc.Blanks()
    s := ""
    if q, ok := sc.Any(cs("'\"")); ok {
        qc := cs(q)
        for {
            t, ok := sc.Upto(qc.Union(cs("\\")))
            if !ok {
                return "", false
            }
            s += t
            if sc.Match("\\") {
                c, ok := sc.Move(1)
                if !ok {
                    return "", false
                }
                s += c
            } else {
                sc.Move(1)
                return s, true
            }
        }
    }
    p0 := sc.Pos
    lit := 0
    for {
        s += sc.UptoOrEnd(stop.Union(cs("\\")))
        if sc.Match("\\") {
            if c, ok := sc.Move(1); ok {
                s += c
            } else {
                s += "\\"
            }
            lit = len(s)
        } else {
            break
        }
    }
    // (trailing blanks off, unless escaped; leading ones are kept)
    s = s[:imin(len(s), imax(lit, len(trim(s))))]
    // (~, ~/..., ~user: a home directory, unless the ~ is escaped -- in
    // the command's characters, as the rest of the name is, for
    // typedName to make UTF-8 again)
    if strings.HasPrefix(from(sc.S, p0), "~") {
        k := strings.IndexByte(s, '/')
        if k < 0 {
            k = len(s)
        }
        if h := homePath(s[:k]); h != s[:k] {
            if t, ok := fromUTF8(&View{codec: tgtCodec}, h); ok {
                h = t
            }
            s = h + s[k:]
        }
    }
    return s, true
}

// canonical is an absolute, tidied form of a file name.
var canonCache = map[string]string{}

func canonical(name string) string {
    // (not through the cache when an emergency exit is being made from
    // another goroutine: the main one may be using it -- crash.go)
    if exitOffMain.Load() {
        return pathResolve(name)
    }
    if s, ok := canonCache[name]; ok {
        return s
    }
    s := pathResolve(name)
    canonCache[name] = s
    return s
}

// pathResolve makes a file name absolute, with . and .. taken out and
// symbolic links followed as far as the parts of it exist.
func pathResolve(name string) string {
    if !filepath.IsAbs(name) {
        d, err := os.Getwd()
        if err != nil {
            d = "."
        }
        name = d + "/" + name
    }
    // the longest part of it that exists, with the links in it followed
    // (EvalSymlinks takes .. after a link as the target's parent), then
    // the parts that do not exist yet
    p, rest := name, ""
    for {
        if r, err := filepath.EvalSymlinks(p); err == nil {
            return filepath.Join(r, rest)
        }
        d, b := filepath.Split(strings.TrimRight(p, "/"))
        if d == "" || b == "" {
            return filepath.Clean(name)
        }
        rest = filepath.Join(b, rest)
        p = d
    }
}

// ringRemove removes v from the ring after QUIT or FILE; returns the view
// to go on with.
func ringRemove(v *View) (*View, bool) {
    journalEnd(v)
    blockForget(v.fd)
    i := ringIndex(v)
    if i < 0 {
        for k, w := range ring {
            if w.fd == v.fd {
                i = k
                break
            }
        }
    }
    if i < 0 {
        i = len(ring)
    } else {
        ring = append(ring[:i:i], ring[i+1:]...)
    }
    remoteClosed(v.fd) // (iedit --remote --wait: told when its files have gone)
    outClosed(v.fd)    // (SHELL -TERMINAL: its command stopped)
    if len(ring) == 0 {
        return nil, false
    }
    return ring[i%len(ring)], true
}

// SYNONYM, MACRO, PRESERVE and RESTORE

// Synonym is a SET SYNONYM.
type Synonym struct {
    name   string
    min    int
    def    string
    linend string
}

// (SET SYNONYM ON|OFF is the view's: View.synonymOff)
var synonyms []*Synonym // in the order they were made (a table in Icon)

func putSynonym(s *Synonym) {
    for i, x := range synonyms {
        if x.name == s.name {
            synonyms[i] = s
            return
        }
    }
    synonyms = append(synonyms, s)
}

func removeSynonym(name string) {
    for i, x := range synonyms {
        if x.name == name {
            synonyms = append(synonyms[:i:i], synonyms[i+1:]...)
            return
        }
    }
}

// synonymLookupView is synonymLookup for word encoded in view v's codec.
func synonymLookupView(v *View, word string) *Synonym {
    return synonymLookup(toUTF8(v, word))
}

// synonymLookup is the synonym UTF-8 word stands for, or nil.
func synonymLookup(word string) *Synonym {
    word = strings.ToUpper(word)
    wn := utf8.RuneCountInString(word)
    ss := append([]*Synonym(nil), synonyms...)
    sort.Slice(ss, func(i, j int) bool { return ss[i].name < ss[j].name })
    for _, s := range ss {
        if wn >= s.min && wn <= utf8.RuneCountInString(s.name) && strings.HasPrefix(s.name, word) {
            return s
        }
    }
    return nil
}

// runSynonym runs synonym s with operands rest.
func runSynonym(v *View, s *Synonym, rest string) (string, bool) {
    if s == nil {
        return failed()
    }
    def := fromUTF8Or(v, s.def)
    linend := fromUTF8Or(v, s.linend)
    var cmds []string
    if linend != "" {
        sc := scan(def)
        for !sc.AtEnd() {
            cmds = append(cmds, sc.FindOrEnd(linend))
            sc.Move(1)
        }
    } else {
        cmds = []string{def}
    }
    if trim(rest) != "" && len(cmds) > 0 {
        cmds[len(cmds)-1] += " " + rest
    }
    r := ""
    for _, c := range cmds {
        var ok bool
        r, ok = command(v, c, false, "1")
        if !ok {
            return failed()
        }
        if endsEditing(r) {
            return r, true
        }
    }
    return r, true
}

// preserveCopy copies the settings PRESERVE saves from src to dst:
// LEFT/RIGHT and the SET options that are a view's (not MSGLINE or
// NONDISP).
func preserveCopy(dst, src *View) {
    dst.zoneL, dst.zoneR = src.zoneL, src.zoneR
    dst.caseUpper, dst.caseIgnore = src.caseUpper, src.caseIgnore
    dst.arbOn, dst.arbChar = src.arbOn, src.arbChar
    dst.wrap, dst.stay, dst.varblank = src.wrap, src.stay, src.varblank
    dst.spanOn, dst.spanBlank, dst.spanN = src.spanOn, src.spanBlank, src.spanN
    dst.verifyL, dst.verifyR, dst.verifyOn = src.verifyL, src.verifyR, src.verifyOn
    dst.verifyAreas = append([]VArea(nil), src.verifyAreas...)
    if src.verifyAreas == nil {
        dst.verifyAreas = nil
    }
    dst.hshift, dst.number, dst.prefix, dst.curline = src.hshift, src.number, src.prefix, src.curline
    dst.scale, dst.scalePos = src.scale, src.scalePos
    dst.msgmode = src.msgmode
    dst.tabs = append([]int(nil), src.tabs...)
    dst.trunc, dst.spill, dst.linend, dst.rxchar = src.trunc, src.spill, src.linend, src.rxchar
    if src.highlight != nil {
        h := *src.highlight
        dst.highlight = &h
    } else {
        dst.highlight = nil
    }
    dst.textwrap, dst.scopeAll = src.textwrap, src.scopeAll
    dst.dispLo, dst.dispHi, dst.shadow = src.dispLo, src.dispHi, src.shadow
    dst.autosave, dst.cmdline, dst.colptrOn, dst.hex = src.autosave, src.cmdline, src.colptrOn, src.hex
    dst.lastlorc, dst.mask, dst.synonymOff = src.lastlorc, src.mask, src.synonymOff
    dst.stream, dst.filler = src.stream, src.filler
    dst.tabline, dst.tablinePos, dst.tofeof = src.tabline, src.tablinePos, src.tofeof
    dst.colors = nil
    if src.colors != nil {
        dst.colors = copyColors(src.colors)
    }
    // the no-effect options PRESERVE saves that are a view's
    if dst.misc == nil {
        dst.misc = map[string]string{}
    }
    for _, k := range []string{"IMAGE", "IMPCMSCP", "MACRO", "NULLS", "SERIAL"} {
        if x, ok := src.misc[k]; ok {
            dst.misc[k] = x
        } else {
            delete(dst.misc, k)
        }
    }
    dst.tabdisplay, dst.git, dst.gitblame = src.tabdisplay, src.git, src.gitblame
    // (this editor's own view options, as TEXTWRAP and IGIT are)
    dst.autoindent, dst.gutter = src.autoindent, src.gutter
}

func cmdPreserve(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, trimBoth(s))
    }
    t := &View{}
    preserveCopy(t, v)
    v.preserved = t
    return succeed()
}

func cmdRestore(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, trimBoth(s))
    }
    if v.preserved == nil {
        return emsg(v, "Nothing has been preserved")
    }
    preserveCopy(v, v.preserved)
    return succeed()
}

// UPPERCAS, LOWERCAS, SHIFT, REFRESH, REPEAT

// optTarget parses "[target]" (default 1).
func optTarget(v *View, s string) (*Target, bool) {
    return tgtOptional(v, scan(s))
}

func cmdUppercas(v *View, s string) (string, bool) { return changeCase(v, s, upper) }

func cmdLowercas(v *View, s string) (string, bool) { return changeCase(v, s, lower) }

// changeCase: UPPERCAS and LOWERCAS -- fn applied to the target's lines
// (within the zone), or to the marked block (BLOCK).
func changeCase(v *View, s string, fn func(string) string) (string, bool) {
    if r, ok := blockOperand(s); ok {
        if r == "" {
            return blockApply(v, fn)
        }
        return badOperand(v, r)
    }
    t, ok := optTarget(v, s)
    if !ok {
        return failed()
    }
    rg, ok := rangeOf(v, t)
    if !ok {
        return failed()
    }
    n := 0
    for _, l := range scopeLines(v, rg) {
        line := v.lt(l)
        zr := len(line)
        if v.zoneR != 0 {
            zr = imin(v.zoneR, len(line))
        }
        if v.zoneL <= zr {
            if replaceLine(v, l, sub(line, 1, v.zoneL)+fn(sub(line, v.zoneL, zr+1))+from(line, zr+1)) {
                n++
            }
        }
    }
    if n > 0 {
        v.fd.alt++
    }
    if !v.stay {
        v.cur = rg.stayline
    }
    return succeed()
}

// cmdShift: SHift Left|Right [n [target]].
func cmdShift(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    a, ok := sc.Many(csLetters)
    if !ok {
        return missingOperand(v)
    }
    a = upper(a)
    var dir string
    if abbrev(a, "LEFT", 1) {
        dir = "<"
    } else if abbrev(a, "RIGHT", 1) {
        dir = ">"
    } else {
        return badOperand(v, a)
    }
    sc.Blanks()
    n := 1
    p := sc.Pos
    if d, ok := sc.Many(csDigits); ok {
        if k, ok := number(d); ok {
            if tooFar(v, k) {
                return failed()
            }
            n = k
        } else {
            sc.Pos = p
        }
    }
    var t *Target
    r, isBlock := blockOperand(sc.Rest())
    if !isBlock {
        t, ok = tgtOptional(v, sc)
        if !ok {
            return failed()
        }
    }
    if isBlock {
        if r == "" {
            return blockShift(v, n, dir)
        }
        return badOperand(v, r)
    }
    rg, ok := rangeOf(v, t)
    if !ok {
        return failed()
    }
    if n == 0 {
        return succeed() // (SHIFT LEFT 0: nothing, and no change)
    }
    // (past TRUNC: cut, or spilled onto lines of their own, as SPILL says)
    changed, added, cut := false, 0, false
    for _, l := range scopeLines(v, rg) {
        l += added
        chg, a, c := fitLine(v, l, shiftLine(v, v.lt(l), n, dir))
        changed = changed || chg
        added += a
        cut = cut || c
        if rg.stayline > l {
            rg.stayline += a
        }
    }
    if cut {
        msg(v, "Truncated")
    }
    if changed {
        v.fd.alt++
    }
    if !v.stay {
        v.cur = rg.stayline
    }
    return succeed()
}

func cmdRefresh(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, trimBoth(s))
    }
    scrInvalidate()
    return succeed()
}

// cmdRepeat: REPeat [target|*].
func cmdRepeat(v *View, s string) (string, bool) {
    last := ""
    has := false
    for _, c := range v.fd.history {
        if !(isRepeat(c) || trim(c) == "=" || trim(c) == "?") {
            last = c
            has = true
            break
        }
    }
    if !has {
        return emsg(v, "No command to repeat")
    }
    t, ok := optTarget(v, s)
    if !ok {
        return failed()
    }
    r := findTarget(v, t)
    if r.rc == 2 {
        return emsg(v, "Target not found")
    }
    dir := 1
    if r.line < v.cur {
        dir = -1
    }
    count := 0
    l := v.cur
    for l != r.line {
        l = nextInScope(v, l, dir)
        if l == tofl(v) || l == eofl(v) {
            break
        }
        count++
    }
    // (up to the line before the target, as other commands stop -- REPEAT
    // 3 runs on the next two lines; REPEAT alone runs on the next line)
    // (a target past the end: as far as End of File)
    if trimBoth(s) != "" && !t.star && r.line == l && l != tofl(v) && l != eofl(v) && count > 0 {
        count--
    }
    // (STAY ON: the line it started on is current after)
    if v.stay {
        start := v.cur
        defer func() { v.cur = imin(start, eofl(v)) }()
    }
    for i := 0; i < count; i++ {
        v.cur = nextInScope(v, v.cur, dir)
        if v.cur == tofl(v) || v.cur == eofl(v) {
            if dir > 0 {
                return emsg(v, "EOF reached")
            }
            return emsg(v, "TOF reached")
        }
        if _, ok := runLines(v, last); !ok {
            return failed()
        }
    }
    // (a target past the end: repeated to End of File, with no message --
    // XEDIT's behavior, checked on a real one)
    return succeed()
}

func isRepeat(c string) bool {
    sc := scan(c)
    sc.Blanks()
    w, ok := sc.Many(csLetters)
    if !ok {
        return false
    }
    return abbrev(upper(w), "REPEAT", 4) // (as the command table has it: REP is REPLACE)
}

// CURSOR, SORT, ALTER, MODIFY, MERGE, CANCEL, TYPE

// cmdCursor: CURsor Home | CMdline [col] | COLumn | File line [col] |
// Screen row col | [Screen] Up|Down|Left|Right [PRIORITY n].
func cmdCursor(v *View, s string) (string, bool) {
    w := wordList(s)
    for n := 1; n <= len(w)-1; n++ {
        if abbrev(upper(w[n-1]), "PRIORITY", 1) {
            if _, ok := integer(w[n]); ok {
                w = w[:n-1]
                break
            }
        }
    }
    if len(w) == 0 {
        return missingOperand(v)
    }
    a := upper(w[0])
    w = w[1:]
    // (more operands than a form takes: refused)
    tooMany := func(k int) bool { return len(w) > k }
    if abbrev(a, "HOME", 1) {
        if tooMany(0) {
            return badOperand(v, strings.Join(w, " "))
        }
        if v.aidfld != nil && v.aidfld.id.kind == fkCmd {
            v.cursor = v.filepos
        } else {
            v.cursor = nil
        }
        return succeed()
    }
    if abbrev(a, "CMDLINE", 2) {
        if tooMany(1) {
            return badOperand(v, strings.Join(w[1:], " "))
        }
        c := 1
        if len(w) > 0 {
            k, ok := number(w[0])
            if !ok || k <= 0 {
                return badOperand(v, w[0])
            }
            c = k
        }
        v.cursor = fieldCursor(fid(fkCmd), c)
        return succeed()
    }
    if abbrev(a, "COLUMN", 1) {
        if tooMany(0) {
            return badOperand(v, strings.Join(w, " "))
        }
        if !(firstl(v) <= v.cur && v.cur <= lastl(v)) {
            return emsg(v, "The current line is Top or End of File")
        }
        v.cursor = dataCursor(v, v.cur, v.colptr)
        return succeed()
    }
    if abbrev(a, "FILE", 1) {
        w1 := ""
        if len(w) > 0 {
            w1 = w[0]
        }
        n, ok := number(w1)
        if !ok {
            return badOperand(v, w1)
        }
        if tooMany(2) {
            return badOperand(v, strings.Join(w[2:], " "))
        }
        c := v.verifyL + v.hshift
        if len(w) > 1 {
            k, ok := number(w[1])
            if !ok {
                return badOperand(v, w[1])
            }
            c = k
        }
        if !(firstl(v) <= n && n <= lastl(v)) {
            return emsg(v, "Line "+itoa(n)+" is not in the file")
        }
        v.cursor = dataCursor(v, n, c)
        return succeed()
    }
    if abbrev(a, "SCREEN", 1) {
        if len(w) > 0 {
            if r, ok := number(w[0]); ok {
                if len(w) < 2 {
                    return missingOperand(v)
                }
                c, ok := number(w[1])
                if !ok {
                    return badOperand(v, w[1])
                }
                if tooMany(2) {
                    return badOperand(v, strings.Join(w[2:], " "))
                }
                v.cursor = &Cursor{kind: "SCR", row: r, col: c}
                return succeed()
            }
        }
        if len(w) == 0 {
            return missingOperand(v)
        }
        a = upper(w[0])
        w = w[1:]
    }
    if tooMany(0) {
        return badOperand(v, strings.Join(w, " "))
    }
    p := v.aidscr
    if p == nil {
        return missingOperand(v)
    }
    var r, c int
    switch {
    case abbrev(a, "UP", 1):
        r, c = imax(1, p[0]-1), p[1]
    case abbrev(a, "DOWN", 1):
        r, c = p[0]+1, p[1]
    case abbrev(a, "LEFT", 1):
        r, c = p[0], imax(1, p[1]-1)
    case abbrev(a, "RIGHT", 1):
        r, c = p[0], p[1]+1
    default:
        return badOperand(v, a)
    }
    v.cursor = absCursor(r, c)
    return succeed()
}

// cmdSort: SORT target [A|D] [col1 col2 ...].
func cmdSort(v *View, s string) (string, bool) {
    sc := scan(s)
    t, ok := tgtScan(sc)
    if !ok {
        if trim(s) == "" {
            return emsg(v, "Missing operand(s)")
        }
        return emsg(v, tgtError)
    }
    w := wordList(sc.TabEnd())
    desc := false
    if len(w) > 0 {
        if u := upper(w[0]); u == "A" || u == "D" {
            desc = u == "D"
            w = w[1:]
        }
    }
    if len(w)%2 == 1 {
        return emsg(v, "Columns must be given in pairs")
    }
    var cols []int
    for len(w) > 0 {
        a, ok := number(w[0])
        w = w[1:]
        if !ok || a <= 0 {
            return emsg(v, "Invalid operand")
        }
        cols = append(cols, a)
        b, ok := number(w[0])
        w = w[1:]
        if !ok || b < a {
            return emsg(v, "Invalid operand")
        }
        cols = append(cols, b)
    }
    if len(cols) == 0 {
        return emsg(v, "No sort list given")
    }
    if len(v.pending) > 0 {
        return emsg(v, "Prefix subcommand waiting...")
    }
    rg, ok := rangeOf(v, t)
    if !ok {
        return failed()
    }
    // (STAY OFF: the last line sorted becomes current)
    if !v.stay {
        defer func() { v.cur = rg.stayline }()
    }
    if rg.last-rg.first < 1 {
        return succeed()
    }
    type sk struct {
        key string
        l   int
    }
    // (columns past the longest line are as its end: a key is not padded
    // out to them)
    longest := 0
    for l := rg.first; l <= rg.last; l++ {
        longest = imax(longest, len(v.lt(l)))
    }
    for i := 1; i < len(cols); i += 2 {
        cols[i] = imin(cols[i], imax(cols[i-1], longest))
    }
    var keys []sk
    for l := rg.first; l <= rg.last; l++ {
        // (a tab sorts as the blanks it shows as, not its filler bytes)
        t := untabAll(v, v.lt(l))
        if v.caseIgnore {
            t = upper(t)
        }
        keys = append(keys, sk{sortKey(t, cols), l})
    }
    order := append([]sk(nil), keys...)
    sort.SliceStable(order, func(i, j int) bool {
        if order[i].key != order[j].key {
            return order[i].key < order[j].key
        }
        return order[i].l < order[j].l
    })
    if desc {
        var out []sk
        i := len(order) - 1
        for i >= 0 {
            j := i
            for j > 0 && order[j-1].key == order[i].key {
                j--
            }
            out = append(out, order[j:i+1]...)
            i = j - 1
        }
        order = out
    }
    // (refused as a change is: the levels and tags below are not text,
    // and would be sorted for lines that are not)
    if v.fd.readonly {
        roRefused = true
        return failed()
    }
    // (each line's selection level and tag go with it, logged for UNDO)
    var newl []string
    var news []int
    var newt []bool
    for _, o := range order {
        newl = append(newl, v.lt(o.l))
        news = append(news, v.ln(o.l).sel)
        newt = append(newt, v.ln(o.l).tag)
    }
    n := 0
    for i, k := range keys {
        if replaceLine(v, k.l, newl[i]) {
            n++
        }
        setLineAttrs(v, k.l, news[i], newt[i])
    }
    if n > 0 {
        v.fd.alt++
    }
    msg(v, itoa(len(keys))+" line(s) sorted")
    return succeed()
}

// sortKey is the sort key of line.
func sortKey(line string, cols []int) string {
    k := ""
    for i := 0; i < len(cols); i += 2 {
        a, b := cols[i], cols[i+1]
        if b > len(line)+1000000 {
            k += from(line, a)
        } else {
            x, ok := subOK(line, a, imin(b, len(line))+1)
            if !ok {
                x = ""
            }
            k += left(x, b-a+1)
        }
    }
    return k
}

// cmdAlter: ALter char1 char2 [target [n|* [m]]].
func cmdAlter(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    w := sc.UptoOrEnd(csBlank)
    sc.Blanks()
    c1, ok := alterChar(v, w)
    if !ok {
        return failed()
    }
    w = sc.UptoOrEnd(csBlank)
    sc.Blanks()
    c2, ok := alterChar(v, w)
    if !ok {
        return failed()
    }
    rest := sc.TabEnd()
    // (the first, in byte order, of the delimiters not in them)
    d := ""
    if ds := cs("/!|;:,'\"#%&").Minus(cs(c1 + c2)).Str(); ds != "" {
        d = ds[:1]
    }
    // (the characters exactly; the target as CASE, ARBCHAR ... say)
    changeExact = true
    defer func() { changeExact = false }()
    return cmdChange(v, d+c1+d+c2+d+" "+rest)
}

// alterChar is ALTER's character w: itself, or two hexadecimal digits for
// the character with that code in v's character set.
func alterChar(v *View, w string) (string, bool) {
    if len(w) == 1 {
        return w, true
    }
    if len(w) == 2 && allIn(csHex, w) {
        // (the character with that code, in the file's character set)
        n, _ := number("16r" + w)
        c, ok := hexChar(v, n)
        if !ok {
            emsg(v, "Too many different characters for this file")
            return "", false
        }
        return c, true
    }
    emsg(v, "Invalid character: "+w)
    return "", false
}

// cmdModify: MODify option.
func cmdModify(v *View, s string) (string, bool) {
    if trim(s) == "" {
        return missingOperand(v)
    }
    w := wordList(s)
    if setLookup(w[0]) == nil {
        return emsg(v, "Invalid SET option: "+w[0])
    }
    r, ok := queryGet(v, s)
    if !ok {
        return failed()
    }
    if r.multi {
        return emsg(v, "MODIFY of "+r.title+" is not supported")
    }
    v.cmdtext = "SET " + fromUTF8Or(v, queryLines(r)) // (the command line's characters)
    return succeed()
}

// cmdMerge: MErge target1 target2 [col].
func cmdMerge(v *View, s string) (string, bool) {
    sc := scan(s)
    t1, t2, ok := tgtTwo(v, sc)
    if !ok {
        return failed()
    }
    col := 1
    if !sc.AtEnd() {
        k, ok := number(sc.Rest())
        if !ok || k <= 0 {
            return badOperand(v, sc.TabEnd())
        }
        if tooFar(v, k) {
            return failed()
        }
        col = k
    }
    rg, ok := rangeOf(v, t1)
    if !ok {
        return failed()
    }
    if rg.first > rg.last {
        return emsg(v, "No line(s) to merge")
    }
    dr := findTarget(v, t2)
    if dr.rc == 2 {
        return emsg(v, "Target not found")
    }
    d := dr.line
    n := rg.last - rg.first + 1
    if d <= tofl(v) {
        return emsg(v, "Invalid destination")
    }
    if d <= rg.last && d+n-1 >= rg.first {
        return emsg(v, "The lines to merge overlap the destination")
    }
    src := lineTexts(v, rg.first, rg.last)
    for i := 1; i <= n; i++ {
        k := d + i - 1
        if k > lastl(v) {
            insertLines(v, lastl(v), []string{""}, nil)
        }
        replaceLine(v, k, overlayText(v, v.lt(k), src[i-1], col, true))
    }
    deleteSaved(v, rg.first, n)
    v.cur = d + n - 1
    if d > rg.last {
        v.cur -= n
    }
    v.fd.alt++
    msg(v, itoa(2*n)+" lines merged")
    return succeed()
}

func cmdCancel(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, s)
    }
    return "CANCEL", true
}

// cmdType: Type [target|*] [col1 [col2]].
func cmdType(v *View, s string) (string, bool) {
    // (the target scanned as a target: /a b/ is one)
    sc := scan(s)
    sc.Blanks()
    t := relTarget(1)
    if !sc.AtEnd() {
        x, ok := tgtScan(sc)
        if !ok {
            return emsg(v, tgtError)
        }
        t = x
    }
    w := wordList(sc.TabEnd())
    if len(w) > 2 {
        return badOperand(v, strings.Join(w[2:], " "))
    }
    c1, c2, hasC2 := 1, 0, false
    if len(w) > 0 {
        k, ok := number(w[0])
        if !ok || k < 1 {
            return badOperand(v, w[0])
        }
        c1 = k
    }
    if len(w) > 1 {
        k, ok := number(w[1])
        if !ok || k < c1 {
            return badOperand(v, w[1])
        }
        c2, hasC2 = k, true
    }
    rg, ok := rangeOf(v, t)
    if !ok {
        return failed()
    }
    ls := scopeLines(v, rg)
    // (STAY OFF: the last line shown becomes the current line)
    if !v.stay && len(ls) > 0 {
        defer func() { v.cur = ls[len(ls)-1] }()
    }
    for _, l := range ls {
        // (columns past the line's end are as its end)
        line := v.lt(l)
        e := len(line) + 1
        if hasC2 {
            e = imin(c2+1, e)
        }
        x := ""
        if c1 <= len(line) {
            x = sub(line, c1, e)
        }
        msg(v, x)
    }
    return succeed()
}

// cmdHextype: HEXType [target|*].
func cmdHextype(v *View, s string) (string, bool) {
    t, ok := optTarget(v, trimBoth(s))
    if !ok {
        return failed()
    }
    rg, ok := rangeOf(v, t)
    if !ok {
        return failed()
    }
    last := -1
    for _, l := range scopeLines(v, rg) {
        line := v.lt(l)
        e := len(line) + 1
        if v.verifyR != 0 {
            e = imin(v.verifyR+1, e)
        }
        c1 := imax(1, v.verifyL)
        x := ""
        if c1 <= len(line) {
            x, _ = subOK(line, c1, e)
        }
        b := rawText(v, x)
        hex, chr := "", ""
        for i := 1; i <= len(b); i++ {
            c := b[i-1]
            hex += hexByte(c)
            if c >= 33 && c < 128 {
                chr += string([]byte{c})
            } else if c == ' ' {
                chr += " "
            } else {
                chr += "."
            }
            chr += " "
            if i%4 == 0 {
                hex += " "
                chr += " "
            }
        }
        msg(v, trim(hex))
        msg(v, trim(chr))
        last = l
    }
    // (the last line shown is the current line, SET STAY ON or not --
    // XEDIT's behavior, checked on a real one)
    if last >= 0 {
        v.cur = last
    }
    return succeed()
}

// cmdSuperset: SUPerset /option .../option .../.
func cmdSuperset(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    d, ok := sc.Move(1)
    if !ok {
        return missingOperand(v)
    }
    for !sc.AtEnd() {
        opt := sc.UptoOrEnd(cs(d))
        sc.Move(1)
        if trimBoth(opt) != "" {
            if _, ok := setCommand(v, opt); !ok {
                return failed()
            }
        }
    }
    return succeed()
}

// cmdHelp: HELP [[SET|QUERY|PREFIX] name].
func cmdHelp(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) > 0 && upper(w[0]) == "MENU" {
        w = w[1:]
    }
    if len(w) == 1 && upper(w[0]) == "TOPICS" {
        msg(v, "HELP topic shows one of these; HELP alone, the reference:")
        for _, t := range helpTopics() {
            msg(v, "  "+t)
        }
        for len(v.msgs) <= v.msgline {
            msg(v, "")
        }
        return succeed()
    }
    var lines []string
    // (where the lines come from, for their colors: a topic's file, and
    // the section of it; else the reference)
    src, part := "", []string(nil)
    if t, ok := helpTopic(firstWord(w), true); len(w) == 1 && ok {
        lines, _ = helpRead(t)
        src = t
    } else if t, ok := helpTopic(firstWord(w), false); len(w) > 1 && ok && helpHasPart(t, w[1:]) {
        // HELP topic words: the topic's section headed by them
        lines, _ = helpPart(t, w[1:])
        src, part = t, w[1:]
    } else {
        var ok bool
        lines, ok = helpRead("iedit")
        if !ok {
            return emsg(v, "No help file (docs/iedit.help)")
        }
        if t, ok := helpSection(lines, w); ok {
            lines = t
        } else if len(w) > 0 {
            w[len(w)-1] = strings.ReplaceAll(upper(w[len(w)-1]), "COLOUR", "COLOR")
            sect := ""
            if u := upper(w[0]); (u == "SET" || u == "QUERY" || u == "PREFIX") && len(w) > 1 {
                sect = u
                w = w[1:]
            }
            w[0] = helpEntryName(w[0])
            if e, ok := helpEntry(lines, w[0], sect); ok {
                lines = e
            } else {
                found := false
                if len(w) == 1 && sect == "" {
                    if t, ok := helpTopic(w[0], false); ok {
                        if l, ok := helpRead(t); ok {
                            lines = l
                            src = t
                            found = true
                        }
                    }
                }
                if !found {
                    return emsg(v, "No help for "+s)
                }
            }
        }
    }
    runs := helpColors(lines, src, part)
    helpShown = map[string][]Run{}
    for i, l := range lines {
        msgUTF8(v, l)
        if i < len(runs) && runs[i] != nil {
            helpShown[v.msgs[len(v.msgs)-1]] = helpRunsIn(v, l, runs[i])
        }
    }
    for len(v.msgs) <= v.msgline {
        msg(v, "")
    }
    return succeed()
}

// helpShown is the colors of the lines the last HELP gave, by their text
// (as messages, in the view's character set): what the help box colors
// them with (scr.overlayRuns).  Other lines it shows are not in it.
var helpShown = map[string][]Run{}

// helpLineRuns is the colors of help line s in the box, none if it is not
// a line of help.
func helpLineRuns(s string) []Run { return helpShown[s] }

// helpColors is the colored runs of help lines (from topic src's file,
// section part of it, or the reference if src is ""): a markdown file's
// headings, code and emphasis (mdMarks), else as the text's layout has
// them (helpLayoutRuns).
func helpColors(lines []string, src string, part []string) [][]Run {
    if src != "" {
        if s, md, ok := helpSource(src); ok && md {
            if part != nil {
                if s, ok = mdSection(s, part); !ok {
                    return nil
                }
            }
            clean, runs := mdMarks(mdRenderMarked(s, helpWidth()))
            if len(clean) != len(lines) {
                return nil
            }
            for i := range clean {
                if clean[i] != lines[i] {
                    return nil
                }
            }
            return runs
        }
    }
    return helpLayoutRuns(lines)
}

// helpLayoutRuns is the colors of lines of a .help file by where their
// text starts: a section's title (capitals at the left) HELPTITLE, an
// entry's first line HELPENTRY -- indented two, the next line with text
// indented six or more, and after a blank line, a title or another
// entry's description (not a paragraph's line before a table).
func helpLayoutRuns(lines []string) [][]Run {
    indent := func(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }
    runs := make([][]Run, len(lines))
    for i, l := range lines {
        t := strings.TrimRight(l, " ")
        switch {
        case t == "":
        case csUcase.Has(t[0]):
            runs[i] = []Run{{1, len(t), "HELPTITLE"}}
        case indent(t) == 2:
            next := ""
            for _, n := range lines[i+1:] {
                if strings.TrimSpace(n) != "" {
                    next = n
                    break
                }
            }
            prev := ""
            if i > 0 {
                prev = strings.TrimRight(lines[i-1], " ")
            }
            if next != "" && indent(next) >= 6 &&
                (prev == "" || csUcase.Has(prev[0]) || indent(prev) >= 6) {
                runs[i] = []Run{{3, len(t) - 2, "HELPENTRY"}}
            }
        }
    }
    return runs
}

// helpRunsIn is runs rs of UTF-8 help line l as they fall in the line as a
// message in view v's character set.
func helpRunsIn(v *View, l string, rs []Run) []Run {
    if v.codec == nil || v.codec.kind == "UTF8" {
        return rs
    }
    out := make([]Run, len(rs))
    for i, r := range rs {
        a := len(fromUTF8Or(v, l[:imin(r.off-1, len(l))]))
        b := len(fromUTF8Or(v, l[:imin(r.off-1+r.n, len(l))]))
        out[i] = Run{a + 1, b - a, r.attr}
    }
    return out
}

// overlayHelp is the lines HELP s shows (for : in a box of messages),
// or the message saying why there are none.
func overlayHelp(s string) ([]string, string) {
    v := curView()
    // (the help is not a message: LASTMSG is as it was)
    saved, last, lastSet := v.msgs, v.lastmsg, v.lastmsgSet
    v.msgs = nil
    _, ok := cmdHelp(v, s)
    out := v.msgs
    v.msgs, v.lastmsg, v.lastmsgSet = saved, last, lastSet
    if !ok {
        if len(out) > 0 {
            return nil, out[len(out)-1]
        }
        return nil, "No help for " + s
    }
    return out, ""
}

func firstWord(w []string) string {
    if len(w) == 0 {
        return ""
    }
    return w[0]
}

// helpSection is the section of help file lines whose title is the
// words w.
func helpSection(lines []string, w []string) ([]string, bool) {
    if len(w) == 0 {
        return nil, false
    }
    title := upper(strings.Join(w, " "))
    for i, l := range lines {
        if l == title {
            out := []string{l}
            for _, x := range lines[i+1:] {
                if x != "" && csUcase.Has(x[0]) {
                    break
                }
                out = append(out, x)
            }
            return out, true
        }
    }
    return nil, false
}

// helpRead is the lines of help file NAME.help.
func helpRead(name string) ([]string, bool) {
    if s, md, ok := helpSource(name); ok {
        if md {
            return mdRender(s, helpWidth()), true
        }
        return splitLines(s), true
    }
    return nil, false
}

// helpSource is help topic name's text, and whether it is markdown
// (NAME.md) rather than text (NAME.help).
func helpSource(name string) (string, bool, bool) {
    dirs := append(append([]string(nil), configPath()...), edDir()+"/docs")
    for _, d := range dirs {
        for _, x := range []string{".help", ".md"} {
            if b, err := os.ReadFile(d + "/" + name + x); err == nil {
                return string(b), x == ".md", true
            }
        }
    }
    return "", false, false
}

// helpWidth is how wide markdown help is made: what the message box
// shows inside its borders, at most 76.
func helpWidth() int {
    if scr.cols == 0 {
        return 72
    }
    return max(40, min(76, scr.cols-6))
}

// helpPart is the section of help topic t headed by words w: for
// markdown, the heading that starts with them (else has them); for
// text, the line in capitals that is them.
func helpPart(t string, w []string) ([]string, bool) {
    s, md, ok := helpSource(t)
    if !ok {
        return nil, false
    }
    if md {
        if p, ok := mdSection(s, w); ok {
            return mdRender(p, helpWidth()), true
        }
        return nil, false
    }
    return helpSection(splitLines(s), w)
}

func helpHasPart(t string, w []string) bool {
    _, ok := helpPart(t, w)
    return ok
}

// splitLines splits text into lines as Icon's read() does.
func splitLines(s string) []string {
    if s == "" {
        return []string{}
    }
    s = strings.TrimSuffix(s, "\n")
    l := strings.Split(s, "\n")
    for i, x := range l {
        l[i] = strings.TrimSuffix(x, "\r")
    }
    return l
}

// helpFKey is a function key's name with its number, F5 or XEDIT's PF5.
var helpFKey = regexp.MustCompile(`^P?F([1-9]|1[0-9]|2[0-4])$`)

// helpEntryName is the entry name HELP looks for, for name: F or PF for
// a function key's (HELP SET F5, HELP SET PF5: the Fn / PFn entry).
func helpEntryName(name string) string {
    if u := upper(name); helpFKey.MatchString(u) {
        return strings.TrimRight(u, "0123456789")
    }
    return name
}

// helpTopics is the topics there are help files for, in upper case.
func helpTopics() []string {
    t := map[string]bool{}
    dirs := append(append([]string(nil), configPath()...), edDir()+"/docs")
    for _, d := range dirs {
        if d == edDir() {
            continue // (its docs are the help, not its README and the like)
        }
        for _, n := range dirFiles(d) {
            if strings.HasSuffix(n, ".help") && n != "iedit.help" {
                t[upper(n[:len(n)-5])] = true
            } else if strings.HasSuffix(n, ".md") && n != "README.md" {
                t[upper(n[:len(n)-3])] = true
            }
        }
    }
    var r []string
    for k := range t {
        r = append(r, k)
    }
    // (the user's guide first)
    sort.Slice(r, func(i, j int) bool {
        if (r[i] == "GUIDE") != (r[j] == "GUIDE") {
            return r[i] == "GUIDE"
        }
        return r[i] < r[j]
    })
    return r
}

// helpTopic is the topic name names.
func helpTopic(name string, full bool) (string, bool) {
    name = upper(name)
    for _, t := range helpTopics() {
        if t == name {
            return lower(t), true
        }
    }
    if !full && len(name) >= 4 {
        for _, t := range helpTopics() {
            if strings.HasPrefix(t, name) {
                return lower(t), true
            }
        }
    }
    return "", false
}

// helpEntry is the lines of the help file's entry for name.
func helpEntry(lines []string, name, sect string) ([]string, bool) {
    var secs []string
    switch {
    case sect == "QUERY":
        secs = []string{"QUERY", "SET"}
    case sect != "":
        secs = []string{sect}
    default:
        secs = []string{"COMMANDS", "SET", "QUERY", "PREFIX"}
    }
    for _, k := range secs {
        t := ""
        hasT := false
        for i, l := range lines {
            if l != "" && csUcase.Has(l[0]) {
                t = l
                hasT = true
            } else if hasT && strings.HasPrefix(t, k) && strings.HasPrefix(l, "  ") &&
                len(l) >= 3 && l[2] != ' ' && helpNamesMatch(l, name) {
                out := []string{l}
                for _, e := range lines[i+1:] {
                    if (e != "" && e[0] != ' ') || (strings.HasPrefix(e, "  ") && len(e) >= 3 && e[2] != ' ') {
                        break
                    }
                    out = append(out, e)
                }
                return out, true
            }
        }
    }
    return nil, false
}

// helpNamesMatch: does name match one of the names on help entry line l?
func helpNamesMatch(l, name string) bool {
    name = upper(name)
    nameCs := csUcase.Union(csDigits).Union(cs("=?!\"<>/.&"))
    for _, alt := range helpAlternatives(l) {
        sc := scan(alt)
        sc.Many(cs(" []"))
        w := sc.UptoOrEnd(cs(" []"))
        n := 0
        if m := many(nameCs, w, 1); m > 0 {
            n = m - 1
        }
        if n == 0 {
            n = len(w)
        }
        if len(name) >= n && len(name) <= len(w) && upper(w[:len(name)]) == name {
            return true
        }
    }
    return false
}

// helpAlternatives is the parts of help entry line l that each begin
// with a name.
func helpAlternatives(l string) []string {
    r := []string{l}
    sc := scan(l)
    sc.Blanks()
    for {
        i := find(" / ", sc.S, sc.Pos)
        j := find("  ", sc.S, sc.Pos)
        if i == 0 && j == 0 {
            break
        }
        if i == 0 || (j != 0 && j < i) {
            i = j
        }
        sc.Tab(i)
        sc.Many(cs(" /"))
        r = append(r, sc.Rest())
    }
    return r
}

// SHELL

// cmdShell: SHEll [command] (also CMS).
func cmdShell(v *View, s string) (string, bool) {
    // SHELL -TERMINAL command, SHELL -STOP (output.go)
    {
        sc := scan(s)
        sc.Blanks()
        if sc.Match("-") {
            w, _ := sc.Many(csLetters)
            sc.Blanks()
            switch {
            case len(w) >= 1 && abbrev(upper(w), "TERMINAL", 1):
                return cmdShellTerminal(v, sc.TabEnd())
            case len(w) >= 2 && abbrev(upper(w), "STOP", 2):
                return cmdShellStop(v)
            }
            return emsg(v, "SHELL: -TERMINAL command, or -STOP")
        }
    }
    sh := os.Getenv("SHELL")
    if sh == "" {
        sh = "/bin/sh"
    }
    s = trimBoth(s)
    rows, cols := scr.rows, scr.cols
    scrSuspend()
    // with the terminal given back, Ctrl-C and Ctrl-\ go to the command;
    // the editor ignores them (a handler, not SIG_IGN, so the command
    // gets the default)
    sig := make(chan os.Signal, 4)
    signal.Notify(sig, syscall.SIGINT, syscall.SIGQUIT)
    rc := 0
    if s == "" {
        writes("(iedit: exit the shell to go back to the editor)\n")
        flush()
        c := exec.Command(sh)
        c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
        c.Run()
    } else {
        c := exec.Command(sh, "-c", s)
        c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
        if err := c.Run(); err != nil {
            if ee, ok := err.(*exec.ExitError); ok {
                rc = ee.ExitCode()
                if st, ok := ee.Sys().(syscall.WaitStatus); ok && st.Signaled() {
                    rc = int(st.Signal()) // (as Unicon's system() gives it)
                }
            } else {
                rc = 127
            }
        }
        writes("\n(iedit: press Enter to go back to the editor) ")
        flush()
        readLineTty()
    }
    signal.Stop(sig)
    scrResume()
    if scr.rows != rows || scr.cols != cols {
        screensGeometry()
    }
    if rc != 0 {
        msg(v, "RC="+itoa(rc))
    }
    return succeed()
}

// readLineTty reads a line from the terminal (cooked mode).
func readLineTty() {
    ttyBuf = nil
    b := make([]byte, 1)
    for {
        n, err := os.Stdin.Read(b)
        if err != nil || (n == 1 && b[0] == '\n') {
            return
        }
    }
}

// SHOWKEY

// cmdShowkey: SHOWKEY.
func cmdShowkey(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, s)
    }
    lines := []string{"Press a key to see what it does."}
    for {
        // (the last lines, as many as the box holds: a key may add more
        // than one)
        h := imax(1, imin(len(lines), scr.rows-4))
        scrOverlayDraw(lines, v.codec, imax(1, len(lines)-h+1), 0, " Show key ", " Space to end ")
        k := readkey()
        if k == " " {
            break
        }
        if k == "RESIZE" {
            scrGetsize()
            screensGeometry()
            continue
        }
        if k == "LSP" {
            continue
        }
        if k == "MOUSE" {
            if kbd.mouse[3] == 0 || kbd.mouse[0]&32 != 0 {
                continue
            }
            if mn, _ := mouseKeyName(kbd.mouse[0]); mn != "" {
                k = mn
            }
        }
        // (a long one wrapped, under its text; then what it does in each
        // context it is given something in)
        lines = append(lines, wrapHanging(padKey(k, 10)+" ", keyMeaning(v, k), scr.cols-6)...)
        for _, c := range keyContextsGiven(v, k) {
            lines = append(lines, wrapHanging("  "+padKey(c+":", 9)+" ", keyMeaning(v, c+":"+k), scr.cols-6)...)
        }
    }
    scrInvalidate()
    return succeed()
}

// keyBytes is bytes s as they can be read.
func keyBytes(s string) string {
    const d = "0123456789ABCDEF"
    var o strings.Builder
    for i := 0; i < len(s); i++ {
        c := s[i]
        switch {
        case c == 0x1b:
            o.WriteString("ESC ")
        case c < 32:
            o.WriteString("^" + string([]byte{c + 64}))
        case c >= 127:
            o.WriteString("\\x" + string([]byte{d[c/16], d[c%16]}))
        default:
            o.WriteByte(c)
        }
    }
    return o.String()
}

// keyEscNote is what Esc does (a key no one can change).
const keyEscNote = "command line: clear it; file area: RESET ALL"

// keyFuncNote is a few words on what function f does, in parentheses
// ("" for none) -- and where it does something different, where.
func keyFuncNote(f string) string {
    x := map[string]string{
        "RETURN":       "in the text, the next line; else ENTER",
        "UNDO":         "unsent typing, then UNDO",
        "TABCHAR":      "a tab, inserted or typed over, as insert mode is",
        "FIELDNEXT":    "the next field",
        "FIELDPREV":    "the previous field",
        "AREANEXT":     "the next input area",
        "AREAPREV":     "the previous input area",
        "CURSORUP":     "move the cursor",
        "CURSORDOWN":   "move the cursor",
        "CURSORLEFT":   "move the cursor",
        "CURSORRIGHT":  "move the cursor",
        "HOME":         "the start of the line (in the text) or field",
        "END":          "the end of the line (in the text) or field",
        "INSERTTOGGLE": "insert mode on or off",
        "DELCHAR":      "delete the character at the cursor",
        "BACKSPACE":    "delete the character before the cursor",
        "ERASEEOF":     "erase to the end of the field",
        "NONE":         "nothing",
    }[f]
    if x == "" {
        return ""
    }
    return " (" + x + ")"
}

// keyMeaning is what key k does (in view v's file).
func keyMeaning(v *View, k string) string {
    // (a modified key given nothing is the key without the modifiers)
    if p := keyPlain(k); p != k {
        km := keymapOf(v)
        _, a := km.aid[k]
        _, f := km.fn[k]
        _, c := km.cmd[k]
        if !a && !f && !c && !keyChordStarts(km, k) {
            return "as " + p + ": " + keyMeaning(v, p)
        }
    }
    f, ok := keymapOf(v).fn[k]
    if !ok {
        f, ok = keyBuiltin[k] // (its own)
    }
    if ok {
        return "function " + f + keyFuncNote(f)
    }
    if c, ok := keymapOf(v).cmd[k]; ok {
        if sep, ok := keymapOf(v).sep[k]; ok {
            return "commands, separated by " + sep + ": " + c
        }
        return "command " + c
    }
    if a, ok := keymapOf(v).aid[k]; ok {
        if d := keysOf(v)[a]; d != nil {
            m := ""
            if d.mode != "BEFORE" {
                m = d.mode + " "
            }
            return fName(a) + ": " + m + d.str
        }
        switch a {
        case "PA1":
            return "PA1 (stops a macro)"
        case "CLEAR":
            return "CLEAR (forget typing, redraw)"
        }
        if strings.HasPrefix(a, "PF") {
            return fName(a) + " (not set)"
        }
        return a
    }
    switch k {
    case "ESC":
        return keyEscNote
    case "MOUSE":
        return "the mouse"
    case "MOUSE1":
        return "place cursor; drag marks a block"
    case "A-MOUSE1", "C-MOUSE1", "C-A-MOUSE1":
        return "place cursor; drag marks a box block"
    case "WHEELUP":
        return "scroll up"
    case "WHEELDOWN":
        return "scroll down"
    case "WHEELLEFT":
        return "scroll left"
    case "WHEELRIGHT":
        return "scroll right"
    case "PASTE":
        return "the terminal's paste"
    case "UNKNOWN":
        return "a key the editor does not know: it sent " + keyBytes(kbd.unknown)
    }
    if len(k) == 1 && k[0] >= 33 && k[0] < 128 {
        return "types " + k
    }
    if len(k) > 1 && k[0] >= 0xC2 {
        return "types a character"
    }
    return "nothing"
}

// wrapHanging is head and text as lines at most width wide, broken at
// blanks, the lines after the first under the text's start.
func wrapHanging(head, text string, width int) []string {
    ind := len(head)
    if width-ind < 20 {
        return []string{head + text}
    }
    var l []string
    line := head
    for _, w := range strings.Fields(text) {
        if len(line) > ind && len(line)+1+len(w) > width {
            l = append(l, line)
            line = strings.Repeat(" ", ind)
        }
        if len(line) > ind {
            line += " "
        }
        line += w
    }
    return append(l, line)
}
