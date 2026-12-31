// Attention keys: what a key, the mouse or Enter does -- the fields
// typed in applied to the file, then the key's command or the command
// line run -- and the changes other screens' views show.

package commands

import (
    "strconv"
    "strings"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

// AID processing

// HandleAid processes one attention.  Returns "QUIT" when the editor
// should end.
//
// The order is: apply changes typed in the file area, then
// prefix commands, then the PF key's command (if any), then the command
// line.
func HandleAid(v *editor.View, a *editor.Aid) (string, bool) {
    // (news from a language server keeps the messages of the attention
    // before it, unless they are the current line's diagnostics)
    if a.Key != "LSP" || editor.LspDiagMsgs == v {
        // (with no messages, the last one shown is still the last)
        if len(v.Msgs) > 0 {
            v.Lastmsg = v.Msgs[len(v.Msgs)-1]
            v.LastmsgSet = true
        }
        v.Msgs = nil
        editor.LspDiagMsgs = nil
    }
    aidPlace(v, a)
    // (an attention key -- Enter, a function key, a PA key, Clear or a key
    // SET KEY gives commands -- pressed on the command line puts insert
    // mode back to overtype)
    if a.Fld != nil && a.Fld.Id.Kind == editor.FkCmd && aidIsKey(a.Key) {
        editor.Scr.Insert = false
    }
    switch a.Key {
    case "CLEAR":
        v.Cmdtext = ""
        return editor.Succeed()
    case "PA1", "PA2", "PA3":
        if editor.KeysOf(v)[a.Key] == nil {
            editor.Msg(v, editor.FName(a.Key)+" is undefined")
            return editor.Succeed()
        }
    }

    // power typing: any key is Enter
    if v.Inputmode == "POWER" && !aidPropsOf(a.Key).notPower {
        a.Key = "ENTER"
    }
    ApplyChanges(v, a.Changed)

    PrefixInput(v, v.PrefixIn, !aidPropsOf(a.Key).noPrefix)

    if r, ok, done := aidKey(v, a); done {
        return r, ok
    }

    // Input mode: Enter has added what was typed, or with nothing typed
    // ends it
    if v.Inputmode != "" && a.Key == "ENTER" {
        v.Cmdtext = ""
        if !v.Inputtyped {
            editor.InputEnd(v)
        }
        return editor.Succeed()
    }
    // SET MASK Define or Modify: Enter takes the command line as the mask
    if v.Maskdef {
        v.Maskdef = false
        if a.Key == "ENTER" {
            v.Mask = v.Cmdtext
            v.Cmdtext = ""
            return editor.Succeed()
        }
    }

    cmd := v.Cmdtext
    v.Cmdtext = ""
    // (SET ENTER IGNORE alone: Enter is Enter on the command line and in
    // the prefix area -- in the file area it does nothing, screen.go)
    if d := editor.KeysOf(v)["ENTER"]; a.Key == "ENTER" && (d == nil || d.Str == "") {
        v.Sch = nil
        return editor.RunCmdline(v, cmd)
    }

    // During a selective change its change key makes the change
    if v.Sch != nil && a.Key == v.Sch.Chgkey {
        return SchangeChange(v)
    }
    pfcmd := editor.KeysOf(v)[a.Key]
    if pfcmd == nil {
        editor.Msg(v, editor.FName(a.Key)+" is undefined")
        v.Cmdtext = cmd
        return editor.Succeed()
    }
    return pfRun(v, pfcmd, cmd)
}

// aidPlace notes where attention a was made: its field, its screen row
// and column, and the file line and column (or prefix area) it is on.
func aidPlace(v *editor.View, a *editor.Aid) {
    v.Cursor = nil
    v.Aidfld = a.Fld
    v.Aidscr = []int{a.Row, a.Col}
    v.PrefixIn = nil
    v.Aidpos = nil
    if a.Fld != nil {
        switch a.Fld.Id.Kind {
        case editor.FkData:
            c := a.Fld.Id.Col
            if a.Fld.Id.Has < 3 {
                c = v.VerifyL + v.Hshift
            }
            // (in the blank columns before column 1, LEFT past it: column
            // 1 -- 0 is the prefix area's)
            v.Aidpos = []int{a.Fld.Id.L, utils.Imax(1, c+a.Off-1)}
        case editor.FkHex:
            v.Aidpos = []int{a.Fld.Id.L, a.Fld.Id.Col + (a.Off-1)/2}
        case editor.FkPrefix:
            v.Aidpos = []int{a.Fld.Id.L, 0}
        }
    }
    if a.Fld != nil && a.Fld.Id.Kind != editor.FkCmd {
        v.Filepos = editor.FieldCursor(a.Fld.Id, a.Off)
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
func aidKey(v *editor.View, a *editor.Aid) (string, bool, bool) {
    switch a.Key {
    case "ENTERIGNORE":
        // (SET ENTER IGNORE, Enter in the file area: an attention -- what
        // was typed is taken, prefix commands run -- but the cursor stays
        // where it is and the command line is not run)
        if a.Fld != nil {
            v.Cursor = editor.FieldCursor(a.Fld.Id, a.Off)
        } else {
            v.Cursor = editor.AbsCursor(a.Row, a.Col)
        }
        return aidDone(editor.Succeed())
    case "RESIZE", "LSP":
        if a.Fld != nil {
            v.Cursor = editor.FieldCursor(a.Fld.Id, a.Off)
        } else {
            v.Cursor = nil
        }
        return aidDone(editor.Succeed())
    case "UNDO":
        v.Bykey = true
        r, _ := editor.RunLines(v, "UNDO")
        v.Bykey = false
        if v.Cursor == nil {
            v.Cursor = editor.AbsCursor(a.Row, a.Col)
        }
        return r, true, true
    case "ENDLINE":
        // (not on Top or End of File: no line there to find the end of)
        if a.Fld != nil && a.Fld.Id.Kind == editor.FkData && a.Fld.Id.L >= 1 && a.Fld.Id.L <= v.Nl() {
            c := len(utils.Trim(v.Lt(a.Fld.Id.L))) + 1
            v.Hshift = utils.Imax(0, c-(v.VerifyL+a.Fld.Len-1))
            v.Cursor = editor.DataCursor(v, a.Fld.Id.L, c)
        } else {
            v.Cursor = editor.AbsCursor(a.Row, a.Col)
        }
        return aidDone(editor.Succeed())
    // Home in the file text scrolled sideways: its first column
    case "HOMELINE":
        if a.Fld != nil && a.Fld.Id.Kind == editor.FkData {
            v.Hshift = 0
            v.Cursor = editor.DataCursor(v, a.Fld.Id.L, v.VerifyL)
        } else {
            v.Cursor = editor.AbsCursor(a.Row, a.Col)
        }
        return aidDone(editor.Succeed())
    case "TABEXPAND":
        v.Cursor = AfterTab(v, a)
        return aidDone(editor.Succeed())
    // Del at or past the end of a line's text: the next line joined at the
    // cursor; Backspace in its first column: the line joined to the one
    // above, at its end
    case "JOINNEXT", "JOINPREV":
        return aidJoin(v, a)
    // Enter in the text with insert mode on: a new line at the cursor
    case "NEWLINE":
        return aidNewline(v)
    // the tab key with insert mode on: the text from the cursor pushed to
    // the next TABS column (edit.go)
    case "TABPUSH":
        return aidTabPush(v, a)
    // Tab after a command that takes a file name: complete it (complete.go)
    case "COMPLETE":
        v.Cursor = editor.AbsCursor(a.Row, a.Col)
        if a.Fld != nil && a.Fld.Scroll {
            Complete(v, a.Fld.Val, a.Off)
        }
        return aidDone(editor.Succeed())
    case "WHEELUP", "WHEELDOWN":
        return aidWheel(v, a)
    case "MARKDRAG":
        markDrag(v, editor.Scr.Marked[0], editor.Scr.Marked[1], editor.Scr.Marked[2], editor.Scr.Marked[3], editor.Scr.Marked[4] != 0)
        v.Cursor = editor.AbsCursor(a.Row, a.Col)
        return aidDone(editor.Succeed())
    case "PASTE":
        v.Bykey = true
        PasteText(v, editor.Scr.Paste)
        v.Bykey = false
        if v.Cursor == nil {
            v.Cursor = editor.AbsCursor(a.Row, a.Col)
        }
        return aidDone(editor.Succeed())
    case "DROP":
        screen.OpenDroppedFiles(v, editor.Scr.Drop)
        editor.Scr.Drop = nil
        if v.Cursor == nil {
            v.Cursor = editor.AbsCursor(a.Row, a.Col)
        }
        return aidDone(editor.Succeed())
    case "RESETALL":
        // (Esc in the file area: pending prefix commands and the block
        // forgotten)
        CmdReset(v, "ALL")
        v.Cursor = editor.AbsCursor(a.Row, a.Col)
        return aidDone(editor.Succeed())
    case "SCROLLUP", "SCROLLDOWN", "SCROLLLEFT", "SCROLLRIGHT":
        return aidScroll(v, a)
    default:
        return aidChordOrKey(v, a)
    }
}

// aidJoin: Del at or past the end of a line's text, the next line joined
// at the cursor (JOINNEXT); Backspace in its first column, the line
// joined to the one above, at its end (JOINPREV).
func aidJoin(v *editor.View, a *editor.Aid) (string, bool, bool) {
    v.Cursor = editor.AbsCursor(a.Row, a.Col)
    p := v.Aidpos
    if p == nil || !(editor.Firstl(v) <= p[0] && p[0] <= editor.Lastl(v)) {
        return aidDone(editor.Succeed())
    }
    l, c := p[0], utils.Imax(1, p[1])
    if a.Key == "JOINPREV" {
        l--
        if l < editor.Firstl(v) || !editor.InScope(v, l) {
            return aidDone(editor.Succeed())
        }
        c = len(utils.Trim(v.Lt(l))) + 1
    } else if l+1 > editor.Lastl(v) || !editor.InScope(v, l+1) {
        return aidDone(editor.Succeed())
    }
    if editor.JoinAt(v, l, c) {
        v.Cursor = editor.DataCursor(v, l, c)
        // (the line above off the top of the screen: up a line)
        if _, shown := v.Shown[l]; v.Shown != nil && !shown {
            v.Cur, _ = editor.StepLines(v, v.Cur, -1)
        }
    }
    return aidDone(editor.Succeed())
}

// aidNewline: Enter in the text with insert mode on -- a new line at the
// cursor.
func aidNewline(v *editor.View) (string, bool, bool) {
    p := v.Aidpos
    if p == nil {
        return aidDone(editor.Succeed())
    }
    l, c := p[0], utils.Imax(1, p[1])
    switch {
    case l < editor.Firstl(v) || l > editor.Lastl(v):
        // (on Top or End of File: a new first or last line)
        at := editor.Tofl(v)
        if l > editor.Lastl(v) {
            at = editor.Lastl(v)
        }
        if editor.InsertLines(v, at, []string{""}, nil) {
            v.Fd.Alt++
            v.Cursor = editor.DataCursor(v, at+1, 1)
            newlineShown(v, at+1)
        }
    default:
        if col, ok := editor.NewlineAt(v, l, c); ok {
            v.Cursor = editor.DataCursor(v, l+1, col)
            newlineShown(v, l+1)
        }
    }
    return aidDone(editor.Succeed())
}

// aidTabPush: the tab key with insert mode on -- the text from the
// cursor pushed to the next TABS column (edit.go).
func aidTabPush(v *editor.View, a *editor.Aid) (string, bool, bool) {
    if p := v.Aidpos; p != nil && p[1] > 0 {
        if t := editor.TabTarget(v, p[0], p[1], 1); t > 0 {
            if editor.Scr.Insert {
                editor.TabPush(v, p[0], p[1], t)
            }
            v.Cursor = editor.DataCursor(v, p[0], t)
            return aidDone(editor.Succeed())
        }
    }
    v.Cursor = editor.AbsCursor(a.Row, a.Col) // (no stop after it: where it was)
    return aidDone(editor.Succeed())
}

// aidWheel: the mouse wheel, three lines up or down.
func aidWheel(v *editor.View, a *editor.Aid) (string, bool, bool) {
    n := 3
    if a.Key == "WHEELUP" {
        n = -3
    }
    v.Cur, _ = editor.StepLines(v, v.Cur, n)
    // (the cursor stays on its line as the lines move, until that
    // line goes off the screen: then on the top or bottom row)
    if a.Fld != nil && (a.Fld.Id.Kind == editor.FkData || a.Fld.Id.Kind == editor.FkPrefix) {
        c := editor.FieldCursor(a.Fld.Id, a.Off)
        c.Near, c.Col = true, a.Col
        v.Cursor = c
    } else {
        v.Cursor = editor.AbsCursor(a.Row, a.Col)
    }
    return aidDone(editor.Succeed())
}

// aidScroll: SCROLLUP, SCROLLDOWN (not in input mode), SCROLLLEFT and
// SCROLLRIGHT -- a line or a column.
func aidScroll(v *editor.View, a *editor.Aid) (string, bool, bool) {
    if v.Inputmode != "" && (a.Key == "SCROLLUP" || a.Key == "SCROLLDOWN") {
        return aidDone(editor.Succeed())
    }
    switch a.Key {
    case "SCROLLUP":
        v.Cur, _ = editor.StepLines(v, v.Cur, -1)
    case "SCROLLDOWN":
        v.Cur, _ = editor.StepLines(v, v.Cur, 1)
    case "SCROLLLEFT":
        v.Hshift = utils.Imax(0, v.Hshift-1)
    case "SCROLLRIGHT":
        if v.Textwrap && a.Fld != nil && a.Fld.Id.Kind == editor.FkData {
            v.Cursor = editor.FieldCursor(editor.FidLC(editor.FkData, a.Fld.Id.L, a.Fld.Id.Col+a.Fld.Len), 1)
            return aidDone(editor.Succeed())
        }
        v.Hshift++
    }
    v.Cursor = editor.AbsCursor(a.Row, a.Col)
    return aidDone(editor.Succeed())
}

// aidChordOrKey: the first keys of a chord (wait for the next:
// screen.go), a chord not given anything, or a key given a command (SET
// KEY ... COMMAND or KEYDEF); not done (false) if a.key is none of them.
func aidChordOrKey(v *editor.View, a *editor.Aid) (string, bool, bool) {
    // the first keys of a chord: wait for the next (screen.go)
    if strings.HasPrefix(a.Key, "CHORD:") {
        editor.Scr.Chord = a.Key[6:]
        v.Cursor = editor.AbsCursor(a.Row, a.Col)
        return aidDone(editor.Succeed())
    }
    if strings.HasPrefix(a.Key, "CHORDX:") {
        v.Cursor = editor.AbsCursor(a.Row, a.Col)
        if k := a.Key[7:]; k != "" {
            editor.Emsg(v, screen.KeyBare(k)+" is not given anything")
            return aidDone(editor.Failed())
        }
        return aidDone(editor.Succeed())
    }
    if strings.HasPrefix(a.Key, "KEY:") {
        v.Bykey = true
        var r string
        // (split at LINEND's character as it is now, or at SET
        // KEYDEF's own; with the command line as the mode says, ONLY
        // by default: the current line stays, unless moving it is
        // the command's purpose, keyline.go; ? alone, each press one
        // command further back, as F6)
        k := a.Key[4:]
        km := screen.KeymapOf(v)
        if c, ok := km.Cmd[k]; ok {
            cmd := v.Cmdtext
            v.Cmdtext = ""
            r, _ = keyRun(v, km.CmdMode(k), c, km.Sep[k], cmd)
        }
        v.Bykey = false
        if v.Cursor == nil {
            v.Cursor = editor.AbsCursor(a.Row, a.Col)
        }
        return r, true, true
    }
    return "", false, false
}

// pfRun runs PF (PA) key definition pfcmd as the key does when pressed,
// with cmd on the command line: BEFORE it (the default), AFTER it, ONLY
// the key's (the command line kept), or the key's only if the command
// line is empty (IGNORE) -- for a key pressed, and for SOS PFn.
func pfRun(v *editor.View, pfcmd *editor.PfDef, cmd string) (string, bool) {
    return keyRun(v, pfcmd.Mode, pfcmd.Str, "", cmd)
}

// keyRun runs a key's commands, text, with cmd on the command line, as
// mode says (pfRun) -- for a PF or PA key, and for a key SET KEY or
// KEYDEF gives commands (split at character sep, if not "").
func keyRun(v *editor.View, mode, text, sep, cmd string) (string, bool) {
    // SCHANGE takes a CHANGE command from the command line
    if sep == "" {
        sc := utils.Scan(text)
        sc.Blanks()
        w, _ := sc.Many(utils.CsLetters)
        if utils.Abbrev(w, "SCHANGE", 7) {
            return CmdSchange(v, sc.Rest(), cmd)
        }
    }
    v.Sch = nil
    run := func() (string, bool) { return runPfkey(v, text, cmd) }
    if sep != "" {
        run = func() (string, bool) {
            l := editor.SplitCommands(text, sep)
            return KeyKeepLine(v, l, func() (string, bool) { return editor.RunCommands(v, l) })
        }
    }
    switch mode {
    case "ONLY":
        v.Cmdtext = cmd
        return run()
    case "IGNORE":
        if utils.Trim(cmd) != "" {
            return editor.RunCmdline(v, cmd)
        }
        return run()
    case "AFTER":
        if r, ok := editor.RunCmdline(v, cmd); ok && editor.EndsEditing(r) {
            return r, ok
        }
        return run()
    default:
        if r, ok := run(); ok && editor.EndsEditing(r) {
            return r, ok
        }
        return editor.RunCmdline(v, cmd)
    }
}

// AfterTab is the cursor position just after the tab the cursor was on
// at attention a.
func AfterTab(v *editor.View, a *editor.Aid) *editor.Cursor {
    l := a.Fld.Id.L
    start := a.Fld.Id.Col
    if a.Fld.Id.Has < 3 {
        start = v.VerifyL + v.Hshift
    }
    c := start + a.Off - 1
    c++
    for v.Fd.Tabsin != 0 && utils.Ch(v.Lt(l), c) == editor.TAB_FILL_B {
        c++
    }
    if c < start+a.Fld.Len {
        return editor.FieldCursor(a.Fld.Id, c-start+1)
    }
    if v.Textwrap {
        return editor.FieldCursor(editor.FidLC(editor.FkData, l, start+a.Fld.Len), c-start-a.Fld.Len+1)
    }
    v.Hshift += c - start - a.Fld.Len + 1
    return editor.FieldCursor(editor.FidL(editor.FkData, l), a.Fld.Len)
}

// runPfkey runs a PF key's command.
func runPfkey(v *editor.View, s, cmd string) (string, bool) {
    if utils.Trim(s) == "?" {
        return editor.Recall(v, cmd)
    }
    // (the current line stays, unless moving it is the command's purpose:
    // keyline.go)
    return KeyKeepLine(v, editor.LinendSplit(v, s), func() (string, bool) { return editor.RunLines(v, s) })
}

// ApplyChanges copies modified fields back into the file and the command
// line.
func ApplyChanges(v *editor.View, changed []*editor.Field) {
    changes := 0
    irows := map[int]editor.InputRow{}
    power := map[int]string{}
    for _, f := range changed {
        text := screen.Value(f)
        if v.CaseUpper {
            text = utils.Upper(text)
        }
        switch f.Id.Kind {
        case editor.FkCmd:
            // (blanks typed at the end are the command's: CINSERT foo...,
            // C/abc/xxx... -- as XEDIT, which gets blanks typed, not the
            // field's unused end)
            v.Cmdtext = text
        case editor.FkData:
            start := 0
            if f.Id.Has >= 3 {
                start = f.Id.Col
            }
            if MergeLine(v, f.Id.L, text, start, f.Tail) {
                changes++
            }
        case editor.FkHex:
            if mergeHex(v, f) {
                changes++
            }
        case editor.FkInput:
            irows[f.Id.L] = editor.InputRow{Col: f.Id.Col, Text: text}
        case editor.FkPower:
            power[f.Id.L] = text
        case editor.FkPrefix:
            v.PrefixIn = append(v.PrefixIn, editor.PrefixIn{L: f.Id.L, Text: PrefixTyped(f), Shadow: f.Id.Sub == "SHADOW", Row: f.Row})
        }
    }
    v.Inputtyped = false
    if editor.InputAdd(v, irows) {
        changes++
        v.Inputtyped = true
    }
    if len(power) > 0 {
        mx := 0
        anyLen := 0
        for k, t := range power {
            if k > mx {
                mx = k
            }
            anyLen = utils.Imax(anyLen, len(t)) // (the same each time: not map order)
        }
        text := ""
        for k := 1; k <= mx; k++ {
            if t, ok := power[k]; ok {
                text += t
            } else {
                text += utils.Repl(" ", anyLen)
            }
        }
        w := 80
        if v.Facols != 0 {
            w = v.Facols
        }
        if v.Trunc != 0 && v.Trunc < w {
            w = v.Trunc
        }
        if editor.PowerAdd(v, text, w) {
            changes++
            v.Inputtyped = true
        }
    }
    if changes > 0 {
        v.Fd.Alt++
    }
}

// MergeLine replaces the part of line lno shown in a field -- starting at
// column start, or (0) the start of the display -- with text, and the rest
// of the line with tail if it is given.  Succeed if the line changed.
func MergeLine(v *editor.View, lno int, text string, start int, tail *string) bool {
    old := v.Lt(lno)
    if start == 0 {
        start = v.VerifyL + v.Hshift
    }
    // (LEFT past column 1: what is typed before column 1 is not the
    // line's, and the positions below are columns, not Icon's from-the-end
    // ones)
    if start < 1 {
        text = utils.From(text, 2-start)
        start = 1
    }
    rest := ""
    if tail != nil {
        rest = *tail
    } else if r, ok := utils.SubOK(old, start+len(text), 0); ok {
        rest = r
    }
    nw := utils.Trim(utils.Left(old, start-1) + text + rest)
    // (a file indented with tabs, TABSIN ON: the blanks between the end of
    // the line as it was and what was typed past it are tabs as far as
    // they go, then blanks)
    if editor.TabStyle(v) {
        nw = retabGap(v, nw, len(utils.Trim(old))+1)
    }
    // AUTOINDENT: a blank line given an indentation, in the file's style
    if v.Autoindent && utils.Upto(utils.Cs(" \t\xFF").Not(), old, 1) == 0 {
        nw = syntax.IndentRetab(v, lno, nw)
    }
    return editor.ReplaceLine(v, lno, keepTrailing(v, old, nw))
}

// retabGap is line s with the run of blanks from column p (the end of the
// line before it was typed in) to what was typed after it made tabs and
// blanks (tabGap); s if there is no such run.
func retabGap(v *editor.View, s string, p int) string {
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
    return s[:p-1] + editor.TabGap(v, p, q) + s[q-1:]
}

// newlineShown: line l, just added at the cursor, is to be on the screen:
// where the screen showed no line, the file moved up a line, as Enter at
// the bottom of the file area does.
func newlineShown(v *editor.View, l int) {
    if _, shown := v.Shown[l]; v.Shown != nil && !shown {
        v.Cur, _ = editor.StepLines(v, v.Cur, 1)
    }
}

// mergeHex puts what was typed in a hexadecimal field f into its line.
func mergeHex(v *editor.View, f *editor.Field) bool {
    lno := f.Id.L
    text := v.Lt(lno)
    bad := false
    for i := 1; i <= f.Len/2; i++ {
        p := utils.Subn(f.Text, 2*i-1, 2)
        if p == utils.Subn(f.Orig, 2*i-1, 2) || p == "  " {
            continue
        }
        n, ok := utils.Integer("16r" + p)
        if !ok || utils.HasAny(utils.CsHex.Not(), p) {
            bad = true
            continue
        }
        c, ok := editor.HexChar(v, n)
        if !ok {
            bad = true
            continue
        }
        text = utils.Left(text, utils.Imax(len(text), f.Id.Col+i-1))
        text = utils.SetAt(text, f.Id.Col+i-1, c)
    }
    if bad {
        editor.Msg(v, "Invalid hex-data on screen")
    }
    return editor.ReplaceLine(v, lno, keepTrailing(v, v.Lt(lno), utils.Trim(text)))
}

// keepTrailing is a line typed over with the trailing blanks old had
// put back, for TRAILING ON or REMOVE.
func keepTrailing(v *editor.View, old, nw string) string {
    if v.Fd.Trailing != "ON" && v.Fd.Trailing != "REMOVE" {
        return nw
    }
    if len(nw) < len(utils.Trim(old)) {
        return nw + utils.Repl(" ", len(old)-len(utils.Trim(old)))
    }
    return utils.Left(nw, utils.Imax(len(nw), len(old))) // (old's length, or longer)
}

// CmdCommand: COMMAND subcommand -- run it as a built-in command, not a
// synonym.
func CmdCommand(v *editor.View, s string) (string, bool) {
    return editor.Command(v, s, false, "COMMAND")
}

// CmdLocate: [Locate] target [subcommand].
func CmdLocate(v *editor.View, s string) (string, bool) {
    if utils.Trim(s) == "" {
        return editor.Emsg(v, "Missing target")
    }
    sc := utils.Scan(s)
    t, ok := editor.TgtScan(sc)
    if !ok {
        return editor.Emsg(v, editor.TgtError)
    }
    rest := sc.TabEnd()
    r := editor.FindTarget(v, t)
    switch r.Rc {
    case 2:
        if t.Kind == editor.TkString && !v.Stay && !v.Wrap {
            if t.Dir > 0 {
                v.Cur = editor.Eofl(v)
            } else {
                v.Cur = editor.Tofl(v)
            }
        }
        return editor.Emsg(v, "Target not found")
    case 1:
        v.Cur = r.Line
        if r.Line == editor.Tofl(v) {
            return editor.Emsg(v, "TOF reached")
        }
        return editor.Emsg(v, "EOF reached")
    }
    v.Cur = r.Line
    a, b := editor.TargetColumns(v, t, r.Line)
    v.Lasttarget = []int{r.Line, a, r.Line, b}
    if utils.Trim(rest) != "" {
        return editor.Command(v, rest, false, "")
    }
    return editor.Succeed()
}

// CmdCount: COUNT /string/ [target].
func CmdCount(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    delim, ok := sc.Move(1)
    if !ok {
        return editor.Emsg(v, "Missing string")
    }
    str := sc.UptoOrEnd(utils.Cs(delim))
    sc.Match(delim)
    if str, ok = editor.HexOperand(str); !ok {
        return editor.Emsg(v, "Invalid hexadecimal string")
    }
    t, ok := editor.TgtOptional(v, sc)
    if !ok {
        return editor.Failed()
    }
    if str == "" {
        return editor.Emsg(v, "Missing string")
    }
    rg, ok := editor.RangeOf(v, t)
    if !ok {
        return editor.Failed()
    }
    n, nlines := 0, 0
    term := editor.StrTerm(str)
    for _, l := range editor.ScopeLines(v, rg) {
        col := 1
        m := 0
        for {
            r, ok := editor.StrFind(v, v.Lt(l), term, col)
            if !ok {
                break
            }
            if r.N > 0 {
                col = r.Col + r.N
            } else {
                col = r.Col + 1
            }
            m++
        }
        if m > 0 {
            n += m
            nlines++
        }
    }
    if !v.Stay {
        v.Cur = rg.Stayline
    }
    editor.Msg(v, utils.Itoa(n)+" occurrence(s) on "+utils.Itoa(nlines)+" line(s)")
    return editor.Succeed()
}

func CmdNext(v *editor.View, s string) (string, bool) {
    n, ok := editor.CountArg(v, s)
    if !ok {
        return editor.Failed()
    }
    return editor.MoveBy(v, n)
}

func CmdUp(v *editor.View, s string) (string, bool) {
    n, ok := editor.CountArg(v, s)
    if !ok {
        return editor.Failed()
    }
    return editor.MoveBy(v, -n)
}

func CmdTop(v *editor.View, s string) (string, bool) {
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    v.Cur = editor.Tofl(v)
    return editor.Succeed()
}

func CmdBottom(v *editor.View, s string) (string, bool) {
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    v.Cur = editor.NextInScope(v, editor.Eofl(v), -1)
    return editor.Succeed()
}

// CmdForward: FOrward [n|*].
func CmdForward(v *editor.View, s string) (string, bool) {
    n, ok := editor.CountArg(v, s)
    if !ok {
        return editor.Failed()
    }
    if n == 0 || v.Cur == editor.Eofl(v) {
        v.Cur = editor.NextInScope(v, editor.Tofl(v), 1)
        return editor.Succeed()
    }
    v.Cur, _ = editor.StepLines(v, v.Cur, n*editor.PageSize(v))
    return editor.Succeed()
}

// CmdBackward: BAckward [n|*].
func CmdBackward(v *editor.View, s string) (string, bool) {
    n, ok := editor.CountArg(v, s)
    if !ok {
        return editor.Failed()
    }
    if n == 0 || v.Cur == editor.Tofl(v) {
        v.Cur = editor.NextInScope(v, editor.Eofl(v), -1)
        return editor.Succeed()
    }
    v.Cur, _ = editor.StepLines(v, v.Cur, -n*editor.PageSize(v))
    return editor.Succeed()
}

func CmdLeft(v *editor.View, s string) (string, bool) {
    n, ok := editor.ColCountArg(v, s)
    if !ok {
        return editor.Failed()
    }
    if n == 0 {
        v.Hshift = 0
    } else {
        v.Hshift -= n // (past column 1 too: the scale dots those)
    }
    return editor.Succeed()
}

func CmdRight(v *editor.View, s string) (string, bool) {
    n, ok := editor.ColCountArg(v, s)
    if !ok {
        return editor.Failed()
    }
    if n == 0 {
        v.Hshift = 0
    } else {
        v.Hshift += n
    }
    return editor.Succeed()
}

// CmdRgtleft: RGTLEFT [n].
func CmdRgtleft(v *editor.View, s string) (string, bool) {
    // (the operand checked first, whichever way it goes)
    var n int
    if utils.TrimBoth(s) != "" {
        var ok bool
        n, ok = editor.ColCountArg(v, s)
        if !ok {
            return editor.Failed()
        }
    }
    if v.Hshift > 0 {
        v.Hshift = 0
        return editor.Succeed()
    }
    if utils.TrimBoth(s) == "" {
        w := 80
        if v.VerifyR != 0 {
            w = v.VerifyR - v.VerifyL + 1
        } else if v.Facols != 0 {
            w = v.Facols
        }
        n = utils.Imax(1, w*3/4)
        longest := 0
        for _, l := range v.Fd.Lines {
            if len(l.Text) > longest {
                longest = len(l.Text)
            }
        }
        if longest-w < n {
            n = utils.Imax(1, longest-w)
        }
    }
    v.Hshift = n
    return editor.Succeed()
}

// CmdQuit: QUIT [n] -- n the editor's exit status if this file is the
// last.
func CmdQuit(v *editor.View, s string) (string, bool) {
    rc, ok := editor.QuitRC(s)
    if !ok {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    // (a file only in memory too: what was typed in it would be lost)
    if v.Fd.Alt > 0 {
        editor.Msg(v, "File has been changed; type QQUIT to quit anyway")
        return editor.Succeed()
    }
    editor.ExitRC = rc
    return "QUIT", true
}

// CmdQquit: QQUIT [n] -- QUIT, changed or not.
func CmdQquit(v *editor.View, s string) (string, bool) {
    rc, ok := editor.QuitRC(s)
    if !ok {
        return editor.BadOperand(v, utils.TrimBoth(s))
    }
    editor.ExitRC = rc
    return "QUIT", true
}

// CmdSave: SAVE [fileid] / FILE [fileid].
func CmdSave(v *editor.View, s string, force bool) (string, bool) {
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
    s = f
    if s != "" && (v.Fd.Memory || editor.Canonical(s) != editor.Canonical(v.Fname)) && utils.FileExists(s) && !force {
        return editor.EmsgUTF8(v, "'"+s+"' already exists; use FFILE or SSAVE")
    }
    if s == "" && v.Fd.Memory {
        return editor.Emsg(v, "This file is only in memory: give a file to save it to (SAVE fileid)")
    }
    // (a file in memory becomes the one it is saved to: not one being
    // edited already)
    if v.Fd.Memory {
        if w := editor.RingFind(s); w != nil && w.Fd != v.Fd {
            return editor.EmsgUTF8(v, "File "+s+" is already being edited")
        }
    }
    // (only once it is to be saved: a refused SSAVE leaves the next SAVE
    // its checks)
    if force {
        v.Fd.Forcesave = true
    }
    return editor.SaveFile(v, s)
}

func CmdSaveCmd(v *editor.View, s string) (string, bool) { return CmdSave(v, s, false) }

func CmdFile(v *editor.View, s string) (string, bool) {
    if _, ok := CmdSave(v, s, false); ok {
        editor.ExitRC = 0
        return "QUIT", true
    }
    return editor.Failed()
}

func CmdFfile(v *editor.View, s string) (string, bool) {
    if _, ok := CmdSave(v, s, true); ok {
        editor.ExitRC = 0
        return "QUIT", true
    }
    return editor.Failed()
}

func CmdSsave(v *editor.View, s string) (string, bool) { return CmdSave(v, s, true) }

func SetStayopen(v *editor.View, s string) (string, bool) {
    return editor.SetOnoff(v, s, &editor.StayOpen, 0)
}

func QStayopen(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("STAYOPEN", editor.OnOff(editor.StayOpen))
}

// ApplyOtherScreens applies what was typed in the screens other than the
// current one, and leaves in a only the current screen's changes.
func ApplyOtherScreens(a *editor.Aid) {
    for i := 1; i <= len(editor.Screens); i++ {
        if i == screen.CurScr {
            continue
        }
        var mine []*editor.Field
        for _, f := range a.Changed {
            if f.Scr == i {
                mine = append(mine, f)
            }
        }
        if len(mine) == 0 {
            continue
        }
        v := editor.Screens[i-1].View
        editor.BeginStep(v)
        otherScreenChanges(v, mine, a.Key)
        editor.EndStep(v)
    }
    var cur []*editor.Field
    for _, f := range a.Changed {
        if f.Scr == screen.CurScr {
            cur = append(cur, f)
        }
    }
    a.Changed = cur
}

// otherScreenChanges: changes typed in a screen other than the current
// one.
func otherScreenChanges(v *editor.View, changed []*editor.Field, key string) {
    v.Msgs = nil
    v.PrefixIn = nil
    ApplyChanges(v, changed)
    run := true
    switch key {
    case "RESIZE", "LSP", "SCROLLUP", "SCROLLDOWN", "SCROLLLEFT", "SCROLLRIGHT", "CLEAR", "RESETALL":
        run = false
    }
    PrefixInput(v, v.PrefixIn, run)
}

func init() { editor.CmdLocate = CmdLocate }
