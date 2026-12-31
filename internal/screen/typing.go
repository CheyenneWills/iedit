// Typing into fields: moving, scrolling, inserting, deleting, joining
// and erasing, as a 3270 does locally.

package screen

import (
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// FieldAt is the field at row r, column c and the offset of c in it.
func FieldAt(r, c int) (*editor.Field, int, bool) {
    if !(1 <= r && r <= editor.Scr.Rows && 1 <= c && c <= editor.Scr.Cols) {
        return nil, 0, false
    }
    i := mapAt(r, c)
    if i == 0 {
        return nil, 0, false
    }
    return editor.Scr.Fields[i-1], c - editor.Scr.Fields[i-1].Col + 1, true
}

// scrMove moves the cursor with an arrow key.
func scrMove(dr, dc int) {
    if dc != 0 {
        if f, off, ok := scrInputField(); ok && f.Scroll {
            o := f.Hs + off + dc
            if o >= 1 && (o <= f.Hs+f.Len || o <= len(f.Val)+1) {
                scrScrollTo(f, o)
            }
            return
        }
    }
    area, s := "", 0
    if h := scrCursorArea(); h != nil && h.Area == "TEXT" {
        area = "TEXT"
        s = h.Scr
    }
    if dr != 0 {
        r := editor.Scr.Crow + dr
        for 1 <= r && r <= editor.Scr.Rows {
            if scrInputAt(r, editor.Scr.Ccol, area, s) {
                editor.Scr.Crow = r
                return
            }
            r += dr
        }
    } else {
        c := editor.Scr.Ccol + dc
        for 1 <= c && c <= editor.Scr.Cols {
            if scrInputAt(editor.Scr.Crow, c, area, s) {
                editor.Scr.Ccol = c
                return
            }
            c += dc
        }
    }
}

// scrInputField is the unprotected field under the cursor and the cursor
// offset in it.
func scrInputField() (*editor.Field, int, bool) {
    i := Curfield()
    if i == 0 {
        return nil, 0, false
    }
    f := editor.Scr.Fields[i-1]
    if f.Prot {
        return nil, 0, false
    }
    return f, editor.Scr.Ccol - f.Col + 1, true
}

// Value is the whole text of field f.
func Value(f *editor.Field) string {
    if f.Scroll {
        return f.Val
    }
    return f.Text
}

// scrScrollShow shows scrolling field f from character hs + 1 of its
// text on.
func scrScrollShow(f *editor.Field) {
    f.Text = utils.Left(utils.From(f.Val, f.Hs+1), f.Len)
    if g := f.Ind; g != nil {
        t := f.IndT
        if f.Hs > 0 {
            if p := strings.IndexByte(t, '='); p >= 0 {
                t = t[:p] + "<" + t[p+1:]
            }
        }
        if len(f.Val) > f.Hs+f.Len && len(t) > 1 {
            t = t[:len(t)-2] + ">" + t[len(t)-1:]
        }
        g.Text = utils.Left(t, g.Len)
    }
}

// scrScrollTo puts the cursor at character o of scrolling field f's text.
func scrScrollTo(f *editor.Field, o int) {
    if o <= f.Hs {
        f.Hs = o - 1
    } else if o > f.Hs+f.Len {
        f.Hs = o - f.Len
    }
    editor.Scr.Crow = f.Row
    editor.Scr.Ccol = f.Col + o - f.Hs - 1
    scrScrollShow(f)
}

// scrScrollType types c at character o of scrolling field f's text.
func scrScrollType(f *editor.Field, o int, c string) {
    s := f.Val
    if len(s) < o {
        s = utils.Left(s, o)
    }
    k := 1
    if editor.Scr.Insert {
        k = 0
    }
    // (blanks typed at the end are kept: they are the command's)
    f.Val = utils.Sub(s, 1, o) + c + utils.From(s, o+k)
    f.Mdt = true
    scrScrollTo(f, o+1)
}

// scrType types a character; returns "SCROLLRIGHT" past the edge, or ""
// (ok false for a beep).
func scrType(c string) (string, bool) {
    f, o, ok := scrInputField()
    if !ok {
        Beep()
        return "", false
    }
    if f.Scroll {
        scrScrollType(f, f.Hs+o, c)
        return "", true
    }
    area, _ := scrArea(f)
    if area == "PREFIX" {
        if !f.Mdt {
            f.Text = utils.Repl(" ", f.Len)
        }
        f.Text = utils.SetAt(f.Text, o, c)
    } else if f.Fixed {
        f.Text = utils.SetAt(f.Text, o, c)
    } else if editor.Scr.Insert && f.Cont != nil {
        s := scrChainGet(f)
        if !scrTailPush(scrChainLast(f), s[len(s)-1:]) {
            Beep()
            return "", false
        }
        scrChainPut(f, utils.Sub(s, 1, o)+c+utils.Sub(s, o, -1))
    } else if editor.Scr.Insert {
        if !scrTailPush(f, f.Text[len(f.Text)-1:]) {
            Beep()
            return "", false
        }
        f.Text = utils.Sub(f.Text, 1, o) + c + utils.Sub(f.Text, o, -1)
    } else {
        f.Text = utils.SetAt(f.Text, o, c)
    }
    f.Mdt = true
    if o < f.Len {
        editor.Scr.Ccol++
    } else if f.Stop {
        return "", true
    } else if f.Cont != nil {
        editor.Scr.Crow = f.Cont.Row
        editor.Scr.Ccol = f.Cont.Col
    } else if area == "TEXT" {
        return "SCROLLRIGHT", true
    } else {
        scrTab()
    }
    return "", true
}

// scrTabchar types a tab character at the cursor: inserted, or with
// insert mode off over the character there.
func scrTabchar() (string, bool) {
    f, o, ok := scrInputField()
    if ok {
        if a, _ := scrArea(f); a == "PREFIX" || f.Fixed {
            ok = false
        }
    }
    if !ok {
        Beep()
        return "", false
    }
    if f.Scroll {
        scrScrollType(f, f.Hs+o, "\t")
        return "", true
    }
    // (insert mode off: the tab takes the place of the character at the
    // cursor, as a character typed does)
    if !editor.Scr.Insert {
        if f.Cont != nil {
            scrChainPut(f, utils.SetAt(scrChainGet(f), o, "\t"))
        } else {
            f.Text = utils.SetAt(f.Text, o, "\t")
            f.Mdt = true
        }
        if f.Id.Kind == editor.FkData {
            return "TABEXPAND", true
        }
        if o < f.Len {
            editor.Scr.Ccol++
        }
        return "", true
    }
    // (what is pushed off the end goes into the line's tail past the
    // screen, as when a character is typed)
    if f.Cont != nil {
        s := scrChainGet(f)
        if s == "" || !scrTailPush(scrChainLast(f), s[len(s)-1:]) {
            Beep()
            return "", false
        }
        scrChainPut(f, utils.Sub(s, 1, o)+"\t"+utils.Sub(s, o, -1))
    } else {
        if f.Text == "" || !scrTailPush(f, f.Text[len(f.Text)-1:]) {
            Beep()
            return "", false
        }
        f.Text = utils.Sub(f.Text, 1, o) + "\t" + utils.Sub(f.Text, o, -1)
        f.Mdt = true
    }
    if f.Id.Kind == editor.FkData {
        return "TABEXPAND", true
    }
    if o < f.Len {
        editor.Scr.Ccol++
    }
    return "", true
}

// scrDelete: Del in an input field -- the character at the cursor taken
// out, what is after it (the line's part off the screen too) moved left;
// false (a beep) if the cursor is not in an input field.
func scrDelete() bool {
    f, o, ok := scrInputField()
    if !ok {
        Beep()
        return false
    }
    if f.Scroll {
        o += f.Hs
        f.Val = utils.Sub(f.Val, 1, o) + utils.From(f.Val, o+1)
        f.Mdt = true
        scrScrollShow(f)
        return true
    }
    if f.Fixed {
        f.Text = utils.SetAt(f.Text, o, " ")
        f.Mdt = true
        return true
    }
    if f.Cont != nil {
        s := scrChainGet(f)
        scrChainPut(f, utils.Sub(s, 1, o)+utils.From(s, o+1)+scrTailPull(scrChainLast(f)))
        return true
    }
    f.Text = utils.Sub(f.Text, 1, o) + utils.From(f.Text, o+1) + scrTailPull(f)
    f.Mdt = true
    return true
}

// scrLineJoin: SET LINEJOIN ON in the file the cursor is in?
func scrLineJoin() bool {
    v := viewAtCursor()
    return v != nil && v.Fd.LineJoin
}

// scrJoinNext: is the cursor at or past the end of the text of a line of
// the file (nothing but blanks from it to the end of the line, the part
// off the screen too)?  Del there joins the next line (JOINNEXT).
func scrJoinNext() bool {
    f, o, ok := scrInputField()
    if !ok || f.Scroll || f.Fixed || f.Id.Kind != editor.FkData || !scrLineJoin() {
        return false
    }
    rest := utils.From(f.Text, o)
    last := f
    if f.Cont != nil {
        rest = utils.From(scrChainGet(f), o)
        last = scrChainLast(f)
    }
    if last.Tail != nil {
        rest += *last.Tail
    }
    return utils.Trim(rest) == ""
}

// scrJoinPrev: is the cursor in the first column of a line of the file?
// Backspace there joins the line to the one above (JOINPREV).
func scrJoinPrev() bool {
    f, o, ok := scrInputField()
    if !ok || f.Scroll || f.Fixed || f.Id.Kind != editor.FkData || o != 1 || !scrLineJoin() {
        return false
    }
    start := f.Id.Col
    if f.Id.Has < 3 {
        v := viewAtCursor()
        if v == nil {
            return false
        }
        start = v.VerifyL + v.Hshift
    }
    return start == 1
}

// scrTailPush: inserting has pushed character c off the end of field f:
// put it at the start of the field's tail.
func scrTailPush(f *editor.Field, c string) bool {
    if f.Tail == nil {
        return c == " "
    }
    t := *f.Tail
    if f.TmaxSet && len(t) >= f.Tmax {
        if t == "" || t[len(t)-1] != ' ' {
            return false
        }
        t = t[:len(t)-1]
    }
    t = c + t
    f.Tail = &t
    f.Mdt = true
    return true
}

// scrTailPull: deleting in field f: the character that comes in at its
// end.
func scrTailPull(f *editor.Field) string {
    if f.Tail == nil || len(*f.Tail) == 0 {
        return " "
    }
    c := (*f.Tail)[:1]
    t := (*f.Tail)[1:]
    f.Tail = &t
    f.Mdt = true
    return c
}

// scrChainLast is the last row of the line field f is on.
func scrChainLast(f *editor.Field) *editor.Field {
    for f.Cont != nil {
        f = f.Cont
    }
    return f
}

// scrBackspace: Backspace -- the character before the cursor taken out;
// at a field's start, the cursor just moves left.
func scrBackspace() {
    if f, off, ok := scrInputField(); ok && f.Scroll {
        o := f.Hs + off
        if o > 1 {
            scrScrollTo(f, o-1)
            scrDelete()
        }
        return
    }
    f, off, ok := scrInputField()
    var p *editor.Field
    if ok && off == 1 && !f.Fixed {
        p = scrChainPrev(f)
    }
    if ok && off > 1 {
        editor.Scr.Ccol--
        scrDelete()
    } else if p != nil {
        // (at the start of a line's next row: the character before it,
        // at the end of the row above)
        editor.Scr.Crow, editor.Scr.Ccol = p.Row, p.Col+p.Len-1
        scrDelete()
    } else {
        scrMove(0, -1)
    }
}

// scrEraseEOF: Ctrl-E (Ctrl-K): erase from the cursor to the end of the
// field -- in a file's text, to the end of the line.
func scrEraseEOF() bool {
    f, o, ok := scrInputField()
    if !ok {
        Beep()
        return false
    }
    if f.Scroll {
        if r, ok := utils.SubOK(f.Val, 1, f.Hs+o); ok {
            f.Val = r
        }
        f.Mdt = true
        scrScrollShow(f)
        return true
    }
    f.Text = utils.Sub(f.Text, 1, o) + utils.Repl(" ", f.Len-o+1)
    f.Mdt = true
    for f.Cont != nil {
        f = f.Cont
        f.Text = utils.Repl(" ", f.Len)
        f.Mdt = true
    }
    if f.Tail != nil {
        e := ""
        f.Tail = &e
    }
    return true
}

// scrChainGet is the text of field f and the rows of the same line after
// it.
func scrChainGet(f *editor.Field) string {
    s := ""
    for f != nil {
        s += f.Text
        f = f.Cont
    }
    return s
}

// scrChainPut puts s back into field f and the rows after it.
func scrChainPut(f *editor.Field, s string) {
    for f != nil {
        p := utils.Subn(s, 1, f.Len)
        if f.Text != p {
            f.Text = p
            f.Mdt = true
        }
        s = utils.From(s, f.Len+1)
        f = f.Cont
    }
}

// FieldEnd: END: just after the last character in the field; returns
// "ENDLINE" for the editor to scroll to the end of the line.
func FieldEnd() string {
    Use(scrHere()) // (TEXTWRAP as the screen under the cursor has it)
    fo, _, ok := scrInputField()
    if !ok {
        return ""
    }
    if fo.Scroll {
        scrScrollTo(fo, len(fo.Val)+1)
        return ""
    }
    if !editor.Scr.Textwrap {
        if t := scrChainLast(fo).Tail; t != nil && utils.Trim(*t) != "" {
            return "ENDLINE"
        }
    }
    f := scrChainFirst(fo)
    n := len(utils.Trim(scrChainGet(f)))
    for n >= f.Len && f.Cont != nil {
        n -= f.Len
        f = f.Cont
    }
    editor.Scr.Crow = f.Row
    if n < f.Len {
        editor.Scr.Ccol = f.Col + n
    } else {
        editor.Scr.Ccol = f.Col + utils.Imax(0, f.Len-1)
    }
    return ""
}

// scrFieldHome: HOME: the start of the field under the cursor.
func scrFieldHome() string {
    fo, _, ok := scrInputField()
    if !ok {
        scrHome()
        return ""
    }
    if fo.Scroll {
        scrScrollTo(fo, 1)
        return ""
    }
    f := scrChainFirst(fo)
    // (the file text scrolled sideways: the editor scrolls back, to the
    // line's first column)
    if f.Id.Kind == editor.FkData && f.Id.Has >= 3 && f.Id.Col != 1 {
        return "HOMELINE"
    }
    editor.Scr.Crow, editor.Scr.Ccol = f.Row, f.Col
    return ""
}
