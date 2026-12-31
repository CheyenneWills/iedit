// A 3270-like block-mode display on an ANSI terminal.
//
// The screen is a set of fields, as on a 3270.  The editor builds the
// field list (scrSet), and scrRead() then lets the user edit locally --
// typing, insert/overtype, tabbing between fields, erase EOF -- without
// the editor seeing anything.  When an attention key is pressed scrRead()
// returns an Aid holding the AID name, the cursor position and the
// fields whose modified data tag is set, much like a 3270 read buffer.
//
// Fields are protected or unprotected.  Positions not covered by any
// field behave as protected blank space.
//
// Two things differ from a real 3270, by design.  Tab and Shift-Tab (by
// default) jump between the three input areas, and moving the cursor off
// an edge of the file area (or typing past its right edge) scrolls the
// file instead of wrapping round the screen.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package screen

import (
    "bufio"
    "os"

    "golang.org/x/term"

    "iedit/internal/editor"
    "iedit/internal/syntax"
)

var Out = bufio.NewWriterSize(os.Stdout, 65536)

func Writes(s ...string) {
    for _, x := range s {
        Out.WriteString(x)
    }
}

func Flush() { Out.Flush() }

var ttyState *term.State // the terminal's settings before raw mode

// ttyRaw puts the terminal in raw mode.
func ttyRaw() {
    if st, err := term.MakeRaw(0); err == nil && ttyState == nil {
        ttyState = st
    }
}

// Open takes the terminal for the editor: raw mode, the alternate
// screen, bracketed paste and the mouse (the editor ends if standard
// input is not a terminal).
func Open() {
    if !term.IsTerminal(0) {
        os.Stderr.WriteString("iedit: standard input is not a terminal\n")
        os.Exit(1)
    }
    ttyRaw()
    editor.Scr.Stty = "raw"
    keysInit()
    editor.Scr.Bg = "40"
    ScrKeysInit()
    editor.Scr.Fields = nil
    editor.Scr.Crow, editor.Scr.Ccol = 1, 1
    TitleSave()
    // (the screen cleared once on the alternate screen: the shell's is
    // kept, shown again at the end)
    Writes("\x1b[?1049h")
    Getsize()
    Writes("\x1b[?2004h")
    SetMouse(true)
    Flush()
}

func init() { editor.ScrClose = Close }

func init() { syntax.ScrCurfield = Curfield }
