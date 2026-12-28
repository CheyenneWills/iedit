// SHELL -TERMINAL: a command's output shown as it comes, in
// a file kept in memory (as IEDIT name (MEMORY) makes one), read-only,
// while the editor goes on as usual.
//
//	SHELL -TERMINAL command    run it; its output in the file !command
//	SHELL -STOP                stop the command of the file shown
//
// The command runs ($SHELL -c) in a pseudo-terminal of its own -- so
// that it writes a line at a time, and in color, as in a terminal --
// with no input (pty_linux.go; elsewhere, for now, a pipe).  Its colors
// (SGR: ESC [ ... m) are kept: 8, 16, 256 and RGB, bold, underline,
// reverse ...; a carriage return goes back to the line's start (a
// progress line overwrites itself), ESC [ K erases to its end and
// ESC [ 2 K all of it, ESC [ n G goes to column n, and any other escape
// sequence is left out.  A view whose
// current line was the last follows the output; a row at its bottom
// says the command is running, or how it ended.  QUIT on the file stops
// the command, as does leaving the editor.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "fmt"
    "os"
    "os/exec"
    "strconv"
    "strings"
    "sync"
    "syscall"
    "time"
    "unicode/utf8"
)

const (
    OUT_MAX   = 200000 // lines kept of one command's output
    OUT_EVERY = 50     // ms between showing more of it
)

// outJob is a command running (or run) for SHELL -TERMINAL.
type outJob struct {
    fd      *FData
    command string
    cmd     *exec.Cmd

    mu      sync.Mutex
    lines   []outLine // finished lines not yet put in the file
    partial *outLine  // the line still being written (nil: none)
    dirty   bool      // partial changed
    ended   bool
    rc      int
    cut     bool // OUT_MAX reached

    shownPartial bool // (the main goroutine's) the file's last line is partial
    told         bool // its end has been said
    count        int  // lines put in the file
}

// outLine is a line of output: its text (UTF-8) and its colors, a run
// for each column (rune) as SGR parameters ("": the file's own).
type outLine struct {
    text  []rune
    attrs []string
}

var (
    outJobs = map[*FData]*outJob{}
    outWake = make(chan struct{}, 1)

    outPokeMu    sync.Mutex
    outPokeLast  time.Time
    outPokeTimer *time.Timer
)

// cmdShellTerminal: SHELL -TERMINAL command (or !command).
func cmdShellTerminal(v *View, command string) (string, bool) {
    if command == "" {
        return emsg(v, "SHELL -TERMINAL needs a command")
    }
    // (run in a command's output: this one's output goes on after it)
    if outFile(v) {
        return outAppend(v, command)
    }
    // (the file !command, kept in memory: IEDIT switches to it, a new
    // one or the one there)
    ringSwitch = nil
    if r, ok := command0(v, "IEDIT "+fileidQuote("!"+command)+" (MEMORY"); !ok {
        return r, ok
    }
    w := ringSwitch
    if w == nil || !w.fd.memory {
        return emsg(v, "SHELL -TERMINAL: cannot make the file !"+command)
    }
    // (the same command again: started again, in the same file)
    if j := outJobs[w.fd]; j != nil {
        j.stop()
        delete(outJobs, w.fd)
    }
    w.fd.lines = nil
    for _, x := range w.fd.views {
        x.cur = 0
    }
    w.fd.readonly = true
    // (its own colors, not a grammar's: !make.sh is not a shell script)
    command0(w, "SET SYNTAX OFF")
    j := &outJob{fd: w.fd, command: toUTF8(v, command)}
    if err := j.start(); err != nil {
        j.ended, j.rc = true, 127
        j.lines = append(j.lines, outText("cannot run it: "+err.Error()))
    }
    outJobs[w.fd] = j
    outStatus(j)
    return succeed()
}

// outFile: is v's file a command's output (SHELL -TERMINAL's file)?
func outFile(v *View) bool {
    if outJobs[v.fd] != nil {
        return true
    }
    return v.fd.memory && strings.HasPrefix(v.fname, "!")
}

// outAppend runs command with its output put after what output file v
// already holds (a command still running there is stopped first), under
// a line naming it: !command.
func outAppend(v *View, command string) (string, bool) {
    fd := v.fd
    if j := outJobs[fd]; j != nil {
        j.stop()
        delete(outJobs, fd)
    }
    fd.readonly = true
    j := &outJob{fd: fd, command: toUTF8(v, command)}
    j.lines = append(j.lines, outText("!"+j.command))
    if err := j.start(); err != nil {
        j.ended, j.rc = true, 127
        j.lines = append(j.lines, outText("cannot run it: "+err.Error()))
    }
    outJobs[fd] = j
    outStatus(j)
    return succeed()
}

// command0 runs editor command s for view v (as a macro would).
func command0(v *View, s string) (string, bool) { return command(v, s, false, "COMMAND") }

// cmdShellStop: SHELL -STOP: the command of the file shown stopped.
func cmdShellStop(v *View) (string, bool) {
    j := outJobs[v.fd]
    if j == nil {
        return emsg(v, "SHELL -STOP: this file is not a command's output")
    }
    j.mu.Lock()
    ended := j.ended
    j.mu.Unlock()
    if ended {
        return emsg(v, "SHELL -STOP: it has ended")
    }
    j.stop()
    return succeed()
}

// start starts the command in a pseudo-terminal (else with pipes).
func (j *outJob) start() error {
    sh := os.Getenv("SHELL")
    if sh == "" {
        sh = "/bin/sh"
    }
    c := exec.Command(sh, "-c", j.command)
    devnull, err := os.Open(os.DevNull)
    if err != nil {
        return err
    }
    defer devnull.Close()
    c.Stdin = devnull
    // (as wide as the file area, and as tall as the screen)
    cols, rows := imax(20, scr.cols-7), imax(24, scr.rows)
    c.Env = append(os.Environ(), "COLUMNS="+strconv.Itoa(cols), "LINES="+strconv.Itoa(rows))
    master, slave, err := ptyOpen(cols, rows)
    var r *os.File
    if err == nil {
        c.Stdout, c.Stderr = slave, slave
        c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 1}
        r = master
    } else {
        pr, pw, err := os.Pipe()
        if err != nil {
            return err
        }
        c.Stdout, c.Stderr = pw, pw
        c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
        r, slave = pr, pw
    }
    if err := c.Start(); err != nil {
        r.Close()
        slave.Close()
        return err
    }
    slave.Close() // (the command's alone now: its end is the output's)
    j.cmd = c
    go j.read(r)
    return nil
}

// stop stops the command (its process group): TERM, then KILL.
func (j *outJob) stop() {
    if j.cmd == nil || j.cmd.Process == nil {
        return
    }
    pid := j.cmd.Process.Pid
    syscall.Kill(-pid, syscall.SIGTERM)
    go func() {
        defer crashGuard()
        time.Sleep(2 * time.Second)
        j.mu.Lock()
        ended := j.ended
        j.mu.Unlock()
        if !ended {
            syscall.Kill(-pid, syscall.SIGKILL)
        }
    }()
}

// read reads the command's output (a goroutine) into lines, until it
// ends; then waits for its return code.
func (j *outJob) read(r *os.File) {
    defer crashGuard()
    p := &outParser{}
    buf := make([]byte, 8192)
    for {
        n, err := r.Read(buf)
        if n > 0 {
            p.feed(buf[:n])
            j.mu.Lock()
            if !j.cut {
                j.lines = append(j.lines, p.done...)
                if j.count+len(j.lines) > OUT_MAX {
                    j.lines = j.lines[:imax(0, OUT_MAX-j.count)]
                    j.cut = true
                }
            }
            p.done = nil
            j.partial, j.dirty = p.snapshot(), true
            j.mu.Unlock()
            outPokeSoon()
        }
        if err != nil {
            break
        }
    }
    r.Close()
    rc := 0
    if err := j.cmd.Wait(); err != nil {
        if ee, ok := err.(*exec.ExitError); ok {
            rc = ee.ExitCode()
            if st, ok := ee.Sys().(syscall.WaitStatus); ok && st.Signaled() {
                rc = 128 + int(st.Signal())
            }
        } else {
            rc = 127
        }
    }
    p.finish()
    j.mu.Lock()
    if !j.cut {
        j.lines = append(j.lines, p.done...)
    }
    j.partial, j.dirty = nil, true
    j.ended, j.rc = true, rc
    j.mu.Unlock()
    outPoke()
}

// outPokeSoon wakes the editor to show more output: at once, or (if it
// was woken less than OUT_EVERY ago) when that much time has gone by --
// not more often, however fast the output comes.
func outPokeSoon() {
    outPokeMu.Lock()
    defer outPokeMu.Unlock()
    if outPokeTimer != nil {
        return // (one is on its way)
    }
    wait := OUT_EVERY*time.Millisecond - time.Since(outPokeLast)
    if wait <= 0 {
        outPokeLast = time.Now()
        outPoke()
        return
    }
    outPokeTimer = time.AfterFunc(wait, func() {
        defer crashGuard()
        outPokeMu.Lock()
        outPokeTimer = nil
        outPokeLast = time.Now()
        outPokeMu.Unlock()
        outPoke()
    })
}

// outPoke wakes the editor to show more output.
func outPoke() {
    select {
    case outWake <- struct{}{}:
    default:
    }
}

// outPending: is there output not yet shown?
func outPending() bool {
    for _, j := range outJobs {
        j.mu.Lock()
        d := len(j.lines) > 0 || j.dirty || j.ended && !j.told
        j.mu.Unlock()
        if d {
            return true
        }
    }
    return false
}

// outService puts the output that has come into the files (the main
// goroutine).
func outService() {
    for _, j := range outJobs {
        j.mu.Lock()
        lines, partial, dirty, ended, rc, cut := j.lines, j.partial, j.dirty, j.ended, j.rc, j.cut
        j.lines, j.dirty = nil, false
        j.mu.Unlock()
        if len(lines) == 0 && !dirty && (!ended || j.told) {
            continue
        }
        fd := j.fd
        // (views at the last line follow the output)
        old := len(fd.lines)
        follow := map[*View]bool{}
        for _, w := range fd.views {
            follow[w] = w.cur >= old || old == 0
        }
        if j.shownPartial && len(fd.lines) > 0 {
            fd.lines = fd.lines[:len(fd.lines)-1]
            j.shownPartial = false
        }
        for _, l := range lines {
            fd.lines = append(fd.lines, outRecord(fd, l))
        }
        j.count += len(lines)
        if partial != nil && len(partial.text) > 0 {
            fd.lines = append(fd.lines, outRecord(fd, *partial))
            j.shownPartial = true
        }
        n := len(fd.lines)
        for _, w := range fd.views {
            if follow[w] {
                w.cur = n
            } else if w.cur > n {
                w.cur = n
            }
        }
        if ended && !j.told {
            j.told = true
            if cut {
                fd.lines = append(fd.lines, outRecord(fd, outText(fmt.Sprintf("(output cut at %d lines)", OUT_MAX))))
            }
            v := curView()
            if rc != 0 {
                msg(v, "!"+fromUTF8Or(v, j.command)+": ended, RC="+itoa(rc))
            } else if v.fd != fd {
                msg(v, "!"+fromUTF8Or(v, j.command)+": ended")
            }
        }
        outStatus(j)
    }
}

// outRecord is line l of output as a line of file fd: its text in the
// file's characters, its colors as runs over its columns.
func outRecord(fd *FData, l outLine) *Line {
    v := fd.views[0]
    var b strings.Builder
    var runs []Run
    i := 0
    for i < len(l.text) {
        k := i
        for k < len(l.text) && l.attrs[k] == l.attrs[i] {
            k++
        }
        from := b.Len() + 1
        b.WriteString(fromUTF8Or(v, string(l.text[i:k])))
        if a := l.attrs[i]; a != "" {
            runs = append(runs, Run{from, b.Len() + 1 - from, a})
        }
        i = k
    }
    return &Line{text: b.String(), sel: v.dispLo, out: runs}
}

// outText is plain text as a line of output.
func outText(s string) outLine {
    r := []rune(s)
    return outLine{text: r, attrs: make([]string, len(r))}
}

// outStatus shows on a row at the bottom of each view of the output's
// file whether the command is running, or how it ended.
func outStatus(j *outJob) {
    j.mu.Lock()
    ended, rc := j.ended, j.rc
    j.mu.Unlock()
    for _, w := range j.fd.views {
        t := "running: " + j.command + "   (SHELL -STOP stops it)"
        if ended {
            t = "ended, RC=" + itoa(rc) + ": " + j.command
        }
        w.reserved["-3"] = Reserved{color("DEFAULT", "REVVIDEO", false), fromUTF8Or(w, t)}
    }
}

// outRuns is the output's colors on the part of line l a field shows.
func outRuns(v *View, l, col, ln int) []Run {
    if l < 1 || l > v.nl() {
        return nil
    }
    var out []Run
    for _, r := range v.ln(l).out {
        a, b := imax(r.off, col), imin(r.off+r.n, col+ln)
        if a < b {
            out = append(out, Run{a - col + 1, b - a, r.attr})
        }
    }
    return out
}

// outClosed: file fd has left the ring: its command stopped.
func outClosed(fd *FData) {
    if j := outJobs[fd]; j != nil {
        j.stop()
        delete(outJobs, fd)
    }
}

// outShutdown stops every command (when the editor ends).
func outShutdown() {
    for fd, j := range outJobs {
        j.stop()
        delete(outJobs, fd)
    }
}

// outParser makes lines of what a command writes, as a terminal would
// show them (a line at a time).
type outParser struct {
    cur  outLine
    col  int
    sgr  sgrState
    rest []byte    // the start of a character or escape sequence
    done []outLine // the lines finished
}

// feed takes bytes b of a command's output: lines ended, carriage returns
// and ESC [ K obeyed, colors (SGR) kept, other escape sequences left out;
// a sequence cut off at the end kept for the next bytes.
func (p *outParser) feed(b []byte) {
    b = append(p.rest, b...)
    p.rest = nil
    for i := 0; i < len(b); {
        c := b[i]
        switch {
        case c == 0x1b:
            n, ok := p.escape(b[i:])
            if !ok {
                p.rest = append([]byte(nil), b[i:]...)
                return
            }
            i += n
            continue
        case c == '\n':
            p.newline()
        case c == '\r':
            p.col = 0
        case c == '\b':
            p.col = imax(0, p.col-1)
        case c == '\t':
            for {
                p.put(' ')
                if p.col%8 == 0 {
                    break
                }
            }
        case c < 0x20 || c == 0x7f:
            // (other controls: nothing)
        case c < 0x80:
            p.put(rune(c))
        default:
            if !utf8.FullRune(b[i:]) {
                p.rest = append([]byte(nil), b[i:]...)
                return
            }
            r, n := utf8.DecodeRune(b[i:])
            p.put(r)
            i += n
            continue
        }
        i++
    }
}

// put writes r at the column, over what is there (as a terminal does
// after a carriage return).
func (p *outParser) put(r rune) {
    a := p.sgr.attr()
    if p.col < len(p.cur.text) {
        p.cur.text[p.col], p.cur.attrs[p.col] = r, a
    } else {
        for len(p.cur.text) < p.col {
            p.cur.text = append(p.cur.text, ' ')
            p.cur.attrs = append(p.cur.attrs, "")
        }
        p.cur.text = append(p.cur.text, r)
        p.cur.attrs = append(p.cur.attrs, a)
    }
    p.col++
}

func (p *outParser) newline() {
    p.done = append(p.done, p.cur)
    p.cur, p.col = outLine{}, 0
}

// finish ends the last line, if it has anything.
func (p *outParser) finish() {
    if len(p.cur.text) > 0 {
        p.newline()
    }
}

// snapshot is a copy of the line being written (nil if it is empty).
func (p *outParser) snapshot() *outLine {
    if len(p.cur.text) == 0 {
        return nil
    }
    return &outLine{text: append([]rune(nil), p.cur.text...), attrs: append([]string(nil), p.cur.attrs...)}
}

// escape takes the escape sequence at the start of b: its length; ok
// false if b holds only the start of it.
func (p *outParser) escape(b []byte) (int, bool) {
    if len(b) < 2 {
        return 0, false
    }
    switch b[1] {
    case '[': // CSI: parameters, then a final byte
        for k := 2; k < len(b); k++ {
            if b[k] >= 0x40 && b[k] <= 0x7e {
                params := string(b[2:k])
                switch b[k] {
                case 'm':
                    p.sgr.apply(params)
                case 'K': // (erase: 0 to the end of the line, 2 all of it; 1 let be)
                    if params == "" || params == "0" {
                        p.cur.text, p.cur.attrs = cut(p.cur.text, p.col), cutS(p.cur.attrs, p.col)
                    } else if params == "2" {
                        p.cur = outLine{}
                    }
                case 'G': // (to a column)
                    if n, err := strconv.Atoi(params); err == nil && n > 0 {
                        p.col = n - 1
                    } else {
                        p.col = 0
                    }
                }
                return k + 1, true
            }
        }
        return 0, len(b) > 64 // (one never ended: dropped)
    case ']', 'P', '_', '^': // OSC, DCS ...: to BEL or ESC \
        for k := 2; k < len(b); k++ {
            if b[k] == 0x07 {
                return k + 1, true
            }
            if b[k] == 0x1b && k+1 < len(b) && b[k+1] == '\\' {
                return k + 2, true
            }
        }
        return 0, len(b) > 4096
    }
    return 2, true
}

func cut(r []rune, n int) []rune {
    if n < len(r) {
        return r[:n]
    }
    return r
}

func cutS(s []string, n int) []string {
    if n < len(s) {
        return s[:n]
    }
    return s
}

// sgrState is the colors and attributes SGR has set.
type sgrState struct {
    fg, bg                               string
    bold, dim, italic, under, blink, rev bool
}

// apply applies SGR parameters ps ("1;31", "38;5;208", "" for reset).
func (s *sgrState) apply(ps string) {
    f := strings.FieldsFunc(ps, func(r rune) bool { return r == ';' || r == ':' })
    if len(f) == 0 {
        *s = sgrState{}
        return
    }
    for i := 0; i < len(f); i++ {
        n, err := strconv.Atoi(f[i])
        if err != nil {
            continue
        }
        // (38;5;n, 38;2;r;g;b and 48 ... the same)
        ext := func() string {
            if i+1 < len(f) && f[i+1] == "5" && i+2 < len(f) {
                i += 2
                return "5;" + f[i]
            }
            if i+1 < len(f) && f[i+1] == "2" && i+4 < len(f) {
                i += 4
                return "2;" + f[i-2] + ";" + f[i-1] + ";" + f[i]
            }
            return ""
        }
        switch {
        case n == 0:
            *s = sgrState{}
        case n == 1:
            s.bold = true
        case n == 2:
            s.dim = true
        case n == 3:
            s.italic = true
        case n == 4:
            s.under = true
        case n == 5:
            s.blink = true
        case n == 7:
            s.rev = true
        case n == 22:
            s.bold, s.dim = false, false
        case n == 23:
            s.italic = false
        case n == 24:
            s.under = false
        case n == 25:
            s.blink = false
        case n == 27:
            s.rev = false
        case n >= 30 && n <= 37, n >= 90 && n <= 97:
            s.fg = itoa(n)
        case n == 38:
            if e := ext(); e != "" {
                s.fg = "38;" + e
            }
        case n == 39:
            s.fg = ""
        case n >= 40 && n <= 47, n >= 100 && n <= 107:
            s.bg = itoa(n)
        case n == 48:
            if e := ext(); e != "" {
                s.bg = "48;" + e
            }
        case n == 49:
            s.bg = ""
        }
    }
}

// attr is the state as SGR parameters ("" for none).
func (s *sgrState) attr() string {
    var p []string
    for _, x := range []struct {
        on   bool
        code string
    }{{s.bold, "1"}, {s.dim, "2"}, {s.italic, "3"}, {s.under, "4"}, {s.blink, "5"}, {s.rev, "7"}} {
        if x.on {
            p = append(p, x.code)
        }
    }
    if s.fg != "" {
        p = append(p, s.fg)
    }
    if s.bg != "" {
        p = append(p, s.bg)
    }
    return strings.Join(p, ";")
}
