// A key's commands and the current line.
//
// The commands a key is given (SET PFn, SET KEY, SET KEYDEF) leave the
// current line where it is, whatever STAY says -- SPLTJOIN on PF11 splits
// the line the cursor is on and the current line stays -- unless moving
// the line is what the command is for (a target, NEXT, FORWARD, FIND ...),
// or the current line itself is deleted.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package commands

import (
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// keyLineMovers is the commands (by their names in the command table)
// whose purpose is to move the current line.  (UNDO and REDO put it back
// where the change was; a macro, MACRO name or not, is left to do as it
// will.)
var keyLineMovers = map[string]bool{
    "LOCATE": true, "NEXT": true, "DOWN": true, "UP": true, "TOP": true,
    "BOTTOM": true, "FORWARD": true, "BACKWARD": true, "FIND": true,
    "FINDUP": true, "FUP": true, "NFIND": true, "NFINDUP": true,
    "NFUP": true, "CLOCATE": true, "CMATCH": true, "LSP": true,
    "UNDO": true, "REDO": true, "MACRO": true,
}

// KeyMovesLine: is moving the current line what command c is for?
func KeyMovesLine(c string) bool { return keyMoves(c, 0) }

// keyMoves is keyMovesLine for command c, depth synonyms deep (a synonym
// is followed to what it stands for, eight deep at most).
func keyMoves(c string, depth int) bool {
    t := strings.TrimLeft(c, " \t")
    if t == "" {
        return false
    }
    // (a target, = and ? -- the command they repeat may move it)
    if strings.IndexByte(":/-+~\\.*=?!0123456789", t[0]) >= 0 {
        return true
    }
    sc := utils.Scan(t)
    w, _ := sc.Many(utils.CsLetters)
    if syn := editor.SynonymLookup(w); syn != nil && depth < 8 {
        return keyMoves(syn.Def+sc.Rest(), depth+1)
    }
    // (the command resolved as the editor resolves it, abbreviations
    // and all)
    e := editor.CmdLookup(w)
    switch {
    case e == nil:
        // (a macro: not one of the editor's commands)
        return !isEditorCommand(utils.Upper(w))
    case e.Name == "COMMAND":
        return keyMoves(sc.Rest(), depth)
    case e.Name == "SOS":
        for _, x := range editor.WordList(sc.Rest()) {
            if utils.Abbrev(utils.Upper(x), "MAKECURR", 5) {
                return true
            }
        }
        return false
    }
    return keyLineMovers[e.Name]
}

// isEditorCommand: is (upper case) word u one of the editor's commands,
// or SET's implicit form (a setting's name)?
func isEditorCommand(u string) bool {
    if u == "" {
        return true
    }
    return editor.CmdLookup(u) != nil || editor.SetLookup(u) != nil
}

// KeyKeepLine runs commands l for a key in view v: the current line is
// where it was after, unless one of them is for moving it, or it is no
// longer in the file.
func KeyKeepLine(v *editor.View, l []string, run func() (string, bool)) (string, bool) {
    for _, c := range l {
        if KeyMovesLine(c) {
            return run()
        }
    }
    var keep *editor.Line
    top, end := v.Cur == editor.Tofl(v), v.Cur == editor.Eofl(v)
    if !top && !end {
        keep = v.Ln(v.Cur)
    }
    at := v.Cur
    r, ok := run()
    if editor.EndsEditing(r) {
        return r, ok
    }
    switch {
    case top:
        v.Cur = editor.Tofl(v)
    case end:
        v.Cur = editor.Eofl(v)
    default:
        if l := editor.LineIndex(v, keep, at); l > 0 {
            v.Cur = l
        }
    }
    return r, ok
}
