// Marked blocks, the clipboard, TAG and SET HIGHLIGHT.
//
// A block is a run of lines (LINE), of characters from one place in the
// file to another (STREAM), or a rectangle of columns on a run of lines
// (BOX).  There is one block, in one file.  Its ends are kept in the
// file's marks (BLOCK1, BLOCK2), so they move with the lines.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "encoding/base64"
    "os"
    "strings"
)

// MBlock is the marked block.
type MBlock struct {
    fd     *FData
    view   *View
    kind   string // "LINE", "STREAM" or "BOX"
    c1, c2 int    // STREAM, BOX: the columns of its ends (0: none)
}

// Clip is the clipboard.
type Clip struct {
    kind  string
    lines []string // UTF-8, tabs as tabs
}

// Pasted is what pasteLines last put in.
type Pasted struct {
    kind           string
    l1, c1, l2, c2 int
}

var (
    blk       *MBlock
    clipboard *Clip
    pasted    *Pasted
)

// blockEnds is the marked block's ends in file order: [l1, c1, l2, c2].
func blockEnds() ([4]int, bool) { return blockEndsIn(nil) }

// blockEndsIn is the marked block's first line and column and last line and
// column, if there is a block (in file fd, unless fd is nil); a block whose
// lines have gone is unmarked.
func blockEndsIn(fd *FData) ([4]int, bool) {
    if blk == nil || (fd != nil && blk.fd != fd) {
        return [4]int{}, false
    }
    m := blk.view.marks
    l1, ok := m["BLOCK1"]
    if !ok {
        blk = nil
        return [4]int{}, false
    }
    l2, ok := m["BLOCK2"]
    if !ok {
        blk = nil
        return [4]int{}, false
    }
    c1, c2 := blk.c1, blk.c2
    if blk.kind == "BOX" {
        if l2 < l1 {
            l1, l2 = l2, l1
        }
        if c2 < c1 {
            c1, c2 = c2, c1
        }
    } else if l2 < l1 || (l1 == l2 && blk.kind == "STREAM" && c2 != 0 && c1 != 0 && c2 < c1) {
        l1, l2 = l2, l1
        c1, c2 = c2, c1
    }
    return [4]int{l1, c1, l2, c2}, true
}

// cmdMark: MARK Line|Stream|Box [ends].
func cmdMark(v *View, s string) (string, bool) {
    w := wordList(s)
    a := ""
    if len(w) > 0 {
        a = upper(w[0])
        w = w[1:]
    }
    var kind string
    switch {
    case a == "" || abbrev(a, "LINE", 1):
        kind = "LINE"
    case abbrev(a, "STREAM", 1):
        kind = "STREAM"
    case abbrev(a, "BOX", 1):
        kind = "BOX"
    default:
        return badOperand(v, s)
    }
    if len(w) > 0 {
        return markAt(v, kind, w)
    }
    l := v.cur
    if v.aidpos != nil {
        l = v.aidpos[0]
    }
    if !(firstl(v) <= l && l <= lastl(v)) {
        return emsg(v, "No line to mark")
    }
    c := 0
    if kind != "LINE" {
        c = v.colptr
        if v.aidpos != nil && v.aidpos[1] != 0 {
            c = v.aidpos[1]
        }
    }
    if blk != nil && blk.fd == v.fd && blk.kind == kind {
        if _, ok := blockEndsIn(v.fd); ok {
            blk.view.marks["BLOCK2"] = l
            blk.c2 = c
            return succeed()
        }
    }
    setBlock(v, kind, l, c, l, c)
    return succeed()
}

// markAt: MARK kind with its ends given.
func markAt(v *View, kind string, w []string) (string, bool) {
    var n []int
    for _, x := range w {
        k, ok := number(x)
        if !ok || k <= 0 {
            return badOperand(v, x)
        }
        n = append(n, k)
    }
    want := 4
    if kind == "LINE" {
        want = 2
    }
    if len(n) != want {
        return badOperand(v, strings.Join(w, " "))
    }
    if kind == "LINE" {
        n = []int{n[0], 0, n[1], 0}
    }
    for _, x := range []int{n[0], n[2]} {
        if !(firstl(v) <= x && x <= lastl(v)) {
            return emsg(v, "There is no line "+itoa(x))
        }
    }
    for _, x := range []int{n[1], n[3]} {
        if tooFar(v, x) {
            return failed()
        }
    }
    setBlock(v, kind, n[0], n[1], n[2], n[3])
    return succeed()
}

// setBlock marks a block of kind from line l1 column c1 to l2 c2.
func setBlock(v *View, kind string, l1, c1, l2, c2 int) {
    resetBlock()
    blk = &MBlock{v.fd, v, kind, c1, c2}
    v.marks["BLOCK1"] = l1
    v.marks["BLOCK2"] = l2
}

// blockForget unmarks the block if it is in file fd (as fd is closed).
func blockForget(fd *FData) {
    if blk != nil && blk.view != nil && blk.view.fd == fd {
        resetBlock()
    }
}

func resetBlock() (string, bool) {
    if blk != nil {
        delete(blk.view.marks, "BLOCK1")
        delete(blk.view.marks, "BLOCK2")
    }
    blk = nil
    return succeed()
}

// blockCols is the columns of line l in the block (last 0: to the end).
func blockCols(v *View, l int) (int, int, bool) {
    e, ok := blockEndsIn(v.fd)
    if !ok || !(e[0] <= l && l <= e[2]) {
        return 0, 0, false
    }
    switch blk.kind {
    case "LINE":
        return 1, 0, true
    case "BOX":
        return e[1], e[3], true
    }
    a, b := 1, 0
    if l == e[0] {
        a = e[1]
    }
    if l == e[2] {
        b = e[3]
    }
    return a, b, true
}

// blockRuns is color runs for the block on the part of line l a field
// shows.
func blockRuns(v *View, l, col, ln int) []Run {
    b1, b2, ok := blockCols(v, l)
    if !ok {
        return nil
    }
    a := imax(b1, col)
    b := col + ln
    if b2 != 0 {
        b = imin(b2+1, col+ln)
    }
    if a >= b {
        return nil
    }
    ar := "BLOCK"
    if l == v.cur {
        ar = "CBLOCK"
    }
    return []Run{{a - col + 1, b - a, areaAttr(v, ar, false)}}
}

// The clipboard

// cmdClipboard: CLIPboard COpy | CUt | Paste.
func cmdClipboard(v *View, s string) (string, bool) {
    a := upper(trimBoth(s))
    if a == "" {
        return missingOperand(v)
    }
    if abbrev(a, "COPY", 2) {
        return clipCopyUnmark(v)
    }
    if abbrev(a, "CUT", 2) {
        if _, ok := clipCopy(v); !ok {
            return failed()
        }
        return blockDelete(v, false)
    }
    if abbrev(a, "PASTE", 1) {
        kind, lines, why, ok := clipTake()
        if !ok {
            return emsgUTF8(v, why)
        }
        return pasteLines(v, kind, lines, false)
    }
    // (else SET CLIPBOARD's operands)
    return setClipboard(v, s)
}

// blockLines is the marked block's text, as UTF-8 lines.
func blockLines() ([]string, bool) {
    e, ok := blockEnds()
    if !ok {
        return nil, false
    }
    bv := blk.view
    var lines []string
    for l := e[0]; l <= e[2]; l++ {
        line := bv.lt(l)
        b1, b2, _ := blockCols(bv, l)
        if blk.kind == "BOX" {
            line = left(from(untabAt(blk.view, untabAt(blk.view, line, b1), b2+1), b1), b2-b1+1)
        } else {
            line = untabAt(blk.view, line, b1)
            if b2 != 0 {
                line = untabAt(blk.view, line, b2+1)
            }
            end := 0
            if b2 != 0 {
                end = b2 + 1
            }
            if x, ok := subOK(line, b1, end); ok {
                line = x
            } else {
                line = from(line, b1)
            }
        }
        lines = append(lines, toUTF8(bv, line))
    }
    return lines, true
}

// clipCopyUnmark: CLIPBOARD COPY -- the block copied, then unmarked.
func clipCopyUnmark(v *View) (string, bool) {
    if _, ok := clipCopy(v); !ok {
        return failed()
    }
    return resetBlock()
}

// clipCopy puts the block on the clipboard (the editor's own, and as
// SET CLIPBOARD says: clip.go).
func clipCopy(v *View) (string, bool) {
    if _, ok := blockEndsIn(v.fd); !ok {
        return emsg(v, "No marked block in this file")
    }
    lines, _ := blockLines()
    m, ok := clipPut(blk.kind, lines)
    if !ok {
        return emsgUTF8(v, m)
    }
    msg(v, m)
    return succeed()
}

// osc52 hands lines to the terminal for its clipboard.
func osc52(lines []string) {
    if scr.stty == "" {
        return
    }
    writes(osc52Seq(strings.Join(lines, "\n"), os.Getenv("TMUX") != "", os.Getenv("STY") != ""))
    flush()
}

// osc52Seq is what sets the terminal's clipboard to s (OSC 52): inside
// tmux, both as it is (taken with tmux's set-clipboard on) and passed
// through (with allow-passthrough on, or before tmux 3.3); inside GNU
// screen, passed through in pieces short enough for it.
func osc52Seq(s string, tmux, screen bool) string {
    seq := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(s)) + "\x07"
    switch {
    case tmux:
        return seq + "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
    case screen:
        const piece = 760
        var b strings.Builder
        for i := 0; i < len(seq); i += piece {
            b.WriteString("\x1bP" + seq[i:min(i+piece, len(seq))] + "\x1b\\")
        }
        return b.String()
    }
    return seq
}

// blockDelete deletes the block's text.
func blockDelete(v *View, quiet bool) (string, bool) {
    e, ok := blockEndsIn(v.fd)
    if !ok {
        return emsg(v, "No marked block in this file")
    }
    switch blk.kind {
    case "LINE":
        resetBlock()
        deleteLines(v, e[0], e[2]-e[0]+1)
    case "BOX":
        resetBlock()
        for l := e[0]; l <= e[2]; l++ {
            text := untabAt(v, untabAt(v, v.lt(l), e[1]), e[3]+1)
            if len(text) >= e[1] {
                replaceLine(v, l, sub(text, 1, e[1])+from(text, e[3]+1))
            }
        }
    default:
        t1 := untabAt(v, v.lt(e[0]), e[1])
        first, ok := subOK(t1, 1, e[1])
        if !ok {
            first = t1
        }
        last := ""
        if e[3] != 0 {
            last = from(untabAt(v, v.lt(e[2]), e[3]+1), e[3]+1)
        }
        resetBlock()
        replaceLine(v, e[0], first+last)
        if e[2] > e[0] {
            deleteLines(v, e[0]+1, e[2]-e[0])
        }
        v.cur = e[0]
    }
    v.fd.alt++
    if !quiet {
        msg(v, "Block deleted")
    }
    return succeed()
}

// pasteLines puts lines (UTF-8) into the file at the cursor.
func pasteLines(v *View, kind string, lines []string, quiet bool) (string, bool) {
    pasted = nil
    var nw []string
    for _, x := range lines {
        t, ok := fromUTF8(v, x)
        if !ok {
            return emsg(v, "Too many different characters for this file")
        }
        nw = append(nw, t)
    }
    if v.bykey && v.aidfld != nil && v.aidfld.id.kind == fkCmd {
        c := 1
        if v.aidscr != nil {
            c = v.aidscr[1] - v.aidfld.col + 1
        }
        n0 := ""
        if len(nw) > 0 {
            n0 = nw[0]
        }
        v.cmdtext = left(v.cmdtext, c-1) + n0 + from(v.cmdtext, c)
        v.cursor = fieldCursor(fid(fkCmd), c+len(n0))
        return succeed()
    }
    if kind == "BOX" {
        return pasteBox(v, nw, quiet)
    }
    l := v.cur
    if v.aidpos != nil {
        l = v.aidpos[0]
    }
    l = imax(tofl(v), imin(l, lastl(v)))
    if kind == "LINE" || v.aidpos == nil || v.aidpos[1] == 0 || l == tofl(v) {
        insertLines(v, l, nw, nil)
        v.cur = l + len(nw)
        pasted = &Pasted{"LINE", l + 1, 0, l + len(nw), 0}
    } else {
        c := v.aidpos[1]
        whole := untabAt(v, v.lt(l), c) // (not inside a tab)
        text := left(whole, c-1)
        tail := from(whole, c)
        n := len(nw)
        // (each line as TRUNC and SPILL have it, as a BOX paste is)
        cut := false
        if n == 1 {
            _, _, cut = fitLine(v, l, text+nw[0]+tail)
            v.cursor = dataCursor(v, l, c+len(nw[0]))
            pasted = &Pasted{"STREAM", l, c, l, imax(c, c+len(nw[0])-1)}
        } else {
            replaceLine(v, l, text+nw[0])
            rest := append(append([]string(nil), nw[1:n-1]...), nw[n-1]+tail)
            insertLines(v, l, rest, nil)
            // (from the last up: what spills from a line goes after it)
            above := 0 // (lines added above the last pasted one)
            for i := l + n - 1; i >= l; i-- {
                _, a, c1 := fitLine(v, i, v.lt(i))
                cut = cut || c1
                if i < l+n-1 {
                    above += a
                }
            }
            last := l + n - 1 + above
            v.cur = last
            v.cursor = dataCursor(v, last, len(nw[n-1])+1)
            pasted = &Pasted{"STREAM", l, c, last, imax(1, len(nw[n-1]))}
        }
        if cut {
            msg(v, "Truncated")
        }
    }
    v.fd.alt++
    if !quiet {
        msg(v, itoa(len(nw))+" line(s) pasted")
    }
    return succeed()
}

// pasteBox puts the BOX lines nw in at the cursor.
func pasteBox(v *View, nw []string, quiet bool) (string, bool) {
    if len(nw) == 0 {
        return succeed()
    }
    l := v.cur
    if v.aidpos != nil {
        l = v.aidpos[0]
    }
    l = imax(firstl(v), l)
    c := 1
    if v.aidpos != nil && v.aidpos[1] != 0 {
        c = v.aidpos[1]
    }
    row := l
    cut := false
    w := len(tabExpandAt(v, nw[0], c))
    for i := 0; i < len(nw); i++ {
        if row > lastl(v) {
            insertLines(v, lastl(v), []string{""}, nil)
        }
        seg := tabExpandAt(v, nw[i], c)
        text := untabAt(v, v.lt(row), c)
        tail := from(text, c)
        t := left(text, c-1) + seg + tail
        if tail == "" {
            t = trim(t)
        }
        _, added, c1 := fitLine(v, row, t)
        cut = cut || c1
        row += 1 + added
    }
    v.cursor = dataCursor(v, l, c)
    pasted = &Pasted{"BOX", l, c, row - 1, imax(c, c+w-1)}
    v.fd.alt++
    if cut {
        msg(v, "Truncated")
    }
    if !quiet {
        msg(v, itoa(len(nw))+" line(s) pasted")
    }
    return succeed()
}

// untabAll is text s with each tab in it (and its TAB_FILL) made
// blanks; s with TABSIN OFF.
func untabAll(v *View, s string) string {
    if v.fd.tabsin == 0 || !strings.Contains(s, "\t") {
        return s
    }
    b := []byte(s)
    for i, c := range b {
        if c == '\t' {
            b[i] = ' '
            for j := i + 1; j < len(b) && b[j] == TAB_FILL_B; j++ {
                b[j] = ' '
            }
        }
    }
    return string(b)
}

// untabAt is line text s with the tab that column c falls inside turned
// into blanks.
func untabAt(v *View, s string, c int) string {
    if ch(s, c) != 0xFF {
        return s
    }
    return untabCover(v, s, c)
}

// untabCover is line s with the tab that covers column c (its tab
// character or its TAB_FILL) made blanks, so that what is written there
// stays in that column; s if no tab covers it, or with TABSIN OFF (byte
// FF is then a character, not a tab's filler).
func untabCover(v *View, s string, c int) string {
    if v.fd.tabsin == 0 {
        return s
    }
    i := c
    switch ch(s, c) {
    case '\t':
    case 0xFF:
        for i > 1 && ch(s, i) == 0xFF {
            i--
        }
        if ch(s, i) != '\t' {
            return s
        }
    default:
        return s
    }
    j := i + 1
    for ch(s, j) == 0xFF {
        j++
    }
    return sub(s, 1, i) + repl(" ", j-i) + from(s, j)
}

// markDrag: a mouse drag from screen row r1, column c1 to r2, c2: mark a
// block.
func markDrag(v *View, r1, c1, r2, c2 int, box bool) {
    l1, x1, ok := dragPos(v, r1, c1)
    if !ok {
        return
    }
    l2, x2, ok := dragPos(v, r2, c2)
    if !ok {
        return
    }
    if x1 == 0 || x2 == 0 {
        setBlock(v, "LINE", l1, 0, l2, 0)
        return
    }
    k := "STREAM"
    if box {
        k = "BOX"
    }
    setBlock(v, k, l1, x1, l2, x2)
}

// dragPos is the file line and column (0 in the prefix area) at screen
// row r, column c.
func dragPos(v *View, r, c int) (int, int, bool) {
    f, off, ok := scrFieldAt(r, c)
    if !ok {
        return 0, 0, false
    }
    id := f.id
    if id.has < 2 || id.kind == fkReserved {
        return 0, 0, false
    }
    l := id.l
    if !(firstl(v) <= l && l <= lastl(v)) {
        return 0, 0, false
    }
    switch id.kind {
    case fkData:
        st := v.verifyL + v.hshift
        if id.has >= 3 {
            st = id.col
        }
        return l, st + off - 1, true
    case fkPrefix:
        return l, 0, true
    }
    return 0, 0, false
}

// pasteText inserts the terminal's paste.
func pasteText(v *View, s string) {
    var lines []string
    sc := scan(s)
    for !sc.AtEnd() {
        lines = append(lines, sc.UptoOrEnd(cs("\r\n")))
        if !sc.Match("\r\n") {
            if !sc.Match("\r") {
                sc.Match("\n")
            }
        }
    }
    if strings.HasSuffix(s, "\r") || strings.HasSuffix(s, "\n") {
        lines = append(lines, "")
    }
    if len(lines) == 0 {
        return
    }
    pasteLines(v, "STREAM", lines, false)
}

// Commands on the block

// blockOperand: if s is BLOCK [...], what follows BLOCK.
func blockOperand(s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    w, _ := sc.Many(csLetters)
    if upper(w) == "BLOCK" && (sc.AtEnd() || sc.Peek() == ' ') {
        sc.Blanks()
        return trimBoth(sc.TabEnd()), true
    }
    return "", false
}

// blockCopy: COPY BLOCK [RESET], MOVE BLOCK [RESET].
func blockCopy(v *View, s, which string) (string, bool) {
    reset := false
    if s == "" {
    } else if abbrev(upper(s), "RESET", 5) {
        reset = true
    } else {
        return badOperand(v, s)
    }
    e, ok := blockEnds()
    if !ok {
        return emsg(v, "No marked block")
    }
    bv := blk.view
    kind := blk.kind
    lines, _ := blockLines()
    at := v.aidpos
    bykey := v.bykey
    if at != nil {
        v.aidpos = []int{at[0], at[1]}
    } else {
        v.aidpos = []int{v.cur, v.colptr}
    }
    if which == "MOVE" {
        if bv.fd == v.fd {
            d, ok := blockDest(e, kind, v.aidpos, len(lines))
            if !ok {
                v.aidpos = at
                return emsg(v, "The cursor is in the block")
            }
            v.aidpos = d
            blockDelete(v, true)
        } else {
            // (a move stays in its file -- any view of it -- as a prefix
            // M does; COPY BLOCK copies into another)
            v.aidpos = at
            return emsg(v, "MOVE BLOCK moves within the block's file; COPY BLOCK copies it to another")
        }
    }
    v.bykey = false
    if _, ok := pasteLines(v, kind, lines, true); !ok {
        v.aidpos = at
        v.bykey = bykey
        return failed()
    }
    v.aidpos = at
    v.bykey = bykey
    resetBlock()
    if !reset && pasted != nil {
        setBlock(v, pasted.kind, pasted.l1, pasted.c1, pasted.l2, pasted.c2)
    }
    w := "copied"
    if which == "MOVE" {
        w = "moved"
    }
    msg(v, "Block "+w)
    return succeed()
}

// blockDest is where text put in at at goes once the block has been
// deleted from the same file, or fails if at is inside the block.
func blockDest(e [4]int, kind string, at []int, h int) ([]int, bool) {
    l, c := at[0], at[1]
    switch kind {
    case "LINE":
        if e[0] <= l && l < e[2] {
            return nil, false
        }
        if l >= e[2] {
            l -= e[2] - e[0] + 1
        }
    case "STREAM":
        if c == 0 {
            if e[0] <= l && l < e[2] {
                return nil, false
            }
            if l >= e[2] {
                l -= e[2] - e[0]
            }
        } else {
            if (l > e[0] || (l == e[0] && c > e[1])) && (l < e[2] || (l == e[2] && c <= e[3])) {
                return nil, false
            }
            if l > e[2] {
                l -= e[2] - e[0]
            } else if l == e[2] && c > e[3] {
                c = e[1] + c - e[3] - 1
                l = e[0]
            }
        }
    case "BOX":
        if c != 0 && e[0] <= l+h-1 && l <= e[2] {
            if e[1] < c && c <= e[3] {
                return nil, false
            }
            if c > e[3] {
                if l < e[0] || l+h-1 > e[2] {
                    return nil, false
                }
                c -= e[3] - e[1] + 1
            }
        }
    }
    return []int{l, c}, true
}

// blockApplyF changes the text of the block in v's file: on each of its
// lines, the part in the block becomes f(part).
func blockApplyF(v *View, pad bool, f func(string) string) (string, bool) {
    e, ok := blockEndsIn(v.fd)
    if !ok {
        return emsg(v, "No marked block in this file")
    }
    n := 0
    for l := e[0]; l <= e[2]; l++ {
        b1, b2, _ := blockCols(v, l)
        text := v.lt(l)
        first := b1
        last := b2
        if last == 0 {
            last = len(text)
        }
        if pad {
            text = left(text, imax(len(text), last))
        }
        text = untabAt(v, untabAt(v, text, first), last+1)
        last = imin(last, len(text))
        if first > last {
            continue
        }
        if replaceLine(v, l, sub(text, 1, first)+f(sub(text, first, last+1))+from(text, last+1)) {
            n++
        }
    }
    if n > 0 {
        v.fd.alt++
    }
    return succeed()
}

// blockApply: UPPERCAS BLOCK and LOWERCAS BLOCK.
func blockApply(v *View, fn func(string) string) (string, bool) {
    return blockApplyF(v, false, fn)
}

// cmdFillbox: FILLbox [c].
func cmdFillbox(v *View, s string) (string, bool) {
    c := trimBoth(s)
    if c == "" {
        c = " "
    }
    if len(c) > 1 {
        return badOperand(v, s)
    }
    return blockApplyF(v, true, func(x string) string { return repl(c, len(x)) })
}

// blockShift: SHIFT Left|Right n BLOCK.
func blockShift(v *View, n int, dir string) (string, bool) {
    e, ok := blockEndsIn(v.fd)
    if !ok {
        return emsg(v, "No marked block in this file")
    }
    if n == 0 {
        return succeed()
    }
    if blk.kind == "BOX" {
        return blockApplyF(v, true, func(s string) string {
            // (a tab in the box made blanks first: shifted part way,
            // its fillers would be left without it, and the box narrow)
            s = untabAll(v, s)
            if dir == "<" {
                return left(from(s, n+1), len(s))
            }
            return left(repl(" ", n)+s, len(s))
        })
    }
    changed, cut := false, false
    for l, last := e[0], e[2]; l <= last; l++ {
        chg, a, c := fitLine(v, l, shiftLine(v, v.lt(l), n, dir))
        changed = changed || chg
        l += a
        last += a
        cut = cut || c
    }
    if cut {
        msg(v, "Truncated")
    }
    if changed {
        v.fd.alt++
    }
    return succeed()
}

// cmdOverlaybox: OVERLAYBox.
func cmdOverlaybox(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, s)
    }
    if _, ok := blockEnds(); !ok {
        return emsg(v, "No marked block")
    }
    if blk.kind == "STREAM" {
        return emsg(v, "OVERLAYBOX needs a BOX or LINE block")
    }
    lines, _ := blockLines()
    var nw []string
    for _, x := range lines {
        t, ok := fromUTF8(v, x)
        if !ok {
            return emsg(v, "Too many different characters for this file")
        }
        nw = append(nw, t)
    }
    l := v.cur
    if v.aidpos != nil {
        l = v.aidpos[0]
    }
    l = imax(firstl(v), l)
    c := v.colptr
    if blk.kind == "LINE" {
        c = 1
    } else if v.aidpos != nil {
        c = v.aidpos[1]
        if c == 0 {
            c = 1
        }
    }
    row := l
    changed := false // (no change, no ALT)
    cut := false
    for i := 0; i < len(nw); i++ {
        if row > lastl(v) {
            insertLines(v, lastl(v), []string{""}, nil)
            changed = true
        }
        seg := tabExpandAt(v, nw[i], c)
        w := len(seg)
        text := untabAt(v, untabAt(v, v.lt(row), c), c+w)
        text = left(text, imax(len(text), c-1))
        chg, added, c1 := fitLine(v, row, sub(text, 1, c)+seg+from(text, c+w))
        changed = changed || chg
        cut = cut || c1
        row += 1 + added
    }
    if cut {
        msg(v, "Truncated")
    }
    if changed {
        v.fd.alt++
    }
    return succeed()
}

// TAG and SET HIGHLIGHT

// cmdTag: TAG [More|Less] [target].
func cmdTag(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    // (MORE or LESS, abbreviated to M, Mo ...: a word on its own)
    mode := ""
    p := sc.Pos
    if w, ok := sc.Many(csLetters); ok && (sc.AtEnd() || sc.Peek() == ' ') {
        if abbrev(upper(w), "MORE", 1) {
            mode = "MORE"
        } else if abbrev(upper(w), "LESS", 1) {
            mode = "LESS"
        }
    }
    if mode == "" {
        sc.Pos = p
    }
    sc.Blanks()
    if sc.AtEnd() && mode != "" {
        return missingOperand(v)
    }
    if sc.AtEnd() {
        for l := firstl(v); l <= lastl(v); l++ {
            if inScope(v, l) {
                v.ln(l).tag = false
            }
        }
        msg(v, "No lines tagged")
        return succeed()
    }
    t, ok := tgtOptional(v, sc)
    if !ok {
        return failed()
    }
    if t.kind != tkString {
        return emsg(v, "TAG needs a string target")
    }
    n := 0
    for l := firstl(v); l <= lastl(v); l++ {
        if !inScope(v, l) {
            continue
        }
        if lineMatches(v, l, t.terms) {
            v.ln(l).tag = mode != "LESS"
            n++
        } else if mode == "" {
            v.ln(l).tag = false
        }
    }
    w := "tagged"
    if mode == "LESS" {
        w = "untagged"
    }
    msg(v, itoa(n)+" line(s) "+w)
    return succeed()
}

// setHighlight: HIGhlight OFF | ALTERED | TAGGED | SELECT n [m].
func setHighlight(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 0 {
        return missingOperand(v)
    }
    a := upper(w[0])
    if len(w) == 1 && a == "OFF" {
        v.highlight = nil
        return succeed()
    }
    if len(w) == 1 && abbrev(a, "ALTERED", 3) {
        v.highlight = &Highlight{kind: "ALTERED"}
        return succeed()
    }
    if len(w) == 1 && abbrev(a, "TAGGED", 3) {
        v.highlight = &Highlight{kind: "TAGGED"}
        return succeed()
    }
    if abbrev(a, "SELECT", 3) && 2 <= len(w) && len(w) <= 3 {
        n, ok := number(w[1])
        if !ok || n < 0 {
            return badOperand(v, w[1])
        }
        m := n
        if len(w) == 3 {
            k, ok := number(w[2])
            if !ok || k < n {
                return badOperand(v, w[2])
            }
            m = k
        }
        v.highlight = &Highlight{"SELECT", n, m}
        return succeed()
    }
    return badOperand(v, s)
}

// highlighted: is line l highlighted (SET HIGHLIGHT)?
func highlighted(v *View, l int) bool {
    h := v.highlight
    if h == nil || l < 1 || l > v.nl() {
        return false
    }
    r := v.ln(l)
    switch h.kind {
    case "ALTERED":
        return r.alt
    case "TAGGED":
        return r.tag
    case "SELECT":
        return h.n <= r.sel && r.sel <= h.m
    }
    return false
}

// lineArea is the color area of line l's text.
func lineArea(v *View, l int) string {
    if l == v.cur {
        return "CURLINE"
    }
    if highlighted(v, l) {
        return "HIGHLIGHT"
    }
    return "FILEAREA"
}
