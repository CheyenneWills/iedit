// QUERY, EXTRACT and STATUS.
//
// Each item gives a title and a list of values; QUERY shows "ITEM value
// value ...".  Items whose operand is * (COLOR *, PF *,
// POINT *, SYNONYM *, RESERVED *) and RING give one line per entry.
//
// FNAME, FTYPE and FMODE are, on Linux, the file name without its last
// extension, that extension, and the directory.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package commands

import (
    "os"
    "path/filepath"
    "sort"
    "strings"
    "unicode/utf8"

    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

type queryFunc func(v *editor.View, a string) (*editor.QRes, bool)

type QueryEntry struct {
    Name string
    Min  int
    Fn   queryFunc
}

var (
    QueryItems []QueryEntry
    queryItem  string
)

// queryOperands is the QUERY items that take operands.
var queryOperands = map[string]bool{
    "COLOR": true, "COLOUR": true, "CTLCHAR": true, "CURSOR": true, "KEY": true,
    "MOUSE": true, "DIAGNOSTICS": true, "PA": true, "PENDING": true, "PF": true, "F": true, "POINT": true,
    "PREFIX": true, "RESERVED": true, "SEARCH": true, "SPELLCLASS": true,
    "SYNCOLOR": true, "SYNCOLOUR": true, "SYNONYM": true, "SYNRULE": true,
    "SYNTAX": true,
}

// QueryGet is an item's values for the item word (and operands) in s.
func QueryGet(v *editor.View, s string) (*editor.QRes, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    w, ok := sc.Many(utils.CsLetters)
    if !ok {
        if sc.Match("=") {
            w = "="
        } else {
            editor.MissingOperand(v)
            return nil, false
        }
    }
    n, hasN := sc.Many(utils.CsDigits)
    sc.Blanks()
    args := utils.Trim(sc.TabEnd())
    var it *QueryEntry
    uw := utils.Upper(w)
    // (QUERY F5 is QUERY PF5, but named F5)
    if fKey(w, n) {
        uw = "F"
    }
    for i := range QueryItems {
        q := &QueryItems[i]
        if len(uw) >= q.Min && len(uw) <= len(q.Name) && q.Name[:len(uw)] == uw {
            it = q
            break
        }
    }
    if it == nil {
        editor.Emsg(v, "Invalid QUERY operand: "+w)
        return nil, false
    }
    if it.Name == "PF" || it.Name == "F" || it.Name == "PA" {
        x := n
        if args != "" {
            x += " " + args
        }
        args = x
    } else if hasN {
        editor.Emsg(v, "Invalid QUERY operand: "+w+n)
        return nil, false
    }
    // (an item that takes no operands given some: QUERY ZONE foo)
    if args != "" && !queryOperands[it.Name] {
        editor.BadOperand(v, args)
        return nil, false
    }
    queryItem = it.Name
    r, ok := it.Fn(v, args)
    // (COLOUR and SYNCOLOUR answer by the name they were asked by, so
    // EXTRACT /COLOUR/ gives colour.0, colour.1 ...)
    if ok && r != nil && (it.Name == "COLOUR" || it.Name == "SYNCOLOUR") {
        r.Title = it.Name
    }
    return r, ok
}

// starInt is x as QUERY shows it, * for 0 (no limit: SPAN n, or to the
// end: VERIFY and its areas).
func starInt(x int) string {
    if x == 0 {
        return "*"
    }
    return utils.Itoa(x)
}

// CmdQuery: Query item.
func CmdQuery(v *editor.View, s string) (string, bool) {
    if utils.Trim(s) == "" {
        return editor.MissingOperand(v)
    }
    r, ok := QueryGet(v, s)
    if !ok {
        return editor.Failed()
    }
    // (a value is UTF-8, as EXTRACT gives it; shown, in the file's own
    // characters)
    for _, l := range QueryLinesAll(r) {
        editor.Msg(v, editor.FromUTF8Or(v, l))
    }
    return editor.Succeed()
}

// QueryLinesAll is the text QUERY (and STATUS) shows for result r.
func QueryLinesAll(r *editor.QRes) []string {
    if r.Lines != nil {
        return r.Lines
    }
    if r.Multi {
        if len(r.Vals) == 0 {
            return []string{r.Title + " (none)"}
        }
        var l []string
        for _, x := range r.Vals {
            l = append(l, r.Title+" "+x)
        }
        return l
    }
    s := r.Title
    vals := r.Vals
    if r.Show != nil {
        vals = r.Show
    }
    for _, x := range vals {
        s += " " + x
    }
    return []string{s}
}

// queryLines is the first line QUERY shows for result r.
func queryLines(r *editor.QRes) string { return QueryLinesAll(r)[0] }

// CmdExtract: EXtract /item [operands]/item.../.
func CmdExtract(v *editor.View, s string) (string, bool) {
    if utils.Trim(s) == "" {
        return editor.MissingOperand(v)
    }
    r, ok := ExtractValues(v, s)
    if !ok {
        return editor.Failed()
    }
    for _, e := range r {
        nm := utils.Lower(e.Title)
        out := nm + ".0=" + utils.Itoa(len(e.Vals))
        for i, x := range e.Vals {
            out += " " + nm + "." + utils.Itoa(i+1) + "=" + x
        }
        editor.Msg(v, editor.FromUTF8Or(v, out))
    }
    return editor.Succeed()
}

// ExtractValues is the values of every item in s.
func ExtractValues(v *editor.View, s string) ([]*editor.QRes, bool) {
    editor.TgtFor(v) // (a macro's EXTRACT comes here directly)
    var res []*editor.QRes
    sc := utils.Scan(s)
    sc.Blanks()
    delim, ok := sc.Move(1)
    if !ok {
        return nil, false
    }
    for !sc.AtEnd() {
        part := sc.UptoOrEnd(utils.Cs(delim))
        sc.Move(1)
        if utils.Trim(part) == "" {
            continue
        }
        r, ok := QueryGet(v, part)
        if !ok {
            return nil, false
        }
        res = append(res, r)
    }
    return res, true
}

// STATUS

var StatusItems = []string{"ALT", "APL", "ARBCHAR", "AUTOINDENT", "AUTOSAVE", "BACKUP",
    "CASE", "CLIPBOARD", "CMDLINE", "CTLCHAR", "CURDIR", "SHOWCLASS", "SPELLCLASS",
    "COLPTR", "CURLINE", "CURSOR INSERT", "CURSOR OVERTYPE", "DISPLAY", "ETMODE",
    "FMODE", "FNAME", "FTYPE",
    "FULLREAD", "FUZZY", "GUTTER", "HEX", "IGIT", "IMAGE", "IMPCMSCP", "INDENT",
    "JOURNAL", "LASTLORC", "LINEJOIN", "LINEND", "LSP",
    "MACRO", "MACROPATH",
    "MASK", "MSGLINE", "MSGMODE", "NONDISP", "NULLS", "NUMBER",
    "OCCURRENCES", "PREFIX",
    "RANGE", "RECFM", "REGEX", "REXX", "HIGHLIGHT", "MOUSE", "REMOTE", "SPELL",
    "SCALE",
    "SCOPE", "SELECT", "SEMANTIC", "SERIAL", "SHADOW", "SHOWMATCH",
    "SIDCODE", "SPAN", "SPILL", "TABLINE", "STAY", "SYNONYM", "SYNTAX", "TABSIN",
    "TABDISPLAY", "TEXT",
    "TEXTWRAP", "TIMECHECK", "READONLY", "STAYOPEN", "TITLE", "TOFEOF", "STREAM", "FILLER", "BFSLINE", "TRAILING", "TRUNC", "VARBLANK",
    "WRAP",
    "ZONE", "SCREEN", "TABS", "VERIFY", "COLOR *", "SYNCOLOR *", "PF *",
    "PA *", "ENTER",
    "KEY *",
    "SYNONYM *", "PREFIX SYNONYM *", "RESERVED *", "POINT *"}

func StatusLines(v *editor.View) []string {
    // (in order of the items' names)
    items := append([]string(nil), StatusItems...)
    sort.Strings(items)
    var l []string
    for _, it := range items {
        if r, ok := QueryGet(v, it); ok {
            l = append(l, QueryLinesAll(r)...)
        }
    }
    return l
}

// CmdStatus: STATus [fileid].
func CmdStatus(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    f, ok := editor.FileidArg(sc)
    if !ok {
        return editor.NoCloseQuote(v)
    }
    f = editor.TypedName(v, f)
    sc.Blanks()
    if !sc.AtEnd() {
        return editor.BadOperand(v, sc.TabEnd())
    }
    l := StatusLines(v)
    if f != "" {
        var b strings.Builder
        for _, x := range l {
            b.WriteString(x + "\n")
        }
        if err := os.WriteFile(f, []byte(b.String()), 0666); err != nil {
            return editor.EmsgUTF8(v, "Unable to write '"+f+"'")
        }
        editor.MsgUTF8(v, "Status written to '"+f+"'")
        return editor.Succeed()
    }
    for _, x := range l {
        editor.Msg(v, editor.FromUTF8Or(v, x))
    }
    return editor.Succeed()
}

// The items

func QAlt(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("ALT", utils.Itoa(utils.Imax(0, v.Fd.Alt-v.Fd.AltAuto)), utils.Itoa(v.Fd.Alt))
}

func QAutosave(v *editor.View, a string) (*editor.QRes, bool) {
    // (OFF or the count, the autosave file, the changes since
    // the last autosave, and -- EXTRACT's alone -- where the file goes)
    n := "OFF"
    if v.Autosave != 0 {
        n = utils.Itoa(v.Autosave)
    }
    p, _ := editor.AutosavePath(v, true)
    r, ok := editor.Qr("AUTOSAVE", n, p, utils.Itoa(utils.Imax(0, v.Fd.Alt-v.Fd.AltAuto)), filepath.Dir(p))
    r.Show = r.Vals[:3]
    if v.Autosave == 0 {
        r.Show = r.Vals[:1]
    }
    return r, ok
}

func QHex(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("HEX", editor.OnOff(v.Hex))
}
func QColptr(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("COLPTR", editor.OnOff(v.ColptrOn))
}
func QTabline(v *editor.View, a string) (*editor.QRes, bool) {
    r, ok := editor.Qr("TABLINE", editor.OnOff(v.Tabline != ""), v.TablinePos, utils.Itoa(screenRow(v.TablinePos)))
    r.Show = r.Vals[:2]
    return r, ok
}

func QEnter(v *editor.View, a string) (*editor.QRes, bool) {
    d := editor.KeysOf(v)["ENTER"]
    if d == nil {
        // (EXTRACT: ENTER.0 = 0, as XEDIT has it; QUERY says so)
        r := &editor.QRes{Title: "ENTER", Vals: []string{}}
        r.Show = []string{"UNDEFINED"}
        return r, true
    }
    return editor.Qr("ENTER", d.Mode, editor.ToUTF8(v, d.Str))
}

func QAction(v *editor.View, a string) (*editor.QRes, bool) {
    if v.Fd.Alt > 0 || v.Fd.Upos > 0 || v.Fd.SavedIn {
        v.Fd.Action = true
    }
    return editor.Qr("ACTION", editor.OnOff(v.Fd.Action))
}

func QTol(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("TOL", editor.OnOff(v.Colptr < v.ZoneL))
}

func QEol(v *editor.View, a string) (*editor.QRes, bool) {
    r := v.ZoneR
    if r == 0 {
        r = 0
        if v.Cur >= 1 && v.Cur <= v.Nl() {
            r = len(v.Lt(v.Cur))
        }
    }
    return editor.Qr("EOL", editor.OnOff(v.Colptr > r))
}

func QUniqueid(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("UNIQUEID", utils.Itoa(v.Fd.Uniq)+utils.RightP(utils.Itoa(v.Fd.Autosaves), 5, "0"))
}

func QUntil(v *editor.View, a string) (*editor.QRes, bool) { return editor.Qr("UNTIL", "") }

func QWidth(v *editor.View, a string) (*editor.QRes, bool) {
    n := 0
    for _, l := range v.Fd.Lines {
        if len(l.Text) > n {
            n = len(l.Text)
        }
    }
    return editor.Qr("WIDTH", utils.Itoa(n))
}

func QVersion(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("VERSION", "IEDIT", config.IeditVersion())
}
func QMask(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("MASK", editor.ToUTF8(v, v.Mask))
}

func QEqual(v *editor.View, a string) (*editor.QRes, bool) {
    h := ""
    if len(v.Fd.History) > 0 {
        h = editor.ToUTF8(v, v.Fd.History[0])
    }
    return editor.Qr("=", h)
}

func QOff(v *editor.View, a string) (*editor.QRes, bool) { return editor.Qr(queryItem, "OFF") }
func QArbchar(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("ARBCHAR", editor.OnOff(v.ArbOn), editor.ToUTF8(v, v.ArbChar))
}

func QBackup(v *editor.View, a string) (*editor.QRes, bool) {
    b := v.Fd.Backup
    if b == "" {
        b = ".bak"
    }
    return editor.Qr("BACKUP", editor.OnOff(v.Fd.Backup != ""), b)
}

// QCmdline: QUERY shows the setting; EXTRACT adds the command line's row
// (0 with none).
func QCmdline(v *editor.View, a string) (*editor.QRes, bool) {
    row := 0
    if v.Cmdline != "OFF" {
        row = utils.Imax(0, editor.Scr.Cmdrow)
    }
    r, ok := editor.Qr("CMDLINE", v.Cmdline, utils.Itoa(row))
    r.Show = []string{v.Cmdline}
    return r, ok
}

// screenRow is the screen row position spec (M+1, -3, 2 ...) is.
func screenRow(spec string) int {
    R := editor.Scr.Rows
    if R == 0 {
        R = 24
    }
    row, _ := screen.SpecRow(spec, R)
    return row
}
func QColumn(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("COLUMN", utils.Itoa(v.Colptr))
}

func QDisplay(v *editor.View, a string) (*editor.QRes, bool) {
    h := "*"
    if v.DispHi >= 0 {
        h = utils.Itoa(v.DispHi)
    }
    return editor.Qr("DISPLAY", utils.Itoa(v.DispLo), h)
}

func QEof(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("EOF", editor.OnOff(v.Cur == editor.Eofl(v)))
}
func QTof(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("TOF", editor.OnOff(v.Cur == editor.Tofl(v)))
}
func QTofeof(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("TOFEOF", editor.OnOff(v.Tofeof))
}
func QLastmsg(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("LASTMSG", editor.ToUTF8(v, v.Lastmsg))
}
func QLine(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("LINE", utils.Itoa(v.Cur))
}

// QMouse: QUERY MOUSE [*|key] -- MOUSE ON|OFF, or what the mouse keys (or
// one) do.
func QMouse(v *editor.View, a string) (*editor.QRes, bool) {
    a = utils.Upper(utils.TrimBoth(a))
    if a == "" {
        return editor.Qr("MOUSE", editor.OnOff(editor.Scr.Mouse))
    }
    t := keyBindings(v)
    if a == "*" {
        l := []string{editor.OnOff(editor.Scr.Mouse)}
        var ks []string
        for k := range t {
            if screen.IsMouseKey(k) {
                ks = append(ks, k)
            }
        }
        sort.Strings(ks)
        for _, k := range ks {
            l = append(l, padKey(k, 8)+" "+t[k])
        }
        return editor.QrLines("MOUSE", l)
    }
    canon, ok := screen.MouseKeyCanon(a, true)
    if !ok {
        editor.Emsg(v, "Invalid operand: "+a)
        return nil, false
    }
    x, ok := t[canon]
    if !ok {
        x = "(none)"
    }
    return editor.Qr("MOUSE", canon, x)
}

func QBlock(v *editor.View, a string) (*editor.QRes, bool) {
    e, ok := blockEnds()
    if !ok {
        return editor.Qr("BLOCK", "NONE")
    }
    st := func(x int) string {
        if x == 0 {
            return "*"
        }
        return utils.Itoa(x)
    }
    return editor.Qr("BLOCK", Blk.Kind, utils.Itoa(e[0]), st(e[1]), utils.Itoa(e[2]), st(e[3]), Blk.View.Fname)
}

func QHighlight(v *editor.View, a string) (*editor.QRes, bool) {
    h := v.Highlight
    if h == nil {
        return editor.Qr("HIGHLIGHT", "OFF")
    }
    if h.Kind == "SELECT" {
        return editor.Qr("HIGHLIGHT", "SELECT", utils.Itoa(h.N), utils.Itoa(h.M))
    }
    return editor.Qr("HIGHLIGHT", h.Kind)
}

func QLinend(v *editor.View, a string) (*editor.QRes, bool) {
    c := v.Linend
    if c == "" {
        c = "#"
    }
    return editor.Qr("LINEND", editor.OnOff(v.Linend != ""), editor.ToUTF8(v, c))
}

func QRegex(v *editor.View, a string) (*editor.QRes, bool) {
    c := v.Rxchar
    if c == "" {
        c = "`"
    }
    return editor.Qr("REGEX", editor.OnOff(v.Rxchar != ""), editor.ToUTF8(v, c))
}

func QMsgmode(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("MSGMODE", editor.OnOff(v.Msgmode), "LONG")
}

func QNbfile(v *editor.View, a string) (*editor.QRes, bool) {
    if editor.Ring == nil {
        return editor.Qr("NBFILE", "1")
    }
    return editor.Qr("NBFILE", utils.Itoa(len(editor.Ring)))
}

func QNondisp(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("NONDISP", editor.NondispChar)
}
func QNumber(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("NUMBER", editor.OnOff(v.Number))
}
func QRange(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("RANGE", utils.Itoa(editor.Firstl(v)), utils.Itoa(editor.Lastl(v)))
}

func QScope(v *editor.View, a string) (*editor.QRes, bool) {
    if v.ScopeAll {
        return editor.Qr("SCOPE", "ALL")
    }
    return editor.Qr("SCOPE", "DISPLAY")
}

// QScreen: QUERY SCREEN -- how the screen is split: SIZE and each screen's
// rows (one above the other), WIDTH and each one's columns (side by side),
// or DEFINE and each one's lines, columns, row and column.
func QScreen(v *editor.View, a string) (*editor.QRes, bool) {
    if screen.Kind == "D" {
        r := &editor.QRes{Title: "SCREEN", Vals: []string{"DEFINE"}}
        for _, d := range screen.Defs {
            r.Vals = append(r.Vals, utils.Itoa(d[0]), utils.Itoa(d[1]), utils.Itoa(d[2]), utils.Itoa(d[3]))
        }
        return r, true
    }
    k := "SIZE"
    if screen.Kind == "V" {
        k = "WIDTH"
    }
    r := &editor.QRes{Title: "SCREEN", Vals: []string{k}}
    for _, s := range editor.Screens {
        if screen.Kind == "V" {
            r.Vals = append(r.Vals, utils.Itoa(s.Cols))
        } else {
            r.Vals = append(r.Vals, utils.Itoa(s.Rows))
        }
    }
    if len(r.Vals) == 1 {
        n := editor.Scr.Rows
        if n == 0 {
            n = 24
        }
        r.Vals = append(r.Vals, utils.Itoa(n))
    }
    return r, true
}

func QShadow(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("SHADOW", editor.OnOff(v.Shadow))
}
func QVershift(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("VERSHIFT", utils.Itoa(v.Hshift))
}
func QTrailing(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("TRAILING", v.Fd.Trailing)
}
func QSize(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("SIZE", utils.Itoa(v.Nl()))
}
func QLastlorc(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("LASTLORC", editor.ToUTF8(v, v.Lastlorc))
}

func QSpill(v *editor.View, a string) (*editor.QRes, bool) {
    if v.Spill == "" {
        return editor.Qr("SPILL", "OFF")
    }
    return editor.Qr("SPILL", v.Spill)
}

func QStay(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("STAY", editor.OnOff(v.Stay))
}
func QTextwrap(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("TEXTWRAP", editor.OnOff(v.Textwrap))
}
func QTimecheck(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("TIMECHECK", editor.OnOff(v.Fd.Timecheck))
}
func QTrunc(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("TRUNC", starInt(v.Trunc))
}
func QVarblank(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("VARBLANK", editor.OnOff(v.Varblank))
}
func QWrap(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("WRAP", editor.OnOff(v.Wrap))
}
func QZone(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("ZONE", utils.Itoa(v.ZoneL), starInt(v.ZoneR))
}

func QCase(v *editor.View, a string) (*editor.QRes, bool) {
    c, i := "MIXED", "RESPECT"
    if v.CaseUpper {
        c = "UPPERCASE"
    }
    if v.CaseIgnore {
        i = "IGNORE"
    }
    return editor.Qr("CASE", c, i)
}

// QCurline: QUERY CURLINE -- SET CURLINE's setting, the current line's row
// on the screen, and (EXTRACT) its text.
func QCurline(v *editor.View, a string) (*editor.QRes, bool) {
    text := ""
    if editor.Firstl(v) <= v.Cur && v.Cur <= editor.Lastl(v) {
        text = editor.ToUTF8(v, v.Lt(v.Cur))
    }
    R := editor.Scr.Rows
    if R == 0 {
        R = 24
    }
    row, _ := screen.SpecRow(v.Curline, R)
    // (changed or inserted this session -- ON -- and which:
    // OLD or NEW, CHANGED or not; and the selection level)
    sel, alt, state := 0, "OFF", "OLD"
    if v.Cur >= 1 && v.Cur <= v.Nl() {
        ln := v.Ln(v.Cur)
        sel = ln.Sel
        if ln.Added {
            state = "NEW"
        }
        if ln.Chg {
            state += " CHANGED"
        }
        if ln.Added || ln.Chg {
            alt = "ON"
        }
    }
    // (QUERY shows the setting, as SET CURLINE takes it; EXTRACT gives
    // all: the setting, its row, the line, ...)
    r, ok := editor.Qr("CURLINE", v.Curline, utils.Itoa(row), text, alt, state, utils.Itoa(sel))
    r.Show = []string{"ON", v.Curline}
    return r, ok
}

// RawLine is a line as the file holds it (tabs and characters as on disk).
func RawLine(v *editor.View, l int) string { return editor.RawText(v, v.Lt(l)) }

// QCursor: QUERY CURSOR [INSERT|OVERTYPE] -- where the cursor is, on the
// screen and in the file, and where it was at the attention; with a mode,
// the cursor's shape for it.
func QCursor(v *editor.View, a string) (*editor.QRes, bool) {
    if a != "" {
        var m string
        if utils.Abbrev(a, "INSERT", 3) {
            m = "INSERT"
        } else if utils.Abbrev(a, "OVERTYPE", 4) {
            m = "OVERTYPE"
        } else {
            editor.BadOperand(v, a)
            return nil, false
        }
        c := screen.CursorShapes()[m]
        return &editor.QRes{Title: "CURSOR", Vals: []string{m, c[0], c[1]}}, true
    }
    s := []int{-1, -1}
    if v.Aidscr != nil {
        s = v.Aidscr
    }
    p := []int{-1, -1}
    if v.Aidpos != nil {
        p = []int{v.Aidpos[0], v.Aidpos[1]}
        if p[1] == 0 {
            p[1] = -1
        }
    }
    // (where it is, and .5-.8 where it was at the attention --
    // the same here: a CURSOR command moves it only when the screen is
    // shown -- and .9 its priority)
    r, ok := editor.Qr("CURSOR", utils.Itoa(s[0]), utils.Itoa(s[1]), utils.Itoa(p[0]), utils.Itoa(p[1]),
        utils.Itoa(s[0]), utils.Itoa(s[1]), utils.Itoa(p[0]), utils.Itoa(p[1]), "0")
    r.Show = r.Vals[:4]
    return r, ok
}

func QFname(v *editor.View, a string) (*editor.QRes, bool) {
    _, n, _ := editor.FileParts(v.Fname)
    return editor.Qr("FNAME", n)
}

func QFtype(v *editor.View, a string) (*editor.QRes, bool) {
    _, _, t := editor.FileParts(v.Fname)
    return editor.Qr("FTYPE", t)
}

// QMemory: QUERY MEMORY -- is the file only in memory (IEDIT (MEMORY, a
// macro's list), not one on disk?
func QMemory(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("MEMORY", editor.OnOff(v.Fd.Memory))
}

func QFmode(v *editor.View, a string) (*editor.QRes, bool) {
    m, _, _ := editor.FileParts(v.Fname)
    return editor.Qr("FMODE", m)
}

func QLength(v *editor.View, a string) (*editor.QRes, bool) {
    if v.Cur >= 1 && v.Cur <= v.Nl() {
        // (in characters, a tab one, as in the file -- not its bytes: é
        // is one)
        // (TABSIN OFF: byte FF a character, not a tab's filler)
        if v.Fd.Tabsin == 0 {
            return editor.Qr("LENGTH", utils.Itoa(len(v.Lt(v.Cur))))
        }
        return editor.Qr("LENGTH", utils.Itoa(len(editor.TabCompress(v.Lt(v.Cur)))))
    }
    return editor.Qr("LENGTH", "0")
}

// QLscreen: QUERY LSCREEN -- the current logical screen's size and place,
// and the terminal's size.
func QLscreen(v *editor.View, a string) (*editor.QRes, bool) {
    r, c := editor.Scr.Rows, editor.Scr.Cols
    if r == 0 {
        r = 24
    }
    if c == 0 {
        c = 80
    }
    // (the logical screen the view is in, and where it is on the terminal)
    lr, lc, top, lft := r, c, 1, 1
    for _, s := range editor.Screens {
        if s.View == v && s.Rows > 0 {
            lr, lc, top, lft = s.Rows, s.Cols, s.Top, s.Left
            break
        }
    }
    return editor.Qr("LSCREEN", utils.Itoa(lr), utils.Itoa(lc), utils.Itoa(top), utils.Itoa(lft), utils.Itoa(r), utils.Itoa(c))
}

func QMsgline(v *editor.View, a string) (*editor.QRes, bool) {
    o, ov := "ON", ""
    if v.Msgoff {
        o = "OFF"
    }
    if v.Msgoverlay {
        ov = "OVERLAY"
    }
    // (EXTRACT's .4 is OVERLAY or null; QUERY shows it only if it is)
    r, ok := editor.Qr("MSGLINE", o, v.Msgpos, utils.Itoa(v.Msgline), ov)
    if ov == "" {
        r.Show = r.Vals[:3]
    }
    return r, ok
}

// QPrefix: QUERY PREFIX [SYNONYM name|*] -- the prefix area's setting, or
// prefix synonyms.
func QPrefix(v *editor.View, a string) (*editor.QRes, bool) {
    w := editor.WordList(a)
    if len(w) > 0 && utils.Abbrev(utils.Upper(w[0]), "SYNONYM", 1) {
        if len(w) < 2 || utils.Upper(w[1]) == "*" {
            var l []string
            var ks []string
            for k := range PrefixSyns {
                ks = append(ks, k)
            }
            sort.Strings(ks)
            for _, k := range ks {
                l = append(l, k+" "+PrefixSyns[k])
            }
            return editor.QrLines("PREFIX SYNONYM", l)
        }
        k := utils.Upper(w[1])
        s, ok := PrefixSyns[k]
        if !ok {
            s = k
        }
        return editor.Qr("PREFIX SYNONYM", k, s)
    }
    p := v.Prefix
    if p == "" {
        p = "LEFT"
    }
    return editor.Qr("PREFIX", editor.OnOff(v.Prefix != ""), p)
}

// QReserved: QUERY RESERVED [*] -- the rows reserved; with *, each one's
// color and text.
func QReserved(v *editor.View, a string) (*editor.QRes, bool) {
    var ks []string
    for k := range v.Reserved {
        ks = append(ks, k)
    }
    sort.Strings(ks)
    // (the rows reserved, one value; with *, a line for each:
    // row, color, extended highlighting, symbol set, HIGH|NOHIGH, text)
    if utils.TrimBoth(a) != "*" {
        return editor.Qr("RESERVED", strings.Join(ks, " "))
    }
    var l []string
    for _, k := range ks {
        x := v.Reserved[k]
        c := x.C
        if c == nil {
            c = editor.NewColor("DEFAULT", "NONE", false)
        }
        name, high := c.Name, "NOHIGH"
        if c.Bg != "" {
            name += " ON " + c.Bg
        }
        if c.High {
            high = "HIGH"
        }
        l = append(l, k+" "+name+" "+c.Ext+" PS0 "+high+" "+editor.ToUTF8(v, x.Text))
    }
    return editor.QrLines("RESERVED", l)
}

// QRing: QUERY RING -- how many files are in the ring, then a line for
// each: its name, size, line, column and changes.
func QRing(v *editor.View, a string) (*editor.QRes, bool) {
    l := editor.Ring
    if l == nil {
        l = []*editor.View{v}
    }
    // (EXTRACT's .1 how many, then a line for each file;
    // QUERY says how many, then the lines)
    out := []string{utils.Itoa(len(l))}
    for _, x := range l {
        out = append(out, x.Fname+" Size="+utils.Itoa(x.Nl())+" Line="+utils.Itoa(x.Cur)+" Col="+utils.Itoa(x.Colptr)+
            " Alt="+utils.Itoa(x.Fd.Alt))
    }
    r := &editor.QRes{Title: "RING", Vals: out}
    r.Lines = append([]string{utils.Itoa(len(l)) + " file(s) in storage"}, out[1:]...)
    return r, true
}

func QScale(v *editor.View, a string) (*editor.QRes, bool) {
    r, ok := editor.Qr("SCALE", editor.OnOff(v.Scale != ""), v.ScalePos, utils.Itoa(screenRow(v.ScalePos)))
    r.Show = r.Vals[:2]
    return r, ok
}

func QSelect(v *editor.View, a string) (*editor.QRes, bool) {
    m := 0
    for _, l := range v.Fd.Lines {
        if l.Sel > m {
            m = l.Sel
        }
    }
    c := 0
    if v.Cur >= 1 && v.Cur <= v.Nl() {
        c = v.Ln(v.Cur).Sel
    }
    return editor.Qr("SELECT", utils.Itoa(c), utils.Itoa(m))
}

func QSpan(v *editor.View, a string) (*editor.QRes, bool) {
    b := "NOBLANK"
    if v.SpanBlank {
        b = "BLANK"
    }
    return editor.Qr("SPAN", editor.OnOff(v.SpanOn), b, starInt(v.SpanN))
}

func QTabs(v *editor.View, a string) (*editor.QRes, bool) {
    // (one value: the columns)
    var l []string
    for _, t := range v.Tabs {
        l = append(l, utils.Itoa(t))
    }
    return editor.Qr("TABS", strings.Join(l, " "))
}

// QCtlchar: CTLchar [c] -- ON|OFF, the escape character and the control
// characters; for c, PROTECT|NOPROTECT, its color, extended highlighting,
// HIGH|NOHIGH|INVISIBLE and PS0 (OFF if there are none; nothing if c is
// not one).
func QCtlchar(v *editor.View, a string) (*editor.QRes, bool) {
    a = utils.TrimBoth(a)
    if v.CtlEsc == "" && len(v.Ctl) == 0 {
        return editor.Qr("CTLCHAR", "OFF")
    }
    if a == "" {
        var ks []byte
        for k := range v.Ctl {
            ks = append(ks, k)
        }
        sort.Slice(ks, func(i, j int) bool { return ks[i] < ks[j] })
        return editor.Qr("CTLCHAR", "ON", editor.ToUTF8(v, v.CtlEsc), editor.ToUTF8(v, string(ks)))
    }
    if len(a) != 1 {
        editor.BadOperand(v, a)
        return nil, false
    }
    d := v.Ctl[a[0]]
    if d == nil {
        return &editor.QRes{Title: "CTLCHAR", Vals: []string{}}, true
    }
    p := "PROTECT"
    if !d.Prot {
        p = "NOPROTECT"
    }
    h := "NOHIGH"
    switch {
    case d.Invisible:
        h = "INVISIBLE"
    case d.C.High:
        h = "HIGH"
    }
    // (a background as SET CTLCHAR takes it, and RESERVED shows it)
    name := d.C.Name
    if d.C.Bg != "" {
        name += " ON " + d.C.Bg
    }
    return editor.Qr("CTLCHAR", p, name, d.C.Ext, h, "PS0")
}

func QLinejoin(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("LINEJOIN", editor.OnOff(v.Fd.LineJoin))
}

func QIndent(v *editor.View, a string) (*editor.QRes, bool) {
    switch {
    case v.Fd.Indent > 0:
        return editor.Qr("INDENT", utils.Itoa(v.Fd.Indent))
    case v.Fd.Indent < 0:
        return editor.Qr("INDENT", "AUTO")
    }
    return editor.Qr("INDENT", "OFF")
}

func QTabsin(v *editor.View, a string) (*editor.QRes, bool) {
    n := v.Fd.Tabsin
    if n == 0 {
        n = 8
    }
    return editor.Qr("TABSIN", editor.OnOff(v.Fd.Tabsin != 0), utils.Itoa(n))
}

func QTabdisplay(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("TABDISPLAY", editor.OnOff(v.Tabdisplay))
}

func QTarget(v *editor.View, a string) (*editor.QRes, bool) {
    // (the line and column of the first character found, and
    // of the last)
    t := []int{-1, -1, -1, -1}
    if len(v.Lasttarget) == 4 {
        t = v.Lasttarget
    }
    return editor.Qr("TARGET", utils.Itoa(t[0]), utils.Itoa(t[1]), utils.Itoa(t[2]), utils.Itoa(t[3]))
}

func QVerify(v *editor.View, a string) (*editor.QRes, bool) {
    // (ON|OFF, then the columns, one value)
    if v.VerifyAreas == nil {
        return editor.Qr("VERIFY", editor.OnOff(v.VerifyOn), utils.Itoa(v.VerifyL)+" "+starInt(v.VerifyR))
    }
    var l []string
    for _, x := range v.VerifyAreas {
        if x.Hex {
            l = append(l, "H")
        }
        l = append(l, utils.Itoa(x.First), starInt(x.Last))
    }
    return editor.Qr("VERIFY", editor.OnOff(v.VerifyOn), strings.Join(l, " "))
}

var miscInit = map[string]string{"IMAGE": "ON", "IMPCMSCP": "ON", "REMOTE": "ON",
    "RECFM": "V", "SERIAL": "OFF 10 10", "SIDCODE": ""}

// qMisc: options with no effect here: as set, or the initial setting.
// qFlscreen: FLSCREEN: the first and last lines of the file on the
// screen (0 0 with none).
func QFlscreen(v *editor.View, a string) (*editor.QRes, bool) {
    lo, hi := 0, 0
    for l := range v.Shown {
        if l >= editor.Firstl(v) && l <= editor.Lastl(v) {
            if lo == 0 || l < lo {
                lo = l
            }
            hi = utils.Imax(hi, l)
        }
    }
    return editor.Qr("FLSCREEN", utils.Itoa(lo), utils.Itoa(hi))
}

// QInpmode: INPMODE: ON in input mode (INPUT, REPLACE, POWERINP).
func QInpmode(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("INPMODE", editor.OnOff(v.Inputmode != ""))
}

// QNbscope: NBSCOPE: how many lines SCOPE has (in the range), and which
// of them the current line is (0 if it is not one).
func QNbscope(v *editor.View, a string) (*editor.QRes, bool) {
    n, at := 0, 0
    for l := editor.Firstl(v); l <= editor.Lastl(v); l++ {
        if editor.InScope(v, l) {
            n++
            if l == v.Cur {
                at = n
            }
        }
    }
    return editor.Qr("NBSCOPE", utils.Itoa(n), utils.Itoa(at))
}

// QTerminal: TERMINAL: always DISPLAY (a full-screen editor).
func QTerminal(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("TERMINAL", "DISPLAY")
}

// QMisc answers the QUERY items of SET options that do nothing here (APL,
// SERIAL ...): the value they were set to.
func QMisc(v *editor.View, a string) (*editor.QRes, bool) {
    if x, ok := MiscOf(v, queryItem)[queryItem]; ok {
        if queryItem == "SERIAL" {
            // (OFF or the serial, the increment, the start)
            return editor.Qr(queryItem, strings.Fields(editor.ToUTF8(v, x))...)
        }
        return editor.Qr(queryItem, editor.ToUTF8(v, x))
    }
    if x, ok := miscInit[queryItem]; ok {
        if queryItem == "SERIAL" {
            return editor.Qr(queryItem, strings.Fields(x)...)
        }
        return editor.Qr(queryItem, x)
    }
    return editor.Qr(queryItem, "OFF")
}

// colorText is the line QUERY COLOR (and SYNCOLOR) gives for area or class
// name with color c: name, color, background, extended highlighting, HIGH
// or NOHIGH, and with ps the PS0 XEDIT shows.
func colorText(name string, c *editor.Color, ps bool) string {
    s := utils.Left(name, 8) + " " + c.Name
    if c.Bg != "" {
        s += " ON " + c.Bg
    }
    s += " " + c.Ext + " "
    if c.High {
        s += "HIGH"
    } else {
        s += "NOHIGH"
    }
    if ps {
        s += " PS0"
    }
    return s
}

// QColor: QUERY COLOR [area|*] -- the color of an area, or a line for
// each.
func QColor(v *editor.View, a string) (*editor.QRes, bool) {
    a = utils.Upper(utils.TrimBoth(a))
    var areas []string
    if a == "*" || a == "" {
        for k := range editor.ColorsOf(v) {
            areas = append(areas, k)
        }
        sort.Strings(areas)
    } else {
        found := false
        for _, x := range editor.ColorAreas {
            if len(a) >= x.Min && len(a) <= len(x.Name) && x.Name[:len(a)] == a {
                areas = []string{x.Name}
                found = true
                break
            }
        }
        if !found {
            editor.BadOperand(v, a)
            return nil, false
        }
    }
    var l []string
    for _, ar := range areas {
        c := editor.ColorsOf(v)[ar]
        if c == nil {
            c = editor.NewColor("DEFAULT", "NONE", false)
        }
        l = append(l, colorText(ar, c, true))
    }
    if len(areas) == 1 {
        // (one area: EXTRACT's color, extended highlighting,
        // HIGH|NOHIGH and symbol set apart; QUERY the line)
        c := editor.ColorsOf(v)[areas[0]]
        if c == nil {
            c = editor.NewColor("DEFAULT", "NONE", false)
        }
        name := c.Name
        if c.Bg != "" {
            name += " ON " + c.Bg
        }
        high := "NOHIGH"
        if c.High {
            high = "HIGH"
        }
        r, ok := editor.Qr("COLOR", name, c.Ext, high, "PS0")
        r.Show = []string{l[0]}
        return r, ok
    }
    return editor.QrLines("COLOR", l)
}

// QSyncolor: QUERY SYNCOLOR [class|*] -- the color of a syntax class, or a
// line for each: SET SYNCOLOR's, else the grammar's.
func QSyncolor(v *editor.View, a string) (*editor.QRes, bool) {
    a = utils.Upper(utils.TrimBoth(a))
    var names []string
    if a == "*" || a == "" {
        set := map[string]bool{}
        for k := range editor.Syncolors {
            set[k] = true
        }
        for k := range editor.SynDefcolors {
            set[k] = true
        }
        for k := range set {
            names = append(names, k)
        }
        sort.Strings(names)
    } else {
        names = []string{a}
    }
    var l []string
    for _, n := range names {
        c := editor.Syncolors[n]
        if c == nil {
            c = editor.SynDefcolors[n]
        }
        if c == nil {
            continue
        }
        l = append(l, colorText(n, c, false))
    }
    if !(a == "*" || a == "") {
        // (one class: EXTRACT's color, extended highlighting and
        // HIGH|NOHIGH apart, as COLOR's; QUERY the line)
        c := editor.Syncolors[a]
        if c == nil {
            c = editor.SynDefcolors[a]
        }
        if c == nil {
            r, ok := editor.Qr("SYNCOLOR", "OFF")
            r.Show = []string{a + " OFF"}
            return r, ok
        }
        name := c.Name
        if c.Bg != "" {
            name += " ON " + c.Bg
        }
        high := "NOHIGH"
        if c.High {
            high = "HIGH"
        }
        r, ok := editor.Qr("SYNCOLOR", name, c.Ext, high)
        r.Show = []string{l[0]}
        return r, ok
    }
    return editor.QrLines("SYNCOLOR", l)
}

func QPf(v *editor.View, a string) (*editor.QRes, bool) { return qAidkey(v, a, "PF", "PF", 24) }

// QF: QUERY Fn, one function key by its F name (the list of them all is
// QUERY PF's, by XEDIT's names).
func QF(v *editor.View, a string) (*editor.QRes, bool) {
    if t := utils.TrimBoth(a); t == "" || t == "*" {
        editor.Emsg(v, "Invalid QUERY operand: F (QUERY Fn, or QUERY PF for them all)")
        return nil, false
    }
    return qAidkey(v, a, "PF", "F", 24)
}
func QPa(v *editor.View, a string) (*editor.QRes, bool) { return qAidkey(v, a, "PA", "PA", 3) }

// qAidkey: QUERY PF|PA [n|*], QUERY Fn (kind PF or PA, most keys of
// it; named name: QUERY F5 answers as F5, QUERY PF5 as PF5) -- what key
// n is given, or a line for each key given something.
func qAidkey(v *editor.View, a, kind, name string, most int) (*editor.QRes, bool) {
    a = utils.TrimBoth(a)
    if a == "*" || a == "" {
        var l []string
        for n := 1; n <= most; n++ {
            if d := editor.KeysOf(v)[kind+utils.Itoa(n)]; d != nil {
                l = append(l, name+utils.RightP(utils.Itoa(n), 2, "0")+" "+utils.Left(d.Mode, 6)+" "+editor.ToUTF8(v, d.Str))
            }
        }
        return editor.QrLines(name, l)
    }
    n, ok := editor.Number(a)
    if !ok || n < 1 || n > most {
        editor.Emsg(v, "Invalid operand: "+name+a)
        return nil, false
    }
    d := editor.KeysOf(v)[kind+utils.Itoa(n)]
    if d == nil {
        // (given a function or command by SET KEY or KEYDEF: S-F1 for
        // PF13)
        if kind == "PF" {
            t := keyBindings(v)
            for k, x := range screen.KeymapOf(v).Aid {
                if b, ok := t[k]; ok && x == kind+utils.Itoa(n) {
                    return editor.Qr(name+utils.Itoa(n), "KEY", k, b)
                }
            }
        }
        return editor.Qr(name+utils.Itoa(n), "UNDEFINED")
    }
    return editor.Qr(name+utils.Itoa(n), d.Mode, editor.ToUTF8(v, d.Str))
}

// keyBindings is what each key of view v's keys is given, as QUERY KEY
// shows it: a function's name, or COMMAND or KEYDEF and its text.
func keyBindings(v *editor.View) map[string]string {
    t := map[string]string{}
    for k, f := range screen.KeymapOf(v).Fn {
        t[k] = f
    }
    for k, c := range screen.KeymapOf(v).Cmd {
        m := ""
        if x := screen.KeymapOf(v).Mode[k]; x != "" {
            m = x + " "
        }
        if sep, ok := screen.KeymapOf(v).Sep[k]; ok {
            t[k] = "KEYDEF " + m + editor.ToUTF8(v, sep) + " " + editor.ToUTF8(v, c)
        } else {
            t[k] = "COMMAND " + m + editor.ToUTF8(v, c)
        }
    }
    return t
}

// padKey is key name k blanked out to w columns, if it is shorter.
func padKey(k string, w int) string {
    if len(k) < w {
        return utils.Left(k, w)
    }
    return k
}

// QKey: QUERY KEY [context] name|* -- what a key does (its function or
// command, and the contexts where it does something else), or every key
// given something.
func QKey(v *editor.View, a string) (*editor.QRes, bool) {
    ctx, a := screen.KeyContextSplit(a)
    a = screen.CanonKeyName(utils.Upper(utils.TrimBoth(a)))
    t := keyBindings(v)
    fns := screen.KeymapOf(v).Fn
    // (a setting as shown: what a function does -- and where it does
    // something different, where)
    shown := func(k string) string {
        x := t[k]
        if f, ok := fns[k]; ok {
            x += keyFuncNote(f)
        }
        return x
    }
    // (a context's setting: "CMDLINE: COMMAND ?")
    line := func(k string) string {
        if c := screen.KeyCtxOf(k); c != "" {
            return padKey(screen.KeyBare(k), 8) + " " + c + ": " + shown(k)
        }
        return padKey(k, 8) + " " + shown(k)
    }
    if a == "*" || a == "" {
        // (each key's setting for everywhere, then its contexts'; and
        // Esc, which is fixed)
        var l []string
        for _, k := range screen.KeyBindingsSorted(t) {
            l = append(l, line(k))
        }
        l = append(l, padKey("ESC", 8)+" (fixed: "+keyEscNote+")")
        return editor.QrLines("KEY", l)
    }
    // (for everywhere: its setting, else the PF key it is, else none)
    everywhere := func() string {
        if x, ok := t[a]; ok {
            return x
        }
        if p := keyAid(v, a); p != "" {
            if d := editor.KeysOf(v)[p]; d != nil {
                return editor.FName(p) + " " + d.Mode + " " + editor.ToUTF8(v, d.Str)
            }
            return editor.FName(p) + " UNDEFINED"
        }
        return "(none)"
    }
    if ctx != "" {
        // (what the key does there: its setting for the context, else
        // for everywhere)
        if x, ok := t[ctx+":"+a]; ok {
            return editor.Qr("KEY", ctx, a, x)
        }
        return editor.Qr("KEY", ctx, a, everywhere())
    }
    r, ok := editor.Qr("KEY", a, everywhere())
    // (QUERY shows the contexts' settings too, one line each)
    if cs := screen.KeyContextsGiven(v, a); len(cs) > 0 {
        r.Lines = []string{"KEY " + a + " " + everywhere()}
        for _, c := range cs {
            r.Lines = append(r.Lines, "KEY "+a+" "+c+": "+t[c+":"+a])
        }
    }
    return r, ok
}

// QPoint: QUERY POINT [*] -- the names of the current line, or (*) every
// named line and its number.
func QPoint(v *editor.View, a string) (*editor.QRes, bool) {
    ks := editor.SortedKeys(v.Points)
    var l []string
    if utils.TrimBoth(a) == "*" {
        for _, k := range ks {
            l = append(l, "."+k+" "+utils.Itoa(v.Points[k]))
        }
        return editor.QrLines("POINT", l)
    }
    for _, k := range ks {
        if v.Points[k] == v.Cur {
            l = append(l, "."+k)
        }
    }
    if l == nil {
        l = []string{}
    }
    return &editor.QRes{Title: "POINT", Vals: l}, true
}

// QSyntax: QUERY SYNTAX [*] -- the grammar coloring the file (OFF, AUTO
// ...), or (*) every grammar there is and its extensions.
func QSyntax(v *editor.View, a string) (*editor.QRes, bool) {
    if utils.TrimBoth(a) == "*" {
        var l []string
        for _, s := range syntax.Syntaxes {
            n := s.Name
            for _, e := range s.Exts {
                n += " " + e
            }
            l = append(l, n)
        }
        return editor.QrLines("SYNTAX", l)
    }
    n := ""
    if syntax.Of(v.Fd) != nil {
        n = syntax.Of(v.Fd).Name
    }
    if v.Fd.SynAuto {
        if n == "" {
            n = "NONE"
        }
        return editor.Qr("SYNTAX", "AUTO", n)
    }
    if n == "" {
        n = "OFF"
    }
    return editor.Qr("SYNTAX", n)
}

// QSearch: QUERY SEARCH target -- every line of the file a string target
// matches (as LOCATE would: CASE, ZONE, ARBCHAR, regular expressions in
// backquotes), in order, whatever is shown: "line column text", the
// column of the first match (as the screen counts), the text as it is in
// the file.  The current line does not move.  For macros that search
// the files being edited: EXTRACT ,SEARCH /text/, (EXTRACT's items set
// off by a character the target does not use).
func QSearch(v *editor.View, a string) (*editor.QRes, bool) {
    editor.TgtFor(v)
    sc := utils.Scan(a)
    sc.Blanks()
    t, ok := editor.TgtScan(sc)
    sc.Blanks()
    if !ok || t.Kind != editor.TkString || !sc.AtEnd() {
        editor.BadOperand(v, a)
        return nil, false
    }
    var out []string
    for l := editor.Firstl(v); l <= editor.Lastl(v) && len(out) < 10000; l++ {
        if !editor.LineMatches(v, l, t.Terms) {
            continue
        }
        col := 1
        for _, x := range t.Terms {
            if !x.Negate {
                if fr, ok := editor.StrFind(v, v.Lt(l), x.Needle, 1); ok {
                    col = fr.Col
                    break
                }
            }
        }
        out = append(out, utils.Itoa(l)+" "+utils.Itoa(col)+" "+editor.ToUTF8(v, v.Lt(l)))
    }
    return editor.QrLines("SEARCH", out)
}

// QSynonym: QUERY SYNONYM [name|*] -- SYNONYM ON|OFF, or the synonyms
// (one, or all).
func QSynonym(v *editor.View, a string) (*editor.QRes, bool) {
    a = utils.TrimBoth(a)
    if utils.Upper(a) == "" {
        return editor.Qr("SYNONYM", editor.OnOff(!v.SynonymOff))
    }
    if a == "*" {
        ss := append([]*editor.Synonym(nil), editor.Synonyms...)
        sort.Slice(ss, func(i, j int) bool { return ss[i].Name < ss[j].Name })
        var l []string
        // (name, abbreviation, LINEND c if it has one, definition)
        for _, s := range ss {
            le := ""
            if s.Linend != "" {
                le = "LINEND " + s.Linend + " "
            }
            l = append(l, s.Name+" "+utils.Itoa(s.Min)+" "+le+s.Def)
        }
        return editor.QrLines("SYNONYM", l)
    }
    s := editor.SynonymLookupView(v, a)
    if s == nil {
        u := strings.ToUpper(editor.ToUTF8(v, a))
        r, ok := editor.Qr("SYNONYM", u, utils.Itoa(utf8.RuneCountInString(u)), u, "")
        r.Show = r.Vals[:3]
        return r, ok
    }
    // (.4 the line-end character, null if none; QUERY shows it if any)
    r, ok := editor.Qr("SYNONYM", s.Name, utils.Itoa(s.Min), s.Def, s.Linend)
    if s.Linend == "" {
        r.Show = r.Vals[:3]
    }
    return r, ok
}
