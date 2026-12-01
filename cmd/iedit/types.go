// The editor's state: views, the files they show, their lines, the
// screen's fields and attentions.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

// FData is what all the views of one file share.
type FData struct {
    lines     []*Line // the file's lines 1..n (lines[0] is line 1)
    undo      []*Step // undo steps, newest first (see edit.go)
    redo      []*Step // steps UNDO reversed, for REDO, newest first
    history   []string
    alt       int  // alterations since the last save
    diskKnown bool // disk_mtime and disk_size are set
    diskMtime int64
    diskNoted string // the change on disk last reported (watch.go), or ""
    diskSize  int64
    forcesave bool // the next save overwrites anyway
    backedUp  bool // the backup has been made this session
    markseq   int  // counter for new mark keys
    // the PF and PA keys and ENTER (SET PFn, PAn, ENTER): the file's own
    // (see keysOf); nil: not set yet
    pfkeys map[string]*PfDef
    misc   map[string]string // no-effect SET options that are the file's (RECFM)
    // the keyboard's keys (SET KEY, KEYDEF): the file's too, as its PF
    // keys are (see keymapOf); nil: not set yet
    keys *KeyMap
    // SET TABSIN, TRAILING, BACKUP, TIMECHECK, JOURNAL: the file's (how
    // it is read, saved and journalled), for all its views
    tabsin    int    // 0 for OFF
    indent    int    // SET INDENT: the size of a level; 0 OFF, -1 AUTO
    lineJoin  bool   // SET LINEJOIN: Enter splits lines, Del and Backspace join them
    trailing  string // ON, OFF, REMOVE, SINGLE, EMPTY
    backup    string // the suffix; "" for OFF
    timecheck bool
    readonly  bool // SET READONLY: its text is not to be changed
    journalOn bool
    views     []*View
    noeol     bool    // the file's last line had no newline
    eol       string  // SET BFSLINE: what ends a line ("\n", "\r\n", "\r" ...)
    renamed   bool    // SET FNAME/FTYPE/FMODE: not yet saved under the new name
    noread    bool    // the file is there but could not be read: SAVE would replace it
    syntax    *Syntax // the syntax it is colored by, or nil
    synFrom   int     // the first line whose coloring may be out of date, 0: none
    synGuess  [2]int  // past SYNC_MAX: lexed in INIT from [0], to [1] (0: none)
    synAuto   bool    // SET SYNTAX AUTO
    lsp       *LspSrv // its language server, or nil
    lspURI    string
    lspVer    int
    lspOpen   bool
    lspDirty  bool
    // what the server was last sent, when it takes changes in parts: the
    // line texts, and the codec and TABSIN they were turned to UTF-8 with
    lspSnap       []string
    lspSnapCodec  *Codec
    lspSnapTabsin int
    lspTried      bool
    lspNew        bool
    diags         []*LDiag
    git           *GitInfo
    journal       *JInfo
    memory        bool // only in memory
    alt0          int  // alt when the current undo step began
    upos          int  // undo steps done
    savepos       int  // upos when it was saved, or -1 if no longer reachable
    savedIn       bool // saved during the current step
    stepalt       map[*Step]int
    brackets      *BMap
    action        bool // changed this session (QUERY ACTION)
    altAuto       int  // alt at the last AUTOSAVE
    autosaves     int
    uniq          int
    semReq        *SemReq // semantic tokens asked for, or nil
    semWant       bool
    occs          [][4]int // where the name at the cursor is: line, col, end col, kind
    occAt         []int    // [line, column] they were asked for, or nil
}

// Step is one undo step: a list of entries.
type Step struct {
    e []UEntry
}

// UEntry is one change in an undo step: R (replace), I (insert) or D
// (delete).
type UEntry struct {
    kind string
    l    int      // R: line; I: after; D: first; A: line
    text string   // R: old text
    n    int      // I: count; A: old selection level
    tag  bool     // A: tagged before
    tabs bool     // R/D: text was logged with TABSIN ON (contains TAB_FILL)
    recs []*Line  // D: the lines removed
    pts  []PtSave // D: the names dropped; N: the names' places before (0: none)
}

// PtSave is a line name (or mark) dropped by a delete.
type PtSave struct {
    t   map[string]int
    k   string
    p   int
}

// Line is a line of a file.
type Line struct {
    text   string
    sel    int      // selection level
    hl     []Run    // syntax color runs, nil: not worked out
    hlOK   bool     // hl has been worked out
    start  string   // the lexer state it was colored from ("": none)
    state  string   // the lexer state at the end of the line
    alt    bool     // changed this session (HIGHLIGHT)
    added  bool     // inserted this session (EXTRACT /CURLINE/: NEW)
    chg    bool     // its text changed this session (... CHANGED)
    tag    bool     // tagged (TAG, HIGHLIGHT TAGGED)
    notes  []string // the messages of the check rules that matched it
    sem    []Run    // semantic token color runs, or nil
    semSet bool
    inact  bool  // #if leaves it out (the server says)
    out    []Run // SHELL -TERMINAL: the output's own colors (output.go)
}

// Run is a color run within a field or line: offset (1-based), length
// and SGR attributes.
type Run struct {
    off, n int
    attr   string
}

// VArea is a VERIFY area.
type VArea struct {
    hex         bool
    first, last int // last 0 for *
}

// Highlight is SET HIGHLIGHT: kind "", "ALTERED", "TAGGED" or "SELECT".
type Highlight struct {
    kind string
    n, m int
}

// FieldKind is what a field on the screen is: a line of the file's text
// (DATA), its prefix area, the command line, the ID line ...
type FieldKind string

// The kinds of field.
const (
    fkArrow     FieldKind = "ARROW"
    fkBlame     FieldKind = "BLAME"
    fkCmd       FieldKind = "CMD"
    fkCurpos    FieldKind = "CURPOS"
    fkData      FieldKind = "DATA"
    fkDivider   FieldKind = "DIVIDER"
    fkFoldmark  FieldKind = "FOLDMARK"
    fkDiagmark  FieldKind = "DIAGMARK"
    fkGap       FieldKind = "GAP"
    fkGitmark   FieldKind = "GITMARK"
    fkGutter    FieldKind = "GUTTER"
    fkHex       FieldKind = "HEX"
    fkID        FieldKind = "ID"
    fkInput     FieldKind = "INPUT"
    fkInputzone FieldKind = "INPUTZONE"
    fkMacro     FieldKind = "MACRO"
    fkMsg       FieldKind = "MSG"
    fkPower     FieldKind = "POWER"
    fkPowerline FieldKind = "POWERLINE"
    fkPrefix    FieldKind = "PREFIX"
    fkReserved  FieldKind = "RESERVED"
    fkScale     FieldKind = "SCALE"
    fkShadow    FieldKind = "SHADOW"
    fkStat      FieldKind = "STAT"
    fkTabline   FieldKind = "TABLINE"
)

// FieldID identifies a field: ["DATA", line, col] and so on.  has is
// how many elements it has (1 to 3).
type FieldID struct {
    kind FieldKind
    l    int
    col  int
    sub  string // the third element when it is a string (SHADOW), or
    // the second (RESERVED spec)
    count int // SHADOW: the count
    has   int
}

func fid(kind FieldKind) FieldID { return FieldID{kind: kind, has: 1} }

func fidL(kind FieldKind, l int) FieldID { return FieldID{kind: kind, l: l, has: 2} }

func fidLC(kind FieldKind, l, c int) FieldID { return FieldID{kind: kind, l: l, col: c, has: 3} }

// Cursor is where the next display puts the cursor.
type Cursor struct {
    kind     string // "FIELD" or "ABS"
    id       FieldID
    off      int
    row, col int
    // FIELD on a file line (the wheel): when the line is not shown, the
    // nearest file row -- the top or the bottom one -- at column col
    near bool
}

func fieldCursor(id FieldID, off int) *Cursor { return &Cursor{kind: "FIELD", id: id, off: off} }

func absCursor(r, c int) *Cursor { return &Cursor{kind: "ABS", row: r, col: c} }

// Pending is a pending prefix command: [text, shadow, row, reported,
// kind] in Icon.
type Pending struct {
    text     string
    shadow   bool   // typed on a shadow line
    row      int    // the screen row it was typed on, 0: none
    reported bool   // said to be invalid already
    kind     string // "", "BLOCK" or "ERROR" (SET PENDING)
}

// View is a view of a file in a screen.
type View struct {
    showmatch   *Target // SET SHOWMATCH: what to show in the color MATCH (nil: OFF)
    fname       string
    fd          *FData
    rangeLo     int // RANGE, 0 for the whole file
    rangeHi     int
    dispLo      int
    dispHi      int // -1 for *
    scopeAll    bool
    shadow      bool
    cur         int
    colptr      int
    verifyL     int
    verifyR     int // 0 for *
    hshift      int
    dataLen     int // the file area's width in columns, at the last layout (0: none yet)
    verifyOn    bool
    verifyAreas []VArea
    textwrap    bool
    codec       *Codec
    idCodec     *Codec
    idFname     string
    uiCodec     *Codec
    tabdisplay  bool
    git         string // "HEAD", "INDEX" or "" for OFF
    gitblame    bool
    spell       string // SET SPELL: "", "ON" or "ALL"
    spellLang   string // its language ("": the speller's own)
    trunc       int    // 0 for *
    spill       string // "", "ON", "WORD"
    msgmode     bool
    linend      string // "" for OFF
    highlight   *Highlight
    bykey       bool
    rxchar      string // "" for REGEX OFF
    reserved    map[string]Reserved
    ctlEsc      string            // SET CTLCHAR c ESCAPE: c ("" none)
    ctl         map[byte]*CtlChar // SET CTLCHAR c ...: what each control character gives
    misc        map[string]string
    colors      map[string]*Color // SET COLOR: the screen's areas (see colorsOf)
    synonymOff  bool              // SET SYNONYM OFF (the view's)
    stream      bool              // SET STREAM ON: column targets search on past the line
    filler      string            // SET FILLER: what EXPAND puts for a tab's blanks
    preserved   *View
    lasttarget  []int
    lastmsg     string
    lastmsgSet  bool
    scrrows     int
    farows      int // 0: not shown yet
    facols      int
    shown       map[int]*Field
    lastlorc    string
    number      bool
    prefix      string // "LEFT", "RIGHT" or ""
    curline     string
    scale       string // "" for OFF
    scalePos    string
    cmdline     string
    msgpos      string
    msgline     int
    msgoverlay  bool
    msgoff      bool
    tabs        []int
    msgs        []string
    cmdtext     string
    cursor      *Cursor
    aidfld      *Field
    filepos     *Cursor
    recall      int // 0: none
    zoneL       int
    zoneR       int // 0 for *
    caseUpper   bool
    caseIgnore  bool
    arbOn       bool
    arbChar     string
    wrap        bool
    stay        bool
    varblank    bool
    spanOn      bool
    spanBlank   bool
    spanN       int // 0 for *
    step        *Step
    points      map[string]int
    marks       map[string]int
    pending     map[string]*Pending
    aidpos      []int // [line, column (0: prefix area)], or nil
    sch         *SChange
    prefixIn    []PrefixIn
    aidscr      []int
    tofeof      bool
    tabline     string // "" for OFF
    tablinePos  string
    colptrOn    bool
    hex         bool
    autosave    int // 0 for OFF
    inputmode   string
    inputtyped  bool
    mask        string
    maskdef     bool
    autoindent  bool
    gutter      string // "LEFT", "RIGHT", "PREFIX" or ""
}

// Reserved is a SET RESERVED line.
// CtlChar is what a control character (SET CTLCHAR) gives the part of a
// reserved line after it: protected or not, a color, invisible.
type CtlChar struct {
    prot      bool
    c         *Color
    invisible bool
}

type Reserved struct {
    c    *Color
    text string
}

// PrefixIn is prefix input from an attention: [line, text, shadow, row].
type PrefixIn struct {
    l      int
    text   string
    shadow bool
    row    int
}

// lines of the view's file
func (v *View) nl() int { return len(v.fd.lines) }

// ln is line l (1-based).
func (v *View) ln(l int) *Line { return v.fd.lines[l-1] }

// lt is the text of line l.
func (v *View) lt(l int) string { return v.fd.lines[l-1].text }

// Color is a color: name, extended highlighting, HIGH, background.
type Color struct {
    name string
    ext  string
    high bool
    bg   string // "" for the screen's background
}

func color(name, ext string, high bool, bg ...string) *Color {
    c := &Color{name: name, ext: ext, high: high}
    if len(bg) > 0 {
        c.bg = bg[0]
    }
    return c
}

func (c *Color) copy() *Color { d := *c; return &d }

// PfDef is a PF key's definition.
type PfDef struct {
    mode string // BEFORE AFTER ONLY IGNORE
    str  string
}

// Field is a field of the screen.
type Field struct {
    cover    bool           // drawn over its row's other fields, not in the way of the cursor or typing, gone at the next key (a message over the command line)
    rest     byte           // 'T' or 'E': Top or End of File's, protected, but the cursor may rest on it
    blames   map[int]string // BLAME: each line shown's blame, encoded in cs (blameDef: the current line's)
    blameDef string
    id       FieldID
    row      int
    col      int
    len      int
    prot     bool
    attr     string
    text     string
    mdt      bool
    orig     string
    cont     *Field
    scr      int // the logical screen it belongs to (0: none)
    cs       *Codec
    runs     []Run
    stop     bool
    fixed    bool
    tabs     *Cset
    glyph    string
    scroll   bool
    val      string
    hs       int
    ind      *Field // the indicator field
    indT     string // its text
    tail     *string
    tmax     int // 0: no limit
    tmaxSet  bool
}

func field(id FieldID, row, col, len int, prot bool, attr, text string) *Field {
    return &Field{id: id, row: row, col: col, len: len, prot: prot, attr: attr, text: text}
}

// Aid is an attention read from the screen.
type Aid struct {
    key     string
    row     int
    col     int
    fld     *Field
    off     int
    changed []*Field
}

// cmdFunc is a command: what it gives is "QUIT", "CANCEL" or "", and
// whether it succeeded.
type cmdFunc func(v *View, s string) (string, bool)

// succeed and failed are the usual command results.
func succeed() (string, bool) { return "", true }
func failed() (string, bool)  { return "", false }

// KeyMap is what the keyboard's keys do: an attention (AID), a function,
// or commands (with the character that separates them, KEYDEF).
type KeyMap struct {
    aid, fn, cmd, sep map[string]string
}

func (km *KeyMap) copy() *KeyMap {
    c := func(t map[string]string) map[string]string {
        n := map[string]string{}
        for k, x := range t {
            n[k] = x
        }
        return n
    }
    return &KeyMap{c(km.aid), c(km.fn), c(km.cmd), c(km.sep)}
}
