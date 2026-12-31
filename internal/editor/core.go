// The core: loading files, views, the command table and dispatch (with
// LINEND and synonyms), PF key tables, colors.

package editor

import (
    "errors"
    "io/fs"
    "os"
    "strings"

    "iedit/internal/utils"
)

const (
    TAB_FILL    = "\xFF" // follows a tab, filling it out to its tab stop
    TAB_FILL_B  = byte(0xFF)
    MAX_NUMBER  = 2147483647 // the biggest number a command takes (number)
    MAX_ADD     = 1000000    // the most lines one ADD or DUPLICAT makes
    MAX_COLUMN  = 1000000    // the farthest column a command pads a line out to
    HISTORY_MAX = 50
)

var (
    BaseColors   map[string]*Color // screen area -> color: a new view's (SET COLOR is the view's)
    Syncolors    map[string]*Color // syntax class -> color (SET SYNCOLOR)
    SynDefcolors map[string]*Color // syntax class -> a grammar file's color
    Commands     []CmdEntry
    uniqCount    int
)

type CmdEntry struct {
    Name string
    Min  int
    Fn   cmdFunc
}

// DataCursor is the cursor on file line l at file column c.
func DataCursor(v *View, l, c int) *Cursor {
    return FieldCursor(FidL(FkData, l), c-v.VerifyL-v.Hshift+1)
}

// IsBinary: is this a binary file?  As git decides: a NUL byte in the
// first 8000.
func IsBinary(raws []string) bool {
    n := 0
    for _, l := range raws {
        k := 8000 - n
        s := l
        if k < len(s) {
            s = s[:k]
        }
        if strings.IndexByte(s, 0) >= 0 {
            return true
        }
        n += len(l) + 1
        if n >= 8000 {
            return false
        }
    }
    return false
}

// LoadFile reads file name into a new view (an empty one if it does not
// exist).
func LoadFile(name string, memory bool) *View {
    v := newView(name)
    v.Fd.Memory = memory
    var raws []string
    if memory {
        raws = nil
    } else if r, noeol, ok := ReadLines(name); ok {
        raws = r
        v.Fd.Noeol = noeol
        raws, v.Fd.Eol, v.Fd.Noeol = LineEnds(raws, noeol)
        if v.Fd.Eol != "\n" {
            Msg(v, "Lines end in "+EolName(v.Fd.Eol)+": kept so (SET BFSLINE)")
        }
    } else if _, err := os.Stat(name); err == nil || !errors.Is(err, fs.ErrNotExist) {
        // (there, but not to be read: not a new file -- saving the empty
        // one over it would lose it)
        v.Fd.Noread = true
        Msg(v, "Cannot read '"+name+"'"+LastErrText+": SAVE will not write over it (SSAVE, FFILE do)")
    } else {
        Msg(v, "New file")
    }
    if IsBinary(raws) {
        Msg(v, "Warning: this looks like a binary file")
    }
    v.Codec = CodecFor(raws)
    // (the messages so far -- the file's name in UTF-8 among them -- in
    // the file's characters now they are known)
    for i, m := range v.Msgs {
        v.Msgs[i] = FromUTF8Or(v, m)
    }
    if len(v.Msgs) > 0 {
        v.Lastmsg = v.Msgs[len(v.Msgs)-1]
    }
    switch v.Codec.Kind {
    case "LATIN1":
        Msg(v, "Not UTF-8: shown as Latin-1")
    case "BYTES":
        Msg(v, "More than 127 different non-ASCII characters: they are shown as "+NondispChar)
    }
    if v.Codec.Kind != "UTF8" {
        for _, l := range raws {
            if strings.Contains(l, TAB_FILL) {
                v.Fd.Tabsin = 0
                Msg(v, "Tabs are shown as one column (the file has byte FF)")
                break
            }
        }
    }
    v.Codec.Ff = v.Fd.Tabsin == 0
    lines := make([]*Line, 0, len(raws))
    for _, line := range raws {
        lines = append(lines, &Line{Text: TabExpand(v, DecodeOr(v.Codec, line))})
    }
    v.Fd.Lines = lines
    v.Fd.SynAuto = true
    first := ""
    hasFirst := len(raws) > 0
    if hasFirst {
        first = raws[0]
    }
    v.Fd.Syntax = FileGrammar(name, first, hasFirst)
    v.Fd.SynFrom = 1
    if !memory {
        noteDiskState(v)
        journalCheck(v)
    }
    return v
}

// newView is a view with the initial settings and no lines.
func newView(name string) *View {
    v := &View{}
    v.Fd = &FData{Views: []*View{v}}
    uniqCount++
    v.Fd.Uniq = uniqCount
    v.Fname = name
    v.Cur = 0
    v.Colptr = 1
    v.VerifyL = 1
    v.Hshift = 0
    v.Prefix = "LEFT"
    v.Curline = "M"
    v.Scale = "M+1"
    v.ScalePos = "M+1"
    v.Msgpos = "2"
    v.Msgline = 2
    v.Cmdline = "ON"
    v.Tabs = []int{1}
    for t := 5; t <= 120; t += 5 {
        v.Tabs = append(v.Tabs, t)
    }
    v.Msgs = nil
    v.Cmdtext = ""
    v.ZoneL = 1
    v.ArbChar = "$"
    v.Points = map[string]int{}
    v.Fd.Tabsin = 8
    v.Msgmode = true
    v.Linend = "#"
    v.Rxchar = "`"
    v.Reserved = map[string]Reserved{}
    v.Misc = map[string]string{}
    v.Fd.Timecheck = true
    v.Fd.Trailing = "ON"
    v.Autoindent = true
    v.Tofeof = true
    v.Mask = ""
    v.TablinePos = "-3"
    v.ColptrOn = true
    v.Stream = true
    v.Filler = " "
    v.Fd.JournalOn = true
    v.Marks = map[string]int{}
    v.Pending = map[string]*Pending{}
    v.DispLo = 0
    v.DispHi = 0
    v.Shadow = true
    v.Fd.Upos = 0
    v.Fd.Savepos = 0
    v.Fd.Stepalt = map[*Step]int{}
    v.SpanBlank = true
    v.SpanN = 2
    v.Codec = NewCodec("UTF8")
    return v
}

// RunCmdline runs the command line.  A command that fails
// stays on the command line so it can be corrected.
func RunCmdline(v *View, cmd string) (string, bool) {
    if utils.Trim(cmd) == "" {
        return Succeed()
    }
    if t := utils.TrimBoth(cmd); t == "?" || t == "=" {
        r, ok := Command(v, cmd, true, "")
        if !ok {
            v.Cmdtext = cmd
        }
        return r, ok
    }
    remember(v, cmd)
    // &command: the command stays on the command line after it has run
    keep := ""
    hasKeep := false
    sc := utils.Scan(cmd)
    sc.Blanks()
    if sc.Match("&") {
        keep = cmd
        hasKeep = true
        cmd = sc.Rest()
    }
    r, ok := runCommandsFrom(v, LinendSplit(v, cmd), true)
    if !ok {
        if hasKeep {
            v.Cmdtext = keep
        } else {
            v.Cmdtext = cmd
        }
        return Failed()
    }
    if hasKeep {
        v.Cmdtext = keep
    }
    return r, true
}

// DefaultPfkeys is the initial PF and PA key settings (PF13-24
// repeat PF1-12, but PF17 is SCHANGE 18), and the page keys'.
func DefaultPfkeys() map[string]*PfDef {
    t := map[string]*PfDef{}
    for i := 0; i <= 12; i += 12 {
        pf := func(n int) string { return "PF" + utils.Itoa(n+i) }
        t[pf(1)] = &PfDef{"BEFORE", "HELP MENU"}
        t[pf(2)] = &PfDef{"BEFORE", "SOS LINEADD"}
        t[pf(3)] = &PfDef{"BEFORE", "QUIT"}
        t[pf(4)] = &PfDef{"BEFORE", "TABKEY"}
        t[pf(5)] = &PfDef{"BEFORE", "SCHANGE " + utils.Itoa(6+i)}
        t[pf(6)] = &PfDef{"ONLY", "?"}
        t[pf(7)] = &PfDef{"BEFORE", "BACKWARD"}
        t[pf(8)] = &PfDef{"BEFORE", "FORWARD"}
        t[pf(9)] = &PfDef{"ONLY", "="}
        t[pf(10)] = &PfDef{"BEFORE", "RGTLEFT"}
        t[pf(11)] = &PfDef{"BEFORE", "SPLTJOIN"}
        t[pf(12)] = &PfDef{"BEFORE", "CURSOR HOME"}
    }
    t["PA2"] = &PfDef{"BEFORE", "NULLKEY"}
    t["PA3"] = &PfDef{"ONLY", "?"}
    t["PGUP"] = &PfDef{"BEFORE", "BACKWARD"}
    t["PGDN"] = &PfDef{"BEFORE", "FORWARD"}
    return t
}

// KeysOf is the PF and PA keys and ENTER of view v's file: each file has
// its own (all its views share them), the defaults to begin with, then
// what the profile -- run for each file -- sets.
func KeysOf(v *View) map[string]*PfDef {
    if v.Fd.pfkeys == nil {
        v.Fd.pfkeys = DefaultPfkeys()
    }
    return v.Fd.pfkeys
}

// LocalPf is what attention key aid does without an attention, in view
// v's file: TABKEY, NULLKEY or COPYKEY, else "".
func LocalPf(v *View, aid string) string {
    if v == nil {
        return ""
    }
    if d := KeysOf(v)[aid]; d != nil {
        switch d.Str {
        case "TABKEY", "NULLKEY", "COPYKEY":
            return d.Str
        }
    }
    return ""
}

// InputRow is a row typed in input mode.
type InputRow struct {
    Col  int
    Text string
}

// Commands

// Command runs one command.  fromCmdline: it was typed.  nosyn: "" to look
// for synonyms, "1" not to, "COMMAND" (from COMMAND) not for macros
// either.
func Command(v *View, cmd string, fromCmdline bool, nosyn string) (string, bool) {
    snap := RoSnapshot()
    was := RoRefused
    RoRefused = false
    nmsgs := len(v.Msgs)
    cur := v.Cur
    r, ok := commandRun(v, cmd, fromCmdline, nosyn)
    if RoRefused {
        // (a change to a read-only file: nothing was changed; the counts
        // and the current line put back, what it said of its changes
        // dropped, and it fails -- dealt with here: not again by the
        // command it was run from, or the attention)
        RoRestore(snap)
        if v.Fd.Readonly {
            v.Cur = utils.Imin(cur, Eofl(v))
        }
        RoRefused = was
        if len(v.Msgs) > nmsgs {
            v.Msgs = v.Msgs[:nmsgs]
        }
        return Emsg(v, RoMessage)
    }
    RoRefused = was
    return r, ok
}

// commandRun is command, but for read-only files.
func commandRun(v *View, cmd string, fromCmdline bool, nosyn string) (string, bool) {
    // (trailing blanks kept: they are text for CINSERT, CHANGE ...)
    TgtFor(v)
    sc := utils.Scan(cmd)
    sc.Blanks()
    {
        p := sc.Pos
        if sc.Match("?") && sc.AtEnd() {
            return Recall(v, "")
        }
        sc.Pos = p
        // !command: SHELL -TERMINAL command (its output as it comes)
        if sc.Match("!") {
            sc.Blanks()
            return CmdShellTerminal(v, sc.TabEnd())
        }
        sc.Pos = p
        if sc.Match("=") && sc.AtEnd() {
            if len(v.Fd.History) == 0 {
                Msg(v, "No previous command")
                return Succeed()
            }
            return RunLines(v, v.Fd.History[0])
        }
        sc.Pos = p
    }
    if TgtStarts(sc.Rest()) {
        // (a regular expression is searched for only with LOCATE)
        if tgtHasRegex(sc.Rest()) {
            return EmsgUTF8(v, "A regular expression needs LOCATE: LOCATE "+ToUTF8(v, utils.TrimBoth(sc.Rest())))
        }
        if fromCmdline {
            v.Lastlorc = cmd
        }
        return CmdLocate(v, sc.TabEnd())
    }
    verb, _ := sc.Many(utils.CsLetters)
    sc.Match(" ")
    rest := sc.TabEnd()
    // a macro's name is the first word, which may hold more than letters
    sc = utils.Scan(cmd)
    sc.Blanks()
    mname := sc.UptoOrEnd(utils.CsBlank)
    sc.Blanks()
    margs := sc.TabEnd()
    if nosyn == "" && !v.SynonymOff {
        // (the whole word first: a synonym's name may hold digits or non-ASCII)
        if c := SynonymLookupView(v, mname); c != nil && mname != verb {
            return runSynonym(v, c, margs)
        }
        if c := SynonymLookupView(v, verb); c != nil {
            return runSynonym(v, c, rest)
        }
    }
    // SET MACRO ON: a macro is looked for before the built-in commands
    // (not for a profile's commands: there only MACRO runs one)
    if nosyn != "COMMAND" && !NoImpMacro {
        if m, ok := v.Misc["MACRO"]; ok && utils.Upper(m) == "ON" {
            if mfile, ok := MacroFile(ToUTF8(v, mname)); ok {
                return RunMacro(v, mfile, ToUTF8(v, mname), ToUTF8(v, margs))
            }
        }
    }
    if c := CmdLookup(verb); c != nil {
        if fromCmdline {
            switch c.Name {
            case "LOCATE", "CLOCATE", "CHANGE", "FIND", "FINDUP", "NFIND", "NFINDUP":
                v.Lastlorc = cmd
            }
        }
        return c.Fn(v, rest)
    }
    if c := SetLookup(verb); c != nil {
        SetCurrentOption = c.Name
        return c.Fn(v, rest)
    }
    if nosyn != "COMMAND" && !NoImpMacro {
        if mfile, ok := MacroFile(ToUTF8(v, mname)); ok {
            return RunMacro(v, mfile, ToUTF8(v, mname), ToUTF8(v, margs))
        }
    }
    Msg(v, "Unknown command: "+cmd)
    return Failed()
}

// CmdLookup finds word (any case) in the command table.
func CmdLookup(word string) *CmdEntry {
    w := utils.Upper(word)
    for i := range Commands {
        c := &Commands[i]
        if len(w) >= c.Min && len(w) <= len(c.Name) && c.Name[:len(w)] == w {
            return c
        }
    }
    return nil
}

// LinendSplit is the commands on a line typed: split at the LINEND
// character, if LINEND is ON.
func LinendSplit(v *View, s string) []string {
    return SplitCommands(s, v.Linend)
}

// SplitCommands is the commands in s separated by sep ("": s alone).
func SplitCommands(s, sep string) []string {
    if sep == "" || !strings.Contains(s, sep) {
        return []string{s}
    }
    var r []string
    sc := utils.Scan(s)
    for !sc.AtEnd() {
        p := utils.TrimBoth(sc.FindOrEnd(sep))
        if p != "" {
            r = append(r, p)
        }
        sc.Match(sep)
    }
    return r
}

// RunLines runs each command on a line, stopping at the first that
// fails.
func RunLines(v *View, s string) (string, bool) {
    return RunCommands(v, LinendSplit(v, s))
}

// runCommands runs commands l in turn, stopping at the first that fails.
// endsEditing: does command result r end the editing -- QUIT (this file)
// or CANCEL (every file) -- so that no more commands are run?
func EndsEditing(r string) bool {
    return r == "QUIT" || r == "CANCEL"
}

func RunCommands(v *View, l []string) (string, bool) {
    return runCommandsFrom(v, l, false)
}

func runCommandsFrom(v *View, l []string, fromCmdline bool) (string, bool) {
    r := ""
    for _, c := range l {
        var ok bool
        r, ok = Command(v, c, fromCmdline, "")
        if !ok {
            return Failed()
        }
        if EndsEditing(r) {
            return r, true
        }
    }
    return r, true
}

// remember records a command entered on the command line.
func remember(v *View, cmd string) {
    h := v.Fd.History
    if len(h) == 0 || h[0] != cmd {
        v.Fd.History = append([]string{cmd}, h...)
    }
    for len(v.Fd.History) > HISTORY_MAX {
        v.Fd.History = v.Fd.History[:len(v.Fd.History)-1]
    }
    v.recall = 0
}

// Recall puts a command back on the command line (?).
func Recall(v *View, cmdtext string) (string, bool) {
    h := v.Fd.History
    if len(h) == 0 {
        Msg(v, "No previous command")
        v.Cmdtext = cmdtext
        return Succeed()
    }
    i := 1
    if v.recall != 0 && v.recall <= len(h) && utils.Trim(cmdtext) == utils.Trim(h[v.recall-1]) {
        i = (v.recall % len(h)) + 1
    }
    v.recall = i
    v.Cmdtext = h[i-1]
    return Succeed()
}

// Number is a number typed in a command, as integer() makes it, but no
// bigger than MAX_NUMBER either way.
func Number(s string) (int, bool) {
    n, ok := utils.Integer(s)
    if !ok {
        return 0, false
    }
    if n > MAX_NUMBER {
        return MAX_NUMBER, true
    }
    if n < -MAX_NUMBER {
        return -MAX_NUMBER, true
    }
    return n, true
}

// TooMany is the message for a command that would make n lines.
func TooMany(v *View, n int) (string, bool) {
    return Emsg(v, "Too many lines: "+utils.Itoa(n)+" (at most "+utils.Itoa(MAX_ADD)+" at once)")
}

// CountArg is the number of lines (or screens) argument: default 1, *
// for all.
func CountArg(v *View, s string) (int, bool) {
    s = utils.TrimBoth(s)
    if s == "" {
        return 1, true
    }
    if s == "*" {
        return v.Nl() + 2, true
    }
    if n, ok := Number(s); ok && n >= 0 {
        return n, true
    }
    BadOperand(v, s)
    return 0, false
}

// ColCountArg is a count of columns, n (1 if none): LEFT, RIGHT and
// RGTLEFT take no * (all the lines is not a number of columns).
func ColCountArg(v *View, s string) (int, bool) {
    if utils.TrimBoth(s) == "*" {
        BadOperand(v, utils.TrimBoth(s))
        return 0, false
    }
    return CountArg(v, s)
}

// MoveBy moves n lines (signed), counting only lines in scope.
func MoveBy(v *View, n int) (string, bool) {
    l, rc := StepLines(v, v.Cur, n)
    v.Cur = l
    if rc == 1 {
        if l == Tofl(v) {
            Msg(v, "TOF reached")
        } else {
            Msg(v, "EOF reached")
        }
    }
    return Succeed()
}

// EnsureCurrent keeps the current line displayed with SCOPE DISPLAY.
func EnsureCurrent(v *View) {
    if !v.ScopeAll && !InDisplay(v, v.Cur) {
        v.Cur = nextInDisplay(v, v.Cur, 1)
    }
}

func nextInDisplay(v *View, l, dir int) int {
    last := Eofl(v)
    for {
        l += dir
        if l <= Tofl(v) {
            return Tofl(v)
        }
        if l >= last || InDisplay(v, l) {
            return utils.Imin(l, last)
        }
    }
}

// TargetColumns is the columns of the first and last character target
// t found in line l (QUERY TARGET): those of the last string term found
// (for a target with &); else, for a line number or name, the
// column pointer twice.
func TargetColumns(v *View, t *Target, l int) (int, int) {
    a, b := v.Colptr, v.Colptr
    if t.Kind == TkString && l >= 1 && l <= v.Nl() {
        for _, term := range t.Terms {
            if !term.Negate {
                if r, ok := StrFind(v, v.Lt(l), term.Needle, 1); ok {
                    a, b = r.Col, r.Col+utils.Imax(r.N, 1)-1
                }
            }
        }
    }
    return a, b
}

// PageSize is the lines moved by one FORWARD/BACKWARD.
func PageSize(v *View) int {
    if v.Farows != 0 {
        if v.Farows > 1 {
            return v.Farows
        }
        return 1
    }
    reserved := v.Msgline
    if v.Msgoverlay || v.Msgoff {
        reserved = 0
    }
    if n := Scr.Rows - 3 - reserved; n > 1 {
        return n
    }
    return 1
}

// ExitRC is the editor's exit status: the return code given to the QUIT
// (or QQUIT) that quit the last file; 0 if it was quit without one, or
// filed.
var ExitRC int

// QuitRC is QUIT's operand: its return code (0 if none); ok false if it
// is not a number.
func QuitRC(s string) (int, bool) {
    a := utils.TrimBoth(s)
    if a == "" {
        return 0, true
    }
    d := strings.TrimPrefix(a, "-")
    if d == "" || utils.Upto(utils.CsDigits.Not(), d, 1) != 0 {
        return 0, false
    }
    n, ok := Number(d)
    if !ok {
        return 0, false
    }
    if strings.HasPrefix(a, "-") {
        n = -n
    }
    return n, true
}

// Colors

type areaEntry struct {
    Name string
    Min  int
}

// ColorAreas: the screen areas SET COLOR knows, with their minimum
// abbreviations.
var ColorAreas = []areaEntry{{"ARROW", 1}, {"BLOCK", 2}, {"CMDLINE", 2},
    {"CURLINE", 2}, {"FILEAREA", 1}, {"IDLINE", 1},
    {"MSGLINE", 1}, {"PENDING", 2}, {"PREFIX", 2},
    {"SCALE", 2}, {"SHADOW", 2}, {"STATAREA", 2},
    {"TABLINE", 2}, {"TOFEOF", 2},
    {"CBLOCK", 2}, {"CTOFEOF", 2}, {"CPREFIX", 2},
    {"DIVIDER", 1},
    {"GAP", 1}, {"HIGHLIGHT", 1}, {"OVERLAY", 2},
    {"TABMARK", 4}, {"GITADD", 4}, {"GITCHANGE", 4},
    {"GITDELETE", 4}, {"GITBLAME", 4}, {"PICKMATCH", 4},
    {"BRACKET", 7}, {"BRACKETERR", 10}, {"GUTTER", 3},
    {"DIAGERROR", 5}, {"DIAGWARNING", 5}, {"DIAGINFO", 5},
    {"INACTIVE", 3}, {"OCCURRENCE", 4}, {"OCCWRITE", 4},
    {"SPELL", 5}, {"MATCH", 5},
    {"HELPTITLE", 5}, {"HELPENTRY", 6}, {"HELPEMPH", 6}}

// colorNames: the color names, in the order abbreviations are tried.
var colorNames = []string{"BLUE", "RED", "PINK", "GREEN", "TURQUOISE", "YELLOW",
    "WHITE", "DEFAULT", "BLACK", "MAGENTA", "CYAN", "BROWN",
    "GREY", "GRAY", "ORANGE", "PURPLE"}

// ColorsOf is view v's colors of the screen's areas (SET COLOR is a
// view's); the initial ones for no view.
func ColorsOf(v *View) map[string]*Color {
    if v == nil {
        return BaseColors
    }
    if v.Colors == nil {
        v.Colors = CopyColors(BaseColors)
    }
    return v.Colors
}

// CopyColors is a copy of color table t.
func CopyColors(t map[string]*Color) map[string]*Color {
    c := map[string]*Color{}
    for k, x := range t {
        c[k] = x.Copy()
    }
    return c
}

// AreaAttr is the SGR parameters for screen area for a protected or
// unprotected field, in view v's colors.
func AreaAttr(v *View, area string, prot bool) string {
    c := ColorsOf(v)[area]
    if c == nil {
        c = NewColor("DEFAULT", "NONE", false)
    }
    return ColorAttr(c, prot)
}

// ColorAttr is the SGR attributes (the part after ESC [) for color c, in a
// protected field (prot) or one that can be typed in.
func ColorAttr(c *Color, prot bool) string {
    name := c.Name
    if name == "DEFAULT" {
        if prot {
            if c.High {
                name = "WHITE"
            } else {
                name = "BLUE"
            }
        } else {
            if c.High {
                name = "RED"
            } else {
                name = "GREEN"
            }
        }
    }
    s := ""
    if c.High {
        s = "1;"
    }
    fg, _ := colorSgr(name, 30)
    s += fg
    if c.Bg != "" {
        if bg, ok := colorSgr(c.Bg, 40); ok {
            s += ";" + bg
        }
    }
    switch c.Ext {
    case "BLINK":
        s += ";5"
    case "REVVIDEO":
        s += ";7"
    case "UNDERLINE":
        s += ";4"
    }
    return s
}

var basicColors = map[string]int{"BLACK": 0, "RED": 1, "GREEN": 2, "YELLOW": 3, "BROWN": 3,
    "BLUE": 4, "PINK": 5, "MAGENTA": 5, "TURQUOISE": 6, "CYAN": 6, "WHITE": 7}

// colorSgr is the SGR parameters for color name as a foreground (base
// 30) or background (base 40) color.
func colorSgr(name string, base int) (string, bool) {
    if n, ok := basicColors[name]; ok {
        return utils.Itoa(base + n), true
    }
    switch name {
    case "GREY", "GRAY":
        return utils.Itoa(base + 60), true
    case "ORANGE":
        return utils.Itoa(base+8) + ";5;208", true
    case "PURPLE":
        return utils.Itoa(base+8) + ";5;93", true
    }
    if n, ok := Number(name); ok {
        return utils.Itoa(base+8) + ";5;" + utils.Itoa(n), true
    }
    if strings.HasPrefix(name, "RGB:") && len(name) >= 10 {
        r, ok1 := Number("16r" + name[4:6])
        g, ok2 := Number("16r" + name[6:8])
        b, ok3 := Number("16r" + name[8:10])
        if ok1 && ok2 && ok3 {
            return utils.Itoa(base+8) + ";2;" + utils.Itoa(r) + ";" + utils.Itoa(g) + ";" + utils.Itoa(b), true
        }
    }
    return "", false
}

// TooFar: column (or amount) n is past MAX_COLUMN -- a line padded out
// to it would be enormous -- said so.
func TooFar(v *View, n int) bool {
    if n > MAX_COLUMN {
        Emsg(v, "Too far: column "+utils.Itoa(n)+" (at most "+utils.Itoa(MAX_COLUMN)+")")
        return true
    }
    return false
}
