package main

// Regression tests for data loss, hangs and crashes found by review
// (REVIEW.md, 2026-11-26).

import (
    "bufio"
    "fmt"
    "io"
    "os"
    "os/exec"
    "path/filepath"
    "runtime"
    "strings"
    "syscall"
    "testing"
    "time"
    "unicode/utf8"
)

// A file that is there but cannot be read is not a new file: SAVE does
// not write the empty one over it.
func TestUnreadableFile(t *testing.T) {
    ut(t)
    if os.Geteuid() == 0 {
        t.Skip("root reads anything")
    }
    d := t.TempDir()
    writeFile(t, d+"/f", "secret\n")
    os.Chmod(d+"/f", 0)
    t.Cleanup(func() { os.Chmod(d+"/f", 0o644) })
    v := loadFile(d+"/f", false)
    check(t, "it says it cannot be read", strings.HasPrefix(msgOf(v), "Cannot read '"+d+"/f': "), true)
    _, ok := saveFile(v, "")
    check(t, "SAVE refuses", lastMsg(v, ok), "'"+d+"/f' could not be read: saving would replace it; use FFILE or SSAVE")
    os.Chmod(d+"/f", 0o644)
    check(t, "the file is as it was", fileText(d+"/f"), "secret\n")
    // a new file is still one
    w := loadFile(d+"/new", false)
    check(t, "a new file", msgOf(w), "New file")
}

// SPLIT at a column past the end of the line keeps the line.
func TestSplitPastEnd(t *testing.T) {
    ut(t)
    v := aview(t, []string{"hello", "x"})
    cmdSplit(v, "10")
    check(t, "SPLIT 10 on hello", joined(v), "hello||x")
    v = aview(t, []string{"hello", "x"})
    cmdSplit(v, "3 10")
    check(t, "SPLIT 3 10", joined(v), "he|llo||x")
}

// An empty match is not found past the zone or the line: COUNT /$/
// ends, and CHANGE // with the zone past the line leaves it.
func TestEmptyMatchPastZone(t *testing.T) {
    ut(t)
    v := aview(t, []string{"abc"})
    v.arbOn = true
    cmdCount(v, "/$/")
    // ($ alone is the shortest string, nothing: at columns 1 to 4)
    check(t, "COUNT /$/ with ARBCHAR ON ends", msgOf(v), "4 occurrence(s) on 1 line(s)")
    v = aview(t, []string{"abc"})
    v.zoneL, v.zoneR = 10, 20
    _, ok := cmdChange(v, "//X/")
    check(t, "CHANGE // with the zone past the line", joined(v)+" "+lastMsg(v, ok), "abc No line(s) changed")
    v = aview(t, []string{"", "abc"})
    cmdChange(v, "//> /")
    check(t, "CHANGE // on an empty line still inserts", joined(v), "> |abc")
}

// Byte FF is ÿ in a Latin-1 file (TABSIN OFF, as it is read): editing,
// saving and showing it keep it.
func TestLatin1Yuml(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/f", "caf\xE9 \xFF\nx\n")
    v := loadFile(d+"/f", false)
    check(t, "TABSIN OFF as read", v.fd.tabsin, 0)
    mergeLine(v, 2, "y", 1, nil)
    replaceLine(v, 1, v.lt(1)+"!")
    check(t, "QUERY CURLINE's raw text keeps it", rawLine(v, 1), "caf\xE9 \xFF!")
    saveFile(v, "")
    check(t, "saved with ÿ", fileText(d+"/f"), "caf\xE9 \xFF!\ny\n")
    check(t, "shown as ÿ", scrGlyph(0xFF, v.codec), "\xC3\xBF")
    // TABSIN off and on again keeps a file's tabs
    w := aview(t, []string{"a\tb"})
    w.fd.lines[0].text = tabExpand(w, w.lt(1))
    setTabsin(w, "off")
    check(t, "TABSIN OFF: the tab alone", w.lt(1), "a\tb")
    setTabsin(w, "on 4")
    check(t, "TABSIN ON 4: fillers again", w.lt(1), "a\t\xFF\xFFb")
}

// A change after SAVE in the same step is not saved: ALT counts it.
func TestChangeAfterSave(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/f", "a\n")
    v := loadFile(d+"/f", false)
    step(v, func() { runCmdline(v, "save#:1#c/a/b/") })
    check(t, "ALT after SAVE#C", v.fd.alt, 1)
    r, _ := cmdQuit(v, "")
    check(t, "QUIT warns", r+" "+msgOf(v), " File has been changed; type QQUIT to quit anyway")
    step(v, func() { runCmdline(v, "c/b/c/#save") })
    check(t, "C then SAVE: saved", v.fd.alt, 0)
}

// A file whose changes no journal keeps (JOURNAL OFF) gets an
// emergency copy; one whose journal keeps them does not.
func TestEmergencyCopyJournalOff(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/f", "a\n")
    v := loadFile(d+"/f", false)
    v.cur = 1
    step(v, func() { command(v, "c/a/b/", false, "") })
    journalFlush(v)
    check(t, "JOURNAL ON: the journal keeps it", emergencyCopy(v), "")
    command(v, "set journal off", false, "")
    p := emergencyCopy(v)
    check(t, "JOURNAL OFF: an emergency copy", p != "" && fileText(p) == "b\n", true)
    check(t, "% in its name is escaped", strings.Contains(emergencyCopy(loadFileNamed(t, d+"/5%x")), "5%%x"), true)
    // a failed flush (j.gap = true with j.file != nil): journalFlush retries
    // the full snapshot, and while j.gap stays set emergencyCopy saves it
    v2 := loadFile(d+"/f", false)
    v2.fd.alt = 1
    jf, err := os.CreateTemp(d, "gapj")
    if err != nil {
        t.Fatal(err)
    }
    defer jf.Close()
    v2.fd.journal = &JInfo{path: d + "/gap.j", file: jf, gap: true}
    check(t, "j.gap == true is not kept by journal", journalKeeps(v2), false)
    p2 := emergencyCopy(v2)
    check(t, "j.gap == true gets an emergency copy", p2 != "", true)
    journalFlush(v2)
    check(t, "journalFlush clears j.gap after Z snapshot", v2.fd.journal.gap, false)
    check(t, "once Z snapshot succeeds, journalKeeps is true", journalKeeps(v2), true)
}

func loadFileNamed(t *testing.T, name string) *View {
    writeFile(t, name, "a\n")
    v := loadFile(name, false)
    v.fd.alt = 1
    v.fd.journalOn = false
    return v
}

// Quitting a file this editor has not changed leaves another editor's
// journal of it alone.
func TestJournalOfAnother(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/f", "a\n")
    v := loadFile(d+"/f", false)
    j, _ := journalOf(v)
    // (another editor's, locked)
    other, err := os.OpenFile(j.path, os.O_WRONLY|os.O_CREATE, 0o600)
    if err != nil {
        t.Fatal(err)
    }
    defer other.Close()
    syscall.Flock(int(other.Fd()), syscall.LOCK_EX)
    other.WriteString("IEDIT JOURNAL 1\n")
    journalEnd(v)
    _, err = os.Stat(j.path)
    check(t, "the other editor's journal is still there", err == nil, true)
    // this editor's own goes when the file is saved
    w := loadFile(d+"/g", false)
    w.cur = 0
    step(w, func() { command(w, "input x", false, "") })
    journalFlush(w)
    jw, _ := journalOf(w)
    saveFile(w, "")
    _, err = os.Stat(jw.path)
    check(t, "its own journal is removed on SAVE", err != nil, true)
}

// UNDO after a change in the same step (DELETE 5#UNDO) undoes that
// change, rather than reversing an older step over it.
func TestUndoInStep(t *testing.T) {
    ut(t)
    v := aview(t, []string{"1", "2", "3", "4", "5"})
    step(v, func() { cmdChange(v, "/1/x/") })
    v.cur = 1
    step(v, func() { runCmdline(v, "delete 5#undo") })
    check(t, "DELETE 5#UNDO: the DELETE undone", joined(v), "x|2|3|4|5")
    cmdUndo(v, "")
    check(t, "then UNDO: the CHANGE", joined(v), "1|2|3|4|5")
    cmdRedo(v, "*")
    check(t, "REDO *: both again", joined(v), "")
}

// IGIT on a file only in memory says so (it crashed).
func TestGitMemoryFile(t *testing.T) {
    ut(t)
    v := loadFile("mem", true)
    command(v, "set igit on", false, "")
    for _, c := range []string{"igit", "igit status", "igit next", "igit diff", "igit refresh"} {
        _, ok := command(v, c, false, "")
        check(t, c+" on a memory file", lastMsg(v, ok), "IGIT: this file is only in memory")
    }
}

// Saving through a symbolic link to a file not yet there makes that
// file and keeps the link; a chain of links is followed.
func TestSaveThroughDanglingLink(t *testing.T) {
    ut(t)
    d := t.TempDir()
    os.Mkdir(d+"/sub", 0o755)
    os.Symlink("sub/link2", d+"/link")
    os.Symlink("missing.txt", d+"/sub/link2")
    v := loadFile(d+"/link", false)
    insertLines(v, 0, []string{"hello"}, nil)
    _, ok := saveFile(v, "")
    fi, _ := os.Lstat(d + "/link")
    check(t, "saved", lastMsg(v, ok), "ok")
    check(t, "the link is still a link", fi.Mode()&os.ModeSymlink != 0, true)
    check(t, "the file it names is made", fileText(d+"/sub/missing.txt"), "hello\n")
}

// A file's mode, setgid in a group of the user's own too, survives
// SAVE; the backup is made private, then given the file's mode.
func TestSaveModes(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/f", "a\n")
    g := otherGroup()
    if g < 0 {
        t.Skip("no second group to test setgid with")
    }
    if err := os.Chown(d+"/f", os.Geteuid(), g); err != nil {
        t.Skip("cannot give the file the group")
    }
    os.Chmod(d+"/f", 0o2750|os.ModeSetgid)
    v := loadFile(d+"/f", false)
    setBackup(v, "on")
    replaceLine(v, 1, "b")
    saveFile(v, "")
    fi, _ := os.Stat(d + "/f")
    check(t, "setgid kept", fi.Mode()&os.ModeSetgid != 0, true)
    check(t, "mode kept", fi.Mode().Perm(), os.FileMode(0o750))
    bi, _ := os.Stat(d + "/f.bak")
    check(t, "the backup has the file's mode", bi.Mode().Perm(), os.FileMode(0o750))
}

// A move stays in its file: MOVE BLOCK into another file is refused
// (COPY BLOCK copies), but it moves into another view of the same file;
// a prefix M and an F in different files do not meet, in two views of
// one file they do.
func TestMoveWithinItsFile(t *testing.T) {
    ut(t)
    internalClip(t)
    src := aview(t, []string{"keep", "x"})
    dst := loadFile("dst.txt", true)
    dst.fd.lines = makeLines([]string{"d"})
    old := ring
    ring = []*View{src, dst}
    t.Cleanup(func() { ring = old })
    bc(src, "mark line 1 1")
    _, ok := blockCopy(dst, "", "MOVE")
    check(t, "MOVE BLOCK to another file: refused", lastMsg(dst, ok),
        "MOVE BLOCK moves within the block's file; COPY BLOCK copies it to another")
    check(t, "both files as they were", joined(src)+" "+joined(dst), "keep|x d")
    sib := makeSibling(src)
    sib.aidpos = []int{2, 1}
    _, ok = blockCopy(sib, "", "MOVE")
    check(t, "MOVE BLOCK into another view of its file", lastMsg(sib, ok)+" "+joined(src), "ok x|keep")
    // prefix commands
    v := aview(t, []string{"1", "2", "3", "4"})
    w := makeSibling(v)
    pfx(v, pin{1, "m", false})
    pfx(w, pin{3, "f", false})
    check(t, "prefix M and F in two views of one file", joined(v), "2|3|1|4")
    a := aview(t, []string{"1", "2"})
    b := loadFile("b.txt", true)
    b.fd.lines = makeLines([]string{"b1"})
    pfx(a, pin{1, "m", false})
    pfx(b, pin{1, "f", false})
    check(t, "in different files they do not meet", joined(a)+" "+joined(b)+" "+pend(a)+" "+pend(b), "1|2 b1 1:M 1:F")
}

// A language server's edits: sorted right past line 32767, a character
// past the line's end its end (no padding), answers kept by server.
func TestLspEditsAndAnswers(t *testing.T) {
    ut(t)
    v := aview(t, repeatLines(40000, "x"))
    edit := func(line, ch, eline, ech int, text string) interface{} {
        return jdec(t, fmt.Sprintf(`{"range": {"start": {"line": %d, "character": %d}, "end": {"line": %d, "character": %d}}, "newText": %q}`,
            line, ch, eline, ech, text))
    }
    // two edits that add a line each, far apart: applied from the bottom
    lspApplyEdits(v, JArr{edit(39999, 1, 39999, 1, "B\n"), edit(5, 0, 5, 0, "A\n")}, "utf-16")
    check(t, "the edit above line 32768 in its place", v.lt(6)+" "+v.lt(40001), "A xB")
    w := aview(t, []string{"abc", "def"})
    lspApplyEdits(w, JArr{edit(0, 2147483647, 0, 2147483647, "!")}, "utf-16")
    check(t, "a character past the end is the end", w.lt(1), "abc!")
    // answers are the server's that the request went to
    a, b := &LspSrv{}, &LspSrv{}
    lsp.answers[lspAnsKey{a, 1}] = JObj{"result": "from A"}
    _, theirs := lsp.answers[lspAnsKey{b, 1}]
    check(t, "server B's request 1 is not answered by A's", theirs, false)
    delete(lsp.answers, lspAnsKey{a, 1})
}

// A macro leaves nothing behind: no goroutine per run, and its nesting
// undone even when a command it runs fails with a run-time error.
func TestMacroCleanup(t *testing.T) {
    ut(t)
    d := t.TempDir()
    t.Setenv("IEDIT_PATH", d)
    writeFile(t, d+"/quick.iedit", "#!/bin/sh\necho 'EXIT 0'\nread r\n")
    os.Chmod(d+"/quick.iedit", 0o755)
    v := aview(t, []string{"a"})
    command(v, "quick", false, "")
    time.Sleep(200 * time.Millisecond)
    before := runtime.NumGoroutine()
    for i := 0; i < 30; i++ {
        command(v, "quick", false, "")
    }
    time.Sleep(300 * time.Millisecond)
    check(t, "no goroutine left per run", runtime.NumGoroutine()-before <= 2, true)
    // a command that fails with a run-time error, for this test only
    old := commands
    commands = append([]cmdEntry{{"ZZPANIC", 7, func(v *View, s string) (string, bool) { panic("test") }}}, commands...)
    t.Cleanup(func() { commands = old })
    writeFile(t, d+"/boom.iedit", "#!/bin/sh\necho 'CMD zzpanic'\nread r\necho 'EXIT 0'\n")
    os.Chmod(d+"/boom.iedit", 0o755)
    depth := macroDepth
    func() {
        defer func() { recover() }()
        command(v, "boom", false, "")
    }()
    check(t, "the nesting undone after a run-time error", macroDepth, depth)
}

// While a macro reads, news from a language server (or a file changed)
// keeps the macro's prompt once, not doubled each time.
func TestMacroReadMessages(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a"})
    v.msgs = []string{"Type a name:"}
    for i := 0; i < 5; i++ {
        macroPassKey(v, &Aid{key: "LSP"})
    }
    check(t, "the prompt once", strings.Join(v.msgs, "|"), "Type a name:")
}

// Stopping a language server that will not end does not hang the
// editor; its files' semantic state is cleared, and it is let go.
func TestLspStopStubborn(t *testing.T) {
    ut(t)
    // (a server that ignores SIGTERM; it says when it is ready to)
    c := exec.Command("sh", "-c", "trap '' TERM; echo ready; while :; do sleep 1; done")
    c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
    in, err := c.StdinPipe()
    out, err2 := c.StdoutPipe()
    if err != nil || err2 != nil || c.Start() != nil {
        t.Skip("cannot start sh")
    }
    buf := make([]byte, 6)
    if _, err := io.ReadFull(out, buf); err != nil {
        t.Skip("sh did not start")
    }
    msgs := make(chan []byte)
    close(msgs)
    v := aview(t, []string{"x"})
    s := &LspSrv{cmd: c, pid: c.Process.Pid, out: in, msgs: msgs, state: "starting",
        docs: map[string]*FData{"file:///x": v.fd}}
    v.fd.lsp, v.fd.semReq = s, &SemReq{1, 1}
    lsp.servers = append(lsp.servers, s)
    t0 := time.Now()
    done := make(chan struct{})
    go func() { lspStop(s); close(done) }()
    select {
    case <-done:
    case <-time.After(6 * time.Second):
        t.Fatal("lspStop did not come back")
    }
    check(t, "stopped within a few seconds", time.Since(t0) < 5*time.Second, true)
    check(t, "its file's semantic request cleared", v.fd.semReq == nil, true)
    found := false
    for _, x := range lsp.servers {
        found = found || x == s
    }
    check(t, "no longer among the servers", found, false)
}

// Stopping a ready server that dies during shutdown does not double-wait or
// kill a reaped PID; lspShutdown stops every server in lsp.servers; and
// workspace/applyEdit ignores dropped sibling lsp.view.
func TestLspLifecycleAndSibling(t *testing.T) {
    ut(t)
    startDeadOnShutdown := func() *LspSrv {
        c := exec.Command("sh", "-c", "read line; exit 0")
        c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
        in, err := c.StdinPipe()
        outp, childOut, err2 := os.Pipe()
        if err != nil || err2 != nil {
            t.Skip("pipe failed")
        }
        c.Stdout = childOut
        if c.Start() != nil {
            t.Skip("cannot start sh")
        }
        childOut.Close()
        msgs := make(chan []byte, 4)
        go func() {
            defer outp.Close()
            lspReader(outp, msgs)
        }()
        return &LspSrv{conf: &LspConf{name: "sh"}, cmd: c, pid: c.Process.Pid,
            out: newPipeWriter(in), msgs: msgs, errs: &tailBuffer{}, state: "ready", enc: "utf-16",
            docs: map[string]*FData{}, semreqs: map[int]*FData{}, occreqs: map[int]occReq{}}
    }
    s := startDeadOnShutdown()
    lsp.servers = append(lsp.servers, s)
    check(t, "lspStop when server dies during shutdown", lspStop(s), true)
    check(t, "removed from lspServers", len(lsp.servers), 0)

    // lspShutdown stops all servers even as lspStop shrinks lsp.servers
    for i := 0; i < 3; i++ {
        lsp.servers = append(lsp.servers, startDeadOnShutdown())
    }
    lspShutdown()
    check(t, "lspShutdown stops every server", len(lsp.servers), 0)

    // workspace/applyEdit uses an active view when sibling lsp.view is dropped
    d := t.TempDir()
    writeFile(t, d+"/a.go", "package main\n")
    v1 := loadFile(d+"/a.go", false)
    v1.fd.lspURI = lspURI(v1.fname)
    v2 := makeSibling(v1)
    ring = []*View{v1}
    screensInit(v1)
    lsp.view = v2
    t.Cleanup(func() {
        ring, screens, lsp.view, lsp.servers = nil, nil, nil, nil
    })
    dropView(v2)
    req := JObj{
        "jsonrpc": "2.0",
        "id":      float64(1),
        "method":  "workspace/applyEdit",
        "params": JObj{
            "edit": JObj{
                "documentChanges": JArr{
                    JObj{"kind": "create", "uri": v1.fd.lspURI},
                },
            },
        },
    }
    s2 := &LspSrv{conf: &LspConf{name: "sh"}, out: newPipeWriter(nopWriteCloser{}), docs: map[string]*FData{}}
    defer s2.out.Close()
    lspServerRequest(s2, req)
    check(t, "dropped sibling gets no message", len(v2.msgs), 0)
    check(t, "active ring view gets the message", len(v1.msgs) > 0, true)
}

type nopWriteCloser struct{}

func (nopWriteCloser) Write(p []byte) (int, error) { return len(p), nil }
func (nopWriteCloser) Close() error                { return nil }

// Symlink target resolution (.. across symlinked parent, symlink loops),
// atomic autosave, renameFile/UNNAMED/journalCheck recovery edges, UTF-8
// pathFileName truncation, and profile QUIT cleanup.
func TestSaveLinksAndRename(t *testing.T) {
    ut(t)
    d := t.TempDir()
    // linkTarget: .. after a symlinked dir resolves through the dir's target
    os.MkdirAll(d+"/real/sub", 0o755)
    os.MkdirAll(d+"/other", 0o755)
    os.Symlink(d+"/real/sub", d+"/other/dirlink")
    writeFile(t, d+"/real/target.txt", "old\n")
    os.Symlink("../target.txt", d+"/other/dirlink/filelink")
    v := loadFile(d+"/other/dirlink/filelink", false)
    replaceLine(v, 1, "new")
    _, ok := saveFile(v, "")
    check(t, "save through symlink in symlinked dir", lastMsg(v, ok), "ok")
    check(t, "target updated through symlinked parent", fileText(d+"/real/target.txt"), "new\n")

    // linkTarget: symlink loop fails cleanly without replacing the symlink
    os.Symlink("loopB", d+"/loopA")
    os.Symlink("loopA", d+"/loopB")
    vl := loadFile(d+"/loopA", false)
    insertLines(vl, 0, []string{"bad"}, nil)
    _, ok = cmdSsave(vl, "")
    check(t, "symlink loop save fails", ok, false)
    fi, err := os.Lstat(d + "/loopA")
    check(t, "symlink loop kept", err == nil && fi.Mode()&os.ModeSymlink != 0, true)

    // autosaveCheck writes atomically (existing autosave kept if rename/temp fails)
    asFile := d + "/as.txt"
    writeFile(t, asFile, "v1\n")
    va := loadFile(asFile, false)
    command(va, "set autosave 1", false, "")
    va.fd.alt = 1
    autosaveCheck(va)
    ap, _ := autosavePath(va, true)
    check(t, "autosave created", fileText(ap), "v1\n")
    if os.Geteuid() != 0 {
        replaceLine(va, 1, "v2")
        va.fd.alt = 2
        asDir := filepathDir(ap)
        os.Chmod(asDir, 0o555)
        t.Cleanup(func() { os.Chmod(asDir, 0o700) })
        autosaveCheck(va)
        check(t, "prior autosave preserved when createBeside fails", fileText(ap), "v1\n")
        os.Chmod(asDir, 0o700)
    }

    // UNNAMED -> SAVE UNNAMED refuses overwriting existing file named UNNAMED
    wd, _ := os.Getwd()
    t.Chdir(d)
    _ = wd
    writeFile(t, d+"/UNNAMED", "disk\n")
    vm := loadFile("UNNAMED", true)
    vm.fd.lines = makeLines([]string{"mem"})
    _, ok = command(vm, "save UNNAMED", false, "")
    check(t, "SAVE UNNAMED refuses overwrite", lastMsg(vm, ok), "'UNNAMED' already exists; use FFILE or SSAVE")
    check(t, "disk UNNAMED kept", fileText(d+"/UNNAMED"), "disk\n")

    // UNNAMED edited -> SET FNAME adopts journal with gap so flush captures edits
    replaceLine(vm, 1, "edited-mem")
    vm.fd.alt++
    setFname(vm, "adopted")
    journalFlush(vm)
    j, _ := journalOf(vm)
    _, err = os.Stat(j.path)
    check(t, "renamed UNNAMED writes journal", err == nil && !j.gap, true)
    journalEnd(vm)

    // renameFile clears stale noread and offers target recovery slots; full
    // slots (1..9) prevent overwriting p and still offer existing journals
    writeFile(t, d+"/unreadable", "secret\n")
    if os.Geteuid() != 0 {
        os.Chmod(d+"/unreadable", 0)
        t.Cleanup(func() { os.Chmod(d+"/unreadable", 0o644) })
        vu := loadFile(d+"/unreadable", false)
        setFname(vu, "fresh")
        insertLines(vu, 0, []string{"fresh-data"}, nil)
        _, ok = saveFile(vu, "")
        check(t, "rename clears stale noread", lastMsg(vu, ok), "ok")
    }
    writeFile(t, d+"/src.txt", "src\n")
    writeFile(t, d+"/full.txt", "dst\n")
    vj := loadFile(d+"/full.txt", false)
    jf2, _ := journalOf(vj)
    os.MkdirAll(recoverDir(jf2), 0o700)
    for k := 1; k <= 9; k++ {
        rp := jf2.path
        _ = rp
        base := recoverDir(jf2) + "/" + basePart(jf2.path)
        if k > 1 {
            base += "." + itoa(k)
        }
        writeFile(t, base, "IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nZ 1\nold\n")
    }
    writeFile(t, jf2.path, "IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nZ 1\nkeep-live\n")
    vj2 := loadFile(d+"/full.txt", false)
    check(t, "journalCheck still offers recovery when slots 1..9 full", vj2.fd.journal.recover != "" && vj2.fd.journal.off, true)
    vs := loadFile(d+"/src.txt", false)
    replaceLine(vs, 1, "S")
    journalFlush(vs)
    vs.msgs = nil
    setFname(vs, "full")
    check(t, "renameFile refuses overwriting p when slots 1..9 full", vs.fd.journal.off && fileText(jf2.path) == "IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nZ 1\nkeep-live\n", true)

    // pathFileName keeps valid UTF-8 across the 150-byte cut
    longPrefix := strings.Repeat("a", 65) + "/" + strings.Repeat("é", 80) + "/file"
    pf := pathFileName(longPrefix)
    check(t, "pathFileName stays valid UTF-8", utf8.ValidString(pf), true)

    // cmdIedit profile QUIT calls journalEnd and blockForget
    writeFile(t, d+"/xq.txt", "one\n")
    writeFile(t, d+"/xq.rc", "c/one/TWO/\nmark line 1 1\nqquit\n")
    orig := loadFile(d+"/other.txt", true)
    ring = []*View{orig}
    t.Cleanup(func() { ring = nil; resetBlock() })
    command(orig, "xedit "+d+"/xq.txt (profile "+d+"/xq.rc", false, "")
    check(t, "XEDIT profile QUIT cleans block", blk == nil, true)
    jp, _ := journalPath(d + "/xq.txt")
    _, err = os.Stat(jp)
    check(t, "XEDIT profile QUIT cleans journal", err != nil, true)
}

func filepathDir(p string) string {
    return strings.TrimSuffix(dirPart(p), "/")
}

// An emergency exit asked for by another goroutine (a run-time error
// there, a signal) is handed to the main goroutine, which owns the
// editor's state.
func TestExitHandedToMain(t *testing.T) {
    go func() {
        defer crashGuard()
        panic("in a goroutine")
    }()
    select {
    case r := <-exitAsked:
        check(t, "the main goroutine is asked", r.why, "internal error: in a goroutine")
        check(t, "with the stack", len(r.stack) > 0, true)
    case <-time.After(2 * time.Second):
        t.Fatal("not handed to the main goroutine")
    }
    check(t, "not made off the main goroutine", exitOffMain.Load(), false)
}

func TestCodecSlotRollbackAndFFGuards(t *testing.T) {
    ut(t)
    c := newCodec("UTF8")
    // Fill 126 of the 127 internal slots (128..253), leaving 1 slot (254).
    for i := 0; i < 126; i++ {
        if _, ok := utf8Internal(c, string(rune(0x0100+i))); !ok {
            t.Fatalf("failed pre-allocating slot %d", i)
        }
    }
    // Line needing 2 new runes overflows at the second and must roll back the first.
    _, ok := decodeLine(c, string(rune(0x0200))+string(rune(0x0201)))
    check(t, "decodeLine fails when slots exhaust", ok, false)
    check(t, "decodeLine rolls back nextb on overflow", c.nextb, 254)
    _, hasFirst := c.enc[string(rune(0x0200))]
    check(t, "decodeLine removes partial enc entry", hasFirst, false)

    // Invalid UTF-8 byte rejects cleanly without consuming slots or leaking raw byte.
    _, ok = decodeLine(c, string(rune(0x0202))+"\xff")
    check(t, "decodeLine rejects invalid UTF-8", ok, false)
    check(t, "decodeLine rolls back nextb on invalid UTF-8", c.nextb, 254)

    // UI filenames / completion lists must not consume slots in v.codec.
    v := aview(t, []string{"x"})
    v.codec = c
    v.fname = "/tmp/" + string(rune(0x0300)) + string(rune(0x0301)) + ".txt"
    id, idc := idName(v)
    check(t, "idName caches idCodec without consuming v.codec slots", c.nextb, 254)
    check(t, "idName encodes via separate idCodec", idc != c && encodeLine(idc, id) == v.fname, true)
    completeList(v, []string{string(rune(0x0302)) + ".go"})
    check(t, "completeList does not consume v.codec slots", c.nextb, 254)

    // In LATIN1/BYTES with TABSIN ON, 0xFF (ÿ) cannot enter as content.
    vl := aview(t, []string{"ab"})
    vl.codec = newCodec("LATIN1")
    _, ok = codecInput(vl.codec, "ÿ")
    check(t, "LATIN1 codecInput rejects ÿ while TABSIN ON", ok, false)
    lat, ok := fromUTF8(vl, "aÿé\xff")
    check(t, "LATIN1 fromUTF8 converts ÿ and bad byte to ?", ok && lat == "a?\xe9?", true)
    _, ok = hexChar(vl, 255)
    check(t, "LATIN1 hexChar rejects 255 while TABSIN ON", ok, false)
    vl.fd.tabsin = 8
    vl.ln(1).text = tabNormalize(vl, "\tx")
    raw, ok := firstRaw(vl)
    check(t, "firstRaw strips TAB_FILL", ok && raw == "\tx", true)

    // TABSIN OFF: byte FF is content, not tab filler.
    bc(vl, "set tabsin off")
    _, ok = codecInput(vl.codec, "ÿ")
    check(t, "LATIN1 codecInput accepts ÿ under TABSIN OFF", ok, true)
    c255, ok := hexChar(vl, 255)
    check(t, "LATIN1 hexChar accepts 255 under TABSIN OFF", ok && c255 == "\xff", true)
    vl.ln(1).text = "a\xffb"
    a := &Aid{fld: &Field{id: fidLC("DATA", 1, 1), len: 10}, off: 2}
    cur := afterTab(vl, a)
    check(t, "afterTab does not skip literal 0xFF under TABSIN OFF", cur.off, 3)

    // UTF8 file still allows hex U+00FF (ÿ) even with TABSIN ON.
    vu := aview(t, []string{"x"})
    u255, ok := hexChar(vu, 255)
    check(t, "UTF8 hexChar still allows 255", ok && toUTF8(vu, u255) == "ÿ", true)

    // Undo / redo across SET TABSIN OFF and width changes never leaks TAB_FILL.
    vt := aview(t, []string{"\ta", "b", "\tc"})
    vt.fd.tabsin = 8
    for i := 1; i <= vt.nl(); i++ {
        vt.ln(i).text = tabNormalize(vt, vt.lt(i))
    }
    beginStep(vt)
    replaceLine(vt, 1, "\tX")
    deleteLines(vt, 3, 1)
    endStep(vt)
    bc(vt, "set tabsin off")
    cmdUndo(vt, "")
    check(t, "UNDO R after TABSIN OFF strips TAB_FILL", vt.lt(1), "\ta")
    check(t, "UNDO D after TABSIN OFF strips TAB_FILL", vt.lt(3), "\tc")
    bc(vt, "set tabsin on 4")
    cmdRedo(vt, "")
    check(t, "REDO R under TABSIN 4 re-expands to width 4", vt.lt(1), "\t\xff\xff\xffX")
    cmdUndo(vt, "")
    check(t, "UNDO D under TABSIN 4 restores to width 4", vt.lt(3), "\t\xff\xff\xffc")
}

func TestLatin1QueryTitleProfileAndMacro(t *testing.T) {
    ut(t)
    savedTitleFmt, savedTitleOn := termTitle.format, termTitle.on
    t.Cleanup(func() { termTitle.format, termTitle.on = savedTitleFmt, savedTitleOn })

    v := aview(t, []string{"caf\xe9 = 1"})
    v.codec = newCodec("LATIN1")
    v.codec.ff = false
    v.cur = 1
    v.reserved["1"] = Reserved{text: "r\xe9s"}
    keysOf(v)["PF1"] = &PfDef{mode: "ONLY", str: "l/caf\xe9/"}
    keymapOf(v).cmd["F2"] = "c/\xe9/e/"
    keymapOf(v).sep["F2"] = "sep\xe9"
    keysOf(v)["ENTER"] = &PfDef{mode: "BEFORE", str: "m/\xe9/"}
    v.fd.history = []string{"l/\xe9/"}

    for _, tc := range []struct {
        q, want string
    }{
        {"curline", "M 12 café = 1 OFF OLD 0"},
        {"=", "l/é/"},
        {"reserved *", "1 DEFAULT NONE PS0 NOHIGH rés"},
        {"pf 1", "ONLY l/café/"},
        {"key F2", "F2 KEYDEF sepé c/é/e/"},
        {"enter", "BEFORE m/é/"},
    } {
        r, ok := queryGet(v, tc.q)
        check(t, "queryGet "+tc.q+" ok", ok, true)
        check(t, "queryGet "+tc.q+" UTF-8", strings.Join(r.vals, " "), tc.want)
    }

    v.msgs = nil
    cmdExtract(v, "/curline/")
    check(t, "cmdExtract encodes message in LATIN1", msgOf(v),
        "curline.0=6 curline.1=M curline.2=12 curline.3=caf\xe9 = 1 curline.4=OFF curline.5=OLD curline.6=0")

    v.msgs = nil
    v.mask = "caf\xe9"
    cmdStatus(v, "")
    check(t, "cmdStatus converts UTF-8 status lines to LATIN1 msgs",
        strings.Contains(strings.Join(v.msgs, "\n"), "MASK caf\xe9"), true)
    v.msgs = nil
    v.lastmsg = v.reserved["1"].text
    r, _ := queryGet(v, "lastmsg")
    check(t, "lastmsg converts LATIN1 to UTF-8", r.vals[0], "rés")

    // setTitle stores UTF-8 regardless of view codec.
    bc(v, fromUTF8Or(v, "set title on café"))
    rt, _ := queryGet(v, "title")
    check(t, "QUERY TITLE UTF-8", strings.Join(rt.vals, " "), "ON café")

    // synRuleAt token output is UTF-8 without 0xFF.
    bc(v, "set syntax c")
    v.fd.tabsin = 8
    v.ln(1).text = tabNormalize(v, "\t\"x\tcaf\xe9\"")
    sr := strings.Join(synRuleAt(v, 1, 9), "\n")
    check(t, "synRuleAt returns UTF-8 token without TAB_FILL", strings.Contains(sr, "café") && !strings.Contains(sr, "\xff"), true)

    // runProfileArgs converts UTF-8 args for LATIN1 views.
    md := t.TempDir()
    prof := md + "/prof.rc"
    writeFile(t, prof, "c/é/E/\n")
    v.fd.tabsin = 0
    v.ln(1).text = "caf\xe9"
    runProfileArgs(v, prof, "")
    check(t, "runProfileArgs UTF-8 command updates LATIN1 text", v.lt(1), "cafE")

    // Macro CMD and EXTRACT convert UTF-8 commands/targets for LATIN1 views.
    t.Setenv("IEDIT_PATH", md)
    mp := md + "/lat.iedit"
    writeFile(t, mp, "#!/bin/sh\necho 'CMD c/é/e/'\nread r\necho 'EXTRACT /curline/'\nread r\necho 'MSG d\xc3\xa9j\xc3\xa0'\nread r\n")
    os.Chmod(mp, 0o755)
    v.ln(1).text = "caf\xe9"
    v.msgs = nil
    _, ok := command(v, "lat", false, "")
    check(t, "LATIN1 macro succeeds", ok, true)
    check(t, "LATIN1 macro CMD replaces UTF-8 in LATIN1", v.lt(1), "cafe")
    check(t, "LATIN1 macro MSG stores LATIN1 bytes", msgOf(v), "d\xe9j\xe0")
}

func TestUntabEditingBoundaries(t *testing.T) {
    ut(t)
    t.Cleanup(func() { resetBlock() })

    // SHIFT right and left crossing zone boundary inside TAB_FILL
    v := aview(t, []string{"\tabc"})
    v.fd.tabsin = 8
    v.ln(1).text = tabNormalize(v, "\tabc")
    bc(v, "set zone 3 *")
    check(t, "shiftLine > untabs across zone", shiftLine(v, v.lt(1), 2, ">"), "          abc")
    check(t, "shiftLine < untabs at zone and z+n", shiftLine(v, v.lt(1), 2, "<"), "      abc")

    // CDELETE partially inside tab, and cdeleteLines across partial tabs
    v = aview(t, []string{"\tabc", "\txyz"})
    v.fd.tabsin = 8
    v.ln(1).text = tabNormalize(v, "\tabc")
    v.ln(2).text = tabNormalize(v, "\txyz")
    v.cur, v.colptr = 1, 1
    bc(v, "cdelete :4")
    check(t, "CDELETE :1..:4 untabs to spaces", v.lt(1), "     abc")
    v.ln(1).text = tabNormalize(v, "\tabc")
    v.cur, v.colptr = 1, 3
    bc(v, "cdelete :6")
    check(t, "CDELETE :3..:6 untabs start and keeps spaces", v.lt(1), "     abc")

    v.ln(1).text = tabNormalize(v, "\tabc")
    v.ln(2).text = tabNormalize(v, "\txyz")
    v.cur, v.colptr = 1, 4
    cdeleteLines(v, 2, 6)
    check(t, "cdeleteLines across partial tabs", v.lt(1), "      xyz")

    // CHANGE inside zone mid-tab vs CHANGE /\t/X/ whole tab
    v = aview(t, []string{"\tabc", "\tabc"})
    v.fd.tabsin = 8
    v.ln(1).text = tabNormalize(v, "\tabc")
    v.ln(2).text = tabNormalize(v, "\tabc")
    v.cur = 1
    bc(v, "set zone 3 *")
    bc(v, "change //X/ 1 1")
    check(t, "CHANGE mid-tab untabs instead of leaving TAB_FILL", v.lt(1), "  X      abc")
    bc(v, "set zone 1 *")
    v.cur = 2
    bc(v, "change /\t/X/ 1 1")
    check(t, "CHANGE whole tab replaces without extra spaces", v.lt(2), "Xabc")

    // SPLIT and JOIN across partial tabs and COL target inside tab
    v = aview(t, []string{"\tabc"})
    v.fd.tabsin = 8
    v.ln(1).text = tabNormalize(v, "\tabc")
    v.cur = 1
    bc(v, "split 3")
    check(t, "SPLIT 3 untabs left part", v.lt(1), "")
    check(t, "SPLIT 3 untabs right part without orphan TAB_FILL", v.lt(2), "      abc")

    v = aview(t, []string{"\tabc", "\txyz"})
    v.fd.tabsin = 8
    v.ln(1).text = tabNormalize(v, "\tabc")
    v.ln(2).text = tabNormalize(v, "\txyz")
    v.cur = 1
    bc(v, "join 3")
    check(t, "JOIN 3 untabs around join range", v.lt(1), "  \t\xff\xff\xff\xff\xffxyz")

    // STREAM block delete starting/ending mid-tab
    v = aview(t, []string{"\tabc", "\txyz"})
    v.fd.tabsin = 8
    v.ln(1).text = tabNormalize(v, "\tabc")
    v.ln(2).text = tabNormalize(v, "\txyz")
    v.marks["BLOCK1"] = 1
    v.marks["BLOCK2"] = 2
    blk = &MBlock{fd: v.fd, view: v, kind: "STREAM", c1: 3, c2: 5}
    blockDelete(v, true)
    check(t, "STREAM blockDelete mid-tab untabs both ends", v.lt(1), "     xyz")
}

func TestCommandAndEdgeFixes(t *testing.T) {
    ut(t)
    t.Cleanup(func() { resetBlock() })

    // R2-1: SET PF 5 TOP and SET PA 1 BOTTOM with leading space
    v := aview(t, []string{"one", "two"})
    bc(v, "set pf 5 top")
    check(t, "SET PF 5 TOP works", q(v, "pf 5"), "PF5 BEFORE top")
    bc(v, "set pa 1 bottom")
    check(t, "SET PA 1 BOTTOM works", q(v, "pa 1"), "PA1 BEFORE bottom")

    // R2-2: HEXTYPE clamps verifyR to line length
    v = aview(t, []string{"hello"})
    bc(v, "set verify 1 20")
    v.cur = 1
    v.msgs = nil
    bc(v, "hextype")
    check(t, "HEXTYPE outputs hex and char lines past verifyR",
        strings.Join(v.msgs, "|"), "68656C6C 6F|h e l l  o")

    // R2-3: PUT rejects trailing tokens after quoted fileid, keeps unquoted spaces
    d := t.TempDir()
    v = aview(t, []string{"a", "b", "c", "d", "e"})
    v.cur = 1
    _, ok := command(v, `put 5 "`+d+`/q.txt" extra`, false, "")
    check(t, "PUT quoted extra rejects trailing operand", ok, false)
    _, err := os.Stat(d + "/q.txt")
    check(t, "PUT quoted extra does not write file", err != nil, true)
    _, ok = command(v, `put 5 "`+d+`/q.txt"`, false, "")
    check(t, "PUT quoted exact succeeds", ok, true)
    _, err = os.Stat(d + "/q.txt")
    check(t, "PUT quoted writes file", err == nil, true)
    _, ok = command(v, "put 5 "+d+"/unquoted with spaces.txt", false, "")
    check(t, "PUT unquoted spaces succeeds", ok, true)
    _, err = os.Stat(d + "/unquoted with spaces.txt")
    check(t, "PUT unquoted writes file", err == nil, true)

    // R2-4: Partially overlapping vertical BOX moves are rejected without altering the file
    v = aview(t, []string{"12345678", "abcdefgh", "ijklmnop"})
    bc(v, "mark box 2 2 3 3")
    check(t, "MOVE BLOCK BOX partial top overlap rejected", bc(v, "move block", 1, 7), "ERROR The cursor is in the block")
    check(t, "file intact after rejected partial BOX move", joined(v), "12345678|abcdefgh|ijklmnop")

    v = aview(t, []string{"12345678", "abcdefgh", "ijklmnop", "qrstuvwx"})
    bc(v, "mark box 2 2 3 3")
    check(t, "MOVE BLOCK BOX partial bottom overlap rejected", bc(v, "move block", 3, 7), "ERROR The cursor is in the block")
    check(t, "file intact after rejected partial bottom BOX move", joined(v), "12345678|abcdefgh|ijklmnop|qrstuvwx")

    // R2-5: SET RANGE rejects empty/out-of-bounds ranges instead of inverted bounds
    v = aview(t, []string{"a", "b", "c", "d", "e"})
    _, ok = setRange(v, ":0 :0")
    check(t, "SET RANGE :0 :0 rejected", ok, false)
    check(t, "RANGE untouched after :0 :0", fmt.Sprint(v.rangeLo, v.rangeHi), "0 0")
    _, ok = setRange(v, ":6 :6")
    check(t, "SET RANGE :6 :6 rejected", ok, false)
    ve := aview(t, nil)
    _, ok = setRange(ve, ":0 :0")
    check(t, "SET RANGE :0 :0 rejected on empty file", ok, false)

    // R2-9: setKey validates before deleting existing KEYDEF/COMMAND binding
    v = aview(t, []string{"x"})
    _, ok = command(v, "set key C-C BOGUS", false, "")
    check(t, "SET KEY invalid function fails", ok, false)
    check(t, "SET KEY failure preserves existing binding", q(v, "key C-C"), "KEY C-C COMMAND CLIPBOARD COPY")

    // R2-25: SHIFT 0 BLOCK, quitRC --5, SET SYNONYM 2foo/123, SCHANGE unchanged, subn n<0
    v = aview(t, []string{"abcd", "efgh"})
    bc(v, "mark box 1 1 2 2")
    alt := v.fd.alt
    _, ok = command(v, "shift left 0 block", false, "")
    check(t, "SHIFT 0 BLOCK succeeds without incrementing alt", ok && v.fd.alt == alt, true)

    _, ok = quitRC("--5")
    check(t, "quitRC rejects --5", ok, false)
    rc, ok := quitRC("-5")
    check(t, "quitRC accepts -5", ok && rc == -5, true)

    bc(v, "set synonym GO 2foo")
    check(t, "SET SYNONYM GO 2foo treats 2foo as def", q(v, "synonym GO"), "SYNONYM GO 2 2foo")
    bc(v, "set synonym GO 123")
    check(t, "SET SYNONYM GO 123 does not erase GO", q(v, "synonym GO"), "SYNONYM GO 2 123")
    bc(v, "set synonym GO")
    check(t, "SET SYNONYM GO removes GO", q(v, "synonym GO"), "SYNONYM GO 2 GO")

    v = aview(t, []string{"1234a"})
    v.cur = 1
    bc(v, "set trunc 5")
    bc(v, "set spill off")
    cmdSchange(v, "", "c/a/ab/")
    v.aidpos = []int{1, 5}
    alt = v.fd.alt
    schangeChange(v)
    check(t, "SCHANGE truncated back to original does not bump alt", v.lt(1) == "1234a" && v.fd.alt == alt, true)

    check(t, "subn negative length returns empty", subn("hello", 1, -1), "")
}

func TestScrReadKeyPrecedenceAndPa1(t *testing.T) {
    ut(t)
    savedOut := out
    out = bufio.NewWriter(io.Discard)
    t.Cleanup(func() {
        out = savedOut
        kbd.typeahead = nil
        scr.fields, scr.fieldAt, scr.sig, scr.prev, scr.undo = nil, nil, nil, nil, nil
        scr.aidkeys, scr.keyfunc, scr.keycmd, scr.keysep, baseKeys = nil, nil, nil, nil, nil
        scr.insert = false
        screens = nil
        ring = nil
    })
    scr.rows, scr.cols = 24, 80
    v := aview(t, []string{"abcdef"})
    v.cur = 1
    ring = []*View{v}
    screensInit(v)
    fs, crow, ccol := layout(v, 1, 1, 24, 80, "draw")
    scrSet(fs, crow, ccol)
    useKeys(keymapOf(v))

    // Locate text row/col and command line row/col
    var textRow, textCol, cmdRow, cmdCol int
    for _, f := range scr.fields {
        if f.id.kind == "DATA" && !f.prot && textRow == 0 {
            textRow, textCol = f.row, f.col
        }
        if f.id.kind == "CMD" && cmdRow == 0 {
            cmdRow, cmdCol = f.row, f.col
        }
    }

    // SET KEY A-1 overrides PA1 cleanly
    check(t, "default A-1 is PA1", isPa1Key("A-1"), true)
    bc(v, "set key A-1 command TOP")
    useKeys(keymapOf(v))
    check(t, "command override stops A-1 acting as PA1", isPa1Key("A-1"), false)
    bc(v, "set key A-1 NONE")
    useKeys(keymapOf(v))
    check(t, "NONE override stops A-1 acting as PA1", isPa1Key("A-1"), false)

    // SET KEY F1 CURSORLEFT + SET KEY UP NONE + SET KEY ESC NONE + SET KEY ENTER NONE:
    // none submits ENTER, F1 moves left instead of PF1, UP/ESC NONE are silent without beep/reset
    bc(v, "set key F1 CURSORLEFT")
    bc(v, "set key UP NONE")
    bc(v, "set key ESC NONE")
    bc(v, "set key ENTER NONE")
    bc(v, "set key A-R RETURN")
    scrSet(fs, textRow, textCol+2)
    scr.insert = true
    kbd.typeahead = []string{"F1", "UP", "ESC", "ENTER", "F2"}
    aid := scrRead()
    check(t, "F1 moved cursor left instead of PF1; ENTER/UP/ESC NONE suppressed",
        fmt.Sprintf("%s %d %d %v", aid.key, scr.crow, scr.ccol, scr.insert), fmt.Sprintf("PF2 %d %d true", textRow, textCol+1))

    // SET KEY A-R RETURN outside text (on CMDLINE) submits ENTER
    scrSet(fs, cmdRow, cmdCol)
    kbd.typeahead = []string{"A-R"}
    aid = scrRead()
    check(t, "SET KEY A-R RETURN in CMDLINE submits ENTER", aid.key, "ENTER")
}

func TestRegexNonAsciiEscapeAndClass(t *testing.T) {
    ut(t)
    v := aview(t, []string{"ë", "é"})
    bc(v, "set regex on")
    v.cur = 1
    _, ok := command(v, "locate `\\é`", false, "")
    check(t, "escaped non-ASCII regex matches target line", ok && v.cur == 2, true)

    v.cur = 0
    _, ok = command(v, "locate `[é-ë]`", false, "")
    check(t, "character class [é-ë] compiles and matches", ok && v.cur == 1, true)
    v.cur = 2
    _, ok = command(v, "locate -`[é-ë]`", false, "")
    check(t, "reverse search [é-ë] matches", ok && v.cur == 1, true)
    r, ok := queryGet(v, "search `[é-ë]`")
    check(t, "QUERY SEARCH with non-ASCII regex class", ok && len(r.vals) == 2, true)
}

func TestPrefixShadowAndMoveUndo(t *testing.T) {
    ut(t)
    // DD + DD on a shadow line refuses and clears both pending entries
    v := aview(t, []string{"a", "b", "c", "d"})
    bc(v, "set display 1 1")
    v.ln(2).sel = 2
    v.ln(3).sel = 2
    res := pfx(v, pin{l: 1, text: "dd"}, pin{l: 2, text: "dd", shadow: true})
    check(t, "DD + shadow DD keeps all lines and clears pending",
        res == "a|b|c|d" && len(v.pending) == 0 && strings.Contains(msgOf(v), "Only S can be used on a shadow line"), true)

    // XX under DISPLAY 0 * rejects and clears both pending entries
    v = aview(t, []string{"a", "b", "c"})
    bc(v, "set display 0 *")
    pfx(v, pin{l: 1, text: "xx"}, pin{l: 2, text: "xx"})
    check(t, "XX + XX under DISPLAY 0 * clears pending", len(v.pending), 0)

    // Shadow C/M/CC/MM/F/P rejects and clears all pending entries
    v = aview(t, []string{"a", "b", "c"})
    bc(v, "set display 1 1")
    v.ln(2).sel = 2
    res = pfx(v, pin{l: 1, text: "c", shadow: true}, pin{l: 3, text: "f"})
    check(t, "shadow C + F rejects and clears pending",
        res == "a|b|c" && len(v.pending) == 0 && strings.Contains(msgOf(v), "Only S can be used on a shadow line"), true)

    // Empty-file CC/CC/F failure (!ok in prefixCopymove) clears all pending entries
    ve := aview(t, nil)
    for _, x := range []struct {
        l    int
        text string
    }{{0, "CC"}, {1, "CC"}, {0, "F"}} {
        k := newMark(ve, x.l)
        ve.pending[k] = &Pending{text: x.text, row: 5}
    }
    prefixRun(ve)
    check(t, "failed CC/CC/F on empty file clears pending", len(ve.pending), 0)

    // MM + F move followed by UNDO leaves zero transient M... entries in v.marks
    vm := aview(t, []string{"1", "2", "3", "4"})
    beginStep(vm)
    pfx(vm, pin{l: 1, text: "mm"}, pin{l: 2, text: "mm"}, pin{l: 4, text: "f"})
    endStep(vm)
    check(t, "MM + F moved lines", joined(vm), "3|4|1|2")
    cmdUndo(vm, "")
    check(t, "UNDO after MM + F restores lines", joined(vm), "1|2|3|4")
    hasTransient := false
    for k := range vm.marks {
        if strings.HasPrefix(k, "M") {
            hasTransient = true
        }
    }
    check(t, "UNDO after MM + F leaves zero transient M marks", hasTransient, false)
}

func TestScreenLayoutsQuitHandoffAndSyntaxFixes(t *testing.T) {
    ut(t)
    savedOut := out
    out = bufio.NewWriter(io.Discard)
    t.Cleanup(func() {
        out = savedOut
        screens = nil
        curScr = 0
        scrKind = "H"
        scrSizes = nil
        scr.geo = nil
        scr.fields, scr.fieldAt, scr.sig, scr.prev = nil, nil, nil, nil
        scr.autoindent = nil
        ring = nil
    })

    // R2-6 (now): QUIT on a file shown in two screens closes both views;
    // both screens show the next file, the ring's view in this one
    v1 := aview(t, []string{"one", "two"})
    v1.cur = 1
    v2 := makeSibling(v1)
    v2.cur = 2
    v2.autosave = 3
    vb := aview(t, []string{"other"})
    ring = []*View{v1, vb}
    screens = []*LScreen{{view: v1}, {view: v2}}
    curScr = 1
    screensGeometry()
    check(t, "quitInScreen succeeds", quitInScreen(1, v1), true)
    check(t, "both screens show the next file", len(screens) == 2 && screens[0].view == vb && screens[1].view != vb && screens[1].view.fd == vb.fd, true)
    check(t, "the file is gone from the ring", len(ring) == 1 && ring[0] == vb, true)

    // R2-27: screensGeometry clamps size to >= 1 when terminal smaller than screen count
    scrKind = "H"
    scrSizes = nil
    scr.rows, scr.cols = 1, 40
    screens = []*LScreen{{view: v2}, {view: vb}}
    screensGeometry()
    check(t, "screensGeometry H keeps rows >= 1 on 1-row terminal",
        screens[0].rows >= 1 && screens[1].rows >= 1, true)
    scrKind = "V"
    scr.rows, scr.cols = 10, 2
    screensGeometry()
    check(t, "screensGeometry V keeps cols >= 1 on narrow terminal",
        screens[0].cols >= 1 && screens[1].cols >= 1, true)

    // R2-26: scrPickerDraw does not panic at scr.cols <= 5
    scr.rows, scr.cols = 10, 5
    scrPickerDraw("Pick", "abcdef", nil, 1, 1, nil, "open")
    scr.rows, scr.cols = 10, 2
    scrPickerDraw("Pick", "abcdef", nil, 1, 1, nil, "open")

    // R2-28: scrUse restores per-screen AUTOINDENT
    scr.geo = []*ScrGeo{
        {top: 1, left: 1, rows: 10, cols: 40, autoindent: &AutoIndent{openers: cs("{"), step: 4}},
        {top: 11, left: 1, rows: 10, cols: 40, autoindent: nil},
    }
    scr.fields = nil
    scrUse(1)
    check(t, "scrUse restores screen 1 autoindent", scr.autoindent != nil && scr.autoindent.step == 4, true)
    scrUse(2)
    check(t, "scrUse restores screen 2 autoindent nil", scr.autoindent == nil, true)

    // R2-29: synLoad accepts bare directive-word rules and synLine resets endTried across branches
    syn := synTestLoad(t, `syntax TESTDIR
let state = "state"
let fold = "fold"
state INIT
   "x" => none -> branch P A B C
   state => KEYWORD
   fold => STRING
state A
   "abc" => STRING
   rpos(0) => none -> fail P
state B
   "abc" => COMMENT
   rpos(0) => none -> fail P
state C
   "abc" => NUMBER
`)
    runs, _ := synTestRuns(syn, "xabc", "INIT")
    check(t, "multiple EOL fail branches backtrack cleanly to C", runs, "abc=NUMBER")
    runs, _ = synTestRuns(syn, "statefold", "INIT")
    check(t, "bare directive names work as production rules", runs, "state=KEYWORD fold=STRING")
}

func TestFreshReviewFixes(t *testing.T) {
    ut(t)
    internalClip(t)
    savedLspOn := lsp.on
    savedBuf := putBuffer
    t.Cleanup(func() {
        lsp.on = savedLspOn
        putBuffer = savedBuf
        synonyms = nil
        resetBlock()
        pasted = nil
        ring, screens, lsp.view, lsp.servers = nil, nil, nil, nil
        scr.cols, scr.rows = 80, 24
        scr.codec, scr.bg, scr.nondisp = nil, "", ""
        scr.fields, scr.fieldAt, scr.sig, scr.prev = nil, nil, nil, nil
        scr.keycmd, scr.aidkeys, scr.completeHook = nil, nil, nil
        curScr = 0
        kbd.typeahead = nil
        tgtCodec, tgtHex = nil, nil
    })

    // 1. Dead-on-startup LSP server detaches cleanly and STOP/RESTART work while starting
    lsp.servers = nil
    v := aview(t, []string{"one"})
    v.fname = t.TempDir() + "/main.go"
    ring = []*View{v}
    screens = []*LScreen{{view: v}}
    curScr = 1
    pr, pw := io.Pipe()
    t.Cleanup(func() { pr.Close(); pw.Close() })
    deadStart := &LspSrv{
        conf:  &LspConf{name: "badlsp"},
        root:  ".",
        state: "starting",
        out:   newPipeWriter(pw),
        msgs:  make(chan []byte),
        docs:  map[string]*FData{},
    }
    lsp.servers = append(lsp.servers, deadStart)
    v.fd.lsp = deadStart
    v.fd.lspTried = true
    lspDied(deadStart)
    check(t, "lspDied clears un-opened starting view fd.lsp", v.fd.lsp == nil, true)
    // A second starting server allows STOP even while starting (and SET LSP OFF stops multiple)
    pr2, pw2 := io.Pipe()
    pr3, pw3 := io.Pipe()
    t.Cleanup(func() { pr2.Close(); pw2.Close(); pr3.Close(); pw3.Close() })
    s2 := &LspSrv{conf: &LspConf{name: "s2"}, root: ".", state: "starting", out: newPipeWriter(pw2), msgs: make(chan []byte), docs: map[string]*FData{}}
    s3 := &LspSrv{conf: &LspConf{name: "s3"}, root: ".", state: "starting", out: newPipeWriter(pw3), msgs: make(chan []byte), docs: map[string]*FData{}}
    close(s2.msgs)
    close(s3.msgs)
    lsp.servers = []*LspSrv{s2, s3}
    v.fd.lsp = s2
    _, ok := cmdLsp(v, "stop")
    check(t, "LSP STOP succeeds while starting", ok && v.fd.lsp == nil, true)
    lsp.servers = []*LspSrv{s3, &LspSrv{conf: &LspConf{name: "s4"}, root: ".", state: "starting", out: newPipeWriter(pw2), msgs: func() chan []byte { ch := make(chan []byte); close(ch); return ch }(), docs: map[string]*FData{}}}
    setLsp(v, "off")
    check(t, "SET LSP OFF stops all servers", len(lsp.servers), 0)
    v.fd.lsp = nil
    v.fd.lspTried = false

    // 2. Command line populates v.lastlorc without duplicating subcommands in history
    v = aview(t, []string{"alpha", "beta", "gamma"})
    v.cur = 1
    runCmdline(v, "top#/beta/#c/beta/BETA/")
    check(t, "cmdline sets lastlorc to last locate/change", v.lastlorc, "c/beta/BETA/")
    check(t, "QUERY LASTLORC returns UTF-8 cmdline search", q(v, "lastlorc"), "LASTLORC c/beta/BETA/")
    check(t, "history keeps single combined cmdline entry", fmt.Sprint(len(v.fd.history), " ", v.fd.history[0]), "1 top#/beta/#c/beta/BETA/")
    v.sch = nil
    v.cur = 1
    v.ln(2).text = "beta"
    cmdSchange(v, "6", "")
    check(t, "bare SCHANGE picks up cmdline lastlorc", v.sch != nil && v.sch.s1 == "beta" && v.sch.s2 == "BETA", true)

    // 3. PUT /string/ treats delimited string target as target, not file, and empty scope fails cleanly
    d := t.TempDir()
    v = aview(t, []string{"first", "second", "stop"})
    v.cur = 1
    putBuffer = nil
    _, ok = command(v, "put /stop/", false, "")
    check(t, "PUT /stop/ uses target into putBuffer", ok && len(putBuffer) == 2 && putBuffer[1] == "second", true)
    v.cur = 1
    _, ok = command(v, "put "+d+"/abs.txt", false, "")
    check(t, "PUT absolute filepath writes file", ok && fileText(d+"/abs.txt") == "first\n", true)
    bc(v, "display 1 1")
    v.ln(1).sel, v.ln(2).sel = 0, 0
    v.fd.alt = 0
    putBuffer = []string{"keep"}
    _, ok = command(v, "putd 2 "+d+"/empty.txt", false, "")
    _, errEmpty := os.Stat(d + "/empty.txt")
    check(t, "PUTD empty scope fails without opening file or bumping alt", !ok && errEmpty != nil && v.fd.alt == 0, true)
    _, ok = command(v, "put 2", false, "")
    check(t, "PUT empty scope fails without wiping putBuffer", !ok && len(putBuffer) == 1 && putBuffer[0] == "keep", true)

    // 4. CLOCATE -* at ZONE 1 followed by CINSERT/CREPLACE/COVERLAY: the
    // line is kept, and they fail "No line(s) changed" (XEDIT's
    // behavior, checked on a real one)
    for _, c := range []string{"cinsert XX", "creplace YY", "coverlay A C"} {
        v = aview(t, []string{"hello"})
        v.cur = 1
        bc(v, "clocate -*")
        _, ok := command(v, c, false, "")
        check(t, c+" at colptr 0", fmt.Sprint(ok, " ", msgOf(v), " ", joined(v), " ", v.fd.alt), "false No line(s) changed hello 0")
    }

    // 5. TEXTWRAP ON + TRUNC never emits 0-width continuation Field or moves cursor past f.col
    v = aview(t, []string{strings.Repeat("a", 40)})
    v.textwrap = true
    v.trunc = 40
    check(t, "lineRows caps at TRUNC when line length reaches dlen", lineRows(v, 1, 40, 1), 1)
    v.verifyL, v.verifyR, v.trunc = 1, 50, 20
    check(t, "lineRows caps verifyR at TRUNC", lineRows(v, 1, 40, 1), 1)
    fs, _, _ := layout(v, 1, 1, 10, 46, "draw")
    for _, f := range fs {
        if (f.id.kind == "DATA" || f.id.kind == "INPUT") && !f.prot && f.len == 0 {
            t.Errorf("zero-width editable field emitted: %+v", f)
        }
    }
    zf := &Field{id: fidLC("DATA", 1, 1), row: 3, col: 7, len: 0}
    scr.fields = []*Field{zf}
    scr.crow, scr.ccol = 3, 7
    scrFieldEnd()
    check(t, "scrFieldEnd clamps zero-len field cursor to f.col", scr.ccol, 7)

    // 6. Overlay & picker bounds, UTF-8 rule/highlighting/completion/files
    scr.rows, scr.cols = 2, 4
    scrOverlayDraw([]string{"hello"}, nil, 1, 0, "Title", "Foot")
    rule := scrOverlayRule(" café ", 10)
    check(t, "scrOverlayRule counts UTF-8 runes for padding", utf8.RuneCountInString(rule), 10)
    scr.rows, scr.cols = 5, 6
    scrPickerDraw("Pick", "abcdef", nil, 1, 1, nil, "go")
    it := scrPickerItem(PickItem{label: "  12", text: "crème", pos: []int{3}}, 12, nil, "", "\x1b[0m", "\x1b[1m")
    check(t, "scrPickerItem highlights UTF-8 rune without splitting bytes", strings.Contains(it, "\x1b[1mè\x1b[0m"), true)
    _, posU, okU := fuzzyMatchUTF8("è", "aé è", true)
    check(t, "fuzzyMatchUTF8 skips leading UTF-8 bytes of other runes", fmt.Sprint(okU, " ", posU), "true [4]")
    cFull := newCodec("UTF8")
    for i := 0; i < 126; i++ {
        utf8Internal(cFull, string(rune(0x0100+i)))
    }
    vfz := aview(t, []string{"x"})
    vfz.codec = cFull
    fz.view = vfz
    fz.root = "/"
    fz.files = []string{"crème/x.go"}
    fz.last = nil
    fitems := fuzzyFileItems("èx")
    fz.root = ""
    check(t, "fuzzyFileItems keeps UTF-8 and rune positions without touching v.codec",
        len(fitems) == 1 && fitems[0].text == "crème/x.go" && fmt.Sprint(fitems[0].pos) == "[3 7]" && cFull.nextb == 254, true)
    lsp.items = JArr{tbl("label", "crème", "detail", "fn()"), tbl("title", "Fix crème")}
    cits := lspCompleteItems("èm")
    fits := lspFixItems("crè")
    check(t, "lspCompleteItems & lspFixItems highlight UTF-8 runes without touching v.codec",
        len(cits) == 1 && fmt.Sprint(cits[0].pos) == "[3 4]" && len(fits) == 1 && fmt.Sprint(fits[0].pos) == "[5 6 7]" && cFull.nextb == 254, true)

    // 7. STAT git branch and BLAME render UTF-8 via uiText without consuming v.codec slots
    gd, grun := gitSandbox(t)
    writeFile(t, gd+"/café.txt", "line1\n")
    grun("add", "café.txt")
    grun("commit", "-q", "-m", "init")
    grun("checkout", "-q", "-b", "bré")
    vg := loadFile(gd+"/café.txt", false)
    vg.codec = cFull
    vg.git = "HEAD"
    vg.gitblame = true
    vg.cur = 1
    gfs, _, _ := layout(vg, 1, 1, 12, 80, "draw")
    var statF, blameF *Field
    for _, f := range gfs {
        if f.id.kind == "STAT" {
            statF = f
        }
        if f.id.kind == "BLAME" {
            blameF = f
        }
    }
    check(t, "STAT displays UTF-8 branch with dedicated UI codec",
        statF != nil && statF.cs != nil && statF.cs != cFull && strings.HasPrefix(encodeLine(statF.cs, statF.text), "bré  "), true)
    check(t, "BLAME displays with dedicated UI codec without consuming v.codec",
        blameF != nil && blameF.cs != nil && blameF.cs != cFull && cFull.nextb == 254, true)

    // 8. Multi-line SPILL & tab boundary truncation in CHANGE, EXPAND, INPUT, truncFit
    v = aview(t, []string{"x", "tail"})
    bc(v, "set trunc 4")
    bc(v, "set spill on")
    v.cur = 1
    bc(v, "c/x/abcdefghij/")
    check(t, "CHANGE spills across >2 lines and shifts stayline", joined(v), "abcd|efgh|ij|tail")
    v = aview(t, []string{"\t\xff\xff\xffx"})
    v.fd.tabsin = 4
    v.trunc = 3
    check(t, "truncFit untabs across TRUNC instead of leaving broken tab", v.trunc == 3 && !strings.Contains(truncFit(v, v.lt(1))[0], "\t"), true)
    v = aview(t, []string{"a\tbcdefghij"})
    bc(v, "set tabs 1 4")
    bc(v, "set trunc 4")
    bc(v, "set spill on")
    bc(v, "expand")
    check(t, "EXPAND spills across >2 lines", joined(v), "a  b|cdef|ghij")
    v = aview(t, []string{"\t"})
    v.fd.tabsin = 8
    bc(v, "set trunc 4")
    bc(v, "set spill off")
    v.msgs = nil
    bc(v, "input \tx")
    check(t, "INPUT detects TRUNC after tabExpand", msgOf(v), "Truncated")

    // 9. SHIFT moves the whole line from the left zone, the right zone
    // notwithstanding (XEDIT's behavior), and no-op shifts do
    // not bump alt
    v = aview(t, []string{"1234567"})
    bc(v, "set zone 2 5")
    v.fd.alt = 0
    check(t, "SHIFT RIGHT with ZONE: the whole line from the left zone", bc(v, "shift right 2 1"), "1  234567")
    v = aview(t, []string{"1234567"})
    bc(v, "set zone 2 5")
    check(t, "SHIFT LEFT with ZONE: the whole line from the left zone", bc(v, "shift left 2 1"), "14567")
    v = aview(t, []string{"ab"})
    bc(v, "set zone 5 *")
    v.fd.alt = 0
    bc(v, "shift right 2 1")
    check(t, "no-op SHIFT does not bump alt", v.fd.alt, 0)
    pfx(v, pin{1, ">2", false})
    check(t, "no-op prefix > does not bump alt", v.fd.alt, 0)
    bc(v, "mark line 1 1")
    bc(v, "shift right 2 block")
    check(t, "no-op SHIFT BLOCK does not bump alt", v.fd.alt, 0)

    // 10. STREAM blockLines untabs ends; OVERLAYBOX & pasteBox expand tabs and honor TRUNC
    resetBlock()
    v = aview(t, []string{"\tabc", "\txyz"})
    v.fd.tabsin = 8
    v.ln(1).text = tabNormalize(v, "\tabc")
    v.ln(2).text = tabNormalize(v, "\txyz")
    bc(v, "mark stream 1 3 2 5")
    blines, okB := blockLines()
    check(t, "STREAM blockLines untabs ends", okB && blines[0] == "      abc" && blines[1] == "     ", true)
    v = aview(t, []string{"\ta", "1234567890"})
    v.fd.tabsin = 4
    v.ln(1).text = tabNormalize(v, "\ta")
    bc(v, "mark line 1 1")
    v.cur, v.colptr, v.aidpos = 2, 1, nil
    bc(v, "overlaybox")
    check(t, "OVERLAYBOX LINE with tab computes expanded width", encodeLine(v.codec, tabCompress(v.lt(2))), "\ta67890")
    v = aview(t, []string{"x", "y"})
    bc(v, "set trunc 4")
    bc(v, "set spill on")
    v.aidpos = []int{1, 1}
    pasteBox(v, []string{"123456", ""}, true)
    check(t, "pasteBox respects TRUNC/SPILL and valid Pasted col", joined(v) == "1234|56x|y" && pasted.c2 >= pasted.c1, true)

    // 11. deleteLines clears SET RANGE when all lines deleted; hexOperand rejects X'FF' in LATIN1+TABSIN; SPAN skips hidden & handles regexes
    v = aview(t, []string{"1", "2", "3", "4", "5"})
    bc(v, "set range :2 :4")
    v.cur = 2
    bc(v, "delete 3")
    check(t, "deleteLines clears exhausted SET RANGE", fmt.Sprint(v.rangeLo, v.rangeHi), "0 0")
    vl := aview(t, []string{"a"})
    vl.codec = newCodec("LATIN1")
    vl.fd.tabsin = 8
    bc(vl, "set hex on")
    _, okFF := command(vl, "c/a/x'FF'/", false, "")
    check(t, "hexOperand rejects X'FF' under LATIN1 with TABSIN ON", okFF, false)
    vs := aview(t, []string{"foo", "hidden", "bar"})
    vs.ln(2).sel = 1
    bc(vs, "set display 0 0")
    bc(vs, "set scope display")
    bc(vs, "set span on blank 2")
    check(t, "SPAN skips excluded lines", findt(vs, "/foo bar/", 0), "1 0")
    check(t, "SPAN + regex matches single-line ^foo$", findt(vs, "`^foo$`", 0), "1 0")

    // 12. POWERINP honors v.facols when TRUNC * (0)
    vp := aview(t, []string{"x"})
    vp.facols = 110
    vp.trunc = 0
    longLine := strings.Repeat("word ", 21) // 105 chars (>80, <110)
    applyChanges(vp, []*Field{{id: fidL("POWER", 1), text: longLine}})
    check(t, "POWERINP uses facols 110 instead of hardcoded 80 when TRUNC *", vp.nl() == 2 && len(vp.lt(2)) > 80, true)

    // 13. Multi-screen QUIT on sibling view when original ring view was replaced by showInScreen
    va1 := aview(t, []string{"file A"})
    vb1 := aview(t, []string{"file B"})
    va2 := makeSibling(va1)
    ring = []*View{va1, vb1}
    screens = []*LScreen{{view: va1}, {view: va2}}
    curScr = 1
    screensGeometry()
    showInScreen(1, vb1)
    check(t, "showInScreen hands ring slot to sibling", inRing(va2) && !inRing(va1), true)
    check(t, "quitInScreen removes file A and leaves only file B", quitInScreen(2, va2) && len(ring) == 1 && ring[0] == vb1, true)
    check(t, "the screens stay, both showing file B", len(screens) == 2 && screens[0].view == vb1 && screens[1].view != vb1 && screens[1].view.fd == vb1.fd, true)

    // 14. Low fixes: TABSIN tooFar, SYNONYM min & UTF-8 global, HEXTYPE STAY, bare TAG scope/range, PASTE control filter, fsSync symlink, LSP RANGE/SCOPE & showSpan
    vt := aview(t, []string{"a"})
    _, okTab := setTabsin(vt, "on 99999999")
    check(t, "setTabsin rejects tooFar", okTab, false)
    vlat := aview(t, []string{"caf\xe9"})
    vlat.codec = newCodec("LATIN1")
    vutf := aview(t, []string{"x"})
    vutf.ln(1).text = fromUTF8Or(vutf, "café")
    _, ok = command(vlat, "set synonym caf\xe9 99 c/\xe9/e/", false, "")
    check(t, "SET SYNONYM: a minimum longer than the name is refused (as XEDIT)",
        fmt.Sprint(ok, " ", msgOf(vlat), " ", synonymLookup("CAFÉ") == nil), "false Synonym abbreviation too large true")
    command(vlat, "set synonym caf\xe9 4 c/\xe9/e/", false, "")
    s := synonymLookup("CAFÉ")
    check(t, "setSynonym counts characters, stores UTF-8", s != nil && s.min == utf8.RuneCountInString("CAFÉ") && s.def == "c/é/e/", true)
    command(vutf, fromUTF8Or(vutf, "café"), false, "")
    check(t, "UTF-8 synonym invoked across LATIN1->UTF8 views", toUTF8(vutf, vutf.lt(1)), "cafe")
    vht := aview(t, []string{"ab", "cd"})
    vht.cur, vht.stay = 1, true
    bc(vht, "hextype 2")
    check(t, "HEXTYPE: the last line shown is current, STAY ON or not", vht.cur, 2)
    vtg := aview(t, []string{"a", "b", "c", "d"})
    for l := 1; l <= 4; l++ {
        vtg.ln(l).tag = true
    }
    bc(vtg, "set range :2 :3")
    vtg.ln(2).sel = 1
    bc(vtg, "set display 0 0")
    bc(vtg, "set scope display")
    bc(vtg, "tag")
    check(t, "bare TAG only untags in RANGE and SCOPE", fmt.Sprint(vtg.ln(1).tag, vtg.ln(2).tag, vtg.ln(3).tag, vtg.ln(4).tag), "true true false true")

    // LSP NEXT/PREV honors RANGE/SCOPE and showSpan
    vlsp := aview(t, []string{strings.Repeat("x", 90), strings.Repeat("y", 90), strings.Repeat("z", 90)})
    vlsp.dataLen = 40
    bc(vlsp, "set range :1 :2")
    vlsp.ln(2).sel = 1
    bc(vlsp, "set display 0 0")
    bc(vlsp, "set scope display")
    vlsp.fd.diags = []*LDiag{{line: 2, col: 70, eline: 2, ecol: 71, sev: 1}, {line: 3, col: 70, eline: 3, ecol: 71, sev: 1}}
    vlsp.cur = 1
    _, okDiag := lspGotoDiag(vlsp, 1)
    check(t, "lspGotoDiag skips out-of-scope and out-of-range diagnostics", okDiag, false)
    lspMoveto(vlsp, 1, 70)
    check(t, "lspMoveto calls showSpan", vlsp.hshift > 0, true)

    // fsSync watches symlink target directory cleanly
    watcher.on = true
    t.Cleanup(func() { watcher.on = false; fsWatchDirs(map[string]map[string]bool{}) })
    sd := t.TempDir()
    realDir := sd + "/real"
    linkDir := sd + "/links"
    os.MkdirAll(realDir, 0o755)
    os.MkdirAll(linkDir, 0o755)
    writeFile(t, realDir+"/tgt.txt", "hi\n")
    if os.Symlink(realDir+"/tgt.txt", linkDir+"/sym.txt") == nil {
        vsym := loadFile(linkDir+"/sym.txt", false)
        ring = []*View{vsym}
        _ = filepath.Clean(sd)
        fsSync()
    }
}
