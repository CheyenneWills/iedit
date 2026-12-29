package commands_test

// Regression tests for data loss, hangs and crashes found by review
// (REVIEW.md, 2026-11-26).

import (
    "bufio"
    "fmt"
    "io"
    "os"
    "os/exec"
    "runtime"
    "strings"
    "syscall"
    "testing"
    "time"
    "unicode/utf8"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/lsp"
    "iedit/internal/macro"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// A file that is there but cannot be read is not a new file: SAVE does
// not write the empty one over it.
func TestUnreadableFile(t *testing.T) {
    testkit.Ut(t)
    if os.Geteuid() == 0 {
        t.Skip("root reads anything")
    }
    d := t.TempDir()
    testkit.WriteFile(t, d+"/f", "secret\n")
    os.Chmod(d+"/f", 0)
    t.Cleanup(func() { os.Chmod(d+"/f", 0o644) })
    v := editor.LoadFile(d+"/f", false)
    testkit.Check(t, "it says it cannot be read", strings.HasPrefix(testkit.MsgOf(v), "Cannot read '"+d+"/f': "), true)
    _, ok := editor.SaveFile(v, "")
    testkit.Check(t, "SAVE refuses", testkit.LastMsg(v, ok), "'"+d+"/f' could not be read: saving would replace it; use FFILE or SSAVE")
    os.Chmod(d+"/f", 0o644)
    testkit.Check(t, "the file is as it was", testkit.FileText(d+"/f"), "secret\n")
    // a new file is still one
    w := editor.LoadFile(d+"/new", false)
    testkit.Check(t, "a new file", testkit.MsgOf(w), "New file")
}

// SPLIT at a column past the end of the line keeps the line.
func TestSplitPastEnd(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"hello", "x"})
    commands.CmdSplit(v, "10")
    testkit.Check(t, "SPLIT 10 on hello", testkit.Joined(v), "hello||x")
    v = testkit.Aview(t, []string{"hello", "x"})
    commands.CmdSplit(v, "3 10")
    testkit.Check(t, "SPLIT 3 10", testkit.Joined(v), "he|llo||x")
}

// An empty match is not found past the zone or the line: COUNT /$/
// ends, and CHANGE // with the zone past the line leaves it.
func TestEmptyMatchPastZone(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abc"})
    v.ArbOn = true
    commands.CmdCount(v, "/$/")
    // ($ alone is the shortest string, nothing: at columns 1 to 4)
    testkit.Check(t, "COUNT /$/ with ARBCHAR ON ends", testkit.MsgOf(v), "4 occurrence(s) on 1 line(s)")
    v = testkit.Aview(t, []string{"abc"})
    v.ZoneL, v.ZoneR = 10, 20
    _, ok := commands.CmdChange(v, "//X/")
    testkit.Check(t, "CHANGE // with the zone past the line", testkit.Joined(v)+" "+testkit.LastMsg(v, ok), "abc No line(s) changed")
    v = testkit.Aview(t, []string{"", "abc"})
    commands.CmdChange(v, "//> /")
    testkit.Check(t, "CHANGE // on an empty line still inserts", testkit.Joined(v), "> |abc")
}

// Byte FF is ÿ in a Latin-1 file (TABSIN OFF, as it is read): editing,
// saving and showing it keep it.
func TestLatin1Yuml(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/f", "caf\xE9 \xFF\nx\n")
    v := editor.LoadFile(d+"/f", false)
    testkit.Check(t, "TABSIN OFF as read", v.Fd.Tabsin, 0)
    commands.MergeLine(v, 2, "y", 1, nil)
    editor.ReplaceLine(v, 1, v.Lt(1)+"!")
    testkit.Check(t, "QUERY CURLINE's raw text keeps it", commands.RawLine(v, 1), "caf\xE9 \xFF!")
    editor.SaveFile(v, "")
    testkit.Check(t, "saved with ÿ", testkit.FileText(d+"/f"), "caf\xE9 \xFF!\ny\n")
    testkit.Check(t, "shown as ÿ", screen.Glyph(0xFF, v.Codec), "\xC3\xBF")
    // TABSIN off and on again keeps a file's tabs
    w := testkit.Aview(t, []string{"a\tb"})
    w.Fd.Lines[0].Text = editor.TabExpand(w, w.Lt(1))
    commands.SetTabsin(w, "off")
    testkit.Check(t, "TABSIN OFF: the tab alone", w.Lt(1), "a\tb")
    commands.SetTabsin(w, "on 4")
    testkit.Check(t, "TABSIN ON 4: fillers again", w.Lt(1), "a\t\xFF\xFFb")
}

// A change after SAVE in the same step is not saved: ALT counts it.
func TestChangeAfterSave(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/f", "a\n")
    v := editor.LoadFile(d+"/f", false)
    testkit.Step(v, func() { editor.RunCmdline(v, "save#:1#c/a/b/") })
    testkit.Check(t, "ALT after SAVE#C", v.Fd.Alt, 1)
    r, _ := commands.CmdQuit(v, "")
    testkit.Check(t, "QUIT warns", r+" "+testkit.MsgOf(v), " File has been changed; type QQUIT to quit anyway")
    testkit.Step(v, func() { editor.RunCmdline(v, "c/b/c/#save") })
    testkit.Check(t, "C then SAVE: saved", v.Fd.Alt, 0)
}

// A file whose changes no journal keeps (JOURNAL OFF) gets an
// emergency copy; one whose journal keeps them does not.
func TestEmergencyCopyJournalOff(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/f", "a\n")
    v := editor.LoadFile(d+"/f", false)
    v.Cur = 1
    testkit.Step(v, func() { editor.Command(v, "c/a/b/", false, "") })
    editor.JournalFlush(v)
    testkit.Check(t, "JOURNAL ON: the journal keeps it", editor.EmergencyCopy(v), "")
    editor.Command(v, "set journal off", false, "")
    p := editor.EmergencyCopy(v)
    testkit.Check(t, "JOURNAL OFF: an emergency copy", p != "" && testkit.FileText(p) == "b\n", true)
    testkit.Check(t, "% in its name is escaped", strings.Contains(editor.EmergencyCopy(loadFileNamed(t, d+"/5%x")), "5%%x"), true)
    // a failed flush (j.gap = true with j.file != nil): journalFlush retries
    // the full snapshot, and while j.gap stays set emergencyCopy saves it
    v2 := editor.LoadFile(d+"/f", false)
    v2.Fd.Alt = 1
    jf, err := os.CreateTemp(d, "gapj")
    if err != nil {
        t.Fatal(err)
    }
    defer jf.Close()
    v2.Fd.Journal = &editor.JInfo{Path: d + "/gap.j", File: jf, Gap: true}
    testkit.Check(t, "j.gap == true is not kept by journal", editor.JournalKeeps(v2), false)
    p2 := editor.EmergencyCopy(v2)
    testkit.Check(t, "j.gap == true gets an emergency copy", p2 != "", true)
    editor.JournalFlush(v2)
    testkit.Check(t, "journalFlush clears j.gap after Z snapshot", v2.Fd.Journal.Gap, false)
    testkit.Check(t, "once Z snapshot succeeds, journalKeeps is true", editor.JournalKeeps(v2), true)
}

func loadFileNamed(t *testing.T, name string) *editor.View {
    testkit.WriteFile(t, name, "a\n")
    v := editor.LoadFile(name, false)
    v.Fd.Alt = 1
    v.Fd.JournalOn = false
    return v
}

// Quitting a file this editor has not changed leaves another editor's
// journal of it alone.
func TestJournalOfAnother(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/f", "a\n")
    v := editor.LoadFile(d+"/f", false)
    j, _ := editor.JournalOf(v)
    // (another editor's, locked)
    other, err := os.OpenFile(j.Path, os.O_WRONLY|os.O_CREATE, 0o600)
    if err != nil {
        t.Fatal(err)
    }
    defer other.Close()
    syscall.Flock(int(other.Fd()), syscall.LOCK_EX)
    other.WriteString("IEDIT JOURNAL 1\n")
    editor.JournalEnd(v)
    _, err = os.Stat(j.Path)
    testkit.Check(t, "the other editor's journal is still there", err == nil, true)
    // this editor's own goes when the file is saved
    w := editor.LoadFile(d+"/g", false)
    w.Cur = 0
    testkit.Step(w, func() { editor.Command(w, "input x", false, "") })
    editor.JournalFlush(w)
    jw, _ := editor.JournalOf(w)
    editor.SaveFile(w, "")
    _, err = os.Stat(jw.Path)
    testkit.Check(t, "its own journal is removed on SAVE", err != nil, true)
}

// UNDO after a change in the same step (DELETE 5#UNDO) undoes that
// change, rather than reversing an older step over it.
func TestUndoInStep(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"1", "2", "3", "4", "5"})
    testkit.Step(v, func() { commands.CmdChange(v, "/1/x/") })
    v.Cur = 1
    testkit.Step(v, func() { editor.RunCmdline(v, "delete 5#undo") })
    testkit.Check(t, "DELETE 5#UNDO: the DELETE undone", testkit.Joined(v), "x|2|3|4|5")
    commands.CmdUndo(v, "")
    testkit.Check(t, "then UNDO: the CHANGE", testkit.Joined(v), "1|2|3|4|5")
    commands.CmdRedo(v, "*")
    testkit.Check(t, "REDO *: both again", testkit.Joined(v), "")
}

// IGIT on a file only in memory says so (it crashed).
func TestGitMemoryFile(t *testing.T) {
    testkit.Ut(t)
    v := editor.LoadFile("mem", true)
    editor.Command(v, "set igit on", false, "")
    for _, c := range []string{"igit", "igit status", "igit next", "igit diff", "igit refresh"} {
        _, ok := editor.Command(v, c, false, "")
        testkit.Check(t, c+" on a memory file", testkit.LastMsg(v, ok), "IGIT: this file is only in memory")
    }
}

// Saving through a symbolic link to a file not yet there makes that
// file and keeps the link; a chain of links is followed.
func TestSaveThroughDanglingLink(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    os.Mkdir(d+"/sub", 0o755)
    os.Symlink("sub/link2", d+"/link")
    os.Symlink("missing.txt", d+"/sub/link2")
    v := editor.LoadFile(d+"/link", false)
    editor.InsertLines(v, 0, []string{"hello"}, nil)
    _, ok := editor.SaveFile(v, "")
    fi, _ := os.Lstat(d + "/link")
    testkit.Check(t, "saved", testkit.LastMsg(v, ok), "ok")
    testkit.Check(t, "the link is still a link", fi.Mode()&os.ModeSymlink != 0, true)
    testkit.Check(t, "the file it names is made", testkit.FileText(d+"/sub/missing.txt"), "hello\n")
}

// A file's mode, setgid in a group of the user's own too, survives
// SAVE; the backup is made private, then given the file's mode.
func TestSaveModes(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/f", "a\n")
    g := otherGroup()
    if g < 0 {
        t.Skip("no second group to test setgid with")
    }
    if err := os.Chown(d+"/f", os.Geteuid(), g); err != nil {
        t.Skip("cannot give the file the group")
    }
    os.Chmod(d+"/f", 0o2750|os.ModeSetgid)
    v := editor.LoadFile(d+"/f", false)
    commands.SetBackup(v, "on")
    editor.ReplaceLine(v, 1, "b")
    editor.SaveFile(v, "")
    fi, _ := os.Stat(d + "/f")
    testkit.Check(t, "setgid kept", fi.Mode()&os.ModeSetgid != 0, true)
    testkit.Check(t, "mode kept", fi.Mode().Perm(), os.FileMode(0o750))
    bi, _ := os.Stat(d + "/f.bak")
    testkit.Check(t, "the backup has the file's mode", bi.Mode().Perm(), os.FileMode(0o750))
}

// A move stays in its file: MOVE BLOCK into another file is refused
// (COPY BLOCK copies), but it moves into another view of the same file;
// a prefix M and an F in different files do not meet, in two views of
// one file they do.
func TestMoveWithinItsFile(t *testing.T) {
    testkit.Ut(t)
    testkit.InternalClip(t)
    src := testkit.Aview(t, []string{"keep", "x"})
    dst := editor.LoadFile("dst.txt", true)
    dst.Fd.Lines = testkit.MakeLines([]string{"d"})
    old := editor.Ring
    editor.Ring = []*editor.View{src, dst}
    t.Cleanup(func() { editor.Ring = old })
    testkit.MarkEnds(src, "LINE", 1, 0, 1, 0)
    _, ok := commands.BlockCopy(dst, "", "MOVE")
    testkit.Check(t, "MOVE BLOCK to another file: refused", testkit.LastMsg(dst, ok),
        "MOVE BLOCK moves within the block's file; COPY BLOCK copies it to another")
    testkit.Check(t, "both files as they were", testkit.Joined(src)+" "+testkit.Joined(dst), "keep|x d")
    sib := screen.MakeSibling(src)
    sib.Aidpos = []int{2, 1}
    _, ok = commands.BlockCopy(sib, "", "MOVE")
    testkit.Check(t, "MOVE BLOCK into another view of its file", testkit.LastMsg(sib, ok)+" "+testkit.Joined(src), "ok x|keep")
    // prefix commands
    v := testkit.Aview(t, []string{"1", "2", "3", "4"})
    w := screen.MakeSibling(v)
    testkit.Pfx(v, testkit.Pin{L: 1, Text: "m", Shadow: false})
    testkit.Pfx(w, testkit.Pin{L: 3, Text: "f", Shadow: false})
    testkit.Check(t, "prefix M and F in two views of one file", testkit.Joined(v), "2|3|1|4")
    a := testkit.Aview(t, []string{"1", "2"})
    b := editor.LoadFile("b.txt", true)
    b.Fd.Lines = testkit.MakeLines([]string{"b1"})
    testkit.Pfx(a, testkit.Pin{L: 1, Text: "m", Shadow: false})
    testkit.Pfx(b, testkit.Pin{L: 1, Text: "f", Shadow: false})
    testkit.Check(t, "in different files they do not meet", testkit.Joined(a)+" "+testkit.Joined(b)+" "+pend(a)+" "+pend(b), "1|2 b1 1:M 1:F")
}

// A language server's edits: sorted right past line 32767, a character
// past the line's end its end (no padding), answers kept by server.
func TestLspEditsAndAnswers(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, testkit.RepeatLines(40000, "x"))
    edit := func(line, ch, eline, ech int, text string) interface{} {
        return testkit.Jdec(t, fmt.Sprintf(`{"range": {"start": {"line": %d, "character": %d}, "end": {"line": %d, "character": %d}}, "newText": %q}`,
            line, ch, eline, ech, text))
    }
    // two edits that add a line each, far apart: applied from the bottom
    lsp.ApplyEdits(v, utils.JArr{edit(39999, 1, 39999, 1, "B\n"), edit(5, 0, 5, 0, "A\n")}, "utf-16")
    testkit.Check(t, "the edit above line 32768 in its place", v.Lt(6)+" "+v.Lt(40001), "A xB")
    w := testkit.Aview(t, []string{"abc", "def"})
    lsp.ApplyEdits(w, utils.JArr{edit(0, 2147483647, 0, 2147483647, "!")}, "utf-16")
    testkit.Check(t, "a character past the end is the end", w.Lt(1), "abc!")
    // answers are the server's that the request went to
    a, b := &lsp.Server{}, &lsp.Server{}
    lsp.Lsp.Answers[lsp.AnsKey{S: a, Id: 1}] = utils.JObj{"result": "from A"}
    _, theirs := lsp.Lsp.Answers[lsp.AnsKey{S: b, Id: 1}]
    testkit.Check(t, "server B's request 1 is not answered by A's", theirs, false)
    delete(lsp.Lsp.Answers, lsp.AnsKey{S: a, Id: 1})
}

// A macro leaves nothing behind: no goroutine per run, and its nesting
// undone even when a command it runs fails with a run-time error.
func TestMacroCleanup(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Setenv("IEDIT_PATH", d)
    testkit.WriteFile(t, d+"/quick.iedit", "#!/bin/sh\necho 'EXIT 0'\nread r\n")
    os.Chmod(d+"/quick.iedit", 0o755)
    v := testkit.Aview(t, []string{"a"})
    editor.Command(v, "quick", false, "")
    time.Sleep(200 * time.Millisecond)
    before := runtime.NumGoroutine()
    for i := 0; i < 30; i++ {
        editor.Command(v, "quick", false, "")
    }
    time.Sleep(300 * time.Millisecond)
    testkit.Check(t, "no goroutine left per run", runtime.NumGoroutine()-before <= 2, true)
    // a command that fails with a run-time error, for this test only
    old := editor.Commands
    editor.Commands = append([]editor.CmdEntry{{Name: "ZZPANIC", Min: 7, Fn: func(v *editor.View, s string) (string, bool) { panic("test") }}}, editor.Commands...)
    t.Cleanup(func() { editor.Commands = old })
    testkit.WriteFile(t, d+"/boom.iedit", "#!/bin/sh\necho 'CMD zzpanic'\nread r\necho 'EXIT 0'\n")
    os.Chmod(d+"/boom.iedit", 0o755)
    depth := macro.Depth
    func() {
        defer func() { recover() }()
        editor.Command(v, "boom", false, "")
    }()
    testkit.Check(t, "the nesting undone after a run-time error", macro.Depth, depth)
}

// While a macro reads, news from a language server (or a file changed)
// keeps the macro's prompt once, not doubled each time.
func TestMacroReadMessages(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    v.Msgs = []string{"Type a name:"}
    for i := 0; i < 5; i++ {
        macro.PassKey(v, &editor.Aid{Key: "LSP"})
    }
    testkit.Check(t, "the prompt once", strings.Join(v.Msgs, "|"), "Type a name:")
}

// Stopping a language server that will not end does not hang the
// editor; its files' semantic state is cleared, and it is let go.
func TestLspStopStubborn(t *testing.T) {
    testkit.Ut(t)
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
    v := testkit.Aview(t, []string{"x"})
    s := &lsp.Server{Cmd: c, Pid: c.Process.Pid, Out: in, Msgs: msgs, State: "starting",
        Docs: map[string]*editor.FData{"file:///x": v.Fd}}
    v.Fd.Lsp, v.Fd.SemReq = s, &editor.SemReq{Id: 1, Ver: 1}
    lsp.Lsp.Servers = append(lsp.Lsp.Servers, s)
    t0 := time.Now()
    done := make(chan struct{})
    go func() { lsp.Stop(s); close(done) }()
    select {
    case <-done:
    case <-time.After(6 * time.Second):
        t.Fatal("lspStop did not come back")
    }
    testkit.Check(t, "stopped within a few seconds", time.Since(t0) < 5*time.Second, true)
    testkit.Check(t, "its file's semantic request cleared", v.Fd.SemReq == nil, true)
    found := false
    for _, x := range lsp.Lsp.Servers {
        found = found || x == s
    }
    testkit.Check(t, "no longer among the servers", found, false)
}

// Stopping a ready server that dies during shutdown does not double-wait or
// kill a reaped PID; lspShutdown stops every server in lsp.servers; and
// workspace/applyEdit ignores dropped sibling lsp.view.
func TestLspLifecycleAndSibling(t *testing.T) {
    testkit.Ut(t)
    startDeadOnShutdown := func() *lsp.Server {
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
            lsp.Reader(outp, msgs)
        }()
        return &lsp.Server{Conf: &lsp.Conf{Name: "sh"}, Cmd: c, Pid: c.Process.Pid,
            Out: macro.NewPipeWriter(in), Msgs: msgs, Errs: &macro.TailBuffer{}, State: "ready", Enc: "utf-16",
            Docs: map[string]*editor.FData{}, Semreqs: map[int]*editor.FData{}, Occreqs: map[int]lsp.OccReq{}}
    }
    s := startDeadOnShutdown()
    lsp.Lsp.Servers = append(lsp.Lsp.Servers, s)
    testkit.Check(t, "lspStop when server dies during shutdown", lsp.Stop(s), true)
    testkit.Check(t, "removed from lspServers", len(lsp.Lsp.Servers), 0)

    // lspShutdown stops all servers even as lspStop shrinks lsp.servers
    for i := 0; i < 3; i++ {
        lsp.Lsp.Servers = append(lsp.Lsp.Servers, startDeadOnShutdown())
    }
    lsp.Shutdown()
    testkit.Check(t, "lspShutdown stops every server", len(lsp.Lsp.Servers), 0)

    // workspace/applyEdit uses an active view when sibling lsp.view is dropped
    d := t.TempDir()
    testkit.WriteFile(t, d+"/a.go", "package main\n")
    v1 := editor.LoadFile(d+"/a.go", false)
    v1.Fd.LspURI = lsp.URI(v1.Fname)
    v2 := screen.MakeSibling(v1)
    editor.Ring = []*editor.View{v1}
    screen.ScreensInit(v1)
    lsp.Lsp.View = v2
    t.Cleanup(func() {
        editor.Ring, editor.Screens, lsp.Lsp.View, lsp.Lsp.Servers = nil, nil, nil, nil
    })
    screen.DropView(v2)
    req := utils.JObj{
        "jsonrpc": "2.0",
        "id":      float64(1),
        "method":  "workspace/applyEdit",
        "params": utils.JObj{
            "edit": utils.JObj{
                "documentChanges": utils.JArr{
                    utils.JObj{"kind": "create", "uri": v1.Fd.LspURI},
                },
            },
        },
    }
    s2 := &lsp.Server{Conf: &lsp.Conf{Name: "sh"}, Out: macro.NewPipeWriter(nopWriteCloser{}), Docs: map[string]*editor.FData{}}
    defer s2.Out.Close()
    lsp.ServerRequest(s2, req)
    testkit.Check(t, "dropped sibling gets no message", len(v2.Msgs), 0)
    testkit.Check(t, "active ring view gets the message", len(v1.Msgs) > 0, true)
}

type nopWriteCloser struct{}

func (nopWriteCloser) Write(p []byte) (int, error) { return len(p), nil }
func (nopWriteCloser) Close() error                { return nil }

// Symlink target resolution (.. across symlinked parent, symlink loops),
// atomic autosave, renameFile/UNNAMED/journalCheck recovery edges, UTF-8
// pathFileName truncation, and profile QUIT cleanup.
func TestSaveLinksAndRename(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    // linkTarget: .. after a symlinked dir resolves through the dir's target
    os.MkdirAll(d+"/real/sub", 0o755)
    os.MkdirAll(d+"/other", 0o755)
    os.Symlink(d+"/real/sub", d+"/other/dirlink")
    testkit.WriteFile(t, d+"/real/target.txt", "old\n")
    os.Symlink("../target.txt", d+"/other/dirlink/filelink")
    v := editor.LoadFile(d+"/other/dirlink/filelink", false)
    editor.ReplaceLine(v, 1, "new")
    _, ok := editor.SaveFile(v, "")
    testkit.Check(t, "save through symlink in symlinked dir", testkit.LastMsg(v, ok), "ok")
    testkit.Check(t, "target updated through symlinked parent", testkit.FileText(d+"/real/target.txt"), "new\n")

    // linkTarget: symlink loop fails cleanly without replacing the symlink
    os.Symlink("loopB", d+"/loopA")
    os.Symlink("loopA", d+"/loopB")
    vl := editor.LoadFile(d+"/loopA", false)
    editor.InsertLines(vl, 0, []string{"bad"}, nil)
    _, ok = commands.CmdSsave(vl, "")
    testkit.Check(t, "symlink loop save fails", ok, false)
    fi, err := os.Lstat(d + "/loopA")
    testkit.Check(t, "symlink loop kept", err == nil && fi.Mode()&os.ModeSymlink != 0, true)

    // autosaveCheck writes atomically (existing autosave kept if rename/temp fails)
    asFile := d + "/as.txt"
    testkit.WriteFile(t, asFile, "v1\n")
    va := editor.LoadFile(asFile, false)
    editor.Command(va, "set autosave 1", false, "")
    va.Fd.Alt = 1
    editor.AutosaveCheck(va)
    ap, _ := editor.AutosavePath(va, true)
    testkit.Check(t, "autosave created", testkit.FileText(ap), "v1\n")
    if os.Geteuid() != 0 {
        editor.ReplaceLine(va, 1, "v2")
        va.Fd.Alt = 2
        asDir := filepathDir(ap)
        os.Chmod(asDir, 0o555)
        t.Cleanup(func() { os.Chmod(asDir, 0o700) })
        editor.AutosaveCheck(va)
        testkit.Check(t, "prior autosave preserved when createBeside fails", testkit.FileText(ap), "v1\n")
        os.Chmod(asDir, 0o700)
    }

    // UNNAMED -> SAVE UNNAMED refuses overwriting existing file named UNNAMED
    wd, _ := os.Getwd()
    t.Chdir(d)
    _ = wd
    testkit.WriteFile(t, d+"/UNNAMED", "disk\n")
    vm := editor.LoadFile("UNNAMED", true)
    vm.Fd.Lines = testkit.MakeLines([]string{"mem"})
    _, ok = editor.Command(vm, "save UNNAMED", false, "")
    testkit.Check(t, "SAVE UNNAMED refuses overwrite", testkit.LastMsg(vm, ok), "'UNNAMED' already exists; use FFILE or SSAVE")
    testkit.Check(t, "disk UNNAMED kept", testkit.FileText(d+"/UNNAMED"), "disk\n")

    // UNNAMED edited -> SET FNAME adopts journal with gap so flush captures edits
    editor.ReplaceLine(vm, 1, "edited-mem")
    vm.Fd.Alt++
    commands.SetFname(vm, "adopted")
    editor.JournalFlush(vm)
    j, _ := editor.JournalOf(vm)
    _, err = os.Stat(j.Path)
    testkit.Check(t, "renamed UNNAMED writes journal", err == nil && !j.Gap, true)
    editor.JournalEnd(vm)

    // renameFile clears stale noread and offers target recovery slots; full
    // slots (1..9) prevent overwriting p and still offer existing journals
    testkit.WriteFile(t, d+"/unreadable", "secret\n")
    if os.Geteuid() != 0 {
        os.Chmod(d+"/unreadable", 0)
        t.Cleanup(func() { os.Chmod(d+"/unreadable", 0o644) })
        vu := editor.LoadFile(d+"/unreadable", false)
        commands.SetFname(vu, "fresh")
        editor.InsertLines(vu, 0, []string{"fresh-data"}, nil)
        _, ok = editor.SaveFile(vu, "")
        testkit.Check(t, "rename clears stale noread", testkit.LastMsg(vu, ok), "ok")
    }
    testkit.WriteFile(t, d+"/src.txt", "src\n")
    testkit.WriteFile(t, d+"/full.txt", "dst\n")
    vj := editor.LoadFile(d+"/full.txt", false)
    jf2, _ := editor.JournalOf(vj)
    os.MkdirAll(editor.RecoverDir(jf2), 0o700)
    for k := 1; k <= 9; k++ {
        rp := jf2.Path
        _ = rp
        base := editor.RecoverDir(jf2) + "/" + editor.BasePart(jf2.Path)
        if k > 1 {
            base += "." + utils.Itoa(k)
        }
        testkit.WriteFile(t, base, "IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nZ 1\nold\n")
    }
    testkit.WriteFile(t, jf2.Path, "IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nZ 1\nkeep-live\n")
    vj2 := editor.LoadFile(d+"/full.txt", false)
    testkit.Check(t, "journalCheck still offers recovery when slots 1..9 full", vj2.Fd.Journal.Recover != "" && vj2.Fd.Journal.Off, true)
    vs := editor.LoadFile(d+"/src.txt", false)
    editor.ReplaceLine(vs, 1, "S")
    editor.JournalFlush(vs)
    vs.Msgs = nil
    commands.SetFname(vs, "full")
    testkit.Check(t, "renameFile refuses overwriting p when slots 1..9 full", vs.Fd.Journal.Off && testkit.FileText(jf2.Path) == "IEDIT JOURNAL 1\nFILE x\nBASE - -\nPID 1\nZ 1\nkeep-live\n", true)

    // pathFileName keeps valid UTF-8 across the 150-byte cut
    longPrefix := strings.Repeat("a", 65) + "/" + strings.Repeat("é", 80) + "/file"
    pf := editor.PathFileName(longPrefix)
    testkit.Check(t, "pathFileName stays valid UTF-8", utf8.ValidString(pf), true)

    // cmdIedit profile QUIT calls journalEnd and blockForget
    testkit.WriteFile(t, d+"/xq.txt", "one\n")
    testkit.WriteFile(t, d+"/xq.rc", "c/one/TWO/\n:1 mark line 1\nqquit\n")
    orig := editor.LoadFile(d+"/other.txt", true)
    editor.Ring = []*editor.View{orig}
    t.Cleanup(func() { editor.Ring = nil; commands.ResetBlock() })
    editor.Command(orig, "xedit "+d+"/xq.txt (profile "+d+"/xq.rc", false, "")
    testkit.Check(t, "XEDIT profile QUIT cleans block", commands.Blk == nil, true)
    jp, _ := editor.JournalPath(d + "/xq.txt")
    _, err = os.Stat(jp)
    testkit.Check(t, "XEDIT profile QUIT cleans journal", err != nil, true)
}

func filepathDir(p string) string {
    return strings.TrimSuffix(editor.DirPart(p), "/")
}

// An emergency exit asked for by another goroutine (a run-time error
// there, a signal) is handed to the main goroutine, which owns the
// editor's state.
func TestExitHandedToMain(t *testing.T) {
    go func() {
        defer editor.CrashGuard()
        panic("in a goroutine")
    }()
    select {
    case r := <-editor.ExitAsked:
        testkit.Check(t, "the main goroutine is asked", r.Why, "internal error: in a goroutine")
        testkit.Check(t, "with the stack", len(r.Stack) > 0, true)
    case <-time.After(2 * time.Second):
        t.Fatal("not handed to the main goroutine")
    }
    testkit.Check(t, "not made off the main goroutine", editor.ExitOffMain.Load(), false)
}

func TestCodecSlotRollbackAndFFGuards(t *testing.T) {
    testkit.Ut(t)
    c := editor.NewCodec("UTF8")
    // Fill 126 of the 127 internal slots (128..253), leaving 1 slot (254).
    for i := 0; i < 126; i++ {
        if _, ok := editor.Utf8Internal(c, string(rune(0x0100+i))); !ok {
            t.Fatalf("failed pre-allocating slot %d", i)
        }
    }
    // Line needing 2 new runes overflows at the second and must roll back the first.
    _, ok := editor.DecodeLine(c, string(rune(0x0200))+string(rune(0x0201)))
    testkit.Check(t, "decodeLine fails when slots exhaust", ok, false)
    testkit.Check(t, "decodeLine rolls back nextb on overflow", c.Nextb, 254)
    _, hasFirst := c.Enc[string(rune(0x0200))]
    testkit.Check(t, "decodeLine removes partial enc entry", hasFirst, false)

    // Invalid UTF-8 byte rejects cleanly without consuming slots or leaking raw byte.
    _, ok = editor.DecodeLine(c, string(rune(0x0202))+"\xff")
    testkit.Check(t, "decodeLine rejects invalid UTF-8", ok, false)
    testkit.Check(t, "decodeLine rolls back nextb on invalid UTF-8", c.Nextb, 254)

    // UI filenames / completion lists must not consume slots in v.codec.
    v := testkit.Aview(t, []string{"x"})
    v.Codec = c
    v.Fname = "/tmp/" + string(rune(0x0300)) + string(rune(0x0301)) + ".txt"
    id, idc := screen.IdName(v)
    testkit.Check(t, "idName caches idCodec without consuming v.codec slots", c.Nextb, 254)
    testkit.Check(t, "idName encodes via separate idCodec", idc != c && editor.EncodeLine(idc, id) == v.Fname, true)
    commands.CompleteList(v, []string{string(rune(0x0302)) + ".go"})
    testkit.Check(t, "completeList does not consume v.codec slots", c.Nextb, 254)

    // In LATIN1/BYTES with TABSIN ON, 0xFF (ÿ) cannot enter as content.
    vl := testkit.Aview(t, []string{"ab"})
    vl.Codec = editor.NewCodec("LATIN1")
    _, ok = editor.CodecInput(vl.Codec, "ÿ")
    testkit.Check(t, "LATIN1 codecInput rejects ÿ while TABSIN ON", ok, false)
    lat, ok := editor.FromUTF8(vl, "aÿé\xff")
    testkit.Check(t, "LATIN1 fromUTF8 converts ÿ and bad byte to ?", ok && lat == "a?\xe9?", true)
    _, ok = editor.HexChar(vl, 255)
    testkit.Check(t, "LATIN1 hexChar rejects 255 while TABSIN ON", ok, false)
    vl.Fd.Tabsin = 8
    vl.Ln(1).Text = editor.TabNormalize(vl, "\tx")
    raw, ok := commands.FirstRaw(vl)
    testkit.Check(t, "firstRaw strips TAB_FILL", ok && raw == "\tx", true)

    // TABSIN OFF: byte FF is content, not tab filler.
    testkit.Bc(vl, "set tabsin off")
    _, ok = editor.CodecInput(vl.Codec, "ÿ")
    testkit.Check(t, "LATIN1 codecInput accepts ÿ under TABSIN OFF", ok, true)
    c255, ok := editor.HexChar(vl, 255)
    testkit.Check(t, "LATIN1 hexChar accepts 255 under TABSIN OFF", ok && c255 == "\xff", true)
    vl.Ln(1).Text = "a\xffb"
    a := &editor.Aid{Fld: &editor.Field{Id: editor.FidLC("DATA", 1, 1), Len: 10}, Off: 2}
    cur := commands.AfterTab(vl, a)
    testkit.Check(t, "afterTab does not skip literal 0xFF under TABSIN OFF", cur.Off, 3)

    // UTF8 file still allows hex U+00FF (ÿ) even with TABSIN ON.
    vu := testkit.Aview(t, []string{"x"})
    u255, ok := editor.HexChar(vu, 255)
    testkit.Check(t, "UTF8 hexChar still allows 255", ok && editor.ToUTF8(vu, u255) == "ÿ", true)

    // Undo / redo across SET TABSIN OFF and width changes never leaks TAB_FILL.
    vt := testkit.Aview(t, []string{"\ta", "b", "\tc"})
    vt.Fd.Tabsin = 8
    for i := 1; i <= vt.Nl(); i++ {
        vt.Ln(i).Text = editor.TabNormalize(vt, vt.Lt(i))
    }
    editor.BeginStep(vt)
    editor.ReplaceLine(vt, 1, "\tX")
    editor.DeleteLines(vt, 3, 1)
    editor.EndStep(vt)
    testkit.Bc(vt, "set tabsin off")
    commands.CmdUndo(vt, "")
    testkit.Check(t, "UNDO R after TABSIN OFF strips TAB_FILL", vt.Lt(1), "\ta")
    testkit.Check(t, "UNDO D after TABSIN OFF strips TAB_FILL", vt.Lt(3), "\tc")
    testkit.Bc(vt, "set tabsin on 4")
    commands.CmdRedo(vt, "")
    testkit.Check(t, "REDO R under TABSIN 4 re-expands to width 4", vt.Lt(1), "\t\xff\xff\xffX")
    commands.CmdUndo(vt, "")
    testkit.Check(t, "UNDO D under TABSIN 4 restores to width 4", vt.Lt(3), "\t\xff\xff\xffc")
}

func TestLatin1QueryTitleProfileAndMacro(t *testing.T) {
    testkit.Ut(t)
    savedTitleFmt, savedTitleOn := screen.TermTitle.Format, screen.TermTitle.On
    t.Cleanup(func() { screen.TermTitle.Format, screen.TermTitle.On = savedTitleFmt, savedTitleOn })

    v := testkit.Aview(t, []string{"caf\xe9 = 1"})
    v.Codec = editor.NewCodec("LATIN1")
    v.Codec.Ff = false
    v.Cur = 1
    v.Reserved["1"] = editor.Reserved{Text: "r\xe9s"}
    editor.KeysOf(v)["PF1"] = &editor.PfDef{Mode: "ONLY", Str: "l/caf\xe9/"}
    screen.KeymapOf(v).Cmd["F2"] = "c/\xe9/e/"
    screen.KeymapOf(v).Sep["F2"] = "sep\xe9"
    editor.KeysOf(v)["ENTER"] = &editor.PfDef{Mode: "BEFORE", Str: "m/\xe9/"}
    v.Fd.History = []string{"l/\xe9/"}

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
        r, ok := commands.QueryGet(v, tc.q)
        testkit.Check(t, "queryGet "+tc.q+" ok", ok, true)
        testkit.Check(t, "queryGet "+tc.q+" UTF-8", strings.Join(r.Vals, " "), tc.want)
    }

    v.Msgs = nil
    commands.CmdExtract(v, "/curline/")
    testkit.Check(t, "cmdExtract encodes message in LATIN1", testkit.MsgOf(v),
        "curline.0=6 curline.1=M curline.2=12 curline.3=caf\xe9 = 1 curline.4=OFF curline.5=OLD curline.6=0")

    v.Msgs = nil
    v.Mask = "caf\xe9"
    commands.CmdStatus(v, "")
    testkit.Check(t, "cmdStatus converts UTF-8 status lines to LATIN1 msgs",
        strings.Contains(strings.Join(v.Msgs, "\n"), "MASK caf\xe9"), true)
    v.Msgs = nil
    v.Lastmsg = v.Reserved["1"].Text
    r, _ := commands.QueryGet(v, "lastmsg")
    testkit.Check(t, "lastmsg converts LATIN1 to UTF-8", r.Vals[0], "rés")

    // setTitle stores UTF-8 regardless of view codec.
    testkit.Bc(v, editor.FromUTF8Or(v, "set title on café"))
    rt, _ := commands.QueryGet(v, "title")
    testkit.Check(t, "QUERY TITLE UTF-8", strings.Join(rt.Vals, " "), "ON café")

    // synRuleAt token output is UTF-8 without 0xFF.
    testkit.Bc(v, "set syntax c")
    v.Fd.Tabsin = 8
    v.Ln(1).Text = editor.TabNormalize(v, "\t\"x\tcaf\xe9\"")
    sr := strings.Join(syntax.RuleAt(v, 1, 9), "\n")
    testkit.Check(t, "synRuleAt returns UTF-8 token without TAB_FILL", strings.Contains(sr, "café") && !strings.Contains(sr, "\xff"), true)

    // runProfileArgs converts UTF-8 args for LATIN1 views.
    md := t.TempDir()
    prof := md + "/prof.rc"
    testkit.WriteFile(t, prof, "c/é/E/\n")
    v.Fd.Tabsin = 0
    v.Ln(1).Text = "caf\xe9"
    macro.RunProfileArgs(v, prof, "")
    testkit.Check(t, "runProfileArgs UTF-8 command updates LATIN1 text", v.Lt(1), "cafE")

    // Macro CMD and EXTRACT convert UTF-8 commands/targets for LATIN1 views.
    t.Setenv("IEDIT_PATH", md)
    mp := md + "/lat.iedit"
    testkit.WriteFile(t, mp, "#!/bin/sh\necho 'CMD c/é/e/'\nread r\necho 'EXTRACT /curline/'\nread r\necho 'MSG d\xc3\xa9j\xc3\xa0'\nread r\n")
    os.Chmod(mp, 0o755)
    v.Ln(1).Text = "caf\xe9"
    v.Msgs = nil
    _, ok := editor.Command(v, "lat", false, "")
    testkit.Check(t, "LATIN1 macro succeeds", ok, true)
    testkit.Check(t, "LATIN1 macro CMD replaces UTF-8 in LATIN1", v.Lt(1), "cafe")
    testkit.Check(t, "LATIN1 macro MSG stores LATIN1 bytes", testkit.MsgOf(v), "d\xe9j\xe0")
}

func TestUntabEditingBoundaries(t *testing.T) {
    testkit.Ut(t)
    t.Cleanup(func() { commands.ResetBlock() })

    // SHIFT right and left crossing zone boundary inside TAB_FILL
    v := testkit.Aview(t, []string{"\tabc"})
    v.Fd.Tabsin = 8
    v.Ln(1).Text = editor.TabNormalize(v, "\tabc")
    testkit.Bc(v, "set zone 3 *")
    testkit.Check(t, "shiftLine > untabs across zone", commands.ShiftLine(v, v.Lt(1), 2, ">"), "          abc")
    testkit.Check(t, "shiftLine < untabs at zone and z+n", commands.ShiftLine(v, v.Lt(1), 2, "<"), "      abc")

    // CDELETE partially inside tab, and cdeleteLines across partial tabs
    v = testkit.Aview(t, []string{"\tabc", "\txyz"})
    v.Fd.Tabsin = 8
    v.Ln(1).Text = editor.TabNormalize(v, "\tabc")
    v.Ln(2).Text = editor.TabNormalize(v, "\txyz")
    v.Cur, v.Colptr = 1, 1
    testkit.Bc(v, "cdelete :4")
    testkit.Check(t, "CDELETE :1..:4 untabs to spaces", v.Lt(1), "     abc")
    v.Ln(1).Text = editor.TabNormalize(v, "\tabc")
    v.Cur, v.Colptr = 1, 3
    testkit.Bc(v, "cdelete :6")
    testkit.Check(t, "CDELETE :3..:6 untabs start and keeps spaces", v.Lt(1), "     abc")

    v.Ln(1).Text = editor.TabNormalize(v, "\tabc")
    v.Ln(2).Text = editor.TabNormalize(v, "\txyz")
    v.Cur, v.Colptr = 1, 4
    commands.CdeleteLines(v, 2, 6)
    testkit.Check(t, "cdeleteLines across partial tabs", v.Lt(1), "      xyz")

    // CHANGE inside zone mid-tab vs CHANGE /\t/X/ whole tab
    v = testkit.Aview(t, []string{"\tabc", "\tabc"})
    v.Fd.Tabsin = 8
    v.Ln(1).Text = editor.TabNormalize(v, "\tabc")
    v.Ln(2).Text = editor.TabNormalize(v, "\tabc")
    v.Cur = 1
    testkit.Bc(v, "set zone 3 *")
    testkit.Bc(v, "change //X/ 1 1")
    testkit.Check(t, "CHANGE mid-tab untabs instead of leaving TAB_FILL", v.Lt(1), "  X      abc")
    testkit.Bc(v, "set zone 1 *")
    v.Cur = 2
    testkit.Bc(v, "change /\t/X/ 1 1")
    testkit.Check(t, "CHANGE whole tab replaces without extra spaces", v.Lt(2), "Xabc")

    // SPLIT and JOIN across partial tabs and COL target inside tab
    v = testkit.Aview(t, []string{"\tabc"})
    v.Fd.Tabsin = 8
    v.Ln(1).Text = editor.TabNormalize(v, "\tabc")
    v.Cur = 1
    testkit.Bc(v, "split 3")
    testkit.Check(t, "SPLIT 3 untabs left part", v.Lt(1), "")
    testkit.Check(t, "SPLIT 3 untabs right part without orphan TAB_FILL", v.Lt(2), "      abc")

    v = testkit.Aview(t, []string{"\tabc", "\txyz"})
    v.Fd.Tabsin = 8
    v.Ln(1).Text = editor.TabNormalize(v, "\tabc")
    v.Ln(2).Text = editor.TabNormalize(v, "\txyz")
    v.Cur = 1
    testkit.Bc(v, "join 3")
    testkit.Check(t, "JOIN 3 untabs around join range", v.Lt(1), "  \t\xff\xff\xff\xff\xffxyz")

    // STREAM block delete starting/ending mid-tab
    v = testkit.Aview(t, []string{"\tabc", "\txyz"})
    v.Fd.Tabsin = 8
    v.Ln(1).Text = editor.TabNormalize(v, "\tabc")
    v.Ln(2).Text = editor.TabNormalize(v, "\txyz")
    v.Marks["BLOCK1"] = 1
    v.Marks["BLOCK2"] = 2
    commands.Blk = &commands.MBlock{Fd: v.Fd, View: v, Kind: "STREAM", C1: 3, C2: 5}
    commands.BlockDelete(v, true)
    testkit.Check(t, "STREAM blockDelete mid-tab untabs both ends", v.Lt(1), "     xyz")
}

func TestCommandAndEdgeFixes(t *testing.T) {
    testkit.Ut(t)
    t.Cleanup(func() { commands.ResetBlock() })

    // R2-1: SET PF 5 TOP and SET PA 1 BOTTOM with leading space
    v := testkit.Aview(t, []string{"one", "two"})
    testkit.Bc(v, "set pf 5 top")
    testkit.Check(t, "SET PF 5 TOP works", testkit.Q(v, "pf 5"), "PF5 BEFORE top")
    testkit.Bc(v, "set pa 1 bottom")
    testkit.Check(t, "SET PA 1 BOTTOM works", testkit.Q(v, "pa 1"), "PA1 BEFORE bottom")

    // R2-2: HEXTYPE clamps verifyR to line length
    v = testkit.Aview(t, []string{"hello"})
    testkit.Bc(v, "set verify 1 20")
    v.Cur = 1
    v.Msgs = nil
    testkit.Bc(v, "hextype")
    testkit.Check(t, "HEXTYPE outputs hex and char lines past verifyR",
        strings.Join(v.Msgs, "|"), "68656C6C 6F|h e l l  o")

    // R2-3: PUT rejects trailing tokens after quoted fileid, keeps unquoted spaces
    d := t.TempDir()
    v = testkit.Aview(t, []string{"a", "b", "c", "d", "e"})
    v.Cur = 1
    _, ok := editor.Command(v, `put 5 "`+d+`/q.txt" extra`, false, "")
    testkit.Check(t, "PUT quoted extra rejects trailing operand", ok, false)
    _, err := os.Stat(d + "/q.txt")
    testkit.Check(t, "PUT quoted extra does not write file", err != nil, true)
    _, ok = editor.Command(v, `put 5 "`+d+`/q.txt"`, false, "")
    testkit.Check(t, "PUT quoted exact succeeds", ok, true)
    _, err = os.Stat(d + "/q.txt")
    testkit.Check(t, "PUT quoted writes file", err == nil, true)
    _, ok = editor.Command(v, "put 5 "+d+"/unquoted with spaces.txt", false, "")
    testkit.Check(t, "PUT unquoted spaces succeeds", ok, true)
    _, err = os.Stat(d + "/unquoted with spaces.txt")
    testkit.Check(t, "PUT unquoted writes file", err == nil, true)

    // R2-4: Partially overlapping vertical BOX moves are rejected without altering the file
    v = testkit.Aview(t, []string{"12345678", "abcdefgh", "ijklmnop"})
    testkit.MarkEnds(v, "BOX", 2, 2, 3, 3)
    testkit.Check(t, "MOVE BLOCK BOX partial top overlap rejected", testkit.Bc(v, "move block", 1, 7), "ERROR The cursor is in the block")
    testkit.Check(t, "file intact after rejected partial BOX move", testkit.Joined(v), "12345678|abcdefgh|ijklmnop")

    v = testkit.Aview(t, []string{"12345678", "abcdefgh", "ijklmnop", "qrstuvwx"})
    testkit.MarkEnds(v, "BOX", 2, 2, 3, 3)
    testkit.Check(t, "MOVE BLOCK BOX partial bottom overlap rejected", testkit.Bc(v, "move block", 3, 7), "ERROR The cursor is in the block")
    testkit.Check(t, "file intact after rejected partial bottom BOX move", testkit.Joined(v), "12345678|abcdefgh|ijklmnop|qrstuvwx")

    // R2-5: SET RANGE rejects empty/out-of-bounds ranges instead of inverted bounds
    v = testkit.Aview(t, []string{"a", "b", "c", "d", "e"})
    _, ok = commands.SetRange(v, ":0 :0")
    testkit.Check(t, "SET RANGE :0 :0 rejected", ok, false)
    testkit.Check(t, "RANGE untouched after :0 :0", fmt.Sprint(v.RangeLo, v.RangeHi), "0 0")
    _, ok = commands.SetRange(v, ":6 :6")
    testkit.Check(t, "SET RANGE :6 :6 rejected", ok, false)
    ve := testkit.Aview(t, nil)
    _, ok = commands.SetRange(ve, ":0 :0")
    testkit.Check(t, "SET RANGE :0 :0 rejected on empty file", ok, false)

    // R2-9: setKey validates before deleting existing KEYDEF/COMMAND binding
    v = testkit.Aview(t, []string{"x"})
    _, ok = editor.Command(v, "set key C-C BOGUS", false, "")
    testkit.Check(t, "SET KEY invalid function fails", ok, false)
    testkit.Check(t, "SET KEY failure preserves existing binding", testkit.Q(v, "key C-C"), "KEY C-C COMMAND CLIPBOARD COPY")

    // R2-25: SHIFT 0 BLOCK, quitRC --5, SET SYNONYM 2foo/123, SCHANGE unchanged, subn n<0
    v = testkit.Aview(t, []string{"abcd", "efgh"})
    testkit.MarkEnds(v, "BOX", 1, 1, 2, 2)
    alt := v.Fd.Alt
    _, ok = editor.Command(v, "shift left 0 block", false, "")
    testkit.Check(t, "SHIFT 0 BLOCK succeeds without incrementing alt", ok && v.Fd.Alt == alt, true)

    _, ok = editor.QuitRC("--5")
    testkit.Check(t, "quitRC rejects --5", ok, false)
    rc, ok := editor.QuitRC("-5")
    testkit.Check(t, "quitRC accepts -5", ok && rc == -5, true)

    testkit.Bc(v, "set synonym GO 2foo")
    testkit.Check(t, "SET SYNONYM GO 2foo treats 2foo as def", testkit.Q(v, "synonym GO"), "SYNONYM GO 2 2foo")
    testkit.Bc(v, "set synonym GO 123")
    testkit.Check(t, "SET SYNONYM GO 123 does not erase GO", testkit.Q(v, "synonym GO"), "SYNONYM GO 2 123")
    testkit.Bc(v, "set synonym GO")
    testkit.Check(t, "SET SYNONYM GO removes GO", testkit.Q(v, "synonym GO"), "SYNONYM GO 2 GO")

    v = testkit.Aview(t, []string{"1234a"})
    v.Cur = 1
    testkit.Bc(v, "set trunc 5")
    testkit.Bc(v, "set spill off")
    commands.CmdSchange(v, "", "c/a/ab/")
    v.Aidpos = []int{1, 5}
    alt = v.Fd.Alt
    commands.SchangeChange(v)
    testkit.Check(t, "SCHANGE truncated back to original does not bump alt", v.Lt(1) == "1234a" && v.Fd.Alt == alt, true)

    testkit.Check(t, "subn negative length returns empty", utils.Subn("hello", 1, -1), "")
}

func TestScrReadKeyPrecedenceAndPa1(t *testing.T) {
    testkit.Ut(t)
    savedOut := screen.Out
    screen.Out = bufio.NewWriter(io.Discard)
    t.Cleanup(func() {
        screen.Out = savedOut
        screen.Kbd.Typeahead = nil
        editor.Scr.Fields, editor.Scr.FieldAt, editor.Scr.Sig, editor.Scr.Prev, editor.Scr.Undo = nil, nil, nil, nil, nil
        editor.Scr.Aidkeys, editor.Scr.Keyfunc, editor.Scr.Keycmd, editor.Scr.Keysep, screen.BaseKeys = nil, nil, nil, nil, nil
        editor.Scr.Insert = false
        editor.Screens = nil
        editor.Ring = nil
    })
    editor.Scr.Rows, editor.Scr.Cols = 24, 80
    v := testkit.Aview(t, []string{"abcdef"})
    v.Cur = 1
    editor.Ring = []*editor.View{v}
    screen.ScreensInit(v)
    fs, crow, ccol := screen.Layout(v, 1, 1, 24, 80, "draw")
    screen.Set(fs, crow, ccol)
    screen.UseKeys(screen.KeymapOf(v))

    // Locate text row/col and command line row/col
    var textRow, textCol, cmdRow, cmdCol int
    for _, f := range editor.Scr.Fields {
        if f.Id.Kind == "DATA" && !f.Prot && textRow == 0 {
            textRow, textCol = f.Row, f.Col
        }
        if f.Id.Kind == "CMD" && cmdRow == 0 {
            cmdRow, cmdCol = f.Row, f.Col
        }
    }

    // SET KEY A-1 overrides PA1 cleanly
    testkit.Check(t, "default A-1 is PA1", screen.IsPa1Key("A-1"), true)
    testkit.Bc(v, "set key A-1 command TOP")
    screen.UseKeys(screen.KeymapOf(v))
    testkit.Check(t, "command override stops A-1 acting as PA1", screen.IsPa1Key("A-1"), false)
    testkit.Bc(v, "set key A-1 NONE")
    screen.UseKeys(screen.KeymapOf(v))
    testkit.Check(t, "NONE override stops A-1 acting as PA1", screen.IsPa1Key("A-1"), false)

    // SET KEY F1 CURSORLEFT + SET KEY UP NONE + SET KEY ESC NONE + SET KEY ENTER NONE:
    // none submits ENTER, F1 moves left instead of PF1, UP/ESC NONE are silent without beep/reset
    testkit.Bc(v, "set key F1 CURSORLEFT")
    testkit.Bc(v, "set key UP NONE")
    testkit.Bc(v, "set key ESC NONE")
    testkit.Bc(v, "set key ENTER NONE")
    testkit.Bc(v, "set key A-R RETURN")
    screen.Set(fs, textRow, textCol+2)
    editor.Scr.Insert = true
    screen.Kbd.Typeahead = []string{"F1", "UP", "ESC", "ENTER", "F2"}
    aid := screen.Read()
    testkit.Check(t, "F1 moved cursor left instead of PF1; ENTER/UP/ESC NONE suppressed",
        fmt.Sprintf("%s %d %d %v", aid.Key, editor.Scr.Crow, editor.Scr.Ccol, editor.Scr.Insert), fmt.Sprintf("PF2 %d %d true", textRow, textCol+1))

    // SET KEY A-R RETURN outside text (on CMDLINE) submits ENTER
    screen.Set(fs, cmdRow, cmdCol)
    screen.Kbd.Typeahead = []string{"A-R"}
    aid = screen.Read()
    testkit.Check(t, "SET KEY A-R RETURN in CMDLINE submits ENTER", aid.Key, "ENTER")
}

func TestRegexNonAsciiEscapeAndClass(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"ë", "é"})
    testkit.Bc(v, "set regex on")
    v.Cur = 1
    _, ok := editor.Command(v, "locate `\\é`", false, "")
    testkit.Check(t, "escaped non-ASCII regex matches target line", ok && v.Cur == 2, true)

    v.Cur = 0
    _, ok = editor.Command(v, "locate `[é-ë]`", false, "")
    testkit.Check(t, "character class [é-ë] compiles and matches", ok && v.Cur == 1, true)
    v.Cur = 2
    _, ok = editor.Command(v, "locate -`[é-ë]`", false, "")
    testkit.Check(t, "reverse search [é-ë] matches", ok && v.Cur == 1, true)
    r, ok := commands.QueryGet(v, "search `[é-ë]`")
    testkit.Check(t, "QUERY SEARCH with non-ASCII regex class", ok && len(r.Vals) == 2, true)
}

func TestPrefixShadowAndMoveUndo(t *testing.T) {
    testkit.Ut(t)
    // DD + DD on a shadow line refuses and clears both pending entries
    v := testkit.Aview(t, []string{"a", "b", "c", "d"})
    testkit.Bc(v, "set display 1 1")
    v.Ln(2).Sel = 2
    v.Ln(3).Sel = 2
    res := testkit.Pfx(v, testkit.Pin{L: 1, Text: "dd"}, testkit.Pin{L: 2, Text: "dd", Shadow: true})
    testkit.Check(t, "DD + shadow DD keeps all lines and clears pending",
        res == "a|b|c|d" && len(v.Pending) == 0 && strings.Contains(testkit.MsgOf(v), "Only S can be used on a shadow line"), true)

    // XX under DISPLAY 0 * rejects and clears both pending entries
    v = testkit.Aview(t, []string{"a", "b", "c"})
    testkit.Bc(v, "set display 0 *")
    testkit.Pfx(v, testkit.Pin{L: 1, Text: "xx"}, testkit.Pin{L: 2, Text: "xx"})
    testkit.Check(t, "XX + XX under DISPLAY 0 * clears pending", len(v.Pending), 0)

    // Shadow C/M/CC/MM/F/P rejects and clears all pending entries
    v = testkit.Aview(t, []string{"a", "b", "c"})
    testkit.Bc(v, "set display 1 1")
    v.Ln(2).Sel = 2
    res = testkit.Pfx(v, testkit.Pin{L: 1, Text: "c", Shadow: true}, testkit.Pin{L: 3, Text: "f"})
    testkit.Check(t, "shadow C + F rejects and clears pending",
        res == "a|b|c" && len(v.Pending) == 0 && strings.Contains(testkit.MsgOf(v), "Only S can be used on a shadow line"), true)

    // Empty-file CC/CC/F failure (!ok in prefixCopymove) clears all pending entries
    ve := testkit.Aview(t, nil)
    for _, x := range []struct {
        l    int
        text string
    }{{0, "CC"}, {1, "CC"}, {0, "F"}} {
        k := editor.NewMark(ve, x.l)
        ve.Pending[k] = &editor.Pending{Text: x.text, Row: 5}
    }
    commands.PrefixRun(ve)
    testkit.Check(t, "failed CC/CC/F on empty file clears pending", len(ve.Pending), 0)

    // MM + F move followed by UNDO leaves zero transient M... entries in v.marks
    vm := testkit.Aview(t, []string{"1", "2", "3", "4"})
    editor.BeginStep(vm)
    testkit.Pfx(vm, testkit.Pin{L: 1, Text: "mm"}, testkit.Pin{L: 2, Text: "mm"}, testkit.Pin{L: 4, Text: "f"})
    editor.EndStep(vm)
    testkit.Check(t, "MM + F moved lines", testkit.Joined(vm), "3|4|1|2")
    commands.CmdUndo(vm, "")
    testkit.Check(t, "UNDO after MM + F restores lines", testkit.Joined(vm), "1|2|3|4")
    hasTransient := false
    for k := range vm.Marks {
        if strings.HasPrefix(k, "M") {
            hasTransient = true
        }
    }
    testkit.Check(t, "UNDO after MM + F leaves zero transient M marks", hasTransient, false)
}
