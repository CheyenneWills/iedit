// State the packages above the core keep in it: their part of a file's
// data, and what the screen, macros, language servers, the speller
// and the remote server share.

package editor

import (
    "net"
    "sync"
    "sync/atomic"

    "iedit/internal/utils"
)

// BMap is a file's brackets, matched.
type BMap struct {
    Partner map[int][]int // bkey(line, column) -> [line, column], or empty: none
    Foldend map[int]int   // line -> the line closing the longest block opened on it
}

// Auto-indent

var IndentWs = utils.Cs(" \t\xFF")

// FileSpec is a file path and an optional 1-based cursor position.
type FileSpec struct {
    Name   string
    Line   int
    Col    int
    HasPos bool
}

// GitInfo is git's copy of a file and the markers.
type GitInfo struct {
    State   string // "OK", "NOREPO" or "NOBASE"
    Why     string
    Rev     string
    Gitdir  string
    HasDir  bool
    Branch  string
    Head    string // the commit checked out, short, when HEAD is detached
    Stamp   string
    Base    []string
    Dirty   bool
    Hunks   [][4]int // [b1, bn, a1, an]
    Marks   map[int]string
    Blame   []string // commit of each line of git's copy ("" none); nil: not read
    BlameOK bool
    Commits map[string]string
}

var (
    ProfOpt string
)
var (
    Noprof bool
)

// StayOpen: SET STAYOPEN ON -- when the last file is closed, the pick
// list of files to edit instead of the editor ending.
var StayOpen bool

// LDiag is a diagnostic.
type LDiag struct {
    Line, Col   int
    Eline, Ecol int
    Sev         int
    Text        string
    Raw         interface{}
}

// SemReq is a semantic tokens request: its id and the text's version.
type SemReq struct {
    Id, Ver int
}

// LspDiagMsgs is the view whose messages are the current line's
// diagnostics (or a grammar's notes), or nil.
var LspDiagMsgs *View

// LspSemOff is SET SEMANTIC OFF.
var LspSemOff bool
var (
    // the names of the macros running, outermost first (the status row
    // shows them), and when that last changed
    MacroNames []string
)

var MacroInRead bool

// NoImpMacro: while a list-of-commands profile's command runs, a command
// that is not the editor's is not taken for a macro's name (nor, with
// SET MACRO ON, is a macro looked for first): only MACRO name runs one.
var NoImpMacro bool

// remoteState is what iedit --remote's server keeps: the socket it
// listens on and its path, the main loop's wake-up when a request comes,
// when the editor was last used (unix nanoseconds); under mu, the
// requests waiting and the projects the editor has open (published by
// the main goroutine); the main goroutine's --wait requests, by file;
// the directory the editor started in; and remoteProject's answers, by
// directory.
type remoteState struct {
    Ln   net.Listener
    Path string
    Wake chan struct{}
    Used atomic.Int64

    Mu    sync.Mutex
    Queue []*RemoteReq
    Roots []string

    Waits        map[*FData][]*RemoteReq
    Start        string
    ProjectCache map[string]string
}

var Remote = remoteState{Wake: make(chan struct{}, 1), Waits: map[*FData][]*RemoteReq{},
    ProjectCache: map[string]string{}}

// RemoteReq is a request from iedit --remote.
type RemoteReq struct {
    Specs   []FileSpec
    Wait    bool
    Conn    net.Conn
    Pending int // (the main goroutine's) files still in the ring, for --wait
}

// ScrGeo is where a logical screen is on the terminal, and what its
// layout set.
type ScrGeo struct {
    Top, Left, Rows, Cols        int
    FaTop, FaBot, Currow, Cmdrow int
    Canleft, Textwrap            bool
    Tabcols                      []int
    Autoindent                   *AutoIndent
}

// UndoStep is a typed change not yet sent.
type UndoStep struct {
    Kind string
    Snap []SnapEnt
    Row  int
    Col  int
    End  []int // where the cursor ended, or nil
}

type SnapEnt struct {
    F    *Field
    Text string
    Mdt  bool
    Val  string
    Hs   int
    Tail *string
}

// scrState is what the screen keeps: the terminal's size and settings,
// the fields laid out and the cursor among them, the keys and what they
// are given, the mouse, and the hooks the editor sets.  There is one,
// scr.
type scrState struct {
    // the terminal: its size, its settings while the editor has it
    // (non-empty then), its background color, the cursor shapes for
    // insert and overtype and the one shown, and whether the mouse is on
    Rows, Cols int
    Stty       string
    Bg         string
    Cursors    map[string][2]string
    Shape      string
    Mouse      bool

    // the fields laid out, the field at each place (fieldAt[row-1][col-1],
    // its index from 1; 0 none), and each row as last drawn and its
    // signature, so that a paint redraws only the rows that changed; to
    // clear the screen at the next paint
    Fields       []*Field
    FieldAt      [][]int
    Prev         []*string
    Sig          []*string
    ClearPending bool

    // the cursor's row and column, and insert mode; the cursor's place
    // was not asked for (layout's default), so it goes where something
    // can be typed
    Crow, Ccol   int
    Insert       bool
    PlaceTypable bool

    // what layout says of the current logical screen: the file area's
    // top and bottom rows (bottom 0: none), the current line's row, the
    // command line's row, whether its text can scroll left, TEXTWRAP, the
    // tab columns, AUTOINDENT, the file's character set and the character
    // shown for one that cannot be; and of all of them, the current one
    // and each one's place
    FaTop, FaBot int
    Currow       int
    Cmdrow       int
    Canleft      bool
    Textwrap     bool
    Tabcols      []int
    Autoindent   *AutoIndent
    Codec        *Codec
    Nondisp      string
    Curscr       int
    Geo          []*ScrGeo

    // the keys: those that are attentions (PF, PA, Enter ...), those given
    // a function, those given commands and (SET KEYDEF) the character the
    // commands are separated by (else LINEND's when the key is pressed);
    // the first key of a chord, pressed: the next key is the second
    Aidkeys map[string]string
    Keyfunc map[string]string
    Keycmd  map[string]string
    Keysep  map[string]string
    Keymode map[string]string
    Chord   string

    // the mouse: a drag's start (row, col, mods) and where it has got to,
    // the button down and where, and the block marked (r1, c1, r2, c2,
    // mods)
    Drag         []int
    Dragto       []int
    MouseDown    string
    MouseDownPos [2]int
    Marked       [5]int

    // what an attention hands the editor: the text pasted, the files
    // dropped, and the area the cursor was in
    Paste    string
    Drop     []FileSpec
    LastArea *AreaAt

    // the typing on the screen Ctrl-Z can take back
    Undo []*UndoStep

    // set by the editor: called before each paint (brackets, blame), when
    // waiting for a key, asked when Tab is pressed on the command line
    // (does the editor want to complete a file name there, the COMPLETE
    // attention?  The text and the character the cursor is on), and the
    // lines of HELP s, or why there are none (the screen knows nothing of
    // help)
    CursorHook   func()
    Idle         func()
    CompleteHook func(text string, off int) bool
    OverlayHelp  func(s string) ([]string, string)
    // the colors of a line in the help box (a line of help's; none for
    // others)
    OverlayRuns func(s string) []Run
}

var Scr scrState

// AutoIndent is what Enter does in the text with AUTOINDENT: what opens
// a block, and the step.
type AutoIndent struct {
    Openers utils.Cset
    Step    int
}

type AreaAt struct {
    Area string
    Scr  int
}

// LScreen is a logical screen.
type LScreen struct {
    View       *View
    Top, Left  int
    Rows, Cols int
    Status     string // "draw", "space" or ""
}

var (
    Screens []*LScreen
)
var (
    Ring []*View
)

var (
    SpellWake = make(chan struct{}, 1)
)
