// Changing the file: the primitives every change goes through (they
// keep UNDO, line names and selection levels right), and undo.

package editor

import (
    "sort"
    "strings"

    "iedit/internal/utils"
)

// UntabAll is text s with each tab in it (and its TAB_FILL) made
// blanks; s with TABSIN OFF.
func UntabAll(v *View, s string) string {
    if v.Fd.Tabsin == 0 || !strings.Contains(s, "\t") {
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

// UntabAt is line text s with the tab that column c falls inside turned
// into blanks.
func UntabAt(v *View, s string, c int) string {
    if utils.Ch(s, c) != 0xFF {
        return s
    }
    return UntabCover(v, s, c)
}

// UntabCover is line s with the tab that covers column c (its tab
// character or its TAB_FILL) made blanks, so that what is written there
// stays in that column; s if no tab covers it, or with TABSIN OFF (byte
// FF is then a character, not a tab's filler).
func UntabCover(v *View, s string, c int) string {
    if v.Fd.Tabsin == 0 {
        return s
    }
    i := c
    switch utils.Ch(s, c) {
    case '\t':
    case 0xFF:
        for i > 1 && utils.Ch(s, i) == 0xFF {
            i--
        }
        if utils.Ch(s, i) != '\t' {
            return s
        }
    default:
        return s
    }
    j := i + 1
    for utils.Ch(s, j) == 0xFF {
        j++
    }
    return utils.Sub(s, 1, i) + utils.Repl(" ", j-i) + utils.From(s, j)
}

// highlighted: is line l highlighted (SET HIGHLIGHT)?
func highlighted(v *View, l int) bool {
    h := v.Highlight
    if h == nil || l < 1 || l > v.Nl() {
        return false
    }
    r := v.Ln(l)
    switch h.Kind {
    case "ALTERED":
        return r.alt
    case "TAGGED":
        return r.Tag
    case "SELECT":
        return h.N <= r.Sel && r.Sel <= h.M
    }
    return false
}

// LineArea is the color area of line l's text.
func LineArea(v *View, l int) string {
    if l == v.Cur {
        return "CURLINE"
    }
    if highlighted(v, l) {
        return "HIGHLIGHT"
    }
    return "FILEAREA"
}

const (
    UNDO_MAX    = 100
    RECOVER_MAX = 10000 // deleted lines kept for RECOVER
)

var RecoverBuf []string // lines deleted, for RECOVER (UTF-8; last last)

// LineTexts is the texts of lines a..b.
func LineTexts(v *View, a, b int) []string {
    var l []string
    for i := a; i <= b; i++ {
        l = append(l, v.Lt(i))
    }
    return l
}

// LineSels is the selection levels of lines a..b.
func LineSels(v *View, a, b int) []int {
    var l []int
    for i := a; i <= b; i++ {
        l = append(l, v.Ln(i).Sel)
    }
    return l
}

// LineChanged: line l's text has changed: what syntax coloring had for
// it, and for the lines after it, may be out of date.
func LineChanged(v *View, l int) {
    ln := v.Ln(l)
    ln.Hl = nil
    ln.HlOK = false
    ln.Sem = nil
    ln.semSet = false
    v.Fd.Brackets = nil
    if v.Fd.SynFrom == 0 || l < v.Fd.SynFrom {
        v.Fd.SynFrom = l
    }
    v.Fd.LspDirty = true
    GitChanged(v)
}

// SetLineAttrs gives line l selection level sel and tag (as TAG), logging
// what it had (an A entry).
func SetLineAttrs(v *View, l, sel int, tag bool) {
    r := v.Ln(l)
    if r.Sel == sel && r.Tag == tag {
        return
    }
    if v.Step != nil {
        v.Step.e = append(v.Step.e, UEntry{kind: "A", l: l, n: r.Sel, tag: r.Tag})
    }
    r.Sel, r.Tag = sel, tag
}

// setNames puts line names (or marks) at places, logging where they were
// (an N entry; place 0 takes the name away).
func setNames(v *View, names []PtSave) {
    var old []PtSave
    for _, p := range names {
        old = append(old, PtSave{p.t, p.k, p.t[p.k]})
        if p.p == 0 {
            delete(p.t, p.k)
        } else {
            p.t[p.k] = p.p
        }
    }
    if v.Step != nil && len(old) > 0 {
        v.Step.e = append(v.Step.e, UEntry{kind: "N", pts: old})
    }
}

// ReplaceLine replaces line l with text, logging the old text.  False if
// unchanged.
func ReplaceLine(v *View, l int, text string) bool {
    if v.Fd.Readonly {
        RoRefused = true
        return false
    }
    text = TabNormalize(v, text)
    if v.Lt(l) == text {
        return false
    }
    if v.Step != nil {
        v.Step.e = append(v.Step.e, UEntry{kind: "R", l: l, text: v.Lt(l), tabs: v.Fd.Tabsin != 0})
    }
    v.Fd.SavedIn = false // (a change after a SAVE in the same step is not saved)
    v.Ln(l).Text = text
    v.Ln(l).alt = true
    v.Ln(l).Chg = true
    LineChanged(v, l)
    journalNote(v, []string{"R " + utils.Itoa(l), RawText(v, text)})
    return true
}

// InsertLines inserts the strings in nw after line after (0: at the top).
// New lines get the low DISPLAY selection level, unless sels gives their
// levels.
func InsertLines(v *View, after int, nw []string, sels []int) bool {
    if len(nw) == 0 {
        return false
    }
    if v.Fd.Readonly {
        RoRefused = true
        return false
    }
    recs := make([]*Line, len(nw))
    for i, t := range nw {
        sel := v.DispLo
        if sels != nil && i < len(sels) {
            sel = sels[i]
        }
        recs[i] = &Line{Text: TabNormalize(v, t), Sel: sel, alt: true, Added: true}
    }
    return insertRecs(v, after, recs)
}

// insertRecs inserts the line records recs after line after.
func insertRecs(v *View, after int, recs []*Line) bool {
    n := len(recs)
    if n == 0 {
        return false
    }
    old := v.Fd.Lines
    nl := make([]*Line, 0, len(old)+n)
    nl = append(nl, old[:after]...)
    nl = append(nl, recs...)
    nl = append(nl, old[after:]...)
    v.Fd.Lines = nl
    for k := after + 1; k <= after+n; k++ {
        LineChanged(v, k)
    }
    for _, t := range []map[string]int{v.Points, v.Marks} {
        for k, p := range t {
            if p > after {
                t[k] = p + n
            }
        }
    }
    // every view of the file keeps its place
    for _, w := range v.Fd.Views {
        if w.Cur > after {
            w.Cur += n
        }
        if w.RangeLo != 0 {
            if after < w.RangeLo-1 {
                w.RangeLo += n
                w.RangeHi += n
            } else if after <= w.RangeHi {
                w.RangeHi += n
            }
        }
    }
    if v.Step != nil {
        v.Step.e = append(v.Step.e, UEntry{kind: "I", l: after, n: n})
    }
    v.Fd.SavedIn = false // (a change after a SAVE in the same step is not saved)
    j := []string{"I " + utils.Itoa(after) + " " + utils.Itoa(n)}
    for _, r := range recs {
        j = append(j, RawText(v, r.Text))
    }
    journalNote(v, j)
    return true
}

// DeleteSaved deletes n lines from line first as deleteLines does,
// keeping them for RECOVER.
func DeleteSaved(v *View, first, n int) bool {
    if v.Fd.Readonly {
        RoRefused = true // (refused: nothing kept for RECOVER)
        return false
    }
    var gone []string
    for l := first; l <= utils.Imin(first+n-1, v.Nl()); l++ {
        gone = append(gone, ToUTF8(v, v.Lt(l)))
    }
    KeepForRecover(gone)
    return DeleteLines(v, first, n)
}

// KeepForRecover adds lines deleted (in the file's order) to what
// RECOVER brings back.
func KeepForRecover(lines []string) {
    RecoverBuf = append(RecoverBuf, lines...)
    if len(RecoverBuf) > RECOVER_MAX {
        RecoverBuf = RecoverBuf[len(RecoverBuf)-RECOVER_MAX:]
    }
}

// DeleteLines deletes n lines starting at line first.
func DeleteLines(v *View, first, n int) bool {
    n = utils.Imin(n, v.Nl()-first+1)
    if n <= 0 {
        return false
    }
    if v.Fd.Readonly {
        RoRefused = true
        return false
    }
    removed := append([]*Line(nil), v.Fd.Lines[first-1:first-1+n]...)
    var pts []PtSave
    for _, t := range []map[string]int{v.Points, v.Marks} {
        for _, k := range SortedKeys(t) {
            p := t[k]
            if first <= p && p < first+n {
                pts = append(pts, PtSave{t, k, p})
                delete(t, k)
            } else if p >= first+n {
                t[k] = p - n
            }
        }
    }
    old := v.Fd.Lines
    nl := make([]*Line, 0, len(old)-n)
    nl = append(nl, old[:first-1]...)
    nl = append(nl, old[first-1+n:]...)
    v.Fd.Lines = nl
    if first <= v.Nl() {
        LineChanged(v, first)
    } else {
        if v.Fd.SynFrom == 0 || first < v.Fd.SynFrom {
            v.Fd.SynFrom = first
        }
        v.Fd.Brackets = nil
        v.Fd.LspDirty = true
        GitChanged(v)
    }
    for _, w := range v.Fd.Views {
        if w.Cur >= first+n {
            w.Cur -= n
        } else if w.Cur >= first {
            w.Cur = first
        }
        if w.RangeLo != 0 {
            w.RangeHi -= utils.Imax(0, utils.Imin(first+n-1, w.RangeHi)-first+1)
            w.RangeLo -= utils.Imax(0, utils.Imin(first+n-1, w.RangeLo-1)-first+1)
            if w.RangeLo > w.RangeHi {
                w.RangeLo, w.RangeHi = 0, 0
            }
        }
    }
    if v.Step != nil {
        v.Step.e = append(v.Step.e, UEntry{kind: "D", l: first, recs: removed, pts: pts, tabs: v.Fd.Tabsin != 0})
    }
    v.Fd.SavedIn = false // (a change after a SAVE in the same step is not saved)
    journalNote(v, []string{"D " + utils.Itoa(first) + " " + utils.Itoa(n)})
    return true
}

func SortedKeys(t map[string]int) []string {
    k := make([]string, 0, len(t))
    for x := range t {
        k = append(k, x)
    }
    sort.Strings(k)
    return k
}

// Tabs
//
// A tab is kept as a real tab character, so it is saved exactly as it was
// read.  For display and editing it is followed by TAB_FILL bytes out to
// the next tab stop (TABSIN n, default 8).  Every changed line is
// normalized.  Saving drops the fillers.  With TABSIN OFF a tab is just
// one column.

// tabWhite is the bytes that are whitespace in view v's lines: blank, tab
// and -- unless TABSIN OFF makes it a character -- a tab's filler.
func tabWhite(v *View) string {
    if v.Fd.Tabsin == 0 {
        return " \t"
    }
    return " \t\xFF"
}

func TabCompress(s string) string {
    if !strings.Contains(s, TAB_FILL) {
        return s
    }
    return strings.ReplaceAll(s, TAB_FILL, "")
}

func TabExpand(v *View, s string) string {
    return TabExpandAt(v, s, 1)
}

// TabExpandAt is text s with each tab followed by its TAB_FILL bytes to
// the next tab stop, s starting in column col; s with TABSIN OFF.
func TabExpandAt(v *View, s string, col int) string {
    if v.Fd.Tabsin == 0 || !strings.Contains(s, "\t") {
        return s
    }
    var out strings.Builder
    n := utils.Imax(0, col-1)
    for i := 0; i < len(s); i++ {
        if s[i] == '\t' {
            w := v.Fd.Tabsin - n%v.Fd.Tabsin
            out.WriteByte('\t')
            out.WriteString(utils.Repl(TAB_FILL, w-1))
            n += w
        } else {
            out.WriteByte(s[i])
            n++
        }
    }
    return out.String()
}

func TabNormalize(v *View, s string) string {
    // (with TABSIN OFF there are no fillers: byte FF is a character, ÿ
    // in Latin-1)
    if v.Fd.Tabsin == 0 {
        return s
    }
    return TabExpand(v, TabCompress(s))
}

// RawText is line text s of view v as the file would have it.
func RawText(v *View, s string) string {
    if v.Fd.Tabsin != 0 {
        s = TabCompress(s)
    }
    return EncodeLine(v.Codec, s)
}

func BeginStep(v *View) {
    v.Step = &Step{}
    v.Fd.alt0 = v.Fd.Alt
    v.Fd.SavedIn = false
}

// EndStep ends the step: if it changed anything, it becomes an undo
// step.
func EndStep(v *View) {
    fd := v.Fd
    if v.Step != nil && len(v.Step.e) > 0 {
        d := fd.Alt - fd.alt0
        if d <= 0 {
            d = 1
        }
        fd.Stepalt[v.Step] = d
        fd.Undo = append([]*Step{v.Step}, fd.Undo...)
        for len(fd.Undo) > UNDO_MAX {
            delete(fd.Stepalt, fd.Undo[len(fd.Undo)-1])
            fd.Undo = fd.Undo[:len(fd.Undo)-1]
        }
        for _, s := range fd.Redo {
            delete(fd.Stepalt, s)
        }
        fd.Redo = nil
        if fd.Savepos >= 0 && fd.Savepos > fd.Upos {
            fd.Savepos = -1
        }
        fd.Upos++
        if fd.SavedIn {
            fd.Savepos = fd.Upos
            fd.Alt = 0
        }
    }
    v.Step = nil
    fd.SavedIn = false
}

// UndoRedo reverses n steps taken from the undo (or redo) list.
func UndoRedo(v *View, s string, isUndo bool) (string, bool) {
    if v.Fd.Readonly {
        return Emsg(v, RoMessage)
    }
    // (changes made earlier in this step -- DELETE 5#UNDO -- become a
    // step of their own first: what is undone is reversed on the lines
    // as they are now)
    if v.Step != nil && len(v.Step.e) > 0 {
        EndStep(v)
        BeginStep(v)
    }
    fd := v.Fd
    from, onto := &fd.Undo, &fd.Redo
    what, doneWord, dir := "undo", "undone", -1
    if !isUndo {
        from, onto = &fd.Redo, &fd.Undo
        what, doneWord, dir = "redo", "redone", 1
    }
    n, ok := undoCount(utils.TrimBoth(s), len(*from))
    if !ok {
        return BadOperand(v, utils.TrimBoth(s))
    }
    if len(*from) == 0 {
        return Emsg(v, "Nothing to "+what)
    }
    done := 0
    saved := v.Step
    fd.Brackets = nil
    at := -1 // (the first line changed back or again, of the last step)
    for done < n && len(*from) > 0 {
        step := (*from)[0]
        *from = (*from)[1:]
        d, ok := fd.Stepalt[step]
        if !ok {
            d = 1
        }
        delete(fd.Stepalt, step)
        // (reversed as a step of its own, which goes on the other list)
        v.Step = &Step{}
        at = undoStep(v, step)
        *onto = append([]*Step{v.Step}, *onto...)
        fd.Stepalt[v.Step] = d
        for len(*onto) > UNDO_MAX {
            delete(fd.Stepalt, (*onto)[len(*onto)-1])
            *onto = (*onto)[:len(*onto)-1]
        }
        undoAlt(fd, d, dir)
        done++
    }
    v.Step = saved
    v.Cur = utils.Imax(Tofl(v), utils.Imin(v.Cur, Eofl(v)))
    // (the line changed back, or again, becomes current)
    if at >= 0 && v.Nl() > 0 {
        v.Cur = utils.Imax(Firstl(v), utils.Imin(at, Lastl(v)))
    }
    Msg(v, utils.Itoa(done)+" change(s) "+doneWord)
    return Succeed()
}

// undoCount is UNDO's or REDO's operand s as a number of steps: 1 if
// none, all (has) for *; false if it is not a number above 0.
func undoCount(s string, has int) (int, bool) {
    switch s {
    case "":
        return 1, true
    case "*":
        return has, true
    }
    n, ok := Number(s)
    return n, ok && n > 0
}

// undoStep reverses step's entries, last first: the first line changed
// back, or -1.
func undoStep(v *View, step *Step) int {
    at := -1
    for i := len(step.e) - 1; i >= 0; i-- {
        if l := undoEntry(v, step.e[i]); l > 0 && (at < 0 || l < at) {
            at = l
        }
    }
    return at
}

// undoEntry reverses one change e -- a line replaced, lines inserted or
// deleted, their attributes or names set -- as a change of its own in
// the step being made: the line it changed back, 0 if none.
func undoEntry(v *View, e UEntry) int {
    switch e.kind {
    case "R":
        v.Step.e = append(v.Step.e, UEntry{kind: "R", l: e.l, text: v.Lt(e.l), tabs: v.Fd.Tabsin != 0})
        text := e.text
        if e.tabs && v.Fd.Tabsin == 0 {
            text = TabCompress(text)
        }
        text = TabNormalize(v, text)
        ln := v.Ln(e.l)
        ln.Text, ln.alt = text, true
        ln.Chg = true // (changed again: as replaceLine has it)
        v.Fd.SavedIn = false
        LineChanged(v, e.l)
        journalNote(v, []string{"R " + utils.Itoa(e.l), RawText(v, text)})
        return e.l
    case "I":
        DeleteLines(v, e.l+1, e.n)
        return e.l + 1
    case "D":
        insertRecs(v, e.l-1, undoRecs(v, e))
        for _, p := range e.pts {
            p.t[p.k] = p.p
        }
        return e.l
    case "A":
        SetLineAttrs(v, e.l, e.n, e.tag)
        return e.l
    case "N":
        setNames(v, e.pts)
    }
    return 0
}

// undoRecs is the lines deletion e took, to put back: their tabs as the
// file has them now (TABSIN set or not since).
func undoRecs(v *View, e UEntry) []*Line {
    if !e.tabs && v.Fd.Tabsin == 0 {
        return e.recs
    }
    recs := make([]*Line, len(e.recs))
    for i, r := range e.recs {
        c := *r
        if e.tabs && v.Fd.Tabsin == 0 {
            c.Text = TabCompress(c.Text)
        } else if v.Fd.Tabsin != 0 {
            c.Text = TabNormalize(v, c.Text)
        }
        recs[i] = &c
    }
    return recs
}

// undoAlt: ALT after a step that added d to it is undone (dir -1) or
// redone (dir 1).
func undoAlt(fd *FData, d, dir int) {
    toward := false
    if fd.Savepos < 0 {
        if dir < 0 {
            toward = true
        }
    } else if (dir < 0 && fd.Upos > fd.Savepos) || (dir > 0 && fd.Upos < fd.Savepos) {
        toward = true
    }
    fd.Upos += dir
    if fd.Savepos >= 0 && fd.Upos == fd.Savepos {
        fd.Alt = 0
    } else if toward {
        fd.Alt = utils.Imax(1, fd.Alt-d)
    } else {
        fd.Alt = fd.Alt + d
    }
}

// ChangeOp is the parsed operands of CHANGE.
type ChangeOp struct {
    S1, S2 string
    T      *Target
    N      int // 0 for *
    M      int
}

// ParseChange parses CHANGE operands.
func ParseChange(v *View, s string) (*ChangeOp, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    delim, ok := sc.Move(1)
    if !ok {
        MissingOperand(v)
        return nil, false
    }
    dc := utils.Cs(delim)
    s1 := sc.UptoOrEnd(dc)
    var s2 string
    if sc.Match(delim) {
        s2 = sc.UptoOrEnd(dc)
        sc.Match(delim)
    } else {
        s2 = ""
    }
    s1, ok = HexOperand(s1)
    if !ok {
        Emsg(v, "Invalid hexadecimal string")
        return nil, false
    }
    s2, ok = HexOperand(s2)
    if !ok {
        Emsg(v, "Invalid hexadecimal string")
        return nil, false
    }
    sc.Blanks()
    var t *Target
    if sc.AtEnd() {
        t = RelTarget(1)
    } else {
        t, ok = TgtScan(sc)
        if !ok {
            Emsg(v, TgtError)
            return nil, false
        }
    }
    w := WordList(sc.TabEnd())
    if len(w) > 2 {
        BadOperand(v, w[2])
        return nil, false
    }
    n, m := 1, 1
    if len(w) >= 1 {
        if w[0] == "*" {
            n = 0
        } else {
            x, ok := Number(w[0])
            if !ok || x <= 0 {
                BadOperand(v, w[0])
                return nil, false
            }
            n = x
        }
    }
    if len(w) >= 2 {
        x, ok := Number(w[1])
        if !ok || x <= 0 {
            BadOperand(v, w[1])
            return nil, false
        }
        m = x
    }
    return &ChangeOp{s1, s2, t, n, m}, true
}

// ChangeExact: CHANGE's string is matched as written, not as CASE,
// ARBCHAR and VARBLANK say (ALTER), though its target is as they say.
var ChangeExact bool

// ShowSpan scrolls the file area sideways, as little as it can, so that
// columns col to col+n-1 are on the screen (from the first, if they do not
// all fit).
func ShowSpan(v *View, col, n int) {
    if v.Textwrap {
        return
    }
    left := v.VerifyL + v.Hshift
    if col < left {
        v.Hshift = utils.Imax(0, col-v.VerifyL)
    } else if v.DataLen > 0 && col+n-1 > left+v.DataLen-1 {
        v.Hshift = utils.Imax(0, utils.Imin(col-v.VerifyL, col+n-1-(v.VerifyL+v.DataLen-1)))
    }
}

// FitParts breaks text according to TRUNC and SPILL; returns the
// resulting lines and whether text was truncated.
func FitParts(v *View, text string) ([]string, bool) {
    fit := TruncFit(v, text)
    cut := len(fit) == 1 && len(fit[0]) < len(utils.Trim(text))
    parts := []string{fit[0]}
    for len(fit) > 1 {
        rest := fit[1]
        fit = TruncFit(v, rest)
        if len(fit) > 1 && len(fit[1]) >= len(rest) {
            // (what is left would not get shorter: cut instead)
            fit, cut = fit[:1], true
        }
        parts = append(parts, fit[0])
    }
    return parts, cut
}

// FitLine puts text on line l as TRUNC and SPILL have it: cut at the
// truncation column, or (SPILL ON, WORD) what goes past it put on lines
// of its own after l, as many as it takes.  Returns whether the file
// changed, how many lines were added, and whether text was cut off.
func FitLine(v *View, l int, text string) (bool, int, bool) {
    parts, cut := FitParts(v, text)
    chg := ReplaceLine(v, l, parts[0])
    added := 0
    if len(parts) > 1 && InsertLines(v, l, parts[1:], nil) {
        chg, added = true, len(parts)-1
    }
    return chg, added, cut
}

// TruncFit fits a changed line into TRUNC.
func TruncFit(v *View, line string) []string {
    if v.Trunc == 0 || len(utils.Trim(line)) <= v.Trunc {
        return []string{line}
    }
    line = UntabAt(v, line, v.Trunc+1)
    kept := utils.Sub(line, 1, v.Trunc+1)
    over := utils.From(line, v.Trunc+1)
    if v.Spill == "" {
        return []string{kept}
    }
    if v.Spill == "WORD" {
        if k := utils.Upto(utils.CsBlank, kept, v.ZoneL); k > 0 {
            // the last blank in kept from the zone
            last := k
            for {
                k2 := utils.Upto(utils.CsBlank, kept, last+1)
                if k2 == 0 {
                    break
                }
                last = k2
            }
            k = last
            over = utils.From(kept, k+1) + over
            kept = utils.Sub(kept, 1, k)
        }
    }
    return []string{utils.Trim(kept), utils.Repl(" ", v.ZoneL-1) + utils.TrimBoth(over)}
}

// ArbSubst: with ARBCHAR ON, replace each arbitrary character in s2 by
// the text the matching one in string1 matched.
func ArbSubst(v *View, s2 string, gaps []string) string {
    if !v.ArbOn || gaps == nil {
        return s2
    }
    out := ""
    k := 0
    sc := utils.Scan(s2)
    for {
        t, ok := sc.Find(v.ArbChar)
        if !ok {
            break
        }
        out += t
        sc.Move(len(v.ArbChar))
        if k < len(gaps) {
            out += gaps[k]
        }
        k++
    }
    out += sc.TabEnd()
    return out
}

func InputEnd(v *View) { v.Inputmode = "" }

// MaskText is text typed over the MASK.
func MaskText(v *View, s string) string {
    // (blanks typed at the end are the text's; the mask's are dropped)
    return s + utils.Trim(utils.From(v.Mask, len(s)+1))
}

// InputAdd adds the rows typed in the input zone.
func InputAdd(v *View, rows map[int]InputRow) bool {
    n := 0
    for k := range rows {
        if k > n {
            n = k
        }
    }
    if n == 0 {
        return false
    }
    var nw []string
    for k := 1; k <= n; k++ {
        if r, ok := rows[k]; ok {
            nw = append(nw, TabExpand(v, utils.Trim(MaskText(v, utils.Left(v.Mask, r.Col-1)+r.Text))))
        } else {
            nw = append(nw, MaskText(v, ""))
        }
    }
    after := utils.Imin(v.Cur, Lastl(v))
    InsertLines(v, after, nw, nil)
    v.Cur = after + len(nw)
    return true
}

// PowerAdd adds what was typed in power typing.
func PowerAdd(v *View, s string, width int) bool {
    if utils.TrimBoth(s) == "" || width < 1 {
        return false
    }
    var parts []string
    if v.Linend != "" {
        sc := utils.Scan(s)
        for {
            t, ok := sc.Find(v.Linend)
            if !ok {
                break
            }
            parts = append(parts, t)
            sc.Move(len(v.Linend))
        }
        parts = append(parts, sc.TabEnd())
    } else {
        parts = []string{s}
    }
    if utils.Trim(parts[len(parts)-1]) == "" && len(parts) > 1 {
        parts = parts[:len(parts)-1]
    }
    var nw []string
    for i, p := range parts {
        p = utils.Trim(p)
        if i > 0 {
            p = utils.TrimLeft(p)
        }
        line := ""
        sc := utils.Scan(p)
        sep := sc.Blanks()
        for {
            w := sc.UptoOrEnd(utils.CsBlank)
            if line != "" && len(line)+len(sep)+len(w) > width {
                nw = append(nw, line)
                line, sep = "", ""
            }
            line += sep + w
            for len(line) > width {
                nw = append(nw, line[:width])
                line = line[width:]
            }
            sep = sc.Blanks()
            if sc.AtEnd() {
                break
            }
        }
        nw = append(nw, line)
    }
    at := utils.Imin(v.Cur, Lastl(v)) // (after the end: after the last line)
    if !InsertLines(v, at, nw, nil) {
        return false
    }
    v.Cur = at + len(nw)
    return true
}

// CompressExpand: COMPRESS (comp) and EXPAND -- the target's lines with
// blanks to the tab columns made tabs, or tabs made blanks.
func CompressExpand(v *View, s string, comp bool) (string, bool) {
    t, ok := OptTarget(v, s)
    if !ok {
        return Failed()
    }
    rg, ok := RangeOf(v, t)
    if !ok {
        return Failed()
    }
    tabs := append([]int(nil), v.Tabs...)
    sort.Ints(tabs)
    var stops []int
    for _, x := range tabs {
        if x > 1 {
            stops = append(stops, x)
        }
    }
    lines := ScopeLines(v, rg)
    n, added, shift := 0, 0, 0
    cut := false
    for i := len(lines) - 1; i >= 0; i-- {
        l := lines[i]
        text := v.Lt(l)
        if v.Fd.Tabsin != 0 {
            text = TabCompress(text)
        }
        if comp {
            // (from the columns as shown: a tab there already the blanks
            // it shows as, not one byte)
            if v.Fd.Tabsin != 0 {
                text = UntabAll(v, v.Lt(l))
            }
            text = CompressText(text, stops)
            if ReplaceLine(v, l, TabExpand(v, text)) {
                n++
            }
        } else {
            text = detab(text, stops, v.Filler)
            fit, c1 := FitParts(v, text)
            cut = cut || c1
            fit[0] = utils.Trim(fit[0])
            for k := range fit {
                fit[k] = TabExpand(v, fit[k])
            }
            if ReplaceLine(v, l, fit[0]) {
                n++
            }
            if len(fit) > 1 {
                InsertLines(v, l, fit[1:], nil)
                added += len(fit) - 1
                // (lines added below where the current line goes do not
                // move it: EXPAND -*)
                if l <= rg.Stayline {
                    shift += len(fit) - 1
                }
            }
        }
    }
    if n+added > 0 {
        v.Fd.Alt++
    }
    if !v.Stay {
        v.Cur = rg.Stayline + shift
    }
    if cut {
        Msg(v, "Truncated")
    }
    return Succeed()
}

// detab is Icon's detab(s, stops...): tabs expanded to the given stops,
// the interval between the last two repeated past them.
func detab(s string, stops []int, fill string) string {
    f := byte(' ')
    if fill != "" {
        f = fill[0]
    }
    if !strings.Contains(s, "\t") {
        return s
    }
    st := stops
    if len(st) == 0 {
        st = []int{9}
    }
    var out strings.Builder
    col := 1
    for i := 0; i < len(s); i++ {
        c := s[i]
        switch c {
        case '\t':
            next := nextStop(col, st)
            for col < next {
                out.WriteByte(f)
                col++
            }
        case '\b':
            out.WriteByte(c)
            col--
        case '\r', '\n':
            out.WriteByte(c)
            col = 1
        default:
            out.WriteByte(c)
            col++
        }
    }
    return out.String()
}

// TabStyle: is whitespace the editor makes in view v's file to be tabs?
// With TABSIN ON, when the file is indented with tabs: more of its first
// 2000 lines start with a tab than with a blank.
func TabStyle(v *View) bool {
    if v.Fd.Tabsin == 0 {
        return false
    }
    tabs, blanks := 0, 0
    for k := 1; k <= utils.Imin(v.Nl(), 2000); k++ {
        if t := v.Lt(k); t != "" {
            switch t[0] {
            case '\t':
                tabs++
            case ' ':
                blanks++
            }
        }
    }
    return tabs > blanks
}

// TabGap is the whitespace from column a up to column b of a line (b
// not included): in the tab style (tabStyle), tab characters (with their
// TAB_FILL) as far as the last tab column at or before b, then blanks;
// else blanks.
func TabGap(v *View, a, b int) string {
    n := v.Fd.Tabsin
    if b <= a || !TabStyle(v) {
        return utils.Repl(" ", utils.Imax(0, b-a))
    }
    var sb strings.Builder
    col := a
    for {
        next := ((col-1)/n+1)*n + 1
        if next > b {
            break
        }
        sb.WriteString("\t" + utils.Repl(TAB_FILL, next-col-1))
        col = next
    }
    sb.WriteString(utils.Repl(" ", b-col))
    return sb.String()
}

// indentSize is SET INDENT's size of a level in view v's file, by line l
// for AUTO (as AUTOINDENT guesses it); 0 for OFF.
func indentSize(v *View, l int) int {
    switch {
    case v.Fd.Indent > 0:
        return v.Fd.Indent
    case v.Fd.Indent < 0:
        return IndentStep(v, l)
    }
    return 0
}

// TabTarget is the column the tab keys (TABKEY, SOS TABF and TABB) go
// to from column c of line l, dir 1 forward, -1 back: with INDENT, the
// next (previous) level -- a multiple of its size, plus one -- else the
// next (previous) TABS column; 0 if there is none.
func TabTarget(v *View, l, c, dir int) int {
    if n := indentSize(v, l); n > 0 {
        if dir > 0 {
            return ((c-1)/n+1)*n + 1
        }
        if c <= 1 {
            return 0
        }
        return ((c-2)/n)*n + 1
    }
    if dir > 0 {
        return tabAfter(v, c)
    }
    for j := len(v.Tabs) - 1; j >= 0; j-- {
        if v.Tabs[j] < c {
            return v.Tabs[j]
        }
    }
    return 0
}

// TabPull: a tab back with insert mode on -- the blanks (and tabs) just
// before column c of line l, as far back as column p, taken out, the text
// from c pulled left; in the indentation of a file indented with tabs,
// the indentation made again at its new width.  Nothing but whitespace
// is taken.  The column the text (the cursor) goes to.
func TabPull(v *View, l, c, p int) int {
    if !(Firstl(v) <= l && l <= Lastl(v)) || p >= c {
        return p
    }
    text := v.Lt(l)
    k := 0
    for k < c-p && strings.IndexByte(tabWhite(v), utils.Ch(text, c-1-k)) >= 0 {
        k++
    }
    if k == 0 || c > len(utils.Trim(text)) {
        return p // (no whitespace before it, or past the text: a move)
    }
    if e := utils.Many(IndentWs, text, 1); TabStyle(v) && e > 0 && c <= e {
        if ReplaceLine(v, l, TabGap(v, 1, e-k)+utils.From(text, e)) {
            v.Fd.Alt++
        }
        return c - k
    }
    text = UntabAt(v, UntabAt(v, text, c), c-k) // (no tab cut in two)
    if ReplaceLine(v, l, utils.Left(text, c-k-1)+utils.From(text, c)) {
        v.Fd.Alt++
    }
    return c - k
}

// NewlineAt: Enter with insert mode on -- line l split at column c, what
// is from c on a new line after it: with AUTOINDENT at the indentation it
// gives a new line there, in the file's style (tabGap).  At the start of
// the line or in its indentation, a blank line above instead, the line
// moved down whole.  The column the cursor goes to on the new line;
// false if nothing was done (a read-only file).
func NewlineAt(v *View, l, c int) (int, bool) {
    text := v.Lt(l)
    if c <= utils.Many(IndentWs, text, 1) || c == 1 {
        if !InsertLines(v, l-1, []string{""}, nil) {
            return 0, false
        }
        v.Fd.Alt++
        return c, true
    }
    text = UntabAt(v, text, c) // (not inside a tab)
    head, tail := text, ""
    if c <= len(text) {
        head, tail = utils.Left(text, c-1), utils.From(text, c)
    }
    if !InsertLines(v, l, []string{""}, nil) {
        return 0, false
    }
    ReplaceLine(v, l, utils.Trim(head))
    col := 1
    if v.Autoindent {
        col = IndentCol(v, l+1)
        tail = strings.TrimLeft(tail, tabWhite(v))
        if tail != "" {
            tail = TabGap(v, 1, col) + tail
        }
    }
    ReplaceLine(v, l+1, tail)
    v.Fd.Alt++
    return col, true
}

// JoinAt: Del at or past the end of line l's text (Backspace at the start
// of the line after it) -- the next line joined to l at column c, its
// leading whitespace left out (as Enter's split made it, with
// AUTOINDENT); a gap before c in the file's style (tabGap).  Whether it
// was done (not in a read-only file).
func JoinAt(v *View, l, c int) bool {
    text := v.Lt(l)
    next := strings.TrimLeft(v.Lt(l+1), tabWhite(v))
    nw := utils.Trim(text)
    if next != "" {
        end := len(nw)
        if c-1 > end {
            nw = nw + TabGap(v, end+1, c)
        }
        nw += next
    }
    if v.Fd.Readonly {
        RoRefused = true
        return false
    }
    ReplaceLine(v, l, nw)
    DeleteLines(v, l+1, 1)
    v.Fd.Alt++
    return true
}

// tabAfter is the first TABS column after column c (0 if none).
func tabAfter(v *View, c int) int {
    for _, x := range v.Tabs {
        if x > c {
            return x
        }
    }
    return 0
}

// TabPush: a tab forward with insert mode on -- the text of line l from
// column c pushed right to column t, what is put in between as tabGap
// has it.  Nothing past the end of the line's text (the cursor just
// moves there).
func TabPush(v *View, l, c, t int) {
    if !(Firstl(v) <= l && l <= Lastl(v)) || t <= c {
        return
    }
    text := v.Lt(l)
    if c > len(utils.Trim(text)) {
        return
    }
    // (in the line's indentation, in a file indented with tabs: the
    // indentation made again at its new width -- tabs, then blanks; no
    // blanks left before a tab)
    if e := utils.Many(IndentWs, text, 1); TabStyle(v) && e > 0 && c <= e {
        w := e - 1 + t - c
        if ReplaceLine(v, l, TabGap(v, 1, w+1)+utils.From(text, e)) {
            v.Fd.Alt++
        }
        return
    }
    text = UntabAt(v, text, c) // (not inside a tab)
    if ReplaceLine(v, l, utils.Left(text, c-1)+TabGap(v, c, t)+utils.From(text, c)) {
        v.Fd.Alt++
    }
}

// nextStop is the tab stop after column col.
func nextStop(col int, st []int) int {
    for _, x := range st {
        if x > col {
            return x
        }
    }
    // past the last: repeat the last interval
    last := st[len(st)-1]
    iv := last - 1
    if len(st) > 1 {
        iv = last - st[len(st)-2]
    }
    if iv <= 0 {
        iv = 1
    }
    x := last
    for x <= col {
        x += iv
    }
    return x
}

// CompressText is s with each run of blanks just before a column of
// stops made a tab.
func CompressText(s string, stops []int) string {
    r := ""
    p := 1
    for _, c := range stops {
        if c > len(s) {
            break
        }
        if c-1 >= p && s[c-2] == ' ' {
            b := c - 1
            for b > p && s[b-2] == ' ' {
                b--
            }
            r += utils.Sub(s, p, b) + "\t"
            p = c
        }
    }
    return r + utils.From(s, p)
}

// Copying and moving lines

// CopyLines copies lines first..last to after line after.
func CopyLines(v *View, first, last, after int) bool {
    if first > last {
        return false
    }
    return InsertLines(v, after, LineTexts(v, first, last), LineSels(v, first, last))
}

// MoveLines moves lines first..last to after line after.  Returns the
// line number of the first moved line.
func MoveLines(v *View, first, last, after int) (int, bool) {
    if first <= after && after < last {
        return 0, false
    }
    n := last - first + 1
    // (the lines' names and tags go with them, logged so UNDO and REDO
    // move them too)
    type nm struct {
        t   map[string]int
        k   string
        off int
    }
    var names []nm
    for _, t := range []map[string]int{v.Points, v.Marks} {
        for k, p := range t {
            if first <= p && p <= last {
                names = append(names, nm{t, k, p - first})
            }
        }
    }
    var tags []bool
    for l := first; l <= last; l++ {
        tags = append(tags, v.Ln(l).Tag)
    }
    if !CopyLines(v, first, last, after) {
        return 0, false
    }
    var nw int
    if after < first {
        DeleteLines(v, first+n, n)
        nw = after + 1
    } else {
        DeleteLines(v, first, n)
        nw = after - n + 1
    }
    var put []PtSave
    for _, e := range names {
        put = append(put, PtSave{e.t, e.k, nw + e.off})
    }
    setNames(v, put)
    for i, tg := range tags {
        if tg {
            SetLineAttrs(v, nw+i, v.Ln(nw+i).Sel, true)
        }
    }
    return nw, true
}

// MoveRuns moves the runs of lines (first and last of each, in order)
// to after line after, one after another; the line number of the first
// moved line.
func MoveRuns(v *View, runs [][2]int, after int) (int, bool) {
    if len(runs) == 1 {
        return MoveLines(v, runs[0][0], runs[0][1], after)
    }
    if runs[0][0] <= after && after < runs[len(runs)-1][1] {
        return 0, false
    }
    // (lines found again by what they are: each move shifts the rest)
    type run struct{ a, b *Line }
    var rs []run
    for _, r := range runs {
        rs = append(rs, run{v.Ln(r[0]), v.Ln(r[1])})
    }
    var to *Line
    if after > 0 {
        to = v.Ln(after)
    }
    // (a moved line is a new one: the moved lines are found by those)
    var first *Line
    near := after
    for i, r := range rs {
        at := 0
        if to != nil {
            at = LineIndex(v, to, after)
        }
        a := LineIndex(v, r.a, runs[i][0])
        b := LineIndex(v, r.b, runs[i][1])
        nw, ok := MoveLines(v, a, b, at)
        if !ok {
            return 0, false
        }
        if i == 0 {
            first = v.Ln(nw)
            near = nw
        }
        after = nw + b - a
        to = v.Ln(after)
    }
    return LineIndex(v, first, near), true
}

// NewMark marks line l with a new internal mark; returns its key.
func NewMark(v *View, l int) string {
    v.Fd.markseq++
    k := "M" + utils.Itoa(v.Fd.markseq)
    v.Marks[k] = l
    return k
}

// LineIndex is the line number of line x in v's file (0 if it is not
// there), looked for from near line near outwards.
func LineIndex(v *View, x *Line, near int) int {
    ls := v.Fd.Lines
    n := len(ls)
    near = utils.Imax(1, utils.Imin(near, n))
    for d := 0; d < n; d++ {
        if i := near - 1 + d; i < n && ls[i] == x {
            return i + 1
        }
        if i := near - 1 - d; d > 0 && i >= 0 && ls[i] == x {
            return i + 1
        }
        if near-1+d >= n && near-1-d < 0 {
            break
        }
    }
    return 0
}
