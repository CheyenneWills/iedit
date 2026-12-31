// File position arguments (file:line[:col], +line[:col]) and terminal
// file drag-and-drop.
//
// Tools such as sublime_merge pass file:line:col (or +line[:col]).  A
// literal path that exists on disk is never split on ':'.
//
// Terminals deliver dragged files as bracketed paste containing file://
// URIs, shell-quoted/escaped paths, or newline-separated paths.  Outside
// file text lines the dropped files open immediately; while the cursor is
// on a file text line, the editor asks whether to open the file(s) or
// paste the text instead.
//
// Author: Cheyenne Wills (AI assisted by Gemini)

package screen

import (
    "net/url"
    "os"
    "strings"
    "unicode/utf8"

    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/utils"
)

type CliOpts struct {
    Prof   string
    Noprof bool
    Nosys  bool
    Ro     bool // -readonly: the files opened read-only
    Pick   bool
    Remote bool   // --remote: the files sent to an editor running (remote.go)
    Wait   bool   // --wait: ... and waited for until closed
    Ver    bool   // -version: say the version, and nothing more
    Help   bool   // -h, -help: say what the options are, and nothing more
    Bad    string // what is wrong with the arguments ("" if nothing)
    Specs  []editor.FileSpec
    Pend   *editor.FileSpec
}

func pathExists(p string) bool {
    _, err := os.Stat(p)
    return err == nil
}

func parseUnsignedDigits(s string) (int, bool) {
    if len(s) == 0 || !utils.AllIn(utils.CsDigits, s) {
        return 0, false
    }
    return editor.Number(s)
}

// splitLineColSuffix splits name:line[:col] into the name and the place;
// false (s whole as the name) if s does not end in such numbers.
func splitLineColSuffix(s string) (editor.FileSpec, bool) {
    last := strings.LastIndexByte(s, ':')
    if last <= 0 {
        return editor.FileSpec{Name: s}, false
    }
    n1, ok1 := parseUnsignedDigits(s[last+1:])
    if !ok1 {
        return editor.FileSpec{Name: s}, false
    }
    base1 := s[:last]
    c1 := editor.FileSpec{Name: base1, Line: utils.Imax(1, n1), HasPos: true}
    var c2 editor.FileSpec
    hasC2 := false
    if prev := strings.LastIndexByte(base1, ':'); prev > 0 {
        if n0, ok0 := parseUnsignedDigits(base1[prev+1:]); ok0 {
            base2 := base1[:prev]
            if base2 != "" {
                c2 = editor.FileSpec{Name: base2, Line: utils.Imax(1, n0), Col: utils.Imax(1, n1), HasPos: true}
                hasC2 = true
            }
        }
    }
    // Prefer an existing non-directory target before falling back.
    if hasC2 && pathExists(c2.Name) && !config.IsDir(c2.Name) {
        return c2, true
    }
    if base1 != "" && pathExists(base1) && !config.IsDir(base1) {
        return c1, true
    }
    if hasC2 && !config.IsDir(c2.Name) {
        return c2, true
    }
    if base1 != "" && !config.IsDir(base1) {
        return c1, true
    }
    return editor.FileSpec{Name: s}, false
}

// SplitFileLineCol parses file:line or file:line:col when s does not name
// an existing file or directory on disk.  A trailing ':' (from grep or
// compiler output) is accepted when the stripped path exists on disk.
func SplitFileLineCol(s string) editor.FileSpec {
    if s == "" || pathExists(s) {
        return editor.FileSpec{Name: s}
    }
    if strings.HasSuffix(s, ":") {
        if sp, ok := splitLineColSuffix(strings.TrimSuffix(s, ":")); ok && pathExists(sp.Name) && !config.IsDir(sp.Name) {
            return sp
        }
        return editor.FileSpec{Name: s}
    }
    if sp, ok := splitLineColSuffix(s); ok {
        return sp
    }
    return editor.FileSpec{Name: s}
}

// parsePlusPos parses +line or +line:col.
func parsePlusPos(s string) (int, int, bool) {
    if len(s) < 2 || s[0] != '+' {
        return 0, 0, false
    }
    rest := s[1:]
    if k := strings.IndexByte(rest, ':'); k >= 0 {
        l, ok1 := parseUnsignedDigits(rest[:k])
        c, ok2 := parseUnsignedDigits(rest[k+1:])
        if !ok1 || !ok2 {
            return 0, 0, false
        }
        return utils.Imax(1, l), utils.Imax(1, c), true
    }
    l, ok := parseUnsignedDigits(rest)
    if !ok {
        return 0, 0, false
    }
    return utils.Imax(1, l), 0, true
}

// ParseCLIArgs parses iedit command-line options, +line[:col], and
// file[:line[:col]] operands.
func ParseCLIArgs(args []string) (CliOpts, bool) {
    var o CliOpts
    endOpts := false
    seenFile := false
    var pend *editor.FileSpec
    for len(args) > 0 {
        a := args[0]
        if !endOpts && !seenFile && len(a) > 0 && a[0] == '-' {
            args = args[1:]
            typed := a
            if strings.HasPrefix(a, "--") && a != "--" {
                a = a[1:]
            }
            switch a {
            case "-p":
                if len(args) == 0 {
                    o.Bad = "-p needs the profile's name"
                    return o, false
                }
                o.Prof = args[0]
                args = args[1:]
            case "-noprof":
                o.Noprof = true
            case "-nosys":
                o.Nosys = true
            case "-readonly":
                o.Ro = true
            case "-pick":
                o.Pick = true
            case "-remote":
                o.Remote = true
            case "-wait":
                o.Wait = true
            case "-version":
                o.Ver = true
            case "-h", "-help":
                o.Help = true
            case "--":
                endOpts = true
            default:
                o.Bad = "unknown option " + typed
                return o, false
            }
            continue
        }
        if !endOpts && !(seenFile && pathExists(a)) {
            if l, c, ok := parsePlusPos(a); ok {
                pend = &editor.FileSpec{Line: l, Col: c, HasPos: true}
                args = args[1:]
                continue
            }
        }
        args = args[1:]
        seenFile = true
        if o.Pick {
            o.Specs = append(o.Specs, editor.FileSpec{Name: a})
            continue
        }
        sp := SplitFileLineCol(a)
        if !sp.HasPos && pend != nil {
            sp.Line, sp.Col, sp.HasPos = pend.Line, pend.Col, true
        }
        pend = nil
        o.Specs = append(o.Specs, sp)
    }
    if !o.Pick && pend != nil {
        if len(o.Specs) > 0 {
            if !o.Specs[len(o.Specs)-1].HasPos {
                o.Specs[len(o.Specs)-1].Line = pend.Line
                o.Specs[len(o.Specs)-1].Col = pend.Col
                o.Specs[len(o.Specs)-1].HasPos = true
            }
            pend = nil
        }
    }
    o.Pend = pend
    return o, true
}

// GotoFilePos moves view v to 1-based line and column (col <= 0 defaults
// to column 1), scrolling horizontally if needed and placing the cursor
// in the file area.
func GotoFilePos(v *editor.View, line, col int) {
    if v == nil {
        return
    }
    if v.Nl() == 0 {
        v.Cur = editor.Tofl(v)
        v.Colptr = utils.Imax(1, col)
        return
    }
    l := utils.Imax(editor.Firstl(v), utils.Imin(line, editor.Lastl(v)))
    v.Cur = l
    c := utils.Imax(1, col)
    v.Colptr = c
    if v.DataLen == 0 && editor.Scr.Rows > 0 && editor.Scr.Cols > 0 {
        Layout(v, 0, 0, 0, 0, "")
    }
    editor.ShowSpan(v, c, 1)
    v.Cursor = editor.DataCursor(v, l, c)
}

// SplitDropWords splits text dropped on the terminal into its words, as a
// shell would: blanks separate them; quotes and backslashes keep them
// together.  False if a quote is not closed.
func SplitDropWords(s string) ([]string, bool) {
    var out []string
    i := 0
    for i < len(s) {
        for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
            i++
        }
        if i >= len(s) {
            break
        }
        var b strings.Builder
        for i < len(s) && s[i] != ' ' && s[i] != '\t' && s[i] != '\r' && s[i] != '\n' {
            switch s[i] {
            case '\'':
                i++
                for i < len(s) && s[i] != '\'' {
                    b.WriteByte(s[i])
                    i++
                }
                if i >= len(s) {
                    return nil, false
                }
                i++
            case '"':
                i++
                for i < len(s) && s[i] != '"' {
                    if s[i] == '\\' && i+1 < len(s) && strings.IndexByte(`"$\`+"`", s[i+1]) >= 0 {
                        i++
                    }
                    b.WriteByte(s[i])
                    i++
                }
                if i >= len(s) {
                    return nil, false
                }
                i++
            case '\\':
                if i+1 >= len(s) {
                    return nil, false
                }
                i++
                b.WriteByte(s[i])
                i++
            default:
                b.WriteByte(s[i])
                i++
            }
        }
        out = append(out, b.String())
    }
    return out, true
}

// parseDropItem is one dropped word as a file to open: a path, a file://
// URL, or name:line[:col]; false if it is not a file name.
func parseDropItem(tok string) (editor.FileSpec, bool) {
    if tok == "" || strings.IndexByte(tok, 0) >= 0 {
        return editor.FileSpec{}, false
    }
    if strings.HasPrefix(tok, "file://") || strings.HasPrefix(tok, "FILE://") {
        u, err := url.Parse(tok)
        if err != nil || !strings.EqualFold(u.Scheme, "file") || u.Path == "" {
            return editor.FileSpec{}, false
        }
        if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
            return editor.FileSpec{}, false
        }
        p := u.Path
        if strings.Trim(p, "/") == "" {
            return editor.FileSpec{}, false
        }
        if pathExists(p) {
            return editor.FileSpec{Name: p}, true
        }
        return editor.FileSpec{}, false
    }
    p := tok
    if strings.HasPrefix(p, "~/") {
        p = config.HomePath(p)
    }
    // Require a slash so bare words matching files in the current directory
    // (such as "cmd" or "README.md") still paste as plain text.
    if !strings.Contains(p, "/") || strings.Trim(p, "/") == "" {
        return editor.FileSpec{}, false
    }
    if pathExists(p) {
        return editor.FileSpec{Name: p}, true
    }
    sp := SplitFileLineCol(p)
    if sp.HasPos && strings.Contains(sp.Name, "/") && pathExists(sp.Name) && !config.IsDir(sp.Name) {
        return sp, true
    }
    return editor.FileSpec{}, false
}

// DropFiles reports whether pasted text s consists of one or more dropped
// existing file/directory paths or file:// URIs.
func DropFiles(s string) ([]editor.FileSpec, bool) {
    if utils.TrimBoth(strings.Trim(s, "\r\n")) == "" {
        return nil, false
    }
    // 1. Line-separated paths or file:// URIs (handles unquoted spaces).
    var lines []string
    for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
        for _, sub := range strings.Split(line, "\r") {
            if utils.TrimBoth(sub) != "" {
                lines = append(lines, sub)
            }
        }
    }
    if len(lines) > 0 {
        var specs []editor.FileSpec
        allOK := true
        for _, line := range lines {
            if sp, ok := parseDropItem(line); ok {
                specs = append(specs, sp)
                continue
            }
            if sp, ok := parseDropItem(strings.Trim(line, " \t")); ok {
                specs = append(specs, sp)
                continue
            }
            if ws, ok := SplitDropWords(line); ok && len(ws) == 1 {
                if sp, ok := parseDropItem(ws[0]); ok {
                    specs = append(specs, sp)
                    continue
                }
            }
            allOK = false
            break
        }
        if allOK && len(specs) > 0 {
            return specs, true
        }
    }
    // 2. Multiple shell-quoted or backslash-escaped paths on a line.
    if ws, ok := SplitDropWords(s); ok && len(ws) > 0 {
        var specs []editor.FileSpec
        for _, w := range ws {
            sp, ok := parseDropItem(w)
            if !ok {
                return nil, false
            }
            specs = append(specs, sp)
        }
        return specs, true
    }
    return nil, false
}

func openOneSpec(v *editor.View, sp editor.FileSpec) (string, bool) {
    return IeditOpenSpec(v, sp, formatDropSpec(sp), editor.ProfOpt, nil, false, false, false, false)
}

// OpenDroppedFiles opens dropped file specs from view v, placing the
// first opened file in ringSwitch (with optional cursor target).
func OpenDroppedFiles(v *editor.View, specs []editor.FileSpec) (string, bool) {
    if len(specs) == 0 {
        return editor.Succeed()
    }
    if len(specs) == 1 {
        return openOneSpec(v, specs[0])
    }
    var files []editor.FileSpec
    for _, sp := range specs {
        if !config.IsDir(sp.Name) {
            files = append(files, sp)
        }
    }
    if len(files) == 0 {
        return openOneSpec(v, specs[0])
    }
    cur := v
    var first *editor.View
    var firstPos []int
    opened := 0
    for _, sp := range files {
        RingSwitch, RingSwitchPos = nil, nil
        res, ok := openOneSpec(cur, sp)
        if res == "CANCEL" {
            return res, ok
        }
        if RingSwitch != nil {
            opened++
            if first == nil {
                first, firstPos = RingSwitch, RingSwitchPos
            }
            cur = RingSwitch
        }
    }
    RingSwitch, RingSwitchPos = first, firstPos
    if first != nil && opened > 1 {
        editor.Msg(first, utils.Itoa(opened)+" files opened")
    }
    return editor.Succeed()
}

func formatDropSpec(sp editor.FileSpec) string {
    s := sp.Name
    if sp.HasPos {
        s += ":" + utils.Itoa(sp.Line)
        if sp.Col > 0 {
            s += ":" + utils.Itoa(sp.Col)
        }
    }
    return s
}

// Utf8FitTail is the end of UTF-8 text s that fits in w columns (with ...
// before it if cut), control characters left out.
func Utf8FitTail(s string, w int) string {
    if w <= 0 {
        return ""
    }
    var clean []rune
    for len(s) > 0 {
        r, sz := utf8.DecodeRuneInString(s)
        // (C1 controls too: some terminals take U+009B as an escape)
        if r == utf8.RuneError && sz == 1 || r < 32 || r >= 127 && r < 160 {
            clean = append(clean, '?')
        } else {
            clean = append(clean, r)
        }
        s = s[sz:]
    }
    if len(clean) > w {
        if w <= 3 {
            clean = clean[len(clean)-w:]
        } else {
            clean = append([]rune("..."), clean[len(clean)-(w-3):]...)
        }
    }
    return string(clean) + utils.Repl(" ", w-len(clean))
}

// DropDraw draws the box that asks what to do with the files dropped
// (specs): open them, paste their names as text, or cancel.
func DropDraw(specs []editor.FileSpec) {
    scrClearNow()
    w := 30
    var lines []string
    for _, sp := range specs {
        t := formatDropSpec(sp)
        lines = append(lines, t)
        if n := utf8Width(t); n > w {
            w = n
        }
    }
    w = utils.Imax(1, utils.Imin(w, editor.Scr.Cols-6))
    h := utils.Imax(1, utils.Imin(len(lines), editor.Scr.Rows-4))
    r0 := utils.Imax(1, (editor.Scr.Rows-(h+2))/2+1)
    c0 := utils.Imax(1, (editor.Scr.Cols-(w+4))/2+1)
    attr := "\x1b[0;" + editor.Scr.Bg + ";" + editor.AreaAttr(CurView(), "OVERLAY", true) + "m"
    title := " Open dropped file "
    if len(specs) > 1 {
        title = " Open " + utils.Itoa(len(specs)) + " dropped files "
    }
    foot := " O/Enter: open, P: paste as text, Esc: cancel "
    if utf8Width(foot) > w {
        foot = " O:open P:paste Esc "
        if utf8Width(foot) > w {
            foot = " O/P/Esc "
        }
    }
    shown := lines
    if len(lines) > h {
        shown = append([]string(nil), lines[:h]...)
        if h >= 1 {
            shown[h-1] = "(+ " + utils.Itoa(len(lines)-h+1) + " more)"
        }
    }
    var o strings.Builder
    o.WriteString(attr + "\x1b[" + utils.Itoa(r0) + ";" + utils.Itoa(c0) + "H" + boxTL +
        OverlayRule(title, w+2) + boxTR)
    for i := 1; i <= h; i++ {
        l := ""
        if i <= len(shown) {
            l = shown[i-1]
        }
        o.WriteString("\x1b[" + utils.Itoa(r0+i) + ";" + utils.Itoa(c0) + "H" + boxVL + " " +
            Utf8FitTail(l, w) + " " + boxVL)
    }
    o.WriteString("\x1b[" + utils.Itoa(r0+h+1) + ";" + utils.Itoa(c0) + "H" + boxBL +
        OverlayRule(foot, w+2) + boxBR + "\x1b[0m")
    Writes(o.String())
    Writes("\x1b[", utils.Itoa(r0+1), ";", utils.Itoa(c0+2), "H")
    Flush()
    editor.Scr.Prev = make([]*string, editor.Scr.Rows)
}

// scrDropPrompt asks whether to open dropped file(s) or paste as text.
// Returns "OPEN", "PASTE", or "CANCEL".
func scrDropPrompt(specs []editor.FileSpec) string {
    for {
        DropDraw(specs)
        switch readkeyPlain() {
        case "ENTER", "o", "O":
            Invalidate()
            return "OPEN"
        case "p", "P":
            Invalidate()
            return "PASTE"
        case "ESC", "C-L":
            Invalidate()
            return "CANCEL"
        case "RESIZE":
            Getsize()
            ScreensGeometry()
        }
    }
}
