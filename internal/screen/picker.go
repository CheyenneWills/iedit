// Pick lists: choosing an item from a list as you type.

package screen

import (
    "strings"
    "unicode/utf8"

    "iedit/internal/editor"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

// PickItem is an item of a pick list: label, text, positions to
// highlight, value.
type PickItem struct {
    Label string
    Text  string
    Pos   []int
    Value string
}

// boxMove is how the keys that move through a box (the help, a picker)
// move position p, 1 to n with h rows a page: the arrows, PgUp and PgDn,
// Home and End, the mouse wheel; a terminal resized is taken in too.
// False if k is not one of them.
func boxMove(k string, p, h, n int) (int, bool) {
    switch k {
    case "UP":
        return p - 1, true
    case "DOWN":
        return p + 1, true
    case "PGUP":
        return p - h, true
    case "PGDN":
        return p + h, true
    case "HOME":
        return 1, true
    case "END":
        return n, true
    case "RESIZE":
        Getsize()
        ScreensGeometry() // (the screens under it the new size too)
        return p, true
    case "MOUSE":
        b := Kbd.Mouse[0]
        if b&64 != 0 && b&2 == 0 { // (the wheel, not left or right)
            if b&1 == 0 {
                return p - 3, true
            }
            return p + 3, true
        }
        return p, true
    }
    return p, false
}

// scrPickerChar is key k as a character typed into the picker's search,
// false if it is not one (or not in character set cs).
func scrPickerChar(k string, cs *editor.Codec) (string, bool) {
    if len(k) == 1 && k[0] >= 32 && k[0] < 127 {
        return k, true
    }
    if len(k) > 1 && k[0] >= 0xC2 && utf8.ValidString(k) {
        if cs == nil {
            return k, true
        }
        if cs.Kind == "UTF8" {
            if b, ok := cs.Enc[k]; ok {
                return string([]byte{b}), true
            }
            return "", false
        }
        if c, ok := editor.CodecInput(cs, k); ok {
            return c, true
        }
    }
    return "", false
}

// Picker shows a pick list in a box over the screen; returns the
// selected item's value, or fails.
func Picker(title, query string, find func(string) []PickItem, cs *editor.Codec, verb string) (string, bool) {
    v, _, ok := PickerWithDrop(title, query, find, cs, verb, false)
    return v, ok
}

// PickerWithDrop shows a picker box: title, the search typed so far
// (query), the items find gives for it; Enter takes one (verb says what
// it does), Esc cancels.  With allowDrop, files dropped on the terminal
// are taken too.  The item taken, the files dropped, and false if none.
func PickerWithDrop(title, query string, find func(string) []PickItem, cs *editor.Codec, verb string, allowDrop bool) (string, []editor.FileSpec, bool) {
    if verb == "" {
        verb = "go to it"
    }
    items := find(query)
    sel, top := 1, 1
    for {
        h := PickerDraw(title, query, items, sel, top, cs, verb)
        k := readkeyPlain()
        switch k { // (fixed keys: not the file's key map)
        case "ESC", "C-L":
            Invalidate()
            return "", nil, false
        case "ENTER":
            Invalidate()
            if sel < 1 || sel > len(items) {
                return "", nil, false
            }
            return items[sel-1].Value, nil, true
        case "PASTE":
            if allowDrop {
                if specs, ok := DropFiles(Kbd.paste); ok && len(specs) > 0 {
                    Invalidate()
                    return "", specs, true
                }
            }
            if !strings.ContainsAny(Kbd.paste, "\r\n") {
                added := false
                for t := Kbd.paste; len(t) > 0; {
                    r, sz := utf8.DecodeRuneInString(t)
                    t = t[sz:]
                    if r == utf8.RuneError && sz == 1 {
                        continue
                    }
                    if add, ok := scrPickerChar(string(r), cs); ok {
                        query += add
                        added = true
                    }
                }
                if added {
                    items = find(query)
                    sel, top = 1, 1
                }
            }
        case "BS":
            if len(query) > 0 {
                if cs == nil {
                    _, sz := utf8.DecodeLastRuneInString(query)
                    query = query[:len(query)-sz]
                } else {
                    query = query[:len(query)-1]
                }
                items = find(query)
                sel, top = 1, 1
            }
        case "C-U":
            query = ""
            items = find(query)
            sel, top = 1, 1
        default:
            if np, ok := boxMove(k, sel, h, len(items)); ok {
                sel = np
            } else if add, ok := scrPickerChar(k, cs); ok {
                query += add
                items = find(query)
                sel, top = 1, 1
            } else if len(k) > 1 && k[0] >= 0xC2 && utf8.ValidString(k) {
                Beep()
            }
        }
        sel = utils.Imax(1, utils.Imin(sel, len(items)))
        if sel < top {
            top = sel
        }
        if sel >= top+h {
            top = sel - h + 1
        }
    }
}

// PickerDraw draws the pick list; returns the number of items it has
// room for.
func PickerDraw(title, query string, items []PickItem, sel, top int, cs *editor.Codec, verb string) int {
    scrClearNow()
    // (20 wide at least, if the screen has room)
    w := utils.Imax(1, utils.Imin(utils.Imax(20, editor.Scr.Cols-6), editor.Scr.Cols-4))
    h := utils.Imax(1, editor.Scr.Rows-6)
    r0 := 2
    if r0+3+h > editor.Scr.Rows {
        r0 = 1
    }
    c0 := utils.Imax(1, (editor.Scr.Cols-(w+4))/2+1)
    v := CurView()
    base := "\x1b[0;" + editor.Scr.Bg + ";" + editor.AreaAttr(v, "OVERLAY", true) + "m"
    hi := "\x1b[0;" + editor.Scr.Bg + ";" + syntax.OverAttr(v, editor.ColorsOf(v)["PICKMATCH"], "OVERLAY") + "m"
    rev := ";7"
    foot := " "
    if len(items) == 0 {
        foot += "no matches"
    } else {
        foot += utils.Itoa(sel) + " of " + utils.Itoa(len(items))
    }
    foot += " -- Enter: " + verb + ", Esc: cancel "
    if utf8Width(foot) > w {
        foot = " Esc "
    }
    var o strings.Builder
    o.WriteString(base + "\x1b[" + utils.Itoa(r0) + ";" + utils.Itoa(c0) + "H" + boxTL +
        OverlayRule(" "+title+" ", w+2) + boxTR)
    room := utils.Imax(0, w-2)
    cursorCol := c0 + 3
    if w == 1 {
        o.WriteString("\x1b[" + utils.Itoa(r0+1) + ";" + utils.Itoa(c0) + "H" + boxVL + " > " + boxVL)
    } else {
        var qp strings.Builder
        qlen := 0
        if cs == nil {
            qr := []rune(query)
            qtotal := len(qr)
            if qtotal > room {
                qr = qr[qtotal-room:]
            }
            qlen = len(qr)
            qp.WriteString(string(qr))
            cursorCol = c0 + 4 + utils.Imin(qtotal, room)
        } else {
            qb := query
            qtotal := len(qb)
            if qtotal > room {
                qb = qb[qtotal-room:]
            }
            qlen = len(qb)
            for i := 0; i < len(qb); i++ {
                qp.WriteString(Glyph(qb[i], cs))
            }
            cursorCol = c0 + 4 + utils.Imin(qtotal, room)
        }
        o.WriteString("\x1b[" + utils.Itoa(r0+1) + ";" + utils.Itoa(c0) + "H" + boxVL + " > " +
            qp.String() + utils.Repl(" ", utils.Imax(0, room-qlen)) + " " + boxVL)
    }
    o.WriteString("\x1b[" + utils.Itoa(r0+2) + ";" + utils.Itoa(c0) + "H" + boxML + utils.Repl(boxHL, w+2) + boxMR)
    for i := 0; i <= h-1; i++ {
        o.WriteString("\x1b[" + utils.Itoa(r0+3+i) + ";" + utils.Itoa(c0) + "H" + base + boxVL + " ")
        if top+i >= 1 && top+i <= len(items) {
            r := ""
            if top+i == sel {
                r = rev
            }
            o.WriteString(PickerItem(items[top+i-1], w, cs, r, base, hi))
        } else {
            o.WriteString(utils.Repl(" ", w))
        }
        o.WriteString(base + " " + boxVL)
    }
    o.WriteString("\x1b[" + utils.Itoa(r0+3+h) + ";" + utils.Itoa(c0) + "H" + boxBL +
        OverlayRule(foot, w+2) + boxBR + "\x1b[0m")
    Writes(o.String())
    Writes("\x1b[", utils.Itoa(r0+1), ";", utils.Itoa(cursorCol), "H")
    Flush()
    editor.Scr.Prev = make([]*string, editor.Scr.Rows)
    return h
}

// PickerItem is one item of a pick list, w columns.
func PickerItem(it PickItem, w int, cs *editor.Codec, rev, base, hi string) string {
    if w <= 0 {
        return ""
    }
    b0 := base[:len(base)-1]
    h0 := hi[:len(hi)-1]
    var o strings.Builder
    o.WriteString(b0 + rev + "m")
    lbl := it.Label + " "
    n := 0
    if utf8.ValidString(lbl) {
        for _, r := range lbl {
            if n >= w {
                break
            }
            o.WriteRune(r)
            n++
        }
    } else {
        for i := 0; i < len(lbl) && n < w; i++ {
            o.WriteByte(lbl[i])
            n++
        }
    }
    on := map[int]bool{}
    for _, p := range it.Pos {
        on[p] = true
    }
    s := it.Text
    hs := 0
    if len(it.Pos) > 0 && it.Pos[len(it.Pos)-1] > w-n {
        hs = utils.Imax(0, it.Pos[0]-10)
    }
    if cs != nil {
        for j := hs + 1; j <= len(s) && n < w; j++ {
            if on[j] {
                o.WriteString(h0 + rev + "m")
            } else {
                o.WriteString(b0 + rev + "m")
            }
            o.WriteString(Glyph(s[j-1], cs))
            n++
        }
    } else {
        nd := editor.Scr.Nondisp
        if nd == "" {
            nd = "\""
        }
        j := 0
        for i := 0; i < len(s) && n < w; {
            r, sz := utf8.DecodeRuneInString(s[i:])
            j++
            if j > hs {
                if on[j] {
                    o.WriteString(h0 + rev + "m")
                } else {
                    o.WriteString(b0 + rev + "m")
                }
                if (r == utf8.RuneError && sz == 1) || r < 32 || r == 127 || (r >= 0x80 && r <= 0x9F) {
                    o.WriteString(nd)
                } else {
                    o.WriteRune(r)
                }
                n++
            }
            i += sz
        }
    }
    o.WriteString(b0 + rev + "m" + utils.Repl(" ", utils.Imax(0, w-n)))
    return o.String()
}
