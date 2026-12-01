// Macros.
//
// A macro is an executable file NAME.iedit (any language: a #! line says
// how to run it), or NAME.xedit, found in the macro path: $IEDIT_PATH
// (directories separated by colons), else the macros directory of each
// directory in the configuration search path.  MACRO name [args] runs it,
// and so does a command that is not built in.  The macro gets its
// arguments as its command-line arguments, and the whole argument string
// in $IEDIT_ARGS; $IEDIT_NAME is the name it was called by.
//
// The macro talks to the editor over its standard input and output, one
// line per message:
//
//	macro sends            editor replies
//	CMD command            MSG text ... (messages it gave), then RC n
//	EXTRACT /item/...      VAR name.0 n, VAR name.1 value ..., then RC n
//	MSG text               RC 0 (the text is queued as a message)
//	READ                   KEY name, LINE text, RC 0
//	EXIT [rc]              nothing; the macro ends with return code rc
//
// The whole macro is one undo step.  PA1 (Alt-1) while a macro runs stops
// it and what it started (its process group): SIGTERM, then SIGKILL if
// pressed again.  Other keys typed meanwhile are kept for afterward.
//
// A macro in REXX -- its first line begins with /*, or is a #! line for
// rexx, regina or oorexx -- is run by a REXX host, rexx/iedit-rexx-NAME.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "bufio"
    "bytes"
    "io"
    "os"
    "os/exec"
    "os/signal"
    "path/filepath"
    "sort"
    "strings"
    "sync"
    "syscall"
    "time"
)

const (
    MAX_DEPTH = 10
)

var (
    macroDepth int
    // the names of the macros running, outermost first (the status row
    // shows them), and when that last changed
    macroNames      []string
    macroNamesSince time.Time
    macroNamesShown string // what the status row was last drawn with, during a macro
    macroLastRc     *int
    rexxChoice      string // SET REXX: OOREXX, REGINA, AUTO, OFF or a path ("": not yet)
)

func macroInit() {
    // writing to a macro that has ended must not end the editor
    signal.Ignore(syscall.SIGPIPE)
    macroDepth = 0
    macroPath = nil
}

// macroPath is SET MACROPATH's elements (nil: not set): "." (or empty,
// as in PATH) the current directory as it is when a macro is looked for,
// as are the other relative ones; "*" the macro path without it.
var macroPath []string

// macroDirs is the macro path: SET MACROPATH's, else $IEDIT_PATH, else
// the macros directory of each configuration directory.
func macroDirs() []string {
    if macroPath == nil {
        return macroDirsDefault()
    }
    var l []string
    for _, d := range macroPath {
        if d == "*" {
            l = append(l, macroDirsDefault()...)
            continue
        }
        if d == "" {
            d = "."
        }
        if a, err := filepath.Abs(d); err == nil {
            d = a
        }
        l = append(l, d)
    }
    return l
}

// macroDirsDefault is the macro path without SET MACROPATH.
func macroDirsDefault() []string { return configSubdirs("IEDIT_PATH", "macros") }

// pathElements is the elements of a colon-separated path (empty ones left
// out).
func pathElements(p string) []string {
    var l []string
    for _, x := range strings.Split(p, ":") {
        if x != "" {
            l = append(l, x)
        }
    }
    return l
}

var progDirCache string

// progDir is the directory the program is in (links to it followed).
func progDir() string {
    if progDirCache != "" {
        return progDirCache
    }
    if p, err := os.Executable(); err == nil {
        if r, err := filepath.EvalSymlinks(p); err == nil {
            progDirCache = filepath.Dir(r)
            return progDirCache
        }
    }
    // (where the system cannot say: as it was run)
    p := os.Args[0]
    d := "."
    if strings.Contains(p, "/") {
        d = dirOf(p)
    } else {
        for _, e := range pathElements(os.Getenv("PATH")) {
            if fileExists(e + "/" + p) {
                d = dirOf(e + "/" + p)
                break
            }
        }
    }
    progDirCache = d
    return d
}

// dirOf is the directory part of a path ("." if none).
func dirOf(p string) string {
    k := strings.LastIndex(p, "/")
    if k < 0 {
        return "."
    }
    return p[:k]
}

// macroFile is the file of macro name: NAME.iedit, or NAME.xedit.
func macroFile(name string) (string, bool) {
    if name == "" || strings.Contains(name, "/") {
        return "", false
    }
    for _, d := range macroDirs() {
        for _, n := range []string{name, lower(name)} {
            for _, x := range []string{".iedit", ".xedit"} {
                f := d + "/" + n + x
                if fi, err := os.Stat(f); err == nil && !fi.IsDir() {
                    return f, true
                }
            }
        }
    }
    return "", false
}

// setMacropath: MACROPATH path | OFF -- the directories macros are
// looked for in, separated by colons as in PATH, in place of $IEDIT_PATH
// and the configuration directories' (OFF: those again).  . (or an empty
// one) is the current directory, * those directories, ~ the home
// directory.
func setMacropath(v *View, s string) (string, bool) {
    a := trimBoth(s)
    switch {
    case a == "":
        return missingOperand(v)
    case upper(a) == "OFF":
        macroPath = nil
        return succeed()
    }
    var l []string
    for _, d := range pathSplit(typedName(v, s)) {
        if d != "*" {
            d = homePath(d)
        }
        l = append(l, d)
    }
    macroPath = l
    return succeed()
}

// pathSplit is the elements of path s, separated by colons as in PATH,
// blanks at either end of s left out; a backslash makes the character
// after it the name's (\: a colon, \\ a backslash, \  a blank kept at
// the end).
func pathSplit(s string) []string {
    s = strings.TrimLeft(s, " \t")
    var l []string
    var b strings.Builder
    kept := 0 // (the length of b up to the last escaped character)
    end := func() {
        t := b.String()
        if len(t) > kept {
            t = t[:kept] + strings.TrimRight(t[kept:], " \t")
        }
        l = append(l, t)
        b.Reset()
        kept = 0
    }
    for i := 0; i < len(s); i++ {
        switch c := s[i]; {
        case c == '\\' && i+1 < len(s):
            i++
            b.WriteByte(s[i])
            kept = b.Len()
        case c == ':':
            l = append(l, b.String())
            b.Reset()
            kept = 0
        default:
            b.WriteByte(c)
        }
    }
    end()
    return l
}

// qMacropath: QUERY MACROPATH -- the directories looked in, in order
// ("." and the like as they are now).
func qMacropath(v *View, a string) (*QRes, bool) {
    return qrLines("MACROPATH", macroDirs())
}

// cmdMacro: MACRO name [args].
func cmdMacro(v *View, s string) (string, bool) {
    sc := scan(s)
    sc.Blanks()
    name := sc.UptoOrEnd(csBlank)
    sc.Blanks()
    args := sc.TabEnd()
    if name == "" {
        return missingOperand(v)
    }
    // (the name and arguments typed in the file's characters: the macro
    // gets them, and its file is looked for, in UTF-8)
    f, ok := macroFile(toUTF8(v, name))
    if !ok {
        return emsg(v, "Macro not found: "+name)
    }
    return runMacro(v, f, toUTF8(v, name), toUTF8(v, args))
}

// macroNamed: is path a macro's name -- NAME.iedit or NAME.xedit (any
// case)?  Only such files are ever run as macros, wherever they are.
func macroNamed(path string) bool {
    b := lower(filepath.Base(path))
    for _, x := range []string{".iedit", ".xedit"} {
        if strings.HasSuffix(b, x) && len(b) > len(x) {
            return true
        }
    }
    return false
}

// macroLooks: do lines look like a macro -- #!, or /* with REXX there to
// run it?
func macroLooks(lines []string) bool {
    return len(lines) > 0 && (strings.HasPrefix(lines[0], "#!") || (strings.HasPrefix(lines[0], "/*") && rexxHostOK()))
}

// macroBinary: is data a program (not text): an ELF file, or one with a
// NUL in it?  Such a file is a macro too, run as it is.
func macroBinary(data []byte) bool {
    return bytes.HasPrefix(data, []byte("\x7fELF")) || bytes.IndexByte(data, 0) >= 0
}

// macroLine is a line from a macro, or the end.
type macroLine struct {
    s   string
    eof bool
}

// runMacro runs the macro in file path for view v.  Succeeds if its
// return code is 0 (with "QUIT" if it QUIT or FILEd the file).
func runMacro(v *View, path, name, args string) (string, bool) {
    if !macroNamed(path) {
        return emsgUTF8(v, "Not run: a macro's name ends .iedit or .xedit: "+name)
    }
    // (a macro's own commands may run macros by their names, even one
    // that a profile's MACRO started)
    defer func(was bool) { noImpMacro = was }(noImpMacro)
    noImpMacro = false
    if macroDepth >= MAX_DEPTH {
        return emsg(v, "Macros nested too deeply: "+name)
    }
    host := ""
    if macroIsRexx(path) {
        h, ok := rexxHost()
        if !ok {
            if rexxName() == "OFF" {
                return emsg(v, "REXX is OFF: "+name)
            }
            return emsg(v, "No REXX interpreter (see SET REXX): "+name)
        }
        host = h
    } else if !isExec(path) {
        return emsgUTF8(v, "Macro is not executable: "+path)
    }
    flush()
    c := macroCommand(path, host, name, args)
    // what it writes on its standard error, shown if it fails (Wait gives
    // up on the copying after a second: a process the macro left running
    // may hold it open)
    errs := &tailBuffer{}
    c.Stderr = errs
    c.WaitDelay = time.Second
    toc, fromc, ok := macroStart(v, c, path, host, name, errs)
    if !ok {
        return failed()
    }
    pid := c.Process.Pid
    // (through a queue: a macro that stops reading must not stop the
    // editor -- pipe.go)
    pw := newPipeWriter(toc)
    lines := macroReader(fromc)

    // (undone however this ends -- a command the macro runs may fail with
    // a run-time error, caught further up: the nesting is undone, and the
    // macro, if not yet waited for, stopped and waited for)
    macroDepth++
    macroNames = append(macroNames, macroShortName(name))
    macroNamesSince = time.Now()
    waited := false
    defer func() {
        macroDepth--
        macroNames = macroNames[:len(macroNames)-1]
        macroNamesSince = time.Now()
        if !waited {
            pw.Close()
            syscall.Kill(-pid, syscall.SIGKILL)
            macroDrain(lines)
            c.Wait()
        }
    }()
    nmsgs := len(v.msgs)
    m := &macroRun{cv: v, pid: pid, w: bufio.NewWriter(pw)}
    m.converse(lines)
    pw.Close()
    // (drain what is left, so the child is not blocked writing)
    macroDrain(lines)
    c.Wait()
    waited = true
    rc := macroEnded(v, c, name, m.rc, m.stops, errs, nmsgs)
    macroLastRc = &rc
    if rc == 0 {
        return m.result, true
    }
    return failed()
}

// macroCommand is the command that runs the macro in file path with
// args (by REXX interpreter host, if not ""): in a process group of its
// own (to stop it and what it starts), told its name and arguments, and
// with the macro directories on PYTHONPATH (for iedit.py).
func macroCommand(path, host, name, args string) *exec.Cmd {
    var c *exec.Cmd
    if host != "" {
        c = exec.Command(host, append([]string{path}, wordList(args)...)...)
    } else {
        // (a name without a / is a file here, not one on $PATH)
        run := path
        if !strings.Contains(run, "/") {
            run = "./" + run
        }
        c = exec.Command(run, wordList(args)...)
    }
    c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
    pp := ""
    if x := os.Getenv("PYTHONPATH"); x != "" {
        pp = ":" + x
    }
    c.Env = append(os.Environ(), "IEDIT_MACRO=1", "IEDIT_ARGS="+args, "IEDIT_NAME="+name,
        "PYTHONPATH="+strings.Join(macroDirs(), ":")+pp)
    return c
}

// macroStart starts macro c, with pipes to and from it; false (said, and
// the return code 127 if it could not be run) if it cannot be started.
func macroStart(v *View, c *exec.Cmd, path, host, name string, errs *tailBuffer) (io.WriteCloser, *os.File, bool) {
    toc, err1 := c.StdinPipe()
    // own the stdout pipe directly: a grandchild keeping stdout open past
    // EXIT makes it unsafe to wait on reader EOF before Wait, while
    // Cmd.StdoutPipe closes its reader inside Wait
    fromc, childOut, err2 := os.Pipe()
    if err1 != nil || err2 != nil {
        if err2 == nil {
            fromc.Close()
            childOut.Close()
        }
        emsg(v, "Cannot run macro "+name+": no pipe")
        return nil, nil, false
    }
    c.Stdout = childOut
    if startErr := c.Start(); startErr != nil {
        fromc.Close()
        childOut.Close()
        // as the child would: it cannot be run (exit status 127)
        p := path
        if host != "" {
            p = host
        }
        errs.Write([]byte("cannot run " + p + ": " + errnoText(startErr)[imin(2, len(errnoText(startErr))):] + "\n"))
        rc := 127
        macroErrs(v, errs)
        macroLastRc = &rc
        return nil, nil, false
    }
    childOut.Close()
    return toc, fromc, true
}

// macroReader reads the lines a macro writes (from fromc) into a channel,
// then the end (and closes it).
func macroReader(fromc *os.File) chan macroLine {
    lines := make(chan macroLine, 64)
    go func() {
        defer crashGuard()
        defer close(lines) // (so what drains it at the end ends too)
        defer fromc.Close()
        r := bufio.NewReaderSize(fromc, 65536)
        for {
            s, err := r.ReadString('\n')
            if s != "" || err == nil {
                lines <- macroLine{s: strings.TrimSuffix(strings.TrimSuffix(s, "\n"), "\r")}
            }
            if err != nil {
                lines <- macroLine{eof: true}
                return
            }
        }
    }()
    return lines
}

// macroDrain reads what is left of a macro's lines, in the background,
// so that it is not blocked writing them.
func macroDrain(lines chan macroLine) {
    go func() {
        defer crashGuard()
        for range lines {
        }
    }()
}

// macroErrs shows what a macro wrote on its standard error.
func macroErrs(v *View, errs *tailBuffer) {
    for _, m := range errs.lines() {
        if m != "" {
            msgUTF8(v, m)
        }
    }
}

// macroRun is a macro's conversation with the editor: the view its
// commands are for (another, once it switches files), its process, how
// many times it has been told to stop, what it ended with (QUIT or
// CANCEL, and the return code EXIT gave), whether it speaks JSON, and
// where the replies go.
type macroRun struct {
    cv       *View
    pid      int
    stops    int
    result   string
    rc       *int
    jsonMode bool
    w        *bufio.Writer
}

// write sends line s to the macro.
func (m *macroRun) write(s string) { m.w.WriteString(s + "\n") }

// converse reads the macro's requests (CMD, EXTRACT, MSG, READ, EXIT,
// or PROTOCOL JSON) and answers each, until it EXITs or ends.
func (m *macroRun) converse(lines chan macroLine) {
    defer m.w.Flush()
    for {
        line, ok, n := macroRead(lines, m.pid, m.stops)
        if !ok {
            return
        }
        if n > 0 {
            m.stops = n
            continue
        }
        var verb, rest string
        if m.jsonMode {
            var ok bool
            verb, rest, _, ok = macroJSONRequest(line)
            if !ok {
                m.write(`{"rc":-1}`)
                m.w.Flush()
                continue
            }
        } else {
            sc := scan(line)
            verb = sc.UptoOrEnd(csBlank)
            sc.Match(" ")
            rest = sc.TabEnd()
            // (iedit.py and the REXX host speak JSON: macrojson.go)
            if verb == "PROTOCOL" && upper(trimBoth(rest)) == "JSON" {
                m.jsonMode = true
                m.write(`{"rc":0}`)
                m.w.Flush()
                continue
            }
        }
        if ringSwitch != nil {
            m.cv = ringSwitch
        }
        rep, ok := m.request(verb, rest)
        if !ok {
            continue
        }
        if m.rc != nil {
            return
        }
        if m.jsonMode {
            m.write(rep.json())
        } else {
            for _, x := range rep.lines() {
                m.write(x)
            }
        }
        m.w.Flush()
    }
}

// request does one of the macro's requests: the reply, false if there
// is none to send (a READ the macro is stopped for instead).
func (m *macroRun) request(verb, rest string) (*macroReply, bool) {
    cv := m.cv
    rep := &macroReply{}
    switch verb {
    case "CMD":
        m.cmd(rest, rep)
    case "EXTRACT":
        l := len(cv.msgs)
        // (a target in it is in the file's characters, as CMD's is; a
        // value is one line of the reply)
        if r, ok := extractValues(cv, fromUTF8Or(cv, rest)); ok {
            rep.vars = r
        } else {
            for _, x := range cv.msgs[l:] {
                rep.msgs = append(rep.msgs, encodeLine(cv.codec, x))
            }
            rep.rc = 5
        }
    case "MSG":
        msg(cv, fromUTF8Or(cv, rest))
    case "READ":
        o := readOptions(rest)
        key, text, fields, ok := macroScreenRead(cv, o.mode == "NOCHANGE")
        if !ok {
            // (the screen read was interrupted: the macro told to stop,
            // then made to)
            sig := syscall.SIGTERM
            if m.stops > 0 {
                sig = syscall.SIGKILL
            }
            syscall.Kill(-m.pid, sig)
            m.stops++
            return nil, false
        }
        rep.read, rep.key, rep.line = true, key, encodeLine(cv.codec, text)
        for i := range fields {
            fields[i].text = encodeLine(cv.codec, fields[i].text)
        }
        rep.queue = readQueue(cv, o, key, rep.line, fields)
    case "EXIT":
        x, ok := integer(rest)
        if !ok {
            x = 0
        }
        m.rc = &x
    default:
        rep.rc = -1
    }
    return rep, true
}

// cmd runs a macro's CMD: the command's messages and return code in rep
// (the messages not left on the screen, unless SET MSGMODE ON).
func (m *macroRun) cmd(rest string, rep *macroReply) {
    cv := m.cv
    l := len(cv.msgs)
    macroLastRc = nil
    r, ok := command(cv, fromUTF8Or(cv, rest), false, "")
    if ok && (r == "QUIT" || r == "CANCEL") {
        m.result = r
    }
    for _, x := range cv.msgs[l:] {
        rep.msgs = append(rep.msgs, encodeLine(cv.codec, x))
    }
    if ok {
        rep.rc = macroRc(cv, l, true)
    } else if macroLastRc != nil {
        rep.rc = *macroLastRc
    } else {
        rep.rc = macroRc(cv, l, false)
    }
    if !cv.msgmode {
        cv.msgs = cv.msgs[:l]
    }
}

// macroEnded is the return code of macro c, which has ended (EXIT's, rc,
// if it gave one), saying how it ended if not well: interrupted, or by
// a signal; and if not 0, what it wrote on its standard error (or, if
// it said nothing since nmsgs, its return code).
func macroEnded(v *View, c *exec.Cmd, name string, rc *int, stops int, errs *tailBuffer, nmsgs int) int {
    // (from the process's state, not Wait's error: that is ErrWaitDelay
    // when something the macro started still holds its standard error)
    exited := true
    code := 0
    sigName := ""
    if c.ProcessState != nil {
        if st, ok := c.ProcessState.Sys().(syscall.WaitStatus); ok {
            if st.Signaled() {
                exited = false
                sigName = signalName(st.Signal())
            } else {
                code = st.ExitStatus()
            }
        }
    }
    if exited {
        if rc == nil {
            rc = &code
        }
    } else {
        if rc == nil {
            x := 128
            rc = &x
        }
        if stops > 0 {
            msgUTF8(v, "Macro interrupted: "+name)
        } else {
            msgUTF8(v, "Macro ended by "+sigName+": "+name)
        }
    }
    if *rc != 0 {
        macroErrs(v, errs)
        if len(v.msgs) == nmsgs {
            msgUTF8(v, "Macro "+name+" ended with RC "+itoa(*rc))
        }
    }
    return *rc
}

// signalName is the name of signal s (SIGTERM ...), or its number.
func signalName(s syscall.Signal) string {
    switch s {
    case syscall.SIGTERM:
        return "SIGTERM"
    case syscall.SIGKILL:
        return "SIGKILL"
    case syscall.SIGINT:
        return "SIGINT"
    case syscall.SIGSEGV:
        return "SIGSEGV"
    case syscall.SIGPIPE:
        return "SIGPIPE"
    case syscall.SIGHUP:
        return "SIGHUP"
    case syscall.SIGQUIT:
        return "SIGQUIT"
    case syscall.SIGABRT:
        return "SIGABRT"
    }
    return s.String()
}

// macroScreenRead: READ: show the screen and wait for Enter, a PF key,
// PA2, PA3 or Clear; returns the key and the command line.  Fails if PA1
// is pressed.
// macroPassKey: a key the editor handles itself while a macro reads:
// the messages shown (the macro's prompt) kept, the key's after them.
// (handleAid keeps them itself for a language server's news; they are
// taken out first, or they would be there twice -- and twice again at
// the next.)
func macroPassKey(sv *View, a *Aid) {
    msgs := sv.msgs
    sv.msgs = nil
    handleAid(sv, a)
    sv.msgs = append(append([]string(nil), msgs...), sv.msgs...)
}

var macroInRead bool

// macroScreenRead: a macro's READ -- the screen shown to the user until an
// attention key; the key, the command line typed, and the fields changed
// (for READ ALL); nochange: what was typed is not put in the file.  False
// if PA1 stops the macro.
func macroScreenRead(v *View, nochange bool) (string, string, []readField, bool) {
    macroInRead = true
    defer func() { macroInRead = false }()
    // (a file the macro went to with IEDIT is the one shown and read,
    // not the one the screen had when the macro started)
    if ringSwitch != nil && screens[curScr-1].view.fd != ringSwitch.fd {
        showInScreen(curScr, ringSwitch)
    }
    for {
        a := screenAttention()
        applyOtherScreens(a)
        sv := screens[curScr-1].view
        pass := false
        switch a.key {
        case "PA1":
            return "", "", nil, false
        case "RESIZE", "LSP", "COMPLETE", "ENDLINE", "HOMELINE", "SCROLLUP", "SCROLLDOWN",
            "SCROLLLEFT", "SCROLLRIGHT", "WHEELUP", "WHEELDOWN", "MARKDRAG", "PASTE", "TABEXPAND", "TABPUSH", "NEWLINE", "JOINNEXT", "JOINPREV", "UNDO", "RESETALL":
            pass = true
        default:
            pass = strings.HasPrefix(a.key, "KEY:") || strings.HasPrefix(a.key, "CHORD")
        }
        if pass {
            macroPassKey(sv, a)
            continue
        }
        opened := false
        if sv.step == nil {
            beginStep(sv)
            opened = true
        }
        sv.prefixIn = nil
        fields := readFields(a.changed)
        if a.key == "CLEAR" {
            sv.cmdtext = ""
        } else if nochange {
            // (READ NOCHANGE: what was typed is stacked, not put in the
            // file -- the command line taken still)
            for _, f := range a.changed {
                if f.id.kind == fkCmd {
                    applyChanges(sv, []*Field{f})
                }
            }
        } else {
            applyChanges(sv, a.changed)
            prefixInput(sv, sv.prefixIn, false)
        }
        if opened {
            endStep(sv)
        }
        text := sv.cmdtext
        sv.cmdtext = ""
        v.msgs = nil
        sv.msgs = nil
        return a.key, text, fields, true
    }
}

// readFields is the fields READ ALL (NOCHANGE) stacks from those changed
// on the screen: file lines, prefix areas and reserved lines' input
// fields, top to bottom, left to right.
func readFields(changed []*Field) []readField {
    var r []readField
    for _, f := range changed {
        var k string
        switch f.id.kind {
        case fkData:
            k = "FIL"
        case fkPrefix:
            k = "PRF"
        case fkReserved:
            k = "RES"
        default:
            continue
        }
        r = append(r, readField{k, f.row, f.col, f.id.l, trim(tabCompress(f.text))})
    }
    sort.SliceStable(r, func(i, j int) bool {
        if r[i].row != r[j].row {
            return r[i].row < r[j].row
        }
        return r[i].col < r[j].col
    })
    return r
}

// macroRead is the next line from the macro (ok false at end of file),
// or the number of times PA1 has now been pressed (n > 0).
func macroRead(lines chan macroLine, pid, stops int) (string, bool, int) {
    var keys chan byte
    var tick <-chan time.Time
    if scr.stty != "" {
        keys = ttyIn
        // (a macro that runs a while: the screen shown again, with its
        // name in the status row)
        t := time.NewTicker(MACRO_SHOW / 2)
        defer t.Stop()
        tick = t.C
    }
    for {
        select {
        case <-tick:
            if n := macroChain(); n != macroNamesShown && time.Since(macroNamesSince) >= MACRO_SHOW {
                screensShow()
                scrPaint()
                macroNamesShown = n
            }
        case l, ok := <-lines:
            if !ok || l.eof {
                return "", false, 0
            }
            return l.s, true, 0
        case r := <-exitAsked:
            emergencyExit(r.why, r.stack)
        case b, ok := <-keys:
            ttyGot(b, ok)
            for kbhit() {
                k := readkeyTty()
                if isPa1Key(k) {
                    sig := syscall.SIGTERM
                    if stops > 0 {
                        sig = syscall.SIGKILL
                    }
                    syscall.Kill(-pid, sig)
                    return "", true, stops + 1
                }
                kbd.typeahead = append(kbd.typeahead, k)
            }
        }
    }
}

// MACRO_SHOW is how long a macro runs before the screen shows its name.
const MACRO_SHOW = 250 * time.Millisecond

// macroShortName is how the status row names a macro: its name, without
// a directory or .iedit/.xedit (a profile is run by its path).
func macroShortName(name string) string {
    n := filepath.Base(name)
    for _, e := range []string{".iedit", ".xedit"} {
        if strings.HasSuffix(n, e) && len(n) > len(e) {
            n = n[:len(n)-len(e)]
        }
    }
    return n
}

// macroChain is the macros running, as the status row shows them:
// "OUTER > INNER"; "" for none.
func macroChain() string {
    return strings.Join(macroNames, " > ")
}

// macroRc is the return code for a command, from the messages it gave.
func macroRc(v *View, l int, ok bool) int {
    ms := v.msgs[l:]
    if ok {
        for _, m := range ms {
            if strings.Contains(m, "TOF reached") || strings.Contains(m, "EOF reached") {
                return 1
            }
        }
        return 0
    }
    if len(ms) == 0 {
        return 3
    }
    m := ms[0]
    switch {
    case strings.HasPrefix(m, "Unknown command"):
        return -3
    case strings.Contains(m, "not found") || strings.Contains(m, "Not found"):
        return 2
    case strings.HasPrefix(m, "Invalid") || strings.HasPrefix(m, "Missing") || strings.HasPrefix(m, "Too many"):
        return 5
    case strings.Contains(m, "Top of File") || strings.Contains(m, "End of File") ||
        strings.Contains(m, "TOF reached") || strings.Contains(m, "EOF reached"):
        return 1
    }
    return 3
}

// tailBuffer keeps the end of what a process writes (its standard error,
// shown if it fails); the goroutine that copies it writes here while the
// editor may read it.
type tailBuffer struct {
    mu  sync.Mutex
    buf []byte
}

const tailMax = 8192

func (t *tailBuffer) Write(p []byte) (int, error) {
    t.mu.Lock()
    defer t.mu.Unlock()
    t.buf = append(t.buf, p...)
    if len(t.buf) > tailMax {
        t.buf = append([]byte(nil), t.buf[len(t.buf)-tailMax:]...)
    }
    return len(p), nil
}

// lines is the last three lines written.
func (t *tailBuffer) lines() []string {
    t.mu.Lock()
    defer t.mu.Unlock()
    l := splitLines(string(t.buf))
    if len(l) > 3 {
        l = l[len(l)-3:]
    }
    return l
}

// REXX macros

// macroIsRexx: is the macro in file path in REXX?
func macroIsRexx(path string) bool {
    f, err := os.Open(path)
    if err != nil {
        return false
    }
    r := bufio.NewReader(f)
    s, _ := r.ReadString('\n')
    f.Close()
    s = strings.TrimSuffix(s, "\n")
    if strings.HasPrefix(s, "/*") {
        return true
    }
    sc := scan(s)
    if !sc.Match("#!") {
        return false
    }
    ws := cs(" \t")
    sc.Many(ws)
    p := sc.UptoOrEnd(ws)
    if basePart(p) == "env" {
        sc.Many(ws)
        for strings.HasPrefix(sc.Rest(), "-") {
            sc.UptoOrEnd(ws)
            sc.Many(ws)
        }
        p = sc.UptoOrEnd(ws)
    }
    b := lower(basePart(p))
    return strings.HasPrefix(b, "rexx") || strings.HasPrefix(b, "regina") || strings.HasPrefix(b, "oorexx")
}

// rexxName is the REXX interpreter chosen.
func rexxName() string {
    if rexxChoice == "" {
        rexxChoice = "AUTO"
        for _, d := range configPath() {
            data, err := os.ReadFile(d + "/rexx")
            if err != nil {
                continue
            }
            rexxChoice = ""
            for _, s := range splitLines(string(data)) {
                s = trimCBoth(s, cs(" \t"))
                if s == "" || s[0] == '#' {
                    continue
                }
                if x, ok := rexxValue(s); ok {
                    rexxChoice = x
                }
                break
            }
            if rexxChoice != "" && rexxChoice != "AUTO" {
                break
            }
            if rexxChoice == "" {
                rexxChoice = "AUTO"
            }
        }
    }
    return rexxChoice
}

// rexxValue is the canonical form of a REXX setting s.
func rexxValue(s string) (string, bool) {
    if strings.Contains(s, "/") {
        return homePath(s), true
    }
    s = upper(s)
    switch s {
    case "OOREXX", "REGINA", "AUTO", "OFF":
        return s, true
    }
    return "", false
}

func isExec(p string) bool {
    fi, err := os.Stat(p)
    return err == nil && !fi.IsDir() && fi.Mode()&0111 != 0
}

// rexxHost is the REXX host program to run.
func rexxHost() (string, bool) {
    n := rexxName()
    if n == "OFF" {
        return "", false
    }
    if strings.Contains(n, "/") {
        return n, isExec(n)
    }
    names := []string{n}
    if n == "AUTO" {
        names = []string{"OOREXX", "REGINA"}
    }
    for _, d := range []string{progDir() + "/rexx/", libexecDir() + "/"} {
        for _, x := range names {
            f := d + "iedit-rexx-" + lower(x)
            if isExec(f) {
                return f, true
            }
        }
    }
    return "", false
}

// rexxHostOK: is there a REXX host?
func rexxHostOK() bool {
    _, ok := rexxHost()
    return ok
}

// setRexx: REXX OOREXX|REGINA|AUTO|OFF|path.
func setRexx(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 0 {
        return missingOperand(v)
    }
    if len(w) > 1 {
        return badOperand(v, w[1])
    }
    x, ok := rexxValue(w[0])
    if !ok {
        return badOperand(v, s)
    }
    rexxChoice = x
    return succeed()
}

// qRexx: QUERY REXX.
func qRexx(v *View, a string) (*QRes, bool) {
    h, ok := rexxHost()
    if !ok {
        h = "(no interpreter)"
    }
    d := progDir() + "/"
    if strings.HasPrefix(h, d) {
        h = h[len(d):]
    }
    return qr("REXX", rexxName(), h)
}

var _ = filepath.Base
