// Moving the cursor: Tab and Shift-Tab, RETURN, areas, edges, HOME.

package screen

import (
    "sort"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// Invalidate forgets what is on the terminal, so the next paint
// redraws all of it.
func Invalidate() {
    editor.Scr.Drag, editor.Scr.Dragto, editor.Scr.MouseDown = nil, nil, ""
    if editor.Scr.Rows == 0 {
        return
    }
    editor.Scr.Prev = make([]*string, editor.Scr.Rows)
    if editor.Scr.Bg != "" {
        editor.Scr.ClearPending = true // (done in the next paint)
    }
}

// scrClearNow makes a clear that is waiting (a list or an overlay, drawn
// over the screen, is drawn on a clear one, as before).
func scrClearNow() {
    if editor.Scr.ClearPending {
        editor.Scr.ClearPending = false
        Writes("\x1b[0;", editor.Scr.Bg, "m\x1b[2J")
    }
}

func Beep() { Writes("\x07") }

// Curfield is the field under the cursor (1-based index), or 0.
func Curfield() int { return mapAt(editor.Scr.Crow, editor.Scr.Ccol) }

type tabStop struct {
    key int
    f   *editor.Field
}

// scrTabStops: where Tab and BackTab stop, in order.
func scrTabStops() []tabStop {
    conts := map[*editor.Field]bool{}
    for _, f := range editor.Scr.Fields {
        if f.Cont != nil {
            conts[f.Cont] = true
        }
    }
    var r []tabStop
    for _, f := range editor.Scr.Fields {
        if !f.Prot && !conts[f] {
            r = append(r, tabStop{scrTabKey(f.Scr, f.Row, f.Col), f})
        }
    }
    sort.SliceStable(r, func(i, j int) bool { return r[i].key < r[j].key })
    return r
}

// scrTabKey is the order of a place on the terminal for Tab.
func scrTabKey(s, r, c int) int {
    return (s*editor.Scr.Rows+r-1)*editor.Scr.Cols + c
}

// scrCursorKey is the Tab order of the cursor.
func scrCursorKey() int {
    s := 0
    if i := Curfield(); i > 0 {
        s = editor.Scr.Fields[i-1].Scr
    } else {
        s = scrHere()
    }
    return scrTabKey(s, editor.Scr.Crow, editor.Scr.Ccol)
}

// scrTab: 3270 Tab.
func scrTab() {
    stops := scrTabStops()
    pos := scrCursorKey()
    var f *editor.Field
    for _, s := range stops {
        if s.key > pos {
            f = s.f
            break
        }
    }
    if f == nil && len(stops) > 0 {
        f = stops[0].f
    }
    if f != nil {
        editor.Scr.Crow, editor.Scr.Ccol = f.Row, f.Col
    }
}

// scrBacktab: 3270 BackTab.
func scrBacktab() {
    if i := Curfield(); i > 0 {
        f := scrChainFirst(editor.Scr.Fields[i-1])
        if !f.Prot && (editor.Scr.Crow > f.Row || editor.Scr.Ccol > f.Col) {
            editor.Scr.Crow, editor.Scr.Ccol = f.Row, f.Col
            return
        }
    }
    stops := scrTabStops()
    pos := scrCursorKey()
    var f *editor.Field
    for _, s := range stops {
        if s.key < pos {
            f = s.f
        }
    }
    if f == nil && len(stops) > 0 {
        f = stops[len(stops)-1].f
    }
    if f != nil {
        editor.Scr.Crow, editor.Scr.Ccol = f.Row, f.Col
    }
}

// scrChainFirst is the first row's field of the line field f is a row of.
func scrChainFirst(f *editor.Field) *editor.Field {
    for {
        g := scrChainPrev(f)
        if g == nil {
            return f
        }
        f = g
    }
}

// scrChainPrev is the field whose next row is f, or nil.
func scrChainPrev(f *editor.Field) *editor.Field {
    for _, g := range editor.Scr.Fields {
        if g.Cont == f {
            return g
        }
    }
    return nil
}

// scrInText: is the cursor in the text of the file?
func scrInText() bool {
    i := Curfield()
    if i == 0 {
        return false
    }
    a, _ := scrArea(editor.Scr.Fields[i-1])
    return a == "TEXT"
}

// scrReturn: Enter in the text of the file: to the first column of the
// next line.  Returns an AID, or "" to go on.
func scrReturn() string {
    k := Curfield()
    if k == 0 {
        return "ENTER"
    }
    f := editor.Scr.Fields[k-1]
    // (insert mode on, in a line of the file: the line split at the
    // cursor, once what was typed is in the file -- NEWLINE)
    if editor.Scr.Insert && f.Id.Kind == editor.FkData && !f.Scroll && scrLineJoin() {
        return "NEWLINE"
    }
    from := f // (the field Enter was pressed in, for its indent)
    s := f.Scr
    Use(scrHere())
    if f.Id.Kind == editor.FkPower {
        return "ENTER"
    }
    if f.Id.Kind == editor.FkInput {
        if !f.Mdt {
            return "ENTER"
        }
        n := scrAreaBelow("TEXT", f.Row+1, s)
        if n == nil {
            return "ENTER"
        }
        editor.Scr.Crow = n.Row
        editor.Scr.Ccol = n.Col + scrIndent(f, n)
        return ""
    }
    for f.Cont != nil {
        f = f.Cont
    }
    if n := scrAreaBelow("TEXT", f.Row+1, s); n != nil {
        editor.Scr.Crow = n.Row
        editor.Scr.Ccol = n.Col + scrIndent(from, n)
        return ""
    }
    if editor.Scr.FaBot != 0 && f.Row >= editor.Scr.FaBot {
        editor.Scr.Crow = f.Row
        if g := scrAreaOnRow("TEXT", f.Row, s); g != nil {
            editor.Scr.Ccol = g.Col
        }
        return "SCROLLDOWN"
    }
    return ""
}

// scrIndent: AUTOINDENT: how far into field n Enter puts the cursor,
// coming from field f.
func scrIndent(f, n *editor.Field) int {
    isText := func(x *editor.Field) bool {
        return (x.Id.Kind == editor.FkData || x.Id.Kind == editor.FkInput) && x.Id.Has >= 3 && x.Id.Col == 1
    }
    if editor.Scr.Autoindent == nil || !isText(f) || !isText(n) {
        return 0
    }
    ws := utils.Cs(" \t\xFF")
    // the next line's own indentation
    if w := utils.Upto(ws.Not(), n.Text, 1); w > 0 {
        return utils.Imin(w-1, n.Len-1)
    }
    // it is blank: that of the nearest line above it with text (on the
    // screen), a step further in after an opening bracket
    k := -1
    for i, x := range editor.Scr.Fields {
        if x == n {
            k = i
        }
    }
    for i := k - 1; i >= 0; i-- {
        x := editor.Scr.Fields[i]
        if x.Scr != n.Scr || !isText(x) || scrChainFirst(x) != x {
            continue
        }
        t := utils.TrimCBoth(scrChainGet(x), ws)
        if t == "" {
            continue
        }
        w := utils.Many(ws, x.Text, 1) - 1
        if editor.Scr.Autoindent.Openers.Has(t[len(t)-1]) {
            w += editor.Scr.Autoindent.Step
        }
        return utils.Imin(utils.Imax(w, 0), n.Len-1)
    }
    return 0
}

// scrTabkey: TABKEY: move to the next TABS column to the right on this
// row -- or, with insert mode on in a line of the file, true: the text is
// to be pushed there (TABPUSH, once what was typed is in the file).
func scrTabkey() bool {
    // (in a line of the file, with insert mode on or SET INDENT: done once
    // what was typed is in the file -- TABPUSH)
    if i := Curfield(); i > 0 && editor.Scr.Fields[i-1].Id.Kind == editor.FkData && !editor.Scr.Fields[i-1].Scroll {
        if v := viewAtCursor(); editor.Scr.Insert || v != nil && v.Fd.Indent != 0 {
            return true
        }
    }
    Use(scrHere())
    for _, c := range editor.Scr.Tabcols {
        if c > editor.Scr.Ccol {
            if i := mapAt(editor.Scr.Crow, c); i > 0 && !editor.Scr.Fields[i-1].Prot {
                editor.Scr.Ccol = c
                return false
            }
        }
    }
    return false
}

// scrArea is the input area a field belongs to: CMD, PREFIX or TEXT.
func scrArea(f *editor.Field) (string, bool) {
    switch f.Id.Kind {
    case editor.FkCmd:
        return "CMD", true
    case editor.FkPrefix:
        return "PREFIX", true
    case editor.FkData, editor.FkHex, editor.FkInput, editor.FkPower:
        if !f.Prot || f.Rest != 0 {
            return "TEXT", true
        }
    }
    return "", false
}

// scrHere is the logical screen the cursor is in (0: none).
func scrHere() int {
    if i := Curfield(); i > 0 {
        if s := editor.Scr.Fields[i-1].Scr; s != 0 {
            return s
        }
    }
    for i, g := range editor.Scr.Geo {
        if g.Top <= editor.Scr.Crow && editor.Scr.Crow < g.Top+g.Rows && g.Left <= editor.Scr.Ccol && editor.Scr.Ccol < g.Left+g.Cols {
            return i + 1
        }
    }
    return editor.Scr.Curscr
}

// Use makes logical screen i's layout facts the ones in use.
func Use(i int) {
    if i < 1 || i > len(editor.Scr.Geo) || editor.Scr.Geo[i-1] == nil {
        return
    }
    g := editor.Scr.Geo[i-1]
    editor.Scr.FaTop = g.FaTop
    editor.Scr.FaBot = g.FaBot
    editor.Scr.Currow = g.Currow
    editor.Scr.Cmdrow = g.Cmdrow
    editor.Scr.Canleft = g.Canleft
    editor.Scr.Textwrap = g.Textwrap
    editor.Scr.Tabcols = g.Tabcols
    editor.Scr.Autoindent = g.Autoindent
}

// scrIn: does field f belong to logical screen s (0: any)?
func scrIn(f *editor.Field, s int) bool {
    return s == 0 || f.Scr == 0 || f.Scr == s
}

// scrAreaOnRow is the unprotected field of area a on row r in screen s
// (not Top or End of File's, which take no typing).
func scrAreaOnRow(a string, r, s int) *editor.Field {
    for _, f := range editor.Scr.Fields {
        if f.Row == r && f.Rest == 0 {
            if x, _ := scrArea(f); x == a && scrIn(f, s) {
                return f
            }
        }
    }
    return nil
}

// scrAreaBelow is the first field of area a at or below row r in screen s.
func scrAreaBelow(a string, r, s int) *editor.Field {
    for _, f := range editor.Scr.Fields {
        if f.Row >= r && f.Rest == 0 {
            if x, _ := scrArea(f); x == a && scrIn(f, s) {
                return f
            }
        }
    }
    return nil
}

// scrAreaJump jumps between the input areas.
func scrAreaJump(dir int) {
    here := ""
    if i := Curfield(); i > 0 {
        here, _ = scrArea(editor.Scr.Fields[i-1])
    }
    r := editor.Scr.Crow
    s := scrHere()
    Use(s)
    n := len(editor.Scr.Geo)
    if n == 0 {
        n = 1
    }
    var f *editor.Field
    if dir > 0 {
        switch here {
        case "CMD":
            if editor.Scr.Currow != 0 {
                f = scrAreaOnRow("TEXT", editor.Scr.Currow, s)
                if f == nil {
                    f = scrAreaBelow("TEXT", editor.Scr.Currow, s)
                }
                if f == nil {
                    f = scrAreaOnRow("PREFIX", editor.Scr.Currow, s)
                }
            }
        case "TEXT":
            f = scrAreaOnRow("PREFIX", r, s)
            if f == nil && n > 1 {
                s = s%n + 1
            }
        case "PREFIX":
            if n > 1 {
                s = s%n + 1
            }
        }
    } else {
        switch here {
        case "CMD":
            if n > 1 {
                s = (s-2+n)%n + 1
                Use(s)
            }
            if editor.Scr.Currow != 0 {
                f = scrAreaOnRow("PREFIX", editor.Scr.Currow, s)
                if f == nil {
                    f = scrAreaOnRow("TEXT", editor.Scr.Currow, s)
                }
            }
        case "PREFIX":
            f = scrAreaOnRow("TEXT", r, s)
        }
    }
    if f == nil {
        Use(s)
        cr := editor.Scr.Cmdrow
        if cr == 0 {
            cr = editor.Scr.Rows - 1
        }
        f = scrAreaOnRow("CMD", cr, s)
    }
    if f != nil {
        editor.Scr.Crow, editor.Scr.Ccol = f.Row, f.Col
    }
}

// scrEdge: if key k would move the cursor off an edge of the file area,
// the scroll AID for it.
func scrEdge(k string) string {
    here := scrHere()
    Use(here)
    if editor.Scr.FaBot == 0 || !(editor.Scr.FaTop <= editor.Scr.Crow && editor.Scr.Crow <= editor.Scr.FaBot) {
        return ""
    }
    // (the edge is the last row the cursor can go to: one above or below
    // it that cannot be typed on -- a git blame line, a reserved line --
    // does not stop the scrolling)
    // (nothing is above Top of File, or below End of File)
    rest := byte(0)
    if i := Curfield(); i > 0 {
        rest = editor.Scr.Fields[i-1].Rest
    }
    switch k { // (k is the function: CURSORUP ...)
    case "CURSORUP":
        if rest != 'T' && (editor.Scr.Crow == editor.Scr.FaTop || !scrTypable(here, editor.Scr.FaTop, editor.Scr.Crow-1)) {
            return "SCROLLUP"
        }
    case "CURSORDOWN":
        if rest != 'E' && (editor.Scr.Crow == editor.Scr.FaBot || !scrTypable(here, editor.Scr.Crow+1, editor.Scr.FaBot)) {
            return "SCROLLDOWN"
        }
    case "CURSORLEFT", "CURSORRIGHT":
        if editor.Scr.Textwrap {
            return ""
        }
        i := Curfield()
        if i == 0 {
            return ""
        }
        f := editor.Scr.Fields[i-1]
        if a, _ := scrArea(f); a != "TEXT" {
            return ""
        }
        if k == "CURSORLEFT" && editor.Scr.Ccol == f.Col && editor.Scr.Canleft {
            return "SCROLLLEFT"
        }
        if k == "CURSORRIGHT" && editor.Scr.Ccol == f.Col+f.Len-1 {
            return "SCROLLRIGHT"
        }
    }
    return ""
}

// scrTypable: can anything be typed on rows a to b of logical screen
// scr?
func scrTypable(sn, a, b int) bool {
    for _, f := range editor.Scr.Fields {
        if (!f.Prot || f.Rest != 0) && a <= f.Row && f.Row <= b && (f.Scr == 0 || f.Scr == sn) {
            return true
        }
    }
    return false
}

// scrHome: HOME: the first unprotected field on the screen.
func scrHome() {
    for _, f := range editor.Scr.Fields {
        if !f.Prot {
            editor.Scr.Crow, editor.Scr.Ccol = f.Row, f.Col
            return
        }
    }
}
