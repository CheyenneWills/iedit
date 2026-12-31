// SOS, and MSG, EMSG, CMSG and RESET.

package commands

import (
    "strings"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

// SOS

var sosStack [][]int

// ConsoleStack is the PF keys SOS PFn pressed, the last the next done
// (CMS's console stack, as XEDIT reads it before the screen).
var ConsoleStack []string

// ConsoleRun does the keys stacked, last first, in view v, each as when
// pressed (pfRun) with what is on the command line; "QUIT" or "CANCEL"
// if a command gave it (what is left is forgotten), and the view it was
// done in last (another, after a command switched files).
func ConsoleRun(v *editor.View) (string, *editor.View) {
    for n := 0; len(ConsoleStack) > 0 && n < 100; n++ {
        k := ConsoleStack[len(ConsoleStack)-1]
        ConsoleStack = ConsoleStack[:len(ConsoleStack)-1]
        if screen.RingSwitch != nil {
            v = screen.RingSwitch
        }
        d := editor.KeysOf(v)[k]
        if d == nil {
            continue
        }
        cmd := v.Cmdtext
        v.Cmdtext = ""
        if r, _ := pfRun(v, d, cmd); editor.EndsEditing(r) {
            ConsoleStack = nil
            return r, v
        }
    }
    ConsoleStack = nil // (one stacking itself again and again: stopped)
    return "", v
}

// CmdSos: SOS subcommand ...
func CmdSos(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    i := 0
    for i < len(w) {
        i++
        op := utils.Upper(w[i-1])
        var p []int
        if v.Aidpos != nil && editor.Tofl(v) <= v.Aidpos[0] && v.Aidpos[0] <= editor.Eofl(v) {
            p = v.Aidpos
        }
        l := v.Cur
        if p != nil {
            l = p[0]
        }
        n := 1
        if op == "TABF" || op == "TABB" || op == "TABCMDF" || op == "TABCMDB" {
            if i < len(w) {
                if k, ok := editor.Number(w[i]); ok && k > 0 {
                    n = k
                    i++
                }
            }
        }
        switch {
        case utils.Abbrev(op, "LINEADD", 5):
            sosLineadd(v, l)
        case utils.Abbrev(op, "LINEDEL", 5):
            if !(editor.Firstl(v) <= l && l <= editor.Lastl(v)) {
                return editor.Emsg(v, "There is no line to delete")
            }
            sosLinedel(v, l)
        case utils.Abbrev(op, "MAKECURR", 5):
            v.Cur = l
            if p != nil && p[1] != 0 {
                v.Cursor = editor.DataCursor(v, l, p[1])
            } else {
                v.Cursor = editor.FieldCursor(editor.FidL(editor.FkData, l), 1)
            }
        case op == "TABCMDF":
            v.Cursor = nil
            screen.ScreenMove = n
        case op == "TABCMDB":
            v.Cursor = nil
            screen.ScreenMove = -n
        case utils.Abbrev(op, "TABCMD", 4):
            v.Cursor = nil
        case op == "TABF" || op == "TABB":
            if p == nil || p[1] == 0 {
                // (a key on Top or End of File: nothing; typed: said)
                if v.Bykey {
                    if v.Aidscr != nil {
                        v.Cursor = editor.AbsCursor(v.Aidscr[0], v.Aidscr[1])
                    }
                    return editor.Succeed()
                }
                return editor.Emsg(v, "The cursor is not on a line of the file")
            }
            sosTab(v, op == "TABF", l, p[1], n)
        case (strings.HasPrefix(op, "PF") && len(op) > 2 && utils.AllIn(utils.CsDigits, op[2:])) ||
            (op[0] == 'F' && len(op) > 1 && utils.AllIn(utils.CsDigits, op[1:])):
            // (SOS F5, or XEDIT's SOS PF5)
            if r, ok := sosPfKey(v, op); !ok {
                return r, ok
            }
        case utils.Abbrev(op, "PUSH", 2):
            if v.Aidscr != nil {
                sosStack = append([][]int{v.Aidscr}, sosStack...)
            }
            for len(sosStack) > 5 {
                sosStack = sosStack[:len(sosStack)-1]
            }
        case op == "POP":
            if len(sosStack) > 0 {
                x := sosStack[0]
                sosStack = sosStack[1:]
                v.Cursor = editor.AbsCursor(x[0], x[1])
            } else {
                v.Cursor = editor.AbsCursor(1, 1)
            }
        case op == "CLEAR":
            screen.Invalidate()
        case utils.Abbrev(op, "NULLS", 2):
            if i < len(w) {
                if u := utils.Upper(w[i]); u == "ON" || u == "OFF" {
                    i++
                }
            }
        case utils.Abbrev(op, "ALARM", 1):
            screen.Beep()
        default:
            return editor.Emsg(v, "Invalid SOS subcommand: "+op)
        }
    }
    return editor.Succeed()
}

// sosLineadd: SOS LINEADD -- a new line (as A makes it: SET MASK) after
// line l.  The current line moves down one wherever the cursor is, so
// the lines above the new one scroll up and it comes in on the cursor's
// row (XEDIT's behavior, checked on a real one).
func sosLineadd(v *editor.View, l int) {
    l = utils.Imin(l, editor.Lastl(v))
    cur := v.Cur
    editor.InsertLines(v, l, []string{editor.MaskText(v, "")}, nil)
    v.Cur = utils.Imin(cur+1, editor.Eofl(v))
    v.Fd.Alt++
    v.Cursor = syntax.IndentCursor(v, l+1)
}

// sosLinedel: SOS LINEDEL -- line l deleted.  A line above the current
// line: the current line keeps its number, so the lines below move up
// into the gap (XEDIT's behavior) -- not the lines above (Top of File)
// down.
func sosLinedel(v *editor.View, l int) {
    cur := v.Cur
    editor.DeleteSaved(v, l, 1)
    if l < cur {
        v.Cur = utils.Imin(cur, editor.Eofl(v))
    }
    v.Fd.Alt++
    if v.Aidscr != nil {
        v.Cursor = editor.AbsCursor(v.Aidscr[0], v.Aidscr[1])
    }
}

// sosTab: SOS TABF (fwd) or TABB n -- the cursor, at column c0 of line
// l, to the nth stop after or before it: INDENT's levels, else the TABS
// columns (tabTarget); as far as the stops go, if there are fewer.
func sosTab(v *editor.View, fwd bool, l, c0, n int) {
    dir := 1
    if !fwd {
        dir = -1
    }
    c := c0
    // (INDENT's levels go on: no farther than MAX_COLUMN)
    for k := 0; k < n; k++ {
        t := editor.TabTarget(v, l, c, dir)
        if t == 0 || t > editor.MAX_COLUMN {
            break
        }
        c = t
    }
    // (insert mode on: the text pushed to the stop, or pulled back over
    // the whitespace before it -- not past it)
    if editor.Scr.Insert && c != c0 {
        if fwd {
            editor.TabPush(v, l, c0, c)
        } else {
            c = editor.TabPull(v, l, c0, c)
        }
    }
    if c != c0 && c >= v.VerifyL+v.Hshift {
        v.Cursor = editor.DataCursor(v, l, c)
    } else if v.Aidscr != nil {
        v.Cursor = editor.AbsCursor(v.Aidscr[0], v.Aidscr[1])
    }
}

// sosPfKey: SOS Fn (or PFn) -- the function key pressed, as XEDIT's:
// stacked, last in first out, and done once this attention's commands
// are, with its BEFORE, AFTER, ONLY or IGNORE and what is on the command
// line then; false, said why, if there is no such key or it is
// undefined.
func sosPfKey(v *editor.View, op string) (string, bool) {
    k, _ := utils.Integer(strings.TrimLeft(op, "PF"))
    if !(1 <= k && k <= 24) {
        return editor.Emsg(v, "Invalid function key: "+op)
    }
    d := editor.KeysOf(v)["PF"+utils.Itoa(k)]
    if d == nil {
        return editor.Emsg(v, "F"+utils.Itoa(k)+" is undefined")
    }
    // (TABKEY, NULLKEY and COPYKEY do nothing as a key pressed)
    if t := d.Str; t != "TABKEY" && t != "NULLKEY" && t != "COPYKEY" {
        ConsoleStack = append(ConsoleStack, "PF"+utils.Itoa(k))
    }
    return editor.Succeed()
}

// MSG, EMSG, CMSG

func CmdMsg(v *editor.View, s string) (string, bool) {
    editor.Msg(v, s)
    return editor.Succeed()
}

// CmdEmsg: EMSG [mmmnnns] [text].
func CmdEmsg(v *editor.View, s string) (string, bool) {
    sev := ""
    sc := utils.Scan(s)
    if _, ok := sc.Any(utils.CsLetters); ok {
        if _, ok := sc.Any(utils.CsLetters); ok {
            if _, ok := sc.Any(utils.CsLetters); ok {
                if _, ok := sc.Many(utils.CsDigits); ok {
                    if d := sc.Pos - 4; d >= 3 && d <= 4 {
                        if x, ok := sc.Any(utils.CsLetters); ok && (sc.AtEnd() || sc.Peek() == ' ') {
                            sev = utils.Upper(x)
                        }
                    }
                }
            }
        }
    }
    if !(sev == "R" || sev == "I") {
        screen.Beep()
    }
    editor.Msg(v, s)
    return editor.Succeed()
}

func CmdCmsg(v *editor.View, s string) (string, bool) {
    v.Cmdtext = s
    return editor.Succeed()
}

// CmdReset: RESet [Block|Prefix|All].
func CmdReset(v *editor.View, s string) (string, bool) {
    a := utils.Upper(utils.TrimBoth(s))
    if a != "" {
        if utils.Abbrev(a, "BLOCK", 1) {
            return ResetBlock()
        }
        if utils.Abbrev(a, "ALL", 1) {
            ResetBlock()
        } else if !utils.Abbrev(a, "PREFIX", 1) {
            return editor.BadOperand(v, s)
        }
    }
    for _, k := range screen.SortedPendKeys(v) {
        e, hasE := prefixMacro(v, k)
        l, hasL := v.Marks[k]
        delete(v.Pending, k)
        delete(v.Marks, k)
        if hasE && hasL {
            prefixCall(v, e, "CLEAR", l)
        }
    }
    v.Sch = nil
    return editor.Succeed()
}
