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

package main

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
    "sync"
    "sync/atomic"
    "syscall"
    "time"
)

// remoteState is what iedit --remote's server keeps: the socket it
// listens on and its path, the main loop's wake-up when a request comes,
// when the editor was last used (unix nanoseconds); under mu, the
// requests waiting and the projects the editor has open (published by
// the main goroutine); the main goroutine's --wait requests, by file;
// the directory the editor started in; and remoteProject's answers, by
// directory.
type remoteState struct {
    ln   net.Listener
    path string
    wake chan struct{}
    used atomic.Int64

    mu    sync.Mutex
    queue []*remoteReq
    roots []string

    waits        map[*FData][]*remoteReq
    start        string
    projectCache map[string]string
}

var remote = remoteState{wake: make(chan struct{}, 1), waits: map[*FData][]*remoteReq{},
    projectCache: map[string]string{}}

// remoteReq is a request from iedit --remote.
type remoteReq struct {
    specs   []fileSpec
    wait    bool
    conn    net.Conn
    pending int // (the main goroutine's) files still in the ring, for --wait
}

// remoteDir is the directory of the editors' sockets: created private to
// the user if need be; it fails if it is not the user's alone.
func remoteDir() (string, bool) {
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

// remoteListen starts listening for iedit --remote (when the editor
// starts); nothing if the directory cannot be had.
func remoteListen() {
    remote.start, _ = os.Getwd()
    remote.used.Store(time.Now().UnixNano())
    remotePublish()
    d, ok := remoteDir()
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
    remote.ln, remote.path = ln, p
    go remoteAccept(ln)
}

// remoteAccept takes connections (a goroutine).
func remoteAccept(ln net.Listener) {
    defer crashGuard()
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
    defer crashGuard()
    r := bufio.NewReader(c)
    req := &remoteReq{conn: c}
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
            remote.mu.Lock()
            roots := append([]string(nil), remote.roots...)
            remote.mu.Unlock()
            var b strings.Builder
            for _, x := range roots {
                b.WriteString("ROOT " + x + "\n")
            }
            fmt.Fprintf(&b, "USED %d\nEND\n", remote.used.Load())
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
            req.specs = append(req.specs, fileSpec{name: f[2], line: ln, col: col, hasPos: ln > 0})
        case l == "WAIT":
            req.wait = true
        case l == "GO":
            if len(req.specs) == 0 {
                c.Write([]byte("ERROR no files\n"))
                c.Close()
                return
            }
            c.SetReadDeadline(time.Time{})
            c.Write([]byte("OK\n"))
            remote.mu.Lock()
            remote.queue = append(remote.queue, req)
            remote.mu.Unlock()
            select {
            case remote.wake <- struct{}{}:
            default:
            }
            if !req.wait {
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

// remotePending: are there requests to open files?
func remotePending() bool {
    remote.mu.Lock()
    defer remote.mu.Unlock()
    return len(remote.queue) > 0
}

// remoteService opens the files asked for (the main goroutine, after an
// attention): the first becomes the current file (ringSwitch).
func remoteService(v *View) {
    remote.mu.Lock()
    q := remote.queue
    remote.queue = nil
    remote.mu.Unlock()
    for _, req := range q {
        var specs []fileSpec
        for _, sp := range req.specs {
            // (shown as the editor's own names would be: relative to
            // where it started, when under it)
            if rel, err := filepath.Rel(remote.start, sp.name); err == nil && !strings.HasPrefix(rel, "..") {
                sp.name = rel
            }
            specs = append(specs, sp)
        }
        ringSwitch, ringSwitchPos = nil, nil
        openDroppedFiles(v, specs)
        if ringSwitch != nil {
            msgUTF8(ringSwitch, "Opened by iedit --remote")
            v = ringSwitch
        }
        if req.wait {
            for _, sp := range specs {
                if w := ringFind(sp.name); w != nil {
                    remote.waits[w.fd] = append(remote.waits[w.fd], req)
                    req.pending++
                }
            }
            if req.pending == 0 {
                remoteDone(req)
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
        defer crashGuard()
        exec.Command("tmux", "select-window", "-t", pane).Run()
        exec.Command("tmux", "select-pane", "-t", pane).Run()
    }()
}

// remoteClosed: file fd has left the ring -- the --wait requests for it
// are told when all their files have.
func remoteClosed(fd *FData) {
    for _, w := range ring {
        if w.fd == fd {
            return
        }
    }
    for _, req := range remote.waits[fd] {
        req.pending--
        if req.pending == 0 {
            remoteDone(req)
        }
    }
    delete(remote.waits, fd)
}

func remoteDone(req *remoteReq) {
    req.conn.Write([]byte("DONE\n"))
    req.conn.Close()
}

// remotePublish brings up to date what iedit --remote is told: the
// projects open, and when the editor was used (after each attention).
func remotePublish() {
    seen := map[string]bool{}
    var roots []string
    add := func(dir string) {
        r := remoteProject(dir)
        if r != "" && !seen[r] {
            seen[r] = true
            roots = append(roots, r)
        }
    }
    if remote.start != "" {
        add(remote.start)
    }
    for _, w := range ring {
        if !w.fd.memory {
            add(filepath.Dir(canonical(w.fname)))
        }
    }
    remote.mu.Lock()
    remote.roots = roots
    remote.mu.Unlock()
    remote.used.Store(time.Now().UnixNano())
}

// remoteProject is the project directory dir is in: the git work tree
// above it, else dir itself.
func remoteProject(dir string) string {
    if r, ok := remote.projectCache[dir]; ok {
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
    remote.projectCache[dir] = r
    return r
}

// remoteShutdown stops listening (when the editor ends); --wait requests
// see their connections close.
func remoteShutdown() {
    if remote.ln != nil {
        remote.ln.Close()
        os.Remove(remote.path)
        remote.ln = nil
    }
    for fd, reqs := range remote.waits {
        for _, req := range reqs {
            req.conn.Close()
        }
        delete(remote.waits, fd)
    }
}

// The client: iedit --remote

// remoteEditor is a running editor, as it answered QUERY.
type remoteEditor struct {
    path  string
    roots []string
    used  int64
}

// remoteEditors is the editors running, most recently used first.
func remoteEditors(dir string) []remoteEditor {
    ms, _ := filepath.Glob(filepath.Join(dir, "*.sock"))
    var out []remoteEditor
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
        e := remoteEditor{path: p}
        ok := false
        for {
            l, err := r.ReadString('\n')
            if err != nil {
                break
            }
            l = strings.TrimRight(l, "\n")
            if s, found := strings.CutPrefix(l, "ROOT "); found {
                e.roots = append(e.roots, s)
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

// remoteChoose is the editor for a file at path (eds most recently used
// first): the one with the file's own project open (proj: as
// remoteProject has it -- its git work tree, else its directory), else the one with the nearest project
// holding the file -- an editor started in the home directory holds
// everything, but less nearly -- else the most recently used.
func remoteChoose(eds []remoteEditor, path, proj string) (remoteEditor, bool) {
    if len(eds) == 0 {
        return remoteEditor{}, false
    }
    best, bestLen := -1, -1
    for i, e := range eds {
        for _, r := range e.roots {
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

// remoteClient is iedit --remote: the files sent to a running editor;
// false if there is none and there is a terminal (the editor is then
// started there, as usual).  With no terminal -- run by Sublime Merge,
// say -- a terminal window is opened with the editor in it
// (remote_term.go).
func remoteClient(co cliOpts) (int, bool) {
    if co.pick || len(co.specs) == 0 {
        fmt.Fprintln(os.Stderr, "iedit: --remote needs the files to open")
        return 2, true
    }
    var specs []fileSpec
    for _, sp := range co.specs {
        a, err := filepath.Abs(sp.name)
        if err != nil || strings.ContainsAny(a, "\n\r") {
            fmt.Fprintln(os.Stderr, "iedit: cannot be sent: "+sp.name)
            return 2, true
        }
        sp.name = a
        specs = append(specs, sp)
    }
    if rc, sent := remoteSend(co, specs); sent {
        return rc, true
    }
    if termHaveTTY() {
        return 0, false
    }
    return remoteTerminal(co, specs), true
}

// remoteSend sends the files specs to the editor for them, if one is
// running; false if none is.
func remoteSend(co cliOpts, specs []fileSpec) (int, bool) {
    dir, ok := remoteDir()
    if !ok {
        return 0, false
    }
    e, ok := remoteChoose(remoteEditors(dir), specs[0].name, remoteProject(filepath.Dir(specs[0].name)))
    if !ok {
        return 0, false
    }
    c, err := net.DialTimeout("unix", e.path, time.Second)
    if err != nil {
        return 0, false
    }
    defer c.Close()
    var b strings.Builder
    for _, sp := range specs {
        l, col := 0, 0
        if sp.hasPos {
            l, col = sp.line, sp.col
        }
        fmt.Fprintf(&b, "OPEN %d %d %s\n", l, col, sp.name)
    }
    if co.wait {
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
    if co.wait {
        // (until the files are closed, or the editor ends)
        c.SetDeadline(time.Time{})
        r.ReadString('\n')
    }
    return 0, true
}
