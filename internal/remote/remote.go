// Remote: iedit --remote opens files in an IEDIT already running.
//
//	iedit --remote [--wait] [+line[:col]] file[:line[:col]] ...
//
// Each running editor listens on a socket of its own, private to its
// user: $XDG_RUNTIME_DIR/iedit/PID.sock (else a directory of the user's in
// the system's temporary directory).  iedit --remote asks each one which
// projects it has open -- the git work tree (else the directory) of each
// file in its ring, and of where it was started -- and when it was last
// used; the files go to the most recently used editor with a project
// holding the first file, else to the most recently used of all.  With
// no editor running, iedit --remote is an ordinary iedit -- or, with no
// terminal (run by Sublime Merge, say), it opens a terminal window with
// the editor in it (remote_term.go).
//
// The editor takes the request as IEDIT file:line:col would: the file is
// added to the ring (or switched to) and the cursor put there, once
// nothing typed is waiting to be entered.  Under tmux, the window and pane
// it runs in are selected; a terminal window cannot be brought forward
// otherwise.  With --wait, iedit --remote waits until the files have left
// the editor's ring (QUIT, FILE), as git wants of an editor.
//
// The protocol, one line each way at a time:
//
//	client sends             editor replies
//	QUERY                    ROOT dir ..., USED unix-nanoseconds, END
//	OPEN line col path       (nothing yet; line and col 0 if not given)
//	WAIT                     (nothing yet)
//	GO                       OK; with WAIT, later DONE (or the connection
//	                         closes when the editor ends)
//
// Author: Cheyenne Wills (AI assisted by Claude)

package remote

import (
    "bufio"
    "errors"
    "fmt"
    "net"
    "os"
    "os/exec"
    "path/filepath"
    "sort"
    "strconv"
    "strings"
    "syscall"
    "time"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

// Dir is the directory of the editors' sockets: created private to
// the user if need be; it fails if it is not the user's alone.
func Dir() (string, bool) {
    d := os.Getenv("XDG_RUNTIME_DIR")
    if d != "" {
        d = filepath.Join(d, "iedit")
    } else {
        d = filepath.Join(os.TempDir(), "iedit-"+strconv.Itoa(os.Getuid()))
    }
    os.MkdirAll(d, 0o700)
    fi, err := os.Lstat(d)
    if err != nil || !fi.IsDir() {
        return "", false
    }
    st, ok := fi.Sys().(*syscall.Stat_t)
    if !ok || int(st.Uid) != os.Getuid() || fi.Mode().Perm()&0o077 != 0 {
        return "", false
    }
    return d, true
}

// Listen starts listening for iedit --remote (when the editor
// starts); nothing if the directory cannot be had.
func Listen() {
    editor.Remote.Start, _ = os.Getwd()
    editor.Remote.Used.Store(time.Now().UnixNano())
    Publish()
    d, ok := Dir()
    if !ok {
        return
    }
    p := filepath.Join(d, strconv.Itoa(os.Getpid())+".sock")
    os.Remove(p)
    old := syscall.Umask(0o077)
    ln, err := net.Listen("unix", p)
    syscall.Umask(old)
    if err != nil {
        return
    }
    editor.Remote.Ln, editor.Remote.Path = ln, p
    go remoteAccept(ln)
}

// remoteAccept takes connections (a goroutine).
func remoteAccept(ln net.Listener) {
    defer editor.CrashGuard()
    for {
        c, err := ln.Accept()
        if err != nil {
            return
        }
        go remoteServe(c)
    }
}

// remoteServe answers one connection (a goroutine).
func remoteServe(c net.Conn) {
    defer editor.CrashGuard()
    r := bufio.NewReader(c)
    req := &editor.RemoteReq{Conn: c}
    for {
        c.SetReadDeadline(time.Now().Add(10 * time.Second))
        l, err := r.ReadString('\n')
        if err != nil {
            c.Close()
            return
        }
        l = strings.TrimRight(l, "\r\n")
        switch {
        case l == "QUERY":
            editor.Remote.Mu.Lock()
            roots := append([]string(nil), editor.Remote.Roots...)
            editor.Remote.Mu.Unlock()
            var b strings.Builder
            for _, x := range roots {
                b.WriteString("ROOT " + x + "\n")
            }
            fmt.Fprintf(&b, "USED %d\nEND\n", editor.Remote.Used.Load())
            c.Write([]byte(b.String()))
        case strings.HasPrefix(l, "OPEN "):
            f := strings.SplitN(l[5:], " ", 3)
            if len(f) != 3 || !filepath.IsAbs(f[2]) {
                c.Write([]byte("ERROR bad OPEN\n"))
                c.Close()
                return
            }
            ln, _ := strconv.Atoi(f[0])
            col, _ := strconv.Atoi(f[1])
            req.Specs = append(req.Specs, editor.FileSpec{Name: f[2], Line: ln, Col: col, HasPos: ln > 0})
        case l == "WAIT":
            req.Wait = true
        case l == "GO":
            if len(req.Specs) == 0 {
                c.Write([]byte("ERROR no files\n"))
                c.Close()
                return
            }
            c.SetReadDeadline(time.Time{})
            c.Write([]byte("OK\n"))
            editor.Remote.Mu.Lock()
            editor.Remote.Queue = append(editor.Remote.Queue, req)
            editor.Remote.Mu.Unlock()
            select {
            case editor.Remote.Wake <- struct{}{}:
            default:
            }
            if !req.Wait {
                c.Close()
            }
            return
        default:
            c.Write([]byte("ERROR " + l + "\n"))
            c.Close()
            return
        }
    }
}

// Pending: are there requests to open files?
func Pending() bool {
    editor.Remote.Mu.Lock()
    defer editor.Remote.Mu.Unlock()
    return len(editor.Remote.Queue) > 0
}

// Service opens the files asked for (the main goroutine, after an
// attention): the first becomes the current file (ringSwitch).
func Service(v *editor.View) {
    editor.Remote.Mu.Lock()
    q := editor.Remote.Queue
    editor.Remote.Queue = nil
    editor.Remote.Mu.Unlock()
    for _, req := range q {
        var specs []editor.FileSpec
        for _, sp := range req.Specs {
            // (shown as the editor's own names would be: relative to
            // where it started, when under it)
            if rel, err := filepath.Rel(editor.Remote.Start, sp.Name); err == nil && !utils.RelOutside(rel) {
                sp.Name = rel
            }
            specs = append(specs, sp)
        }
        screen.RingSwitch, screen.RingSwitchPos = nil, nil
        screen.OpenDroppedFiles(v, specs)
        if screen.RingSwitch != nil {
            editor.MsgUTF8(screen.RingSwitch, "Opened by iedit --remote")
            v = screen.RingSwitch
        }
        if req.Wait {
            for _, sp := range specs {
                if w := editor.RingFind(sp.Name); w != nil {
                    editor.Remote.Waits[w.Fd] = append(editor.Remote.Waits[w.Fd], req)
                    req.Pending++
                }
            }
            if req.Pending == 0 {
                Done(req)
            }
        }
    }
    remoteRaise()
}

// remoteRaise: under tmux, the window and pane the editor runs in are
// selected (a terminal's own window cannot be brought forward).
func remoteRaise() {
    pane := os.Getenv("TMUX_PANE")
    if os.Getenv("TMUX") == "" || pane == "" {
        return
    }
    go func() {
        defer editor.CrashGuard()
        exec.Command("tmux", "select-window", "-t", pane).Run()
        exec.Command("tmux", "select-pane", "-t", pane).Run()
    }()
}

// Closed: file fd has left the ring -- the --wait requests for it
// are told when all their files have.
func Closed(fd *editor.FData) {
    for _, w := range editor.Ring {
        if w.Fd == fd {
            return
        }
    }
    for _, req := range editor.Remote.Waits[fd] {
        req.Pending--
        if req.Pending == 0 {
            Done(req)
        }
    }
    delete(editor.Remote.Waits, fd)
}

func Done(req *editor.RemoteReq) {
    req.Conn.Write([]byte("DONE\n"))
    req.Conn.Close()
}

// Publish brings up to date what iedit --remote is told: the
// projects open, and when the editor was used (after each attention).
func Publish() {
    seen := map[string]bool{}
    var roots []string
    add := func(dir string) {
        r := Project(dir)
        if r != "" && !seen[r] {
            seen[r] = true
            roots = append(roots, r)
        }
    }
    if editor.Remote.Start != "" {
        add(editor.Remote.Start)
    }
    for _, w := range editor.Ring {
        if !w.Fd.Memory {
            add(filepath.Dir(editor.Canonical(w.Fname)))
        }
    }
    editor.Remote.Mu.Lock()
    editor.Remote.Roots = roots
    editor.Remote.Mu.Unlock()
    editor.Remote.Used.Store(time.Now().UnixNano())
}

// Project is the project directory dir is in: the git work tree
// above it, else dir itself.
func Project(dir string) string {
    if r, ok := editor.Remote.ProjectCache[dir]; ok {
        return r
    }
    r := dir
    for d := dir; ; d = filepath.Dir(d) {
        if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
            r = d
            break
        }
        if d == filepath.Dir(d) {
            break
        }
    }
    editor.Remote.ProjectCache[dir] = r
    return r
}

// Shutdown stops listening (when the editor ends); --wait requests
// see their connections close.
func Shutdown() {
    if editor.Remote.Ln != nil {
        editor.Remote.Ln.Close()
        os.Remove(editor.Remote.Path)
        editor.Remote.Ln = nil
    }
    for fd, reqs := range editor.Remote.Waits {
        for _, req := range reqs {
            req.Conn.Close()
        }
        delete(editor.Remote.Waits, fd)
    }
}

// The client: iedit --remote

// Editor is a running editor, as it answered QUERY.
type Editor struct {
    Path  string
    Roots []string
    used  int64
}

// Editors is the editors running, most recently used first.
func Editors(dir string) []Editor {
    ms, _ := filepath.Glob(filepath.Join(dir, "*.sock"))
    var out []Editor
    for _, p := range ms {
        c, err := net.DialTimeout("unix", p, time.Second)
        if err != nil {
            // (an editor that ended without tidying up: its socket goes)
            if errors.Is(err, syscall.ECONNREFUSED) {
                os.Remove(p)
            }
            continue
        }
        c.SetDeadline(time.Now().Add(2 * time.Second))
        c.Write([]byte("QUERY\n"))
        r := bufio.NewReader(c)
        e := Editor{Path: p}
        ok := false
        for {
            l, err := r.ReadString('\n')
            if err != nil {
                break
            }
            l = strings.TrimRight(l, "\n")
            if s, found := strings.CutPrefix(l, "ROOT "); found {
                e.Roots = append(e.Roots, s)
            } else if s, found := strings.CutPrefix(l, "USED "); found {
                e.used, _ = strconv.ParseInt(s, 10, 64)
            } else if l == "END" {
                ok = true
                break
            }
        }
        c.Close()
        if ok {
            out = append(out, e)
        }
    }
    sort.SliceStable(out, func(i, j int) bool { return out[i].used > out[j].used })
    return out
}

// Choose is the editor for a file at path (eds most recently used
// first): the one with the file's own project open (proj: as
// remoteProject has it -- its git work tree, else its directory), else the one with the nearest project
// holding the file -- an editor started in the home directory holds
// everything, but less nearly -- else the most recently used.
func Choose(eds []Editor, path, proj string) (Editor, bool) {
    if len(eds) == 0 {
        return Editor{}, false
    }
    best, bestLen := -1, -1
    for i, e := range eds {
        for _, r := range e.Roots {
            n := -1
            if r == proj {
                n = 1 << 30 // (its very project)
            } else if path == r || strings.HasPrefix(path, strings.TrimSuffix(r, "/")+"/") {
                n = len(r)
            }
            if n > bestLen {
                best, bestLen = i, n
            }
        }
    }
    if best >= 0 {
        return eds[best], true
    }
    return eds[0], true
}

// Client is iedit --remote: the files sent to a running editor;
// false if there is none and there is a terminal (the editor is then
// started there, as usual).  With no terminal -- run by Sublime Merge,
// say -- a terminal window is opened with the editor in it
// (remote_term.go).
func Client(co screen.CliOpts) (int, bool) {
    if co.Pick || len(co.Specs) == 0 {
        fmt.Fprintln(os.Stderr, "iedit: --remote needs the files to open")
        return 2, true
    }
    var specs []editor.FileSpec
    for _, sp := range co.Specs {
        a, err := filepath.Abs(sp.Name)
        if err != nil || strings.ContainsAny(a, "\n\r") {
            fmt.Fprintln(os.Stderr, "iedit: cannot be sent: "+sp.Name)
            return 2, true
        }
        sp.Name = a
        specs = append(specs, sp)
    }
    if rc, sent := remoteSend(co, specs); sent {
        return rc, true
    }
    if screen.TermHaveTTY() {
        return 0, false
    }
    return screen.RemoteTerminal(co, specs), true
}

// remoteSend sends the files specs to the editor for them, if one is
// running; false if none is.
func remoteSend(co screen.CliOpts, specs []editor.FileSpec) (int, bool) {
    dir, ok := Dir()
    if !ok {
        return 0, false
    }
    e, ok := Choose(Editors(dir), specs[0].Name, Project(filepath.Dir(specs[0].Name)))
    if !ok {
        return 0, false
    }
    c, err := net.DialTimeout("unix", e.Path, time.Second)
    if err != nil {
        return 0, false
    }
    defer c.Close()
    var b strings.Builder
    for _, sp := range specs {
        l, col := 0, 0
        if sp.HasPos {
            l, col = sp.Line, sp.Col
        }
        fmt.Fprintf(&b, "OPEN %d %d %s\n", l, col, sp.Name)
    }
    if co.Wait {
        b.WriteString("WAIT\n")
    }
    b.WriteString("GO\n")
    c.SetDeadline(time.Now().Add(5 * time.Second))
    if _, err := c.Write([]byte(b.String())); err != nil {
        return 0, false
    }
    r := bufio.NewReader(c)
    l, err := r.ReadString('\n')
    if err != nil || strings.TrimSpace(l) != "OK" {
        fmt.Fprintln(os.Stderr, "iedit: the editor did not take the files: "+strings.TrimSpace(l))
        return 1, true
    }
    if co.Wait {
        // (until the files are closed, or the editor ends)
        c.SetDeadline(time.Time{})
        r.ReadString('\n')
    }
    return 0, true
}

func init() { commands.RemoteClosed = Closed }

func init() { screen.RemoteDir = Dir }

func init() { screen.RemoteDone = Done }

func init() { screen.RemoteProject = Project }

func init() { editor.RemoteShutdown = Shutdown }
