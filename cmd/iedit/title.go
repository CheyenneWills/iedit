// The terminal's title: SET TITLE ON|OFF [format] puts the
// file being edited in the window's title bar, as "iedit - name".
//
// The title is set with OSC 2 when what it should say changes.  The
// terminal's own title is saved when the screen opens and put back when
// it closes (and around SHELL) with XTWINOPS 22 and 23, which most
// terminals keep a stack for; those that do not keep the editor's.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "strings"
)

// termTitle is SET TITLE: whether the terminal's title is set, its
// format, and what it was last set to ("": not set).
var termTitle = struct {
    on     bool
    format string
    shown  string
}{on: true, format: "iedit - %n"}

// titleText is what the title says for view v: the format with %n the
// file's name (as the ID line has it), %p its full path, %a * if it has
// changes not saved, %% a %; control characters left out.
func titleText(v *View) string {
    var b strings.Builder
    f := termTitle.format
    for i := 0; i < len(f); i++ {
        if f[i] != '%' || i+1 == len(f) {
            b.WriteByte(f[i])
            continue
        }
        i++
        switch f[i] {
        case 'n':
            b.WriteString(v.fname)
        case 'p':
            if v.fd.memory {
                b.WriteString(v.fname)
            } else {
                b.WriteString(canonical(v.fname))
            }
        case 'a':
            if v.fd.alt > 0 {
                b.WriteByte('*')
            }
        case '%':
            b.WriteByte('%')
        default:
            b.WriteByte('%')
            b.WriteByte(f[i])
        }
    }
    // (C1 controls too: U+009C ends the title's escape sequence)
    return strings.Map(func(r rune) rune {
        if r < ' ' || r >= 0x7F && r <= 0x9F {
            return -1
        }
        return r
    }, b.String())
}

// titleUpdate sets the terminal's title for view v (the current screen's)
// if it should now say something else.
func titleUpdate(v *View) {
    if !termTitle.on || v == nil || scr.stty == "" {
        return
    }
    if t := titleText(v); t != termTitle.shown {
        writes("\x1b]2;", t, "\x07")
        termTitle.shown = t
    }
}

// titleSave saves the terminal's title (as the screen opens).
func titleSave() {
    writes("\x1b[22;2t")
    termTitle.shown = ""
}

// titleRestore puts the terminal's title back (as the screen closes).
func titleRestore() {
    writes("\x1b[23;2t")
    termTitle.shown = ""
}

// setTitle: TITLE ON|OFF [format]: the file in the terminal's
// title bar; every file's, as SCREEN is.  OFF puts the terminal's own
// title back.
func setTitle(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    w := upper(sc.UptoOrEnd(csBlank))
    on, ok := onoff(w)
    if !ok {
        return badOperand(v, trimBoth(s))
    }
    sc.Blanks()
    if f := trim(sc.TabEnd()); f != "" {
        if !on {
            return badOperand(v, f)
        }
        termTitle.format = toUTF8(v, f)
    }
    if termTitle.on && !on && scr.stty != "" && termTitle.shown != "" {
        // (the terminal's own title back, and saved again for ON)
        titleRestore()
        titleSave()
    }
    termTitle.on = on
    termTitle.shown = ""
    return succeed()
}

func qTitle(v *View, a string) (*QRes, bool) {
    return qr("TITLE", onOff(termTitle.on), termTitle.format)
}
