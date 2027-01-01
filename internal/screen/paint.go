// Painting the screen, and overlays drawn over it.

package screen

import (
    "strings"
    "unicode/utf8"

    "iedit/internal/editor"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

// Paint brings the terminal up to date with the field contents.
func Paint() {
    if editor.Scr.Sig == nil || len(editor.Scr.Sig) != editor.Scr.Rows {
        editor.Scr.Sig = make([]*string, editor.Scr.Rows)
    }
    if len(editor.Scr.Prev) != editor.Scr.Rows {
        editor.Scr.Prev = make([]*string, editor.Scr.Rows)
    }
    // (what is drawn is shown at once, not as it comes -- synchronized
    // output, mode 2026, which a terminal that does not know it ignores --
    // with the cursor out of sight meanwhile; a clear asked for goes in
    // the same, so the screen is never seen blank)
    painting := false
    begin := func() {
        if !painting {
            painting = true
            Writes("\x1b[?2026h\x1b[?25l")
            if editor.Scr.ClearPending {
                editor.Scr.ClearPending = false
                Writes("\x1b[0;", editor.Scr.Bg, "m\x1b[2J")
            }
        }
    }
    if editor.Scr.ClearPending {
        begin()
    }
    rowf := make([][]*editor.Field, editor.Scr.Rows)
    sig := make([]string, editor.Scr.Rows)
    has := make([]bool, editor.Scr.Rows)
    g := utils.Itoa(editor.Scr.Cols) + "," + editor.Scr.Bg + "," + editor.Scr.Nondisp + "," + codecID(editor.Scr.Codec)
    for _, f := range editor.Scr.Fields {
        r := f.Row
        if r < 1 || r > editor.Scr.Rows {
            continue
        }
        rowf[r-1] = append(rowf[r-1], f)
        if !has[r-1] {
            sig[r-1] = g
            has[r-1] = true
        }
        tabs := ""
        if f.Tabs != nil {
            tabs = f.Tabs.Str()
        }
        var b strings.Builder
        b.WriteString("|" + utils.Itoa(f.Col) + "," + utils.Itoa(f.Len) + "," + f.Attr + "," + codecID(f.Cs) +
            "," + f.Glyph + "," + tabs + "," + f.Text)
        for _, x := range f.Runs {
            b.WriteString(";" + utils.Itoa(x.Off) + "," + utils.Itoa(x.N) + "," + x.Attr)
        }
        sig[r-1] += b.String()
    }
    for r := 1; r <= editor.Scr.Rows; r++ {
        if !has[r-1] {
            sig[r-1] = g
        }
        if editor.Scr.Sig[r-1] != nil && sig[r-1] == *editor.Scr.Sig[r-1] && editor.Scr.Prev[r-1] != nil {
            continue
        }
        s := sig[r-1]
        editor.Scr.Sig[r-1] = &s
        o := scrRow(r, rowf[r-1])
        if editor.Scr.Prev[r-1] == nil || o != *editor.Scr.Prev[r-1] {
            begin()
            Writes(o)
            editor.Scr.Prev[r-1] = &o
        }
    }
    m := "OVERTYPE"
    if editor.Scr.Insert {
        m = "INSERT"
    }
    shape := CursorSeq(m)
    if shape != editor.Scr.Shape {
        editor.Scr.Shape = shape
        Writes(shape)
    }
    Writes("\x1b[", utils.Itoa(editor.Scr.Crow), ";", utils.Itoa(editor.Scr.Ccol), "H")
    if painting {
        Writes("\x1b[?25h\x1b[?2026l")
    }
    Flush()
}

var scrPlain = utils.CsRange(32, 126)

// scrRow is the terminal text for row r, which holds the fields in fl.
func scrRow(r int, fl []*editor.Field) string {
    chars := []byte(utils.Repl(" ", editor.Scr.Cols))
    attrs := make([]string, editor.Scr.Cols+1)
    codecs := make([]*editor.Codec, editor.Scr.Cols+1)
    var glyphs []string
    for _, f := range fl {
        for i := 0; i < f.Len && f.Col+i <= editor.Scr.Cols; i++ {
            if f.Col+i >= 1 && i < len(f.Text) {
                chars[f.Col+i-1] = f.Text[i]
            }
        }
        // (a field may start left of the screen on a narrow one)
        if f.Attr != "" {
            for c := utils.Imax(f.Col, 1); c <= f.Col+f.Len-1 && c <= editor.Scr.Cols; c++ {
                attrs[c-1] = f.Attr
            }
        }
        for _, x := range f.Runs {
            for c := f.Col + x.Off - 1; c <= f.Col+x.Off+x.N-2; c++ {
                if c >= 1 && c <= editor.Scr.Cols {
                    attrs[c-1] = x.Attr
                }
            }
        }
        if f.Cs != nil {
            for c := utils.Imax(f.Col, 1); c <= f.Col+f.Len-1 && c <= editor.Scr.Cols; c++ {
                codecs[c-1] = f.Cs
            }
        }
        if f.Tabs != nil || f.Glyph != "" {
            if glyphs == nil {
                glyphs = make([]string, editor.Scr.Cols+1)
            }
            scrTabGlyphs(f, glyphs)
            if f.Glyph != "" && f.Col >= 1 && f.Col <= editor.Scr.Cols {
                glyphs[f.Col-1] = f.Glyph
            }
        }
    }
    var o strings.Builder
    o.WriteString("\x1b[" + utils.Itoa(r) + ";1H")
    i := 1
    last := "\x00none"
    for i <= editor.Scr.Cols {
        a := attrs[i-1]
        j := i + 1
        for j <= editor.Scr.Cols && attrs[j-1] == a {
            j++
        }
        if a != last {
            o.WriteString("\x1b[0;" + editor.Scr.Bg)
            if a != "" {
                o.WriteString(";" + a)
            }
            o.WriteString("m")
            last = a
        }
        for p := i; p < j; p++ {
            if glyphs != nil && glyphs[p-1] != "" {
                o.WriteString(glyphs[p-1])
                continue
            }
            c := chars[p-1]
            if scrPlain.Has(c) {
                o.WriteByte(c)
            } else {
                o.WriteString(Glyph(c, codecs[p-1]))
            }
        }
        i = j
    }
    return o.String()
}

// scrOverlay shows lines in a box over the screen, until Esc, Enter or
// Clear.
func scrOverlay(lines []string, cs *editor.Codec) {
    first := 1
    hs := 0
    // the search: what is sought, the line found (0: none), and what the
    // bottom edge says of it
    query, found, foot := "", 0, ""
    for {
        h := scrOverlayDrawHL(lines, cs, first, hs, "", foot, found)
        foot = ""
        n := utils.Imax(1, len(lines)-h+1)
        k := readkeyPlain()
        done := false
        // (a line found: shown, scrolled into view if need be)
        show := func(l int) {
            found = l
            if l < first || l > first+h-1 {
                first = l
            }
            foot = " /" + query + ": line " + utils.Itoa(l) + " of " + utils.Itoa(len(lines)) + " -- n, N: next, previous "
        }
        switch k { // (fixed keys: not the file's key map)
        case ":":
            // (HELP topic -- or the topic alone -- shows that help in the
            // box instead)
            q, ok := scrOverlayAsk(lines, cs, first, hs, found, ":")
            if !ok || utils.Trim(q) == "" || editor.Scr.OverlayHelp == nil {
                break
            }
            sc := utils.Scan(q)
            sc.Blanks()
            w := sc.UptoOrEnd(utils.CsBlank)
            if utils.Abbrev(utils.Upper(w), "HELP", 1) {
                sc.Blanks()
                q = sc.TabEnd()
            }
            if l, why := editor.Scr.OverlayHelp(q); why != "" {
                foot = " " + why + " "
            } else {
                lines, first, hs, query, found = l, 1, 0, "", 0
            }
        case "/":
            // (/ and Enter with nothing typed: the last search again, as
            // / alone is in XEDIT)
            q, ok := scrOverlayAsk(lines, cs, first, hs, found, "/")
            if q != "" {
                query = q
            }
            if ok && query != "" {
                if l, ok := overlayFind(lines, cs, query, utils.Imax(found, first-1), 1); ok {
                    show(l)
                } else {
                    found, foot = 0, " /"+query+": not found "
                }
            }
        case "n", "N":
            if query == "" {
                break
            }
            dir := 1
            if k == "N" {
                dir = -1
            }
            from := found
            if from == 0 {
                from = first - 1
            }
            if l, ok := overlayFind(lines, cs, query, from, dir); ok {
                show(l)
            } else {
                foot = " /" + query + ": not found "
            }
        case "ESC", "ENTER", "C-L":
            done = true
        case "LEFT":
            hs -= 10
        case "RIGHT":
            hs += 10
        default:
            first, _ = boxMove(k, first, h, n)
        }
        if done {
            break
        }
        first = utils.Imax(1, utils.Imin(first, n))
        hs = utils.Imax(0, hs)
    }
    Invalidate()
}

const (
    boxHL = "\xE2\x94\x80"
    boxVL = "\xE2\x94\x82"
    boxTL = "\xE2\x94\x8C"
    boxTR = "\xE2\x94\x90"
    boxBL = "\xE2\x94\x94"
    boxBR = "\xE2\x94\x98"
    boxML = "\xE2\x94\x9C"
    boxMR = "\xE2\x94\xA4"
)

// scrOverlayAsk reads what to search for (or, after :, a help topic) in
// the overlay's bottom edge, after prompt: Enter takes it, Esc cancels.
func scrOverlayAsk(lines []string, cs *editor.Codec, first, hs, found int, prompt string) (string, bool) {
    q := ""
    for {
        scrOverlayDrawHL(lines, cs, first, hs, "", " "+prompt+q+"_ ", found)
        k := readkeyPlain()
        switch k {
        case "ENTER":
            return q, true
        case "ESC", "C-L":
            return "", false
        case "BS":
            if q != "" {
                _, n := utf8.DecodeLastRuneInString(q)
                q = q[:len(q)-n]
            }
        default:
            if len(k) == 1 && k[0] >= 32 && k[0] < 127 || len(k) > 1 && k[0] >= 0xC2 && utf8.ValidString(k) {
                q += k
            }
        }
    }
}

// overlayFind is the next line (dir 1) or previous (-1) after line from
// that holds query, whatever its case, going round at the ends.
func overlayFind(lines []string, cs *editor.Codec, query string, from, dir int) (int, bool) {
    q := strings.ToLower(query)
    n := len(lines)
    for i := 1; i <= n; i++ {
        l := ((from-1+dir*i)%n+n)%n + 1
        if strings.Contains(strings.ToLower(overlayUTF8(cs, lines[l-1])), q) {
            return l, true
        }
    }
    return 0, false
}

// overlayUTF8 is overlay line s (in cs) in UTF-8.
func overlayUTF8(cs *editor.Codec, s string) string {
    if cs == nil {
        return s
    }
    switch cs.Kind {
    case "UTF8":
        return editor.EncodeLine(cs, s)
    case "LATIN1":
        var b strings.Builder
        for i := 0; i < len(s); i++ {
            b.WriteRune(rune(s[i]))
        }
        return b.String()
    }
    return s
}

// OverlayDraw draws the overlay box; returns the number of lines it
// shows.
func OverlayDraw(lines []string, cs *editor.Codec, first, hs int, title, foot string) int {
    return scrOverlayDrawHL(lines, cs, first, hs, title, foot, 0)
}

// scrOverlayDrawHL is scrOverlayDraw with line hl (if not 0) in the
// PICKMATCH color: a line a search found.
func scrOverlayDrawHL(lines []string, cs *editor.Codec, first, hs int, title, foot string, hl int) int {
    scrClearNow()
    w := 30
    for _, l := range lines {
        if len(l) > w {
            w = len(l)
        }
    }
    w = utils.Imax(1, utils.Imin(w, editor.Scr.Cols-6))
    h := utils.Imax(1, utils.Imin(len(lines), editor.Scr.Rows-4))
    r0 := utils.Imax(1, (editor.Scr.Rows-(h+2))/2+1)
    c0 := utils.Imax(1, (editor.Scr.Cols-(w+4))/2+1)
    attr := "\x1b[0;" + editor.Scr.Bg + ";" + editor.AreaAttr(CurView(), "OVERLAY", true) + "m"
    if title == "" {
        title = " Messages "
    }
    if foot == "" {
        // (the keys it takes, as much as there is room for)
        at := " " + utils.Itoa(first) + "-" + utils.Itoa(first+h-1) + " of " + utils.Itoa(len(lines))
        foot = at + " -- Esc close  / search  : help "
        if utf8Width(foot) > w {
            foot = at + " -- Esc to close "
        }
    }
    if utf8Width(foot) > w {
        foot = " Esc "
    }
    var o strings.Builder
    o.WriteString(attr + "\x1b[" + utils.Itoa(r0) + ";" + utils.Itoa(c0) + "H" + boxTL +
        OverlayRule(title, w+2) + boxTR)
    for i := 1; i <= h; i++ {
        l := ""
        if first+i-1 <= len(lines) {
            l = lines[first+i-2]
        }
        var body string
        if hl != 0 && first+i-1 == hl {
            mark := "\x1b[0;" + editor.Scr.Bg + ";" + editor.AreaAttr(CurView(), "PICKMATCH", true) + "m"
            body = mark + scrOverlayCut(l, hs, w, cs) + attr
        } else if editor.Scr.OverlayRuns != nil && l != "" {
            body = scrOverlayCutRuns(l, hs, w, cs, editor.Scr.OverlayRuns(l), attr)
        } else {
            body = scrOverlayCut(l, hs, w, cs)
        }
        o.WriteString("\x1b[" + utils.Itoa(r0+i) + ";" + utils.Itoa(c0) + "H" + boxVL + " " +
            body + " " + boxVL)
    }
    o.WriteString("\x1b[" + utils.Itoa(r0+h+1) + ";" + utils.Itoa(c0) + "H" + boxBL +
        OverlayRule(foot, w+2) + boxBR + "\x1b[0m")
    Writes(o.String())
    Writes("\x1b[", utils.Itoa(r0+1), ";", utils.Itoa(c0+2), "H")
    Flush()
    editor.Scr.Prev = make([]*string, editor.Scr.Rows)
    return h
}

// scrTabGlyphs draws the tabs of field f across their width.
func scrTabGlyphs(f *editor.Field, g []string) {
    const fill = "\xE2\x94\x80"
    const arrow = "\xE2\x86\x92"
    if f.Tabs == nil {
        return
    }
    for j := 1; j <= len(f.Text); j++ {
        if f.Tabs.Has(f.Text[j-1]) {
            c := f.Col + j - 1
            if c < 1 || c > editor.Scr.Cols {
                continue
            }
            if f.Text[j-1] == '\t' {
                g[c-1] = arrow
            } else {
                g[c-1] = fill
            }
        }
    }
}

func utf8Width(s string) int {
    if utf8.ValidString(s) {
        return utf8.RuneCountInString(s)
    }
    return len(s)
}

// OverlayRule is a horizontal rule n wide with text at its start.
func OverlayRule(text string, n int) string {
    if n <= 0 {
        return ""
    }
    // (a title too long for the box is cut, at a character's start)
    if !utf8.ValidString(text) {
        if len(text) > n {
            text = text[:n]
        }
        return text + utils.Repl(boxHL, utils.Imax(0, n-len(text)))
    }
    w := 0
    cut := len(text)
    for i := range text {
        if w >= n {
            cut = i
            break
        }
        w++
    }
    text = text[:cut]
    return text + utils.Repl(boxHL, utils.Imax(0, n-w))
}

// scrOverlayCut is columns hs+1 .. hs+w of line s, as terminal text padded
// to w.
func scrOverlayCut(s string, hs, w int, cs *editor.Codec) string {
    var o strings.Builder
    n := 0
    t := utils.From(s, hs+1)
    for i := 0; i < len(t); i++ {
        if n >= w {
            break
        }
        o.WriteString(Glyph(t[i], cs))
        n++
    }
    return o.String() + utils.Repl(" ", w-n)
}

// scrOverlayCutRuns is scrOverlayCut with runs rs (columns of s, their
// SET COLOR areas over OVERLAY's background) in their colors, base the
// box's own.
func scrOverlayCutRuns(s string, hs, w int, cs *editor.Codec, rs []editor.Run, base string) string {
    if len(rs) == 0 {
        return scrOverlayCut(s, hs, w, cs)
    }
    v := CurView()
    var o strings.Builder
    n := 0
    cur := ""
    for i := hs; i < len(s) && n < w; i++ {
        a := ""
        for _, r := range rs {
            if r.Off <= i+1 && i+1 < r.Off+r.N {
                a = r.Attr
                break
            }
        }
        if a != cur {
            if a == "" {
                o.WriteString(base)
            } else {
                o.WriteString("\x1b[0;" + editor.Scr.Bg + ";" + syntax.OverAttr(v, editor.ColorsOf(v)[a], "OVERLAY") + "m")
            }
            cur = a
        }
        o.WriteString(Glyph(s[i], cs))
        n++
    }
    if cur != "" {
        o.WriteString(base)
    }
    return o.String() + utils.Repl(" ", w-n)
}

// Glyph is what to send to the terminal for character c of a field.
func Glyph(c byte, cs *editor.Codec) string {
    if cs == nil {
        cs = editor.Scr.Codec
    }
    if scrPlain.Has(c) {
        return string([]byte{c})
    }
    nd := editor.Scr.Nondisp
    if nd == "" {
        nd = "\""
    }
    if c == '\t' || c == 0xFF && (cs == nil || !cs.Ff) {
        return " "
    }
    if c >= 128 && cs != nil {
        if g, ok := editor.CodecGlyph(cs, c); ok {
            return g
        }
    }
    return nd
}
