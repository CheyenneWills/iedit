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

package main

import (
    "os"
    "path/filepath"
    "sort"
    "strings"
    "unicode/utf8"
)

// QRes is a query result: QUERY shows title and the values; lines: one
// line each.  Values are UTF-8 (as EXTRACT gives them to a macro), not
// the file's own characters.
type QRes struct {
    title string
    vals  []string
    multi bool
    show  []string // what QUERY and STATUS show, if not vals (EXTRACT's)
    lines []string // ... or the lines they show, whole (QUERY RING)
}

type queryFunc func(v *View, a string) (*QRes, bool)

type queryEntry struct {
    name string
    min  int
    fn   queryFunc
}

var (
    queryItems []queryEntry
    queryItem  string
)

// queryInit makes the table of QUERY (and EXTRACT) items: each name, its
// shortest abbreviation and the function that answers it.
func queryInit() {
    queryItems = []queryEntry{
        {"ALT", 3, qAlt}, {"APL", 3, qMisc},
        {"ARBCHAR", 3, qArbchar}, {"AUTOSAVE", 2, qAutosave},
        {"BACKUP", 4, qBackup}, {"CASE", 4, qCase}, {"CLIPBOARD", 4, qClipboard},
        {"CMDLINE", 3, qCmdline}, {"COLOR", 5, qColor},
        {"COLOUR", 6, qColor}, {"COLUMN", 3, qColumn},
        {"CURLINE", 4, qCurline}, {"CURSOR", 4, qCursor}, {"CURDIR", 4, qCurdir},
        {"DISPLAY", 4, qDisplay}, {"EOF", 3, qEof},
        {"ETMODE", 6, qMisc}, {"FMODE", 2, qFmode},
        {"FNAME", 2, qFname}, {"FTYPE", 2, qFtype},
        {"FULLREAD", 4, qMisc}, {"HEX", 3, qHex},
        {"IMAGE", 2, qMisc}, {"IMPCMSCP", 3, qMisc},
        {"FUZZY", 3, qFuzzy},
        {"AUTOINDENT", 5, qAutoindent}, {"GUTTER", 3, qGutter},
        {"LASTMSG", 4, qLastmsg}, {"LENGTH", 3, qLength},
        {"LINE", 2, qLine}, {"LINEND", 5, qLinend},
        {"REGEX", 3, qRegex}, {"REXX", 4, qRexx},
        {"BLOCK", 5, qBlock}, {"HIGHLIGHT", 4, qHighlight},
        {"MOUSE", 5, qMouse}, {"LSP", 3, qLsp}, {"DIAGNOSTICS", 4, qDiagnostics},
        {"IGIT", 4, qGit}, {"JOURNAL", 4, qJournal},
        {"SPELL", 5, qSpell}, {"SPELLCLASS", 6, qSpellclass},
        {"LSCREEN", 2, qLscreen}, {"MACRO", 5, qMisc}, {"MACROPATH", 6, qMacropath},
        {"MSGLINE", 4, qMsgline}, {"MSGMODE", 4, qMsgmode},
        {"NBFILE", 3, qNbfile}, {"NONDISP", 4, qNondisp},
        {"NULLS", 3, qMisc}, {"NUMBER", 3, qNumber},
        {"PF", 2, qPf}, {"F", 1, qF}, {"PA", 2, qPa}, {"POINT", 1, qPoint},
        {"KEY", 3, qKey},
        {"PREFIX", 3, qPrefix}, {"RANGE", 3, qRange},
        {"PENDING", 4, qPending},
        {"RECFM", 4, qMisc}, {"REMOTE", 4, qMisc},
        {"RESERVED", 5, qReserved}, {"RING", 4, qRing},
        {"SCALE", 4, qScale}, {"SCOPE", 5, qScope},
        {"SCREEN", 3, qScreen}, {"SELECT", 3, qSelect},
        {"SERIAL", 3, qMisc}, {"SHADOW", 4, qShadow}, {"SHOWMATCH", 5, qShowmatch},
        {"SHOWCLASS", 6, qShowclass},
        {"FLSCREEN", 2, qFlscreen}, {"INPMODE", 3, qInpmode}, {"NBSCOPE", 3, qNbscope},
        {"TERMINAL", 4, qTerminal},
        {"SEMANTIC", 3, qSemantic}, {"OCCURRENCES", 3, qOccurrences},
        {"SIDCODE", 3, qMisc}, {"SIZE", 3, qSize},
        {"SPAN", 4, qSpan}, {"SPILL", 5, qSpill},
        {"LASTLORC", 5, qLastlorc},
        {"STAY", 4, qStay}, {"SYNONYM", 3, qSynonym},
        {"SYNTAX", 4, qSyntax}, {"SYNRULE", 4, qSynrule}, {"SEARCH", 4, qSearch},
        {"SYNCOLOR", 4, qSyncolor}, {"SYNCOLOUR", 9, qSyncolor},
        {"TABS", 4, qTabs}, {"TABSIN", 5, qTabsin}, {"INDENT", 3, qIndent}, {"LINEJOIN", 5, qLinejoin},
        {"CTLCHAR", 3, qCtlchar},
        {"TABDISPLAY", 4, qTabdisplay},
        {"TARGET", 4, qTarget}, {"TEXT", 4, qMisc},
        {"TEXTWRAP", 5, qTextwrap}, {"TIMECHECK", 5, qTimecheck}, {"READONLY", 5, qReadonly}, {"TITLE", 3, qTitle}, {"STAYOPEN", 8, qStayopen},
        {"STREAM", 3, qStream}, {"FILLER", 3, qFiller}, {"BFSLINE", 4, qBfsline},
        {"TRAILING", 5, qTrailing},
        {"TOF", 3, qTof}, {"TOFEOF", 6, qTofeof},
        {"TRUNC", 2, qTrunc}, {"VARBLANK", 3, qVarblank},
        {"VERIFY", 1, qVerify}, {"VERSHIFT", 4, qVershift},
        {"WRAP", 2, qWrap},
        {"ZONE", 1, qZone},
        {"ACTION", 3, qAction}, {"COLPTR", 4, qColptr},
        {"ENTER", 3, qEnter}, {"EOL", 3, qEol},
        {"TABLINE", 4, qTabline}, {"TOL", 3, qTol},
        {"UNIQUEID", 4, qUniqueid}, {"UNTIL", 3, qUntil},
        {"UPDATE", 3, qOff}, {"WIDTH", 1, qWidth},
        {"MASK", 4, qMask}, {"VERSION", 5, qVersion},
        {"=", 1, qEqual},
    }
}

// queryOperands is the QUERY items that take operands.
var queryOperands = map[string]bool{
    "COLOR": true, "COLOUR": true, "CTLCHAR": true, "CURSOR": true, "KEY": true,
    "MOUSE": true, "DIAGNOSTICS": true, "PA": true, "PENDING": true, "PF": true, "F": true, "POINT": true,
    "PREFIX": true, "RESERVED": true, "SEARCH": true, "SPELLCLASS": true,
    "SYNCOLOR": true, "SYNCOLOUR": true, "SYNONYM": true, "SYNRULE": true,
    "SYNTAX": true,
}

// queryGet is an item's values for the item word (and operands) in s.
func queryGet(v *View, s string) (*QRes, bool) {
    sc := scan(s)
    sc.Blanks()
    w, ok := sc.Many(csLetters)
    if !ok {
        if sc.Match("=") {
            w = "="
        } else {
            missingOperand(v)
            return nil, false
        }
    }
    n, hasN := sc.Many(csDigits)
    sc.Blanks()
    args := trim(sc.TabEnd())
    var it *queryEntry
    uw := upper(w)
    // (QUERY F5 is QUERY PF5, but named F5)
    if fKey(w, n) {
        uw = "F"
    }
    for i := range queryItems {
        q := &queryItems[i]
        if len(uw) >= q.min && len(uw) <= len(q.name) && q.name[:len(uw)] == uw {
            it = q
            break
        }
    }
    if it == nil {
        emsg(v, "Invalid QUERY operand: "+w)
        return nil, false
    }
    if it.name == "PF" || it.name == "F" || it.name == "PA" {
        x := n
        if args != "" {
            x += " " + args
        }
        args = x
    } else if hasN {
        emsg(v, "Invalid QUERY operand: "+w+n)
        return nil, false
    }
    // (an item that takes no operands given some: QUERY ZONE foo)
    if args != "" && !queryOperands[it.name] {
        badOperand(v, args)
        return nil, false
    }
    queryItem = it.name
    r, ok := it.fn(v, args)
    // (COLOUR and SYNCOLOUR answer by the name they were asked by, so
    // EXTRACT /COLOUR/ gives colour.0, colour.1 ...)
    if ok && r != nil && (it.name == "COLOUR" || it.name == "SYNCOLOUR") {
        r.title = it.name
    }
    return r, ok
}

func qr(title string, vals ...string) (*QRes, bool) {
    return &QRes{title: title, vals: vals}, true
}

func qrLines(title string, vals []string) (*QRes, bool) {
    if vals == nil {
        vals = []string{}
    }
    return &QRes{title: title, vals: vals, multi: true}, true
}

func onOff(x bool) string {
    if x {
        return "ON"
    }
    return "OFF"
}

func starInt(x int) string {
    if x == 0 {
        return "*"
    }
    return itoa(x)
}

// cmdQuery: Query item.
func cmdQuery(v *View, s string) (string, bool) {
    if trim(s) == "" {
        return missingOperand(v)
    }
    r, ok := queryGet(v, s)
    if !ok {
        return failed()
    }
    // (a value is UTF-8, as EXTRACT gives it; shown, in the file's own
    // characters)
    for _, l := range queryLinesAll(r) {
        msg(v, fromUTF8Or(v, l))
    }
    return succeed()
}

// queryLinesAll is the text QUERY (and STATUS) shows for result r.
func queryLinesAll(r *QRes) []string {
    if r.lines != nil {
        return r.lines
    }
    if r.multi {
        if len(r.vals) == 0 {
            return []string{r.title + " (none)"}
        }
        var l []string
        for _, x := range r.vals {
            l = append(l, r.title+" "+x)
        }
        return l
    }
    s := r.title
    vals := r.vals
    if r.show != nil {
        vals = r.show
    }
    for _, x := range vals {
        s += " " + x
    }
    return []string{s}
}

// queryLines is the first line QUERY shows for result r.
func queryLines(r *QRes) string { return queryLinesAll(r)[0] }

// cmdExtract: EXtract /item [operands]/item.../.
func cmdExtract(v *View, s string) (string, bool) {
    if trim(s) == "" {
        return missingOperand(v)
    }
    r, ok := extractValues(v, s)
    if !ok {
        return failed()
    }
    for _, e := range r {
        nm := lower(e.title)
        out := nm + ".0=" + itoa(len(e.vals))
        for i, x := range e.vals {
            out += " " + nm + "." + itoa(i+1) + "=" + x
        }
        msg(v, fromUTF8Or(v, out))
    }
    return succeed()
}

// extractValues is the values of every item in s.
func extractValues(v *View, s string) ([]*QRes, bool) {
    tgtFor(v) // (a macro's EXTRACT comes here directly)
    var res []*QRes
    sc := scan(s)
    sc.Blanks()
    delim, ok := sc.Move(1)
    if !ok {
        return nil, false
    }
    for !sc.AtEnd() {
        part := sc.UptoOrEnd(cs(delim))
        sc.Move(1)
        if trim(part) == "" {
            continue
        }
        r, ok := queryGet(v, part)
        if !ok {
            return nil, false
        }
        res = append(res, r)
    }
    return res, true
}

// STATUS

var statusItems = []string{"ALT", "APL", "ARBCHAR", "AUTOINDENT", "AUTOSAVE", "BACKUP",
    "CASE", "CMDLINE",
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

func statusLines(v *View) []string {
    // (in order of the items' names)
    items := append([]string(nil), statusItems...)
    sort.Strings(items)
    var l []string
    for _, it := range items {
        if r, ok := queryGet(v, it); ok {
            l = append(l, queryLinesAll(r)...)
        }
    }
    return l
}

// cmdStatus: STATus [fileid].
func cmdStatus(v *View, s string) (string, bool) {
    sc := scan(s)
    f, ok := fileidArg(sc)
    if !ok {
        return noCloseQuote(v)
    }
    f = typedName(v, f)
    sc.Blanks()
    if !sc.AtEnd() {
        return badOperand(v, sc.TabEnd())
    }
    l := statusLines(v)
    if f != "" {
        var b strings.Builder
        for _, x := range l {
            b.WriteString(x + "\n")
        }
        if err := os.WriteFile(f, []byte(b.String()), 0666); err != nil {
            return emsgUTF8(v, "Unable to write '"+f+"'")
        }
        msgUTF8(v, "Status written to '"+f+"'")
        return succeed()
    }
    for _, x := range l {
        msg(v, fromUTF8Or(v, x))
    }
    return succeed()
}

// The items

func qAlt(v *View, a string) (*QRes, bool) {
    return qr("ALT", itoa(imax(0, v.fd.alt-v.fd.altAuto)), itoa(v.fd.alt))
}

func qAutosave(v *View, a string) (*QRes, bool) {
    // (OFF or the count, the autosave file, the changes since
    // the last autosave, and -- EXTRACT's alone -- where the file goes)
    n := "OFF"
    if v.autosave != 0 {
        n = itoa(v.autosave)
    }
    p, _ := autosavePath(v, true)
    r, ok := qr("AUTOSAVE", n, p, itoa(imax(0, v.fd.alt-v.fd.altAuto)), filepath.Dir(p))
    r.show = r.vals[:3]
    if v.autosave == 0 {
        r.show = r.vals[:1]
    }
    return r, ok
}

func qHex(v *View, a string) (*QRes, bool)    { return qr("HEX", onOff(v.hex)) }
func qColptr(v *View, a string) (*QRes, bool) { return qr("COLPTR", onOff(v.colptrOn)) }
func qTabline(v *View, a string) (*QRes, bool) {
    r, ok := qr("TABLINE", onOff(v.tabline != ""), v.tablinePos, itoa(screenRow(v.tablinePos)))
    r.show = r.vals[:2]
    return r, ok
}

func qEnter(v *View, a string) (*QRes, bool) {
    d := keysOf(v)["ENTER"]
    if d == nil {
        // (EXTRACT: ENTER.0 = 0, as XEDIT has it; QUERY says so)
        r := &QRes{title: "ENTER", vals: []string{}}
        r.show = []string{"UNDEFINED"}
        return r, true
    }
    return qr("ENTER", d.mode, toUTF8(v, d.str))
}

func qAction(v *View, a string) (*QRes, bool) {
    if v.fd.alt > 0 || v.fd.upos > 0 || v.fd.savedIn {
        v.fd.action = true
    }
    return qr("ACTION", onOff(v.fd.action))
}

func qTol(v *View, a string) (*QRes, bool) { return qr("TOL", onOff(v.colptr < v.zoneL)) }

func qEol(v *View, a string) (*QRes, bool) {
    r := v.zoneR
    if r == 0 {
        r = 0
        if v.cur >= 1 && v.cur <= v.nl() {
            r = len(v.lt(v.cur))
        }
    }
    return qr("EOL", onOff(v.colptr > r))
}

func qUniqueid(v *View, a string) (*QRes, bool) {
    return qr("UNIQUEID", itoa(v.fd.uniq)+rightP(itoa(v.fd.autosaves), 5, "0"))
}

func qUntil(v *View, a string) (*QRes, bool) { return qr("UNTIL", "") }

func qWidth(v *View, a string) (*QRes, bool) {
    n := 0
    for _, l := range v.fd.lines {
        if len(l.text) > n {
            n = len(l.text)
        }
    }
    return qr("WIDTH", itoa(n))
}

func qVersion(v *View, a string) (*QRes, bool) { return qr("VERSION", "IEDIT", ieditVersion()) }
func qMask(v *View, a string) (*QRes, bool)    { return qr("MASK", toUTF8(v, v.mask)) }

func qEqual(v *View, a string) (*QRes, bool) {
    h := ""
    if len(v.fd.history) > 0 {
        h = toUTF8(v, v.fd.history[0])
    }
    return qr("=", h)
}

func qOff(v *View, a string) (*QRes, bool) { return qr(queryItem, "OFF") }
func qArbchar(v *View, a string) (*QRes, bool) {
    return qr("ARBCHAR", onOff(v.arbOn), toUTF8(v, v.arbChar))
}

func qBackup(v *View, a string) (*QRes, bool) {
    b := v.fd.backup
    if b == "" {
        b = ".bak"
    }
    return qr("BACKUP", onOff(v.fd.backup != ""), b)
}

// qCmdline: QUERY shows the setting; EXTRACT adds the command line's row
// (0 with none).
func qCmdline(v *View, a string) (*QRes, bool) {
    row := 0
    if v.cmdline != "OFF" {
        row = imax(0, scr.cmdrow)
    }
    r, ok := qr("CMDLINE", v.cmdline, itoa(row))
    r.show = []string{v.cmdline}
    return r, ok
}

// screenRow is the screen row position spec (M+1, -3, 2 ...) is.
func screenRow(spec string) int {
    R := scr.rows
    if R == 0 {
        R = 24
    }
    row, _ := specRow(spec, R)
    return row
}
func qColumn(v *View, a string) (*QRes, bool) { return qr("COLUMN", itoa(v.colptr)) }

func qDisplay(v *View, a string) (*QRes, bool) {
    h := "*"
    if v.dispHi >= 0 {
        h = itoa(v.dispHi)
    }
    return qr("DISPLAY", itoa(v.dispLo), h)
}

func qEof(v *View, a string) (*QRes, bool)     { return qr("EOF", onOff(v.cur == eofl(v))) }
func qTof(v *View, a string) (*QRes, bool)     { return qr("TOF", onOff(v.cur == tofl(v))) }
func qTofeof(v *View, a string) (*QRes, bool)  { return qr("TOFEOF", onOff(v.tofeof)) }
func qLastmsg(v *View, a string) (*QRes, bool) { return qr("LASTMSG", toUTF8(v, v.lastmsg)) }
func qLine(v *View, a string) (*QRes, bool)    { return qr("LINE", itoa(v.cur)) }

// qMouse: QUERY MOUSE [*|key] -- MOUSE ON|OFF, or what the mouse keys (or
// one) do.
func qMouse(v *View, a string) (*QRes, bool) {
    a = upper(trimBoth(a))
    if a == "" {
        return qr("MOUSE", onOff(scr.mouse))
    }
    t := keyBindings(v)
    if a == "*" {
        l := []string{onOff(scr.mouse)}
        var ks []string
        for k := range t {
            if isMouseKey(k) {
                ks = append(ks, k)
            }
        }
        sort.Strings(ks)
        for _, k := range ks {
            l = append(l, padKey(k, 8)+" "+t[k])
        }
        return qrLines("MOUSE", l)
    }
    canon, ok := mouseKeyCanon(a, true)
    if !ok {
        emsg(v, "Invalid operand: "+a)
        return nil, false
    }
    x, ok := t[canon]
    if !ok {
        x = "(none)"
    }
    return qr("MOUSE", canon, x)
}

func qBlock(v *View, a string) (*QRes, bool) {
    e, ok := blockEnds()
    if !ok {
        return qr("BLOCK", "NONE")
    }
    st := func(x int) string {
        if x == 0 {
            return "*"
        }
        return itoa(x)
    }
    return qr("BLOCK", blk.kind, itoa(e[0]), st(e[1]), itoa(e[2]), st(e[3]), blk.view.fname)
}

func qHighlight(v *View, a string) (*QRes, bool) {
    h := v.highlight
    if h == nil {
        return qr("HIGHLIGHT", "OFF")
    }
    if h.kind == "SELECT" {
        return qr("HIGHLIGHT", "SELECT", itoa(h.n), itoa(h.m))
    }
    return qr("HIGHLIGHT", h.kind)
}

func qLinend(v *View, a string) (*QRes, bool) {
    c := v.linend
    if c == "" {
        c = "#"
    }
    return qr("LINEND", onOff(v.linend != ""), toUTF8(v, c))
}

func qRegex(v *View, a string) (*QRes, bool) {
    c := v.rxchar
    if c == "" {
        c = "`"
    }
    return qr("REGEX", onOff(v.rxchar != ""), toUTF8(v, c))
}

func qMsgmode(v *View, a string) (*QRes, bool) { return qr("MSGMODE", onOff(v.msgmode), "LONG") }

func qNbfile(v *View, a string) (*QRes, bool) {
    if ring == nil {
        return qr("NBFILE", "1")
    }
    return qr("NBFILE", itoa(len(ring)))
}

func qNondisp(v *View, a string) (*QRes, bool) { return qr("NONDISP", nondispChar) }
func qNumber(v *View, a string) (*QRes, bool)  { return qr("NUMBER", onOff(v.number)) }
func qRange(v *View, a string) (*QRes, bool) {
    return qr("RANGE", itoa(firstl(v)), itoa(lastl(v)))
}

func qScope(v *View, a string) (*QRes, bool) {
    if v.scopeAll {
        return qr("SCOPE", "ALL")
    }
    return qr("SCOPE", "DISPLAY")
}

// qScreen: QUERY SCREEN -- how the screen is split: SIZE and each screen's
// rows (one above the other), WIDTH and each one's columns (side by side),
// or DEFINE and each one's lines, columns, row and column.
func qScreen(v *View, a string) (*QRes, bool) {
    if scrKind == "D" {
        r := &QRes{title: "SCREEN", vals: []string{"DEFINE"}}
        for _, d := range scrDefs {
            r.vals = append(r.vals, itoa(d[0]), itoa(d[1]), itoa(d[2]), itoa(d[3]))
        }
        return r, true
    }
    k := "SIZE"
    if scrKind == "V" {
        k = "WIDTH"
    }
    r := &QRes{title: "SCREEN", vals: []string{k}}
    for _, s := range screens {
        if scrKind == "V" {
            r.vals = append(r.vals, itoa(s.cols))
        } else {
            r.vals = append(r.vals, itoa(s.rows))
        }
    }
    if len(r.vals) == 1 {
        n := scr.rows
        if n == 0 {
            n = 24
        }
        r.vals = append(r.vals, itoa(n))
    }
    return r, true
}

func qShadow(v *View, a string) (*QRes, bool)   { return qr("SHADOW", onOff(v.shadow)) }
func qVershift(v *View, a string) (*QRes, bool) { return qr("VERSHIFT", itoa(v.hshift)) }
func qTrailing(v *View, a string) (*QRes, bool) { return qr("TRAILING", v.fd.trailing) }
func qSize(v *View, a string) (*QRes, bool)     { return qr("SIZE", itoa(v.nl())) }
func qLastlorc(v *View, a string) (*QRes, bool) { return qr("LASTLORC", toUTF8(v, v.lastlorc)) }

func qSpill(v *View, a string) (*QRes, bool) {
    if v.spill == "" {
        return qr("SPILL", "OFF")
    }
    return qr("SPILL", v.spill)
}

func qStay(v *View, a string) (*QRes, bool)      { return qr("STAY", onOff(v.stay)) }
func qTextwrap(v *View, a string) (*QRes, bool)  { return qr("TEXTWRAP", onOff(v.textwrap)) }
func qTimecheck(v *View, a string) (*QRes, bool) { return qr("TIMECHECK", onOff(v.fd.timecheck)) }
func qTrunc(v *View, a string) (*QRes, bool)     { return qr("TRUNC", starInt(v.trunc)) }
func qVarblank(v *View, a string) (*QRes, bool)  { return qr("VARBLANK", onOff(v.varblank)) }
func qWrap(v *View, a string) (*QRes, bool)      { return qr("WRAP", onOff(v.wrap)) }
func qZone(v *View, a string) (*QRes, bool)      { return qr("ZONE", itoa(v.zoneL), starInt(v.zoneR)) }

func qCase(v *View, a string) (*QRes, bool) {
    c, i := "MIXED", "RESPECT"
    if v.caseUpper {
        c = "UPPERCASE"
    }
    if v.caseIgnore {
        i = "IGNORE"
    }
    return qr("CASE", c, i)
}

// qCurline: QUERY CURLINE -- SET CURLINE's setting, the current line's row
// on the screen, and (EXTRACT) its text.
func qCurline(v *View, a string) (*QRes, bool) {
    text := ""
    if firstl(v) <= v.cur && v.cur <= lastl(v) {
        text = toUTF8(v, v.lt(v.cur))
    }
    R := scr.rows
    if R == 0 {
        R = 24
    }
    row, _ := specRow(v.curline, R)
    // (changed or inserted this session -- ON -- and which:
    // OLD or NEW, CHANGED or not; and the selection level)
    sel, alt, state := 0, "OFF", "OLD"
    if v.cur >= 1 && v.cur <= v.nl() {
        ln := v.ln(v.cur)
        sel = ln.sel
        if ln.added {
            state = "NEW"
        }
        if ln.chg {
            state += " CHANGED"
        }
        if ln.added || ln.chg {
            alt = "ON"
        }
    }
    // (QUERY shows the setting, as SET CURLINE takes it; EXTRACT gives
    // all: the setting, its row, the line, ...)
    r, ok := qr("CURLINE", v.curline, itoa(row), text, alt, state, itoa(sel))
    r.show = []string{"ON", v.curline}
    return r, ok
}

// rawLine is a line as the file holds it (tabs and characters as on disk).
func rawLine(v *View, l int) string { return rawText(v, v.lt(l)) }

// qCursor: QUERY CURSOR [INSERT|OVERTYPE] -- where the cursor is, on the
// screen and in the file, and where it was at the attention; with a mode,
// the cursor's shape for it.
func qCursor(v *View, a string) (*QRes, bool) {
    if a != "" {
        var m string
        if abbrev(a, "INSERT", 3) {
            m = "INSERT"
        } else if abbrev(a, "OVERTYPE", 4) {
            m = "OVERTYPE"
        } else {
            badOperand(v, a)
            return nil, false
        }
        c := scrCursorShapes()[m]
        return &QRes{title: "CURSOR", vals: []string{m, c[0], c[1]}}, true
    }
    s := []int{-1, -1}
    if v.aidscr != nil {
        s = v.aidscr
    }
    p := []int{-1, -1}
    if v.aidpos != nil {
        p = []int{v.aidpos[0], v.aidpos[1]}
        if p[1] == 0 {
            p[1] = -1
        }
    }
    // (where it is, and .5-.8 where it was at the attention --
    // the same here: a CURSOR command moves it only when the screen is
    // shown -- and .9 its priority)
    r, ok := qr("CURSOR", itoa(s[0]), itoa(s[1]), itoa(p[0]), itoa(p[1]),
        itoa(s[0]), itoa(s[1]), itoa(p[0]), itoa(p[1]), "0")
    r.show = r.vals[:4]
    return r, ok
}

func qFname(v *View, a string) (*QRes, bool) {
    _, n, _ := fileParts(v.fname)
    return qr("FNAME", n)
}

func qFtype(v *View, a string) (*QRes, bool) {
    _, _, t := fileParts(v.fname)
    return qr("FTYPE", t)
}

func qFmode(v *View, a string) (*QRes, bool) {
    m, _, _ := fileParts(v.fname)
    return qr("FMODE", m)
}

func qLength(v *View, a string) (*QRes, bool) {
    if v.cur >= 1 && v.cur <= v.nl() {
        // (in characters, a tab one, as in the file -- not its bytes: é
        // is one)
        return qr("LENGTH", itoa(len(tabCompress(v.lt(v.cur)))))
    }
    return qr("LENGTH", "0")
}

// qLscreen: QUERY LSCREEN -- the current logical screen's size and place,
// and the terminal's size.
func qLscreen(v *View, a string) (*QRes, bool) {
    r, c := scr.rows, scr.cols
    if r == 0 {
        r = 24
    }
    if c == 0 {
        c = 80
    }
    // (the logical screen the view is in, and where it is on the terminal)
    lr, lc, top, lft := r, c, 1, 1
    for _, s := range screens {
        if s.view == v && s.rows > 0 {
            lr, lc, top, lft = s.rows, s.cols, s.top, s.left
            break
        }
    }
    return qr("LSCREEN", itoa(lr), itoa(lc), itoa(top), itoa(lft), itoa(r), itoa(c))
}

func qMsgline(v *View, a string) (*QRes, bool) {
    o, ov := "ON", ""
    if v.msgoff {
        o = "OFF"
    }
    if v.msgoverlay {
        ov = "OVERLAY"
    }
    // (EXTRACT's .4 is OVERLAY or null; QUERY shows it only if it is)
    r, ok := qr("MSGLINE", o, v.msgpos, itoa(v.msgline), ov)
    if ov == "" {
        r.show = r.vals[:3]
    }
    return r, ok
}

// qPrefix: QUERY PREFIX [SYNONYM name|*] -- the prefix area's setting, or
// prefix synonyms.
func qPrefix(v *View, a string) (*QRes, bool) {
    w := wordList(a)
    if len(w) > 0 && abbrev(upper(w[0]), "SYNONYM", 1) {
        if len(w) < 2 || upper(w[1]) == "*" {
            var l []string
            var ks []string
            for k := range prefixSyns {
                ks = append(ks, k)
            }
            sort.Strings(ks)
            for _, k := range ks {
                l = append(l, k+" "+prefixSyns[k])
            }
            return qrLines("PREFIX SYNONYM", l)
        }
        k := upper(w[1])
        s, ok := prefixSyns[k]
        if !ok {
            s = k
        }
        return qr("PREFIX SYNONYM", k, s)
    }
    p := v.prefix
    if p == "" {
        p = "LEFT"
    }
    return qr("PREFIX", onOff(v.prefix != ""), p)
}

// qReserved: QUERY RESERVED [*] -- the rows reserved; with *, each one's
// color and text.
func qReserved(v *View, a string) (*QRes, bool) {
    var ks []string
    for k := range v.reserved {
        ks = append(ks, k)
    }
    sort.Strings(ks)
    // (the rows reserved, one value; with *, a line for each:
    // row, color, extended highlighting, symbol set, HIGH|NOHIGH, text)
    if trimBoth(a) != "*" {
        return qr("RESERVED", strings.Join(ks, " "))
    }
    var l []string
    for _, k := range ks {
        x := v.reserved[k]
        c := x.c
        if c == nil {
            c = color("DEFAULT", "NONE", false)
        }
        name, high := c.name, "NOHIGH"
        if c.bg != "" {
            name += " ON " + c.bg
        }
        if c.high {
            high = "HIGH"
        }
        l = append(l, k+" "+name+" "+c.ext+" PS0 "+high+" "+toUTF8(v, x.text))
    }
    return qrLines("RESERVED", l)
}

// qRing: QUERY RING -- how many files are in the ring, then a line for
// each: its name, size, line, column and changes.
func qRing(v *View, a string) (*QRes, bool) {
    l := ring
    if l == nil {
        l = []*View{v}
    }
    // (EXTRACT's .1 how many, then a line for each file;
    // QUERY says how many, then the lines)
    out := []string{itoa(len(l))}
    for _, x := range l {
        out = append(out, x.fname+" Size="+itoa(x.nl())+" Line="+itoa(x.cur)+" Col="+itoa(x.colptr)+
            " Alt="+itoa(x.fd.alt))
    }
    r := &QRes{title: "RING", vals: out}
    r.lines = append([]string{itoa(len(l)) + " file(s) in storage"}, out[1:]...)
    return r, true
}

func qScale(v *View, a string) (*QRes, bool) {
    r, ok := qr("SCALE", onOff(v.scale != ""), v.scalePos, itoa(screenRow(v.scalePos)))
    r.show = r.vals[:2]
    return r, ok
}

func qSelect(v *View, a string) (*QRes, bool) {
    m := 0
    for _, l := range v.fd.lines {
        if l.sel > m {
            m = l.sel
        }
    }
    c := 0
    if v.cur >= 1 && v.cur <= v.nl() {
        c = v.ln(v.cur).sel
    }
    return qr("SELECT", itoa(c), itoa(m))
}

func qSpan(v *View, a string) (*QRes, bool) {
    b := "NOBLANK"
    if v.spanBlank {
        b = "BLANK"
    }
    return qr("SPAN", onOff(v.spanOn), b, starInt(v.spanN))
}

func qTabs(v *View, a string) (*QRes, bool) {
    // (one value: the columns)
    var l []string
    for _, t := range v.tabs {
        l = append(l, itoa(t))
    }
    return qr("TABS", strings.Join(l, " "))
}

// qCtlchar: CTLchar [c] -- ON|OFF, the escape character and the control
// characters; for c, PROTECT|NOPROTECT, its color, extended highlighting,
// HIGH|NOHIGH|INVISIBLE and PS0 (OFF if there are none; nothing if c is
// not one).
func qCtlchar(v *View, a string) (*QRes, bool) {
    a = trimBoth(a)
    if v.ctlEsc == "" && len(v.ctl) == 0 {
        return qr("CTLCHAR", "OFF")
    }
    if a == "" {
        var ks []byte
        for k := range v.ctl {
            ks = append(ks, k)
        }
        sort.Slice(ks, func(i, j int) bool { return ks[i] < ks[j] })
        return qr("CTLCHAR", "ON", toUTF8(v, v.ctlEsc), toUTF8(v, string(ks)))
    }
    if len(a) != 1 {
        badOperand(v, a)
        return nil, false
    }
    d := v.ctl[a[0]]
    if d == nil {
        return &QRes{title: "CTLCHAR", vals: []string{}}, true
    }
    p := "PROTECT"
    if !d.prot {
        p = "NOPROTECT"
    }
    h := "NOHIGH"
    switch {
    case d.invisible:
        h = "INVISIBLE"
    case d.c.high:
        h = "HIGH"
    }
    return qr("CTLCHAR", p, d.c.name, d.c.ext, h, "PS0")
}

func qLinejoin(v *View, a string) (*QRes, bool) { return qr("LINEJOIN", onOff(v.fd.lineJoin)) }

func qIndent(v *View, a string) (*QRes, bool) {
    switch {
    case v.fd.indent > 0:
        return qr("INDENT", itoa(v.fd.indent))
    case v.fd.indent < 0:
        return qr("INDENT", "AUTO")
    }
    return qr("INDENT", "OFF")
}

func qTabsin(v *View, a string) (*QRes, bool) {
    n := v.fd.tabsin
    if n == 0 {
        n = 8
    }
    return qr("TABSIN", onOff(v.fd.tabsin != 0), itoa(n))
}

func qTabdisplay(v *View, a string) (*QRes, bool) { return qr("TABDISPLAY", onOff(v.tabdisplay)) }

func qTarget(v *View, a string) (*QRes, bool) {
    // (the line and column of the first character found, and
    // of the last)
    t := []int{-1, -1, -1, -1}
    if len(v.lasttarget) == 4 {
        t = v.lasttarget
    }
    return qr("TARGET", itoa(t[0]), itoa(t[1]), itoa(t[2]), itoa(t[3]))
}

func qVerify(v *View, a string) (*QRes, bool) {
    // (ON|OFF, then the columns, one value)
    if v.verifyAreas == nil {
        return qr("VERIFY", onOff(v.verifyOn), itoa(v.verifyL)+" "+starInt(v.verifyR))
    }
    var l []string
    for _, x := range v.verifyAreas {
        if x.hex {
            l = append(l, "H")
        }
        l = append(l, itoa(x.first), starInt(x.last))
    }
    return qr("VERIFY", onOff(v.verifyOn), strings.Join(l, " "))
}

var miscInit = map[string]string{"IMAGE": "ON", "IMPCMSCP": "ON", "REMOTE": "ON",
    "RECFM": "V", "SERIAL": "OFF 10 10", "SIDCODE": ""}

// qMisc: options with no effect here: as set, or the initial setting.
// qFlscreen: FLSCREEN: the first and last lines of the file on the
// screen (0 0 with none).
func qFlscreen(v *View, a string) (*QRes, bool) {
    lo, hi := 0, 0
    for l := range v.shown {
        if l >= firstl(v) && l <= lastl(v) {
            if lo == 0 || l < lo {
                lo = l
            }
            hi = imax(hi, l)
        }
    }
    return qr("FLSCREEN", itoa(lo), itoa(hi))
}

// qInpmode: INPMODE: ON in input mode (INPUT, REPLACE, POWERINP).
func qInpmode(v *View, a string) (*QRes, bool) { return qr("INPMODE", onOff(v.inputmode != "")) }

// qNbscope: NBSCOPE: how many lines SCOPE has (in the range), and which
// of them the current line is (0 if it is not one).
func qNbscope(v *View, a string) (*QRes, bool) {
    n, at := 0, 0
    for l := firstl(v); l <= lastl(v); l++ {
        if inScope(v, l) {
            n++
            if l == v.cur {
                at = n
            }
        }
    }
    return qr("NBSCOPE", itoa(n), itoa(at))
}

// qTerminal: TERMINAL: always DISPLAY (a full-screen editor).
func qTerminal(v *View, a string) (*QRes, bool) { return qr("TERMINAL", "DISPLAY") }

// qMisc answers the QUERY items of SET options that do nothing here (APL,
// SERIAL ...): the value they were set to.
func qMisc(v *View, a string) (*QRes, bool) {
    if x, ok := miscOf(v, queryItem)[queryItem]; ok {
        if queryItem == "SERIAL" {
            // (OFF or the serial, the increment, the start)
            return qr(queryItem, strings.Fields(toUTF8(v, x))...)
        }
        return qr(queryItem, toUTF8(v, x))
    }
    if x, ok := miscInit[queryItem]; ok {
        if queryItem == "SERIAL" {
            return qr(queryItem, strings.Fields(x)...)
        }
        return qr(queryItem, x)
    }
    return qr(queryItem, "OFF")
}

// colorText is the line QUERY COLOR (and SYNCOLOR) gives for area or class
// name with color c: name, color, background, extended highlighting, HIGH
// or NOHIGH, and with ps the PS0 XEDIT shows.
func colorText(name string, c *Color, ps bool) string {
    s := left(name, 8) + " " + c.name
    if c.bg != "" {
        s += " ON " + c.bg
    }
    s += " " + c.ext + " "
    if c.high {
        s += "HIGH"
    } else {
        s += "NOHIGH"
    }
    if ps {
        s += " PS0"
    }
    return s
}

// qColor: QUERY COLOR [area|*] -- the color of an area, or a line for
// each.
func qColor(v *View, a string) (*QRes, bool) {
    a = upper(trimBoth(a))
    var areas []string
    if a == "*" || a == "" {
        for k := range colorsOf(v) {
            areas = append(areas, k)
        }
        sort.Strings(areas)
    } else {
        found := false
        for _, x := range colorAreas {
            if len(a) >= x.min && len(a) <= len(x.name) && x.name[:len(a)] == a {
                areas = []string{x.name}
                found = true
                break
            }
        }
        if !found {
            badOperand(v, a)
            return nil, false
        }
    }
    var l []string
    for _, ar := range areas {
        c := colorsOf(v)[ar]
        if c == nil {
            c = color("DEFAULT", "NONE", false)
        }
        l = append(l, colorText(ar, c, true))
    }
    if len(areas) == 1 {
        // (one area: EXTRACT's color, extended highlighting,
        // HIGH|NOHIGH and symbol set apart; QUERY the line)
        c := colorsOf(v)[areas[0]]
        if c == nil {
            c = color("DEFAULT", "NONE", false)
        }
        name := c.name
        if c.bg != "" {
            name += " ON " + c.bg
        }
        high := "NOHIGH"
        if c.high {
            high = "HIGH"
        }
        r, ok := qr("COLOR", name, c.ext, high, "PS0")
        r.show = []string{l[0]}
        return r, ok
    }
    return qrLines("COLOR", l)
}

// qSyncolor: QUERY SYNCOLOR [class|*] -- the color of a syntax class, or a
// line for each: SET SYNCOLOR's, else the grammar's.
func qSyncolor(v *View, a string) (*QRes, bool) {
    a = upper(trimBoth(a))
    var names []string
    if a == "*" || a == "" {
        set := map[string]bool{}
        for k := range syncolors {
            set[k] = true
        }
        for k := range synDefcolors {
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
        c := syncolors[n]
        if c == nil {
            c = synDefcolors[n]
        }
        if c == nil {
            continue
        }
        l = append(l, colorText(n, c, false))
    }
    if !(a == "*" || a == "") {
        if len(l) > 0 {
            return qr("SYNCOLOR", l[0])
        }
        return qr("SYNCOLOR", a+" OFF")
    }
    return qrLines("SYNCOLOR", l)
}

func qPf(v *View, a string) (*QRes, bool) { return qAidkey(v, a, "PF", "PF", 24) }

// qF: QUERY Fn, one function key by its F name (the list of them all is
// QUERY PF's, by XEDIT's names).
func qF(v *View, a string) (*QRes, bool) {
    if t := trimBoth(a); t == "" || t == "*" {
        emsg(v, "Invalid QUERY operand: F (QUERY Fn, or QUERY PF for them all)")
        return nil, false
    }
    return qAidkey(v, a, "PF", "F", 24)
}
func qPa(v *View, a string) (*QRes, bool) { return qAidkey(v, a, "PA", "PA", 3) }

// qAidkey: QUERY PF|PA [n|*], QUERY Fn (kind PF or PA, most keys of
// it; named name: QUERY F5 answers as F5, QUERY PF5 as PF5) -- what key
// n is given, or a line for each key given something.
func qAidkey(v *View, a, kind, name string, most int) (*QRes, bool) {
    a = trimBoth(a)
    if a == "*" || a == "" {
        var l []string
        for n := 1; n <= most; n++ {
            if d := keysOf(v)[kind+itoa(n)]; d != nil {
                l = append(l, name+rightP(itoa(n), 2, "0")+" "+left(d.mode, 6)+" "+toUTF8(v, d.str))
            }
        }
        return qrLines(name, l)
    }
    n, ok := number(a)
    if !ok || n < 1 || n > most {
        emsg(v, "Invalid operand: "+name+a)
        return nil, false
    }
    d := keysOf(v)[kind+itoa(n)]
    if d == nil {
        // (given a function or command by SET KEY or KEYDEF: S-F1 for
        // PF13)
        if kind == "PF" {
            t := keyBindings(v)
            for k, x := range keymapOf(v).aid {
                if b, ok := t[k]; ok && x == kind+itoa(n) {
                    return qr(name+itoa(n), "KEY", k, b)
                }
            }
        }
        return qr(name+itoa(n), "UNDEFINED")
    }
    return qr(name+itoa(n), d.mode, toUTF8(v, d.str))
}

func keyBindings(v *View) map[string]string {
    t := map[string]string{}
    for k, f := range keymapOf(v).fn {
        t[k] = f
    }
    for k, c := range keymapOf(v).cmd {
        if sep, ok := keymapOf(v).sep[k]; ok {
            t[k] = "KEYDEF " + toUTF8(v, sep) + " " + toUTF8(v, c)
        } else {
            t[k] = "COMMAND " + toUTF8(v, c)
        }
    }
    return t
}

func padKey(k string, w int) string {
    if len(k) < w {
        return left(k, w)
    }
    return k
}

// qKey: QUERY KEY [context] name|* -- what a key does (its function or
// command, and the contexts where it does something else), or every key
// given something.
func qKey(v *View, a string) (*QRes, bool) {
    ctx, a := keyContextSplit(a)
    a = canonKeyName(upper(trimBoth(a)))
    t := keyBindings(v)
    fns := keymapOf(v).fn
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
        if c := keyCtxOf(k); c != "" {
            return padKey(keyBare(k), 8) + " " + c + ": " + shown(k)
        }
        return padKey(k, 8) + " " + shown(k)
    }
    if a == "*" || a == "" {
        // (each key's setting for everywhere, then its contexts'; and
        // Esc, which is fixed)
        var l []string
        for _, k := range keyBindingsSorted(t) {
            l = append(l, line(k))
        }
        l = append(l, padKey("ESC", 8)+" (fixed: "+keyEscNote+")")
        return qrLines("KEY", l)
    }
    // (for everywhere: its setting, else the PF key it is, else none)
    everywhere := func() string {
        if x, ok := t[a]; ok {
            return x
        }
        if p := keyAid(v, a); p != "" {
            if d := keysOf(v)[p]; d != nil {
                return fName(p) + " " + d.mode + " " + toUTF8(v, d.str)
            }
            return fName(p) + " UNDEFINED"
        }
        return "(none)"
    }
    if ctx != "" {
        // (what the key does there: its setting for the context, else
        // for everywhere)
        if x, ok := t[ctx+":"+a]; ok {
            return qr("KEY", ctx, a, x)
        }
        return qr("KEY", ctx, a, everywhere())
    }
    r, ok := qr("KEY", a, everywhere())
    // (QUERY shows the contexts' settings too, one line each)
    if cs := keyContextsGiven(v, a); len(cs) > 0 {
        r.lines = []string{"KEY " + a + " " + everywhere()}
        for _, c := range cs {
            r.lines = append(r.lines, "KEY "+a+" "+c+": "+t[c+":"+a])
        }
    }
    return r, ok
}

// qPoint: QUERY POINT [*] -- the names of the current line, or (*) every
// named line and its number.
func qPoint(v *View, a string) (*QRes, bool) {
    ks := sortedKeys(v.points)
    var l []string
    if trimBoth(a) == "*" {
        for _, k := range ks {
            l = append(l, "."+k+" "+itoa(v.points[k]))
        }
        return qrLines("POINT", l)
    }
    for _, k := range ks {
        if v.points[k] == v.cur {
            l = append(l, "."+k)
        }
    }
    if l == nil {
        l = []string{}
    }
    return &QRes{title: "POINT", vals: l}, true
}

// qSyntax: QUERY SYNTAX [*] -- the grammar coloring the file (OFF, AUTO
// ...), or (*) every grammar there is and its extensions.
func qSyntax(v *View, a string) (*QRes, bool) {
    if trimBoth(a) == "*" {
        var l []string
        for _, s := range syntaxes {
            n := s.name
            for _, e := range s.exts {
                n += " " + e
            }
            l = append(l, n)
        }
        return qrLines("SYNTAX", l)
    }
    n := ""
    if v.fd.syntax != nil {
        n = v.fd.syntax.name
    }
    if v.fd.synAuto {
        if n == "" {
            n = "NONE"
        }
        return qr("SYNTAX", "AUTO", n)
    }
    if n == "" {
        n = "OFF"
    }
    return qr("SYNTAX", n)
}

// qSearch: QUERY SEARCH target -- every line of the file a string target
// matches (as LOCATE would: CASE, ZONE, ARBCHAR, regular expressions in
// backquotes), in order, whatever is shown: "line column text", the
// column of the first match (as the screen counts), the text as it is in
// the file.  The current line does not move.  For macros that search
// the files being edited: EXTRACT ,SEARCH /text/, (EXTRACT's items set
// off by a character the target does not use).
func qSearch(v *View, a string) (*QRes, bool) {
    tgtFor(v)
    sc := scan(a)
    sc.Blanks()
    t, ok := tgtScan(sc)
    sc.Blanks()
    if !ok || t.kind != tkString || !sc.AtEnd() {
        badOperand(v, a)
        return nil, false
    }
    var out []string
    for l := firstl(v); l <= lastl(v) && len(out) < 10000; l++ {
        if !lineMatches(v, l, t.terms) {
            continue
        }
        col := 1
        for _, x := range t.terms {
            if !x.negate {
                if fr, ok := strFind(v, v.lt(l), x.Needle, 1); ok {
                    col = fr.col
                    break
                }
            }
        }
        out = append(out, itoa(l)+" "+itoa(col)+" "+toUTF8(v, v.lt(l)))
    }
    return qrLines("SEARCH", out)
}

// qSynonym: QUERY SYNONYM [name|*] -- SYNONYM ON|OFF, or the synonyms
// (one, or all).
func qSynonym(v *View, a string) (*QRes, bool) {
    a = trimBoth(a)
    if upper(a) == "" {
        return qr("SYNONYM", onOff(!v.synonymOff))
    }
    if a == "*" {
        ss := append([]*Synonym(nil), synonyms...)
        sort.Slice(ss, func(i, j int) bool { return ss[i].name < ss[j].name })
        var l []string
        for _, s := range ss {
            l = append(l, s.name+" "+itoa(s.min)+" "+s.def)
        }
        return qrLines("SYNONYM", l)
    }
    s := synonymLookupView(v, a)
    if s == nil {
        u := strings.ToUpper(toUTF8(v, a))
        r, ok := qr("SYNONYM", u, itoa(utf8.RuneCountInString(u)), u, "")
        r.show = r.vals[:3]
        return r, ok
    }
    // (.4 the line-end character, null if none; QUERY shows it if any)
    r, ok := qr("SYNONYM", s.name, itoa(s.min), s.def, s.linend)
    if s.linend == "" {
        r.show = r.vals[:3]
    }
    return r, ok
}
