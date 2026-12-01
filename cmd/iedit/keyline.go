// A key's commands and the current line.
//
// The commands a key is given (SET PFn, SET KEY, SET KEYDEF) leave the
// current line where it is, whatever STAY says -- SPLTJOIN on PF11 splits
// the line the cursor is on and the current line stays -- unless moving
// the line is what the command is for (a target, NEXT, FORWARD, FIND ...),
// or the current line itself is deleted.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import "strings"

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

// keyMovesLine: is moving the current line what command c is for?
func keyMovesLine(c string) bool { return keyMoves(c, 0) }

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
    sc := scan(t)
    w, _ := sc.Many(csLetters)
    if syn := synonymLookup(w); syn != nil && depth < 8 {
        return keyMoves(syn.def+sc.Rest(), depth+1)
    }
    // (the command resolved as the editor resolves it, abbreviations
    // and all)
    e := cmdLookup(w)
    switch {
    case e == nil:
        // (a macro: not one of the editor's commands)
        return !isEditorCommand(upper(w))
    case e.name == "COMMAND":
        return keyMoves(sc.Rest(), depth)
    case e.name == "SOS":
        for _, x := range wordList(sc.Rest()) {
            if abbrev(upper(x), "MAKECURR", 5) {
                return true
            }
        }
        return false
    }
    return keyLineMovers[e.name]
}

// isEditorCommand: is (upper case) word u one of the editor's commands,
// or SET's implicit form (a setting's name)?
func isEditorCommand(u string) bool {
    if u == "" {
        return true
    }
    return cmdLookup(u) != nil || setLookup(u) != nil
}

// keyKeepLine runs commands l for a key in view v: the current line is
// where it was after, unless one of them is for moving it, or it is no
// longer in the file.
func keyKeepLine(v *View, l []string, run func() (string, bool)) (string, bool) {
    for _, c := range l {
        if keyMovesLine(c) {
            return run()
        }
    }
    var keep *Line
    top, end := v.cur == tofl(v), v.cur == eofl(v)
    if !top && !end {
        keep = v.ln(v.cur)
    }
    at := v.cur
    r, ok := run()
    if endsEditing(r) {
        return r, ok
    }
    switch {
    case top:
        v.cur = tofl(v)
    case end:
        v.cur = eofl(v)
    default:
        if l := lineIndex(v, keep, at); l > 0 {
            v.cur = l
        }
    }
    return r, ok
}

// lineIndex is the line number of line x in v's file (0 if it is not
// there), looked for from near line near outwards.
func lineIndex(v *View, x *Line, near int) int {
    ls := v.fd.lines
    n := len(ls)
    near = imax(1, imin(near, n))
    for d := 0; d < n; d++ {
        if i := near - 1 + d; i < n && ls[i] == x {
            return i + 1
        }
        if i := near - 1 - d; d > 0 && i >= 0 && ls[i] == x {
            return i + 1
        }
        if near-1+d >= n && near-1-d < 0 {
            break
        }
    }
    return 0
}
