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

package main

import (
    "net/url"
    "os"
    "strings"
    "unicode/utf8"
)

// fileSpec is a file path and an optional 1-based cursor position.
type fileSpec struct {
    name   string
    line   int
    col    int
    hasPos bool
}

type cliOpts struct {
    prof   string
    noprof bool
    nosys  bool
    ro     bool // -readonly: the files opened read-only
    pick   bool
    remote bool   // --remote: the files sent to an editor running (remote.go)
    wait   bool   // --wait: ... and waited for until closed
    ver    bool   // -version: say the version, and nothing more
    help   bool   // -h, -help: say what the options are, and nothing more
    bad    string // what is wrong with the arguments ("" if nothing)
    specs  []fileSpec
    pend   *fileSpec
}

func pathExists(p string) bool {
    _, err := os.Stat(p)
    return err == nil
}

func parseUnsignedDigits(s string) (int, bool) {
    if len(s) == 0 || !allIn(csDigits, s) {
        return 0, false
    }
    return number(s)
}

// splitLineColSuffix splits name:line[:col] into the name and the place;
// false (s whole as the name) if s does not end in such numbers.
func splitLineColSuffix(s string) (fileSpec, bool) {
    last := strings.LastIndexByte(s, ':')
    if last <= 0 {
        return fileSpec{name: s}, false
    }
    n1, ok1 := parseUnsignedDigits(s[last+1:])
    if !ok1 {
        return fileSpec{name: s}, false
    }
    base1 := s[:last]
    c1 := fileSpec{name: base1, line: imax(1, n1), hasPos: true}
    var c2 fileSpec
    hasC2 := false
    if prev := strings.LastIndexByte(base1, ':'); prev > 0 {
        if n0, ok0 := parseUnsignedDigits(base1[prev+1:]); ok0 {
            base2 := base1[:prev]
            if base2 != "" {
                c2 = fileSpec{name: base2, line: imax(1, n0), col: imax(1, n1), hasPos: true}
                hasC2 = true
            }
        }
    }
    // Prefer an existing non-directory target before falling back.
    if hasC2 && pathExists(c2.name) && !isDir(c2.name) {
        return c2, true
    }
    if base1 != "" && pathExists(base1) && !isDir(base1) {
        return c1, true
    }
    if hasC2 && !isDir(c2.name) {
        return c2, true
    }
    if base1 != "" && !isDir(base1) {
        return c1, true
    }
    return fileSpec{name: s}, false
}

// splitFileLineCol parses file:line or file:line:col when s does not name
// an existing file or directory on disk.  A trailing ':' (from grep or
// compiler output) is accepted when the stripped path exists on disk.
func splitFileLineCol(s string) fileSpec {
    if s == "" || pathExists(s) {
        return fileSpec{name: s}
    }
    if strings.HasSuffix(s, ":") {
        if sp, ok := splitLineColSuffix(strings.TrimSuffix(s, ":")); ok && pathExists(sp.name) && !isDir(sp.name) {
            return sp
        }
        return fileSpec{name: s}
    }
    if sp, ok := splitLineColSuffix(s); ok {
        return sp
    }
    return fileSpec{name: s}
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
        return imax(1, l), imax(1, c), true
    }
    l, ok := parseUnsignedDigits(rest)
    if !ok {
        return 0, 0, false
    }
    return imax(1, l), 0, true
}

// parseCLIArgs parses iedit command-line options, +line[:col], and
// file[:line[:col]] operands.
func parseCLIArgs(args []string) (cliOpts, bool) {
    var o cliOpts
    endOpts := false
    seenFile := false
    var pend *fileSpec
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
                    o.bad = "-p needs the profile's name"
                    return o, false
                }
                o.prof = args[0]
                args = args[1:]
            case "-noprof":
                o.noprof = true
            case "-nosys":
                o.nosys = true
            case "-readonly":
                o.ro = true
            case "-pick":
                o.pick = true
            case "-remote":
                o.remote = true
            case "-wait":
                o.wait = true
            case "-version":
                o.ver = true
            case "-h", "-help":
                o.help = true
            case "--":
                endOpts = true
            default:
                o.bad = "unknown option " + typed
                return o, false
            }
            continue
        }
        if !endOpts && !(seenFile && pathExists(a)) {
            if l, c, ok := parsePlusPos(a); ok {
                pend = &fileSpec{line: l, col: c, hasPos: true}
                args = args[1:]
                continue
            }
        }
        args = args[1:]
        seenFile = true
        if o.pick {
            o.specs = append(o.specs, fileSpec{name: a})
            continue
        }
        sp := splitFileLineCol(a)
        if !sp.hasPos && pend != nil {
            sp.line, sp.col, sp.hasPos = pend.line, pend.col, true
        }
        pend = nil
        o.specs = append(o.specs, sp)
    }
    if !o.pick && pend != nil {
        if len(o.specs) > 0 {
            if !o.specs[len(o.specs)-1].hasPos {
                o.specs[len(o.specs)-1].line = pend.line
                o.specs[len(o.specs)-1].col = pend.col
                o.specs[len(o.specs)-1].hasPos = true
            }
            pend = nil
        }
    }
    o.pend = pend
    return o, true
}

// gotoFilePos moves view v to 1-based line and column (col <= 0 defaults
// to column 1), scrolling horizontally if needed and placing the cursor
// in the file area.
func gotoFilePos(v *View, line, col int) {
    if v == nil {
        return
    }
    if v.nl() == 0 {
        v.cur = tofl(v)
        v.colptr = imax(1, col)
        return
    }
    l := imax(firstl(v), imin(line, lastl(v)))
    v.cur = l
    c := imax(1, col)
    v.colptr = c
    if v.dataLen == 0 && scr.rows > 0 && scr.cols > 0 {
        layout(v, 0, 0, 0, 0, "")
    }
    showSpan(v, c, 1)
    v.cursor = dataCursor(v, l, c)
}

// splitDropWords splits text dropped on the terminal into its words, as a
// shell would: blanks separate them; quotes and backslashes keep them
// together.  False if a quote is not closed.
func splitDropWords(s string) ([]string, bool) {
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
func parseDropItem(tok string) (fileSpec, bool) {
    if tok == "" || strings.IndexByte(tok, 0) >= 0 {
        return fileSpec{}, false
    }
    if strings.HasPrefix(tok, "file://") || strings.HasPrefix(tok, "FILE://") {
        u, err := url.Parse(tok)
        if err != nil || !strings.EqualFold(u.Scheme, "file") || u.Path == "" {
            return fileSpec{}, false
        }
        if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
            return fileSpec{}, false
        }
        p := u.Path
        if strings.Trim(p, "/") == "" {
            return fileSpec{}, false
        }
        if pathExists(p) {
            return fileSpec{name: p}, true
        }
        return fileSpec{}, false
    }
    p := tok
    if strings.HasPrefix(p, "~/") {
        p = homePath(p)
    }
    // Require a slash so bare words matching files in the current directory
    // (such as "cmd" or "README.md") still paste as plain text.
    if !strings.Contains(p, "/") || strings.Trim(p, "/") == "" {
        return fileSpec{}, false
    }
    if pathExists(p) {
        return fileSpec{name: p}, true
    }
    sp := splitFileLineCol(p)
    if sp.hasPos && strings.Contains(sp.name, "/") && pathExists(sp.name) && !isDir(sp.name) {
        return sp, true
    }
    return fileSpec{}, false
}

// dropFiles reports whether pasted text s consists of one or more dropped
// existing file/directory paths or file:// URIs.
func dropFiles(s string) ([]fileSpec, bool) {
    if trimBoth(strings.Trim(s, "\r\n")) == "" {
        return nil, false
    }
    // 1. Line-separated paths or file:// URIs (handles unquoted spaces).
    var lines []string
    for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
        for _, sub := range strings.Split(line, "\r") {
            if trimBoth(sub) != "" {
                lines = append(lines, sub)
            }
        }
    }
    if len(lines) > 0 {
        var specs []fileSpec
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
            if ws, ok := splitDropWords(line); ok && len(ws) == 1 {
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
    if ws, ok := splitDropWords(s); ok && len(ws) > 0 {
        var specs []fileSpec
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

func openOneSpec(v *View, sp fileSpec) (string, bool) {
    return ieditOpenSpec(v, sp, formatDropSpec(sp), profOpt, nil, false, false, false, false)
}

// openDroppedFiles opens dropped file specs from view v, placing the
// first opened file in ringSwitch (with optional cursor target).
func openDroppedFiles(v *View, specs []fileSpec) (string, bool) {
    if len(specs) == 0 {
        return succeed()
    }
    if len(specs) == 1 {
        return openOneSpec(v, specs[0])
    }
    var files []fileSpec
    for _, sp := range specs {
        if !isDir(sp.name) {
            files = append(files, sp)
        }
    }
    if len(files) == 0 {
        return openOneSpec(v, specs[0])
    }
    cur := v
    var first *View
    var firstPos []int
    opened := 0
    for _, sp := range files {
        ringSwitch, ringSwitchPos = nil, nil
        res, ok := openOneSpec(cur, sp)
        if res == "CANCEL" {
            return res, ok
        }
        if ringSwitch != nil {
            opened++
            if first == nil {
                first, firstPos = ringSwitch, ringSwitchPos
            }
            cur = ringSwitch
        }
    }
    ringSwitch, ringSwitchPos = first, firstPos
    if first != nil && opened > 1 {
        msg(first, itoa(opened)+" files opened")
    }
    return succeed()
}

func formatDropSpec(sp fileSpec) string {
    s := sp.name
    if sp.hasPos {
        s += ":" + itoa(sp.line)
        if sp.col > 0 {
            s += ":" + itoa(sp.col)
        }
    }
    return s
}

// utf8FitTail is the end of UTF-8 text s that fits in w columns (with ...
// before it if cut), control characters left out.
func utf8FitTail(s string, w int) string {
    if w <= 0 {
        return ""
    }
    var clean []rune
    for len(s) > 0 {
        r, sz := utf8.DecodeRuneInString(s)
        if r == utf8.RuneError && sz == 1 || r < 32 || r == 127 {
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
    return string(clean) + repl(" ", w-len(clean))
}

// scrDropDraw draws the box that asks what to do with the files dropped
// (specs): open them, paste their names as text, or cancel.
func scrDropDraw(specs []fileSpec) {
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
    w = imax(1, imin(w, scr.cols-6))
    h := imax(1, imin(len(lines), scr.rows-4))
    r0 := imax(1, (scr.rows-(h+2))/2+1)
    c0 := imax(1, (scr.cols-(w+4))/2+1)
    attr := "\x1b[0;" + scr.bg + ";" + areaAttr(curView(), "OVERLAY", true) + "m"
    title := " Open dropped file "
    if len(specs) > 1 {
        title = " Open " + itoa(len(specs)) + " dropped files "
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
            shown[h-1] = "(+ " + itoa(len(lines)-h+1) + " more)"
        }
    }
    var o strings.Builder
    o.WriteString(attr + "\x1b[" + itoa(r0) + ";" + itoa(c0) + "H" + boxTL +
        scrOverlayRule(title, w+2) + boxTR)
    for i := 1; i <= h; i++ {
        l := ""
        if i <= len(shown) {
            l = shown[i-1]
        }
        o.WriteString("\x1b[" + itoa(r0+i) + ";" + itoa(c0) + "H" + boxVL + " " +
            utf8FitTail(l, w) + " " + boxVL)
    }
    o.WriteString("\x1b[" + itoa(r0+h+1) + ";" + itoa(c0) + "H" + boxBL +
        scrOverlayRule(foot, w+2) + boxBR + "\x1b[0m")
    writes(o.String())
    writes("\x1b[", itoa(r0+1), ";", itoa(c0+2), "H")
    flush()
    scr.prev = make([]*string, scr.rows)
}

// scrDropPrompt asks whether to open dropped file(s) or paste as text.
// Returns "OPEN", "PASTE", or "CANCEL".
func scrDropPrompt(specs []fileSpec) string {
    for {
        scrDropDraw(specs)
        switch readkeyPlain() {
        case "ENTER", "o", "O":
            scrInvalidate()
            return "OPEN"
        case "p", "P":
            scrInvalidate()
            return "PASTE"
        case "ESC", "C-L":
            scrInvalidate()
            return "CANCEL"
        case "RESIZE":
            scrGetsize()
            screensGeometry()
        }
    }
}
