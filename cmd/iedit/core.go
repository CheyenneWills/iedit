// Editor state, command dispatch and AID processing.
//
// Loading files, the command table and command dispatch, AID processing,
// and the movement and file commands (LOCATE, UP, FORWARD, SAVE, FILE,
// QUIT ...); colors.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "errors"
    "io/fs"
    "os"
    "strconv"
    "strings"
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
    baseColors   map[string]*Color // screen area -> color: a new view's (SET COLOR is the view's)
    syncolors    map[string]*Color // syntax class -> color (SET SYNCOLOR)
    synDefcolors map[string]*Color // syntax class -> a grammar file's color
    commands     []cmdEntry
    uniqCount    int
)

type cmdEntry struct {
    name string
    min  int
    fn   cmdFunc
}

// dataCursor is the cursor on file line l at file column c.
func dataCursor(v *View, l, c int) *Cursor {
    return fieldCursor(fidL(fkData, l), c-v.verifyL-v.hshift+1)
}

// edInit sets the editor's global state as it starts: the command, SET and
// QUERY tables, default colors and settings, and the subsystems (macros,
// language servers, the speller, grammars).
func edInit() {
    profileStarted = false // (no profile has run: the next runs its [startup])
    macroInit()
    lspInit()
    spellInit()
    syntaxInit()

    termTitle.on, termTitle.format, termTitle.shown = true, "iedit - %n", ""
    stayOpen = false
    prefixSyns = map[string]string{}
    nondispChar = "\""
    ringMisc = map[string]string{}

    // the initial COLOR settings (each view gets a copy)
    baseColors = map[string]*Color{}
    for _, a := range []string{"ARROW", "CURLINE", "IDLINE", "PENDING", "SCALE", "STATAREA", "TABLINE"} {
        baseColors[a] = color("DEFAULT", "NONE", true)
    }
    for _, a := range []string{"CMDLINE", "FILEAREA", "PREFIX", "SHADOW", "TOFEOF"} {
        baseColors[a] = color("DEFAULT", "NONE", false)
    }
    baseColors["MSGLINE"] = color("RED", "NONE", true)
    // syntax coloring: the classes the shipped grammars use
    syncolors = map[string]*Color{}
    syncolors["KEYWORD"] = color("WHITE", "NONE", true)
    syncolors["TYPE"] = color("GREEN", "NONE", true)
    syncolors["BUILTIN"] = color("TURQUOISE", "NONE", true)
    syncolors["COMMENT"] = color("TURQUOISE", "NONE", false)
    syncolors["STRING"] = color("YELLOW", "NONE", false)
    syncolors["NUMBER"] = color("PINK", "NONE", false)
    syncolors["PREPROC"] = color("PINK", "NONE", true)
    syncolors["LABEL"] = color("YELLOW", "NONE", true)
    syncolors["FUNCTION"] = color("BLUE", "NONE", true)
    baseColors["DIAGERROR"] = color("RED", "UNDERLINE", true)
    baseColors["DIAGWARNING"] = color("YELLOW", "UNDERLINE", true)
    baseColors["DIAGINFO"] = color("TURQUOISE", "UNDERLINE", false)
    baseColors["INACTIVE"] = color("244", "NONE", false)
    baseColors["OCCURRENCE"] = color("DEFAULT", "NONE", false, "238")
    baseColors["OCCWRITE"] = color("DEFAULT", "UNDERLINE", false, "238")
    baseColors["MATCH"] = color("DEFAULT", "REVVIDEO", false)
    baseColors["BLOCK"] = color("WHITE", "REVVIDEO", false)
    baseColors["CBLOCK"] = color("YELLOW", "REVVIDEO", false)
    baseColors["HIGHLIGHT"] = color("DEFAULT", "NONE", false, "BLUE")
    baseColors["OVERLAY"] = color("WHITE", "NONE", false, "BLUE")
    baseColors["TABMARK"] = color("245", "NONE", false)
    baseColors["GITADD"] = color("GREEN", "NONE", false)
    baseColors["GITCHANGE"] = color("YELLOW", "NONE", false)
    baseColors["GITDELETE"] = color("RED", "NONE", false)
    baseColors["GITBLAME"] = color("TURQUOISE", "NONE", false)
    baseColors["PICKMATCH"] = color("YELLOW", "NONE", true)
    baseColors["BRACKET"] = color("YELLOW", "NONE", true, "BLUE")
    baseColors["BRACKETERR"] = color("WHITE", "NONE", true, "RED")
    // (the band between the prefix area and the text: almost black)
    baseColors["GAP"] = color("DEFAULT", "NONE", false, "235")
    baseColors["GUTTER"] = color("TURQUOISE", "NONE", false, "235")
    baseColors["SPELL"] = color("PINK", "UNDERLINE", false)
    // (the help box's: on OVERLAY's background)
    baseColors["HELPTITLE"] = color("YELLOW", "NONE", true)
    baseColors["HELPENTRY"] = color("TURQUOISE", "NONE", true)
    baseColors["HELPEMPH"] = color("WHITE", "NONE", true)

    tgtInit()
    setInit()
    queryInit()
    synonyms = nil
    commands = []cmdEntry{
        {"ADD", 1, cmdAdd},
        {"ALTER", 2, cmdAlter},
        {"CANCEL", 6, cmdCancel},
        {"MERGE", 2, cmdMerge},
        {"MODIFY", 3, cmdModify},
        {"SORT", 4, cmdSort},
        {"TYPE", 1, cmdType},
        {"CAPPEND", 2, cmdCappend},
        {"CDELETE", 2, cmdCdelete},
        {"CFIRST", 2, cmdCfirst},
        {"CINSERT", 2, cmdCinsert},
        {"CLAST", 3, cmdClast},
        {"CLOCATE", 2, cmdClocate},
        {"COVERLAY", 3, cmdCoverlay},
        {"CREPLACE", 2, cmdCreplace},
        {"GET", 3, cmdGet},
        {"OVERLAY", 1, cmdOverlay},
        {"PUT", 3, cmdPut},
        {"PUTD", 4, cmdPutd},
        {"REPLACE", 1, cmdReplace},
        {"LOWERCAS", 3, cmdLowercas},
        {"REFRESH", 7, cmdRefresh},
        {"RELOAD", 6, cmdReload},
        {"REPEAT", 4, cmdRepeat},
        {"SHIFT", 2, cmdShift},
        {"SHELL", 3, cmdShell},
        {"CMS", 3, cmdShell},
        {"UPPERCAS", 3, cmdUppercas},
        {"COMMAND", 7, cmdCommand},
        {"MACRO", 5, cmdMacro},
        {"PRESERVE", 4, cmdPreserve},
        {"RESTORE", 4, cmdRestore},
        {"COPY", 2, cmdCopy},
        {"DUPLICAT", 3, cmdDuplicat},
        {"FIND", 1, cmdFind},
        {"FINDUP", 5, cmdFindup},
        {"FUP", 2, cmdFindup},
        {"JOIN", 1, cmdJoin},
        {"MOVE", 2, cmdMove},
        {"NFIND", 2, cmdNfind},
        {"NFINDUP", 6, cmdNfindup},
        {"NFUP", 3, cmdNfindup},
        {"RESET", 3, cmdReset},
        {"SCHANGE", 7, cmdSchangeCmd},
        {"SOS", 3, cmdSos},
        {"SPLIT", 2, cmdSplit},
        {"SPLTJOIN", 8, cmdSpltjoin},
        {"SPELL", 5, cmdSpell},
        {"XEDIT", 1, cmdIedit}, // (IEDIT's other name)
        {"IEDIT", 2, cmdIedit},
        {"ALL", 3, cmdAll},
        {"BACKWARD", 2, cmdBackward},
        {"BOTTOM", 1, cmdBottom},
        {"CHANGE", 1, cmdChange},
        {"COUNT", 3, cmdCount},
        {"EXTRACT", 3, cmdExtract},
        {"QUERY", 1, cmdQuery},
        {"STATUS", 4, cmdStatus},
        {"CURSOR", 3, cmdCursor},
        {"MSG", 3, cmdMsg},
        {"EMSG", 4, cmdEmsg},
        {"CMSG", 4, cmdCmsg},
        {"CMATCH", 3, cmdCmatch},
        {"DELETE", 3, cmdDelete},
        {"DOWN", 1, cmdNext},
        {"FFILE", 2, cmdFfile},
        {"FILE", 4, cmdFile},
        {"FOLD", 4, cmdFold},
        {"FORWARD", 2, cmdForward},
        {"INPUT", 1, cmdInput},
        {"COMPRESS", 4, cmdCompress},
        {"EXPAND", 3, cmdExpand},
        {"POWERINP", 3, cmdPowerinp},
        {"LEFT", 2, cmdLeft},
        {"LOCATE", 1, cmdLocate},
        {"NEXT", 1, cmdNext},
        {"QQUIT", 2, cmdQquit},
        {"QUIT", 4, cmdQuit},
        {"RIGHT", 2, cmdRight},
        {"RECOVER", 3, cmdRecover},
        {"HEXTYPE", 4, cmdHextype},
        {"SUPERSET", 3, cmdSuperset},
        {"RGTLEFT", 7, cmdRgtleft},
        {"SAVE", 4, cmdSaveCmd},
        {"SSAVE", 2, cmdSsave},
        {"SET", 3, setCommand},
        {"TOP", 3, cmdTop},
        {"UNDO", 4, cmdUndo},
        {"MARK", 4, cmdMark},
        {"CLIPBOARD", 4, cmdClipboard},
        {"FILLBOX", 4, cmdFillbox},
        {"LSP", 3, cmdLsp},
        {"IGIT", 4, cmdGit},
        {"HELP", 1, cmdHelp},
        {"FUZZY", 3, cmdFuzzy},
        {"SHOWKEY", 5, cmdShowkey},
        {"JOURNAL", 4, cmdJournal},
        {"OVERLAYBOX", 8, cmdOverlaybox},
        {"TAG", 3, cmdTag},
        {"REDO", 4, cmdRedo},
        {"UP", 1, cmdUp},
    }
}

// isBinary: is this a binary file?  As git decides: a NUL byte in the
// first 8000.
func isBinary(raws []string) bool {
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

// loadFile reads file name into a new view (an empty one if it does not
// exist).
func loadFile(name string, memory bool) *View {
    v := newView(name)
    v.fd.memory = memory
    var raws []string
    if memory {
        raws = nil
    } else if r, noeol, ok := readLines(name); ok {
        raws = r
        v.fd.noeol = noeol
        raws, v.fd.eol, v.fd.noeol = lineEnds(raws, noeol)
        if v.fd.eol != "\n" {
            msg(v, "Lines end in "+eolName(v.fd.eol)+": kept so (SET BFSLINE)")
        }
    } else if _, err := os.Stat(name); err == nil || !errors.Is(err, fs.ErrNotExist) {
        // (there, but not to be read: not a new file -- saving the empty
        // one over it would lose it)
        v.fd.noread = true
        msg(v, "Cannot read '"+name+"'"+lastErrText+": SAVE will not write over it (SSAVE, FFILE do)")
    } else {
        msg(v, "New file")
    }
    if isBinary(raws) {
        msg(v, "Warning: this looks like a binary file")
    }
    v.codec = codecFor(raws)
    // (the messages so far -- the file's name in UTF-8 among them -- in
    // the file's characters now they are known)
    for i, m := range v.msgs {
        v.msgs[i] = fromUTF8Or(v, m)
    }
    if len(v.msgs) > 0 {
        v.lastmsg = v.msgs[len(v.msgs)-1]
    }
    switch v.codec.kind {
    case "LATIN1":
        msg(v, "Not UTF-8: shown as Latin-1")
    case "BYTES":
        msg(v, "More than 127 different non-ASCII characters: they are shown as "+nondispChar)
    }
    if v.codec.kind != "UTF8" {
        for _, l := range raws {
            if strings.Contains(l, TAB_FILL) {
                v.fd.tabsin = 0
                msg(v, "Tabs are shown as one column (the file has byte FF)")
                break
            }
        }
    }
    v.codec.ff = v.fd.tabsin == 0
    lines := make([]*Line, 0, len(raws))
    for _, line := range raws {
        lines = append(lines, &Line{text: tabExpand(v, decodeOr(v.codec, line))})
    }
    v.fd.lines = lines
    v.fd.synAuto = true
    first := ""
    hasFirst := len(raws) > 0
    if hasFirst {
        first = raws[0]
    }
    v.fd.syntax = syntaxFor(name, first, hasFirst)
    v.fd.synFrom = 1
    if !memory {
        noteDiskState(v)
        journalCheck(v)
    }
    return v
}

// newView is a view with the initial settings and no lines.
func newView(name string) *View {
    v := &View{}
    v.fd = &FData{views: []*View{v}}
    uniqCount++
    v.fd.uniq = uniqCount
    v.fname = name
    v.cur = 0
    v.colptr = 1
    v.verifyL = 1
    v.hshift = 0
    v.prefix = "LEFT"
    v.curline = "M"
    v.scale = "M+1"
    v.scalePos = "M+1"
    v.msgpos = "2"
    v.msgline = 2
    v.cmdline = "ON"
    v.tabs = []int{1}
    for t := 5; t <= 120; t += 5 {
        v.tabs = append(v.tabs, t)
    }
    v.msgs = nil
    v.cmdtext = ""
    v.zoneL = 1
    v.arbChar = "$"
    v.points = map[string]int{}
    v.fd.tabsin = 8
    v.msgmode = true
    v.linend = "#"
    v.rxchar = "`"
    v.reserved = map[string]Reserved{}
    v.misc = map[string]string{}
    v.fd.timecheck = true
    v.fd.trailing = "ON"
    v.autoindent = true
    v.tofeof = true
    v.mask = ""
    v.tablinePos = "-3"
    v.colptrOn = true
    v.stream = true
    v.filler = " "
    v.fd.journalOn = true
    v.marks = map[string]int{}
    v.pending = map[string]*Pending{}
    v.dispLo = 0
    v.dispHi = 0
    v.shadow = true
    v.fd.upos = 0
    v.fd.savepos = 0
    v.fd.stepalt = map[*Step]int{}
    v.spanBlank = true
    v.spanN = 2
    v.codec = newCodec("UTF8")
    return v
}

// AID processing

// handleAid processes one attention.  Returns "QUIT" when the editor
// should end.
//
// The order is: apply changes typed in the file area, then
// prefix commands, then the PF key's command (if any), then the command
// line.
func handleAid(v *View, a *Aid) (string, bool) {
    // (news from a language server keeps the messages of the attention
    // before it, unless they are the current line's diagnostics)
    if a.key != "LSP" || lsp.diagmsgs == v {
        // (with no messages, the last one shown is still the last)
        if len(v.msgs) > 0 {
            v.lastmsg = v.msgs[len(v.msgs)-1]
            v.lastmsgSet = true
        }
        v.msgs = nil
        lsp.diagmsgs = nil
    }
    aidPlace(v, a)
    // (an attention key -- Enter, a function key, a PA key, Clear or a key
    // SET KEY gives commands -- pressed on the command line puts insert
    // mode back to overtype)
    if a.fld != nil && a.fld.id.kind == fkCmd && aidIsKey(a.key) {
        scr.insert = false
    }
    switch a.key {
    case "CLEAR":
        v.cmdtext = ""
        return succeed()
    case "PA1", "PA2", "PA3":
        if keysOf(v)[a.key] == nil {
            msg(v, fName(a.key)+" is undefined")
            return succeed()
        }
    }

    // power typing: any key is Enter
    if v.inputmode == "POWER" && !aidPropsOf(a.key).notPower {
        a.key = "ENTER"
    }
    applyChanges(v, a.changed)

    prefixInput(v, v.prefixIn, !aidPropsOf(a.key).noPrefix)

    if r, ok, done := aidKey(v, a); done {
        return r, ok
    }

    // Input mode: Enter has added what was typed, or with nothing typed
    // ends it
    if v.inputmode != "" && a.key == "ENTER" {
        v.cmdtext = ""
        if !v.inputtyped {
            inputEnd(v)
        }
        return succeed()
    }
    // SET MASK Define or Modify: Enter takes the command line as the mask
    if v.maskdef {
        v.maskdef = false
        if a.key == "ENTER" {
            v.mask = v.cmdtext
            v.cmdtext = ""
            return succeed()
        }
    }

    cmd := v.cmdtext
    v.cmdtext = ""
    // (SET ENTER IGNORE alone: Enter is Enter on the command line and in
    // the prefix area -- in the file area it does nothing, screen.go)
    if d := keysOf(v)["ENTER"]; a.key == "ENTER" && (d == nil || d.str == "") {
        v.sch = nil
        return runCmdline(v, cmd)
    }

    // During a selective change its change key makes the change
    if v.sch != nil && a.key == v.sch.chgkey {
        return schangeChange(v)
    }
    pfcmd := keysOf(v)[a.key]
    if pfcmd == nil {
        msg(v, fName(a.key)+" is undefined")
        v.cmdtext = cmd
        return succeed()
    }
    return pfRun(v, pfcmd, cmd)
}

// aidPlace notes where attention a was made: its field, its screen row
// and column, and the file line and column (or prefix area) it is on.
func aidPlace(v *View, a *Aid) {
    v.cursor = nil
    v.aidfld = a.fld
    v.aidscr = []int{a.row, a.col}
    v.prefixIn = nil
    v.aidpos = nil
    if a.fld != nil {
        switch a.fld.id.kind {
        case fkData:
            c := a.fld.id.col
            if a.fld.id.has < 3 {
                c = v.verifyL + v.hshift
            }
            v.aidpos = []int{a.fld.id.l, c + a.off - 1}
        case fkHex:
            v.aidpos = []int{a.fld.id.l, a.fld.id.col + (a.off-1)/2}
        case fkPrefix:
            v.aidpos = []int{a.fld.id.l, 0}
        }
    }
    if a.fld != nil && a.fld.id.kind != fkCmd {
        v.filepos = fieldCursor(a.fld.id, a.off)
    }
}

// aidProps is what handleAid must know of an attention key before aidKey
// does it.  noPrefix: prefix commands typed are taken but not run -- the
// key is not a request of the editor (news, a resize, scrolling, a paste,
// moving in the text).  notPower: power typing leaves it as it is (any
// other key there is Enter).
type aidProps struct {
    noPrefix, notPower bool
}

// aidKeyProps is each attention key's aidProps (none: both false).  A key
// added to aidKey that is not a request of the editor goes here too.
var aidKeyProps = map[string]aidProps{
    "RESIZE":      {noPrefix: true, notPower: true},
    "LSP":         {noPrefix: true, notPower: true},
    "DROP":        {noPrefix: true, notPower: true},
    "ENDLINE":     {noPrefix: true},
    "HOMELINE":    {noPrefix: true},
    "COMPLETE":    {noPrefix: true},
    "SCROLLUP":    {noPrefix: true},
    "SCROLLDOWN":  {noPrefix: true},
    "SCROLLLEFT":  {noPrefix: true},
    "SCROLLRIGHT": {noPrefix: true},
    "WHEELUP":     {noPrefix: true},
    "WHEELDOWN":   {noPrefix: true},
    "MARKDRAG":    {noPrefix: true},
    "PASTE":       {noPrefix: true},
    "RESETALL":    {noPrefix: true},
}

// aidIsKey: is attention key a key the user pressed to send the screen
// (ENTER, PFn, PAn, CLEAR, a key SET KEY gives commands), not one the
// editor makes (a resize, news, scrolling, a paste ...) or Ctrl-Z?
func aidIsKey(key string) bool {
    switch {
    case key == "ENTER" || key == "CLEAR" || strings.HasPrefix(key, "KEY:"):
        return true
    case strings.HasPrefix(key, "PF") || strings.HasPrefix(key, "PA"):
        _, err := strconv.Atoi(key[2:])
        return err == nil
    }
    return false
}

// aidPropsOf is key's aidProps: a chord's (CHORD:k, CHORDX:k) are both.
func aidPropsOf(key string) aidProps {
    if strings.HasPrefix(key, "CHORD") {
        return aidProps{noPrefix: true, notPower: true}
    }
    return aidKeyProps[key]
}

// aidDone is what aidKey returns for a key it has handled: handleAid's
// result, and true.
func aidDone(r string, ok bool) (string, bool, bool) { return r, ok, true }

// aidKey does what attention a's key does by itself, without the command
// line or a PF key's command: Enter in the text (a new line, a join),
// tab pushes, completion, undo, the wheel and scroll keys, pastes and
// drops, RESET ALL, chords and SET KEY's keys -- handleAid's result, and
// false for a key that is the command line's or a PF key's.
func aidKey(v *View, a *Aid) (string, bool, bool) {
    switch a.key {
    case "ENTERIGNORE":
        // (SET ENTER IGNORE, Enter in the file area: an attention -- what
        // was typed is taken, prefix commands run -- but the cursor stays
        // where it is and the command line is not run)
        if a.fld != nil {
            v.cursor = fieldCursor(a.fld.id, a.off)
        } else {
            v.cursor = absCursor(a.row, a.col)
        }
        return aidDone(succeed())
    case "RESIZE", "LSP":
        if a.fld != nil {
            v.cursor = fieldCursor(a.fld.id, a.off)
        } else {
            v.cursor = nil
        }
        return aidDone(succeed())
    case "UNDO":
        v.bykey = true
        r, _ := runLines(v, "UNDO")
        v.bykey = false
        if v.cursor == nil {
            v.cursor = absCursor(a.row, a.col)
        }
        return r, true, true
    case "ENDLINE":
        if a.fld != nil && a.fld.id.kind == fkData {
            c := len(trim(v.lt(a.fld.id.l))) + 1
            v.hshift = imax(0, c-(v.verifyL+a.fld.len-1))
            v.cursor = dataCursor(v, a.fld.id.l, c)
        } else {
            v.cursor = absCursor(a.row, a.col)
        }
        return aidDone(succeed())
    // Home in the file text scrolled sideways: its first column
    case "HOMELINE":
        if a.fld != nil && a.fld.id.kind == fkData {
            v.hshift = 0
            v.cursor = dataCursor(v, a.fld.id.l, v.verifyL)
        } else {
            v.cursor = absCursor(a.row, a.col)
        }
        return aidDone(succeed())
    case "TABEXPAND":
        v.cursor = afterTab(v, a)
        return aidDone(succeed())
    // Del at or past the end of a line's text: the next line joined at the
    // cursor; Backspace in its first column: the line joined to the one
    // above, at its end
    case "JOINNEXT", "JOINPREV":
        v.cursor = absCursor(a.row, a.col)
        p := v.aidpos
        if p == nil || !(firstl(v) <= p[0] && p[0] <= lastl(v)) {
            return aidDone(succeed())
        }
        l, c := p[0], imax(1, p[1])
        if a.key == "JOINPREV" {
            l--
            if l < firstl(v) || !inScope(v, l) {
                return aidDone(succeed())
            }
            c = len(trim(v.lt(l))) + 1
        } else if l+1 > lastl(v) || !inScope(v, l+1) {
            return aidDone(succeed())
        }
        if joinAt(v, l, c) {
            v.cursor = dataCursor(v, l, c)
            // (the line above off the top of the screen: up a line)
            if _, shown := v.shown[l]; v.shown != nil && !shown {
                v.cur, _ = stepLines(v, v.cur, -1)
            }
        }
        return aidDone(succeed())
    // Enter in the text with insert mode on: a new line at the cursor
    case "NEWLINE":
        p := v.aidpos
        if p == nil {
            return aidDone(succeed())
        }
        l, c := p[0], imax(1, p[1])
        switch {
        case l < firstl(v) || l > lastl(v):
            // (on Top or End of File: a new first or last line)
            at := tofl(v)
            if l > lastl(v) {
                at = lastl(v)
            }
            if insertLines(v, at, []string{""}, nil) {
                v.fd.alt++
                v.cursor = dataCursor(v, at+1, 1)
                newlineShown(v, at+1)
            }
        default:
            if col, ok := newlineAt(v, l, c); ok {
                v.cursor = dataCursor(v, l+1, col)
                newlineShown(v, l+1)
            }
        }
        return aidDone(succeed())
    // the tab key with insert mode on: the text from the cursor pushed to
    // the next TABS column (edit.go)
    case "TABPUSH":
        if p := v.aidpos; p != nil && p[1] > 0 {
            if t := tabTarget(v, p[0], p[1], 1); t > 0 {
                if scr.insert {
                    tabPush(v, p[0], p[1], t)
                }
                v.cursor = dataCursor(v, p[0], t)
                return aidDone(succeed())
            }
        }
        v.cursor = absCursor(a.row, a.col) // (no stop after it: where it was)
        return aidDone(succeed())
    // Tab after a command that takes a file name: complete it (complete.go)
    case "COMPLETE":
        v.cursor = absCursor(a.row, a.col)
        if a.fld != nil && a.fld.scroll {
            complete(v, a.fld.val, a.off)
        }
        return aidDone(succeed())
    case "WHEELUP", "WHEELDOWN":
        n := 3
        if a.key == "WHEELUP" {
            n = -3
        }
        v.cur, _ = stepLines(v, v.cur, n)
        // (the cursor stays on its line as the lines move, until that
        // line goes off the screen: then on the top or bottom row)
        if a.fld != nil && (a.fld.id.kind == fkData || a.fld.id.kind == fkPrefix) {
            c := fieldCursor(a.fld.id, a.off)
            c.near, c.col = true, a.col
            v.cursor = c
        } else {
            v.cursor = absCursor(a.row, a.col)
        }
        return aidDone(succeed())
    case "MARKDRAG":
        markDrag(v, scr.marked[0], scr.marked[1], scr.marked[2], scr.marked[3], scr.marked[4] != 0)
        v.cursor = absCursor(a.row, a.col)
        return aidDone(succeed())
    case "PASTE":
        v.bykey = true
        pasteText(v, scr.paste)
        v.bykey = false
        if v.cursor == nil {
            v.cursor = absCursor(a.row, a.col)
        }
        return aidDone(succeed())
    case "DROP":
        openDroppedFiles(v, scr.drop)
        scr.drop = nil
        if v.cursor == nil {
            v.cursor = absCursor(a.row, a.col)
        }
        return aidDone(succeed())
    case "RESETALL":
        // (Esc in the file area: pending prefix commands and the block
        // forgotten)
        cmdReset(v, "ALL")
        v.cursor = absCursor(a.row, a.col)
        return aidDone(succeed())
    case "SCROLLUP", "SCROLLDOWN", "SCROLLLEFT", "SCROLLRIGHT":
        if v.inputmode != "" && (a.key == "SCROLLUP" || a.key == "SCROLLDOWN") {
            return aidDone(succeed())
        }
        switch a.key {
        case "SCROLLUP":
            v.cur, _ = stepLines(v, v.cur, -1)
        case "SCROLLDOWN":
            v.cur, _ = stepLines(v, v.cur, 1)
        case "SCROLLLEFT":
            v.hshift = imax(0, v.hshift-1)
        case "SCROLLRIGHT":
            if v.textwrap && a.fld != nil && a.fld.id.kind == fkData {
                v.cursor = fieldCursor(fidLC(fkData, a.fld.id.l, a.fld.id.col+a.fld.len), 1)
                return aidDone(succeed())
            }
            v.hshift++
        }
        v.cursor = absCursor(a.row, a.col)
        return aidDone(succeed())
    default:
        // the first key of a chord: wait for the second (screen.go)
        if strings.HasPrefix(a.key, "CHORD:") {
            scr.chord = a.key[6:]
            msg(v, keyBare(scr.chord)+"-  (a chord: the second key, or Esc)")
            v.cursor = absCursor(a.row, a.col)
            return aidDone(succeed())
        }
        if strings.HasPrefix(a.key, "CHORDX:") {
            v.cursor = absCursor(a.row, a.col)
            if k := a.key[7:]; k != "" {
                emsg(v, keyBare(k)+" is not given anything")
                return aidDone(failed())
            }
            return aidDone(succeed())
        }
        if strings.HasPrefix(a.key, "KEY:") {
            v.bykey = true
            var r string
            // (split at LINEND's character as it is now, or at SET
            // KEYDEF's own)
            if c, ok := keymapOf(v).cmd[a.key[4:]]; ok {
                // (the current line stays, unless moving it is the
                // command's purpose: keyline.go)
                if sep, ok := keymapOf(v).sep[a.key[4:]]; ok {
                    l := splitCommands(c, sep)
                    r, _ = keyKeepLine(v, l, func() (string, bool) { return runCommands(v, l) })
                } else if trimBoth(c) == "?" {
                    // (each press one command further back, as PF6)
                    r, _ = recall(v, v.cmdtext)
                } else {
                    r, _ = keyKeepLine(v, linendSplit(v, c), func() (string, bool) { return runLines(v, c) })
                }
            }
            v.bykey = false
            if v.cursor == nil {
                v.cursor = absCursor(a.row, a.col)
            }
            return r, true, true
        }
    }
    return "", false, false
}

// pfRun runs PF (PA) key definition pfcmd as the key does when pressed,
// with cmd on the command line: BEFORE it (the default), AFTER it, ONLY
// the key's (the command line kept), or the key's only if the command
// line is empty (IGNORE) -- for a key pressed, and for SOS PFn.
func pfRun(v *View, pfcmd *PfDef, cmd string) (string, bool) {
    // SCHANGE takes a CHANGE command from the command line
    {
        sc := scan(pfcmd.str)
        sc.Blanks()
        w, _ := sc.Many(csLetters)
        if abbrev(w, "SCHANGE", 7) {
            return cmdSchange(v, sc.Rest(), cmd)
        }
    }
    v.sch = nil
    switch pfcmd.mode {
    case "ONLY":
        v.cmdtext = cmd
        return runPfkey(v, pfcmd.str, cmd)
    case "IGNORE":
        if trim(cmd) != "" {
            return runCmdline(v, cmd)
        }
        return runPfkey(v, pfcmd.str, cmd)
    case "AFTER":
        if r, ok := runCmdline(v, cmd); ok && endsEditing(r) {
            return r, ok
        }
        return runPfkey(v, pfcmd.str, cmd)
    default:
        if r, ok := runPfkey(v, pfcmd.str, cmd); ok && endsEditing(r) {
            return r, ok
        }
        return runCmdline(v, cmd)
    }
}

// afterTab is the cursor position just after the tab the cursor was on
// at attention a.
func afterTab(v *View, a *Aid) *Cursor {
    l := a.fld.id.l
    start := a.fld.id.col
    if a.fld.id.has < 3 {
        start = v.verifyL + v.hshift
    }
    c := start + a.off - 1
    c++
    for v.fd.tabsin != 0 && ch(v.lt(l), c) == TAB_FILL_B {
        c++
    }
    if c < start+a.fld.len {
        return fieldCursor(a.fld.id, c-start+1)
    }
    if v.textwrap {
        return fieldCursor(fidLC(fkData, l, start+a.fld.len), c-start-a.fld.len+1)
    }
    v.hshift += c - start - a.fld.len + 1
    return fieldCursor(fidL(fkData, l), a.fld.len)
}

// runCmdline runs the command line.  A command that fails
// stays on the command line so it can be corrected.
func runCmdline(v *View, cmd string) (string, bool) {
    if trim(cmd) == "" {
        return succeed()
    }
    if t := trimBoth(cmd); t == "?" || t == "=" {
        r, ok := command(v, cmd, true, "")
        if !ok {
            v.cmdtext = cmd
        }
        return r, ok
    }
    remember(v, cmd)
    // &command: the command stays on the command line after it has run
    keep := ""
    hasKeep := false
    sc := scan(cmd)
    sc.Blanks()
    if sc.Match("&") {
        keep = cmd
        hasKeep = true
        cmd = sc.Rest()
    }
    r, ok := runCommandsFrom(v, linendSplit(v, cmd), true)
    if !ok {
        if hasKeep {
            v.cmdtext = keep
        } else {
            v.cmdtext = cmd
        }
        return failed()
    }
    if hasKeep {
        v.cmdtext = keep
    }
    return r, true
}

// runPfkey runs a PF key's command.
func runPfkey(v *View, s, cmd string) (string, bool) {
    if trim(s) == "?" {
        return recall(v, cmd)
    }
    // (the current line stays, unless moving it is the command's purpose:
    // keyline.go)
    return keyKeepLine(v, linendSplit(v, s), func() (string, bool) { return runLines(v, s) })
}

// defaultPfkeys is the initial PF and PA key settings (PF13-24
// repeat PF1-12, but PF17 is SCHANGE 18), and the page keys'.
func defaultPfkeys() map[string]*PfDef {
    t := map[string]*PfDef{}
    for i := 0; i <= 12; i += 12 {
        pf := func(n int) string { return "PF" + itoa(n+i) }
        t[pf(1)] = &PfDef{"BEFORE", "HELP MENU"}
        t[pf(2)] = &PfDef{"BEFORE", "SOS LINEADD"}
        t[pf(3)] = &PfDef{"BEFORE", "QUIT"}
        t[pf(4)] = &PfDef{"BEFORE", "TABKEY"}
        t[pf(5)] = &PfDef{"BEFORE", "SCHANGE " + itoa(6+i)}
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

// keysOf is the PF and PA keys and ENTER of view v's file: each file has
// its own (all its views share them), the defaults to begin with, then
// what the profile -- run for each file -- sets.
func keysOf(v *View) map[string]*PfDef {
    if v.fd.pfkeys == nil {
        v.fd.pfkeys = defaultPfkeys()
    }
    return v.fd.pfkeys
}

// localPf is what attention key aid does without an attention, in view
// v's file: TABKEY, NULLKEY or COPYKEY, else "".
func localPf(v *View, aid string) string {
    if v == nil {
        return ""
    }
    if d := keysOf(v)[aid]; d != nil {
        switch d.str {
        case "TABKEY", "NULLKEY", "COPYKEY":
            return d.str
        }
    }
    return ""
}

// applyChanges copies modified fields back into the file and the command
// line.
func applyChanges(v *View, changed []*Field) {
    changes := 0
    irows := map[int]InputRow{}
    power := map[int]string{}
    for _, f := range changed {
        text := scrValue(f)
        if v.caseUpper {
            text = upper(text)
        }
        switch f.id.kind {
        case fkCmd:
            // (blanks typed at the end are the command's: CINSERT foo...,
            // C/abc/xxx... -- as XEDIT, which gets blanks typed, not the
            // field's unused end)
            v.cmdtext = text
        case fkData:
            start := 0
            if f.id.has >= 3 {
                start = f.id.col
            }
            if mergeLine(v, f.id.l, text, start, f.tail) {
                changes++
            }
        case fkHex:
            if mergeHex(v, f) {
                changes++
            }
        case fkInput:
            irows[f.id.l] = InputRow{f.id.col, text}
        case fkPower:
            power[f.id.l] = text
        case fkPrefix:
            v.prefixIn = append(v.prefixIn, PrefixIn{f.id.l, prefixTyped(f), f.id.sub == "SHADOW", f.row})
        }
    }
    v.inputtyped = false
    if inputAdd(v, irows) {
        changes++
        v.inputtyped = true
    }
    if len(power) > 0 {
        mx := 0
        anyLen := 0
        for k, t := range power {
            if k > mx {
                mx = k
            }
            anyLen = len(t)
        }
        text := ""
        for k := 1; k <= mx; k++ {
            if t, ok := power[k]; ok {
                text += t
            } else {
                text += repl(" ", anyLen)
            }
        }
        w := 80
        if v.facols != 0 {
            w = v.facols
        }
        if v.trunc != 0 && v.trunc < w {
            w = v.trunc
        }
        if powerAdd(v, text, w) {
            changes++
            v.inputtyped = true
        }
    }
    if changes > 0 {
        v.fd.alt++
    }
}

// InputRow is a row typed in input mode.
type InputRow struct {
    col  int
    text string
}

// mergeLine replaces the part of line lno shown in a field -- starting at
// column start, or (0) the start of the display -- with text, and the rest
// of the line with tail if it is given.  Succeed if the line changed.
func mergeLine(v *View, lno int, text string, start int, tail *string) bool {
    old := v.lt(lno)
    if start == 0 {
        start = v.verifyL + v.hshift
    }
    // (LEFT past column 1: what is typed before column 1 is not the
    // line's, and the positions below are columns, not Icon's from-the-end
    // ones)
    if start < 1 {
        text = from(text, 2-start)
        start = 1
    }
    rest := ""
    if tail != nil {
        rest = *tail
    } else if r, ok := subOK(old, start+len(text), 0); ok {
        rest = r
    }
    nw := trim(left(old, start-1) + text + rest)
    // (a file indented with tabs, TABSIN ON: the blanks between the end of
    // the line as it was and what was typed past it are tabs as far as
    // they go, then blanks)
    if tabStyle(v) {
        nw = retabGap(v, nw, len(trim(old))+1)
    }
    // AUTOINDENT: a blank line given an indentation, in the file's style
    if v.autoindent && upto(cs(" \t\xFF").Not(), old, 1) == 0 {
        nw = indentRetab(v, lno, nw)
    }
    return replaceLine(v, lno, keepTrailing(v, old, nw))
}

// retabGap is line s with the run of blanks from column p (the end of the
// line before it was typed in) to what was typed after it made tabs and
// blanks (tabGap); s if there is no such run.
func retabGap(v *View, s string, p int) string {
    if p > len(s) || s[p-1] != ' ' {
        return s
    }
    q := p
    for q <= len(s) && s[q-1] == ' ' {
        q++
    }
    if q > len(s) {
        return s // (blanks at the end: nothing typed after them)
    }
    return s[:p-1] + tabGap(v, p, q) + s[q-1:]
}

// newlineShown: line l, just added at the cursor, is to be on the screen:
// where the screen showed no line, the file moved up a line, as Enter at
// the bottom of the file area does.
func newlineShown(v *View, l int) {
    if _, shown := v.shown[l]; v.shown != nil && !shown {
        v.cur, _ = stepLines(v, v.cur, 1)
    }
}

// mergeHex puts what was typed in a hexadecimal field f into its line.
func mergeHex(v *View, f *Field) bool {
    lno := f.id.l
    text := v.lt(lno)
    bad := false
    for i := 1; i <= f.len/2; i++ {
        p := subn(f.text, 2*i-1, 2)
        if p == subn(f.orig, 2*i-1, 2) || p == "  " {
            continue
        }
        n, ok := integer("16r" + p)
        if !ok || hasAny(csHex.Not(), p) {
            bad = true
            continue
        }
        c, ok := hexChar(v, n)
        if !ok {
            bad = true
            continue
        }
        text = left(text, imax(len(text), f.id.col+i-1))
        text = setAt(text, f.id.col+i-1, c)
    }
    if bad {
        msg(v, "Invalid hex-data on screen")
    }
    return replaceLine(v, lno, keepTrailing(v, v.lt(lno), trim(text)))
}

// keepTrailing is a line typed over with the trailing blanks old had
// put back, for TRAILING ON or REMOVE.
func keepTrailing(v *View, old, nw string) string {
    if v.fd.trailing != "ON" && v.fd.trailing != "REMOVE" {
        return nw
    }
    if len(nw) < len(trim(old)) {
        return nw + repl(" ", len(old)-len(trim(old)))
    }
    if len(old) < len(nw) {
        return left(nw, len(nw))
    }
    return left(nw, len(old))
}

// Commands

// command runs one command.  fromCmdline: it was typed.  nosyn: "" to look
// for synonyms, "1" not to, "COMMAND" (from COMMAND) not for macros
// either.
func command(v *View, cmd string, fromCmdline bool, nosyn string) (string, bool) {
    snap := roSnapshot()
    was := roRefused
    roRefused = false
    nmsgs := len(v.msgs)
    r, ok := commandRun(v, cmd, fromCmdline, nosyn)
    if roRefused {
        // (a change to a read-only file: nothing was changed; the counts
        // put back, what it said of its changes dropped, and it fails)
        roRestore(snap)
        if len(v.msgs) > nmsgs {
            v.msgs = v.msgs[:nmsgs]
        }
        return emsg(v, roMessage)
    }
    roRefused = was
    return r, ok
}

// commandRun is command, but for read-only files.
func commandRun(v *View, cmd string, fromCmdline bool, nosyn string) (string, bool) {
    // (trailing blanks kept: they are text for CINSERT, CHANGE ...)
    tgtFor(v)
    sc := scan(cmd)
    sc.Blanks()
    {
        p := sc.Pos
        if sc.Match("?") && sc.AtEnd() {
            return recall(v, "")
        }
        sc.Pos = p
        // !command: SHELL -TERMINAL command (its output as it comes)
        if sc.Match("!") {
            sc.Blanks()
            return cmdShellTerminal(v, sc.TabEnd())
        }
        sc.Pos = p
        if sc.Match("=") && sc.AtEnd() {
            if len(v.fd.history) == 0 {
                msg(v, "No previous command")
                return succeed()
            }
            return runLines(v, v.fd.history[0])
        }
        sc.Pos = p
    }
    if tgtStarts(sc.Rest()) {
        // (a regular expression is searched for only with LOCATE)
        if tgtHasRegex(sc.Rest()) {
            return emsgUTF8(v, "A regular expression needs LOCATE: LOCATE "+toUTF8(v, trimBoth(sc.Rest())))
        }
        if fromCmdline {
            v.lastlorc = cmd
        }
        return cmdLocate(v, sc.TabEnd())
    }
    verb, _ := sc.Many(csLetters)
    sc.Match(" ")
    rest := sc.TabEnd()
    // a macro's name is the first word, which may hold more than letters
    sc = scan(cmd)
    sc.Blanks()
    mname := sc.UptoOrEnd(csBlank)
    sc.Blanks()
    margs := sc.TabEnd()
    if nosyn == "" && !v.synonymOff {
        // (the whole word first: a synonym's name may hold digits or non-ASCII)
        if c := synonymLookupView(v, mname); c != nil && mname != verb {
            return runSynonym(v, c, margs)
        }
        if c := synonymLookupView(v, verb); c != nil {
            return runSynonym(v, c, rest)
        }
    }
    // SET MACRO ON: a macro is looked for before the built-in commands
    // (not for a profile's commands: there only MACRO runs one)
    if nosyn != "COMMAND" && !noImpMacro {
        if m, ok := v.misc["MACRO"]; ok && upper(m) == "ON" {
            if mfile, ok := macroFile(toUTF8(v, mname)); ok {
                return runMacro(v, mfile, toUTF8(v, mname), toUTF8(v, margs))
            }
        }
    }
    if c := cmdLookup(verb); c != nil {
        if fromCmdline {
            switch c.name {
            case "LOCATE", "CLOCATE", "CHANGE", "FIND", "FINDUP", "NFIND", "NFINDUP":
                v.lastlorc = cmd
            }
        }
        return c.fn(v, rest)
    }
    if c := setLookup(verb); c != nil {
        setCurrentOption = c.name
        return c.fn(v, rest)
    }
    if nosyn != "COMMAND" && !noImpMacro {
        if mfile, ok := macroFile(toUTF8(v, mname)); ok {
            return runMacro(v, mfile, toUTF8(v, mname), toUTF8(v, margs))
        }
    }
    msg(v, "Unknown command: "+cmd)
    return failed()
}

// cmdLookup finds word (any case) in the command table.
func cmdLookup(word string) *cmdEntry {
    w := upper(word)
    for i := range commands {
        c := &commands[i]
        if len(w) >= c.min && len(w) <= len(c.name) && c.name[:len(w)] == w {
            return c
        }
    }
    return nil
}

// linendSplit is the commands on a line typed: split at the LINEND
// character, if LINEND is ON.
func linendSplit(v *View, s string) []string {
    return splitCommands(s, v.linend)
}

// splitCommands is the commands in s separated by sep ("": s alone).
func splitCommands(s, sep string) []string {
    if sep == "" || !strings.Contains(s, sep) {
        return []string{s}
    }
    var r []string
    sc := scan(s)
    for !sc.AtEnd() {
        p := trimBoth(sc.FindOrEnd(sep))
        if p != "" {
            r = append(r, p)
        }
        sc.Match(sep)
    }
    return r
}

// runLines runs each command on a line, stopping at the first that
// fails.
func runLines(v *View, s string) (string, bool) {
    return runCommands(v, linendSplit(v, s))
}

// runCommands runs commands l in turn, stopping at the first that fails.
// endsEditing: does command result r end the editing -- QUIT (this file)
// or CANCEL (every file) -- so that no more commands are run?
func endsEditing(r string) bool {
    return r == "QUIT" || r == "CANCEL"
}

func runCommands(v *View, l []string) (string, bool) {
    return runCommandsFrom(v, l, false)
}

func runCommandsFrom(v *View, l []string, fromCmdline bool) (string, bool) {
    r := ""
    for _, c := range l {
        var ok bool
        r, ok = command(v, c, fromCmdline, "")
        if !ok {
            return failed()
        }
        if endsEditing(r) {
            return r, true
        }
    }
    return r, true
}

// cmdCommand: COMMAND subcommand -- run it as a built-in command, not a
// synonym.
func cmdCommand(v *View, s string) (string, bool) {
    return command(v, s, false, "COMMAND")
}

// remember records a command entered on the command line.
func remember(v *View, cmd string) {
    h := v.fd.history
    if len(h) == 0 || h[0] != cmd {
        v.fd.history = append([]string{cmd}, h...)
    }
    for len(v.fd.history) > HISTORY_MAX {
        v.fd.history = v.fd.history[:len(v.fd.history)-1]
    }
    v.recall = 0
}

// recall puts a command back on the command line (?).
func recall(v *View, cmdtext string) (string, bool) {
    h := v.fd.history
    if len(h) == 0 {
        msg(v, "No previous command")
        v.cmdtext = cmdtext
        return succeed()
    }
    i := 1
    if v.recall != 0 && v.recall <= len(h) && trim(cmdtext) == trim(h[v.recall-1]) {
        i = (v.recall % len(h)) + 1
    }
    v.recall = i
    v.cmdtext = h[i-1]
    return succeed()
}

// number is a number typed in a command, as integer() makes it, but no
// bigger than MAX_NUMBER either way.
func number(s string) (int, bool) {
    n, ok := integer(s)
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

// tooMany is the message for a command that would make n lines.
func tooMany(v *View, n int) (string, bool) {
    return emsg(v, "Too many lines: "+itoa(n)+" (at most "+itoa(MAX_ADD)+" at once)")
}

// countArg is the number of lines (or screens) argument: default 1, *
// for all.
func countArg(v *View, s string) (int, bool) {
    s = trimBoth(s)
    if s == "" {
        return 1, true
    }
    if s == "*" {
        return v.nl() + 2, true
    }
    if n, ok := number(s); ok && n >= 0 {
        return n, true
    }
    badOperand(v, s)
    return 0, false
}

// moveBy moves n lines (signed), counting only lines in scope.
func moveBy(v *View, n int) (string, bool) {
    l, rc := stepLines(v, v.cur, n)
    v.cur = l
    if rc == 1 {
        if l == tofl(v) {
            msg(v, "TOF reached")
        } else {
            msg(v, "EOF reached")
        }
    }
    return succeed()
}

// ensureCurrent keeps the current line displayed with SCOPE DISPLAY.
func ensureCurrent(v *View) {
    if !v.scopeAll && !inDisplay(v, v.cur) {
        v.cur = nextInDisplay(v, v.cur, 1)
    }
}

func nextInDisplay(v *View, l, dir int) int {
    last := eofl(v)
    for {
        l += dir
        if l <= tofl(v) {
            return tofl(v)
        }
        if l >= last || inDisplay(v, l) {
            return imin(l, last)
        }
    }
}

// cmdLocate: [Locate] target [subcommand].
func cmdLocate(v *View, s string) (string, bool) {
    if trim(s) == "" {
        return emsg(v, "Missing target")
    }
    sc := scan(s)
    t, ok := tgtScan(sc)
    if !ok {
        return emsg(v, tgtError)
    }
    rest := sc.TabEnd()
    r := findTarget(v, t)
    switch r.rc {
    case 2:
        if t.kind == tkString && !v.stay && !v.wrap {
            if t.dir > 0 {
                v.cur = eofl(v)
            } else {
                v.cur = tofl(v)
            }
        }
        return emsg(v, "Target not found")
    case 1:
        v.cur = r.line
        if r.line == tofl(v) {
            return emsg(v, "TOF reached")
        }
        return emsg(v, "EOF reached")
    }
    v.cur = r.line
    a, b := targetColumns(v, t, r.line)
    v.lasttarget = []int{r.line, a, r.line, b}
    if trim(rest) != "" {
        return command(v, rest, false, "")
    }
    return succeed()
}

// targetColumn is the column where a found target begins.
// targetColumns is the columns of the first and last character target
// t found in line l (QUERY TARGET): those of the last string term found
// (for a target with &); else, for a line number or name, the
// column pointer twice.
func targetColumns(v *View, t *Target, l int) (int, int) {
    a, b := v.colptr, v.colptr
    if t.kind == tkString && l >= 1 && l <= v.nl() {
        for _, term := range t.terms {
            if !term.negate {
                if r, ok := strFind(v, v.lt(l), term.Needle, 1); ok {
                    a, b = r.col, r.col+imax(r.n, 1)-1
                }
            }
        }
    }
    return a, b
}

// cmdCount: COUNT /string/ [target].
func cmdCount(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    delim, ok := sc.Move(1)
    if !ok {
        return emsg(v, "Missing string")
    }
    str := sc.UptoOrEnd(cs(delim))
    sc.Match(delim)
    if str, ok = hexOperand(str); !ok {
        return emsg(v, "Invalid hexadecimal string")
    }
    t, ok := tgtOptional(v, sc)
    if !ok {
        return failed()
    }
    if str == "" {
        return emsg(v, "Missing string")
    }
    rg, ok := rangeOf(v, t)
    if !ok {
        return failed()
    }
    n, nlines := 0, 0
    term := strTerm(str)
    for _, l := range scopeLines(v, rg) {
        col := 1
        m := 0
        for {
            r, ok := strFind(v, v.lt(l), term, col)
            if !ok {
                break
            }
            if r.n > 0 {
                col = r.col + r.n
            } else {
                col = r.col + 1
            }
            m++
        }
        if m > 0 {
            n += m
            nlines++
        }
    }
    if !v.stay {
        v.cur = rg.stayline
    }
    msg(v, itoa(n)+" occurrence(s) on "+itoa(nlines)+" line(s)")
    return succeed()
}

func cmdNext(v *View, s string) (string, bool) {
    n, ok := countArg(v, s)
    if !ok {
        return failed()
    }
    return moveBy(v, n)
}

func cmdUp(v *View, s string) (string, bool) {
    n, ok := countArg(v, s)
    if !ok {
        return failed()
    }
    return moveBy(v, -n)
}

func cmdTop(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, trimBoth(s))
    }
    v.cur = tofl(v)
    return succeed()
}

func cmdBottom(v *View, s string) (string, bool) {
    if trimBoth(s) != "" {
        return badOperand(v, trimBoth(s))
    }
    v.cur = nextInScope(v, eofl(v), -1)
    return succeed()
}

// pageSize is the lines moved by one FORWARD/BACKWARD.
func pageSize(v *View) int {
    if v.farows != 0 {
        if v.farows > 1 {
            return v.farows
        }
        return 1
    }
    reserved := v.msgline
    if v.msgoverlay || v.msgoff {
        reserved = 0
    }
    if n := scr.rows - 3 - reserved; n > 1 {
        return n
    }
    return 1
}

// cmdForward: FOrward [n|*].
func cmdForward(v *View, s string) (string, bool) {
    n, ok := countArg(v, s)
    if !ok {
        return failed()
    }
    if n == 0 || v.cur == eofl(v) {
        v.cur = nextInScope(v, tofl(v), 1)
        return succeed()
    }
    v.cur, _ = stepLines(v, v.cur, n*pageSize(v))
    return succeed()
}

// cmdBackward: BAckward [n|*].
func cmdBackward(v *View, s string) (string, bool) {
    n, ok := countArg(v, s)
    if !ok {
        return failed()
    }
    if n == 0 || v.cur == tofl(v) {
        v.cur = nextInScope(v, eofl(v), -1)
        return succeed()
    }
    v.cur, _ = stepLines(v, v.cur, -n*pageSize(v))
    return succeed()
}

func cmdLeft(v *View, s string) (string, bool) {
    n, ok := countArg(v, s)
    if !ok {
        return failed()
    }
    if n == 0 {
        v.hshift = 0
    } else {
        v.hshift -= n // (past column 1 too: the scale dots those)
    }
    return succeed()
}

func cmdRight(v *View, s string) (string, bool) {
    n, ok := countArg(v, s)
    if !ok {
        return failed()
    }
    if n == 0 {
        v.hshift = 0
    } else {
        v.hshift += n
    }
    return succeed()
}

// cmdRgtleft: RGTLEFT [n].
func cmdRgtleft(v *View, s string) (string, bool) {
    // (the operand checked first, whichever way it goes)
    var n int
    if trimBoth(s) != "" {
        var ok bool
        n, ok = countArg(v, s)
        if !ok {
            return failed()
        }
    }
    if v.hshift > 0 {
        v.hshift = 0
        return succeed()
    }
    if trimBoth(s) == "" {
        w := 80
        if v.verifyR != 0 {
            w = v.verifyR - v.verifyL + 1
        } else if v.facols != 0 {
            w = v.facols
        }
        n = imax(1, w*3/4)
        longest := 0
        for _, l := range v.fd.lines {
            if len(l.text) > longest {
                longest = len(l.text)
            }
        }
        if longest-w < n {
            n = imax(1, longest-w)
        }
    }
    v.hshift = n
    return succeed()
}

// exitRC is the editor's exit status: the return code given to the QUIT
// (or QQUIT) that quit the last file; 0 if it was quit without one, or
// filed.
var exitRC int

// quitRC is QUIT's operand: its return code (0 if none); ok false if it
// is not a number.
func quitRC(s string) (int, bool) {
    a := trimBoth(s)
    if a == "" {
        return 0, true
    }
    d := strings.TrimPrefix(a, "-")
    if d == "" || upto(csDigits.Not(), d, 1) != 0 {
        return 0, false
    }
    n, ok := number(d)
    if !ok {
        return 0, false
    }
    if strings.HasPrefix(a, "-") {
        n = -n
    }
    return n, true
}

// cmdQuit: QUIT [n] -- n the editor's exit status if this file is the
// last.
func cmdQuit(v *View, s string) (string, bool) {
    rc, ok := quitRC(s)
    if !ok {
        return badOperand(v, trimBoth(s))
    }
    // (a file only in memory too: what was typed in it would be lost)
    if v.fd.alt > 0 {
        msg(v, "File has been changed; type QQUIT to quit anyway")
        return succeed()
    }
    exitRC = rc
    return "QUIT", true
}

// cmdQquit: QQUIT [n] -- QUIT, changed or not.
func cmdQquit(v *View, s string) (string, bool) {
    rc, ok := quitRC(s)
    if !ok {
        return badOperand(v, trimBoth(s))
    }
    exitRC = rc
    return "QUIT", true
}

// cmdSave: SAVE [fileid] / FILE [fileid].
func cmdSave(v *View, s string, force bool) (string, bool) {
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
    s = f
    if s != "" && (v.fd.memory || canonical(s) != canonical(v.fname)) && fileExists(s) && !force {
        return emsgUTF8(v, "'"+s+"' already exists; use FFILE or SSAVE")
    }
    if force {
        v.fd.forcesave = true
    }
    if s == "" && v.fd.memory {
        return emsg(v, "This file is only in memory: give a file to save it to (SAVE fileid)")
    }
    // (a file in memory becomes the one it is saved to: not one being
    // edited already)
    if v.fd.memory {
        if w := ringFind(s); w != nil && w.fd != v.fd {
            return emsgUTF8(v, "File "+s+" is already being edited")
        }
    }
    return saveFile(v, s)
}

func cmdSaveCmd(v *View, s string) (string, bool) { return cmdSave(v, s, false) }

func cmdFile(v *View, s string) (string, bool) {
    if _, ok := cmdSave(v, s, false); ok {
        exitRC = 0
        return "QUIT", true
    }
    return failed()
}

func cmdFfile(v *View, s string) (string, bool) {
    if _, ok := cmdSave(v, s, true); ok {
        exitRC = 0
        return "QUIT", true
    }
    return failed()
}

func cmdSsave(v *View, s string) (string, bool) { return cmdSave(v, s, true) }

// Colors

type areaEntry struct {
    name string
    min  int
}

// colorAreas: the screen areas SET COLOR knows, with their minimum
// abbreviations.
var colorAreas = []areaEntry{{"ARROW", 1}, {"BLOCK", 2}, {"CMDLINE", 2},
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

// colorsOf is view v's colors of the screen's areas (SET COLOR is a
// view's); the initial ones for no view.
func colorsOf(v *View) map[string]*Color {
    if v == nil {
        return baseColors
    }
    if v.colors == nil {
        v.colors = copyColors(baseColors)
    }
    return v.colors
}

// copyColors is a copy of color table t.
func copyColors(t map[string]*Color) map[string]*Color {
    c := map[string]*Color{}
    for k, x := range t {
        c[k] = x.copy()
    }
    return c
}

// areaAttr is the SGR parameters for screen area for a protected or
// unprotected field, in view v's colors.
func areaAttr(v *View, area string, prot bool) string {
    c := colorsOf(v)[area]
    if c == nil {
        c = color("DEFAULT", "NONE", false)
    }
    return colorAttr(c, prot)
}

// colorAttr is the SGR attributes (the part after ESC [) for color c, in a
// protected field (prot) or one that can be typed in.
func colorAttr(c *Color, prot bool) string {
    name := c.name
    if name == "DEFAULT" {
        if prot {
            if c.high {
                name = "WHITE"
            } else {
                name = "BLUE"
            }
        } else {
            if c.high {
                name = "RED"
            } else {
                name = "GREEN"
            }
        }
    }
    s := ""
    if c.high {
        s = "1;"
    }
    fg, _ := colorSgr(name, 30)
    s += fg
    if c.bg != "" {
        if bg, ok := colorSgr(c.bg, 40); ok {
            s += ";" + bg
        }
    }
    switch c.ext {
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
        return itoa(base + n), true
    }
    switch name {
    case "GREY", "GRAY":
        return itoa(base + 60), true
    case "ORANGE":
        return itoa(base+8) + ";5;208", true
    case "PURPLE":
        return itoa(base+8) + ";5;93", true
    }
    if n, ok := number(name); ok {
        return itoa(base+8) + ";5;" + itoa(n), true
    }
    if strings.HasPrefix(name, "RGB:") && len(name) >= 10 {
        r, ok1 := number("16r" + name[4:6])
        g, ok2 := number("16r" + name[6:8])
        b, ok3 := number("16r" + name[8:10])
        if ok1 && ok2 && ok3 {
            return itoa(base+8) + ";2;" + itoa(r) + ";" + itoa(g) + ";" + itoa(b), true
        }
    }
    return "", false
}

// tooFar: column (or amount) n is past MAX_COLUMN -- a line padded out
// to it would be enormous -- said so.
func tooFar(v *View, n int) bool {
    if n > MAX_COLUMN {
        emsg(v, "Too far: column "+itoa(n)+" (at most "+itoa(MAX_COLUMN)+")")
        return true
    }
    return false
}
