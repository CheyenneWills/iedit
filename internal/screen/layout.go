// Build the screen as a list of 3270-style fields.
//
//	row 1          ID line (file name, Size, Line, Col, Alt)
//	rows 2..       message lines
//	..R-2          file area: prefix area, a gap, then the data
//	row R-1        "====>" and the command line
//	row R          status area ("I E D I T  1 File")
//
// Author: Cheyenne Wills (AI assisted by Claude)

package screen

import (
    "sort"
    "strings"

    "iedit/internal/editor"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

const (
    TOF_TEXT     = "* * * Top of File * * *"
    EOF_TEXT     = "* * * End of File * * *"
    PREFIX_WIDTH = 5
    CURPOS_WIDTH = 18
)

// rowItem is what a file area row shows.
type rowItem struct {
    Kind string // "L" line, "S" shadow, "I" input row
    L    int    // L: line; S: first; I: row number
    K    int    // L: row of the line; S: count
}

// Layout returns the fields for view v shown in a screen at row top,
// column lcol, of rows by cols (0: the whole terminal), and the cursor
// row and column; the status area only if status is "draw".
func Layout(v *editor.View, top, lcol, rows, cols int, status string) ([]*editor.Field, int, int) {
    if top == 0 {
        top = 1
    }
    if lcol == 0 {
        lcol = 1
    }
    R := rows
    if R == 0 {
        R = editor.Scr.Rows
    }
    C := cols
    if C == 0 {
        C = editor.Scr.Cols
    }
    if rows == 0 {
        status = "draw"
    }
    if v.Inputmode == "POWER" {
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
    p.Finish()
    crsR += top - 1
    crsC += lcol - 1
    return p.fl, crsR, crsC
}

// layoutState is what layout works out about a logical screen as it makes
// its fields: its size and place, the rows (file area, command line,
// messages, scale, tab line), the columns (prefix area, gap, gutter,
// text), which line goes on each row, and the fields made so far.
type layoutState struct {
    v                                *editor.View
    top, lcol, R, C                  int
    status                           string
    fl                               []*editor.Field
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
    lastdata                         map[int]*editor.Field
    firstrow                         map[int]int
    blameField                       *editor.Field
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
    v.Scrrows = p.R

    p.faTop = 2
    p.cmdrow = 0

    switch v.Cmdline {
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
    if r, ok := SpecRow(v.Msgpos, p.R); ok && r >= 1 && r <= p.R {
        mrow = r
    }
    // the message lines' rows: from MSGLINE's, as many as it says.  Only
    // the first is kept blank (XEDIT's behavior, checked on a real one),
    // and not if the command line is on it: a message is written over the
    // command line until the next key.  The others are written over what
    // is there only while there are that many messages.
    var mlist []int
    if !v.Msgoff {
        for r := mrow; len(mlist) < v.Msgline && r <= p.R; r++ {
            mlist = append(mlist, r)
        }
        if len(mlist) > 0 && mlist[0] != p.cmdrow {
            p.kept = mlist[:1]
        }
    }

    if v.Msgmode && !v.Msgoff && len(v.Msgs) <= v.Msgline {
        for i := 0; i < len(v.Msgs) && i < len(mlist); i++ {
            p.mrows = append(p.mrows, mlist[i])
        }
    }
    // IGIT BLAME ON: who last changed the current line, on the message line
    // while there is no message (git.go) -- with OVERLAY over the file, as
    // a message is
    // (the row is kept while BLAME is on, even with nothing to show for
    // the current line: the cursor's line's blame goes there too)
    p.brow, p.btext = 0, ""
    if len(p.mrows) == 0 && len(p.kept) > 0 && GitBlameOn(v) {
        p.brow = p.kept[0]
        p.btext, _ = GitBlameText(v)
    }
    if v.Msgoverlay {
        p.kept = nil
        if p.brow > 0 {
            p.mrows = append(p.mrows, p.brow)
        }
    }

    if !p.inM(1) {
        idt, idcs := Idline(v, p.C)
        f := editor.NewField(editor.Fid(editor.FkID), 1, 1, p.C, true, editor.AreaAttr(v, "IDLINE", true), idt)
        f.Cs = idcs
        p.fl = append(p.fl, f)
    }
    p.crow = (p.faTop + p.faBot) / 2
    if x, ok := SpecRow(v.Curline, p.R); ok && x >= p.faTop && x <= p.faBot {
        p.crow = x
    }
    p.srow = 0
    if v.Scale != "" {
        if x, ok := SpecRow(v.Scale, p.R); ok && x >= p.faTop && x <= p.faBot && x != p.crow {
            p.srow = x
        }
    }
    p.trow = 0
    if v.Tabline != "" {
        if x, ok := SpecRow(v.Tabline, p.R); ok && x >= p.faTop && x <= p.faBot && x != p.crow && x != p.srow {
            p.trow = x
        }
    }

}

// planColumns works out the columns: the prefix area's, the gap's, the
// gutter's (git's markers and folding) and the text's, with VERIFY and
// the horizontal shift.
func (p *layoutState) planColumns() {
    v := p.v
    p.pw = PrefixWidth(v)
    p.lw, p.rw = 0, 0
    p.pcol, p.gapcol = 0, 0
    px := v.Prefix
    if v.Inputmode != "" {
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
    p.gs = syntax.GutterSide(v)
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
    if p.gs != "" && v.Fd.Lsp != nil {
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
    if v.VerifyAreas == nil && v.VerifyR != 0 {
        p.dlen = utils.Imin(p.dlen, v.VerifyR-v.VerifyL+1)
    }
    // (a screen too narrow for the prefix area, the gutter and the rest
    // still has a column of the file)
    p.dlen = utils.Imax(p.dlen, 1)
    v.DataLen = p.dlen
    p.hs = v.Hshift
    if v.Textwrap {
        p.hs = 0
    }
    p.vstart = v.VerifyL + p.hs
    p.vend = 0
    p.hasVend = false
    if v.VerifyR != 0 {
        p.vend = v.VerifyR + p.hs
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
    for a := range v.Reserved {
        if x, ok := SpecRow(a, p.R); ok && x >= p.faTop && x <= p.faBot {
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
    v.Farows = p.faBot - p.faTop + 1 - k
    v.Facols = p.dlen

    if p.srow != 0 {
        k = LineRows(v, v.Cur, p.dlen, p.vstart)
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
    items := []rowItem{{"L", v.Cur, 0}}
    if v.Inputmode == "" {
        items = append(items, DisplayItems(v, v.Cur, 1)...)
    }
outF:
    for _, a := range items {
        if a.Kind == "S" {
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
        n := LineRows(v, a.L, p.dlen, p.vstart)
        for kk := 0; kk <= n-1; kk++ {
            for p.skip[r] != "" {
                r++
            }
            if r > p.faBot {
                break outF
            }
            p.rowline[r] = rowItem{"L", a.L, kk}
            r++
        }
    }
    if v.Inputmode != "" {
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
    for _, a := range DisplayItems(v, v.Cur, -1) {
        if a.Kind == "S" {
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
        n := LineRows(v, a.L, p.dlen, p.vstart)
        for kk := n - 1; kk >= 0; kk-- {
            for p.skip[r] != "" {
                r--
            }
            if r < p.faTop {
                break outB
            }
            p.rowline[r] = rowItem{"L", a.L, kk}
            r--
        }
    }

}

// screenGlobals tells the screen (screen.go) where the file area, the
// current line and the tab columns are.
func (p *layoutState) screenGlobals() {
    v := p.v
    editor.Scr.FaTop = p.faTop
    for p.skip[editor.Scr.FaTop] == "MSG" && editor.Scr.FaTop < p.faBot {
        editor.Scr.FaTop++
    }
    editor.Scr.FaBot = p.faBot
    for p.skip[editor.Scr.FaBot] == "MSG" && editor.Scr.FaBot > p.faTop {
        editor.Scr.FaBot--
    }
    editor.Scr.Currow = p.crow
    editor.Scr.Canleft = p.hs > 0
    editor.Scr.Textwrap = v.Textwrap
    editor.Scr.Codec = v.Codec
    editor.Scr.Nondisp = editor.NondispChar

    editor.Scr.Tabcols = nil
    for _, a := range v.Tabs {
        if a-p.vstart >= 0 && a-p.vstart < p.dlen {
            editor.Scr.Tabcols = append(editor.Scr.Tabcols, p.dcol+a-p.vstart)
        }
    }
}

// messageFields makes the message lines' fields and the IGIT BLAME line's.
func (p *layoutState) messageFields() {
    v := p.v
    for k := 1; k <= len(v.Msgs) && k <= len(p.mrows) && p.mrows[k-1] != p.brow; k++ {
        f := editor.NewField(editor.Fid(editor.FkMsg), p.mrows[k-1], 1, p.C, true, editor.AreaAttr(v, "MSGLINE", true), v.Msgs[k-1])
        // (over the command line, until the next key: screen.go)
        f.Cover = p.mrows[k-1] == p.cmdrow
        p.fl = append(p.fl, f)
    }
    // (the blame line, if any: above)

    if p.brow > 0 {
        bt, bcs := uiText(v, p.btext)
        bf := editor.NewField(editor.Fid(editor.FkBlame), p.brow, 1, p.C, true, editor.AreaAttr(v, "GITBLAME", true), utils.Left(bt, p.C))
        bf.Cs = bcs
        p.blameField = bf
        p.fl = append(p.fl, bf)
    }

}

// fileAreaFields makes the fields of the file area, row by row: the tab
// line and scale, reserved lines, input mode's rows, shadow lines, and
// each line's prefix area and text.
func (p *layoutState) fileAreaFields() {
    v := p.v
    p.lastdata = map[int]*editor.Field{}
    p.firstrow = map[int]int{}
    for r := p.faTop; r <= p.faBot; r++ {
        if p.inM(r) {
            continue
        }
        if p.trow != 0 && r == p.trow {
            p.fl = append(p.fl, editor.NewField(editor.Fid(editor.FkTabline), r, p.dcol, p.dlen, true, editor.AreaAttr(v, "TABLINE", true),
                TablineText(v, p.dlen, p.vstart)))
            continue
        }
        if p.srow != 0 && r == p.srow {
            t := ""
            if v.VerifyAreas != nil {
                t = areasScale(v, p.dlen, p.hs)
            } else {
                t = ScaleText(v, p.dlen, p.vstart)
            }
            p.fl = append(p.fl, editor.NewField(editor.Fid(editor.FkScale), r, p.dcol, p.dlen, true, editor.AreaAttr(v, "SCALE", true), t))
            continue
        }
        if sk := p.skip[r]; sk != "" {
            if a, ok := v.Reserved[sk]; ok {
                p.fl = append(p.fl, reservedFields(v, sk, r, p.C, a)...)
                continue
            }
        }
        idx, ok := p.rowline[r]
        if !ok {
            continue
        }
        if idx.Kind == "I" {
            col := utils.Imax(1, p.vstart)
            fcol := p.dcol + col - p.vstart
            ln := p.dlen - (col - p.vstart)
            if p.hasVend {
                ln = utils.Imin(ln, p.vend-col+1)
            }
            if v.Trunc != 0 {
                ln = utils.Imin(ln, v.Trunc-col+1)
            }
            t := ""
            if x, ok := utils.SubnOK(v.Mask, col, ln); ok {
                t = x
            } else {
                t = utils.From(v.Mask, col)
            }
            f := editor.NewField(editor.FidLC(editor.FkInput, idx.L, col), r, fcol, utils.Imax(0, ln), ln <= 0, editor.AreaAttr(v, "FILEAREA", false), t)
            f.Stop = true
            p.fl = append(p.fl, f)
            continue
        }
        if idx.Kind == "S" {
            if p.pcol != 0 {
                id := editor.FieldID{Kind: editor.FkPrefix, L: idx.L, Sub: "SHADOW", Has: 3}
                p.fl = append(p.fl, editor.NewField(id, r, p.pcol, p.pw, false, editor.AreaAttr(v, "PREFIX", false), PrefixText(v, idx.L, p.pw)))
            }
            id := editor.FieldID{Kind: editor.FkShadow, L: idx.L, Count: idx.K, Col: idx.K, Has: 3}
            p.fl = append(p.fl, editor.NewField(id, r, p.dcol, p.dlen, true, editor.AreaAttr(v, "SHADOW", true), ShadowText(idx.K, p.dlen)))
            continue
        }
        k := idx.K
        l := idx.L
        if k == 0 {
            p.firstrow[r] = l
        }
        a := editor.AreaAttr(v, editor.LineArea(v, l), false)
        if p.pcol != 0 && k == 0 {
            p.prefixField(r, l)
            a = editor.AreaAttr(v, editor.LineArea(v, l), false)
        }
        if l == editor.Tofl(v) || l == editor.Eofl(v) {
            ar := "TOFEOF"
            if l == v.Cur {
                if editor.ColorsOf(v)["CTOFEOF"] != nil {
                    ar = "CTOFEOF"
                } else {
                    ar = "CURLINE"
                }
            }
            t := EofText(v)
            if l == editor.Tofl(v) {
                t = TofText(v)
            }
            // (the cursor may sit on it -- for SOS LINEADD, say -- though
            // nothing can be typed there)
            tf := editor.NewField(editor.FidL(editor.FkData, l), r, p.dcol, p.dlen, true, editor.AreaAttr(v, ar, true), t)
            tf.Rest = 'E'
            if l == editor.Tofl(v) {
                tf.Rest = 'T'
            }
            p.fl = append(p.fl, tf)
        } else if v.VerifyAreas != nil {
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
    if pend, ok := PendingOn(v, l); ok {
        p.fl = append(p.fl, editor.NewField(editor.FidL(editor.FkPrefix, l), r, p.pcol, p.pw, false, editor.AreaAttr(v, "PENDING", false), pend))
    } else {
        ar := "PREFIX"
        if l == v.Cur {
            if editor.ColorsOf(v)["CPREFIX"] != nil {
                ar = "CPREFIX"
            } else {
                ar = "CURLINE"
            }
        }
        p.fl = append(p.fl, editor.NewField(editor.FidL(editor.FkPrefix, l), r, p.pcol, p.pw, false, editor.AreaAttr(v, ar, false), PrefixText(v, l, p.pw)))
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
        ln = utils.Imin(p.dlen, p.vend-col+1)
    }
    fcol := p.dcol
    if col < 1 {
        fcol += 1 - col
        ln = utils.Imax(0, ln-(1-col))
        col = 1
    }
    stop := false
    if v.Trunc != 0 && v.Trunc-col+1 < ln {
        ln = utils.Imax(0, v.Trunc-col+1)
        stop = true
    }
    if ln <= 0 && k > 0 {
        if prev := p.lastdata[l]; prev != nil {
            prev.Stop = true
        }
        return
    }
    ro := ln <= 0
    ln = utils.Imax(0, ln)
    text := v.Lt(l)
    t := ""
    if x, ok := utils.SubnOK(text, col, ln); ok {
        t = x
    } else {
        t = utils.From(text, col)
    }
    f := editor.NewField(editor.FidLC(editor.FkData, l, col), r, fcol, ln, ro, a, t)
    f.Stop = stop
    if !stop {
        tl := utils.From(text, col+ln)
        f.Tail = &tl
        if v.Trunc != 0 {
            f.Tmax = v.Trunc - (col + ln - 1)
            f.TmaxSet = true
        }
    }
    f.Runs = syntax.FieldRuns(v, l, col, ln, editor.LineArea(v, l))
    f.Runs = append(f.Runs, outRuns(v, l, col, ln)...)
    f.Runs = append(f.Runs, LspOccRuns(v, l, col, ln)...)
    f.Runs = append(f.Runs, syntax.MatchRuns(v, l, col, ln)...)
    f.Runs = append(f.Runs, LspRuns(v, l, col, ln)...)
    f.Runs = append(f.Runs, SpellRuns(v, l, col, ln)...)
    f.Runs = append(f.Runs, tabRuns(v, f)...)
    f.Runs = append(f.Runs, BlockRuns(v, l, col, ln)...)
    p.fl = append(p.fl, f)
    // (a wrapped line's rows chained: the line's tail is the last row's)
    if prev := p.lastdata[l]; prev != nil {
        prev.Cont = f
        prev.Tail = nil
        prev.Tmax = 0
        prev.TmaxSet = false
    }
    p.lastdata[l] = f
}

// bandFields makes the fields of the band between the prefix area and
// the text: the gap, the gutter, and its git and fold markers.
func (p *layoutState) bandFields() {
    p.gapFill()
    p.gutterFill()
    p.bandMarks()
}

// gapFill fills the gap's column on each row with a prefix area, if SET
// COLOR GAP gives it a color.
func (p *layoutState) gapFill() {
    v := p.v
    if p.gapcol == 0 || editor.ColorsOf(v)["GAP"] == nil {
        return
    }
    a := editor.AreaAttr(v, "GAP", true)
    for _, f := range append([]*editor.Field(nil), p.fl...) {
        if f.Id.Kind == editor.FkPrefix {
            p.fl = append(p.fl, editor.NewField(editor.Fid(editor.FkGap), f.Row, p.gapcol, 1, true, a, " "))
        }
    }
}

// gutterFill: with SET GUTTER ON, its columns filled on every row, in
// its color, as the gap is -- when that color has a background.
func (p *layoutState) gutterFill() {
    v := p.v
    c := editor.ColorsOf(v)["GUTTER"]
    if p.gs == "" || c == nil || c.Bg == "" {
        return
    }
    a := editor.AreaAttr(v, "GUTTER", true)
    done := map[[2]int]bool{} // (each place once: a row has a prefix and text)
    for _, f := range append([]*editor.Field(nil), p.fl...) {
        if f.Id.Kind != editor.FkPrefix && !(f.Id.Kind == editor.FkData && f.Col == p.dcol) {
            continue
        }
        for _, col := range []int{p.diagcol, p.gitcol, p.foldcol} {
            // (the diagnostics' column is the gutter's only when it is
            // not the gap's)
            if col >= 1 && col <= p.C && !(col == p.diagcol && col == p.gapcol) && !done[[2]int{f.Row, col}] {
                done[[2]int{f.Row, col}] = true
                p.fl = append(p.fl, editor.NewField(editor.Fid(editor.FkGutter), f.Row, col, 1, true, a, " "))
            }
        }
    }
}

// bandMarkAttr is the attributes of a marker in color area: it keeps the
// band's background unless its color has one.
func (p *layoutState) bandMarkAttr(area string) string {
    v := p.v
    c := editor.ColorsOf(v)[area]
    if c == nil {
        return editor.AreaAttr(v, area, true)
    }
    bandArea := "GAP"
    if p.gs != "" {
        bandArea = "GUTTER"
    }
    if band := editor.ColorsOf(v)[bandArea]; c.Bg == "" && band != nil && band.Bg != "" {
        c = c.Copy()
        c.Bg = band.Bg
    }
    return editor.ColorAttr(c, true)
}

// bandMarks puts the markers in the band, on each row that starts a
// line: a language server's (E, W, I or H; in the gap, it takes the
// place of git's), git's, and a fold's.
func (p *layoutState) bandMarks() {
    v := p.v
    var rows []int
    for r := range p.firstrow {
        rows = append(rows, r)
    }
    sort.Ints(rows)
    mark := func(kind editor.FieldKind, r, col int, g, area string) {
        x := editor.NewField(editor.Fid(kind), r, col, 1, true, p.bandMarkAttr(area), " ")
        x.Glyph = g
        p.fl = append(p.fl, x)
    }
    diag := map[int]bool{}
    if p.diagcol != 0 {
        for _, r := range rows {
            if g, ar, ok := LspMark(v, p.firstrow[r]); ok {
                diag[r] = true
                mark(editor.FkDiagmark, r, p.diagcol, g, ar)
            }
        }
    }
    if p.gitcol != 0 && v.Git != "" {
        for _, r := range rows {
            if p.gitcol == p.diagcol && diag[r] {
                continue
            }
            if g, ar, ok := GitMarker(v, p.firstrow[r]); ok {
                mark(editor.FkGitmark, r, p.gitcol, g, ar)
            }
        }
    }
    if p.foldcol != 0 {
        for _, r := range rows {
            if g, ok := syntax.FoldMark(v, p.firstrow[r]); ok {
                mark(editor.FkFoldmark, r, p.foldcol, g, "GUTTER")
            }
        }
    }
}

// cmdlineFields makes the command line's fields (and notes AUTOINDENT's
// step for the screen).
func (p *layoutState) cmdlineFields() {
    v := p.v
    if v.Autoindent && p.vstart == 1 {
        st := syntax.IndentLevel(v, v.Cur)
        editor.Scr.Autoindent = &editor.AutoIndent{Openers: syntax.IndentOpeners(v), Step: st}
    } else {
        editor.Scr.Autoindent = nil
    }

    p.ccol = 7
    if p.gs == "LEFT" && p.pcol == 1 {
        p.ccol = p.dcol
    }
    if p.cmdrow != 0 {
        a := utils.Repl("=", p.ccol-3) + ">"
        if PendingAny(v) {
            a = "P " + utils.Repl("=", p.ccol-4) + ">"
        }
        x := editor.NewField(editor.Fid(editor.FkArrow), p.cmdrow, 1, len(a), true, editor.AreaAttr(v, "ARROW", true), a)
        p.fl = append(p.fl, x)
        if v.Inputmode != "" {
            p.fl = append(p.fl, editor.NewField(editor.Fid(editor.FkInputzone), p.cmdrow, p.ccol, p.C-p.ccol+1, true, editor.AreaAttr(v, "CMDLINE", true),
                "* * * Input Zone * * *"))
        } else {
            f := editor.NewField(editor.Fid(editor.FkCmd), p.cmdrow, p.ccol, p.C-p.ccol+1, false, editor.AreaAttr(v, "CMDLINE", false), v.Cmdtext)
            f.Scroll = true
            f.Ind = x
            f.IndT = a
            if v.Cursor != nil && v.Cursor.Kind == "FIELD" && v.Cursor.Id.Kind == editor.FkCmd && v.Cursor.Off > f.Len {
                f.Hs = v.Cursor.Off - f.Len
            }
            p.fl = append(p.fl, f)
        }
    }

}

// statusFields makes the status row's fields: IEDIT and the number of
// files (with the git branch), the cursor's place, and a chord's keys
// pressed so far or the macro running.
func (p *layoutState) statusFields() {
    v := p.v
    if p.status == "draw" && !p.inM(p.R) {
        stat := "I E D I T  1 File"
        if editor.Ring != nil {
            p := "I E D I T  "
            if v.Inputmode != "" {
                p = "Input-mode "
            }
            stat = p + utils.Itoa(len(editor.Ring))
            if len(editor.Ring) == 1 {
                stat += " File"
            } else {
                stat += " Files"
            }
        }
        // (with SET IGIT ON, the branch before it, if there is room
        // for it beside the cursor's position)
        var statCS *editor.Codec
        if b := GitBranchShown(v); b != "" {
            bt, bcs := uiText(v, b)
            if p.C-len(stat)-len(bt)-3 >= CURPOS_WIDTH {
                stat = bt + "  " + stat
                statCS = bcs
            }
        }
        sf := editor.NewField(editor.Fid(editor.FkStat), p.R, p.C-len(stat), len(stat), true, editor.AreaAttr(v, "STATAREA", true), stat)
        sf.Cs = statCS
        p.fl = append(p.fl, sf)
        left := 1
        if p.C-len(stat)-1 >= CURPOS_WIDTH {
            // (SHOWCLASS ON: room for the class too, as there is room)
            w := CURPOS_WIDTH
            if syntax.ShowClass {
                w = utils.Imax(w, utils.Imin(CURPOS_WIDTH+14, p.C-len(stat)-1))
            }
            p.fl = append(p.fl, editor.NewField(editor.Fid(editor.FkCurpos), p.R, 1, w, true, editor.AreaAttr(v, "STATAREA", true), ""))
            left = w + 1
        }
        // (a chord's first keys pressed: they wait for the next, shown
        // after the cursor's place)
        if editor.Scr.Chord != "" {
            t := "Chord " + KeyBare(editor.Scr.Chord) + "-  (the next key, or Esc)"
            if w := p.C - len(stat) - left - 1; len(t) > w {
                t = "Chord " + KeyBare(editor.Scr.Chord) + "-"
            }
            if len(t) <= p.C-len(stat)-left-1 {
                p.fl = append(p.fl, editor.NewField(editor.Fid(editor.FkMacro), p.R, left, len(t), true, editor.AreaAttr(v, "STATAREA", true), t))
            }
        } else if len(editor.MacroNames) > 0 {
            // (a macro running: its name, and those it was run from, after
            // the cursor's place -- the innermost end kept if it is long)
            w := p.C - len(stat) - left - 1
            names := editor.MacroNames
            t := "Macro " + strings.Join(names, " > ")
            for len(t) > w && len(names) > 1 {
                names = names[1:]
                t = "Macro ... > " + strings.Join(names, " > ")
            }
            if len(t) > w && w > 3 {
                // (cut at a character's start: the names are UTF-8)
                i := len(t) - (w - 3)
                for i < len(t) && t[i]&0xC0 == 0x80 {
                    i++
                }
                t = "..." + t[i:]
            }
            if len(t) <= w {
                // (the names are UTF-8: shown through the UI's codec)
                ut, ucs := uiText(v, t)
                mf := editor.NewField(editor.Fid(editor.FkMacro), p.R, left, len(ut), true, editor.AreaAttr(v, "STATAREA", true), ut)
                mf.Cs = ucs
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
    editor.Scr.PlaceTypable = p.cmdrow == 0 && v.Cursor == nil && v.Inputmode == "" &&
        (v.Cur == editor.Tofl(v) || v.Cur == editor.Eofl(v))
    if p.cmdrow != 0 {
        crsR, crsC = p.cmdrow, p.ccol
    }
    if v.Inputmode != "" {
        for _, a := range p.fl {
            if a.Id.Kind == editor.FkInput {
                k := 0
                // (the current line's indent: none at Top of File)
                if editor.Scr.Autoindent != nil && v.Cur >= 1 && v.Cur <= v.Nl() {
                    if m := utils.Many(utils.Cs(" \t\xFF"), v.Lt(v.Cur), 1); m > 0 {
                        k = m - 1
                    }
                }
                crsR, crsC = a.Row, a.Col+utils.Imin(k, utils.Imax(0, a.Len-1))
                break
            }
        }
    }
    if v.Cursor != nil {
        if v.Cursor.Kind == "SCR" {
            crsR, crsC = v.Cursor.Row, v.Cursor.Col
        } else if v.Cursor.Kind == "ABS" {
            crsR, crsC = v.Cursor.Row-p.top+1, v.Cursor.Col-p.lcol+1
        } else if v.Cursor.Kind == "FIELD" {
            found := false
            for _, a := range p.fl {
                if SameID(a.Id, v.Cursor.Id) {
                    found = true
                    // (on the piece of a wrapped line it falls in; not
                    // left of the field when scrolled past)
                    o := v.Cursor.Off - a.Hs
                    x := a
                    for o > x.Len && x.Cont != nil {
                        o -= x.Len
                        x = x.Cont
                    }
                    if o >= 1 && o <= x.Len {
                        crsR, crsC = x.Row, x.Col+o-1
                    } else {
                        crsR, crsC = x.Row, x.Col
                    }
                    break
                }
            }
            if !found && v.Cursor.Near {
                crsR, crsC = nearRow(p.fl, v.Cursor, p.lcol, crsR, crsC)
            }
        }
    }
    return crsR, crsC
}

// Finish moves the fields to where the logical screen is on the
// terminal, and gives the IGIT BLAME line every line's blame.
func (p *layoutState) Finish() {
    v := p.v
    if p.top > 1 || p.lcol > 1 {
        for _, a := range p.fl {
            a.Row += p.top - 1
            a.Col += p.lcol - 1
        }
        editor.Scr.FaTop += p.top - 1
        editor.Scr.FaBot += p.top - 1
        editor.Scr.Currow += p.top - 1
        for i := range editor.Scr.Tabcols {
            editor.Scr.Tabcols[i] += p.lcol - 1
        }
    }
    if p.cmdrow != 0 {
        editor.Scr.Cmdrow = p.cmdrow + p.top - 1
    } else {
        editor.Scr.Cmdrow = 0
    }
    v.Shown = p.lastdata
    // (IGIT BLAME: every line shown's, for the cursor to bring up -- in a
    // codec of their own, as the row shows them)
    if p.blameField != nil {
        c := editor.NewCodec("UTF8")
        p.blameField.Blames = map[int]string{}
        for _, f := range p.fl {
            if (f.Id.Kind == editor.FkData || f.Id.Kind == editor.FkPrefix) && f.Id.L >= 1 {
                if _, done := p.blameField.Blames[f.Id.L]; !done {
                    t, _ := GitBlameLine(v, f.Id.L)
                    p.blameField.Blames[f.Id.L] = editor.DecodeOr(c, t)
                }
            }
        }
        p.blameField.BlameDef = editor.DecodeOr(c, p.btext)
        p.blameField.Text = utils.Left(p.blameField.BlameDef, p.blameField.Len)
        p.blameField.Cs = c
    }
}

// powerLayout is the screen for power typing (POWERINP).
func powerLayout(v *editor.View, top, lcol, R, C int) ([]*editor.Field, int, int) {
    var fl []*editor.Field
    info := "Alt=" + utils.Itoa(v.Fd.Alt)
    nm, idcs := IdName(v)
    text := " " + nm + "  * * * P o w e r   T y p i n g * * *"
    if len(v.Msgs) > 0 {
        text = utils.Left(v.Msgs[len(v.Msgs)-1], C)
        idcs = nil
    } else {
        text = utils.Left(text, utils.Imax(0, C-len(info)-2)) + " " + info
    }
    idf := editor.NewField(editor.Fid(editor.FkID), 1, 1, C, true, editor.AreaAttr(v, "IDLINE", true), utils.Left(text, C))
    idf.Cs = idcs
    fl = append(fl, idf)
    ar := "CURLINE"
    if v.Cur == editor.Tofl(v) {
        ar = "TOFEOF"
    }
    t := ""
    if v.Cur == editor.Tofl(v) {
        t = TofText(v)
    } else {
        lt := v.Lt(v.Cur)
        if x, ok := utils.SubnOK(lt, 1, C); ok {
            t = x
        } else {
            t = lt
        }
    }
    fl = append(fl, editor.NewField(editor.Fid(editor.FkPowerline), 2, 1, C, true, editor.AreaAttr(v, ar, true), t))
    k := 0
    var prev *editor.Field
    for r := 3; r <= R; r++ {
        k++
        f := editor.NewField(editor.FidL(editor.FkPower, k), r, 1, C, false, editor.AreaAttr(v, "FILEAREA", false), "")
        if prev != nil {
            prev.Cont = f
        }
        prev = f
        fl = append(fl, f)
    }
    if prev != nil {
        prev.Stop = true
    }
    editor.Scr.FaTop = 3
    editor.Scr.FaBot = R
    editor.Scr.Currow = 2
    editor.Scr.Canleft = false
    editor.Scr.Textwrap = true
    editor.Scr.Codec = v.Codec
    editor.Scr.Nondisp = editor.NondispChar
    editor.Scr.Tabcols = nil
    editor.Scr.Autoindent = nil
    editor.Scr.Cmdrow = 0
    v.Scrrows = R
    v.Shown = map[int]*editor.Field{}
    for _, f := range fl {
        f.Row += top - 1
        f.Col += lcol - 1
    }
    editor.Scr.FaTop += top - 1
    editor.Scr.FaBot += top - 1
    editor.Scr.Currow += top - 1
    return fl, top + 2, lcol
}

// SameID: do field ids a and b name the same field?  A DATA id may carry
// the first column a row shows (with TEXTWRAP); if only one has it, the
// line's first row matches.  (As in Icon, ids of one element never
// match: their second element is not there to compare.)
func SameID(a, b editor.FieldID) bool {
    if a.Kind != b.Kind {
        return false
    }
    // (ids of one element, CMD: the same kind is the same field; in the
    // Icon such an id never matched, so CURSOR CMDLINE n went to column 1)
    if a.Has < 2 || b.Has < 2 {
        return a.Has < 2 && b.Has < 2
    }
    if a.L != b.L || a.Sub != b.Sub && (a.Kind == editor.FkReserved) {
        return false
    }
    if a.Has < 3 || b.Has < 3 {
        return true
    }
    return a.Col == b.Col && a.Sub == b.Sub
}

// DisplayItems is what is displayed after (dir 1) or before (dir -1) line
// l, in order.
func DisplayItems(v *editor.View, l, dir int) []rowItem {
    var r []rowItem
    last := editor.Eofl(v)
    l += dir
    for editor.Tofl(v) <= l && l <= last {
        if editor.InDisplay(v, l) {
            r = append(r, rowItem{"L", l, 0})
            l += dir
        } else {
            k := l
            for editor.Tofl(v) < l && l < last && !editor.InDisplay(v, l) {
                l += dir
            }
            first := utils.Imin(k, l-dir)
            if v.Shadow {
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

// ShadowText is "------ n line(s) not displayed ------" filling width w.
func ShadowText(n, w int) string {
    s := " " + utils.Itoa(n) + " line(s) not displayed "
    return utils.Left(utils.Repl("-", (w-len(s))/2)+s+utils.Repl("-", w), w)
}

// nearRow: where a wheel's cursor goes when its line has scrolled off:
// the top file row if the line is above what is shown, else the bottom
// one, in the same kind of field (text or prefix area), at the column it
// was in as near as the field allows.
func nearRow(fl []*editor.Field, c *editor.Cursor, lcol, r0, c0 int) (int, int) {
    var top, bot *editor.Field
    for _, a := range fl {
        if a.Id.Kind != c.Id.Kind {
            continue
        }
        if top == nil || a.Row < top.Row {
            top = a
        }
        if bot == nil || a.Row > bot.Row {
            bot = a
        }
    }
    if top == nil {
        return r0, c0
    }
    f := bot
    if c.Id.L < top.Id.L {
        f = top
    }
    col := c.Col - lcol + 1
    return f.Row, utils.Imax(f.Col, utils.Imin(col, f.Col+utils.Imax(0, f.Len-1)))
}

// LineRows is how many rows line l takes.
func LineRows(v *editor.View, l, dlen, vstart int) int {
    if !v.Textwrap || v.VerifyAreas != nil || l == editor.Tofl(v) || l == editor.Eofl(v) {
        return 1
    }
    if dlen <= 0 {
        return 1
    }
    if v.VerifyR != 0 {
        limit := v.VerifyR
        if v.Trunc != 0 && v.Trunc < limit {
            limit = v.Trunc
        }
        return utils.Imax(1, (limit-vstart+dlen)/dlen)
    }
    rows := utils.Imax(0, len(v.Lt(l))-vstart+1)/dlen + 1
    if v.Trunc != 0 {
        maxRows := utils.Imax(1, (v.Trunc-vstart+dlen)/dlen)
        rows = utils.Imin(rows, maxRows)
    }
    return rows
}

// areaFields is the VERIFY areas of line l, on screen row r.
func areaFields(v *editor.View, l, r, dcol, dlen, hs int, attr string) []*editor.Field {
    var fs []*editor.Field
    x := dcol
    for _, a := range v.VerifyAreas {
        col := a.First + hs
        n := dlen
        if a.Last != 0 {
            n = a.Last - a.First + 1
        }
        w := n
        if a.Hex {
            w = 2 * n
        }
        if w > dcol+dlen-x {
            w = dcol + dlen - x
            if a.Hex {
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
            if a.Hex {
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
        lt := v.Lt(l)
        text := ""
        if t, ok := utils.SubnOK(lt, col, n); ok {
            text = t
        } else {
            text = utils.From(lt, col)
        }
        var f *editor.Field
        if a.Hex {
            f = editor.NewField(editor.FidLC(editor.FkHex, l, col), r, x, w, false, attr, utils.Left(editor.HexText(v, text), w))
            f.Fixed = true
            f.Stop = true
        } else {
            f = editor.NewField(editor.FidLC(editor.FkData, l, col), r, x, w, false, attr, text)
            f.Runs = syntax.FieldRuns(v, l, col, n, editor.LineArea(v, l))
            f.Runs = append(f.Runs, outRuns(v, l, col, n)...)
            f.Runs = append(f.Runs, LspOccRuns(v, l, col, n)...)
            f.Runs = append(f.Runs, syntax.MatchRuns(v, l, col, n)...)
            f.Runs = append(f.Runs, LspRuns(v, l, col, n)...)
            f.Runs = append(f.Runs, SpellRuns(v, l, col, n)...)
            f.Runs = append(f.Runs, tabRuns(v, f)...)
            f.Runs = append(f.Runs, BlockRuns(v, l, col, n)...)
        }
        fs = append(fs, f)
        x += w + 1
    }
    return fs
}

// tabRuns: SET TABDISPLAY ON: color runs for the tabs in field f.
func tabRuns(v *editor.View, f *editor.Field) []editor.Run {
    var runs []editor.Run
    if !v.Tabdisplay {
        return runs
    }
    t := utils.Cs("\t")
    if v.Fd.Tabsin != 0 {
        t = utils.Cs("\t\xFF")
    }
    f.Tabs = &t
    a := editor.AreaAttr(v, "TABMARK", false)
    p := 1
    for {
        p = utils.Upto(t, f.Text, p)
        if p == 0 {
            break
        }
        q := utils.Many(t, f.Text, p)
        runs = append(runs, editor.Run{Off: p, N: q - p, Attr: a})
        p = q
    }
    return runs
}

// areasScale is the scale line for VERIFY areas.
func areasScale(v *editor.View, dlen, hs int) string {
    s := ""
    for _, a := range v.VerifyAreas {
        n := dlen
        if a.Last != 0 {
            n = a.Last - a.First + 1
        }
        w := n
        if a.Hex {
            w = 2 * n
        }
        if s != "" {
            s += " "
        }
        if a.Hex {
            s += utils.Repl(" ", w)
        } else {
            s += ScaleText(v, n, a.First+hs)
        }
        if len(s) >= dlen {
            break
        }
    }
    return utils.Left(s, dlen)
}

// showOverflow: if view v has more messages than its message lines
// hold, show them all in a box over the screen until Esc.
func showOverflow(v *editor.View) bool {
    if !v.Msgmode || len(v.Msgs) == 0 || (!v.Msgoff && len(v.Msgs) <= v.Msgline) {
        return false
    }
    Paint()
    scrOverlay(v.Msgs, v.Codec)
    v.Msgs = nil
    return true
}

func TofText(v *editor.View) string {
    if !v.Tofeof {
        return ""
    }
    if v.RangeLo != 0 {
        return "* * * Top of Range (Line=" + utils.Itoa(v.RangeLo) + ") * * *"
    }
    return TOF_TEXT
}

func EofText(v *editor.View) string {
    if !v.Tofeof {
        return ""
    }
    if v.RangeLo != 0 {
        return "* * * End of Range (Line=" + utils.Itoa(v.RangeHi) + ") * * *"
    }
    return EOF_TEXT
}

// IdName encodes v.fname using a dedicated UI codec so displaying non-ASCII
// filenames never consumes slots from v.codec.
func IdName(v *editor.View) (string, *editor.Codec) {
    if v.IdCodec == nil || v.IdFname != v.Fname {
        v.IdCodec = editor.NewCodec("UTF8")
        v.IdFname = v.Fname
    }
    return editor.DecodeOr(v.IdCodec, v.Fname), v.IdCodec
}

// uiText encodes UTF-8 UI text s using a dedicated UI codec without
// consuming slots from v.codec.
func uiText(v *editor.View, s string) (string, *editor.Codec) {
    if v.UiCodec == nil {
        v.UiCodec = editor.NewCodec("UTF8")
    }
    if r, ok := editor.DecodeLine(v.UiCodec, s); ok {
        return r, v.UiCodec
    }
    v.UiCodec = editor.NewCodec("UTF8")
    return editor.DecodeOr(v.UiCodec, s), v.UiCodec
}

// Idline is view v's ID line, C columns wide: the file's name, then its
// size, line, column and changes (and R/O), the name shortened to fit; the
// codec the name is shown in.
func Idline(v *editor.View, C int) (string, *editor.Codec) {
    info := "Size=" + utils.Itoa(v.Nl()) + " Line=" + utils.Itoa(v.Cur) + " Col=" + utils.Itoa(v.Colptr) +
        " Alt=" + utils.Itoa(v.Fd.Alt)
    if v.Fd.Readonly {
        info += " R/O"
    }
    name, cs := IdName(v)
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

// PendingOn is the pending prefix command on line idx, if there is one.
func PendingOn(v *editor.View, idx int) (string, bool) {
    for _, k := range SortedPendKeys(v) {
        p := v.Pending[k]
        if m, ok := v.Marks[k]; ok && m == idx && !p.Shadow {
            s := ""
            if p.Kind == "ERROR" {
                s = "?"
            }
            return s + p.Text, true
        }
    }
    return "", false
}

func SortedPendKeys(v *editor.View) []string {
    var k []string
    for x := range v.Pending {
        k = append(k, x)
    }
    sort.Strings(k)
    return k
}

// PendingAny: are prefix commands pending?
func PendingAny(v *editor.View) bool {
    for _, p := range v.Pending {
        if p.Kind != "ERROR" {
            return true
        }
    }
    return false
}

// PrefixWidth is the width of view v's prefix area.
func PrefixWidth(v *editor.View) int {
    if v.Number {
        return utils.Imax(PREFIX_WIDTH, len(utils.Itoa(editor.Eofl(v))))
    }
    return PREFIX_WIDTH
}

// PrefixText is the prefix area text of line idx, w wide.
func PrefixText(v *editor.View, idx, w int) string {
    if w == 0 {
        w = PREFIX_WIDTH
    }
    if v.Number {
        return utils.RightP(utils.Itoa(idx), w, "0")
    }
    return utils.Repl("=", w)
}

// ScaleText is the scale line, ln columns of it ("" if ln is not
// positive: a screen too narrow for it).
func ScaleText(v *editor.View, ln, vstart int) string {
    if ln <= 0 {
        return ""
    }
    b := make([]byte, 0, ln)
    for i := 0; i <= ln-1; i++ {
        c := vstart + i
        var x byte
        switch {
        case c == v.Colptr:
            x = '|'
        case c == v.ZoneL:
            x = '<'
        case v.ZoneR != 0 && c == v.ZoneR:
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

// TablineText is the tab line: a T in each tab column.
func TablineText(v *editor.View, ln, vstart int) string {
    s := []byte(utils.Repl(" ", ln))
    for _, t := range v.Tabs {
        t = t - vstart + 1
        if 1 <= t && t <= ln {
            s[t-1] = 'T'
        }
    }
    return string(s)
}

// SpecRow converts a screen position spec -- M, M+n, M-n, n, -n -- to a
// row.
func SpecRow(spec string, R int) (int, bool) {
    spec = utils.Upper(spec)
    if strings.HasPrefix(spec, "M") {
        n := 0
        if len(spec) > 1 {
            x, ok := editor.Number(spec[1:])
            if !ok {
                return 0, false
            }
            n = x
        }
        return (R+1)/2 + n, true
    }
    n, ok := editor.Number(spec)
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
    if editor.Scr.Insert { // (on the command line too, with no place before it)
        s = utils.Left(s, utils.Imax(len(s), 10)) + " ^"
    }
    // (SET SHOWCLASS ON: the syntax class at the cursor -- live.go)
    if syntax.ShowClass {
        if i := Curfield(); i > 0 {
            if f := editor.Scr.Fields[i-1]; f.Id.Kind == editor.FkData && f.Id.Has >= 3 {
                if c := syntax.ClassAt(f, f.Id.Col+editor.Scr.Ccol-f.Col); c != "" {
                    s = utils.Left(s, utils.Imax(len(s), 12)) + " " + c
                }
            }
        }
    }
    for _, f := range editor.Scr.Fields {
        if f.Id.Kind == editor.FkCurpos {
            f.Text = utils.Left(s, f.Len)
        }
    }
}

// curposText is the status row's text for where the cursor is.
func curposText() string {
    i := Curfield()
    if i == 0 {
        return ""
    }
    f := editor.Scr.Fields[i-1]
    o := editor.Scr.Ccol - f.Col
    switch f.Id.Kind {
    case editor.FkData:
        if f.Id.Has >= 3 {
            return utils.Itoa(f.Id.L) + "," + utils.Itoa(f.Id.Col+o)
        }
        return utils.Itoa(f.Id.L)
    case editor.FkHex:
        return utils.Itoa(f.Id.L) + "," + utils.Itoa(f.Id.Col+o/2)
    case editor.FkPrefix:
        return utils.Itoa(f.Id.L)
    }
    return ""
}

// CurposIdle: when typing pauses, bring the cursor position up to date.
func CurposIdle() {
    curposShow()
    Paint()
}

// reservedFields is reserved line a (SET RESERVED, at row r, C columns
// wide) as fields: one, or with control characters (SET CTLCHAR) one for
// each part -- the escape character and a control character starting a
// part shown, protected or not, as that one says.  An unprotected part
// can be typed in; READ ALL gives what was (RES).
func reservedFields(v *editor.View, sk string, r, C int, a editor.Reserved) []*editor.Field {
    base := editor.ColorAttr(a.C, true)
    id := editor.FieldID{Kind: editor.FkReserved, Sub: sk, Has: 2}
    if v.CtlEsc == "" || len(v.Ctl) == 0 {
        return []*editor.Field{editor.NewField(id, r, 1, C, true, base, a.Text)}
    }
    type part struct {
        text string
        prot bool
        attr string
    }
    parts := []part{{"", true, base}}
    esc := v.CtlEsc[0]
    t := a.Text
    for i := 0; i < len(t); i++ {
        if t[i] == esc && i+1 < len(t) {
            if d := v.Ctl[t[i+1]]; d != nil {
                at := editor.ColorAttr(d.C, d.Prot)
                if d.Invisible {
                    at += ";8" // (concealed)
                }
                parts = append(parts, part{"", d.Prot, at})
                i++
                continue
            }
        }
        parts[len(parts)-1].text += t[i : i+1]
    }
    var fl []*editor.Field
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
        n = utils.Imin(n, C-col+1)
        fid := editor.FieldID{Kind: editor.FkReserved, Sub: sk, Col: col, Has: 3}
        f := editor.NewField(fid, r, col, n, p.prot, p.attr, utils.Left(p.text, n))
        fl = append(fl, f)
        col += n
    }
    return fl
}
