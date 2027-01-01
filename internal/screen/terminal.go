// The terminal: suspending, resuming and closing, cursor shapes, and
// its size.

package screen

import (
    "os"

    "golang.org/x/term"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// Suspend gives the terminal back for a while (SHELL).
func Suspend() {
    TtyPause()
    Close()
    editor.Scr.Shape = ""
}

// Resume takes the terminal again after scrSuspend.
func Resume() {
    ttyRaw()
    TitleSave()
    Writes("\x1b[?1049h\x1b[0;", editor.Scr.Bg, "m\x1b[2J")
    Writes("\x1b[?2004h")
    if editor.Scr.Mouse {
        Writes("\x1b[?1000h\x1b[?1002h\x1b[?1006h")
    }
    Getsize()
    editor.Scr.Sig = nil
    Flush()
    TtyResume()
}

func Close() {
    Writes("\x1b[?2004l")
    if editor.Scr.Mouse {
        Writes("\x1b[?1006l\x1b[?1002l\x1b[?1000l")
    }
    Writes("\x1b[0m\x1b[2J\x1b[0 q\x1b[?1049l")
    Writes("\x1b[0;39;49m")
    TitleRestore()
    Flush()
    if ttyState != nil {
        term.Restore(0, ttyState)
    }
}

// CursorShapes: the cursor shapes for insert and overtype mode.
func CursorShapes() map[string][2]string {
    if editor.Scr.Cursors == nil {
        editor.Scr.Cursors = map[string][2]string{}
    }
    if _, ok := editor.Scr.Cursors["INSERT"]; !ok {
        editor.Scr.Cursors["INSERT"] = [2]string{"BAR", "BLINK"}
    }
    if _, ok := editor.Scr.Cursors["OVERTYPE"]; !ok {
        editor.Scr.Cursors["OVERTYPE"] = [2]string{"BLOCK", "STEADY"}
    }
    return editor.Scr.Cursors
}

// CursorSeq is the terminal's sequence (DECSCUSR) for mode m's cursor
// shape.
func CursorSeq(m string) string {
    c := CursorShapes()[m]
    n := 1
    switch c[0] {
    case "UNDERLINE":
        n = 3
    case "BAR":
        n = 5
    }
    if c[1] == "STEADY" {
        n++
    }
    return "\x1b[" + utils.Itoa(n) + " q"
}

// scrTermsize is the terminal size.
func scrTermsize() (int, int, bool) {
    c, r, err := term.GetSize(0)
    if err != nil || r == 0 || c == 0 {
        return 0, 0, false
    }
    return r, c, true
}

func scrSizeChanged() bool {
    r, c, ok := scrTermsize()
    if !ok {
        return false
    }
    return r != editor.Scr.Rows || c != editor.Scr.Cols
}

// Getsize finds the terminal's size -- if it cannot be found, what it
// was, else $LINES and $COLUMNS, else 24 by 80 -- and clears the screen.
func Getsize() {
    r, c, ok := scrTermsize()
    if ok {
        editor.Scr.Rows, editor.Scr.Cols = r, c
    } else {
        if editor.Scr.Rows == 0 {
            editor.Scr.Rows = 24
            if n, ok := utils.Integer(os.Getenv("LINES")); ok {
                editor.Scr.Rows = n
            }
        }
        if editor.Scr.Cols == 0 {
            editor.Scr.Cols = 80
            if n, ok := utils.Integer(os.Getenv("COLUMNS")); ok {
                editor.Scr.Cols = n
            }
        }
    }
    editor.Scr.Prev = make([]*string, editor.Scr.Rows)
    Writes("\x1b[0;", editor.Scr.Bg, "m\x1b[2J")
}
