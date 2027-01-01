// The terminal's title: SET TITLE ON|OFF [format] puts the
// file being edited in the window's title bar, as "iedit - name".
//
// The title is set with OSC 2 when what it should say changes.  The
// terminal's own title is saved when the screen opens and put back when
// it closes (and around SHELL) with XTWINOPS 22 and 23, which most
// terminals keep a stack for; those that do not keep the editor's.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package screen

import (
    "strings"

    "iedit/internal/editor"
)

// TermTitle is SET TITLE: whether the terminal's title is set, its
// format, and what it was last set to ("": not set).
var TermTitle = struct {
    On     bool
    Format string
    Shown  string
}{On: true, Format: "iedit - %n"}

// TitleText is what the title says for view v: the format with %n the
// file's name (as the ID line has it), %p its full path, %a * if it has
// changes not saved, %% a %; control characters left out.
func TitleText(v *editor.View) string {
    var b strings.Builder
    f := TermTitle.Format
    for i := 0; i < len(f); i++ {
        if f[i] != '%' || i+1 == len(f) {
            b.WriteByte(f[i])
            continue
        }
        i++
        switch f[i] {
        case 'n':
            b.WriteString(v.Fname)
        case 'p':
            if v.Fd.Memory {
                b.WriteString(v.Fname)
            } else {
                b.WriteString(editor.Canonical(v.Fname))
            }
        case 'a':
            if v.Fd.Alt > 0 {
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
func titleUpdate(v *editor.View) {
    if !TermTitle.On || v == nil || editor.Scr.Stty == "" {
        return
    }
    if t := TitleText(v); t != TermTitle.Shown {
        Writes("\x1b]2;", t, "\x07")
        TermTitle.Shown = t
    }
}

// TitleSave saves the terminal's title (as the screen opens).
func TitleSave() {
    Writes("\x1b[22;2t")
    TermTitle.Shown = ""
}

// TitleRestore puts the terminal's title back (as the screen closes).
func TitleRestore() {
    Writes("\x1b[23;2t")
    TermTitle.Shown = ""
}
