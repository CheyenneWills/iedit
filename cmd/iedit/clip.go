// The system clipboard.
//
// CLIPBOARD COPY and CUT keep what they take in the editor's own
// clipboard and hand it on; CLIPBOARD PASTE takes it back.  SET
// CLIPBOARD says where to:
//
//	AUTO      the system's clipboard through a program for it, if there
//	          is one that works, else the terminal's (OSC 52); paste
//	          from the system's, else the editor's own (the default)
//	SYSTEM    the system's only: an error if there is no program for it
//	TERMINAL  the terminal's (OSC 52): paste is the editor's own
//	INTERNAL  the editor's own only
//
// The programs, looked for in turn: wl-copy and wl-paste (Wayland),
// xclip or xsel (X), pbcopy and pbpaste (macOS), and tmux's paste buffer
// inside tmux; or those SET CLIPBOARD COMMAND names.  Text pasted that is
// what the editor copied last is pasted as the block it was (a box stays
// a box); other text ending with a new line is pasted as lines, the rest
// as a stream.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "bytes"
    "context"
    "errors"
    "os"
    "os/exec"
    "runtime"
    "strings"
    "syscall"
    "time"
)

var clipWait = 3 * time.Second // the most a clipboard program may take

var (
    clipMode                  = "AUTO"
    clipCopyCmd, clipPasteCmd string // SET CLIPBOARD COMMAND (run by sh -c)
)

// clipTool is a way to the system's clipboard: its name, and the
// programs (and arguments) that copy to it and paste from it.
type clipTool struct {
    name        string
    copy, paste []string
}

// clipSystem is the way to the system's clipboard, or nil if there is
// none.
func clipSystem() *clipTool {
    if clipCopyCmd != "" {
        return &clipTool{"COMMAND", []string{"sh", "-c", clipCopyCmd},
            []string{"sh", "-c", clipPasteCmd}}
    }
    have := func(p ...string) bool {
        for _, x := range p {
            if _, err := exec.LookPath(x); err != nil {
                return false
            }
        }
        return true
    }
    switch {
    case os.Getenv("WAYLAND_DISPLAY") != "" && have("wl-copy", "wl-paste"):
        return &clipTool{"wl-copy", []string{"wl-copy"}, []string{"wl-paste", "--no-newline"}}
    case os.Getenv("DISPLAY") != "" && have("xclip"):
        return &clipTool{"xclip", []string{"xclip", "-selection", "clipboard", "-in"},
            []string{"xclip", "-selection", "clipboard", "-out"}}
    case os.Getenv("DISPLAY") != "" && have("xsel"):
        return &clipTool{"xsel", []string{"xsel", "--clipboard", "--input"},
            []string{"xsel", "--clipboard", "--output"}}
    case runtime.GOOS == "darwin" && have("pbcopy", "pbpaste"):
        return &clipTool{"pbcopy", []string{"pbcopy"}, []string{"pbpaste"}}
    case os.Getenv("TMUX") != "" && have("tmux"):
        // (-w: on to the terminal's clipboard too, as tmux's
        // set-clipboard allows)
        return &clipTool{"tmux", []string{"tmux", "load-buffer", "-w", "-"},
            []string{"tmux", "save-buffer", "-"}}
    }
    return nil
}

// clipRun runs program p with s as its input; out: its output is wanted.
func clipRun(p []string, s string, out bool) (string, error) {
    ctx, cancel := context.WithTimeout(context.Background(), clipWait)
    defer cancel()
    c := exec.CommandContext(ctx, p[0], p[1:]...)
    c.Stdin = strings.NewReader(s)
    c.WaitDelay = time.Second
    // (a session of its own: xclip and wl-copy stay on to hold what was
    // copied, and must outlive the terminal and the editor)
    c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
    // (if it does not finish in time, what it started goes with it: it
    // leads its own process group)
    c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
    // (no pipe for its output unless wanted: xclip and wl-copy stay on
    // in the background, holding what was copied, and would keep it open)
    var o, e bytes.Buffer
    if out {
        c.Stdout = &o
        c.Stderr = &e
    }
    err := c.Run()
    if err != nil && e.Len() > 0 {
        err = errors.New(strings.TrimSpace(e.String()))
    }
    return o.String(), err
}

// clipToSystem hands lines to clipboard program t.
func clipToSystem(t *clipTool, lines []string) error {
    s := strings.Join(lines, "\n")
    _, err := clipRun(t.copy, s, false)
    if err != nil && t.name == "tmux" {
        // (a tmux before 3.2 has no -w)
        _, err = clipRun([]string{"tmux", "load-buffer", "-"}, s, false)
    }
    return err
}

// clipFromSystem is what clipboard program t has.
func clipFromSystem(t *clipTool) (string, error) {
    return clipRun(t.paste, "", true)
}

// clipPut keeps lines (a block of kind kind) in the editor's clipboard
// and hands them on as SET CLIPBOARD says; the message to give, and ok
// false if they could not be handed on as it says.
func clipPut(kind string, lines []string) (string, bool) {
    clipboard = &Clip{kind, lines}
    n := itoa(len(lines)) + " line(s) copied to the clipboard"
    switch clipMode {
    case "INTERNAL":
        return n + " (the editor's own)", true
    case "TERMINAL":
        osc52(lines)
        return n, true
    }
    t := clipSystem()
    if t == nil {
        if clipMode == "SYSTEM" {
            return "No program for the system's clipboard (the editor's own has it)", false
        }
        osc52(lines)
        return n, true
    }
    if err := clipToSystem(t, lines); err != nil {
        if clipMode == "SYSTEM" {
            return t.name + ": " + err.Error() + " (the editor's own clipboard has it)", false
        }
        osc52(lines)
    }
    return n, true
}

// clipTake is what to paste: the block kind and its lines (UTF-8), or
// ok false and why not.
func clipTake() (kind string, lines []string, why string, ok bool) {
    own := func() (string, []string, string, bool) {
        if clipboard == nil || clipboard.lines == nil {
            return "", nil, "The clipboard is empty", false
        }
        return clipboard.kind, clipboard.lines, "", true
    }
    if clipMode == "INTERNAL" || clipMode == "TERMINAL" {
        return own()
    }
    t := clipSystem()
    if t == nil {
        if clipMode == "SYSTEM" {
            return "", nil, "No program for the system's clipboard", false
        }
        return own()
    }
    s, err := clipFromSystem(t)
    if err != nil || s == "" {
        if clipMode == "SYSTEM" {
            if err == nil {
                return "", nil, "The clipboard is empty", false
            }
            return "", nil, t.name + ": " + err.Error(), false
        }
        return own()
    }
    k, l := clipLines(s)
    return k, l, "", true
}

// clipLines is text s from the system's clipboard as a block: the
// editor's last copy if it is that (as the block it was), else lines if
// it ends with a new line, else a stream.
func clipLines(s string) (string, []string) {
    s = strings.ReplaceAll(s, "\r\n", "\n")
    if c := clipboard; c != nil && c.lines != nil {
        own := strings.Join(c.lines, "\n")
        if s == own || strings.TrimSuffix(s, "\n") == own {
            return c.kind, c.lines
        }
    }
    if strings.HasSuffix(s, "\n") {
        return "LINE", strings.Split(strings.TrimSuffix(s, "\n"), "\n")
    }
    return "STREAM", strings.Split(s, "\n")
}

// setClipboard: CLIPboard AUTO|SYSTEM|TERMINAL|INTERNAL |
// CLIPboard COMMAND /copy/paste/ | CLIPboard COMMAND.
func setClipboard(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    w := upper(sc.UptoOrEnd(csBlank))
    switch {
    case w == "":
        return missingOperand(v)
    case abbrev(w, "COMMAND", 3):
        sc.Blanks()
        rest := sc.TabEnd()
        if trimBoth(rest) == "" {
            clipCopyCmd, clipPasteCmd = "", ""
            return succeed()
        }
        d := rest[:1]
        p := strings.Split(rest[1:], d)
        if len(p) < 2 || trimBoth(p[0]) == "" || trimBoth(p[1]) == "" ||
            len(p) > 3 || len(p) == 3 && trimBoth(p[2]) != "" {
            return badOperand(v, rest)
        }
        // (commands for the shell: UTF-8)
        clipCopyCmd, clipPasteCmd = toUTF8(v, trimBoth(p[0])), toUTF8(v, trimBoth(p[1]))
        return succeed()
    }
    if trimBoth(sc.TabEnd()) != "" {
        return badOperand(v, s)
    }
    for _, m := range []string{"AUTO", "SYSTEM", "TERMINAL", "INTERNAL"} {
        if abbrev(w, m, 1) {
            clipMode = m
            return succeed()
        }
    }
    return badOperand(v, s)
}

// qClipboard: QUERY CLIPBOARD -- the setting, and the program used.
func qClipboard(v *View, a string) (*QRes, bool) {
    how := "(no program: the terminal's)"
    if t := clipSystem(); t != nil {
        how = "(" + t.name + ")"
        if t.name == "COMMAND" {
            how = "(" + clipCopyCmd + " / " + clipPasteCmd + ")"
        }
    } else if clipMode == "SYSTEM" {
        how = "(no program)"
    }
    if clipMode == "INTERNAL" || clipMode == "TERMINAL" {
        return qr("CLIPBOARD", clipMode)
    }
    return qr("CLIPBOARD", clipMode, how)
}
