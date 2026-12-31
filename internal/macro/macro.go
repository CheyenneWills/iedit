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

package macro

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

    "iedit/internal/commands"
    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

const (
    MAX_DEPTH = 10
)

var (
    Depth int
)
var (
    macroNamesSince time.Time
)
var (
    macroNamesShown string // what the status row was last drawn with, during a macro
)
var (
    macroLastRc *int
)
var (
    rexxChoice string // SET REXX: OOREXX, REGINA, AUTO, OFF or a path ("": not yet)
)

func Init() {
    // writing to a macro that has ended must not end the editor
    signal.Ignore(syscall.SIGPIPE)
    Depth = 0
    Path = nil
}

// Path is SET MACROPATH's elements (nil: not set): "." (or empty,
// as in PATH) the current directory as it is when a macro is looked for,
// as are the other relative ones; "*" the macro path without it.
var Path []string

// Dirs is the macro path: SET MACROPATH's, else $IEDIT_PATH, else
// the macros directory of each configuration directory.
func Dirs() []string {
    if Path == nil {
        return macroDirsDefault()
    }
    var l []string
    for _, d := range Path {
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
func macroDirsDefault() []string { return config.ConfigSubdirs("IEDIT_PATH", "macros") }

// File is the file of macro name: NAME.iedit, or NAME.xedit.
func File(name string) (string, bool) {
    if name == "" || strings.Contains(name, "/") {
        return "", false
    }
    for _, d := range Dirs() {
        for _, n := range []string{name, utils.Lower(name)} {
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

// SetMacropath: MACROPATH path | OFF -- the directories macros are
// looked for in, separated by colons as in PATH, in place of $IEDIT_PATH
// and the configuration directories' (OFF: those again).  . (or an empty
// one) is the current directory, * those directories, ~ the home
// directory.
func SetMacropath(v *editor.View, s string) (string, bool) {
    a := utils.TrimBoth(s)
    switch {
    case a == "":
        return editor.MissingOperand(v)
    case utils.Upper(a) == "OFF":
        Path = nil
        return editor.Succeed()
    }
    var l []string
    for _, d := range PathSplit(editor.TypedName(v, s)) {
        if d != "*" {
            d = config.HomePath(d)
        }
        l = append(l, d)
    }
    Path = l
    return editor.Succeed()
}

// PathSplit is the elements of path s, separated by colons as in PATH,
// blanks at either end of s left out; a backslash makes the character
// after it the name's (\: a colon, \\ a backslash, \  a blank kept at
// the end).
func PathSplit(s string) []string {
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

// QMacropath: QUERY MACROPATH -- the directories looked in, in order
// ("." and the like as they are now).
func QMacropath(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.QrLines("MACROPATH", Dirs())
}

// CmdMacro: MACRO name [args].
func CmdMacro(v *editor.View, s string) (string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    name := sc.UptoOrEnd(utils.CsBlank)
    sc.Blanks()
    args := sc.TabEnd()
    if name == "" {
        return editor.MissingOperand(v)
    }
    // (the name and arguments typed in the file's characters: the macro
    // gets them, and its file is looked for, in UTF-8)
    f, ok := File(editor.ToUTF8(v, name))
    if !ok {
        return editor.Emsg(v, "Macro not found: "+name)
    }
    return RunMacro(v, f, editor.ToUTF8(v, name), editor.ToUTF8(v, args))
}

// Named: is path a macro's name -- NAME.iedit or NAME.xedit (any
// case)?  Only such files are ever run as macros, wherever they are.
func Named(path string) bool {
    b := utils.Lower(filepath.Base(path))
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

// Binary: is data a program (not text): an ELF file, or one with a
// NUL in it?  Such a file is a macro too, run as it is.
func Binary(data []byte) bool {
    return bytes.HasPrefix(data, []byte("\x7fELF")) || bytes.IndexByte(data, 0) >= 0
}

// macroIsList: is data a macro that is a list of commands -- not a
// program (a #! line first, or a compiled one) nor REXX?
func macroIsList(data []byte) bool {
    lines := utils.SplitLines(string(data))
    return len(lines) > 0 && !strings.HasPrefix(lines[0], "#!") && !strings.HasPrefix(lines[0], "/*") && !Binary(data)
}

// runMacroList runs macro path, a list of commands: each line a command,
// as in a profile that is a list of commands (blank lines and comments
// skipped; MACRO name runs a macro), with its sections as conditions on
// view v's file: [all], [file ...], [syntax ...], [dir ...] ([startup]
// and INHERIT are a profile's alone: said, and skipped).  A command that
// fails is said with its line, and the rest run; QUIT or CANCEL ends it.
// Succeeds if every command did.
func runMacroList(v *editor.View, path, name string, data []byte) (string, bool) {
    Depth++
    editor.MacroNames = append(editor.MacroNames, ShortName(name))
    defer func() {
        Depth--
        editor.MacroNames = editor.MacroNames[:len(editor.MacroNames)-1]
    }()
    allOK := true
    bad := func(n int, text string) {
        allOK = false
        editor.MsgUTF8(v, name+" line "+utils.Itoa(n+1)+": "+text)
    }
    on := true // (what is before any section is [all]'s)
    for n, line := range utils.SplitLines(string(data)) {
        if kind, ws, ok := profileSection(line); ok {
            on = false
            switch kind {
            case "ALL":
                on = true
            case "FILE":
                on = profileFileMatch(v, ws)
            case "SYNTAX":
                on = profileSyntaxMatch(v, ws)
            case "DIR":
                on = profileDirMatch(path, ws)
            case "STARTUP":
                bad(n, "[startup] is a profile's, not a macro's: its lines are skipped")
            default:
                bad(n, "unknown section ["+kind+"]: [all], [file pattern ...], [syntax name ...] or [dir path ...]")
            }
            continue
        }
        cmd, ok := ProfileCommand(line)
        if !ok || !on {
            continue
        }
        if utils.Upper(utils.TrimBoth(cmd)) == "INHERIT" {
            bad(n, "INHERIT is a profile's, not a macro's")
            continue
        }
        before := len(v.Msgs)
        editor.NoImpMacro = true
        r, ok := editor.Command(v, editor.FromUTF8Or(v, cmd), false, "")
        editor.NoImpMacro = false
        if !ok {
            allOK = false
            if len(v.Msgs) > before {
                v.Msgs[len(v.Msgs)-1] = name + " line " + utils.Itoa(n+1) + ": " + v.Msgs[len(v.Msgs)-1]
            }
            continue
        }
        if r == "QUIT" || r == "CANCEL" {
            return r, true
        }
    }
    rc := 0
    if !allOK {
        rc = 1
    }
    macroLastRc = &rc
    if !allOK {
        return editor.Failed()
    }
    return editor.Succeed()
}

// macroLine is a line from a macro, or the end.
type macroLine struct {
    s   string
    eof bool
}

// RunMacro runs the macro in file path for view v.  Succeeds if its
// return code is 0 (with "QUIT" if it QUIT or FILEd the file).
func RunMacro(v *editor.View, path, name, args string) (string, bool) {
    if !Named(path) {
        return editor.EmsgUTF8(v, "Not run: a macro's name ends .iedit or .xedit: "+name)
    }
    // (a macro's own commands may run macros by their names, even one
    // that a profile's MACRO started)
    defer func(was bool) { editor.NoImpMacro = was }(editor.NoImpMacro)
    editor.NoImpMacro = false
    if Depth >= MAX_DEPTH {
        return editor.Emsg(v, "Macros nested too deeply: "+name)
    }
    host := ""
    if macroIsRexx(path) {
        h, ok := rexxHost()
        if !ok {
            if rexxName() == "OFF" {
                return editor.Emsg(v, "REXX is OFF: "+name)
            }
            return editor.Emsg(v, "No REXX interpreter (see SET REXX): "+name)
        }
        host = h
    } else if data, err := os.ReadFile(path); err == nil && macroIsList(data) {
        return runMacroList(v, path, name, data)
    } else if !IsExec(path) {
        return editor.EmsgUTF8(v, "Macro is not executable: "+path)
    }
    screen.Flush()
    c := macroCommand(path, host, name, args)
    // what it writes on its standard error, shown if it fails (Wait gives
    // up on the copying after a second: a process the macro left running
    // may hold it open)
    errs := &TailBuffer{}
    c.Stderr = errs
    c.WaitDelay = time.Second
    toc, fromc, ok := macroStart(v, c, path, host, name, errs)
    if !ok {
        return editor.Failed()
    }
    pid := c.Process.Pid
    // (through a queue: a macro that stops reading must not stop the
    // editor -- pipe.go)
    pw := NewPipeWriter(toc)
    lines := macroReader(fromc)

    // (undone however this ends -- a command the macro runs may fail with
    // a run-time error, caught further up: the nesting is undone, and the
    // macro, if not yet waited for, stopped and waited for)
    Depth++
    editor.MacroNames = append(editor.MacroNames, ShortName(name))
    macroNamesSince = time.Now()
    waited := false
    defer func() {
        Depth--
        editor.MacroNames = editor.MacroNames[:len(editor.MacroNames)-1]
        macroNamesSince = time.Now()
        if !waited {
            pw.Close()
            syscall.Kill(-pid, syscall.SIGKILL)
            macroDrain(lines)
            c.Wait()
        }
    }()
    nmsgs := len(v.Msgs)
    m := &Run{Cv: v, pid: pid, w: bufio.NewWriter(pw)}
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
    return editor.Failed()
}

// macroCommand is the command that runs the macro in file path with
// args (by REXX interpreter host, if not ""): in a process group of its
// own (to stop it and what it starts), told its name and arguments, and
// with the macro directories on PYTHONPATH (for iedit.py: see macroPyPath).
func macroCommand(path, host, name, args string) *exec.Cmd {
    var c *exec.Cmd
    if host != "" {
        c = exec.Command(host, append([]string{path}, editor.WordList(args)...)...)
    } else {
        // (a name without a / is a file here, not one on $PATH)
        run := path
        if !strings.Contains(run, "/") {
            run = "./" + run
        }
        c = exec.Command(run, editor.WordList(args)...)
    }
    c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
    pp := ""
    if x := os.Getenv("PYTHONPATH"); x != "" {
        pp = ":" + x
    }
    c.Env = append(os.Environ(), "IEDIT_MACRO=1", "IEDIT_ARGS="+args, "IEDIT_NAME="+name,
        "PYTHONPATH="+strings.Join(PyPath(), ":")+pp)
    return c
}

// PyPath is the directories a macro's PYTHONPATH starts with: the
// macro directories, and the editor's own macros (iedit.py) after them
// whatever the macro path is (IEDIT_PATH, SET MACROPATH without *).
func PyPath() []string {
    l := Dirs()
    own := config.EdDir() + "/macros"
    for _, d := range l {
        if d == own {
            return l
        }
    }
    return append(l, own)
}

// macroStart starts macro c, with pipes to and from it; false (said, and
// the return code 127 if it could not be run) if it cannot be started.
func macroStart(v *editor.View, c *exec.Cmd, path, host, name string, errs *TailBuffer) (io.WriteCloser, *os.File, bool) {
    toc, err1 := c.StdinPipe()
    // own the stdout pipe directly: a grandchild keeping stdout open past
    // EXIT makes it unsafe to wait on reader EOF before Wait, while
    // Cmd.StdoutPipe closes its reader inside Wait
    fromc, childOut, err2 := os.Pipe()
    if err1 != nil || err2 != nil {
        if err1 == nil {
            toc.Close()
        }
        if err2 == nil {
            fromc.Close()
            childOut.Close()
        }
        editor.Emsg(v, "Cannot run macro "+name+": no pipe")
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
        errs.Write([]byte("cannot run " + p + ": " + editor.ErrnoText(startErr)[utils.Imin(2, len(editor.ErrnoText(startErr))):] + "\n"))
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
        defer editor.CrashGuard()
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
        defer editor.CrashGuard()
        for range lines {
        }
    }()
}

// macroErrs shows what a macro wrote on its standard error.
func macroErrs(v *editor.View, errs *TailBuffer) {
    for _, m := range errs.Lines() {
        if m != "" {
            editor.MsgUTF8(v, m)
        }
    }
}

// Run is a macro's conversation with the editor: the view its
// commands are for (another, once it switches files), its process, how
// many times it has been told to stop, what it ended with (QUIT or
// CANCEL, and the return code EXIT gave), whether it speaks JSON, and
// where the replies go.
type Run struct {
    Cv       *editor.View
    pid      int
    stops    int
    result   string
    rc       *int
    jsonMode bool
    w        *bufio.Writer
}

// write sends line s to the macro.
func (m *Run) write(s string) { m.w.WriteString(s + "\n") }

// converse reads the macro's requests (CMD, EXTRACT, MSG, READ, EXIT,
// or PROTOCOL JSON) and answers each, until it EXITs or ends.
func (m *Run) converse(lines chan macroLine) {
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
            verb, rest, ok = macroJSONRequest(line)
            if !ok {
                m.write(`{"rc":-1}`)
                m.w.Flush()
                continue
            }
        } else {
            sc := utils.Scan(line)
            verb = sc.UptoOrEnd(utils.CsBlank)
            sc.Match(" ")
            rest = sc.TabEnd()
            // (iedit.py and the REXX host speak JSON: macrojson.go)
            if verb == "PROTOCOL" && utils.Upper(utils.TrimBoth(rest)) == "JSON" {
                m.jsonMode = true
                m.write(`{"rc":0}`)
                m.w.Flush()
                continue
            }
        }
        if screen.RingSwitch != nil {
            m.Cv = screen.RingSwitch
        }
        rep, ok := m.Request(verb, rest)
        if !ok {
            continue
        }
        if m.rc != nil {
            return
        }
        if m.jsonMode {
            m.write(rep.json())
        } else {
            for _, x := range rep.Lines() {
                m.write(x)
            }
        }
        m.w.Flush()
    }
}

// Text is text as view v holds it (a message, the command line, a
// field) in UTF-8 for a macro, whatever the file's encoding.
func Text(v *editor.View, s string) string {
    if v.Codec != nil && v.Codec.Kind == "LATIN1" {
        return editor.Latin1ToUTF8(s)
    }
    return editor.EncodeLine(v.Codec, s)
}

// Request does one of the macro's requests: the reply, false if there
// is none to send (a READ the macro is stopped for instead).
func (m *Run) Request(verb, rest string) (*Reply, bool) {
    cv := m.Cv
    rep := &Reply{}
    // (EXTRACT and READ sent as commands, in either protocol, are the
    // requests)
    if verb == "CMD" {
        if v, r, ok := macroCmdRequest(rest); ok {
            verb, rest = v, r
        }
    }
    switch verb {
    case "CMD":
        m.Cmd(rest, rep)
    case "EXTRACT":
        l := len(cv.Msgs)
        // (a target in it is in the file's characters, as CMD's is; a
        // value is one line of the reply)
        if r, ok := commands.ExtractValues(cv, editor.FromUTF8Or(cv, rest)); ok {
            rep.vars = r
        } else {
            for _, x := range cv.Msgs[l:] {
                rep.Msgs = append(rep.Msgs, Text(cv, x))
            }
            rep.rc = 5
        }
    case "MSG":
        editor.Msg(cv, editor.FromUTF8Or(cv, rest))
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
        rep.Read, rep.Key, rep.Line = true, key, Text(cv, text)
        for i := range fields {
            fields[i].text = Text(cv, fields[i].text)
        }
        rep.Queue = readQueue(cv, o, key, rep.Line, fields)
    case "EXIT":
        x, ok := utils.Integer(rest)
        if !ok {
            x = 0
        }
        m.rc = &x
    default:
        rep.rc = -1
    }
    return rep, true
}

// Cmd runs a macro's CMD: the command's messages and return code in rep
// (the messages not left on the screen, unless SET MSGMODE ON).
func (m *Run) Cmd(rest string, rep *Reply) {
    cv := m.Cv
    l := len(cv.Msgs)
    macroLastRc = nil
    r, ok := editor.Command(cv, editor.FromUTF8Or(cv, rest), false, "")
    if ok && (r == "QUIT" || r == "CANCEL") {
        m.result = r
    }
    // (a macro it ran may have READ: the messages shown then are gone,
    // and those there are all new)
    if len(cv.Msgs) < l {
        l = 0
    }
    for _, x := range cv.Msgs[l:] {
        rep.Msgs = append(rep.Msgs, Text(cv, x))
    }
    if ok {
        rep.rc = macroRc(cv, l, true)
    } else if macroLastRc != nil {
        rep.rc = *macroLastRc
    } else {
        rep.rc = macroRc(cv, l, false)
    }
    if !cv.Msgmode {
        cv.Msgs = cv.Msgs[:l]
    }
}

// macroEnded is the return code of macro c, which has ended (EXIT's, rc,
// if it gave one), saying how it ended if not well: interrupted, or by
// a signal; and if not 0, what it wrote on its standard error (or, if
// it said nothing since nmsgs, its return code).
func macroEnded(v *editor.View, c *exec.Cmd, name string, rc *int, stops int, errs *TailBuffer, nmsgs int) int {
    // (from the process's state, not Wait's error: that is ErrWaitDelay
    // when something the macro started still holds its standard error)
    exited := true
    code := 0
    sigName := ""
    if c.ProcessState != nil {
        if st, ok := c.ProcessState.Sys().(syscall.WaitStatus); ok {
            if st.Signaled() {
                exited = false
                sigName = utils.SignalName(st.Signal())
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
            editor.MsgUTF8(v, "Macro interrupted: "+name)
        } else {
            editor.MsgUTF8(v, "Macro ended by "+sigName+": "+name)
        }
    }
    if *rc != 0 {
        macroErrs(v, errs)
        if len(v.Msgs) == nmsgs {
            editor.MsgUTF8(v, "Macro "+name+" ended with RC "+utils.Itoa(*rc))
        }
    }
    return *rc
}

// macroScreenRead: READ: show the screen and wait for Enter, a PF key,
// PA2, PA3 or Clear; returns the key and the command line.  Fails if PA1
// is pressed.
// macroPassKey: a key the editor handles itself while a macro reads:
// the messages shown (the macro's prompt) kept, the key's after them.
// (handleAid keeps them itself for a language server's news; they are
// taken out first, or they would be there twice -- and twice again at
// the next.)
func PassKey(sv *editor.View, a *editor.Aid) {
    msgs := sv.Msgs
    sv.Msgs = nil
    commands.HandleAid(sv, a)
    sv.Msgs = append(append([]string(nil), msgs...), sv.Msgs...)
}

// macroScreenRead: a macro's READ -- the screen shown to the user until an
// attention key; the key, the command line typed, and the fields changed
// (for READ ALL); nochange: what was typed is not put in the file.  False
// if PA1 stops the macro.
func macroScreenRead(v *editor.View, nochange bool) (string, string, []readField, bool) {
    editor.MacroInRead = true
    defer func() { editor.MacroInRead = false }()
    // (a file the macro went to with IEDIT is the one shown and read,
    // not the one the screen had when the macro started)
    if screen.RingSwitch != nil && editor.Screens[screen.CurScr-1].View.Fd != screen.RingSwitch.Fd {
        screen.ShowInScreen(screen.CurScr, screen.RingSwitch)
    }
    for {
        a := screen.ScreenAttention()
        commands.ApplyOtherScreens(a)
        sv := editor.Screens[screen.CurScr-1].View
        pass := false
        switch a.Key {
        case "PA1":
            return "", "", nil, false
        case "RESIZE", "LSP", "COMPLETE", "ENDLINE", "HOMELINE", "SCROLLUP", "SCROLLDOWN",
            "SCROLLLEFT", "SCROLLRIGHT", "WHEELUP", "WHEELDOWN", "MARKDRAG", "PASTE", "TABEXPAND", "TABPUSH", "NEWLINE", "JOINNEXT", "JOINPREV", "UNDO", "RESETALL":
            pass = true
        default:
            pass = strings.HasPrefix(a.Key, "KEY:") || strings.HasPrefix(a.Key, "CHORD")
        }
        if pass {
            PassKey(sv, a)
            continue
        }
        opened := false
        if sv.Step == nil {
            editor.BeginStep(sv)
            opened = true
        }
        sv.PrefixIn = nil
        fields := readFields(a.Changed)
        if a.Key == "CLEAR" {
            sv.Cmdtext = ""
        } else if nochange {
            // (READ NOCHANGE: what was typed is stacked, not put in the
            // file -- the command line taken still)
            for _, f := range a.Changed {
                if f.Id.Kind == editor.FkCmd {
                    commands.ApplyChanges(sv, []*editor.Field{f})
                }
            }
        } else {
            commands.ApplyChanges(sv, a.Changed)
            commands.PrefixInput(sv, sv.PrefixIn, false)
        }
        if opened {
            editor.EndStep(sv)
        }
        text := sv.Cmdtext
        sv.Cmdtext = ""
        v.Msgs = nil
        sv.Msgs = nil
        return a.Key, text, fields, true
    }
}

// readFields is the fields READ ALL (NOCHANGE) stacks from those changed
// on the screen: file lines, prefix areas and reserved lines' input
// fields, top to bottom, left to right.
func readFields(changed []*editor.Field) []readField {
    var r []readField
    for _, f := range changed {
        var k string
        switch f.Id.Kind {
        case editor.FkData:
            k = "FIL"
        case editor.FkPrefix:
            k = "PRF"
        case editor.FkReserved:
            k = "RES"
        default:
            continue
        }
        r = append(r, readField{k, f.Row, f.Col, f.Id.L, utils.Trim(editor.TabCompress(f.Text))})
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
    if editor.Scr.Stty != "" {
        keys = screen.TtyIn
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
                screen.ScreensShow()
                screen.Paint()
                macroNamesShown = n
            }
        case l, ok := <-lines:
            if !ok || l.eof {
                return "", false, 0
            }
            return l.s, true, 0
        case r := <-editor.ExitAsked:
            editor.EmergencyExit(r.Why, r.Stack)
        case b, ok := <-keys:
            screen.TtyGot(b, ok)
            for screen.Kbhit() {
                k := screen.ReadkeyTty()
                if screen.IsPa1Key(k) {
                    sig := syscall.SIGTERM
                    if stops > 0 {
                        sig = syscall.SIGKILL
                    }
                    syscall.Kill(-pid, sig)
                    return "", true, stops + 1
                }
                screen.Kbd.Typeahead = append(screen.Kbd.Typeahead, k)
            }
        }
    }
}

// MACRO_SHOW is how long a macro runs before the screen shows its name.
const MACRO_SHOW = 250 * time.Millisecond

// ShortName is how the status row names a macro: its name, without
// a directory or .iedit/.xedit (a profile is run by its path).
func ShortName(name string) string {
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
    return strings.Join(editor.MacroNames, " > ")
}

// macroRc is the return code for a command, from the messages it gave.
func macroRc(v *editor.View, l int, ok bool) int {
    ms := v.Msgs[l:]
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

// TailBuffer keeps the end of what a process writes (its standard error,
// shown if it fails); the goroutine that copies it writes here while the
// editor may read it.
type TailBuffer struct {
    mu  sync.Mutex
    buf []byte
}

const tailMax = 8192

// Write keeps p, and of all written no more than the last tailMax
// bytes.
func (t *TailBuffer) Write(p []byte) (int, error) {
    t.mu.Lock()
    defer t.mu.Unlock()
    t.buf = append(t.buf, p...)
    if len(t.buf) > tailMax {
        t.buf = append([]byte(nil), t.buf[len(t.buf)-tailMax:]...)
    }
    return len(p), nil
}

// Lines is the last three lines written.
func (t *TailBuffer) Lines() []string {
    t.mu.Lock()
    defer t.mu.Unlock()
    l := utils.SplitLines(string(t.buf))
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
    sc := utils.Scan(s)
    if !sc.Match("#!") {
        return false
    }
    ws := utils.Cs(" \t")
    sc.Many(ws)
    p := sc.UptoOrEnd(ws)
    if editor.BasePart(p) == "env" {
        sc.Many(ws)
        for strings.HasPrefix(sc.Rest(), "-") {
            sc.UptoOrEnd(ws)
            sc.Many(ws)
        }
        p = sc.UptoOrEnd(ws)
    }
    b := utils.Lower(editor.BasePart(p))
    return strings.HasPrefix(b, "rexx") || strings.HasPrefix(b, "regina") || strings.HasPrefix(b, "oorexx")
}

// rexxName is the REXX interpreter chosen.
func rexxName() string {
    if rexxChoice == "" {
        rexxChoice = "AUTO"
        for _, d := range config.ConfigPath() {
            data, err := os.ReadFile(d + "/rexx")
            if err != nil {
                continue
            }
            rexxChoice = ""
            for _, s := range utils.SplitLines(string(data)) {
                s = utils.TrimCBoth(s, utils.Cs(" \t"))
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
        return config.HomePath(s), true
    }
    s = utils.Upper(s)
    switch s {
    case "OOREXX", "REGINA", "AUTO", "OFF":
        return s, true
    }
    return "", false
}

func IsExec(p string) bool {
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
        return n, IsExec(n)
    }
    names := []string{n}
    if n == "AUTO" {
        names = []string{"OOREXX", "REGINA"}
    }
    for _, d := range []string{config.ProgDir() + "/rexx/", config.LibexecDir() + "/"} {
        for _, x := range names {
            f := d + "iedit-rexx-" + utils.Lower(x)
            if IsExec(f) {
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

// SetRexx: REXX OOREXX|REGINA|AUTO|OFF|path.
func SetRexx(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    if len(w) > 1 {
        return editor.BadOperand(v, w[1])
    }
    x, ok := rexxValue(w[0])
    if !ok {
        return editor.BadOperand(v, s)
    }
    rexxChoice = x
    return editor.Succeed()
}

// QRexx: QUERY REXX.
func QRexx(v *editor.View, a string) (*editor.QRes, bool) {
    h, ok := rexxHost()
    if !ok {
        h = "(no interpreter)"
    }
    d := config.ProgDir() + "/"
    if strings.HasPrefix(h, d) {
        h = h[len(d):]
    }
    return editor.Qr("REXX", rexxName(), h)
}

func init() { editor.MacroFile = File }

func init() { editor.RunMacro = RunMacro }
