// A 3270-like block-mode display on an ANSI terminal.
//
// The screen is a set of fields, as on a 3270.  The editor builds the
// field list (scrSet), and scrRead() then lets the user edit locally --
// typing, insert/overtype, tabbing between fields, erase EOF -- without
// the editor seeing anything.  When an attention key is pressed scrRead()
// returns an Aid holding the AID name, the cursor position and the
// fields whose modified data tag is set, much like a 3270 read buffer.
//
// Fields are protected or unprotected.  Positions not covered by any
// field behave as protected blank space.
//
// Two things differ from a real 3270, by design.  Tab and Shift-Tab (by
// default) jump between the three input areas, and moving the cursor off
// an edge of the file area (or typing past its right edge) scrolls the
// file instead of wrapping round the screen.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "bufio"
    "golang.org/x/term"
    "os"
    "sort"
    "strings"
    "unicode/utf8"
    "unsafe"
)

// ScrGeo is where a logical screen is on the terminal, and what its
// layout set.
type ScrGeo struct {
    top, left, rows, cols        int
    faTop, faBot, currow, cmdrow int
    canleft, textwrap            bool
    tabcols                      []int
    autoindent                   *AutoIndent
}

// UndoStep is a typed change not yet sent.
type UndoStep struct {
    kind string
    snap []snapEnt
    row  int
    col  int
    end  []int // where the cursor ended, or nil
}

type snapEnt struct {
    f    *Field
    text string
    mdt  bool
    val  string
    hs   int
    tail *string
}

// scrState is what the screen keeps: the terminal's size and settings,
// the fields laid out and the cursor among them, the keys and what they
// are given, the mouse, and the hooks the editor sets.  There is one,
// scr.
type scrState struct {
    // the terminal: its size, its settings while the editor has it
    // (non-empty then), its background color, the cursor shapes for
    // insert and overtype and the one shown, and whether the mouse is on
    rows, cols int
    stty       string
    bg         string
    cursors    map[string][2]string
    shape      string
    mouse      bool

    // the fields laid out, the field at each place (fieldAt[row-1][col-1],
    // its index from 1; 0 none), and each row as last drawn and its
    // signature, so that a paint redraws only the rows that changed; to
    // clear the screen at the next paint
    fields       []*Field
    fieldAt      [][]int
    prev         []*string
    sig          []*string
    clearPending bool

    // the cursor's row and column, and insert mode; the cursor's place
    // was not asked for (layout's default), so it goes where something
    // can be typed
    crow, ccol   int
    insert       bool
    placeTypable bool

    // what layout says of the current logical screen: the file area's
    // top and bottom rows (bottom 0: none), the current line's row, the
    // command line's row, whether its text can scroll left, TEXTWRAP, the
    // tab columns, AUTOINDENT, the file's character set and the character
    // shown for one that cannot be; and of all of them, the current one
    // and each one's place
    faTop, faBot int
    currow       int
    cmdrow       int
    canleft      bool
    textwrap     bool
    tabcols      []int
    autoindent   *AutoIndent
    codec        *Codec
    nondisp      string
    curscr       int
    geo          []*ScrGeo

    // the keys: those that are attentions (PF, PA, Enter ...), those given
    // a function, those given commands and (SET KEYDEF) the character the
    // commands are separated by (else LINEND's when the key is pressed);
    // the first key of a chord, pressed: the next key is the second
    aidkeys map[string]string
    keyfunc map[string]string
    keycmd  map[string]string
    keysep  map[string]string
    chord   string

    // the mouse: a drag's start (row, col, mods) and where it has got to,
    // the button down and where, and the block marked (r1, c1, r2, c2,
    // mods)
    drag         []int
    dragto       []int
    mouseDown    string
    mouseDownPos [2]int
    marked       [5]int

    // what an attention hands the editor: the text pasted, the files
    // dropped, and the area the cursor was in
    paste    string
    drop     []fileSpec
    lastArea *areaAt

    // the typing on the screen Ctrl-Z can take back
    undo []*UndoStep

    // set by the editor: called before each paint (brackets, blame), when
    // waiting for a key, asked when Tab is pressed on the command line
    // (does the editor want to complete a file name there, the COMPLETE
    // attention?  The text and the character the cursor is on), and the
    // lines of HELP s, or why there are none (the screen knows nothing of
    // help)
    cursorHook   func()
    idle         func()
    completeHook func(text string, off int) bool
    overlayHelp  func(s string) ([]string, string)
    // the colors of a line in the help box (a line of help's; none for
    // others)
    overlayRuns func(s string) []Run
}

var scr scrState

var out = bufio.NewWriterSize(os.Stdout, 65536)

// AutoIndent is what Enter does in the text with AUTOINDENT: what opens
// a block, and the step.
type AutoIndent struct {
    openers Cset
    step    int
}

type areaAt struct {
    area string
    scr  int
}

func writes(s ...string) {
    for _, x := range s {
        out.WriteString(x)
    }
}

func flush() { out.Flush() }

var ttyState *term.State // the terminal's settings before raw mode

// ttyRaw puts the terminal in raw mode.
func ttyRaw() {
    if st, err := term.MakeRaw(0); err == nil && ttyState == nil {
        ttyState = st
    }
}

// scrOpen takes the terminal for the editor: raw mode, the alternate
// screen, bracketed paste and the mouse (the editor ends if standard
// input is not a terminal).
func scrOpen() {
    if !term.IsTerminal(0) {
        os.Stderr.WriteString("iedit: standard input is not a terminal\n")
        os.Exit(1)
    }
    ttyRaw()
    scr.stty = "raw"
    keysInit()
    scr.bg = "40"
    scrKeysInit()
    scrGetsize()
    scr.fields = nil
    scr.crow, scr.ccol = 1, 1
    titleSave()
    writes("\x1b[?1049h\x1b[0;", scr.bg, "m\x1b[2J")
    writes("\x1b[?2004h")
    scrSetMouse(true)
    flush()
}

// baseKeys is what the keys do to begin with: each file gets a copy.
var baseKeys *KeyMap

// keymapOf is what the keys do in view v's file (the initial keys for no
// view): each file has its own, as it has its PF keys.
func keymapOf(v *View) *KeyMap {
    if baseKeys == nil {
        scrKeysInit()
    }
    if v == nil {
        return baseKeys
    }
    if v.fd.keys == nil {
        v.fd.keys = baseKeys.copy()
    }
    return v.fd.keys
}

// useKeys makes the screen read keys with km: the file's the cursor is
// in.
func useKeys(km *KeyMap) {
    scr.aidkeys, scr.keyfunc, scr.keycmd, scr.keysep = km.aid, km.fn, km.cmd, km.sep
}

// scrKeyGiven: has key k been given something here -- an attention, a
// function or a command (or the start of a chord)?
func scrKeyGiven(k string) bool {
    _, a := scr.aidkeys[k]
    _, f := scr.keyfunc[k]
    _, c := scr.keycmd[k]
    return a || f || c || keyChordStarts(scrKeys(), k) || keyResolve(k) != k
}

// scrKeys is the keys the screen reads with now.
func scrKeys() *KeyMap { return &KeyMap{scr.aidkeys, scr.keyfunc, scr.keycmd, scr.keysep} }

// scrKeysInit: the keys as they are to begin with.
func scrKeysInit() {
    scr.aidkeys = map[string]string{}
    scr.aidkeys["ENTER"] = "ENTER"
    for i := 1; i <= 12; i++ {
        scr.aidkeys["F"+itoa(i)] = "PF" + itoa(i)
        scr.aidkeys["S-F"+itoa(i)] = "PF" + itoa(i+12)
    }
    for i := 1; i <= 3; i++ {
        scr.aidkeys["A-"+itoa(i)] = "PA" + itoa(i)
    }
    scr.aidkeys["C-L"] = "CLEAR"
    scr.aidkeys["PGUP"] = "PGUP"
    scr.aidkeys["PGDN"] = "PGDN"
    scr.aidkeys["RESIZE"] = "RESIZE"
    scr.aidkeys["LSP"] = "LSP"
    scr.aidkeys["A-ENTER"] = "ENTER"
    scr.keyfunc = map[string]string{}
    // (Enter in the text: the next line; elsewhere it is ENTER)
    scr.keyfunc["FILEAREA:ENTER"] = "RETURN"
    scr.keyfunc["TAB"] = "FIELDNEXT"
    scr.keyfunc["BTAB"] = "FIELDPREV"
    scr.keyfunc["C-TAB"] = "TABCHAR"
    scr.keyfunc["A-TAB"] = "TABCHAR"

    scr.keycmd = map[string]string{}
    scr.keysep = map[string]string{}
    scr.keycmd["C-C"] = "CLIPBOARD COPY"
    scr.keycmd["C-X"] = "CLIPBOARD CUT"
    scr.keycmd["C-V"] = "CLIPBOARD PASTE"
    scr.keyfunc["C-Z"] = "UNDO"
    scr.keycmd["C-Y"] = "REDO"
    scr.keycmd["C-SPACE"] = "LSP COMPLETE"
    scr.keycmd["C-]"] = "CMATCH"
    // (Tab and Shift-Tab in the text: the tab stops -- SET INDENT's
    // levels, else the TABS columns; elsewhere the next or previous field)
    scr.keycmd["FILEAREA:TAB"] = "SOS TABF"
    scr.keycmd["FILEAREA:BTAB"] = "SOS TABB"
    scr.keycmd["A-S"] = "LSP SIGNATURE"
    baseKeys = scrKeys()
}

// keyBuiltin is what a key does with no function or command given it
// (SET KEY name alone): the same functions SET KEY can give any key.
var keyBuiltin = map[string]string{
    "UP": "CURSORUP", "DOWN": "CURSORDOWN", "LEFT": "CURSORLEFT", "RIGHT": "CURSORRIGHT",
    "HOME": "HOME", "END": "END", "INS": "INSERTTOGGLE", "DEL": "DELCHAR",
    "BS": "BACKSPACE", "C-E": "ERASEEOF", "C-K": "ERASEEOF",
}

// keyFunction is the function key k does: the one SET KEY gave it, else
// its own (keyBuiltin), else "".
func keyFunction(k string) string {
    if f, ok := scr.keyfunc[k]; ok {
        return f
    }
    return keyBuiltin[k]
}

// isPa1Key: does key k currently act as PA1 (without a SET KEY command or
// function override)?
func isPa1Key(k string) bool {
    if _, ok := scr.keycmd[k]; ok {
        return false
    }
    if keyFunction(k) != "" {
        return false
    }
    return scr.aidkeys[k] == "PA1"
}

// scrSetMouse turns mouse reporting on or off.
func scrSetMouse(on bool) {
    scr.mouse = on
    if scr.stty != "" {
        if on {
            writes("\x1b[?1000h\x1b[?1002h\x1b[?1006h")
        } else {
            writes("\x1b[?1006l\x1b[?1002l\x1b[?1000l")
        }
        flush()
    }
}

// scrSuspend gives the terminal back for a while (SHELL).
func scrSuspend() {
    ttyPause()
    scrClose()
    scr.shape = ""
}

// scrResume takes the terminal again after scrSuspend.
func scrResume() {
    ttyRaw()
    titleSave()
    writes("\x1b[?1049h\x1b[0;", scr.bg, "m\x1b[2J")
    writes("\x1b[?2004h")
    if scr.mouse {
        writes("\x1b[?1000h\x1b[?1002h\x1b[?1006h")
    }
    scrGetsize()
    scr.sig = nil
    flush()
    ttyResume()
}

func scrClose() {
    writes("\x1b[?2004l")
    if scr.mouse {
        writes("\x1b[?1006l\x1b[?1002l\x1b[?1000l")
    }
    writes("\x1b[0m\x1b[2J\x1b[0 q\x1b[?1049l")
    writes("\x1b[0;39;49m")
    titleRestore()
    flush()
    if ttyState != nil {
        term.Restore(0, ttyState)
    }
}

// scrCursorShapes: the cursor shapes for insert and overtype mode.
func scrCursorShapes() map[string][2]string {
    if scr.cursors == nil {
        scr.cursors = map[string][2]string{}
    }
    if _, ok := scr.cursors["INSERT"]; !ok {
        scr.cursors["INSERT"] = [2]string{"BAR", "BLINK"}
    }
    if _, ok := scr.cursors["OVERTYPE"]; !ok {
        scr.cursors["OVERTYPE"] = [2]string{"BLOCK", "STEADY"}
    }
    return scr.cursors
}

// scrCursorSeq is the terminal's sequence (DECSCUSR) for mode m's cursor
// shape.
func scrCursorSeq(m string) string {
    c := scrCursorShapes()[m]
    n := 1
    switch c[0] {
    case "UNDERLINE":
        n = 3
    case "BAR":
        n = 5
    }
    if c[1] == "STEADY" {
        n++
    }
    return "\x1b[" + itoa(n) + " q"
}

// scrTermsize is the terminal size.
func scrTermsize() (int, int, bool) {
    c, r, err := term.GetSize(0)
    if err != nil || r == 0 || c == 0 {
        return 0, 0, false
    }
    return r, c, true
}

func scrSizeChanged() bool {
    r, c, ok := scrTermsize()
    if !ok {
        return false
    }
    return r != scr.rows || c != scr.cols
}

// scrGetsize finds the terminal's size -- if it cannot be found, what it
// was, else $LINES and $COLUMNS, else 24 by 80 -- and clears the screen.
func scrGetsize() {
    r, c, ok := scrTermsize()
    if ok {
        scr.rows, scr.cols = r, c
    } else {
        if scr.rows == 0 {
            scr.rows = 24
            if n, ok := integer(os.Getenv("LINES")); ok {
                scr.rows = n
            }
        }
        if scr.cols == 0 {
            scr.cols = 80
            if n, ok := integer(os.Getenv("COLUMNS")); ok {
                scr.cols = n
            }
        }
    }
    scr.prev = make([]*string, scr.rows)
    writes("\x1b[0;", scr.bg, "m\x1b[2J")
}

// scrMapBuild maps each place on the screen to the field there (not one
// that covers others: the cursor and typing go to what is under it).
func scrMapBuild() {
    scr.fieldAt = make([][]int, scr.rows)
    for r := range scr.fieldAt {
        scr.fieldAt[r] = make([]int, scr.cols)
    }
    for i, f := range scr.fields {
        if f.cover || f.row < 1 || f.row > scr.rows {
            continue
        }
        for c := f.col; c <= f.col+f.len-1; c++ {
            if c >= 1 && c <= scr.cols {
                scr.fieldAt[f.row-1][c-1] = i + 1
            }
        }
    }
}

// scrUncover takes away the fields that cover others (at a key): what is
// under them shows again.
func scrUncover() {
    var keep []*Field
    for _, f := range scr.fields {
        if !f.cover {
            keep = append(keep, f)
        }
    }
    if len(keep) == len(scr.fields) {
        return
    }
    scr.fields = keep
    scrMapBuild()
}

// scrSet replaces the screen contents with the fields fl, and puts the
// cursor at row, col.
func scrSet(fl []*Field, row, col int) {
    scr.undo = nil
    liveReset() // (new fields: none colored live yet)
    fs := append([]*Field(nil), fl...)
    // (in the order they are painted: a field that covers others last)
    sort.SliceStable(fs, func(i, j int) bool {
        if fs[i].cover != fs[j].cover {
            return fs[j].cover
        }
        return (fs[i].row-1)*scr.cols+fs[i].col < (fs[j].row-1)*scr.cols+fs[j].col
    })
    scr.fields = fs
    for _, f := range scr.fields {
        if f.scroll {
            // (the command line as it is: blanks at its end are the
            // command's)
            f.val = f.text
            f.len = clipLen(f)
            scrScrollShow(f)
        }
    }
    for _, f := range scr.fields {
        f.len = clipLen(f)
        f.text = left(f.text, f.len)
        f.orig = f.text
        f.mdt = false
    }
    scrMapBuild()
    if row >= 1 && row <= scr.rows {
        scr.crow = row
    } else {
        scr.crow = 1
    }
    if col >= 1 && col <= scr.cols {
        scr.ccol = col
    } else {
        scr.ccol = 1
    }
    scrToInput()
}

// clipLen is f's length clipped at the right edge (0 if it does not fit
// at all).
func clipLen(f *Field) int {
    n := f.len
    if scr.cols-f.col+1 < n {
        n = scr.cols - f.col + 1
    }
    if n < 0 {
        n = 0
    }
    return n
}

// mapAt is scr.fieldAt[r][c] (1-based), 0 off the screen.
func mapAt(r, c int) int {
    // (the map may be the last size's, until the screen is drawn again)
    if r < 1 || r > scr.rows || c < 1 || c > scr.cols || r > len(scr.fieldAt) || c > len(scr.fieldAt[r-1]) {
        return 0
    }
    return scr.fieldAt[r-1][c-1]
}

// scrInputAt: is row r, column c in an unprotected field (or one the
// cursor may rest on) -- of area and logical screen s, if they are given?
func scrInputAt(r, c int, area string, s int) bool {
    if !(1 <= r && r <= scr.rows && 1 <= c && c <= scr.cols) {
        return false
    }
    i := mapAt(r, c)
    if i == 0 {
        return false
    }
    f := scr.fields[i-1]
    if f.prot && f.rest == 0 {
        return false
    }
    if area != "" {
        a, _ := scrArea(f)
        if a != area || (s != 0 && f.scr != s) {
            return false
        }
    }
    return true
}

// scrTypableAt: as scrInputAt, but only where something can be typed
// (not Top or End of File).
func scrTypableAt(r, c int, area string, s int) bool {
    if !scrInputAt(r, c, area, s) {
        return false
    }
    return scr.fields[mapAt(r, c)-1].rest == 0
}

// scrCursorArea is the area the cursor is in and its screen.
func scrCursorArea() *areaAt {
    i := scrCurfield()
    if i == 0 {
        return nil
    }
    f := scr.fields[i-1]
    a, ok := scrArea(f)
    if !ok {
        return nil
    }
    return &areaAt{a, f.scr}
}

// scrToInput keeps the cursor on input (where it is, if it may rest
// there; else on the nearest field that takes typing).
func scrToInput() {
    if scrInputAt(scr.crow, scr.ccol, "", 0) && !(scr.placeTypable && !scrTypableAt(scr.crow, scr.ccol, "", 0)) {
        return
    }
    if scr.lastArea != nil && scr.lastArea.area == "TEXT" {
        s := scr.lastArea.scr
        for d := 1; d <= scr.rows; d++ {
            if scrTypableAt(scr.crow-d, scr.ccol, "TEXT", s) {
                scr.crow -= d
                return
            }
            if scrTypableAt(scr.crow+d, scr.ccol, "TEXT", s) {
                scr.crow += d
                return
            }
        }
    }
    for d := 1; d <= scr.rows; d++ {
        if scrTypableAt(scr.crow-d, scr.ccol, "", 0) {
            scr.crow -= d
            return
        }
        if scrTypableAt(scr.crow+d, scr.ccol, "", 0) {
            scr.crow += d
            return
        }
    }
    scrHome()
}

func codecID(c *Codec) string {
    if c == nil {
        return "&null"
    }
    return strings.Join([]string{c.kind, itoa(c.nextb), ptrStr(unsafe.Pointer(c))}, ":")
}

func ptrStr(p unsafe.Pointer) string { return itoa(int(uintptr(p))) }

// scrPaint brings the terminal up to date with the field contents.
func scrPaint() {
    if scr.sig == nil || len(scr.sig) != scr.rows {
        scr.sig = make([]*string, scr.rows)
    }
    if len(scr.prev) != scr.rows {
        scr.prev = make([]*string, scr.rows)
    }
    // (what is drawn is shown at once, not as it comes -- synchronized
    // output, mode 2026, which a terminal that does not know it ignores --
    // with the cursor out of sight meanwhile; a clear asked for goes in
    // the same, so the screen is never seen blank)
    painting := false
    begin := func() {
        if !painting {
            painting = true
            writes("\x1b[?2026h\x1b[?25l")
            if scr.clearPending {
                scr.clearPending = false
                writes("\x1b[0;", scr.bg, "m\x1b[2J")
            }
        }
    }
    if scr.clearPending {
        begin()
    }
    rowf := make([][]*Field, scr.rows)
    sig := make([]string, scr.rows)
    has := make([]bool, scr.rows)
    g := itoa(scr.cols) + "," + scr.bg + "," + scr.nondisp + "," + codecID(scr.codec)
    for _, f := range scr.fields {
        r := f.row
        if r < 1 || r > scr.rows {
            continue
        }
        rowf[r-1] = append(rowf[r-1], f)
        if !has[r-1] {
            sig[r-1] = g
            has[r-1] = true
        }
        tabs := ""
        if f.tabs != nil {
            tabs = f.tabs.Str()
        }
        var b strings.Builder
        b.WriteString("|" + itoa(f.col) + "," + itoa(f.len) + "," + f.attr + "," + codecID(f.cs) +
            "," + f.glyph + "," + tabs + "," + f.text)
        for _, x := range f.runs {
            b.WriteString(";" + itoa(x.off) + "," + itoa(x.n) + "," + x.attr)
        }
        sig[r-1] += b.String()
    }
    for r := 1; r <= scr.rows; r++ {
        if !has[r-1] {
            sig[r-1] = g
        }
        if scr.sig[r-1] != nil && sig[r-1] == *scr.sig[r-1] && scr.prev[r-1] != nil {
            continue
        }
        s := sig[r-1]
        scr.sig[r-1] = &s
        o := scrRow(r, rowf[r-1])
        if scr.prev[r-1] == nil || o != *scr.prev[r-1] {
            begin()
            writes(o)
            scr.prev[r-1] = &o
        }
    }
    m := "OVERTYPE"
    if scr.insert {
        m = "INSERT"
    }
    shape := scrCursorSeq(m)
    if shape != scr.shape {
        scr.shape = shape
        writes(shape)
    }
    writes("\x1b[", itoa(scr.crow), ";", itoa(scr.ccol), "H")
    if painting {
        writes("\x1b[?25h\x1b[?2026l")
    }
    flush()
}

var scrPlain = csRange(32, 126)

// scrRow is the terminal text for row r, which holds the fields in fl.
func scrRow(r int, fl []*Field) string {
    chars := []byte(repl(" ", scr.cols))
    attrs := make([]string, scr.cols+1)
    codecs := make([]*Codec, scr.cols+1)
    var glyphs []string
    for _, f := range fl {
        for i := 0; i < f.len && f.col+i <= scr.cols; i++ {
            if f.col+i >= 1 && i < len(f.text) {
                chars[f.col+i-1] = f.text[i]
            }
        }
        // (a field may start left of the screen on a narrow one)
        if f.attr != "" {
            for c := imax(f.col, 1); c <= f.col+f.len-1 && c <= scr.cols; c++ {
                attrs[c-1] = f.attr
            }
        }
        for _, x := range f.runs {
            for c := f.col + x.off - 1; c <= f.col+x.off+x.n-2; c++ {
                if c >= 1 && c <= scr.cols {
                    attrs[c-1] = x.attr
                }
            }
        }
        if f.cs != nil {
            for c := imax(f.col, 1); c <= f.col+f.len-1 && c <= scr.cols; c++ {
                codecs[c-1] = f.cs
            }
        }
        if f.tabs != nil || f.glyph != "" {
            if glyphs == nil {
                glyphs = make([]string, scr.cols+1)
            }
            scrTabGlyphs(f, glyphs)
            if f.glyph != "" && f.col >= 1 && f.col <= scr.cols {
                glyphs[f.col-1] = f.glyph
            }
        }
    }
    var o strings.Builder
    o.WriteString("\x1b[" + itoa(r) + ";1H")
    i := 1
    last := "\x00none"
    for i <= scr.cols {
        a := attrs[i-1]
        j := i + 1
        for j <= scr.cols && attrs[j-1] == a {
            j++
        }
        if a != last {
            o.WriteString("\x1b[0;" + scr.bg)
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
                o.WriteString(scrGlyph(c, codecs[p-1]))
            }
        }
        i = j
    }
    return o.String()
}

// scrOverlay shows lines in a box over the screen, until Esc, Enter or
// Clear.
func scrOverlay(lines []string, cs *Codec) {
    first := 1
    hs := 0
    // the search: what is sought, the line found (0: none), and what the
    // bottom edge says of it
    query, found, foot := "", 0, ""
    for {
        h := scrOverlayDrawHL(lines, cs, first, hs, "", foot, found)
        foot = ""
        n := imax(1, len(lines)-h+1)
        k := readkeyPlain()
        done := false
        // (a line found: shown, scrolled into view if need be)
        show := func(l int) {
            found = l
            if l < first || l > first+h-1 {
                first = l
            }
            foot = " /" + query + ": line " + itoa(l) + " of " + itoa(len(lines)) + " -- n, N: next, previous "
        }
        switch k { // (fixed keys: not the file's key map)
        case ":":
            // (HELP topic -- or the topic alone -- shows that help in the
            // box instead)
            q, ok := scrOverlayAsk(lines, cs, first, hs, found, ":")
            if !ok || trim(q) == "" || scr.overlayHelp == nil {
                break
            }
            sc := scan(q)
            sc.Blanks()
            w := sc.UptoOrEnd(csBlank)
            if abbrev(upper(w), "HELP", 1) {
                sc.Blanks()
                q = sc.TabEnd()
            }
            if l, why := scr.overlayHelp(q); why != "" {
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
                if l, ok := overlayFind(lines, cs, query, imax(found, first-1), 1); ok {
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
        first = imax(1, imin(first, n))
        hs = imax(0, hs)
    }
    scrInvalidate()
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
func scrOverlayAsk(lines []string, cs *Codec, first, hs, found int, prompt string) (string, bool) {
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
func overlayFind(lines []string, cs *Codec, query string, from, dir int) (int, bool) {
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
func overlayUTF8(cs *Codec, s string) string {
    if cs == nil {
        return s
    }
    switch cs.kind {
    case "UTF8":
        return encodeLine(cs, s)
    case "LATIN1":
        var b strings.Builder
        for i := 0; i < len(s); i++ {
            b.WriteRune(rune(s[i]))
        }
        return b.String()
    }
    return s
}

// scrOverlayDraw draws the overlay box; returns the number of lines it
// shows.
func scrOverlayDraw(lines []string, cs *Codec, first, hs int, title, foot string) int {
    return scrOverlayDrawHL(lines, cs, first, hs, title, foot, 0)
}

// scrOverlayDrawHL is scrOverlayDraw with line hl (if not 0) in the
// PICKMATCH color: a line a search found.
func scrOverlayDrawHL(lines []string, cs *Codec, first, hs int, title, foot string, hl int) int {
    scrClearNow()
    w := 30
    for _, l := range lines {
        if len(l) > w {
            w = len(l)
        }
    }
    w = imax(1, imin(w, scr.cols-6))
    h := imax(1, imin(len(lines), scr.rows-4))
    r0 := imax(1, (scr.rows-(h+2))/2+1)
    c0 := imax(1, (scr.cols-(w+4))/2+1)
    attr := "\x1b[0;" + scr.bg + ";" + areaAttr(curView(), "OVERLAY", true) + "m"
    if title == "" {
        title = " Messages "
    }
    if foot == "" {
        // (the keys it takes, as much as there is room for)
        at := " " + itoa(first) + "-" + itoa(first+h-1) + " of " + itoa(len(lines))
        foot = at + " -- Esc close  / search  : help "
        if utf8Width(foot) > w {
            foot = at + " -- Esc to close "
        }
    }
    if utf8Width(foot) > w {
        foot = " Esc "
    }
    var o strings.Builder
    o.WriteString(attr + "\x1b[" + itoa(r0) + ";" + itoa(c0) + "H" + boxTL +
        scrOverlayRule(title, w+2) + boxTR)
    for i := 1; i <= h; i++ {
        l := ""
        if first+i-1 <= len(lines) {
            l = lines[first+i-2]
        }
        var body string
        if hl != 0 && first+i-1 == hl {
            mark := "\x1b[0;" + scr.bg + ";" + areaAttr(curView(), "PICKMATCH", true) + "m"
            body = mark + scrOverlayCut(l, hs, w, cs) + attr
        } else if scr.overlayRuns != nil && l != "" {
            body = scrOverlayCutRuns(l, hs, w, cs, scr.overlayRuns(l), attr)
        } else {
            body = scrOverlayCut(l, hs, w, cs)
        }
        o.WriteString("\x1b[" + itoa(r0+i) + ";" + itoa(c0) + "H" + boxVL + " " +
            body + " " + boxVL)
    }
    o.WriteString("\x1b[" + itoa(r0+h+1) + ";" + itoa(c0) + "H" + boxBL +
        scrOverlayRule(foot, w+2) + boxBR + "\x1b[0m")
    writes(o.String())
    writes("\x1b[", itoa(r0+1), ";", itoa(c0+2), "H")
    flush()
    scr.prev = make([]*string, scr.rows)
    return h
}

// scrTabGlyphs draws the tabs of field f across their width.
func scrTabGlyphs(f *Field, g []string) {
    const fill = "\xE2\x94\x80"
    const arrow = "\xE2\x86\x92"
    if f.tabs == nil {
        return
    }
    for j := 1; j <= len(f.text); j++ {
        if f.tabs.Has(f.text[j-1]) {
            c := f.col + j - 1
            if c < 1 || c > scr.cols {
                continue
            }
            if f.text[j-1] == '\t' {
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

// scrOverlayRule is a horizontal rule n wide with text at its start.
func scrOverlayRule(text string, n int) string {
    if n <= 0 {
        return ""
    }
    // (a title too long for the box is cut, at a character's start)
    if !utf8.ValidString(text) {
        if len(text) > n {
            text = text[:n]
        }
        return text + repl(boxHL, imax(0, n-len(text)))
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
    return text + repl(boxHL, imax(0, n-w))
}

// scrOverlayCut is columns hs+1 .. hs+w of line s, as terminal text padded
// to w.
func scrOverlayCut(s string, hs, w int, cs *Codec) string {
    var o strings.Builder
    n := 0
    t := from(s, hs+1)
    for i := 0; i < len(t); i++ {
        if n >= w {
            break
        }
        o.WriteString(scrGlyph(t[i], cs))
        n++
    }
    return o.String() + repl(" ", w-n)
}

// scrOverlayCutRuns is scrOverlayCut with runs rs (columns of s, their
// SET COLOR areas over OVERLAY's background) in their colors, base the
// box's own.
func scrOverlayCutRuns(s string, hs, w int, cs *Codec, rs []Run, base string) string {
    if len(rs) == 0 {
        return scrOverlayCut(s, hs, w, cs)
    }
    v := curView()
    var o strings.Builder
    n := 0
    cur := ""
    for i := hs; i < len(s) && n < w; i++ {
        a := ""
        for _, r := range rs {
            if r.off <= i+1 && i+1 < r.off+r.n {
                a = r.attr
                break
            }
        }
        if a != cur {
            if a == "" {
                o.WriteString(base)
            } else {
                o.WriteString("\x1b[0;" + scr.bg + ";" + overAttr(v, colorsOf(v)[a], "OVERLAY") + "m")
            }
            cur = a
        }
        o.WriteString(scrGlyph(s[i], cs))
        n++
    }
    if cur != "" {
        o.WriteString(base)
    }
    return o.String() + repl(" ", w-n)
}

// scrGlyph is what to send to the terminal for character c of a field.
func scrGlyph(c byte, cs *Codec) string {
    if cs == nil {
        cs = scr.codec
    }
    if scrPlain.Has(c) {
        return string([]byte{c})
    }
    nd := scr.nondisp
    if nd == "" {
        nd = "\""
    }
    if c == '\t' || c == 0xFF && (cs == nil || !cs.ff) {
        return " "
    }
    if c >= 128 && cs != nil {
        if g, ok := codecGlyph(cs, c); ok {
            return g
        }
    }
    return nd
}

// PickItem is an item of a pick list: label, text, positions to
// highlight, value.
type PickItem struct {
    label string
    text  string
    pos   []int
    value string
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
        scrGetsize()
        screensGeometry() // (the screens under it the new size too)
        return p, true
    case "MOUSE":
        b := kbd.mouse[0]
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
func scrPickerChar(k string, cs *Codec) (string, bool) {
    if len(k) == 1 && k[0] >= 32 && k[0] < 127 {
        return k, true
    }
    if len(k) > 1 && k[0] >= 0xC2 && utf8.ValidString(k) {
        if cs == nil {
            return k, true
        }
        if cs.kind == "UTF8" {
            if b, ok := cs.enc[k]; ok {
                return string([]byte{b}), true
            }
            return "", false
        }
        if c, ok := codecInput(cs, k); ok {
            return c, true
        }
    }
    return "", false
}

// scrPicker shows a pick list in a box over the screen; returns the
// selected item's value, or fails.
func scrPicker(title, query string, find func(string) []PickItem, cs *Codec, verb string) (string, bool) {
    v, _, ok := scrPickerWithDrop(title, query, find, cs, verb, false)
    return v, ok
}

// scrPickerWithDrop shows a picker box: title, the search typed so far
// (query), the items find gives for it; Enter takes one (verb says what
// it does), Esc cancels.  With allowDrop, files dropped on the terminal
// are taken too.  The item taken, the files dropped, and false if none.
func scrPickerWithDrop(title, query string, find func(string) []PickItem, cs *Codec, verb string, allowDrop bool) (string, []fileSpec, bool) {
    if verb == "" {
        verb = "go to it"
    }
    items := find(query)
    sel, top := 1, 1
    for {
        h := scrPickerDraw(title, query, items, sel, top, cs, verb)
        k := readkeyPlain()
        switch k { // (fixed keys: not the file's key map)
        case "ESC", "C-L":
            scrInvalidate()
            return "", nil, false
        case "ENTER":
            scrInvalidate()
            if sel < 1 || sel > len(items) {
                return "", nil, false
            }
            return items[sel-1].value, nil, true
        case "PASTE":
            if allowDrop {
                if specs, ok := dropFiles(kbd.paste); ok && len(specs) > 0 {
                    scrInvalidate()
                    return "", specs, true
                }
            }
            if !strings.ContainsAny(kbd.paste, "\r\n") {
                added := false
                for t := kbd.paste; len(t) > 0; {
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
                scrBeep()
            }
        }
        sel = imax(1, imin(sel, len(items)))
        if sel < top {
            top = sel
        }
        if sel >= top+h {
            top = sel - h + 1
        }
    }
}

// scrPickerDraw draws the pick list; returns the number of items it has
// room for.
func scrPickerDraw(title, query string, items []PickItem, sel, top int, cs *Codec, verb string) int {
    scrClearNow()
    // (20 wide at least, if the screen has room)
    w := imax(1, imin(imax(20, scr.cols-6), scr.cols-4))
    h := imax(1, scr.rows-6)
    r0 := 2
    if r0+3+h > scr.rows {
        r0 = 1
    }
    c0 := imax(1, (scr.cols-(w+4))/2+1)
    v := curView()
    base := "\x1b[0;" + scr.bg + ";" + areaAttr(v, "OVERLAY", true) + "m"
    hi := "\x1b[0;" + scr.bg + ";" + overAttr(v, colorsOf(v)["PICKMATCH"], "OVERLAY") + "m"
    rev := ";7"
    foot := " "
    if len(items) == 0 {
        foot += "no matches"
    } else {
        foot += itoa(sel) + " of " + itoa(len(items))
    }
    foot += " -- Enter: " + verb + ", Esc: cancel "
    if utf8Width(foot) > w {
        foot = " Esc "
    }
    var o strings.Builder
    o.WriteString(base + "\x1b[" + itoa(r0) + ";" + itoa(c0) + "H" + boxTL +
        scrOverlayRule(" "+title+" ", w+2) + boxTR)
    room := imax(0, w-2)
    cursorCol := c0 + 3
    if w == 1 {
        o.WriteString("\x1b[" + itoa(r0+1) + ";" + itoa(c0) + "H" + boxVL + " > " + boxVL)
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
            cursorCol = c0 + 4 + imin(qtotal, room)
        } else {
            qb := query
            qtotal := len(qb)
            if qtotal > room {
                qb = qb[qtotal-room:]
            }
            qlen = len(qb)
            for i := 0; i < len(qb); i++ {
                qp.WriteString(scrGlyph(qb[i], cs))
            }
            cursorCol = c0 + 4 + imin(qtotal, room)
        }
        o.WriteString("\x1b[" + itoa(r0+1) + ";" + itoa(c0) + "H" + boxVL + " > " +
            qp.String() + repl(" ", imax(0, room-qlen)) + " " + boxVL)
    }
    o.WriteString("\x1b[" + itoa(r0+2) + ";" + itoa(c0) + "H" + boxML + repl(boxHL, w+2) + boxMR)
    for i := 0; i <= h-1; i++ {
        o.WriteString("\x1b[" + itoa(r0+3+i) + ";" + itoa(c0) + "H" + base + boxVL + " ")
        if top+i >= 1 && top+i <= len(items) {
            r := ""
            if top+i == sel {
                r = rev
            }
            o.WriteString(scrPickerItem(items[top+i-1], w, cs, r, base, hi))
        } else {
            o.WriteString(repl(" ", w))
        }
        o.WriteString(base + " " + boxVL)
    }
    o.WriteString("\x1b[" + itoa(r0+3+h) + ";" + itoa(c0) + "H" + boxBL +
        scrOverlayRule(foot, w+2) + boxBR + "\x1b[0m")
    writes(o.String())
    writes("\x1b[", itoa(r0+1), ";", itoa(cursorCol), "H")
    flush()
    scr.prev = make([]*string, scr.rows)
    return h
}

// scrPickerItem is one item of a pick list, w columns.
func scrPickerItem(it PickItem, w int, cs *Codec, rev, base, hi string) string {
    if w <= 0 {
        return ""
    }
    b0 := base[:len(base)-1]
    h0 := hi[:len(hi)-1]
    var o strings.Builder
    o.WriteString(b0 + rev + "m")
    lbl := it.label + " "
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
    for _, p := range it.pos {
        on[p] = true
    }
    s := it.text
    hs := 0
    if len(it.pos) > 0 && it.pos[len(it.pos)-1] > w-n {
        hs = imax(0, it.pos[0]-10)
    }
    if cs != nil {
        for j := hs + 1; j <= len(s) && n < w; j++ {
            if on[j] {
                o.WriteString(h0 + rev + "m")
            } else {
                o.WriteString(b0 + rev + "m")
            }
            o.WriteString(scrGlyph(s[j-1], cs))
            n++
        }
    } else {
        nd := scr.nondisp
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
    o.WriteString(b0 + rev + "m" + repl(" ", imax(0, w-n)))
    return o.String()
}

// scrInvalidate forgets what is on the terminal, so the next paint
// redraws all of it.
func scrInvalidate() {
    scr.drag, scr.dragto, scr.mouseDown = nil, nil, ""
    if scr.rows == 0 {
        return
    }
    scr.prev = make([]*string, scr.rows)
    if scr.bg != "" {
        scr.clearPending = true // (done in the next paint)
    }
}

// scrClearNow makes a clear that is waiting (a list or an overlay, drawn
// over the screen, is drawn on a clear one, as before).
func scrClearNow() {
    if scr.clearPending {
        scr.clearPending = false
        writes("\x1b[0;", scr.bg, "m\x1b[2J")
    }
}

func scrBeep() { writes("\x07") }

// scrCurfield is the field under the cursor (1-based index), or 0.
func scrCurfield() int { return mapAt(scr.crow, scr.ccol) }

type tabStop struct {
    key int
    f   *Field
}

// scrTabStops: where Tab and BackTab stop, in order.
func scrTabStops() []tabStop {
    conts := map[*Field]bool{}
    for _, f := range scr.fields {
        if f.cont != nil {
            conts[f.cont] = true
        }
    }
    var r []tabStop
    for _, f := range scr.fields {
        if !f.prot && !conts[f] {
            r = append(r, tabStop{scrTabKey(f.scr, f.row, f.col), f})
        }
    }
    sort.SliceStable(r, func(i, j int) bool { return r[i].key < r[j].key })
    return r
}

// scrTabKey is the order of a place on the terminal for Tab.
func scrTabKey(s, r, c int) int {
    return (s*scr.rows+r-1)*scr.cols + c
}

// scrCursorKey is the Tab order of the cursor.
func scrCursorKey() int {
    s := 0
    if i := scrCurfield(); i > 0 {
        s = scr.fields[i-1].scr
    } else {
        s = scrHere()
    }
    return scrTabKey(s, scr.crow, scr.ccol)
}

// scrTab: 3270 Tab.
func scrTab() {
    stops := scrTabStops()
    pos := scrCursorKey()
    var f *Field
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
        scr.crow, scr.ccol = f.row, f.col
    }
}

// scrBacktab: 3270 BackTab.
func scrBacktab() {
    if i := scrCurfield(); i > 0 {
        f := scrChainFirst(scr.fields[i-1])
        if !f.prot && (scr.crow > f.row || scr.ccol > f.col) {
            scr.crow, scr.ccol = f.row, f.col
            return
        }
    }
    stops := scrTabStops()
    pos := scrCursorKey()
    var f *Field
    for _, s := range stops {
        if s.key < pos {
            f = s.f
        }
    }
    if f == nil && len(stops) > 0 {
        f = stops[len(stops)-1].f
    }
    if f != nil {
        scr.crow, scr.ccol = f.row, f.col
    }
}

// scrChainFirst is the first row's field of the line field f is a row of.
func scrChainFirst(f *Field) *Field {
    for {
        g := scrChainPrev(f)
        if g == nil {
            return f
        }
        f = g
    }
}

// scrChainPrev is the field whose next row is f, or nil.
func scrChainPrev(f *Field) *Field {
    for _, g := range scr.fields {
        if g.cont == f {
            return g
        }
    }
    return nil
}

// scrInText: is the cursor in the text of the file?
func scrInText() bool {
    i := scrCurfield()
    if i == 0 {
        return false
    }
    a, _ := scrArea(scr.fields[i-1])
    return a == "TEXT"
}

// scrReturn: Enter in the text of the file: to the first column of the
// next line.  Returns an AID, or "" to go on.
func scrReturn() string {
    k := scrCurfield()
    if k == 0 {
        return "ENTER"
    }
    f := scr.fields[k-1]
    // (insert mode on, in a line of the file: the line split at the
    // cursor, once what was typed is in the file -- NEWLINE)
    if scr.insert && f.id.kind == fkData && !f.scroll && scrLineJoin() {
        return "NEWLINE"
    }
    from := f // (the field Enter was pressed in, for its indent)
    s := f.scr
    scrUse(scrHere())
    if f.id.kind == fkPower {
        return "ENTER"
    }
    if f.id.kind == fkInput {
        if !f.mdt {
            return "ENTER"
        }
        n := scrAreaBelow("TEXT", f.row+1, s)
        if n == nil {
            return "ENTER"
        }
        scr.crow = n.row
        scr.ccol = n.col + scrIndent(f, n)
        return ""
    }
    for f.cont != nil {
        f = f.cont
    }
    if n := scrAreaBelow("TEXT", f.row+1, s); n != nil {
        scr.crow = n.row
        scr.ccol = n.col + scrIndent(from, n)
        return ""
    }
    if scr.faBot != 0 && f.row >= scr.faBot {
        scr.crow = f.row
        if g := scrAreaOnRow("TEXT", f.row, s); g != nil {
            scr.ccol = g.col
        }
        return "SCROLLDOWN"
    }
    return ""
}

// scrIndent: AUTOINDENT: how far into field n Enter puts the cursor,
// coming from field f.
func scrIndent(f, n *Field) int {
    isText := func(x *Field) bool {
        return (x.id.kind == fkData || x.id.kind == fkInput) && x.id.has >= 3 && x.id.col == 1
    }
    if scr.autoindent == nil || !isText(f) || !isText(n) {
        return 0
    }
    ws := cs(" \t\xFF")
    // the next line's own indentation
    if w := upto(ws.Not(), n.text, 1); w > 0 {
        return imin(w-1, n.len-1)
    }
    // it is blank: that of the nearest line above it with text (on the
    // screen), a step further in after an opening bracket
    k := -1
    for i, x := range scr.fields {
        if x == n {
            k = i
        }
    }
    for i := k - 1; i >= 0; i-- {
        x := scr.fields[i]
        if x.scr != n.scr || !isText(x) || scrChainFirst(x) != x {
            continue
        }
        t := trimCBoth(scrChainGet(x), ws)
        if t == "" {
            continue
        }
        w := many(ws, x.text, 1) - 1
        if scr.autoindent.openers.Has(t[len(t)-1]) {
            w += scr.autoindent.step
        }
        return imin(imax(w, 0), n.len-1)
    }
    return 0
}

// scrTabkey: TABKEY: move to the next TABS column to the right on this
// row -- or, with insert mode on in a line of the file, true: the text is
// to be pushed there (TABPUSH, once what was typed is in the file).
func scrTabkey() bool {
    // (in a line of the file, with insert mode on or SET INDENT: done once
    // what was typed is in the file -- TABPUSH)
    if i := scrCurfield(); i > 0 && scr.fields[i-1].id.kind == fkData && !scr.fields[i-1].scroll {
        if v := viewAtCursor(); scr.insert || v != nil && v.fd.indent != 0 {
            return true
        }
    }
    scrUse(scrHere())
    for _, c := range scr.tabcols {
        if c > scr.ccol {
            if i := mapAt(scr.crow, c); i > 0 && !scr.fields[i-1].prot {
                scr.ccol = c
                return false
            }
        }
    }
    return false
}

// scrArea is the input area a field belongs to: CMD, PREFIX or TEXT.
func scrArea(f *Field) (string, bool) {
    switch f.id.kind {
    case fkCmd:
        return "CMD", true
    case fkPrefix:
        return "PREFIX", true
    case fkData, fkHex, fkInput, fkPower:
        if !f.prot || f.rest != 0 {
            return "TEXT", true
        }
    }
    return "", false
}

// scrHere is the logical screen the cursor is in (0: none).
func scrHere() int {
    if i := scrCurfield(); i > 0 {
        if s := scr.fields[i-1].scr; s != 0 {
            return s
        }
    }
    for i, g := range scr.geo {
        if g.top <= scr.crow && scr.crow < g.top+g.rows && g.left <= scr.ccol && scr.ccol < g.left+g.cols {
            return i + 1
        }
    }
    return scr.curscr
}

// scrUse makes logical screen i's layout facts the ones in use.
func scrUse(i int) {
    if i < 1 || i > len(scr.geo) || scr.geo[i-1] == nil {
        return
    }
    g := scr.geo[i-1]
    scr.faTop = g.faTop
    scr.faBot = g.faBot
    scr.currow = g.currow
    scr.cmdrow = g.cmdrow
    scr.canleft = g.canleft
    scr.textwrap = g.textwrap
    scr.tabcols = g.tabcols
    scr.autoindent = g.autoindent
}

// scrIn: does field f belong to logical screen s (0: any)?
func scrIn(f *Field, s int) bool {
    return s == 0 || f.scr == 0 || f.scr == s
}

// scrAreaOnRow is the unprotected field of area a on row r in screen s
// (not Top or End of File's, which take no typing).
func scrAreaOnRow(a string, r, s int) *Field {
    for _, f := range scr.fields {
        if f.row == r && f.rest == 0 {
            if x, _ := scrArea(f); x == a && scrIn(f, s) {
                return f
            }
        }
    }
    return nil
}

// scrAreaBelow is the first field of area a at or below row r in screen s.
func scrAreaBelow(a string, r, s int) *Field {
    for _, f := range scr.fields {
        if f.row >= r && f.rest == 0 {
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
    if i := scrCurfield(); i > 0 {
        here, _ = scrArea(scr.fields[i-1])
    }
    r := scr.crow
    s := scrHere()
    scrUse(s)
    n := len(scr.geo)
    if n == 0 {
        n = 1
    }
    var f *Field
    if dir > 0 {
        switch here {
        case "CMD":
            if scr.currow != 0 {
                f = scrAreaOnRow("TEXT", scr.currow, s)
                if f == nil {
                    f = scrAreaBelow("TEXT", scr.currow, s)
                }
                if f == nil {
                    f = scrAreaOnRow("PREFIX", scr.currow, s)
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
                scrUse(s)
            }
            if scr.currow != 0 {
                f = scrAreaOnRow("PREFIX", scr.currow, s)
                if f == nil {
                    f = scrAreaOnRow("TEXT", scr.currow, s)
                }
            }
        case "PREFIX":
            f = scrAreaOnRow("TEXT", r, s)
        }
    }
    if f == nil {
        scrUse(s)
        cr := scr.cmdrow
        if cr == 0 {
            cr = scr.rows - 1
        }
        f = scrAreaOnRow("CMD", cr, s)
    }
    if f != nil {
        scr.crow, scr.ccol = f.row, f.col
    }
}

// scrEdge: if key k would move the cursor off an edge of the file area,
// the scroll AID for it.
func scrEdge(k string) string {
    here := scrHere()
    scrUse(here)
    if scr.faBot == 0 || !(scr.faTop <= scr.crow && scr.crow <= scr.faBot) {
        return ""
    }
    // (the edge is the last row the cursor can go to: one above or below
    // it that cannot be typed on -- a git blame line, a reserved line --
    // does not stop the scrolling)
    // (nothing is above Top of File, or below End of File)
    rest := byte(0)
    if i := scrCurfield(); i > 0 {
        rest = scr.fields[i-1].rest
    }
    switch k { // (k is the function: CURSORUP ...)
    case "CURSORUP":
        if rest != 'T' && (scr.crow == scr.faTop || !scrTypable(here, scr.faTop, scr.crow-1)) {
            return "SCROLLUP"
        }
    case "CURSORDOWN":
        if rest != 'E' && (scr.crow == scr.faBot || !scrTypable(here, scr.crow+1, scr.faBot)) {
            return "SCROLLDOWN"
        }
    case "CURSORLEFT", "CURSORRIGHT":
        if scr.textwrap {
            return ""
        }
        i := scrCurfield()
        if i == 0 {
            return ""
        }
        f := scr.fields[i-1]
        if a, _ := scrArea(f); a != "TEXT" {
            return ""
        }
        if k == "CURSORLEFT" && scr.ccol == f.col && scr.canleft {
            return "SCROLLLEFT"
        }
        if k == "CURSORRIGHT" && scr.ccol == f.col+f.len-1 {
            return "SCROLLRIGHT"
        }
    }
    return ""
}

// scrTypable: can anything be typed on rows a to b of logical screen
// scr?
func scrTypable(sn, a, b int) bool {
    for _, f := range scr.fields {
        if (!f.prot || f.rest != 0) && a <= f.row && f.row <= b && (f.scr == 0 || f.scr == sn) {
            return true
        }
    }
    return false
}

// scrHome: HOME: the first unprotected field on the screen.
func scrHome() {
    for _, f := range scr.fields {
        if !f.prot {
            scr.crow, scr.ccol = f.row, f.col
            return
        }
    }
}

// mouseKeyBound: is mouse key k given a function or command where the
// pointer is (so the editor acts on it rather than its own mouse
// handling)?
func mouseKeyBound(k string) bool {
    if k == "" {
        return false
    }
    // (given something where the pointer is)
    k = keyResolve(k)
    if _, ok := scr.keycmd[k]; ok {
        return true
    }
    if _, ok := scr.keyfunc[k]; ok {
        return true
    }
    if _, ok := scr.aidkeys[k]; ok {
        return true
    }
    return false
}

// scrClickCursor puts the cursor where a mouse button given something was
// clicked: in a field to type in, or anywhere in a context (a reserved
// line, the ID line ...), so that what it runs can tell where (EXTRACT
// /CURSOR/).
func scrClickCursor(r, c int) {
    if scrInputAt(r, c, "", 0) || scrContextAt(r, c) != "" {
        scr.crow, scr.ccol = r, c
    }
}

func useKeysAt(r, c int) {
    if len(screens) > 0 {
        if s := screenAt(r, c); s >= 1 && s <= len(screens) {
            useKeys(keymapOf(screens[s-1].view))
        }
    }
}

// scrMouseEvent handles a mouse report, returning either a bound mouse
// key name to dispatch through scrRead or a built-in AID ("WHEELUP",
// "WHEELDOWN", "SCROLLLEFT", "SCROLLRIGHT", "MARKDRAG").
func scrMouseEvent() (string, string) {
    b, x, y, press := kbd.mouse[0], kbd.mouse[1], kbd.mouse[2], kbd.mouse[3]
    mn, kind := mouseKeyName(b)
    if kind == "wheel" {
        useKeysAt(y, x)
        scrKeyPos = &[2]int{y, x}
        if mouseKeyBound(mn) {
            return mn, ""
        }
        switch b & 3 {
        case 0:
            return "", "WHEELUP"
        case 1:
            return "", "WHEELDOWN"
        case 2:
            return "", "SCROLLLEFT"
        }
        return "", "SCROLLRIGHT"
    }
    if b&32 != 0 {
        // (a drag: the block marked as it goes, so it shows as it grows)
        if kind == "left" && scr.drag != nil && (scr.dragto == nil || scr.dragto[0] != y || scr.dragto[1] != x) {
            scr.dragto = []int{y, x}
            if y != scr.drag[0] || x != scr.drag[1] {
                scr.marked = [5]int{scr.drag[0], scr.drag[1], y, x, scr.drag[2]}
                return "", "MARKDRAG"
            }
        }
        return "", ""
    }
    if kind == "left" {
        if press != 0 {
            scr.mouseDown = mn
            scr.mouseDownPos = [2]int{y, x}
            if scrInputAt(y, x, "", 0) {
                scr.crow, scr.ccol = y, x
                m := 0
                if b&24 != 0 {
                    m = 1
                }
                scr.drag = []int{y, x, m}
            } else {
                scr.drag = nil
            }
            scr.dragto = nil
            return "", ""
        }
        dragged := scr.drag != nil &&
            ((scr.dragto != nil && (scr.dragto[0] != scr.drag[0] || scr.dragto[1] != scr.drag[1])) ||
                y != scr.drag[0] || x != scr.drag[1])
        if dragged {
            scr.marked = [5]int{scr.drag[0], scr.drag[1], y, x, scr.drag[2]}
            scr.drag, scr.dragto, scr.mouseDown = nil, nil, ""
            return "", "MARKDRAG"
        }
        down, pos := scr.mouseDown, scr.mouseDownPos
        scr.drag, scr.dragto, scr.mouseDown = nil, nil, ""
        if down != "" {
            useKeysAt(pos[0], pos[1])
            scrKeyPos = &[2]int{pos[0], pos[1]}
            if mouseKeyBound(down) {
                scrClickCursor(y, x)
                return down, ""
            }
        }
        return "", ""
    }
    if kind == "button" {
        if press == 0 {
            return "", ""
        }
        scr.drag, scr.dragto, scr.mouseDown = nil, nil, ""
        useKeysAt(y, x)
        scrKeyPos = &[2]int{y, x}
        if mouseKeyBound(mn) {
            scrClickCursor(y, x)
            return mn, ""
        }
        return "", ""
    }
    return "", ""
}

// scrFieldAt is the field at row r, column c and the offset of c in it.
func scrFieldAt(r, c int) (*Field, int, bool) {
    if !(1 <= r && r <= scr.rows && 1 <= c && c <= scr.cols) {
        return nil, 0, false
    }
    i := mapAt(r, c)
    if i == 0 {
        return nil, 0, false
    }
    return scr.fields[i-1], c - scr.fields[i-1].col + 1, true
}

// scrMove moves the cursor with an arrow key.
func scrMove(dr, dc int) {
    if dc != 0 {
        if f, off, ok := scrInputField(); ok && f.scroll {
            o := f.hs + off + dc
            if o >= 1 && (o <= f.hs+f.len || o <= len(f.val)+1) {
                scrScrollTo(f, o)
            }
            return
        }
    }
    area, s := "", 0
    if h := scrCursorArea(); h != nil && h.area == "TEXT" {
        area = "TEXT"
        s = h.scr
    }
    if dr != 0 {
        r := scr.crow + dr
        for 1 <= r && r <= scr.rows {
            if scrInputAt(r, scr.ccol, area, s) {
                scr.crow = r
                return
            }
            r += dr
        }
    } else {
        c := scr.ccol + dc
        for 1 <= c && c <= scr.cols {
            if scrInputAt(scr.crow, c, area, s) {
                scr.ccol = c
                return
            }
            c += dc
        }
    }
}

// scrInputField is the unprotected field under the cursor and the cursor
// offset in it.
func scrInputField() (*Field, int, bool) {
    i := scrCurfield()
    if i == 0 {
        return nil, 0, false
    }
    f := scr.fields[i-1]
    if f.prot {
        return nil, 0, false
    }
    return f, scr.ccol - f.col + 1, true
}

// scrValue is the whole text of field f.
func scrValue(f *Field) string {
    if f.scroll {
        return f.val
    }
    return f.text
}

// scrScrollShow shows scrolling field f from character hs + 1 of its
// text on.
func scrScrollShow(f *Field) {
    f.text = left(from(f.val, f.hs+1), f.len)
    if g := f.ind; g != nil {
        t := f.indT
        if f.hs > 0 {
            if p := strings.IndexByte(t, '='); p >= 0 {
                t = t[:p] + "<" + t[p+1:]
            }
        }
        if len(f.val) > f.hs+f.len && len(t) > 1 {
            t = t[:len(t)-2] + ">" + t[len(t)-1:]
        }
        g.text = left(t, g.len)
    }
}

// scrScrollTo puts the cursor at character o of scrolling field f's text.
func scrScrollTo(f *Field, o int) {
    if o <= f.hs {
        f.hs = o - 1
    } else if o > f.hs+f.len {
        f.hs = o - f.len
    }
    scr.crow = f.row
    scr.ccol = f.col + o - f.hs - 1
    scrScrollShow(f)
}

// scrScrollType types c at character o of scrolling field f's text.
func scrScrollType(f *Field, o int, c string) {
    s := f.val
    if len(s) < o {
        s = left(s, o)
    }
    k := 1
    if scr.insert {
        k = 0
    }
    // (blanks typed at the end are kept: they are the command's)
    f.val = sub(s, 1, o) + c + from(s, o+k)
    f.mdt = true
    scrScrollTo(f, o+1)
}

// scrType types a character; returns "SCROLLRIGHT" past the edge, or ""
// (ok false for a beep).
func scrType(c string) (string, bool) {
    f, o, ok := scrInputField()
    if !ok {
        scrBeep()
        return "", false
    }
    if f.scroll {
        scrScrollType(f, f.hs+o, c)
        return "", true
    }
    area, _ := scrArea(f)
    if area == "PREFIX" {
        if !f.mdt {
            f.text = repl(" ", f.len)
        }
        f.text = setAt(f.text, o, c)
    } else if f.fixed {
        f.text = setAt(f.text, o, c)
    } else if scr.insert && f.cont != nil {
        s := scrChainGet(f)
        if !scrTailPush(scrChainLast(f), s[len(s)-1:]) {
            scrBeep()
            return "", false
        }
        scrChainPut(f, sub(s, 1, o)+c+sub(s, o, -1))
    } else if scr.insert {
        if !scrTailPush(f, f.text[len(f.text)-1:]) {
            scrBeep()
            return "", false
        }
        f.text = sub(f.text, 1, o) + c + sub(f.text, o, -1)
    } else {
        f.text = setAt(f.text, o, c)
    }
    f.mdt = true
    if o < f.len {
        scr.ccol++
    } else if f.stop {
        return "", true
    } else if f.cont != nil {
        scr.crow = f.cont.row
        scr.ccol = f.cont.col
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
        if a, _ := scrArea(f); a == "PREFIX" || f.fixed {
            ok = false
        }
    }
    if !ok {
        scrBeep()
        return "", false
    }
    if f.scroll {
        scrScrollType(f, f.hs+o, "\t")
        return "", true
    }
    // (insert mode off: the tab takes the place of the character at the
    // cursor, as a character typed does)
    if !scr.insert {
        if f.cont != nil {
            scrChainPut(f, setAt(scrChainGet(f), o, "\t"))
        } else {
            f.text = setAt(f.text, o, "\t")
            f.mdt = true
        }
        if f.id.kind == fkData {
            return "TABEXPAND", true
        }
        if o < f.len {
            scr.ccol++
        }
        return "", true
    }
    // (what is pushed off the end goes into the line's tail past the
    // screen, as when a character is typed)
    if f.cont != nil {
        s := scrChainGet(f)
        if s == "" || !scrTailPush(scrChainLast(f), s[len(s)-1:]) {
            scrBeep()
            return "", false
        }
        scrChainPut(f, sub(s, 1, o)+"\t"+sub(s, o, -1))
    } else {
        if f.text == "" || !scrTailPush(f, f.text[len(f.text)-1:]) {
            scrBeep()
            return "", false
        }
        f.text = sub(f.text, 1, o) + "\t" + sub(f.text, o, -1)
        f.mdt = true
    }
    if f.id.kind == fkData {
        return "TABEXPAND", true
    }
    if o < f.len {
        scr.ccol++
    }
    return "", true
}

// scrDelete: Del in an input field -- the character at the cursor taken
// out, what is after it (the line's part off the screen too) moved left;
// false (a beep) if the cursor is not in an input field.
func scrDelete() bool {
    f, o, ok := scrInputField()
    if !ok {
        scrBeep()
        return false
    }
    if f.scroll {
        o += f.hs
        f.val = sub(f.val, 1, o) + from(f.val, o+1)
        f.mdt = true
        scrScrollShow(f)
        return true
    }
    if f.fixed {
        f.text = setAt(f.text, o, " ")
        f.mdt = true
        return true
    }
    if f.cont != nil {
        s := scrChainGet(f)
        scrChainPut(f, sub(s, 1, o)+from(s, o+1)+scrTailPull(scrChainLast(f)))
        return true
    }
    f.text = sub(f.text, 1, o) + from(f.text, o+1) + scrTailPull(f)
    f.mdt = true
    return true
}

// scrLineJoin: SET LINEJOIN ON in the file the cursor is in?
func scrLineJoin() bool {
    v := viewAtCursor()
    return v != nil && v.fd.lineJoin
}

// scrJoinNext: is the cursor at or past the end of the text of a line of
// the file (nothing but blanks from it to the end of the line, the part
// off the screen too)?  Del there joins the next line (JOINNEXT).
func scrJoinNext() bool {
    f, o, ok := scrInputField()
    if !ok || f.scroll || f.fixed || f.id.kind != fkData || !scrLineJoin() {
        return false
    }
    rest := from(f.text, o)
    last := f
    if f.cont != nil {
        rest = from(scrChainGet(f), o)
        last = scrChainLast(f)
    }
    if last.tail != nil {
        rest += *last.tail
    }
    return trim(rest) == ""
}

// scrJoinPrev: is the cursor in the first column of a line of the file?
// Backspace there joins the line to the one above (JOINPREV).
func scrJoinPrev() bool {
    f, o, ok := scrInputField()
    if !ok || f.scroll || f.fixed || f.id.kind != fkData || o != 1 || !scrLineJoin() {
        return false
    }
    start := f.id.col
    if f.id.has < 3 {
        v := viewAtCursor()
        if v == nil {
            return false
        }
        start = v.verifyL + v.hshift
    }
    return start == 1
}

// scrTailPush: inserting has pushed character c off the end of field f:
// put it at the start of the field's tail.
func scrTailPush(f *Field, c string) bool {
    if f.tail == nil {
        return c == " "
    }
    t := *f.tail
    if f.tmaxSet && len(t) >= f.tmax {
        if t == "" || t[len(t)-1] != ' ' {
            return false
        }
        t = t[:len(t)-1]
    }
    t = c + t
    f.tail = &t
    f.mdt = true
    return true
}

// scrTailPull: deleting in field f: the character that comes in at its
// end.
func scrTailPull(f *Field) string {
    if f.tail == nil || len(*f.tail) == 0 {
        return " "
    }
    c := (*f.tail)[:1]
    t := (*f.tail)[1:]
    f.tail = &t
    f.mdt = true
    return c
}

// scrChainLast is the last row of the line field f is on.
func scrChainLast(f *Field) *Field {
    for f.cont != nil {
        f = f.cont
    }
    return f
}

// scrBackspace: Backspace -- the character before the cursor taken out;
// at a field's start, the cursor just moves left.
func scrBackspace() {
    if f, off, ok := scrInputField(); ok && f.scroll {
        o := f.hs + off
        if o > 1 {
            scrScrollTo(f, o-1)
            scrDelete()
        }
        return
    }
    if _, off, ok := scrInputField(); ok && off > 1 {
        scr.ccol--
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
        scrBeep()
        return false
    }
    if f.scroll {
        if r, ok := subOK(f.val, 1, f.hs+o); ok {
            f.val = r
        }
        f.mdt = true
        scrScrollShow(f)
        return true
    }
    f.text = sub(f.text, 1, o) + repl(" ", f.len-o+1)
    f.mdt = true
    for f.cont != nil {
        f = f.cont
        f.text = repl(" ", f.len)
        f.mdt = true
    }
    if f.tail != nil {
        e := ""
        f.tail = &e
    }
    return true
}

// scrChainGet is the text of field f and the rows of the same line after
// it.
func scrChainGet(f *Field) string {
    s := ""
    for f != nil {
        s += f.text
        f = f.cont
    }
    return s
}

// scrChainPut puts s back into field f and the rows after it.
func scrChainPut(f *Field, s string) {
    for f != nil {
        p := subn(s, 1, f.len)
        if f.text != p {
            f.text = p
            f.mdt = true
        }
        s = from(s, f.len+1)
        f = f.cont
    }
}

// scrFieldEnd: END: just after the last character in the field; returns
// "ENDLINE" for the editor to scroll to the end of the line.
func scrFieldEnd() string {
    scrUse(scrHere()) // (TEXTWRAP as the screen under the cursor has it)
    fo, _, ok := scrInputField()
    if !ok {
        return ""
    }
    if fo.scroll {
        scrScrollTo(fo, len(fo.val)+1)
        return ""
    }
    if !scr.textwrap {
        if t := scrChainLast(fo).tail; t != nil && trim(*t) != "" {
            return "ENDLINE"
        }
    }
    f := scrChainFirst(fo)
    n := len(trim(scrChainGet(f)))
    for n >= f.len && f.cont != nil {
        n -= f.len
        f = f.cont
    }
    scr.crow = f.row
    if n < f.len {
        scr.ccol = f.col + n
    } else {
        scr.ccol = f.col + imax(0, f.len-1)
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
    if fo.scroll {
        scrScrollTo(fo, 1)
        return ""
    }
    f := scrChainFirst(fo)
    // (the file text scrolled sideways: the editor scrolls back, to the
    // line's first column)
    if f.id.kind == fkData && f.id.has >= 3 && f.id.col != 1 {
        return "HOMELINE"
    }
    scr.crow, scr.ccol = f.row, f.col
    return ""
}

// Undo of what is typed before it is sent

// scrSnap is what field f -- and the other rows of its line -- hold.
func scrSnap(f *Field) []snapEnt {
    var l []snapEnt
    g := scrChainFirst(f)
    for g != nil {
        l = append(l, snapEnt{g, g.text, g.mdt, g.val, g.hs, g.tail})
        g = g.cont
    }
    return l
}

// scrUndoBegin starts an undo step before a change in the field under
// the cursor.
func scrUndoBegin(kind string) *UndoStep {
    fo, _, ok := scrInputField()
    if !ok || !scrInFileArea(fo) {
        return nil
    }
    var t *UndoStep
    if len(scr.undo) > 0 {
        t = scr.undo[len(scr.undo)-1]
    }
    if kind == "type" && t != nil && t.kind == "type" &&
        t.snap[0].f == scrChainFirst(fo) && t.end != nil &&
        t.end[0] == scr.crow && t.end[1] == scr.ccol {
        return t
    }
    t = &UndoStep{kind: kind, snap: scrSnap(fo), row: scr.crow, col: scr.ccol}
    scr.undo = append(scr.undo, t)
    return t
}

func strPtrEq(a, b *string) bool {
    if a == nil || b == nil {
        return a == b
    }
    return *a == *b
}

// scrUndoEnd notes where the cursor ended -- or, if nothing changed,
// drops the step.
func scrUndoEnd(t *UndoStep) {
    if t == nil {
        return
    }
    if t.end == nil {
        changed := false
        for _, x := range t.snap {
            if x.f.text != x.text || x.f.val != x.val || !strPtrEq(x.f.tail, x.tail) {
                changed = true
                break
            }
        }
        if !changed {
            if len(scr.undo) > 0 && scr.undo[len(scr.undo)-1] == t {
                scr.undo = scr.undo[:len(scr.undo)-1]
            }
            return
        }
    }
    t.end = []int{scr.crow, scr.ccol}
}

// scrInFileArea: is f in the file area -- a line's text (or hex, or the
// input zone's and power typing's rows) or its prefix area?  Only typing
// there is taken back by Ctrl-Z (UNDO, REDO and Ctrl-Z act on the file);
// the command line's earlier commands come back with ?.
func scrInFileArea(f *Field) bool {
    switch f.id.kind {
    case fkData, fkHex, fkInput, fkPower, fkPowerline, fkPrefix:
        return true
    }
    return false
}

// scrUndoStep takes back the last step; fails if there is none.
func scrUndoStep() bool {
    if len(scr.undo) == 0 {
        return false
    }
    t := scr.undo[len(scr.undo)-1]
    scr.undo = scr.undo[:len(scr.undo)-1]
    for _, x := range t.snap {
        x.f.text = x.text
        x.f.mdt = x.mdt
        x.f.val = x.val
        x.f.hs = x.hs
        x.f.tail = x.tail
        if x.f.scroll {
            scrScrollShow(x.f)
        }
    }
    scr.crow, scr.ccol = t.row, t.col
    return true
}

// scrRead lets the user edit the screen until an attention key is
// pressed, then returns an Aid.
func scrRead() *Aid {
    var a string
    for {
        if scr.cursorHook != nil {
            scr.cursorHook()
        }
        scrPaint()
        // (the keys of the file the cursor is in)
        useKeys(keymapOf(viewAtCursor()))
        kbd.idle = scr.idle
        scrKeyPos = nil
        k := readkey()
        kbd.idle = nil
        // (a message over the command line goes at the next key, typed or
        // an attention -- QUERY LASTMSG says it again)
        if k != "RESIZE" && k != "LSP" {
            scrUncover()
        }
        // (a modified key -- C-UP, S-HOME -- that is not given anything
        // is the key without them)
        if scr.chord == "" && keyPlain(k) != k && !scrKeyGiven(k) {
            k = keyPlain(k)
        }
        if k == "MOUSE" {
            mapped, aid := scrMouseEvent()
            if aid != "" {
                if scr.chord != "" {
                    p := scr.chord
                    scr.chord = ""
                    a = "CHORDX:" + p + "," + aid
                    break
                }
                a = aid
                break
            }
            if mapped == "" {
                continue
            }
            k = mapped
        }
        // keys in chords (SET KEY A-S,A-1 ...): the first waits for the
        // second, the editor showing that it does (CHORD:); Esc forgets
        // it, and a pair that is not given anything is said to be so
        // (CHORDX:)
        if p := scr.chord; p != "" && k != "RESIZE" && k != "LSP" {
            scr.chord = ""
            if k == "ESC" {
                a = "CHORDX:"
                break
            }
            k = p + "," + k
            _, f := scr.keyfunc[k]
            _, c := scr.keycmd[k]
            if !f && !c {
                a = "CHORDX:" + k
                break
            }
        } else {
            // (what the key is given where it is pressed: CMDLINE:A-UP)
            k = keyResolve(k)
            if keyChordStarts(scrKeys(), k) {
                a = "CHORD:" + k
                break
            }
        }
        if a = scrKey(k); a != "" {
            break
        }
    }

    return scrAid(a)
}

// scrAid is the attention for key a: where the cursor is (its field, and
// its place in it) and the fields changed on the screen (none for CLEAR
// and the PA keys, which send nothing typed).
func scrAid(a string) *Aid {
    if a == "RESIZE" {
        scrGetsize()
    }
    var changed []*Field
    if !(a == "CLEAR" || a == "PA1" || a == "PA2" || a == "PA3") {
        for _, f := range scr.fields {
            if f.mdt {
                changed = append(changed, f)
            }
        }
    }
    var fo *Field
    off := 0
    if f, o, ok := scrInputField(); ok {
        fo, off = f, o
    } else if i := scrCurfield(); i > 0 {
        fo = scr.fields[i-1]
        off = scr.ccol - fo.col + 1
    }
    scr.lastArea = scrCursorArea()
    if fo != nil {
        return &Aid{a, scr.crow, scr.ccol, fo, off + fo.hs, changed}
    }
    return &Aid{a, scr.crow, scr.ccol, nil, 0, changed}
}

// scrKey handles key k (resolved: a chord, a context, a mouse event's
// key), the attention key that ends the read, "" to read on.
func scrKey(k string) string {
    if a, ok := scrFuncKey(k); ok {
        return a
    }
    if k == "PASTE" {
        return scrPasteKey()
    }
    if _, ok := scr.keycmd[k]; ok {
        return "KEY:" + k
    }
    if fn := keyFunction(k); fn != "" {
        return scrEditKey(fn)
    }
    if r, ok := scr.aidkeys[k]; ok {
        return scrAidKey(r)
    }
    return scrOtherKey(k)
}

// scrFuncKey handles key k if it is given one of the functions that
// move between fields or areas, type a tab, take back typing, or (in the
// text) end the line: the attention key that ends the read ("" to read
// on), and whether k was one of them.
func scrFuncKey(k string) (string, bool) {
    switch scr.keyfunc[k] {
    case "TABCHAR":
        u := scrUndoBegin("")
        if r, _ := scrTabchar(); r == "TABEXPAND" {
            return "TABEXPAND", true
        }
        scrUndoEnd(u)
        return "", true
    case "AREANEXT":
        scrAreaJump(1)
        return "", true
    case "AREAPREV":
        scrAreaJump(-1)
        return "", true
    case "FIELDNEXT":
        // (on the command line after a command that takes a file
        // name: complete it instead)
        if f, o, ok := scrInputField(); ok && f.id.kind == fkCmd && f.scroll &&
            scr.completeHook != nil && scr.completeHook(f.val, f.hs+o) {
            return "COMPLETE", true
        }
        scrTab()
        return "", true
    case "FIELDPREV":
        scrBacktab()
        return "", true
    case "UNDO":
        if scrUndoStep() {
            return "", true
        }
        return "UNDO", true
    case "RETURN":
        if scrInText() {
            // (SET ENTER IGNORE: nothing in the file area)
            if d := keysOf(viewAtCursor())["ENTER"]; keyBare(k) == "ENTER" && d != nil && d.mode == "IGNORE" && d.str == "" {
                return "ENTERIGNORE", true
            }
            if r := scrReturn(); r != "" {
                return r, true
            }
            return "", true
        }
        return scrAidKey("ENTER"), true
    }
    return "", false
}

// scrPasteKey handles a bracketed paste (kbd.paste): files dropped on the
// terminal (opened, asked first in the text), else text typed in as if
// at the keyboard where it can be, else PASTE for the editor.
func scrPasteKey() string {
    if !macroInRead {
        if specs, ok := dropFiles(kbd.paste); ok && len(specs) > 0 {
            f, _, inField := scrInputField()
            doOpen := false
            switch {
            case inField && (f.id.kind == fkData || f.id.kind == fkInput || f.id.kind == fkHex):
                switch scrDropPrompt(specs) {
                case "OPEN":
                    doOpen = true
                case "CANCEL":
                    return ""
                }
            case inField && f.id.kind == fkCmd && trim(f.val) != "":
                // (onto a command line with something on it: the
                // names typed in at the cursor, inserted or over
                // what is there as insert mode says -- GET <drop>;
                // names a line each are put a blank apart)
                kbd.paste = strings.TrimSpace(strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(kbd.paste))
            default:
                doOpen = true
            }
            if doOpen {
                scr.drop = specs
                return "DROP"
            }
        }
    }
    if !hasAny(scrPlain.Not(), kbd.paste) {
        if _, _, ok := scrInputField(); ok {
            u := scrUndoBegin("")
            for i := 0; i < len(kbd.paste); i++ {
                if r, _ := scrType(kbd.paste[i : i+1]); r == "SCROLLRIGHT" {
                    for j := i + 1; j < len(kbd.paste); j++ {
                        kbd.typeahead = append(kbd.typeahead, kbd.paste[j:j+1])
                    }
                    scrUndoEnd(u)
                    return "SCROLLRIGHT"
                }
            }
            scrUndoEnd(u)
            return ""
        }
    }
    scr.paste = kbd.paste
    return "PASTE"
}

// scrEditKey handles a key given function fn: the cursor keys, Home and
// End, insert mode, Del, Backspace and Ctrl-E -- an attention key when
// one of them ends the read ("" to read on).
func scrEditKey(fn string) string {
    if fn == "NONE" {
        return ""
    }
    if r := scrEdge(fn); r != "" {
        return r
    }
    switch fn {
    case "CURSORUP":
        scrMove(-1, 0)
    case "CURSORDOWN":
        scrMove(1, 0)
    case "CURSORLEFT":
        scrMove(0, -1)
    case "CURSORRIGHT":
        scrMove(0, 1)
    case "HOME":
        if scrFieldHome() == "HOMELINE" {
            return "HOMELINE"
        }
    case "END":
        if scrFieldEnd() == "ENDLINE" {
            return "ENDLINE"
        }
    case "INSERTTOGGLE":
        scr.insert = !scr.insert
        curposShow() // (its ^)
    case "DELCHAR":
        // (at or past the end of a line's text: the next line
        // joined there, once what was typed is in the file)
        if scrJoinNext() {
            return "JOINNEXT"
        }
        u := scrUndoBegin("")
        scrDelete()
        scrUndoEnd(u)
    case "BACKSPACE":
        // (in the first column of a line: joined to the one above)
        if scrJoinPrev() {
            return "JOINPREV"
        }
        u := scrUndoBegin("")
        scrBackspace()
        scrUndoEnd(u)
    case "ERASEEOF":
        u := scrUndoBegin("")
        scrEraseEOF()
        scrUndoEnd(u)
    }
    return ""
}

// scrAidKey is what attention key r (ENTER, PF5 ...) does where the
// cursor is: TABKEY, NULLKEY or COPYKEY there (the file's setting) are
// done here ("" to read on); else r ends the read.
func scrAidKey(r string) string {
    switch localPf(viewAtCursor(), r) {
    case "TABKEY":
        if scrTabkey() {
            return "TABPUSH"
        }
        return ""
    case "NULLKEY":
        return ""
    case "COPYKEY":
        scrBeep()
        return ""
    }
    return r
}

// scrOtherKey handles any other key: Esc (on the command line, clear it;
// in the text or prefix area, RESET ALL), an unknown key, or a character
// typed -- an attention key when it ends the read ("" to read on).
func scrOtherKey(k string) string {
    // (ESC or an unknown or typed character)
    switch {
    case k == "ESC": // (fixed)
        // on the command line: clear it (a step Ctrl-Z takes back);
        // in the file area: RESET ALL
        if f, _, ok := scrInputField(); ok && f.id.kind == fkCmd && f.scroll {
            if f.val != "" {
                u := scrUndoBegin("")
                f.val = ""
                f.mdt = true
                scrScrollTo(f, 1)
                scrUndoEnd(u)
            }
        } else if h := scrCursorArea(); h != nil && (h.area == "TEXT" || h.area == "PREFIX") {
            return "RESETALL"
        }
    case k == "UNKNOWN":
        scrBeep()
    default:
        if len(k) > 1 && k[0] >= 0xC2 {
            // (in the character set of the file the field shows: on
            // another logical screen, another file's)
            cc := scr.codec
            if i := scrCurfield(); i > 0 && scr.fields[i-1].cs != nil {
                cc = scr.fields[i-1].cs
            }
            if cc == nil {
                scrBeep()
                return ""
            }
            c, ok := codecInput(cc, k)
            if !ok {
                scrBeep()
                return ""
            }
            k = c
        } else if len(k) == 1 && k[0] >= 128 {
            scrBeep()
            return ""
        }
        if len(k) == 1 {
            u := scrUndoBegin("type")
            if r, _ := scrType(k); r == "SCROLLRIGHT" {
                return "SCROLLRIGHT"
            }
            scrUndoEnd(u)
        } else {
            scrBeep()
        }
    }
    return ""
}
