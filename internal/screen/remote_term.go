// Remote, with no terminal: iedit --remote run by a program that has no
// terminal (Sublime Merge, a desktop launcher), when no editor is
// running, opens a terminal window with IEDIT in it.
//
// The terminal is the first of (the usual ways of choosing one):
//
//	$IEDIT_TERMINAL      this editor's own choice
//	$TERMINAL            the user's terminal, as many programs take it
//	xdg-terminal-exec    the freedesktop.org default-terminal launcher
//	x-terminal-emulator  Debian's (and its kin's) default terminal
//
// With none of them, iedit says so and fails.  A terminal named (the
// first two) is a command, in shell quoting: the
// editor's command is put after it -- as that terminal wants it (--
// for gnome-terminal, -x for xfce4-terminal, nothing for kitty or foot,
// start -- for wezterm, else -e), unless the command already ends in -e,
// -x or --.
//
// With --wait, the editor in the new terminal is told where to say that
// its files have been closed ($IEDIT_WAIT, a socket of the waiting
// iedit's): it connects there once its files are read, and says DONE
// when they have left the ring, as a running editor does.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package screen

import (
    "bufio"
    "fmt"
    "net"
    "os"
    "os/exec"
    "path/filepath"
    "strconv"
    "strings"
    "syscall"
    "time"

    "golang.org/x/term"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

var (
    // (for the tests)
    TermLookPath     = exec.LookPath
    TermHaveTTY      = func() bool { return term.IsTerminal(0) }
    TermSpawnTimeout = 20 * time.Second
)

// TermChoose is the terminal to open, as a command, and where it came
// from; ok false (with why) if there is none.  $IEDIT_TERMINAL is taken
// with no display too (it may be tmux new-window, say); the others need
// one.
func TermChoose() (cmd []string, from string, ok bool) {
    named := func(spec, from string) ([]string, string, bool) {
        w, ok := SplitDropWords(strings.TrimSpace(spec))
        if !ok || len(w) == 0 || w[0] == "" {
            return nil, from + " is not a command", false
        }
        if _, err := TermLookPath(w[0]); err != nil {
            return nil, from + ": " + w[0] + " not found", false
        }
        return w, from, true
    }
    if s := os.Getenv("IEDIT_TERMINAL"); strings.TrimSpace(s) != "" {
        return named(s, "$IEDIT_TERMINAL")
    }
    if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
        return nil, "no display to open a terminal on", false
    }
    if s := os.Getenv("TERMINAL"); strings.TrimSpace(s) != "" {
        return named(s, "$TERMINAL")
    }
    for _, t := range []string{"xdg-terminal-exec", "x-terminal-emulator"} {
        if _, err := TermLookPath(t); err == nil {
            return []string{t}, t, true
        }
    }
    return nil, "none found (set $TERMINAL, or $IEDIT_TERMINAL)", false
}

// TermCommand is terminal command t running the command run: run put
// after it as that terminal takes a command to run.
func TermCommand(t, run []string) []string {
    out := append([]string(nil), t...)
    switch out[len(out)-1] {
    case "-e", "-x", "--":
        return append(out, run...)
    }
    switch filepath.Base(out[0]) {
    case "xdg-terminal-exec", "kitty", "foot":
        // (the command as it is)
    case "gnome-terminal", "kgx":
        out = append(out, "--")
    case "xfce4-terminal", "mate-terminal", "terminator":
        out = append(out, "-x")
    case "wezterm":
        out = append(out, "start", "--")
    default:
        out = append(out, "-e")
    }
    return append(out, run...)
}

// termEditorArgs is the editor's own command line, for the files specs
// (absolute paths) and the options in co.
func termEditorArgs(co CliOpts, specs []editor.FileSpec) []string {
    self, err := os.Executable()
    if err != nil {
        self = os.Args[0]
    }
    a := []string{self}
    if co.Prof != "" {
        p := co.Prof
        if utils.FileExists(p) {
            p, _ = filepath.Abs(p)
        }
        a = append(a, "-p", p)
    }
    if co.Noprof {
        a = append(a, "-noprof")
    }
    if co.Nosys {
        a = append(a, "-nosys")
    }
    if co.Ro {
        a = append(a, "-readonly")
    }
    a = append(a, "--")
    for _, sp := range specs {
        a = append(a, formatDropSpec(sp))
    }
    return a
}

// RemoteTerminal opens a terminal with the editor in it for the files
// specs (iedit --remote with no editor running and no terminal); with
// --wait, waits until the editor says they are closed (or ends).
func RemoteTerminal(co CliOpts, specs []editor.FileSpec) int {
    t, from, ok := TermChoose()
    if !ok {
        fmt.Fprintln(os.Stderr, "iedit: cannot open a terminal: "+from)
        return 1
    }
    run := TermCommand(t, termEditorArgs(co, specs))
    cmd := exec.Command(run[0], run[1:]...)
    // (in the first file's project, as if started there; apart from
    // this process, which may end first)
    cmd.Dir = RemoteProject(filepath.Dir(specs[0].Name))
    cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
    if !co.Wait {
        if err := cmd.Start(); err != nil {
            fmt.Fprintln(os.Stderr, "iedit: cannot start "+t[0]+": "+err.Error())
            return 1
        }
        cmd.Process.Release()
        return 0
    }
    // --wait: a socket for the new editor to say DONE on
    d, ok := RemoteDir()
    if !ok {
        fmt.Fprintln(os.Stderr, "iedit: no private directory for --wait")
        return 1
    }
    // (not NAME.sock: those are the editors', which --remote asks QUERY)
    p := filepath.Join(d, "wait-"+strconv.Itoa(os.Getpid())+".wait")
    os.Remove(p)
    old := syscall.Umask(0o077)
    ln, err := net.Listen("unix", p)
    syscall.Umask(old)
    if err != nil {
        fmt.Fprintln(os.Stderr, "iedit: cannot wait: "+err.Error())
        return 1
    }
    defer os.Remove(p)
    defer ln.Close()
    cmd.Env = append(os.Environ(), "IEDIT_WAIT="+p)
    if err := cmd.Start(); err != nil {
        fmt.Fprintln(os.Stderr, "iedit: cannot start "+t[0]+": "+err.Error())
        return 1
    }
    // (a terminal may hand its window to a server of its own and end at
    // once: the editor's call is what is waited for, for a while)
    go func() {
        defer editor.CrashGuard()
        cmd.Wait()
    }()
    got := make(chan net.Conn, 1)
    go func() {
        defer editor.CrashGuard()
        if c, err := ln.Accept(); err == nil {
            got <- c
        }
    }()
    select {
    case c := <-got:
        defer c.Close()
        bufio.NewReader(c).ReadString('\n') // (DONE, or the editor ended)
        return 0
    case <-time.After(TermSpawnTimeout):
        fmt.Fprintln(os.Stderr, "iedit: the editor did not start in "+t[0])
        return 1
    }
}

// RemoteWaitStart: in an editor started by remoteTerminal for --wait,
// the files just read are waited for by the iedit that started it.
func RemoteWaitStart() {
    p := os.Getenv("IEDIT_WAIT")
    if p == "" {
        return
    }
    os.Unsetenv("IEDIT_WAIT") // (not for the programs it runs)
    c, err := net.DialTimeout("unix", p, 2*time.Second)
    if err != nil {
        return
    }
    req := &editor.RemoteReq{Wait: true, Conn: c}
    seen := map[*editor.FData]bool{}
    for _, w := range editor.Ring {
        if !seen[w.Fd] {
            seen[w.Fd] = true
            req.Pending++
            editor.Remote.Waits[w.Fd] = append(editor.Remote.Waits[w.Fd], req)
        }
    }
    if req.Pending == 0 {
        RemoteDone(req)
    }
}
