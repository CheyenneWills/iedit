// Build the screen as a list of 3270-style fields.
//
//	row 1          ID line (file name, Size, Line, Col, Alt)
//	rows 2..       message lines
//	..R-2          file area: prefix area, a gap, then the data
//	row R-1        "====>" and the command line
//	row R          status area ("I E D I T  1 File")
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "sort"
    "strings"
)

const (
    TOF_TEXT     = "* * * Top of File * * *"
    EOF_TEXT     = "* * * End of File * * *"
    PREFIX_WIDTH = 5
    CURPOS_WIDTH = 18
)

// rowItem is what a file area row shows.
type rowItem struct {
    kind string // "L" line, "S" shadow, "I" input row
    l    int    // L: line; S: first; I: row number
    k    int    // L: row of the line; S: count
}

// layout returns the fields for view v shown in a screen at row top,
// column lcol, of rows by cols (0: the whole terminal), and the cursor
// row and column; the status area only if status is "draw".
func layout(v *View, top, lcol, rows, cols int, status string) ([]*Field, int, int) {
    if top == 0 {
        top = 1
    }
    if lcol == 0 {
        lcol = 1
    }
    R := rows
    if R == 0 {
        R = scr.rows
    }
    C := cols
    if C == 0 {
        C = scr.cols
    }
    if rows == 0 {
        status = "draw"
    }
    if v.inputmode == "POWER" {
        return powerLayout(v, top, lcol, R, C)
    }
    p := &layoutState{v: v, top: top, lcol: lcol, R: R, C: C, status: status}
    p.planRows()
    p.planColumns()
    p.planItems()
    p.screenGlobals()
    p.messageFields()
    p.fileAreaFields()
    p.bandFields()
    p.cmdlineFields()
    p.statusFields()
    crsR, crsC := p.placeCursor()
    p.finish()
    crsR += top - 1
    crsC += lcol - 1
    return p.fl, crsR, crsC
}

// layoutState is what layout works out about a logical screen as it makes
// its fields: its size and place, the rows (file area, command line,
// messages, scale, tab line), the columns (prefix area, gap, gutter,
// text), which line goes on each row, and the fields made so far.
type layoutState struct {
    v                                *View
    top, lcol, R, C                  int
    status                           string
    fl                               []*Field
    faTop, faBot, cmdrow             int
    mrows, kept                      []int
    brow                             int
    btext                            string
    crow, srow, trow                 int
    pw, pcol, lw, rw, gapcol, gitcol int
    foldcol                          int
    diagcol                          int // a language server's marks (0: none)
    gs                               string
    dcol, dlen, hs, vstart, vend     int
    hasVend                          bool
    skip                             map[int]string
    rowline                          map[int]rowItem
    lastdata                         map[int]*Field
    firstrow                         map[int]int
    blameField                       *Field
    ccol                             int
}

// inM: is row r one of the message lines' (one written over what is
// there)?
func (p *layoutState) inM(r int) bool {
    for _, x := range p.mrows {
        if x == r {
            return true
        }
    }
    return false
}

// planRows works out the rows: the command line's, the file area's, the
// message lines' (and IGIT BLAME's), the ID line, and the current line's,
// the scale's and the tab line's.
func (p *layoutState) planRows() {
    v := p.v
    v.scrrows = p.R

    p.faTop = 2
    p.cmdrow = 0

    switch v.cmdline {
    case "TOP":
        p.cmdrow, p.faTop, p.status, p.faBot = 2, 3, "", p.R
    case "BOTTOM":
        p.cmdrow, p.status, p.faBot = p.R, "", p.R-1
    case "OFF":
        p.cmdrow, p.status, p.faBot = 0, "", p.R
    default:
        if p.status != "" {
            p.cmdrow = p.R - 1
        } else {
            p.cmdrow = p.R
        }
        p.faBot = p.cmdrow - 1
    }

    mrow := 2
    if r, ok := specRow(v.msgpos, p.R); ok && r >= 1 && r <= p.R {
        mrow = r
    }
    // the message lines' rows: from MSGLINE's, as many as it says.  Only
    // the first is kept blank (XEDIT's behavior, checked on a real one),
    // and not if the command line is on it: a message is written over the
    // command line until the next key.  The others are written over what
    // is there only while there are that many messages.
    var mlist []int
    if !v.msgoff {
        for r := mrow; len(mlist) < v.msgline && r <= p.R; r++ {
            mlist = append(mlist, r)
        }
        if len(mlist) > 0 && mlist[0] != p.cmdrow {
            p.kept = mlist[:1]
        }
    }

    if v.msgmode && !v.msgoff && len(v.msgs) <= v.msgline {
        for i := 0; i < len(v.msgs) && i < len(mlist); i++ {
            p.mrows = append(p.mrows, mlist[i])
        }
    }
    // IGIT BLAME ON: who last changed the current line, on the message line
    // while there is no message (git.go) -- with OVERLAY over the file, as
    // a message is
    // (the row is kept while BLAME is on, even with nothing to show for
    // the current line: the cursor's line's blame goes there too)
    p.brow, p.btext = 0, ""
    if len(p.mrows) == 0 && len(p.kept) > 0 && gitBlameOn(v) {
        p.brow = p.kept[0]
        p.btext, _ = gitBlameText(v)
    }
    if v.msgoverlay {
        p.kept = nil
        if p.brow > 0 {
            p.mrows = append(p.mrows, p.brow)
        }
    }

    if !p.inM(1) {
        idt, idcs := idline(v, p.C)
        f := field(fid(fkID), 1, 1, p.C, true, areaAttr(v, "IDLINE", true), idt)
        f.cs = idcs
        p.fl = append(p.fl, f)
    }
    p.crow = (p.faTop + p.faBot) / 2
    if x, ok := specRow(v.curline, p.R); ok && x >= p.faTop && x <= p.faBot {
        p.crow = x
    }
    p.srow = 0
    if v.scale != "" {
        if x, ok := specRow(v.scale, p.R); ok && x >= p.faTop && x <= p.faBot && x != p.crow {
            p.srow = x
        }
    }
    p.trow = 0
    if v.tabline != "" {
        if x, ok := specRow(v.tabline, p.R); ok && x >= p.faTop && x <= p.faBot && x != p.crow && x != p.srow {
            p.trow = x
        }
    }

}

// planColumns works out the columns: the prefix area's, the gap's, the
// gutter's (git's markers and folding) and the text's, with VERIFY and
// the horizontal shift.
func (p *layoutState) planColumns() {
    v := p.v
    p.pw = prefixWidth(v)
    p.lw, p.rw = 0, 0
    p.pcol, p.gapcol = 0, 0
    px := v.prefix
    if v.inputmode != "" {
        px = "OFF"
    }
    switch px {
    case "LEFT":
        p.pcol, p.lw, p.gapcol = 1, p.pw+1, p.pw+1
    case "RIGHT":
        p.pcol, p.rw, p.gapcol = p.C-p.pw+1, p.pw+1, p.C-p.pw
    }
    p.gitcol = p.gapcol
    p.foldcol = 0
    p.gs = gutterSide(v)
    switch p.gs {
    case "LEFT":
        p.gitcol = p.lw + 1
        if p.pcol == 1 {
            p.gitcol--
        }
        p.foldcol = p.gitcol + 1
        p.lw = p.foldcol
        if p.pcol == 1 {
            p.gapcol = 0
        }
    case "RIGHT":
        p.gitcol = p.C - p.rw
        if p.pcol > 1 {
            p.gitcol++
        }
        p.foldcol = p.gitcol - 1
        p.rw = p.C - p.foldcol + 1
        if p.pcol > 1 {
            p.gapcol = 0
        }
    }
    // (a language server's marks: with the gutter, a column of their own
    // at its outer side, for a file that has a server; else the gap's,
    // when there is one)
    p.diagcol = p.gapcol
    if p.gs != "" && v.fd.lsp != nil {
        switch p.gs {
        case "LEFT":
            p.diagcol = p.gitcol
            p.gitcol++
            p.foldcol++
            p.lw++
        case "RIGHT":
            p.diagcol = p.gitcol
            p.gitcol--
            p.foldcol--
            p.rw++
        }
    }
    p.dcol = p.lw + 1
    p.dlen = p.C - p.lw - p.rw
    if v.verifyAreas == nil && v.verifyR != 0 {
        p.dlen = imin(p.dlen, v.verifyR-v.verifyL+1)
    }
    // (a screen too narrow for the prefix area, the gutter and the rest
    // still has a column of the file)
    p.dlen = imax(p.dlen, 1)
    v.dataLen = p.dlen
    p.hs = v.hshift
    if v.textwrap {
        p.hs = 0
    }
    p.vstart = v.verifyL + p.hs
    p.vend = 0
    p.hasVend = false
    if v.verifyR != 0 {
        p.vend = v.verifyR + p.hs
        p.hasVend = true
    }

}

// planItems works out what goes on each row of the file area: the rows
// reserved and kept for messages skipped, the current line on its row,
// and the lines (and shadow lines) above and below it, each taking as
// many rows as it needs.
func (p *layoutState) planItems() {
    v := p.v
    p.skip = map[int]string{}
    for a := range v.reserved {
        if x, ok := specRow(a, p.R); ok && x >= p.faTop && x <= p.faBot {
            p.skip[x] = a
        }
    }
    k := 0
    for _, x := range p.kept {
        if !(p.faTop <= x && x <= p.faBot) {
            continue
        }
        if _, ok := p.skip[x]; !ok {
            p.skip[x] = "MSG"
        }
        k++
        if p.srow == x {
            p.srow = 0
        }
        if p.trow == x {
            p.trow = 0
        }
    }
    v.farows = p.faBot - p.faTop + 1 - k
    v.facols = p.dlen

    if p.srow != 0 {
        k = lineRows(v, v.cur, p.dlen, p.vstart)
        if p.crow < p.srow && p.srow < p.crow+k {
            if p.crow+k <= p.faBot {
                p.srow = p.crow + k
            } else {
                p.srow = 0
            }
        }
    }

    p.rowline = map[int]rowItem{}
    if p.srow != 0 {
        p.skip[p.srow] = "SCALE"
    }
    if p.trow != 0 {
        p.skip[p.trow] = "TABLINE"
    }
    for p.skip[p.crow] != "" && p.crow < p.faBot {
        p.crow++
    }
    r := p.crow
    items := []rowItem{{"L", v.cur, 0}}
    if v.inputmode == "" {
        items = append(items, displayItems(v, v.cur, 1)...)
    }
outF:
    for _, a := range items {
        if a.kind == "S" {
            for p.skip[r] != "" {
                r++
            }
            if r > p.faBot {
                break
            }
            p.rowline[r] = a
            r++
            continue
        }
        n := lineRows(v, a.l, p.dlen, p.vstart)
        for kk := 0; kk <= n-1; kk++ {
            for p.skip[r] != "" {
                r++
            }
            if r > p.faBot {
                break outF
            }
            p.rowline[r] = rowItem{"L", a.l, kk}
            r++
        }
    }
    if v.inputmode != "" {
        kk := 0
        for r <= p.faBot {
            if p.skip[r] == "" {
                kk++
                p.rowline[r] = rowItem{"I", kk, 0}
            }
            r++
        }
    }
    r = p.crow - 1
outB:
    for _, a := range displayItems(v, v.cur, -1) {
        if a.kind == "S" {
            for p.skip[r] != "" {
                r--
            }
            if r < p.faTop {
                break
            }
            p.rowline[r] = a
            r--
            continue
        }
        n := lineRows(v, a.l, p.dlen, p.vstart)
        for kk := n - 1; kk >= 0; kk-- {
            for p.skip[r] != "" {
                r--
            }
            if r < p.faTop {
                break outB
            }
            p.rowline[r] = rowItem{"L", a.l, kk}
            r--
        }
    }

}

// screenGlobals tells the screen (screen.go) where the file area, the
// current line and the tab columns are.
func (p *layoutState) screenGlobals() {
    v := p.v
    scr.faTop = p.faTop
    for p.skip[scr.faTop] == "MSG" && scr.faTop < p.faBot {
        scr.faTop++
    }
    scr.faBot = p.faBot
    for p.skip[scr.faBot] == "MSG" && scr.faBot > p.faTop {
        scr.faBot--
    }
    scr.currow = p.crow
    scr.canleft = p.hs > 0
    scr.textwrap = v.textwrap
    scr.codec = v.codec
    scr.nondisp = nondispChar

    scr.tabcols = nil
    for _, a := range v.tabs {
        if a-p.vstart >= 0 && a-p.vstart < p.dlen {
            scr.tabcols = append(scr.tabcols, p.dcol+a-p.vstart)
        }
    }
}

// messageFields makes the message lines' fields and the IGIT BLAME line's.
func (p *layoutState) messageFields() {
    v := p.v
    for k := 1; k <= len(v.msgs) && k <= len(p.mrows) && p.mrows[k-1] != p.brow; k++ {
        f := field(fid(fkMsg), p.mrows[k-1], 1, p.C, true, areaAttr(v, "MSGLINE", true), v.msgs[k-1])
        // (over the command line, until the next key: screen.go)
        f.cover = p.mrows[k-1] == p.cmdrow
        p.fl = append(p.fl, f)
    }
    // (the blame line, if any: above)

    if p.brow > 0 {
        bt, bcs := uiText(v, p.btext)
        bf := field(fid(fkBlame), p.brow, 1, p.C, true, areaAttr(v, "GITBLAME", true), left(bt, p.C))
        bf.cs = bcs
        p.blameField = bf
        p.fl = append(p.fl, bf)
    }

}

// fileAreaFields makes the fields of the file area, row by row: the tab
// line and scale, reserved lines, input mode's rows, shadow lines, and
// each line's prefix area and text.
func (p *layoutState) fileAreaFields() {
    v := p.v
    p.lastdata = map[int]*Field{}
    p.firstrow = map[int]int{}
    for r := p.faTop; r <= p.faBot; r++ {
        if p.inM(r) {
            continue
        }
        if p.trow != 0 && r == p.trow {
            p.fl = append(p.fl, field(fid(fkTabline), r, p.dcol, p.dlen, true, areaAttr(v, "TABLINE", true),
                tablineText(v, p.dlen, p.vstart)))
            continue
        }
        if p.srow != 0 && r == p.srow {
            t := ""
            if v.verifyAreas != nil {
                t = areasScale(v, p.dlen, p.hs)
            } else {
                t = scaleText(v, p.dlen, p.vstart)
            }
            p.fl = append(p.fl, field(fid(fkScale), r, p.dcol, p.dlen, true, areaAttr(v, "SCALE", true), t))
            continue
        }
        if sk := p.skip[r]; sk != "" {
            if a, ok := v.reserved[sk]; ok {
                p.fl = append(p.fl, reservedFields(v, sk, r, p.C, a)...)
                continue
            }
        }
        idx, ok := p.rowline[r]
        if !ok {
            continue
        }
        if idx.kind == "I" {
            col := imax(1, p.vstart)
            fcol := p.dcol + col - p.vstart
            ln := p.dlen - (col - p.vstart)
            if p.hasVend {
                ln = imin(ln, p.vend-col+1)
            }
            if v.trunc != 0 {
                ln = imin(ln, v.trunc-col+1)
            }
            t := ""
            if x, ok := subnOK(v.mask, col, ln); ok {
                t = x
            } else {
                t = from(v.mask, col)
            }
            f := field(fidLC(fkInput, idx.l, col), r, fcol, imax(0, ln), ln <= 0, areaAttr(v, "FILEAREA", false), t)
            f.stop = true
            p.fl = append(p.fl, f)
            continue
        }
        if idx.kind == "S" {
            if p.pcol != 0 {
                id := FieldID{kind: fkPrefix, l: idx.l, sub: "SHADOW", has: 3}
                p.fl = append(p.fl, field(id, r, p.pcol, p.pw, false, areaAttr(v, "PREFIX", false), prefixText(v, idx.l, p.pw)))
            }
            id := FieldID{kind: fkShadow, l: idx.l, count: idx.k, col: idx.k, has: 3}
            p.fl = append(p.fl, field(id, r, p.dcol, p.dlen, true, areaAttr(v, "SHADOW", true), shadowText(idx.k, p.dlen)))
            continue
        }
        k := idx.k
        l := idx.l
        if k == 0 {
            p.firstrow[r] = l
        }
        a := areaAttr(v, lineArea(v, l), false)
        if p.pcol != 0 && k == 0 {
            p.prefixField(r, l)
            a = areaAttr(v, lineArea(v, l), false)
        }
        if l == tofl(v) || l == eofl(v) {
            ar := "TOFEOF"
            if l == v.cur {
                if colorsOf(v)["CTOFEOF"] != nil {
                    ar = "CTOFEOF"
                } else {
                    ar = "CURLINE"
                }
            }
            t := eofText(v)
            if l == tofl(v) {
                t = tofText(v)
            }
            // (the cursor may sit on it -- for SOS LINEADD, say -- though
            // nothing can be typed there)
            tf := field(fidL(fkData, l), r, p.dcol, p.dlen, true, areaAttr(v, ar, true), t)
            tf.rest = 'E'
            if l == tofl(v) {
                tf.rest = 'T'
            }
            p.fl = append(p.fl, tf)
        } else if v.verifyAreas != nil {
            p.fl = append(p.fl, areaFields(v, l, r, p.dcol, p.dlen, p.hs, a)...)
            p.lastdata[l] = nil
        } else {
            p.textField(r, l, k, a)
        }
    }
}

// prefixField makes the prefix area's field for line l on row r: a
// prefix command pending there, a language server's mark, or the line's
// number or ====, in the current line's color on the current line.
func (p *layoutState) prefixField(r, l int) {
    v := p.v
    if pend, ok := pendingOn(v, l); ok {
        p.fl = append(p.fl, field(fidL(fkPrefix, l), r, p.pcol, p.pw, false, areaAttr(v, "PENDING", false), pend))
    } else {
        ar := "PREFIX"
        if l == v.cur {
            if colorsOf(v)["CPREFIX"] != nil {
                ar = "CPREFIX"
            } else {
                ar = "CURLINE"
            }
        }
        p.fl = append(p.fl, field(fidL(fkPrefix, l), r, p.pcol, p.pw, false, areaAttr(v, ar, false), prefixText(v, l, p.pw)))
    }
}

// textField makes the field for row k (0 the first) of line l's text, on
// row r, in color a: the part of the line that row shows (VERIFY, the
// horizontal shift, TRUNC), what follows it on the line, and its colors
// -- the grammar's, SHELL output's, the language server's, matches, the
// speller's, tabs and the marked block.  A wrapped line's rows are
// chained (cont).
func (p *layoutState) textField(r, l, k int, a string) {
    v := p.v
    col := p.vstart + k*p.dlen
    ln := p.dlen
    if p.hasVend {
        ln = imin(p.dlen, p.vend-col+1)
    }
    fcol := p.dcol
    if col < 1 {
        fcol += 1 - col
        ln = imax(0, ln-(1-col))
        col = 1
    }
    stop := false
    if v.trunc != 0 && v.trunc-col+1 < ln {
        ln = imax(0, v.trunc-col+1)
        stop = true
    }
    if ln <= 0 && k > 0 {
        if prev := p.lastdata[l]; prev != nil {
            prev.stop = true
        }
        return
    }
    ro := ln <= 0
    ln = imax(0, ln)
    text := v.lt(l)
    t := ""
    if x, ok := subnOK(text, col, ln); ok {
        t = x
    } else {
        t = from(text, col)
    }
    f := field(fidLC(fkData, l, col), r, fcol, ln, ro, a, t)
    f.stop = stop
    if !stop {
        tl := from(text, col+ln)
        f.tail = &tl
        if v.trunc != 0 {
            f.tmax = v.trunc - (col + ln - 1)
            f.tmaxSet = true
        }
    }
    f.runs = synFieldRuns(v, l, col, ln, lineArea(v, l))
    f.runs = append(f.runs, outRuns(v, l, col, ln)...)
    f.runs = append(f.runs, lspOccRuns(v, l, col, ln)...)
    f.runs = append(f.runs, matchRuns(v, l, col, ln)...)
    f.runs = append(f.runs, lspRuns(v, l, col, ln)...)
    f.runs = append(f.runs, spellRuns(v, l, col, ln)...)
    f.runs = append(f.runs, tabRuns(v, f)...)
    f.runs = append(f.runs, blockRuns(v, l, col, ln)...)
    p.fl = append(p.fl, f)
    // (a wrapped line's rows chained: the line's tail is the last row's)
    if prev := p.lastdata[l]; prev != nil {
        prev.cont = f
        prev.tail = nil
        prev.tmax = 0
        prev.tmaxSet = false
    }
    p.lastdata[l] = f
}

// bandFields makes the fields of the band between the prefix area and
// the text: the gap, the gutter, and its git and fold markers.
func (p *layoutState) bandFields() {
    v := p.v
    if p.gapcol != 0 && colorsOf(v)["GAP"] != nil {
        a := areaAttr(v, "GAP", true)
        for _, f := range append([]*Field(nil), p.fl...) {
            if f.id.kind == fkPrefix {
                p.fl = append(p.fl, field(fid(fkGap), f.row, p.gapcol, 1, true, a, " "))
            }
        }
    }

    rowsOf := func(m map[int]int) []int {
        var k []int
        for r := range m {
            k = append(k, r)
        }
        sort.Ints(k)
        return k
    }
    // (with SET GUTTER ON, its columns filled on every row, in its
    // color, as the gap is -- when that color has a background)
    if p.gs != "" {
        if c := colorsOf(v)["GUTTER"]; c != nil && c.bg != "" {
            a := areaAttr(v, "GUTTER", true)
            for _, f := range append([]*Field(nil), p.fl...) {
                if f.id.kind == fkPrefix || f.id.kind == fkData && f.col == p.dcol {
                    for _, col := range []int{p.diagcol, p.gitcol, p.foldcol} {
                        // (the diagnostics' column is the gutter's only
                        // when it is not the gap's)
                        if col >= 1 && col <= p.C && !(col == p.diagcol && col == p.gapcol) {
                            p.fl = append(p.fl, field(fid(fkGutter), f.row, col, 1, true, a, " "))
                        }
                    }
                }
            }
        }
    }
    // (a marker keeps the band's background unless its color has one)
    bandArea := "GAP"
    if p.gs != "" {
        bandArea = "GUTTER"
    }
    markAttr := func(area string) string {
        c := colorsOf(v)[area]
        if c == nil {
            return areaAttr(v, area, true)
        }
        if band := colorsOf(v)[bandArea]; c.bg == "" && band != nil && band.bg != "" {
            c = c.copy()
            c.bg = band.bg
        }
        return colorAttr(c, true)
    }
    // (a language server's mark: E, W, I or H; in the gap, it takes the
    // place of git's)
    diag := map[int]bool{}
    if p.diagcol != 0 {
        for _, r := range rowsOf(p.firstrow) {
            g, ar, ok := lspMark(v, p.firstrow[r])
            if !ok {
                continue
            }
            diag[r] = true
            x := field(fid(fkDiagmark), r, p.diagcol, 1, true, markAttr(ar), " ")
            x.glyph = g
            p.fl = append(p.fl, x)
        }
    }
    if p.gitcol != 0 && v.git != "" {
        for _, r := range rowsOf(p.firstrow) {
            g, ar, ok := gitMarker(v, p.firstrow[r])
            if !ok || p.gitcol == p.diagcol && diag[r] {
                continue
            }
            x := field(fid(fkGitmark), r, p.gitcol, 1, true, markAttr(ar), " ")
            x.glyph = g
            p.fl = append(p.fl, x)
        }
    }
    if p.foldcol != 0 {
        for _, r := range rowsOf(p.firstrow) {
            g, ok := foldMark(v, p.firstrow[r])
            if !ok {
                continue
            }
            x := field(fid(fkFoldmark), r, p.foldcol, 1, true, markAttr("GUTTER"), " ")
            x.glyph = g
            p.fl = append(p.fl, x)
        }
    }

}

// cmdlineFields makes the command line's fields (and notes AUTOINDENT's
// step for the screen).
func (p *layoutState) cmdlineFields() {
    v := p.v
    if v.autoindent && p.vstart == 1 {
        st := indentLevel(v, v.cur)
        scr.autoindent = &AutoIndent{indentOpeners(v), st}
    } else {
        scr.autoindent = nil
    }

    p.ccol = 7
    if p.gs == "LEFT" && p.pcol == 1 {
        p.ccol = p.dcol
    }
    if p.cmdrow != 0 {
        a := repl("=", p.ccol-3) + ">"
        if pendingAny(v) {
            a = "P " + repl("=", p.ccol-4) + ">"
        }
        x := field(fid(fkArrow), p.cmdrow, 1, len(a), true, areaAttr(v, "ARROW", true), a)
        p.fl = append(p.fl, x)
        if v.inputmode != "" {
            p.fl = append(p.fl, field(fid(fkInputzone), p.cmdrow, p.ccol, p.C-p.ccol+1, true, areaAttr(v, "CMDLINE", true),
                "* * * Input Zone * * *"))
        } else {
            f := field(fid(fkCmd), p.cmdrow, p.ccol, p.C-p.ccol+1, false, areaAttr(v, "CMDLINE", false), v.cmdtext)
            f.scroll = true
            f.ind = x
            f.indT = a
            if v.cursor != nil && v.cursor.kind == "FIELD" && v.cursor.id.kind == fkCmd && v.cursor.off > f.len {
                f.hs = v.cursor.off - f.len
            }
            p.fl = append(p.fl, f)
        }
    }

}

// statusFields makes the status row's fields: IEDIT and the number of
// files (with the git branch), the cursor's place, and the macro running.
func (p *layoutState) statusFields() {
    v := p.v
    if p.status == "draw" && !p.inM(p.R) {
        stat := "I E D I T  1 File"
        if ring != nil {
            p := "I E D I T  "
            if v.inputmode != "" {
                p = "Input-mode "
            }
            stat = p + itoa(len(ring))
            if len(ring) == 1 {
                stat += " File"
            } else {
                stat += " Files"
            }
        }
        // (with SET IGIT ON, the branch before it, if there is room
        // for it beside the cursor's position)
        var statCS *Codec
        if b := gitBranchShown(v); b != "" {
            bt, bcs := uiText(v, b)
            if p.C-len(stat)-len(bt)-3 >= CURPOS_WIDTH {
                stat = bt + "  " + stat
                statCS = bcs
            }
        }
        sf := field(fid(fkStat), p.R, p.C-len(stat), len(stat), true, areaAttr(v, "STATAREA", true), stat)
        sf.cs = statCS
        p.fl = append(p.fl, sf)
        left := 1
        if p.C-len(stat)-1 >= CURPOS_WIDTH {
            // (SHOWCLASS ON: room for the class too, as there is room)
            w := CURPOS_WIDTH
            if showClass {
                w = imax(w, imin(CURPOS_WIDTH+14, p.C-len(stat)-1))
            }
            p.fl = append(p.fl, field(fid(fkCurpos), p.R, 1, w, true, areaAttr(v, "STATAREA", true), ""))
            left = w + 1
        }
        // (a macro running: its name, and those it was run from, after
        // the cursor's place -- the innermost end kept if it is long)
        if len(macroNames) > 0 {
            w := p.C - len(stat) - left - 1
            names := macroNames
            t := "Macro " + strings.Join(names, " > ")
            for len(t) > w && len(names) > 1 {
                names = names[1:]
                t = "Macro ... > " + strings.Join(names, " > ")
            }
            if len(t) > w && w > 3 {
                t = "..." + t[len(t)-(w-3):]
            }
            if len(t) <= w {
                // (the names are UTF-8: shown through the UI's codec)
                ut, ucs := uiText(v, t)
                mf := field(fid(fkMacro), p.R, left, len(ut), true, areaAttr(v, "STATAREA", true), ut)
                mf.cs = ucs
                p.fl = append(p.fl, mf)
            }
        }
    }

}

// placeCursor is where the cursor goes: the command line, input mode's
// row, or where v.cursor says.
func (p *layoutState) placeCursor() (int, int) {
    v := p.v
    crsR, crsC := p.crow, p.dcol
    // (with no command line, the cursor goes to the current line's text
    // -- or, at Top or End of File, the nearest that takes typing)
    scr.placeTypable = p.cmdrow == 0 && v.cursor == nil && v.inputmode == "" &&
        (v.cur == tofl(v) || v.cur == eofl(v))
    if p.cmdrow != 0 {
        crsR, crsC = p.cmdrow, p.ccol
    }
    if v.inputmode != "" {
        for _, a := range p.fl {
            if a.id.kind == fkInput {
                k := 0
                // (the current line's indent: none at Top of File)
                if scr.autoindent != nil && v.cur >= 1 && v.cur <= v.nl() {
                    if m := many(cs(" \t\xFF"), v.lt(v.cur), 1); m > 0 {
                        k = m - 1
                    }
                }
                crsR, crsC = a.row, a.col+imin(k, imax(0, a.len-1))
                break
            }
        }
    }
    if v.cursor != nil {
        if v.cursor.kind == "SCR" {
            crsR, crsC = v.cursor.row, v.cursor.col
        } else if v.cursor.kind == "ABS" {
            crsR, crsC = v.cursor.row-p.top+1, v.cursor.col-p.lcol+1
        } else if v.cursor.kind == "FIELD" {
            found := false
            for _, a := range p.fl {
                if sameID(a.id, v.cursor.id) {
                    found = true
                    // (on the piece of a wrapped line it falls in; not
                    // left of the field when scrolled past)
                    o := v.cursor.off - a.hs
                    x := a
                    for o > x.len && x.cont != nil {
                        o -= x.len
                        x = x.cont
                    }
                    if o >= 1 && o <= x.len {
                        crsR, crsC = x.row, x.col+o-1
                    } else {
                        crsR, crsC = x.row, x.col
                    }
                    break
                }
            }
            if !found && v.cursor.near {
                crsR, crsC = nearRow(p.fl, v.cursor, p.lcol, crsR, crsC)
            }
        }
    }
    return crsR, crsC
}

// finish moves the fields to where the logical screen is on the
// terminal, and gives the IGIT BLAME line every line's blame.
func (p *layoutState) finish() {
    v := p.v
    if p.top > 1 || p.lcol > 1 {
        for _, a := range p.fl {
            a.row += p.top - 1
            a.col += p.lcol - 1
        }
        scr.faTop += p.top - 1
        scr.faBot += p.top - 1
        scr.currow += p.top - 1
        for i := range scr.tabcols {
            scr.tabcols[i] += p.lcol - 1
        }
    }
    if p.cmdrow != 0 {
        scr.cmdrow = p.cmdrow + p.top - 1
    } else {
        scr.cmdrow = 0
    }
    v.shown = p.lastdata
    // (IGIT BLAME: every line shown's, for the cursor to bring up -- in a
    // codec of their own, as the row shows them)
    if p.blameField != nil {
        c := newCodec("UTF8")
        p.blameField.blames = map[int]string{}
        for _, f := range p.fl {
            if (f.id.kind == fkData || f.id.kind == fkPrefix) && f.id.l >= 1 {
                if _, done := p.blameField.blames[f.id.l]; !done {
                    t, _ := gitBlameLine(v, f.id.l)
                    p.blameField.blames[f.id.l] = decodeOr(c, t)
                }
            }
        }
        p.blameField.blameDef = decodeOr(c, p.btext)
        p.blameField.text = left(p.blameField.blameDef, p.blameField.len)
        p.blameField.cs = c
    }
}

// powerLayout is the screen for power typing (POWERINP).
func powerLayout(v *View, top, lcol, R, C int) ([]*Field, int, int) {
    var fl []*Field
    info := "Alt=" + itoa(v.fd.alt)
    nm, idcs := idName(v)
    text := " " + nm + "  * * * P o w e r   T y p i n g * * *"
    if len(v.msgs) > 0 {
        text = left(v.msgs[len(v.msgs)-1], C)
        idcs = nil
    } else {
        text = left(text, imax(0, C-len(info)-2)) + " " + info
    }
    idf := field(fid(fkID), 1, 1, C, true, areaAttr(v, "IDLINE", true), left(text, C))
    idf.cs = idcs
    fl = append(fl, idf)
    ar := "CURLINE"
    if v.cur == tofl(v) {
        ar = "TOFEOF"
    }
    t := ""
    if v.cur == tofl(v) {
        t = tofText(v)
    } else {
        lt := v.lt(v.cur)
        if x, ok := subnOK(lt, 1, C); ok {
            t = x
        } else {
            t = lt
        }
    }
    fl = append(fl, field(fid(fkPowerline), 2, 1, C, true, areaAttr(v, ar, true), t))
    k := 0
    var prev *Field
    for r := 3; r <= R; r++ {
        k++
        f := field(fidL(fkPower, k), r, 1, C, false, areaAttr(v, "FILEAREA", false), "")
        if prev != nil {
            prev.cont = f
        }
        prev = f
        fl = append(fl, f)
    }
    if prev != nil {
        prev.stop = true
    }
    scr.faTop = 3
    scr.faBot = R
    scr.currow = 2
    scr.canleft = false
    scr.textwrap = true
    scr.codec = v.codec
    scr.nondisp = nondispChar
    scr.tabcols = nil
    scr.autoindent = nil
    scr.cmdrow = 0
    v.scrrows = R
    v.shown = map[int]*Field{}
    for _, f := range fl {
        f.row += top - 1
        f.col += lcol - 1
    }
    scr.faTop += top - 1
    scr.faBot += top - 1
    scr.currow += top - 1
    return fl, top + 2, lcol
}

// sameID: do field ids a and b name the same field?  A DATA id may carry
// the first column a row shows (with TEXTWRAP); if only one has it, the
// line's first row matches.  (As in Icon, ids of one element never
// match: their second element is not there to compare.)
func sameID(a, b FieldID) bool {
    if a.kind != b.kind {
        return false
    }
    // (ids of one element, CMD: the same kind is the same field; in the
    // Icon such an id never matched, so CURSOR CMDLINE n went to column 1)
    if a.has < 2 || b.has < 2 {
        return a.has < 2 && b.has < 2
    }
    if a.l != b.l || a.sub != b.sub && (a.kind == fkReserved) {
        return false
    }
    if a.has < 3 || b.has < 3 {
        return true
    }
    return a.col == b.col && a.sub == b.sub
}

// displayItems is what is displayed after (dir 1) or before (dir -1) line
// l, in order.
func displayItems(v *View, l, dir int) []rowItem {
    var r []rowItem
    last := eofl(v)
    l += dir
    for tofl(v) <= l && l <= last {
        if inDisplay(v, l) {
            r = append(r, rowItem{"L", l, 0})
            l += dir
        } else {
            k := l
            for tofl(v) < l && l < last && !inDisplay(v, l) {
                l += dir
            }
            first := imin(k, l-dir)
            if v.shadow {
                n := l - k
                if n < 0 {
                    n = -n
                }
                r = append(r, rowItem{"S", first, n})
            }
        }
    }
    return r
}

// shadowText is "------ n line(s) not displayed ------" filling width w.
func shadowText(n, w int) string {
    s := " " + itoa(n) + " line(s) not displayed "
    return left(repl("-", (w-len(s))/2)+s+repl("-", w), w)
}

// nearRow: where a wheel's cursor goes when its line has scrolled off:
// the top file row if the line is above what is shown, else the bottom
// one, in the same kind of field (text or prefix area), at the column it
// was in as near as the field allows.
func nearRow(fl []*Field, c *Cursor, lcol, r0, c0 int) (int, int) {
    var top, bot *Field
    for _, a := range fl {
        if a.id.kind != c.id.kind {
            continue
        }
        if top == nil || a.row < top.row {
            top = a
        }
        if bot == nil || a.row > bot.row {
            bot = a
        }
    }
    if top == nil {
        return r0, c0
    }
    f := bot
    if c.id.l < top.id.l {
        f = top
    }
    col := c.col - lcol + 1
    return f.row, imax(f.col, imin(col, f.col+imax(0, f.len-1)))
}

// lineRows is how many rows line l takes.
func lineRows(v *View, l, dlen, vstart int) int {
    if !v.textwrap || v.verifyAreas != nil || l == tofl(v) || l == eofl(v) {
        return 1
    }
    if dlen <= 0 {
        return 1
    }
    if v.verifyR != 0 {
        limit := v.verifyR
        if v.trunc != 0 && v.trunc < limit {
            limit = v.trunc
        }
        return imax(1, (limit-vstart+dlen)/dlen)
    }
    rows := imax(0, len(v.lt(l))-vstart+1)/dlen + 1
    if v.trunc != 0 {
        maxRows := imax(1, (v.trunc-vstart+dlen)/dlen)
        rows = imin(rows, maxRows)
    }
    return rows
}

// areaFields is the VERIFY areas of line l, on screen row r.
func areaFields(v *View, l, r, dcol, dlen, hs int, attr string) []*Field {
    var fs []*Field
    x := dcol
    for _, a := range v.verifyAreas {
        col := a.first + hs
        n := dlen
        if a.last != 0 {
            n = a.last - a.first + 1
        }
        w := n
        if a.hex {
            w = 2 * n
        }
        if w > dcol+dlen-x {
            w = dcol + dlen - x
            if a.hex {
                w -= w % 2
                n = w / 2
            } else {
                n = w
            }
        }
        if n <= 0 {
            break
        }
        if col < 1 {
            p := 1 - col
            pw := p
            if a.hex {
                pw = 2 * p
            }
            if p >= n {
                x += w + 1
                continue
            }
            x += pw
            w -= pw
            n -= p
            col = 1
        }
        lt := v.lt(l)
        text := ""
        if t, ok := subnOK(lt, col, n); ok {
            text = t
        } else {
            text = from(lt, col)
        }
        var f *Field
        if a.hex {
            f = field(fidLC(fkHex, l, col), r, x, w, false, attr, left(hexText(v, text), w))
            f.fixed = true
            f.stop = true
        } else {
            f = field(fidLC(fkData, l, col), r, x, w, false, attr, text)
            f.runs = synFieldRuns(v, l, col, n, lineArea(v, l))
            f.runs = append(f.runs, outRuns(v, l, col, n)...)
            f.runs = append(f.runs, lspOccRuns(v, l, col, n)...)
            f.runs = append(f.runs, matchRuns(v, l, col, n)...)
            f.runs = append(f.runs, lspRuns(v, l, col, n)...)
            f.runs = append(f.runs, spellRuns(v, l, col, n)...)
            f.runs = append(f.runs, tabRuns(v, f)...)
            f.runs = append(f.runs, blockRuns(v, l, col, n)...)
        }
        fs = append(fs, f)
        x += w + 1
    }
    return fs
}

// tabRuns: SET TABDISPLAY ON: color runs for the tabs in field f.
func tabRuns(v *View, f *Field) []Run {
    var runs []Run
    if !v.tabdisplay {
        return runs
    }
    t := cs("\t")
    if v.fd.tabsin != 0 {
        t = cs("\t\xFF")
    }
    f.tabs = &t
    a := areaAttr(v, "TABMARK", false)
    p := 1
    for {
        p = upto(t, f.text, p)
        if p == 0 {
            break
        }
        q := many(t, f.text, p)
        runs = append(runs, Run{p, q - p, a})
        p = q
    }
    return runs
}

// areasScale is the scale line for VERIFY areas.
func areasScale(v *View, dlen, hs int) string {
    s := ""
    for _, a := range v.verifyAreas {
        n := dlen
        if a.last != 0 {
            n = a.last - a.first + 1
        }
        w := n
        if a.hex {
            w = 2 * n
        }
        if s != "" {
            s += " "
        }
        if a.hex {
            s += repl(" ", w)
        } else {
            s += scaleText(v, n, a.first+hs)
        }
        if len(s) >= dlen {
            break
        }
    }
    return left(s, dlen)
}

// showOverflow: if view v has more messages than its message lines
// hold, show them all in a box over the screen until Esc.
func showOverflow(v *View) bool {
    if !v.msgmode || len(v.msgs) == 0 || (!v.msgoff && len(v.msgs) <= v.msgline) {
        return false
    }
    scrPaint()
    scrOverlay(v.msgs, v.codec)
    v.msgs = nil
    return true
}

func tofText(v *View) string {
    if !v.tofeof {
        return ""
    }
    if v.rangeLo != 0 {
        return "* * * Top of Range (Line=" + itoa(v.rangeLo) + ") * * *"
    }
    return TOF_TEXT
}

func eofText(v *View) string {
    if !v.tofeof {
        return ""
    }
    if v.rangeLo != 0 {
        return "* * * End of Range (Line=" + itoa(v.rangeHi) + ") * * *"
    }
    return EOF_TEXT
}

// idName encodes v.fname using a dedicated UI codec so displaying non-ASCII
// filenames never consumes slots from v.codec.
func idName(v *View) (string, *Codec) {
    if v.idCodec == nil || v.idFname != v.fname {
        v.idCodec = newCodec("UTF8")
        v.idFname = v.fname
    }
    return decodeOr(v.idCodec, v.fname), v.idCodec
}

// uiText encodes UTF-8 UI text s using a dedicated UI codec without
// consuming slots from v.codec.
func uiText(v *View, s string) (string, *Codec) {
    if v.uiCodec == nil {
        v.uiCodec = newCodec("UTF8")
    }
    if r, ok := decodeLine(v.uiCodec, s); ok {
        return r, v.uiCodec
    }
    v.uiCodec = newCodec("UTF8")
    return decodeOr(v.uiCodec, s), v.uiCodec
}

// idline is view v's ID line, C columns wide: the file's name, then its
// size, line, column and changes (and R/O), the name shortened to fit; the
// codec the name is shown in.
func idline(v *View, C int) (string, *Codec) {
    info := "Size=" + itoa(v.nl()) + " Line=" + itoa(v.cur) + " Col=" + itoa(v.colptr) +
        " Alt=" + itoa(v.fd.alt)
    if v.fd.readonly {
        info += " R/O"
    }
    name, cs := idName(v)
    width := C - len(info) - 3
    if len(name) > width {
        if width > 3 {
            name = "..." + name[len(name)-(width-3):]
        } else {
            name = ""
        }
    }
    return " " + name + "  " + info, cs
}

// pendingOn is the pending prefix command on line idx, if there is one.
func pendingOn(v *View, idx int) (string, bool) {
    for _, k := range sortedPendKeys(v) {
        p := v.pending[k]
        if m, ok := v.marks[k]; ok && m == idx && !p.shadow {
            s := ""
            if p.kind == "ERROR" {
                s = "?"
            }
            return s + p.text, true
        }
    }
    return "", false
}

func sortedPendKeys(v *View) []string {
    var k []string
    for x := range v.pending {
        k = append(k, x)
    }
    sort.Strings(k)
    return k
}

// pendingAny: are prefix commands pending?
func pendingAny(v *View) bool {
    for _, p := range v.pending {
        if p.kind != "ERROR" {
            return true
        }
    }
    return false
}

// prefixWidth is the width of view v's prefix area.
func prefixWidth(v *View) int {
    if v.number {
        return imax(PREFIX_WIDTH, len(itoa(eofl(v))))
    }
    return PREFIX_WIDTH
}

// prefixText is the prefix area text of line idx, w wide.
func prefixText(v *View, idx, w int) string {
    if w == 0 {
        w = PREFIX_WIDTH
    }
    if v.number {
        return rightP(itoa(idx), w, "0")
    }
    return repl("=", w)
}

// scaleText is the scale line, ln columns of it ("" if ln is not
// positive: a screen too narrow for it).
func scaleText(v *View, ln, vstart int) string {
    if ln <= 0 {
        return ""
    }
    b := make([]byte, 0, ln)
    for i := 0; i <= ln-1; i++ {
        c := vstart + i
        var x byte
        switch {
        case c == v.colptr:
            x = '|'
        case c == v.zoneL:
            x = '<'
        case v.zoneR != 0 && c == v.zoneR:
            x = '>'
        case c < 1:
            x = '.'
        case c%10 == 0:
            x = byte('0' + (c/10)%10)
        case c%5 == 0:
            x = '+'
        default:
            x = '.'
        }
        b = append(b, x)
    }
    return string(b)
}

// tablineText is the tab line: a T in each tab column.
func tablineText(v *View, ln, vstart int) string {
    s := []byte(repl(" ", ln))
    for _, t := range v.tabs {
        t = t - vstart + 1
        if 1 <= t && t <= ln {
            s[t-1] = 'T'
        }
    }
    return string(s)
}

// specRow converts a screen position spec -- M, M+n, M-n, n, -n -- to a
// row.
func specRow(spec string, R int) (int, bool) {
    spec = upper(spec)
    if strings.HasPrefix(spec, "M") {
        n := 0
        if len(spec) > 1 {
            x, ok := number(spec[1:])
            if !ok {
                return 0, false
            }
            n = x
        }
        return (R+1)/2 + n, true
    }
    n, ok := number(spec)
    if !ok {
        return 0, false
    }
    if n < 0 {
        return R + 1 + n, true
    }
    return n, true
}

// curposShow shows where the cursor is in the file at the left of the
// status row.
func curposShow() {
    s := curposText()
    // (^: insert mode is on -- a blank after the place, the place given
    // room enough that the ^ does not move as it changes)
    if scr.insert { // (on the command line too, with no place before it)
        s = left(s, imax(len(s), 10)) + " ^"
    }
    // (SET SHOWCLASS ON: the syntax class at the cursor -- live.go)
    if showClass {
        if i := scrCurfield(); i > 0 {
            if f := scr.fields[i-1]; f.id.kind == fkData && f.id.has >= 3 {
                if c := classAt(f, f.id.col+scr.ccol-f.col); c != "" {
                    s = left(s, imax(len(s), 12)) + " " + c
                }
            }
        }
    }
    for _, f := range scr.fields {
        if f.id.kind == fkCurpos {
            f.text = left(s, f.len)
        }
    }
}

// curposText is the status row's text for where the cursor is.
func curposText() string {
    i := scrCurfield()
    if i == 0 {
        return ""
    }
    f := scr.fields[i-1]
    o := scr.ccol - f.col
    switch f.id.kind {
    case fkData:
        if f.id.has >= 3 {
            return itoa(f.id.l) + "," + itoa(f.id.col+o)
        }
        return itoa(f.id.l)
    case fkHex:
        return itoa(f.id.l) + "," + itoa(f.id.col+o/2)
    case fkPrefix:
        return itoa(f.id.l)
    }
    return ""
}

// curposIdle: when typing pauses, bring the cursor position up to date.
func curposIdle() {
    curposShow()
    scrPaint()
}

// reservedFields is reserved line a (SET RESERVED, at row r, C columns
// wide) as fields: one, or with control characters (SET CTLCHAR) one for
// each part -- the escape character and a control character starting a
// part shown, protected or not, as that one says.  An unprotected part
// can be typed in; READ ALL gives what was (RES).
func reservedFields(v *View, sk string, r, C int, a Reserved) []*Field {
    base := colorAttr(a.c, true)
    id := FieldID{kind: fkReserved, sub: sk, has: 2}
    if v.ctlEsc == "" || len(v.ctl) == 0 {
        return []*Field{field(id, r, 1, C, true, base, a.text)}
    }
    type part struct {
        text string
        prot bool
        attr string
    }
    parts := []part{{"", true, base}}
    esc := v.ctlEsc[0]
    t := a.text
    for i := 0; i < len(t); i++ {
        if t[i] == esc && i+1 < len(t) {
            if d := v.ctl[t[i+1]]; d != nil {
                at := colorAttr(d.c, d.prot)
                if d.invisible {
                    at += ";8" // (concealed)
                }
                parts = append(parts, part{"", d.prot, at})
                i++
                continue
            }
        }
        parts[len(parts)-1].text += t[i : i+1]
    }
    var fl []*Field
    col := 1
    for k, p := range parts {
        if col > C {
            break
        }
        n := len(p.text)
        if k == len(parts)-1 {
            n = C - col + 1 // (the last to the end of the row)
        }
        if n <= 0 {
            continue
        }
        n = imin(n, C-col+1)
        fid := FieldID{kind: fkReserved, sub: sk, col: col, has: 3}
        f := field(fid, r, col, n, p.prot, p.attr, left(p.text, n))
        fl = append(fl, f)
        col += n
    }
    return fl
}
