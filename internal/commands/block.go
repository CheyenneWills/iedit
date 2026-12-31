// Marked blocks, the clipboard, TAG and SET HIGHLIGHT.
//
// A block is a run of lines (LINE), of characters from one place in the
// file to another (STREAM), or a rectangle of columns on a run of lines
// (BOX).  There is one block, in one file.  Its ends are kept in the
// file's marks (BLOCK1, BLOCK2), so they move with the lines.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package commands

import (
    "encoding/base64"
    "os"
    "strings"

    "iedit/internal/editor"
    screenpkg "iedit/internal/screen"
    "iedit/internal/utils"
)

// MBlock is the marked block.
type MBlock struct {
    Fd     *editor.FData
    View   *editor.View
    Kind   string // "LINE", "STREAM" or "BOX"
    C1, C2 int    // STREAM, BOX: the columns of its ends (0: none)
}

// Clip is the clipboard.
type Clip struct {
    Kind  string
    Lines []string // UTF-8, tabs as tabs
}

// Pasted is what pasteLines last put in.
type Pasted struct {
    kind           string
    l1, C1, l2, C2 int
}

var (
    Blk        *MBlock
    Clipboard  *Clip
    LastPasted *Pasted
)

// blockEnds is the marked block's ends in file order: [l1, c1, l2, c2].
func blockEnds() ([4]int, bool) { return BlockEndsIn(nil) }

// BlockEndsIn is the marked block's first line and column and last line and
// column, if there is a block (in file fd, unless fd is nil); a block whose
// lines have gone is unmarked.
func BlockEndsIn(fd *editor.FData) ([4]int, bool) {
    if Blk == nil || (fd != nil && Blk.Fd != fd) {
        return [4]int{}, false
    }
    m := Blk.View.Marks
    l1, ok := m["BLOCK1"]
    if !ok {
        Blk = nil
        return [4]int{}, false
    }
    l2, ok := m["BLOCK2"]
    if !ok {
        Blk = nil
        return [4]int{}, false
    }
    c1, c2 := Blk.C1, Blk.C2
    if Blk.Kind == "BOX" {
        if l2 < l1 {
            l1, l2 = l2, l1
        }
        if c2 < c1 {
            c1, c2 = c2, c1
        }
    } else if l2 < l1 || (l1 == l2 && Blk.Kind == "STREAM" && c2 != 0 && c1 != 0 && c2 < c1) {
        l1, l2 = l2, l1
        c1, c2 = c2, c1
    }
    return [4]int{l1, c1, l2, c2}, true
}

// CmdMark: MARK Line|Stream|Box [operands] -- an end of the block at the
// cursor, or with operands the whole block (markLines, markStream,
// markBox).
func CmdMark(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    a, _ := sc.Many(utils.CsLetters)
    a = utils.Upper(a)
    sc.Blanks()
    var kind string
    switch {
    case a == "" || utils.Abbrev(a, "LINE", 1):
        kind = "LINE"
    case utils.Abbrev(a, "STREAM", 1):
        kind = "STREAM"
    case utils.Abbrev(a, "BOX", 1):
        kind = "BOX"
    default:
        return editor.BadOperand(v, s)
    }
    if !sc.AtEnd() {
        switch kind {
        case "LINE":
            return markLines(v, sc)
        case "STREAM":
            return markStream(v, sc.Rest())
        }
        return markBox(v, sc)
    }
    l := v.Cur
    if v.Aidpos != nil {
        l = v.Aidpos[0]
    }
    if !(editor.Firstl(v) <= l && l <= editor.Lastl(v)) {
        return editor.Emsg(v, "No line to mark")
    }
    c := 0
    if kind != "LINE" {
        c = v.Colptr
        if v.Aidpos != nil && v.Aidpos[1] != 0 {
            c = v.Aidpos[1]
        }
    }
    if Blk != nil && Blk.Fd == v.Fd && Blk.Kind == kind {
        if _, ok := BlockEndsIn(v.Fd); ok {
            Blk.View.Marks["BLOCK2"] = l
            Blk.C2 = c
            return editor.Succeed()
        }
    }
    SetBlock(v, kind, l, c, l, c)
    return editor.Succeed()
}

// markRange is the lines of target t from the current line, as DELETE
// takes them, or fails with a message if there are none.
func markRange(v *editor.View, t *editor.Target) (int, int, bool) {
    rg, ok := editor.RangeOf(v, t)
    if !ok {
        return 0, 0, false
    }
    if rg.First > rg.Last {
        editor.Emsg(v, "No line to mark")
        return 0, 0, false
    }
    return rg.First, rg.Last, true
}

// markLines: MARK Line target -- the lines from the current line up to
// the target (not including it), as DELETE target takes them.
func markLines(v *editor.View, sc *utils.Scanner) (string, bool) {
    t, ok := editor.TgtOptional(v, sc)
    if !ok {
        return editor.Failed()
    }
    l1, l2, ok := markRange(v, t)
    if !ok {
        return editor.Failed()
    }
    SetBlock(v, "LINE", l1, 0, l2, 0)
    return editor.Succeed()
}

// markCols is the columns from the column pointer up to column target
// s (not including it), in order, and the line the target is on.  As in
// SPLIT and JOIN, CURSOR is where the cursor is.
func markCols(v *editor.View, s string) (int, int, int, bool) {
    var l, e int
    if w := utils.Upper(utils.Trim(s)); len(w) >= 3 && utils.Abbrev(w, "CURSOR", 3) {
        p, ok := cursorPos(v)
        if !ok {
            return 0, 0, 0, false
        }
        l, e = p[0], p[1]
    } else {
        var ok bool
        if l, e, ok = colTargetLine(v, s, false); !ok {
            return 0, 0, 0, false
        }
    }
    // (a target before the column pointer -- on an earlier line, or
    // left of it on this one -- is the start)
    c1, c2 := v.Colptr, e-1
    if l < v.Cur || l == v.Cur && e < v.Colptr {
        c1, c2 = e, v.Colptr-1
    }
    return l, utils.Imax(c1, 1), c2, true
}

// markStream: MARK Stream coltarget -- the characters from the column
// pointer up to the column target (not including it), which with
// STREAM ON may be on another line, as CDELETE takes them.
func markStream(v *editor.View, s string) (string, bool) {
    if _, ok := curText(v); !ok {
        return editor.Failed()
    }
    l, c1, c2, ok := markCols(v, s)
    if !ok {
        return editor.Failed()
    }
    switch {
    case l > v.Cur:
        if c2 < 1 { // (the target at the start of its line)
            l, c2 = l-1, utils.Imax(len(v.Lt(l-1)), 1)
        }
        SetBlock(v, "STREAM", v.Cur, v.Colptr, l, c2)
    case l < v.Cur:
        if v.Colptr-1 < 1 {
            return editor.Emsg(v, "Nothing to mark")
        }
        SetBlock(v, "STREAM", l, c1, v.Cur, v.Colptr-1)
    default:
        if c2 < c1 {
            return editor.Emsg(v, "Nothing to mark")
        }
        SetBlock(v, "STREAM", v.Cur, c1, v.Cur, c2)
    }
    return editor.Succeed()
}

// markBox: MARK Box target [coltarget] -- the lines of the target, as
// MARK Line takes them, and the columns from the column pointer up to
// the column target (not including it; the column pointer's alone if
// there is none).
func markBox(v *editor.View, sc *utils.Scanner) (string, bool) {
    t, ok := editor.TgtScan(sc)
    if !ok {
        return editor.Emsg(v, editor.TgtError)
    }
    sc.Blanks()
    c1, c2 := v.Colptr, v.Colptr
    if !sc.AtEnd() {
        if _, c1, c2, ok = markCols(v, sc.Rest()); !ok {
            return editor.Failed()
        }
        if c2 < c1 {
            return editor.Emsg(v, "Nothing to mark")
        }
    }
    if editor.TooFar(v, c2) {
        return editor.Failed()
    }
    l1, l2, ok := markRange(v, t)
    if !ok {
        return editor.Failed()
    }
    SetBlock(v, "BOX", l1, utils.Imax(c1, 1), l2, c2)
    return editor.Succeed()
}

// SetBlock marks a block of kind from line l1 column c1 to l2 c2.
func SetBlock(v *editor.View, kind string, l1, c1, l2, c2 int) {
    ResetBlock()
    Blk = &MBlock{v.Fd, v, kind, c1, c2}
    v.Marks["BLOCK1"] = l1
    v.Marks["BLOCK2"] = l2
}

// BlockForget unmarks the block if it is in file fd (as fd is closed).
func BlockForget(fd *editor.FData) {
    if Blk != nil && Blk.View != nil && Blk.View.Fd == fd {
        ResetBlock()
    }
}

func ResetBlock() (string, bool) {
    if Blk != nil {
        delete(Blk.View.Marks, "BLOCK1")
        delete(Blk.View.Marks, "BLOCK2")
    }
    Blk = nil
    return editor.Succeed()
}

// blockCols is the columns of line l in the block (last 0: to the end).
func blockCols(v *editor.View, l int) (int, int, bool) {
    e, ok := BlockEndsIn(v.Fd)
    if !ok || !(e[0] <= l && l <= e[2]) {
        return 0, 0, false
    }
    switch Blk.Kind {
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

// BlockRuns is color runs for the block on the part of line l a field
// shows.
func BlockRuns(v *editor.View, l, col, ln int) []editor.Run {
    b1, b2, ok := blockCols(v, l)
    if !ok {
        return nil
    }
    a := utils.Imax(b1, col)
    b := col + ln
    if b2 != 0 {
        b = utils.Imin(b2+1, col+ln)
    }
    if a >= b {
        return nil
    }
    ar := "BLOCK"
    if l == v.Cur {
        ar = "CBLOCK"
    }
    return []editor.Run{{Off: a - col + 1, N: b - a, Attr: editor.AreaAttr(v, ar, false)}}
}

// The clipboard

// CmdClipboard: CLIPboard COpy | CUt | Paste.
func CmdClipboard(v *editor.View, s string) (string, bool) {
    a := utils.Upper(utils.TrimBoth(s))
    if a == "" {
        return editor.MissingOperand(v)
    }
    if utils.Abbrev(a, "COPY", 2) {
        return clipCopyUnmark(v)
    }
    if utils.Abbrev(a, "CUT", 2) {
        if _, ok := clipCopy(v); !ok {
            return editor.Failed()
        }
        return BlockDelete(v, false)
    }
    if utils.Abbrev(a, "PASTE", 1) {
        kind, lines, why, ok := ClipTake()
        if !ok {
            return editor.EmsgUTF8(v, why)
        }
        return PasteLines(v, kind, lines, false)
    }
    // (else SET CLIPBOARD's operands)
    return SetClipboard(v, s)
}

// BlockLines is the marked block's text, as UTF-8 lines.
func BlockLines() ([]string, bool) {
    e, ok := blockEnds()
    if !ok {
        return nil, false
    }
    bv := Blk.View
    var lines []string
    for l := e[0]; l <= e[2]; l++ {
        line := bv.Lt(l)
        b1, b2, _ := blockCols(bv, l)
        if Blk.Kind == "BOX" {
            line = utils.Left(utils.From(editor.UntabAt(Blk.View, editor.UntabAt(Blk.View, line, b1), b2+1), b1), b2-b1+1)
        } else {
            line = editor.UntabAt(Blk.View, line, b1)
            if b2 != 0 {
                line = editor.UntabAt(Blk.View, line, b2+1)
            }
            end := 0
            if b2 != 0 {
                end = b2 + 1
            }
            if x, ok := utils.SubOK(line, b1, end); ok {
                line = x
            } else {
                line = utils.From(line, b1)
            }
        }
        lines = append(lines, editor.ToUTF8(bv, line))
    }
    return lines, true
}

// clipCopyUnmark: CLIPBOARD COPY -- the block copied, then unmarked.
func clipCopyUnmark(v *editor.View) (string, bool) {
    if _, ok := clipCopy(v); !ok {
        return editor.Failed()
    }
    return ResetBlock()
}

// clipCopy puts the block on the clipboard (the editor's own, and as
// SET CLIPBOARD says: clip.go).
func clipCopy(v *editor.View) (string, bool) {
    if _, ok := BlockEndsIn(v.Fd); !ok {
        return editor.Emsg(v, "No marked block in this file")
    }
    lines, _ := BlockLines()
    m, ok := ClipPut(Blk.Kind, lines)
    if !ok {
        return editor.EmsgUTF8(v, m)
    }
    editor.Msg(v, m)
    return editor.Succeed()
}

// osc52 hands lines to the terminal for its clipboard.
func osc52(lines []string) {
    if editor.Scr.Stty == "" {
        return
    }
    screenpkg.Writes(Osc52Seq(strings.Join(lines, "\n"), os.Getenv("TMUX") != "", os.Getenv("STY") != ""))
    screenpkg.Flush()
}

// Osc52Seq is what sets the terminal's clipboard to s (OSC 52): inside
// tmux, both as it is (taken with tmux's set-clipboard on) and passed
// through (with allow-passthrough on, or before tmux 3.3); inside GNU
// screen, passed through in pieces short enough for it.
func Osc52Seq(s string, tmux, screen bool) string {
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

// BlockDelete deletes the block's text.
func BlockDelete(v *editor.View, quiet bool) (string, bool) {
    if editor.RefuseReadonly(v) {
        return editor.Failed()
    }
    e, ok := BlockEndsIn(v.Fd)
    if !ok {
        return editor.Emsg(v, "No marked block in this file")
    }
    switch Blk.Kind {
    case "LINE":
        ResetBlock()
        if quiet {
            editor.DeleteLines(v, e[0], e[2]-e[0]+1) // (MOVE BLOCK's: moved, not deleted)
        } else {
            editor.DeleteSaved(v, e[0], e[2]-e[0]+1) // (whole lines: RECOVER's, as DELETE's)
        }
    case "BOX":
        ResetBlock()
        for l := e[0]; l <= e[2]; l++ {
            text := editor.UntabAt(v, editor.UntabAt(v, v.Lt(l), e[1]), e[3]+1)
            if len(text) >= e[1] {
                editor.ReplaceLine(v, l, utils.Sub(text, 1, e[1])+utils.From(text, e[3]+1))
            }
        }
    default:
        t1 := editor.UntabAt(v, v.Lt(e[0]), e[1])
        first, ok := utils.SubOK(t1, 1, e[1])
        if !ok {
            first = t1
        }
        last := ""
        if e[3] != 0 {
            last = utils.From(editor.UntabAt(v, v.Lt(e[2]), e[3]+1), e[3]+1)
        }
        ResetBlock()
        editor.ReplaceLine(v, e[0], first+last)
        if e[2] > e[0] {
            editor.DeleteLines(v, e[0]+1, e[2]-e[0])
        }
        v.Cur = e[0]
    }
    v.Fd.Alt++
    if !quiet {
        editor.Msg(v, "Block deleted")
    }
    return editor.Succeed()
}

// PasteLines puts lines (UTF-8) into the file at the cursor.
func PasteLines(v *editor.View, kind string, lines []string, quiet bool) (string, bool) {
    if editor.RefuseReadonly(v) {
        return editor.Failed()
    }
    LastPasted = nil
    var nw []string
    for _, x := range lines {
        t, ok := editor.FromUTF8(v, x)
        if !ok {
            return editor.Emsg(v, "Too many different characters for this file")
        }
        nw = append(nw, t)
    }
    if v.Bykey && v.Aidfld != nil && v.Aidfld.Id.Kind == editor.FkCmd {
        c := 1
        if v.Aidscr != nil {
            c = v.Aidscr[1] - v.Aidfld.Col + 1
        }
        n0 := ""
        if len(nw) > 0 {
            n0 = nw[0]
        }
        v.Cmdtext = utils.Left(v.Cmdtext, c-1) + n0 + utils.From(v.Cmdtext, c)
        v.Cursor = editor.FieldCursor(editor.Fid(editor.FkCmd), c+len(n0))
        return editor.Succeed()
    }
    if kind == "BOX" {
        return PasteBox(v, nw, quiet)
    }
    l := v.Cur
    if v.Aidpos != nil {
        l = v.Aidpos[0]
    }
    l = utils.Imax(editor.Tofl(v), utils.Imin(l, editor.Lastl(v)))
    if kind == "LINE" || v.Aidpos == nil || v.Aidpos[1] == 0 || l == editor.Tofl(v) {
        editor.InsertLines(v, l, nw, nil)
        v.Cur = l + len(nw)
        LastPasted = &Pasted{"LINE", l + 1, 0, l + len(nw), 0}
    } else {
        c := v.Aidpos[1]
        whole := editor.UntabAt(v, v.Lt(l), c) // (not inside a tab)
        text := utils.Left(whole, c-1)
        tail := utils.From(whole, c)
        n := len(nw)
        // (each line as TRUNC and SPILL have it, as a BOX paste is)
        cut := false
        if n == 1 {
            _, _, cut = editor.FitLine(v, l, text+nw[0]+tail)
            v.Cursor = editor.DataCursor(v, l, c+len(nw[0]))
            LastPasted = &Pasted{"STREAM", l, c, l, utils.Imax(c, c+len(nw[0])-1)}
        } else {
            editor.ReplaceLine(v, l, text+nw[0])
            rest := append(append([]string(nil), nw[1:n-1]...), nw[n-1]+tail)
            editor.InsertLines(v, l, rest, nil)
            // (from the last up: what spills from a line goes after it)
            above := 0 // (lines added above the last pasted one)
            for i := l + n - 1; i >= l; i-- {
                _, a, c1 := editor.FitLine(v, i, v.Lt(i))
                cut = cut || c1
                if i < l+n-1 {
                    above += a
                }
            }
            last := l + n - 1 + above
            v.Cur = last
            v.Cursor = editor.DataCursor(v, last, len(nw[n-1])+1)
            LastPasted = &Pasted{"STREAM", l, c, last, utils.Imax(1, len(nw[n-1]))}
        }
        if cut {
            editor.Msg(v, "Truncated")
        }
    }
    v.Fd.Alt++
    if !quiet {
        editor.Msg(v, utils.Itoa(len(nw))+" line(s) pasted")
    }
    return editor.Succeed()
}

// PasteBox puts the BOX lines nw in at the cursor.
func PasteBox(v *editor.View, nw []string, quiet bool) (string, bool) {
    if editor.RefuseReadonly(v) {
        return editor.Failed()
    }
    if len(nw) == 0 {
        return editor.Succeed()
    }
    l := v.Cur
    if v.Aidpos != nil {
        l = v.Aidpos[0]
    }
    l = utils.Imax(editor.Firstl(v), l)
    c := 1
    if v.Aidpos != nil && v.Aidpos[1] != 0 {
        c = v.Aidpos[1]
    }
    row := l
    cut := false
    w := len(editor.TabExpandAt(v, nw[0], c))
    for i := 0; i < len(nw); i++ {
        if row > editor.Lastl(v) {
            editor.InsertLines(v, editor.Lastl(v), []string{""}, nil)
        }
        seg := editor.TabExpandAt(v, nw[i], c)
        text := editor.UntabAt(v, v.Lt(row), c)
        tail := utils.From(text, c)
        t := utils.Left(text, c-1) + seg + tail
        if tail == "" {
            t = utils.Trim(t)
        }
        _, added, c1 := editor.FitLine(v, row, t)
        cut = cut || c1
        row += 1 + added
    }
    v.Cursor = editor.DataCursor(v, l, c)
    LastPasted = &Pasted{"BOX", l, c, row - 1, utils.Imax(c, c+w-1)}
    v.Fd.Alt++
    if cut {
        editor.Msg(v, "Truncated")
    }
    if !quiet {
        editor.Msg(v, utils.Itoa(len(nw))+" line(s) pasted")
    }
    return editor.Succeed()
}

// markDrag: a mouse drag from screen row r1, column c1 to r2, c2: mark a
// block.
func markDrag(v *editor.View, r1, c1, r2, c2 int, box bool) {
    l1, x1, ok := dragPos(v, r1, c1)
    if !ok {
        return
    }
    l2, x2, ok := dragPos(v, r2, c2)
    if !ok {
        return
    }
    if x1 == 0 || x2 == 0 {
        SetBlock(v, "LINE", l1, 0, l2, 0)
        return
    }
    k := "STREAM"
    if box {
        k = "BOX"
    }
    SetBlock(v, k, l1, x1, l2, x2)
}

// dragPos is the file line and column (0 in the prefix area) at screen
// row r, column c.
func dragPos(v *editor.View, r, c int) (int, int, bool) {
    f, off, ok := screenpkg.FieldAt(r, c)
    if !ok {
        return 0, 0, false
    }
    id := f.Id
    if id.Has < 2 || id.Kind == editor.FkReserved {
        return 0, 0, false
    }
    l := id.L
    if !(editor.Firstl(v) <= l && l <= editor.Lastl(v)) {
        return 0, 0, false
    }
    switch id.Kind {
    case editor.FkData:
        st := v.VerifyL + v.Hshift
        if id.Has >= 3 {
            st = id.Col
        }
        return l, st + off - 1, true
    case editor.FkPrefix:
        return l, 0, true
    }
    return 0, 0, false
}

// PasteText inserts the terminal's paste.
func PasteText(v *editor.View, s string) {
    var lines []string
    sc := utils.Scan(s)
    for !sc.AtEnd() {
        lines = append(lines, sc.UptoOrEnd(utils.Cs("\r\n")))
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
    PasteLines(v, "STREAM", lines, false)
}

// Commands on the block

// BlockOperand: if s is BLOCK [...], what follows BLOCK.
func BlockOperand(s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    w, _ := sc.Many(utils.CsLetters)
    if utils.Upper(w) == "BLOCK" && (sc.AtEnd() || sc.Peek() == ' ') {
        sc.Blanks()
        return utils.TrimBoth(sc.TabEnd()), true
    }
    return "", false
}

// BlockCopy: COPY BLOCK [RESET], MOVE BLOCK [RESET].
func BlockCopy(v *editor.View, s, which string) (string, bool) {
    if editor.RefuseReadonly(v) {
        return editor.Failed()
    }
    reset := false
    if s == "" {
    } else if utils.Abbrev(utils.Upper(s), "RESET", 5) {
        reset = true
    } else {
        return editor.BadOperand(v, s)
    }
    e, ok := blockEnds()
    if !ok {
        return editor.Emsg(v, "No marked block")
    }
    bv := Blk.View
    kind := Blk.Kind
    lines, _ := BlockLines()
    at := v.Aidpos
    bykey := v.Bykey
    if at != nil {
        v.Aidpos = []int{at[0], at[1]}
    } else {
        v.Aidpos = []int{v.Cur, v.Colptr}
    }
    if which == "MOVE" {
        if bv.Fd == v.Fd {
            d, ok := BlockDest(e, kind, v.Aidpos, len(lines))
            if !ok {
                v.Aidpos = at
                return editor.Emsg(v, "The cursor is in the block")
            }
            v.Aidpos = d
            BlockDelete(v, true)
        } else {
            // (a move stays in its file -- any view of it -- as a prefix
            // M does; COPY BLOCK copies into another)
            v.Aidpos = at
            return editor.Emsg(v, "MOVE BLOCK moves within the block's file; COPY BLOCK copies it to another")
        }
    }
    v.Bykey = false
    if _, ok := PasteLines(v, kind, lines, true); !ok {
        v.Aidpos = at
        v.Bykey = bykey
        return editor.Failed()
    }
    v.Aidpos = at
    v.Bykey = bykey
    ResetBlock()
    if !reset && LastPasted != nil {
        SetBlock(v, LastPasted.kind, LastPasted.l1, LastPasted.C1, LastPasted.l2, LastPasted.C2)
    }
    w := "copied"
    if which == "MOVE" {
        w = "moved"
    }
    editor.Msg(v, "Block "+w)
    return editor.Succeed()
}

// BlockDest is where text put in at at goes once the block has been
// deleted from the same file, or fails if at is inside the block.
func BlockDest(e [4]int, kind string, at []int, h int) ([]int, bool) {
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
            // (an end at column 0: the whole of its line is the block's)
            if e[3] == 0 {
                e[3] = editor.MAX_COLUMN + 1
            }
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
func blockApplyF(v *editor.View, pad bool, f func(string) string) (string, bool) {
    e, ok := BlockEndsIn(v.Fd)
    if !ok {
        return editor.Emsg(v, "No marked block in this file")
    }
    n := 0
    for l := e[0]; l <= e[2]; l++ {
        b1, b2, _ := blockCols(v, l)
        text := v.Lt(l)
        first := b1
        last := b2
        if last == 0 {
            last = len(text)
        }
        if pad {
            text = utils.Left(text, utils.Imax(len(text), last))
        }
        text = editor.UntabAt(v, editor.UntabAt(v, text, first), last+1)
        last = utils.Imin(last, len(text))
        if first > last {
            continue
        }
        if editor.ReplaceLine(v, l, utils.Sub(text, 1, first)+f(utils.Sub(text, first, last+1))+utils.From(text, last+1)) {
            n++
        }
    }
    if n > 0 {
        v.Fd.Alt++
    }
    return editor.Succeed()
}

// blockApply: UPPERCAS BLOCK and LOWERCAS BLOCK.
func blockApply(v *editor.View, fn func(string) string) (string, bool) {
    return blockApplyF(v, false, fn)
}

// CmdFillbox: FILLbox [c].
func CmdFillbox(v *editor.View, s string) (string, bool) {
    c := utils.TrimBoth(s)
    if c == "" {
        c = " "
    }
    if len(c) > 1 {
        return editor.BadOperand(v, s)
    }
    return blockApplyF(v, true, func(x string) string { return utils.Repl(c, len(x)) })
}

// blockShift: SHIFT Left|Right n BLOCK.
func blockShift(v *editor.View, n int, dir string) (string, bool) {
    e, ok := BlockEndsIn(v.Fd)
    if !ok {
        return editor.Emsg(v, "No marked block in this file")
    }
    if n == 0 {
        return editor.Succeed()
    }
    if Blk.Kind == "BOX" {
        return blockApplyF(v, true, func(s string) string {
            // (a tab in the box made blanks first: shifted part way,
            // its fillers would be left without it, and the box narrow)
            s = editor.UntabAll(v, s)
            if dir == "<" {
                return utils.Left(utils.From(s, n+1), len(s))
            }
            return utils.Left(utils.Repl(" ", n)+s, len(s))
        })
    }
    changed, cut := false, false
    for l, last := e[0], e[2]; l <= last; l++ {
        chg, a, c := editor.FitLine(v, l, ShiftLine(v, v.Lt(l), n, dir))
        changed = changed || chg
        l += a
        last += a
        cut = cut || c
    }
    if cut {
        editor.Msg(v, "Truncated")
    }
    if changed {
        v.Fd.Alt++
    }
    return editor.Succeed()
}

// CmdOverlaybox: OVERLAYBox.
func CmdOverlaybox(v *editor.View, s string) (string, bool) {
    if editor.RefuseReadonly(v) {
        return editor.Failed()
    }
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, s)
    }
    if _, ok := blockEnds(); !ok {
        return editor.Emsg(v, "No marked block")
    }
    if Blk.Kind == "STREAM" {
        return editor.Emsg(v, "OVERLAYBOX needs a BOX or LINE block")
    }
    lines, _ := BlockLines()
    var nw []string
    for _, x := range lines {
        t, ok := editor.FromUTF8(v, x)
        if !ok {
            return editor.Emsg(v, "Too many different characters for this file")
        }
        nw = append(nw, t)
    }
    l := v.Cur
    if v.Aidpos != nil {
        l = v.Aidpos[0]
    }
    l = utils.Imax(editor.Firstl(v), l)
    c := v.Colptr
    if Blk.Kind == "LINE" {
        c = 1
    } else if v.Aidpos != nil {
        c = v.Aidpos[1]
        if c == 0 {
            c = 1
        }
    }
    row := l
    changed := false // (no change, no ALT)
    cut := false
    for i := 0; i < len(nw); i++ {
        if row > editor.Lastl(v) {
            editor.InsertLines(v, editor.Lastl(v), []string{""}, nil)
            changed = true
        }
        seg := editor.TabExpandAt(v, nw[i], c)
        w := len(seg)
        text := editor.UntabAt(v, editor.UntabAt(v, v.Lt(row), c), c+w)
        text = utils.Left(text, utils.Imax(len(text), c-1))
        chg, added, c1 := editor.FitLine(v, row, utils.Sub(text, 1, c)+seg+utils.From(text, c+w))
        changed = changed || chg
        cut = cut || c1
        row += 1 + added
    }
    if cut {
        editor.Msg(v, "Truncated")
    }
    if changed {
        v.Fd.Alt++
    }
    return editor.Succeed()
}

// TAG and SET HIGHLIGHT

// CmdTag: TAG [More|Less] [target].
func CmdTag(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    // (MORE or LESS, abbreviated to M, Mo ...: a word on its own)
    mode := ""
    p := sc.Pos
    if w, ok := sc.Many(utils.CsLetters); ok && (sc.AtEnd() || sc.Peek() == ' ') {
        if utils.Abbrev(utils.Upper(w), "MORE", 1) {
            mode = "MORE"
        } else if utils.Abbrev(utils.Upper(w), "LESS", 1) {
            mode = "LESS"
        }
    }
    if mode == "" {
        sc.Pos = p
    }
    sc.Blanks()
    if sc.AtEnd() && mode != "" {
        return editor.MissingOperand(v)
    }
    if sc.AtEnd() {
        for l := editor.Firstl(v); l <= editor.Lastl(v); l++ {
            if editor.InScope(v, l) {
                v.Ln(l).Tag = false
            }
        }
        editor.Msg(v, "No lines tagged")
        return editor.Succeed()
    }
    t, ok := editor.TgtOptional(v, sc)
    if !ok {
        return editor.Failed()
    }
    if t.Kind != editor.TkString {
        return editor.Emsg(v, "TAG needs a string target")
    }
    n := 0
    for l := editor.Firstl(v); l <= editor.Lastl(v); l++ {
        if !editor.InScope(v, l) {
            continue
        }
        if editor.LineMatches(v, l, t.Terms) {
            v.Ln(l).Tag = mode != "LESS"
            n++
        } else if mode == "" {
            v.Ln(l).Tag = false
        }
    }
    w := "tagged"
    if mode == "LESS" {
        w = "untagged"
    }
    editor.Msg(v, utils.Itoa(n)+" line(s) "+w)
    return editor.Succeed()
}

// SetHighlight: HIGhlight OFF | ALTERED | TAGGED | SELECT n [m].
func SetHighlight(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    a := utils.Upper(w[0])
    if len(w) == 1 && a == "OFF" {
        v.Highlight = nil
        return editor.Succeed()
    }
    if len(w) == 1 && utils.Abbrev(a, "ALTERED", 3) {
        v.Highlight = &editor.Highlight{Kind: "ALTERED"}
        return editor.Succeed()
    }
    if len(w) == 1 && utils.Abbrev(a, "TAGGED", 3) {
        v.Highlight = &editor.Highlight{Kind: "TAGGED"}
        return editor.Succeed()
    }
    if utils.Abbrev(a, "SELECT", 3) && 2 <= len(w) && len(w) <= 3 {
        n, ok := editor.Number(w[1])
        if !ok || n < 0 {
            return editor.BadOperand(v, w[1])
        }
        m := n
        if len(w) == 3 {
            k, ok := editor.Number(w[2])
            if !ok || k < n {
                return editor.BadOperand(v, w[2])
            }
            m = k
        }
        v.Highlight = &editor.Highlight{Kind: "SELECT", N: n, M: m}
        return editor.Succeed()
    }
    return editor.BadOperand(v, s)
}

func init() { screenpkg.BlockRuns = BlockRuns }
