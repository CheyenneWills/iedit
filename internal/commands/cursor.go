// CURSOR.

package commands

import (
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// CURSOR, SORT, ALTER, MODIFY, MERGE, CANCEL, TYPE

// CmdCursor: CURsor Home | CMdline [col] | COLumn | File line [col] |
// Screen row col | [Screen] Up|Down|Left|Right [PRIORITY n].
func CmdCursor(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    // (PRIORITY n: taken, and not used)
    for n := 1; n <= len(w)-1; n++ {
        if utils.Abbrev(utils.Upper(w[n-1]), "PRIORITY", 1) {
            if _, ok := utils.Integer(w[n]); ok {
                w = w[:n-1]
                break
            }
        }
    }
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    a, w := utils.Upper(w[0]), w[1:]
    switch {
    case utils.Abbrev(a, "HOME", 1):
        if len(w) > 0 {
            return editor.BadOperand(v, strings.Join(w, " "))
        }
        // (to the command line said outright, not left to where the
        // cursor goes by default: a key SET KEY gives commands leaves
        // it where it was)
        if v.Aidfld != nil && v.Aidfld.Id.Kind == editor.FkCmd {
            v.Cursor = v.Filepos
        } else {
            v.Cursor = editor.FieldCursor(editor.Fid(editor.FkCmd), 1)
        }
        return editor.Succeed()
    case utils.Abbrev(a, "CMDLINE", 2):
        return cursorCmdline(v, w)
    case utils.Abbrev(a, "COLUMN", 1):
        if len(w) > 0 {
            return editor.BadOperand(v, strings.Join(w, " "))
        }
        if !(editor.Firstl(v) <= v.Cur && v.Cur <= editor.Lastl(v)) {
            return editor.Emsg(v, "The current line is Top or End of File")
        }
        v.Cursor = editor.DataCursor(v, v.Cur, v.Colptr)
        return editor.Succeed()
    case utils.Abbrev(a, "FILE", 1):
        return cursorFile(v, w)
    case utils.Abbrev(a, "SCREEN", 1):
        return cursorScreen(v, w)
    }
    return cursorStep(v, a, w)
}

// cursorCmdline: CURSOR CMDLINE [col].
func cursorCmdline(v *editor.View, w []string) (string, bool) {
    if len(w) > 1 {
        return editor.BadOperand(v, strings.Join(w[1:], " "))
    }
    c := 1
    if len(w) > 0 {
        k, ok := editor.Number(w[0])
        if !ok || k <= 0 {
            return editor.BadOperand(v, w[0])
        }
        c = k
    }
    v.Cursor = editor.FieldCursor(editor.Fid(editor.FkCmd), c)
    return editor.Succeed()
}

// cursorFile: CURSOR FILE line [col] -- the column the first shown if
// none is given.
func cursorFile(v *editor.View, w []string) (string, bool) {
    w1 := ""
    if len(w) > 0 {
        w1 = w[0]
    }
    n, ok := editor.Number(w1)
    if !ok {
        return editor.BadOperand(v, w1)
    }
    if len(w) > 2 {
        return editor.BadOperand(v, strings.Join(w[2:], " "))
    }
    c := v.VerifyL + v.Hshift
    if len(w) > 1 {
        k, ok := editor.Number(w[1])
        if !ok {
            return editor.BadOperand(v, w[1])
        }
        c = k
    }
    if !(editor.Firstl(v) <= n && n <= editor.Lastl(v)) {
        return editor.Emsg(v, "Line "+utils.Itoa(n)+" is not in the file")
    }
    v.Cursor = editor.DataCursor(v, n, c)
    return editor.Succeed()
}

// cursorScreen: CURSOR SCREEN row col, or SCREEN Up|Down|Left|Right.
func cursorScreen(v *editor.View, w []string) (string, bool) {
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    r, ok := editor.Number(w[0])
    if !ok {
        return cursorStep(v, utils.Upper(w[0]), w[1:])
    }
    if len(w) < 2 {
        return editor.MissingOperand(v)
    }
    c, ok := editor.Number(w[1])
    if !ok {
        return editor.BadOperand(v, w[1])
    }
    if len(w) > 2 {
        return editor.BadOperand(v, strings.Join(w[2:], " "))
    }
    v.Cursor = &editor.Cursor{Kind: "SCR", Row: r, Col: c}
    return editor.Succeed()
}

// cursorStep: CURSOR [SCREEN] Up|Down|Left|Right (a, with no more
// operands, w) -- a row or a column from where the cursor was.
func cursorStep(v *editor.View, a string, w []string) (string, bool) {
    if len(w) > 0 {
        return editor.BadOperand(v, strings.Join(w, " "))
    }
    p := v.Aidscr
    if p == nil {
        return editor.MissingOperand(v)
    }
    var r, c int
    switch {
    case utils.Abbrev(a, "UP", 1):
        r, c = utils.Imax(1, p[0]-1), p[1]
    case utils.Abbrev(a, "DOWN", 1):
        r, c = p[0]+1, p[1]
    case utils.Abbrev(a, "LEFT", 1):
        r, c = p[0], utils.Imax(1, p[1]-1)
    case utils.Abbrev(a, "RIGHT", 1):
        r, c = p[0], p[1]+1
    default:
        return editor.BadOperand(v, a)
    }
    v.Cursor = editor.AbsCursor(r, c)
    return editor.Succeed()
}
