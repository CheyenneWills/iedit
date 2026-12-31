package remote_test

import (
    "bufio"
    "fmt"
    "net"
    "os"
    "os/exec"
    "path/filepath"
    "strings"
    "testing"
    "time"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/remote"
    "iedit/internal/screen"
    "iedit/internal/testkit"
)

// fakeEditor listens at path and answers QUERY with roots and used.
func fakeEditor(t *testing.T, path string, used int64, roots ...string) {
    t.Helper()
    ln, err := net.Listen("unix", path)
    if err != nil {
        t.Fatal(err)
    }
    t.Cleanup(func() { ln.Close() })
    go func() {
        for {
            c, err := ln.Accept()
            if err != nil {
                return
            }
            r := bufio.NewReader(c)
            if l, _ := r.ReadString('\n'); l == "QUERY\n" {
                for _, x := range roots {
                    fmt.Fprintf(c, "ROOT %s\n", x)
                }
                fmt.Fprintf(c, "USED %d\nEND\n", used)
            }
            c.Close()
        }
    }()
}

// The editor for a file: the most recently used with a project holding
// it, else the most recently used of all; a socket no editor answers on
// is tidied away; none: iedit --remote starts an editor of its own.
func TestRemoteChoose(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Setenv("XDG_RUNTIME_DIR", d)
    dir, ok := remote.Dir()
    testkit.Check(t, "the directory, private", fmt.Sprint(ok, " ", dir), "true "+d+"/iedit")
    fi, _ := os.Stat(dir)
    testkit.Check(t, "... mode 700", fi.Mode().Perm(), os.FileMode(0o700))

    oldTTY := screen.TermHaveTTY
    screen.TermHaveTTY = func() bool { return true }
    _, found := remote.Client(screen.CliOpts{Remote: true, Specs: []editor.FileSpec{{Name: "x.txt"}}})
    screen.TermHaveTTY = oldTTY
    testkit.Check(t, "no editor running, in a terminal: one is started there", found, false)

    fakeEditor(t, dir+"/1.sock", 100, "/src/a", "/home/u")
    fakeEditor(t, dir+"/2.sock", 300, "/src/b")
    fakeEditor(t, dir+"/3.sock", 200, "/src/a")
    // (an editor that ended without tidying up)
    ln, _ := net.Listen("unix", dir+"/4.sock")
    ln.(*net.UnixListener).SetUnlinkOnClose(false)
    ln.Close()
    eds := remote.Editors(dir)
    var order []string
    for _, e := range eds {
        order = append(order, filepath.Base(e.Path))
    }
    testkit.Check(t, "the editors, most recently used first", strings.Join(order, " "), "2.sock 3.sock 1.sock")
    _, err := os.Stat(dir + "/4.sock")
    testkit.Check(t, "a dead editor's socket removed", os.IsNotExist(err), true)
    e, _ := remote.Choose(eds, "/src/a/main.go", "/src/a")
    testkit.Check(t, "a file in /src/a: the most recent editor with it open", filepath.Base(e.Path), "3.sock")
    e, _ = remote.Choose(eds, "/home/u/notes", "/home/u")
    testkit.Check(t, "... in /home/u", filepath.Base(e.Path), "1.sock")
    e, _ = remote.Choose(eds, "/src/ab/x", "/src/ab")
    testkit.Check(t, "/src/ab is not in /src/a: the most recent of all", filepath.Base(e.Path), "2.sock")
    e, _ = remote.Choose(eds, "/elsewhere/x", "/elsewhere")
    testkit.Check(t, "a file in no project: the most recent", filepath.Base(e.Path), "2.sock")
    // (the file's own project before a project that merely holds it --
    // an editor started in the home directory -- however recently used;
    // else the nearest holding it)
    home := remote.Editor{Path: "home.sock", Roots: []string{"/home/u"}}
    proj := remote.Editor{Path: "proj.sock", Roots: []string{"/home/u/src/p", "/tmp"}}
    sub := remote.Editor{Path: "sub.sock", Roots: []string{"/home/u/src"}}
    e, _ = remote.Choose([]remote.Editor{home, sub, proj}, "/home/u/src/p/x.go", "/home/u/src/p")
    testkit.Check(t, "its own project, though used least recently", e.Path, "proj.sock")
    e, _ = remote.Choose([]remote.Editor{home, sub, proj}, "/home/u/src/q/y.go", "/home/u/src/q")
    testkit.Check(t, "else the nearest project holding it", e.Path, "sub.sock")
    e, _ = remote.Choose([]remote.Editor{proj, home}, "/home/u/notes.txt", "/home/u")
    testkit.Check(t, "... the home directory's editor for a file there", e.Path, "home.sock")
}

// An editor's own listener: QUERY gives its projects; OPEN ... GO opens
// the files (at their places) when the main goroutine serves the queue;
// --wait is told DONE when they have left the ring; a bad request is
// refused.
func TestRemoteServe(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Setenv("XDG_RUNTIME_DIR", d+"/run")
    os.MkdirAll(d+"/run", 0o700)
    os.MkdirAll(d+"/proj/.git", 0o755)
    testkit.WriteFile(t, d+"/proj/a.txt", "one\ntwo\nthree\n")
    testkit.WriteFile(t, d+"/proj/b.txt", "b\n")
    t.Chdir(d + "/proj")
    v := editor.LoadFile("a.txt", false)
    oldScreens, oldCur := editor.Screens, screen.CurScr
    editor.Ring = []*editor.View{v}
    editor.Screens = []*editor.LScreen{{View: v}}
    screen.CurScr = 1
    remote.Listen()
    t.Cleanup(func() {
        remote.Shutdown()
        editor.Ring, screen.RingSwitch, screen.RingSwitchPos = nil, nil, nil
        editor.Screens, screen.CurScr = oldScreens, oldCur
    })
    testkit.Check(t, "listening", strings.HasSuffix(editor.Remote.Path, fmt.Sprintf("/%d.sock", os.Getpid())), true)

    eds := remote.Editors(d + "/run/iedit")
    testkit.Check(t, "it answers QUERY: its project (the git work tree)", fmt.Sprint(len(eds), " ", eds[0].Roots), "1 ["+d+"/proj]")

    rc, done := remote.Client(screen.CliOpts{Remote: true, Specs: []editor.FileSpec{{Name: d + "/proj/b.txt", Line: 1, Col: 1, HasPos: true}}})
    testkit.Check(t, "iedit --remote b.txt: taken", fmt.Sprint(rc, " ", done), "0 true")
    testkit.Check(t, "... queued", remote.Pending(), true)
    remote.Service(v)
    testkit.Check(t, "... opened (by its name relative to where the editor started)",
        fmt.Sprint(screen.RingSwitch != nil && screen.RingSwitch.Fname == "b.txt", " ", len(editor.Ring)), "true 2")

    // --wait: answered when the file has left the ring
    result := make(chan string, 1)
    go func() {
        rc, _ := remote.Client(screen.CliOpts{Remote: true, Wait: true, Specs: []editor.FileSpec{{Name: d + "/proj/a.txt"}}})
        result <- fmt.Sprint("returned ", rc)
    }()
    for i := 0; i < 200 && !remote.Pending(); i++ {
        time.Sleep(5 * time.Millisecond)
    }
    remote.Service(editor.Ring[1])
    select {
    case r := <-result:
        t.Errorf("--wait returned before the file was closed: %s", r)
    case <-time.After(100 * time.Millisecond):
    }
    commands.RingRemove(v)
    select {
    case r := <-result:
        testkit.Check(t, "--wait: returns once the file has left the ring", r, "returned 0")
    case <-time.After(2 * time.Second):
        t.Error("--wait did not return")
    }

    c, err := net.Dial("unix", editor.Remote.Path)
    if err != nil {
        t.Fatal(err)
    }
    c.Write([]byte("OPEN 1 1 not/absolute\n"))
    l, _ := bufio.NewReader(c).ReadString('\n')
    c.Close()
    testkit.Check(t, "a path not absolute is refused", l, "ERROR bad OPEN\n")
}

// With no terminal (and no editor running) a terminal is opened: chosen
// as $IEDIT_TERMINAL, $TERMINAL, xdg-terminal-exec, x-terminal-emulator
// (else none); each given the editor's command as it takes one.
func TestRemoteTerminalChoice(t *testing.T) {
    testkit.Ut(t)
    for _, c := range []struct{ t, want string }{
        {"xterm", "xterm -e iedit f"}, {"kitty", "kitty iedit f"}, {"foot", "foot iedit f"},
        {"gnome-terminal", "gnome-terminal -- iedit f"}, {"xfce4-terminal", "xfce4-terminal -x iedit f"},
        {"wezterm", "wezterm start -- iedit f"}, {"xdg-terminal-exec", "xdg-terminal-exec iedit f"},
        {"/usr/bin/konsole", "/usr/bin/konsole -e iedit f"}, {"myterm --class x --", "myterm --class x -- iedit f"},
        {"tilix -e", "tilix -e iedit f"},
    } {
        w, _ := screen.SplitDropWords(c.t)
        testkit.Check(t, "termCommand "+c.t, strings.Join(screen.TermCommand(w, []string{"iedit", "f"}), " "), c.want)
    }
    have := map[string]bool{}
    old := screen.TermLookPath
    screen.TermLookPath = func(f string) (string, error) {
        if have[f] {
            return "/usr/bin/" + f, nil
        }
        return "", os.ErrNotExist
    }
    t.Cleanup(func() { screen.TermLookPath = old })
    choose := func() string {
        c, from, ok := screen.TermChoose()
        return fmt.Sprint(ok, " ", strings.Join(c, " "), " (", from, ")")
    }
    t.Setenv("DISPLAY", ":0")
    t.Setenv("WAYLAND_DISPLAY", "")
    t.Setenv("IEDIT_TERMINAL", "")
    t.Setenv("TERMINAL", "")
    have["xterm"], have["kitty"] = true, true
    testkit.Check(t, "none of them (others on $PATH not looked for)", choose(), "false  (none found (set $TERMINAL, or $IEDIT_TERMINAL))")
    have["x-terminal-emulator"] = true
    testkit.Check(t, "x-terminal-emulator before", choose(), "true x-terminal-emulator (x-terminal-emulator)")
    have["xdg-terminal-exec"] = true
    testkit.Check(t, "xdg-terminal-exec before that", choose(), "true xdg-terminal-exec (xdg-terminal-exec)")
    have["alacritty"] = true
    t.Setenv("TERMINAL", "alacritty --class ed")
    testkit.Check(t, "$TERMINAL before that", choose(), "true alacritty --class ed ($TERMINAL)")
    t.Setenv("IEDIT_TERMINAL", "kitty")
    testkit.Check(t, "$IEDIT_TERMINAL first", choose(), "true kitty ($IEDIT_TERMINAL)")
    t.Setenv("IEDIT_TERMINAL", "nosuchterm")
    testkit.Check(t, "one named that is not there", choose(), "false  ($IEDIT_TERMINAL: nosuchterm not found)")
    t.Setenv("IEDIT_TERMINAL", "")
    t.Setenv("DISPLAY", "")
    testkit.Check(t, "no display: none", choose(), "false  (no display to open a terminal on)")
}

// The terminal opened runs the editor, in the file's project, with the
// options given; with --wait, iedit waits for the editor's DONE on a
// socket of its own (here a fake terminal says it).
func TestRemoteTerminalOpen(t *testing.T) {
    testkit.Ut(t)
    if _, err := exec.LookPath("python3"); err != nil {
        t.Skip("no python3 for the fake terminal")
    }
    d := t.TempDir()
    t.Setenv("XDG_RUNTIME_DIR", d)
    proj := d + "/proj"
    os.MkdirAll(proj+"/.git", 0o755)
    os.MkdirAll(proj+"/src", 0o755)
    testkit.WriteFile(t, proj+"/src/a.go", "x\n")
    log := d + "/log"
    fake := d + "/faketerm"
    os.WriteFile(fake, []byte(`#!/usr/bin/env python3
import os, socket, sys
with open(`+"\""+log+"\""+`, "a") as f:
    f.write(os.getcwd() + " | " + " ".join(sys.argv[1:]) + "\n")
p = os.environ.get("IEDIT_WAIT")
if p:
    with open(`+"\""+log+".wait\""+`, "w") as f:
        f.write(p)
    s = socket.socket(socket.AF_UNIX)
    s.connect(p)
    s.sendall(b"DONE\n")
    s.close()
`), 0o755)
    t.Setenv("IEDIT_TERMINAL", fake+" --")
    co := screen.CliOpts{Remote: true, Nosys: true, Ro: true}
    specs := []editor.FileSpec{{Name: proj + "/src/a.go", Line: 3, Col: 2, HasPos: true}}
    rc := screen.RemoteTerminal(co, specs)
    testkit.Check(t, "opened", rc, 0)
    var got string
    for i := 0; i < 100 && got == ""; i++ {
        b, _ := os.ReadFile(log)
        got = string(b)
        time.Sleep(20 * time.Millisecond)
    }
    self, _ := os.Executable()
    testkit.Check(t, "in the project, the editor with the options", strings.TrimSpace(got),
        proj+" | -- "+self+" -nosys -readonly -- "+proj+"/src/a.go:3:2")
    os.Remove(log)
    co.Wait = true
    testkit.Check(t, "--wait: until the editor says DONE", screen.RemoteTerminal(co, specs), 0)
    ms, _ := filepath.Glob(d + "/iedit/wait-*")
    testkit.Check(t, "... its socket gone", len(ms), 0)
    wp, _ := os.ReadFile(log + ".wait")
    testkit.Check(t, "... not an editor's NAME.sock (--remote asks those)", strings.HasSuffix(string(wp), ".wait"), true)
    screen.TermSpawnTimeout = 300 * time.Millisecond
    t.Cleanup(func() { screen.TermSpawnTimeout = 20 * time.Second })
    os.WriteFile(fake, []byte("#!/bin/sh\nexit 0\n"), 0o755)
    testkit.Check(t, "--wait, and no editor calls back: given up on", screen.RemoteTerminal(co, specs), 1)
}

// The editor in a terminal opened for --wait: its files are waited for
// by the iedit that opened it, which hears DONE when they have gone.
func TestRemoteWaitStart(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    p := d + "/w.sock"
    ln, err := net.Listen("unix", p)
    if err != nil {
        t.Fatal(err)
    }
    defer ln.Close()
    got := make(chan string, 1)
    go func() {
        c, err := ln.Accept()
        if err != nil {
            return
        }
        l, _ := bufio.NewReader(c).ReadString('\n')
        got <- l
    }()
    v := testkit.Aview(t, []string{"a"})
    editor.Ring = []*editor.View{v}
    t.Setenv("IEDIT_WAIT", p)
    screen.RemoteWaitStart()
    testkit.Check(t, "not passed on to what it runs", os.Getenv("IEDIT_WAIT"), "")
    testkit.Check(t, "its file waited for", len(editor.Remote.Waits[v.Fd]), 1)
    editor.Ring = nil
    remote.Closed(v.Fd)
    select {
    case l := <-got:
        testkit.Check(t, "closed: DONE", l, "DONE\n")
    case <-time.After(2 * time.Second):
        t.Fatal("no DONE")
    }
}
