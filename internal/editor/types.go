// The editor's state: views, the files they show, their lines, the
// screen's fields and attentions.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package editor

import "iedit/internal/utils"

// FData is what all the views of one file share.
type FData struct {
    Lines     []*Line // the file's lines 1..n (lines[0] is line 1)
    Undo      []*Step // undo steps, newest first (see edit.go)
    Redo      []*Step // steps UNDO reversed, for REDO, newest first
    History   []string
    Alt       int  // alterations since the last save
    diskKnown bool // disk_mtime and disk_size are set
    diskMtime int64
    DiskNoted string // the change on disk last reported (watch.go), or ""
    diskSize  int64
    Forcesave bool // the next save overwrites anyway
    backedUp  bool // the backup has been made this session
    markseq   int  // counter for new mark keys
    // the PF and PA keys and ENTER (SET PFn, PAn, ENTER): the file's own
    // (see keysOf); nil: not set yet
    pfkeys map[string]*PfDef
    Misc   map[string]string // no-effect SET options that are the file's (RECFM)
    // the keyboard's keys (SET KEY, KEYDEF): the file's too, as its PF
    // keys are (see keymapOf); nil: not set yet
    Keys *KeyMap
    // SET TABSIN, TRAILING, BACKUP, TIMECHECK, JOURNAL: the file's (how
    // it is read, saved and journalled), for all its views
    Tabsin    int    // 0 for OFF
    Indent    int    // SET INDENT: the size of a level; 0 OFF, -1 AUTO
    LineJoin  bool   // SET LINEJOIN: Enter splits lines, Del and Backspace join them
    Trailing  string // ON, OFF, REMOVE, SINGLE, EMPTY
    Backup    string // the suffix; "" for OFF
    Timecheck bool
    Readonly  bool // SET READONLY: its text is not to be changed
    JournalOn bool
    Views     []*View
    Noeol     bool   // the file's last line had no newline
    Eol       string // SET BFSLINE: what ends a line ("\n", "\r\n", "\r" ...)
    renamed   bool   // SET FNAME/FTYPE/FMODE: not yet saved under the new name
    Noread    bool   // the file is there but could not be read: SAVE would replace it
    Syntax    any    // the grammar it is colored by (a *Syntax: synOf), or nil
    SynFrom   int    // the first line whose coloring may be out of date, 0: none
    SynGuess  [2]int // past SYNC_MAX: lexed in INIT from [0], to [1] (0: none)
    SynAuto   bool   // SET SYNTAX AUTO
    Lsp       any    // its language server (an *LspSrv: lspOf), or nil
    LspURI    string
    LspVer    int
    LspOpen   bool
    LspDirty  bool
    // what the server was last sent, when it takes changes in parts: the
    // line texts, and the codec and TABSIN they were turned to UTF-8 with
    LspSnap       []string
    LspSnapCodec  *Codec
    LspSnapTabsin int
    LspTried      bool
    LspNew        bool
    Diags         []*LDiag
    Git           *GitInfo
    Journal       *JInfo
    Memory        bool // only in memory
    alt0          int  // alt when the current undo step began
    Upos          int  // undo steps done
    Savepos       int  // upos when it was saved, or -1 if no longer reachable
    SavedIn       bool // saved during the current step
    Stepalt       map[*Step]int
    Brackets      *BMap
    Action        bool // changed this session (QUERY ACTION)
    AltAuto       int  // alt at the last AUTOSAVE
    Autosaves     int
    Uniq          int
    SemReq        *SemReq // semantic tokens asked for, or nil
    SemWant       bool
    Occs          [][4]int // where the name at the cursor is: line, col, end col, kind
    OccAt         []int    // [line, column] they were asked for, or nil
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
    Text   string
    Sel    int      // selection level
    Hl     []Run    // syntax color runs, nil: not worked out
    HlOK   bool     // hl has been worked out
    Start  string   // the lexer state it was colored from ("": none)
    State  string   // the lexer state at the end of the line
    alt    bool     // changed this session (HIGHLIGHT)
    Added  bool     // inserted this session (EXTRACT /CURLINE/: NEW)
    Chg    bool     // its text changed this session (... CHANGED)
    Tag    bool     // tagged (TAG, HIGHLIGHT TAGGED)
    Notes  []string // the messages of the check rules that matched it
    Sem    []Run    // semantic token color runs, or nil
    semSet bool
    Inact  bool  // #if leaves it out (the server says)
    Out    []Run // SHELL -TERMINAL: the output's own colors (output.go)
}

// Run is a color run within a field or line: offset (1-based), length
// and SGR attributes.
type Run struct {
    Off, N int
    Attr   string
}

// VArea is a VERIFY area.
type VArea struct {
    Hex         bool
    First, Last int // last 0 for *
}

// Highlight is SET HIGHLIGHT: kind "", "ALTERED", "TAGGED" or "SELECT".
type Highlight struct {
    Kind string
    N, M int
}

// FieldKind is what a field on the screen is: a line of the file's text
// (DATA), its prefix area, the command line, the ID line ...
type FieldKind string

// The kinds of field.
const (
    FkArrow     FieldKind = "ARROW"
    FkBlame     FieldKind = "BLAME"
    FkCmd       FieldKind = "CMD"
    FkCurpos    FieldKind = "CURPOS"
    FkData      FieldKind = "DATA"
    FkDivider   FieldKind = "DIVIDER"
    FkFoldmark  FieldKind = "FOLDMARK"
    FkDiagmark  FieldKind = "DIAGMARK"
    FkGap       FieldKind = "GAP"
    FkGitmark   FieldKind = "GITMARK"
    FkGutter    FieldKind = "GUTTER"
    FkHex       FieldKind = "HEX"
    FkID        FieldKind = "ID"
    FkInput     FieldKind = "INPUT"
    FkInputzone FieldKind = "INPUTZONE"
    FkMacro     FieldKind = "MACRO"
    FkMsg       FieldKind = "MSG"
    FkPower     FieldKind = "POWER"
    FkPowerline FieldKind = "POWERLINE"
    FkPrefix    FieldKind = "PREFIX"
    FkReserved  FieldKind = "RESERVED"
    FkScale     FieldKind = "SCALE"
    FkShadow    FieldKind = "SHADOW"
    FkStat      FieldKind = "STAT"
    FkTabline   FieldKind = "TABLINE"
)

// FieldID identifies a field: ["DATA", line, col] and so on.  has is
// how many elements it has (1 to 3).
type FieldID struct {
    Kind FieldKind
    L    int
    Col  int
    Sub  string // the third element when it is a string (SHADOW), or
    // the second (RESERVED spec)
    Count int // SHADOW: the count
    Has   int
}

func Fid(kind FieldKind) FieldID { return FieldID{Kind: kind, Has: 1} }

func FidL(kind FieldKind, l int) FieldID { return FieldID{Kind: kind, L: l, Has: 2} }

func FidLC(kind FieldKind, l, c int) FieldID { return FieldID{Kind: kind, L: l, Col: c, Has: 3} }

// Cursor is where the next display puts the cursor.
type Cursor struct {
    Kind     string // "FIELD" or "ABS"
    Id       FieldID
    Off      int
    Row, Col int
    // FIELD on a file line (the wheel): when the line is not shown, the
    // nearest file row -- the top or the bottom one -- at column col
    Near bool
}

func FieldCursor(id FieldID, off int) *Cursor { return &Cursor{Kind: "FIELD", Id: id, Off: off} }

func AbsCursor(r, c int) *Cursor { return &Cursor{Kind: "ABS", Row: r, Col: c} }

// Pending is a pending prefix command: [text, shadow, row, reported,
// kind] in Icon.
type Pending struct {
    Text     string
    Shadow   bool   // typed on a shadow line
    Row      int    // the screen row it was typed on, 0: none
    Reported bool   // said to be invalid already
    Kind     string // "", "BLOCK" or "ERROR" (SET PENDING)
}

// View is a view of a file in a screen.
type View struct {
    Showmatch   *Target // SET SHOWMATCH: what to show in the color MATCH (nil: OFF)
    Fname       string
    Fd          *FData
    RangeLo     int // RANGE, 0 for the whole file
    RangeHi     int
    DispLo      int
    DispHi      int // -1 for *
    ScopeAll    bool
    Shadow      bool
    Cur         int
    Colptr      int
    VerifyL     int
    VerifyR     int // 0 for *
    Hshift      int
    DataLen     int // the file area's width in columns, at the last layout (0: none yet)
    VerifyOn    bool
    VerifyAreas []VArea
    Textwrap    bool
    Codec       *Codec
    IdCodec     *Codec
    IdFname     string
    UiCodec     *Codec
    Tabdisplay  bool
    Git         string // "HEAD", "INDEX" or "" for OFF
    Gitblame    bool
    Spell       string // SET SPELL: "", "ON" or "ALL"
    SpellLang   string // its language ("": the speller's own)
    Trunc       int    // 0 for *
    Spill       string // "", "ON", "WORD"
    Msgmode     bool
    Linend      string // "" for OFF
    Highlight   *Highlight
    Bykey       bool
    Rxchar      string // "" for REGEX OFF
    Reserved    map[string]Reserved
    CtlEsc      string            // SET CTLCHAR c ESCAPE: c ("" none)
    Ctl         map[byte]*CtlChar // SET CTLCHAR c ...: what each control character gives
    Misc        map[string]string
    Colors      map[string]*Color // SET COLOR: the screen's areas (see colorsOf)
    SynonymOff  bool              // SET SYNONYM OFF (the view's)
    Stream      bool              // SET STREAM ON: column targets search on past the line
    Filler      string            // SET FILLER: what EXPAND puts for a tab's blanks
    Preserved   *View
    Lasttarget  []int
    Lastmsg     string
    LastmsgSet  bool
    Scrrows     int
    Farows      int // 0: not shown yet
    Facols      int
    Shown       map[int]*Field
    Lastlorc    string
    Number      bool
    Prefix      string // "LEFT", "RIGHT" or ""
    Curline     string
    Scale       string // "" for OFF
    ScalePos    string
    Cmdline     string
    Msgpos      string
    Msgline     int
    Msgoverlay  bool
    Msgoff      bool
    Tabs        []int
    Msgs        []string
    Cmdtext     string
    Cursor      *Cursor
    Aidfld      *Field
    Filepos     *Cursor
    recall      int // 0: none
    ZoneL       int
    ZoneR       int // 0 for *
    CaseUpper   bool
    CaseIgnore  bool
    ArbOn       bool
    ArbChar     string
    Wrap        bool
    Stay        bool
    Varblank    bool
    SpanOn      bool
    SpanBlank   bool
    SpanN       int // 0 for *
    Step        *Step
    Points      map[string]int
    Marks       map[string]int
    Pending     map[string]*Pending
    Aidpos      []int // [line, column (0: prefix area)], or nil
    Sch         *SChange
    PrefixIn    []PrefixIn
    Aidscr      []int
    Tofeof      bool
    Tabline     string // "" for OFF
    TablinePos  string
    ColptrOn    bool
    Hex         bool
    Autosave    int // 0 for OFF
    Inputmode   string
    Inputtyped  bool
    Mask        string
    Maskdef     bool
    Autoindent  bool
    Gutter      string // "LEFT", "RIGHT", "PREFIX" or ""
}

// CtlChar is what a control character (SET CTLCHAR) gives the part of a
// reserved line after it: protected or not, a color, invisible.
type CtlChar struct {
    Prot      bool
    C         *Color
    Invisible bool
}

// Reserved is a SET RESERVED line.
type Reserved struct {
    C    *Color
    Text string
}

// PrefixIn is prefix input from an attention: [line, text, shadow, row].
type PrefixIn struct {
    L      int
    Text   string
    Shadow bool
    Row    int
}

// lines of the view's file
func (v *View) Nl() int { return len(v.Fd.Lines) }

// Ln is line l (1-based).
func (v *View) Ln(l int) *Line { return v.Fd.Lines[l-1] }

// Lt is the text of line l.
func (v *View) Lt(l int) string { return v.Fd.Lines[l-1].Text }

// Color is a color: name, extended highlighting, HIGH, background.
type Color struct {
    Name string
    Ext  string
    High bool
    Bg   string // "" for the screen's background
}

func NewColor(name, ext string, high bool, bg ...string) *Color {
    c := &Color{Name: name, Ext: ext, High: high}
    if len(bg) > 0 {
        c.Bg = bg[0]
    }
    return c
}

// Copy is a copy of color c.
func (c *Color) Copy() *Color { d := *c; return &d }

// PfDef is a PF key's definition.
type PfDef struct {
    Mode string // BEFORE AFTER ONLY IGNORE
    Str  string
}

// Field is a field of the screen.
type Field struct {
    Cover    bool           // drawn over its row's other fields, not in the way of the cursor or typing, gone at the next key (a message over the command line)
    Rest     byte           // 'T' or 'E': Top or End of File's, protected, but the cursor may rest on it
    Blames   map[int]string // BLAME: each line shown's blame, encoded in cs (blameDef: the current line's)
    BlameDef string
    Id       FieldID
    Row      int
    Col      int
    Len      int
    Prot     bool
    Attr     string
    Text     string
    Mdt      bool
    Orig     string
    Cont     *Field
    Scr      int // the logical screen it belongs to (0: none)
    Cs       *Codec
    Runs     []Run
    Stop     bool
    Fixed    bool
    Tabs     *utils.Cset
    Glyph    string
    Scroll   bool
    Val      string
    Hs       int
    Ind      *Field // the indicator field
    IndT     string // its text
    Tail     *string
    Tmax     int // 0: no limit
    TmaxSet  bool
}

func NewField(id FieldID, row, col, len int, prot bool, attr, text string) *Field {
    return &Field{Id: id, Row: row, Col: col, Len: len, Prot: prot, Attr: attr, Text: text}
}

// Aid is an attention read from the screen.
type Aid struct {
    Key     string
    Row     int
    Col     int
    Fld     *Field
    Off     int
    Changed []*Field
}

// cmdFunc is a command: what it gives is "QUIT", "CANCEL" or "", and
// whether it succeeded.
type cmdFunc func(v *View, s string) (string, bool)

// Succeed and failed are the usual command results.
func Succeed() (string, bool) { return "", true }
func Failed() (string, bool)  { return "", false }

// KeyMap is what the keyboard's keys do: an attention (AID), a function,
// or commands (with the character that separates them, KEYDEF, and when
// they run with what is on the command line: BEFORE, AFTER, ONLY --
// the default -- or IGNORE, as for a PF key).
type KeyMap struct {
    Aid, Fn, Cmd, Sep, Mode map[string]string
}

// ForgetCmd: key k is given no commands.
func (km *KeyMap) ForgetCmd(k string) {
    delete(km.Cmd, k)
    delete(km.Sep, k)
    delete(km.Mode, k)
}

// CmdMode is when key k's commands run with the command line's.
func (km *KeyMap) CmdMode(k string) string {
    if m := km.Mode[k]; m != "" {
        return m
    }
    return "ONLY"
}

// Copy is a copy of key map km, its tables its own.
func (km *KeyMap) Copy() *KeyMap {
    c := func(t map[string]string) map[string]string {
        n := map[string]string{}
        for k, x := range t {
            n[k] = x
        }
        return n
    }
    return &KeyMap{c(km.Aid), c(km.Fn), c(km.Cmd), c(km.Sep), c(km.Mode)}
}
