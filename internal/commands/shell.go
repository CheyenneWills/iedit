// SHELL and SHOWKEY.

package commands

import (
    "os"
    "os/exec"
    "os/signal"
    "strings"
    "syscall"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

// SHELL

// CmdShell: SHEll [command] (also CMS).
func CmdShell(v *editor.View, s string) (string, bool) {
    // SHELL -TERMINAL command, SHELL -STOP (output.go)
    {
        sc := utils.Scan(s)
        sc.Blanks()
        if sc.Match("-") {
            w, _ := sc.Many(utils.CsLetters)
            sc.Blanks()
            switch {
            case len(w) >= 1 && utils.Abbrev(utils.Upper(w), "TERMINAL", 1):
                return CmdShellTerminal(v, sc.TabEnd())
            case len(w) >= 2 && utils.Abbrev(utils.Upper(w), "STOP", 2):
                return cmdShellStop(v)
            }
            return editor.Emsg(v, "SHELL: -TERMINAL command, or -STOP")
        }
    }
    sh := os.Getenv("SHELL")
    if sh == "" {
        sh = "/bin/sh"
    }
    s = utils.TrimBoth(s)
    rows, cols := editor.Scr.Rows, editor.Scr.Cols
    screen.Suspend()
    // with the terminal given back, Ctrl-C and Ctrl-\ go to the command;
    // the editor ignores them (a handler, not SIG_IGN, so the command
    // gets the default)
    sig := make(chan os.Signal, 4)
    signal.Notify(sig, syscall.SIGINT, syscall.SIGQUIT)
    rc := 0
    if s == "" {
        screen.Writes("(iedit: exit the shell to go back to the editor)\n")
        screen.Flush()
        c := exec.Command(sh)
        c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
        c.Run()
    } else {
        c := exec.Command(sh, "-c", s)
        c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
        if err := c.Run(); err != nil {
            if ee, ok := err.(*exec.ExitError); ok {
                rc = ee.ExitCode()
                if st, ok := ee.Sys().(syscall.WaitStatus); ok && st.Signaled() {
                    rc = int(st.Signal()) // (as Unicon's system() gives it)
                }
            } else {
                rc = 127
            }
        }
        screen.Writes("\n(iedit: press Enter to go back to the editor) ")
        screen.Flush()
        readLineTty()
    }
    signal.Stop(sig)
    screen.Resume()
    if editor.Scr.Rows != rows || editor.Scr.Cols != cols {
        screen.ScreensGeometry()
    }
    if rc != 0 {
        editor.Msg(v, "RC="+utils.Itoa(rc))
    }
    return editor.Succeed()
}

// readLineTty reads a line from the terminal (cooked mode).
func readLineTty() {
    screen.TtyBuf = nil
    b := make([]byte, 1)
    for {
        n, err := os.Stdin.Read(b)
        if err != nil || (n == 1 && b[0] == '\n') {
            return
        }
    }
}

// SHOWKEY

// CmdShowkey: SHOWKEY.
func CmdShowkey(v *editor.View, s string) (string, bool) {
    if utils.TrimBoth(s) != "" {
        return editor.BadOperand(v, s)
    }
    lines := []string{"Press a key to see what it does."}
    for {
        // (the last lines, as many as the box holds: a key may add more
        // than one)
        h := utils.Imax(1, utils.Imin(len(lines), editor.Scr.Rows-4))
        screen.OverlayDraw(lines, v.Codec, utils.Imax(1, len(lines)-h+1), 0, " Show key ", " Space to end ")
        k := screen.Readkey()
        if k == " " {
            break
        }
        if k == "RESIZE" {
            screen.Getsize()
            screen.ScreensGeometry()
            continue
        }
        if k == "LSP" {
            continue
        }
        if k == "MOUSE" {
            if screen.Kbd.Mouse[3] == 0 || screen.Kbd.Mouse[0]&32 != 0 {
                continue
            }
            if mn, _ := screen.MouseKeyName(screen.Kbd.Mouse[0]); mn != "" {
                k = mn
            }
        }
        // (a long one wrapped, under its text; then what it does in each
        // context it is given something in)
        lines = append(lines, wrapHanging(padKey(k, 10)+" ", KeyMeaning(v, k), editor.Scr.Cols-6)...)
        for _, c := range screen.KeyContextsGiven(v, k) {
            lines = append(lines, wrapHanging("  "+padKey(c+":", 9)+" ", KeyMeaning(v, c+":"+k), editor.Scr.Cols-6)...)
        }
    }
    screen.Invalidate()
    return editor.Succeed()
}

// keyBytes is bytes s as they can be read.
func keyBytes(s string) string {
    const d = "0123456789ABCDEF"
    var o strings.Builder
    for i := 0; i < len(s); i++ {
        c := s[i]
        switch {
        case c == 0x1b:
            o.WriteString("ESC ")
        case c < 32:
            o.WriteString("^" + string([]byte{c + 64}))
        case c >= 127:
            o.WriteString("\\x" + string([]byte{d[c/16], d[c%16]}))
        default:
            o.WriteByte(c)
        }
    }
    return o.String()
}

// keyEscNote is what Esc does (a key no one can change).
const keyEscNote = "command line: clear it; file area: RESET ALL"

// keyFuncNote is a few words on what function f does, in parentheses
// ("" for none) -- and where it does something different, where.
func keyFuncNote(f string) string {
    x := map[string]string{
        "RETURN":       "in the text, the next line; else ENTER",
        "UNDO":         "unsent typing, then UNDO",
        "TABCHAR":      "a tab, inserted or typed over, as insert mode is",
        "FIELDNEXT":    "the next field",
        "FIELDPREV":    "the previous field",
        "AREANEXT":     "the next input area",
        "AREAPREV":     "the previous input area",
        "CURSORUP":     "move the cursor",
        "CURSORDOWN":   "move the cursor",
        "CURSORLEFT":   "move the cursor",
        "CURSORRIGHT":  "move the cursor",
        "HOME":         "the start of the line (in the text) or field",
        "END":          "the end of the line (in the text) or field",
        "INSERTTOGGLE": "insert mode on or off",
        "DELCHAR":      "delete the character at the cursor",
        "BACKSPACE":    "delete the character before the cursor",
        "ERASEEOF":     "erase to the end of the field",
        "NONE":         "nothing",
    }[f]
    if x == "" {
        return ""
    }
    return " (" + x + ")"
}

// KeyMeaning is what key k does (in view v's file).
func KeyMeaning(v *editor.View, k string) string {
    // (a modified key given nothing is the key without the modifiers)
    if p := screen.KeyPlain(k); p != k {
        km := screen.KeymapOf(v)
        _, a := km.Aid[k]
        _, f := km.Fn[k]
        _, c := km.Cmd[k]
        if !a && !f && !c && !screen.KeyChordStarts(km, k) {
            return "as " + p + ": " + KeyMeaning(v, p)
        }
    }
    // (in the order a key press looks: a function given it, a command,
    // then its own function)
    f, ok := screen.KeymapOf(v).Fn[k]
    if _, c := screen.KeymapOf(v).Cmd[k]; !ok && !c {
        f, ok = screen.KeyBuiltin[k] // (its own)
    }
    if ok {
        return "function " + f + keyFuncNote(f)
    }
    if c, ok := screen.KeymapOf(v).Cmd[k]; ok {
        m := ""
        if x := screen.KeymapOf(v).Mode[k]; x != "" {
            m = x + " "
        }
        if sep, ok := screen.KeymapOf(v).Sep[k]; ok {
            return "commands, separated by " + sep + ": " + m + c
        }
        return "command " + m + c
    }
    if a, ok := screen.KeymapOf(v).Aid[k]; ok {
        if d := editor.KeysOf(v)[a]; d != nil {
            m := ""
            if d.Mode != "BEFORE" {
                m = d.Mode + " "
            }
            return editor.FName(a) + ": " + m + d.Str
        }
        switch a {
        case "PA1":
            return "PA1 (stops a macro)"
        case "CLEAR":
            return "CLEAR (forget typing, redraw)"
        }
        if strings.HasPrefix(a, "PF") {
            return editor.FName(a) + " (not set)"
        }
        return a
    }
    switch k {
    case "ESC":
        return keyEscNote
    case "MOUSE":
        return "the mouse"
    case "MOUSE1":
        return "place cursor; drag marks a block"
    case "A-MOUSE1", "C-MOUSE1", "C-A-MOUSE1":
        return "place cursor; drag marks a box block"
    case "WHEELUP":
        return "scroll up"
    case "WHEELDOWN":
        return "scroll down"
    case "WHEELLEFT":
        return "scroll left"
    case "WHEELRIGHT":
        return "scroll right"
    case "PASTE":
        return "the terminal's paste"
    case "UNKNOWN":
        return "a key the editor does not know: it sent " + keyBytes(screen.Kbd.Unknown)
    }
    if len(k) == 1 && k[0] >= 33 && k[0] < 128 {
        return "types " + k
    }
    if len(k) > 1 && k[0] >= 0xC2 {
        return "types a character"
    }
    return "nothing"
}

// wrapHanging is head and text as lines at most width wide, broken at
// blanks, the lines after the first under the text's start.
func wrapHanging(head, text string, width int) []string {
    ind := len(head)
    if width-ind < 20 {
        return []string{head + text}
    }
    var l []string
    line := head
    for _, w := range strings.Fields(text) {
        if len(line) > ind && len(line)+1+len(w) > width {
            l = append(l, line)
            line = strings.Repeat(" ", ind)
        }
        if len(line) > ind {
            line += " "
        }
        line += w
    }
    return append(l, line)
}
